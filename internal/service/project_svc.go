package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// ProjectService manages multi-project lifecycle, isolation, cloning, and .ltopo file import/export.
type ProjectService struct {
	globalDB    *sql.DB
	projMgr     *database.ProjectDBManager
	devCenter   *DeviceCenterService
	projectsDir string
}

func NewProjectService(globalDB *sql.DB, projMgr *database.ProjectDBManager, devCenter *DeviceCenterService, projectsDir string) *ProjectService {
	return &ProjectService{
		globalDB:    globalDB,
		projMgr:     projMgr,
		devCenter:   devCenter,
		projectsDir: projectsDir,
	}
}

// ListProjects returns all registered projects with live device & link counts.
func (s *ProjectService) ListProjects() ([]model.ProjectRegistry, error) {
	rows, err := s.globalDB.Query(`
		SELECT id, name, db_filename, project_code, customer, author, version, description, last_opened_at, created_at, updated_at
		FROM projects_registry
		ORDER BY CASE WHEN last_opened_at = '' THEN 1 ELSE 0 END ASC, last_opened_at DESC, created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []model.ProjectRegistry
	for rows.Next() {
		var p model.ProjectRegistry
		if err := rows.Scan(
			&p.ID, &p.Name, &p.DBFilename, &p.ProjectCode, &p.Customer,
			&p.Author, &p.Version, &p.Description, &p.LastOpenedAt, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range list {
		if pdb, err := s.projMgr.GetProjectDB(list[i].ID); err == nil {
			_ = pdb.QueryRow(`SELECT COUNT(*) FROM project_devices`).Scan(&list[i].DeviceCount)
			_ = pdb.QueryRow(`SELECT COUNT(*) FROM project_links`).Scan(&list[i].LinkCount)
		}
	}
	return list, nil
}

// GetProject retrieves a single project metadata record and updates last_opened_at if markOpened is true.
func (s *ProjectService) GetProject(id string, markOpened bool) (*model.ProjectRegistry, error) {
	var p model.ProjectRegistry
	err := s.globalDB.QueryRow(`
		SELECT id, name, db_filename, project_code, customer, author, version, description, last_opened_at, created_at, updated_at
		FROM projects_registry WHERE id = ?
	`, id).Scan(
		&p.ID, &p.Name, &p.DBFilename, &p.ProjectCode, &p.Customer,
		&p.Author, &p.Version, &p.Description, &p.LastOpenedAt, &p.CreatedAt, &p.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("项目不存在: %s", id)
	}
	if err != nil {
		return nil, err
	}

	if markOpened {
		now := time.Now().Format("2006-01-02 15:04:05")
		_, _ = s.globalDB.Exec(`UPDATE projects_registry SET last_opened_at = ? WHERE id = ?`, now, id)
		p.LastOpenedAt = now
	}
	if pdb, err := s.projMgr.GetProjectDB(p.ID); err == nil {
		_ = pdb.QueryRow(`SELECT COUNT(*) FROM project_devices`).Scan(&p.DeviceCount)
		_ = pdb.QueryRow(`SELECT COUNT(*) FROM project_links`).Scan(&p.LinkCount)
	}
	return &p, nil
}

// CreateProject initializes an independent .ltopo SQLite file in ./lingTopoData/projects/ and registers it.
func (s *ProjectService) CreateProject(req *model.ProjectRegistry) (*model.ProjectRegistry, error) {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return nil, fmt.Errorf("项目名称不能为空")
	}
	if strings.TrimSpace(req.Version) == "" {
		req.Version = "v1.0"
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	id := "prj_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	dbFilename := id + ".ltopo"
	fullPath := filepath.Join(s.projectsDir, dbFilename)

	pdb, err := database.OpenAndMigrateProjectFile(fullPath)
	if err != nil {
		return nil, err
	}
	_ = writeProjectMeta(pdb, &model.ProjectRegistry{
		ID:          id,
		Name:        req.Name,
		ProjectCode: req.ProjectCode,
		Customer:    req.Customer,
		Author:      req.Author,
		Version:     req.Version,
		Description: req.Description,
	})
	_ = pdb.Close()

	_, err = s.globalDB.Exec(`
		INSERT INTO projects_registry (
			id, name, db_filename, project_code, customer, author, version, description, last_opened_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, req.Name, dbFilename, req.ProjectCode, req.Customer, req.Author, req.Version, req.Description, now, now, now)
	if err != nil {
		_ = os.Remove(fullPath)
		return nil, fmt.Errorf("注册项目失败: %w", err)
	}

	logger.Info("project_svc", "Created isolated project id=%s name=%s db=%s", id, req.Name, dbFilename)
	return s.GetProject(id, false)
}

// UpdateProject updates project metadata in both global.db and the project's .ltopo file.
func (s *ProjectService) UpdateProject(id string, req *model.ProjectRegistry) (*model.ProjectRegistry, error) {
	existing, err := s.GetProject(id, false)
	if err != nil {
		return nil, err
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return nil, fmt.Errorf("项目名称不能为空")
	}
	if strings.TrimSpace(req.Version) == "" {
		req.Version = existing.Version
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	_, err = s.globalDB.Exec(`
		UPDATE projects_registry SET
			name=?, project_code=?, customer=?, author=?, version=?, description=?, updated_at=?
		WHERE id=?
	`, req.Name, req.ProjectCode, req.Customer, req.Author, req.Version, req.Description, now, id)
	if err != nil {
		return nil, err
	}

	if pdb, err := s.projMgr.GetProjectDB(id); err == nil {
		req.ID = id
		_ = writeProjectMeta(pdb, req)
	}
	logger.Info("project_svc", "Updated project metadata id=%s name=%s", id, req.Name)
	return s.GetProject(id, false)
}

// CloneProject creates a physical deep copy of an existing project's .ltopo database.
func (s *ProjectService) CloneProject(sourceID, newName string) (*model.ProjectRegistry, error) {
	src, err := s.GetProject(sourceID, false)
	if err != nil {
		return nil, err
	}
	_ = s.projMgr.CheckpointProject(sourceID)

	newName = strings.TrimSpace(newName)
	if newName == "" {
		newName = src.Name + " (副本)"
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	newID := "prj_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	newFilename := newID + ".ltopo"
	srcPath := filepath.Join(s.projectsDir, filepath.Base(src.DBFilename))
	dstPath := filepath.Join(s.projectsDir, newFilename)

	if err := copyFile(srcPath, dstPath); err != nil {
		return nil, fmt.Errorf("复制项目实例文件失败: %w", err)
	}

	pdb, err := database.OpenAndMigrateProjectFile(dstPath)
	if err != nil {
		_ = os.Remove(dstPath)
		return nil, err
	}
	clonedMeta := *src
	clonedMeta.ID = newID
	clonedMeta.Name = newName
	_ = writeProjectMeta(pdb, &clonedMeta)
	_ = pdb.Close()

	_, err = s.globalDB.Exec(`
		INSERT INTO projects_registry (
			id, name, db_filename, project_code, customer, author, version, description, last_opened_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, newID, newName, newFilename, src.ProjectCode, src.Customer, src.Author, src.Version, src.Description, now, now, now)
	if err != nil {
		_ = os.Remove(dstPath)
		return nil, err
	}
	logger.Info("project_svc", "Cloned project %s -> %s (%s)", sourceID, newID, newName)
	return s.GetProject(newID, false)
}

// DeleteProject safely closes the project's SQLite file handle and removes its .ltopo file and registry row.
func (s *ProjectService) DeleteProject(id string) error {
	p, err := s.GetProject(id, false)
	if err != nil {
		return err
	}
	_ = s.projMgr.CloseProject(id)

	fullPath := filepath.Join(s.projectsDir, filepath.Base(p.DBFilename))
	_, err = s.globalDB.Exec(`DELETE FROM projects_registry WHERE id = ?`, id)
	if err != nil {
		return err
	}

	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(fullPath + suffix)
	}
	logger.Info("project_svc", "Deleted project id=%s name=%s", id, p.Name)
	return nil
}

// ExportProjectFile flushes WAL and returns the consistent .ltopo file path and download filename.
func (s *ProjectService) ExportProjectFile(id string) (filePath string, downloadName string, err error) {
	p, err := s.GetProject(id, false)
	if err != nil {
		return "", "", err
	}
	if err := s.projMgr.CheckpointProject(id); err != nil {
		logger.Warn("project_svc", "Checkpoint project %s warning: %v", id, err)
	}
	fullPath := filepath.Join(s.projectsDir, filepath.Base(p.DBFilename))
	safeName := sanitizeFilename(p.Name)
	if safeName == "" {
		safeName = p.ID
	}
	return fullPath, safeName + ".ltopo", nil
}

// ImportProjectResult summarizes an imported .ltopo package.
type ImportProjectResult struct {
	Project               *model.ProjectRegistry `json:"project"`
	SyncedCustomTemplates int                    `json:"synced_custom_templates"`
}

// ImportProjectFile imports an external .ltopo SQLite file into ./lingTopoData/projects/
// and optionally syncs embedded custom device snapshots into global Device Center.
func (s *ProjectService) ImportProjectFile(tempPath, overrideName string, syncCustom bool) (*ImportProjectResult, error) {
	header := make([]byte, 16)
	hf, err := os.Open(tempPath)
	if err != nil {
		return nil, fmt.Errorf("读取上传工程文件失败: %w", err)
	}
	n, _ := io.ReadFull(hf, header)
	_ = hf.Close()
	if n < 16 || string(header) != "SQLite format 3\x00" {
		return nil, fmt.Errorf("无效的 .ltopo 工程文件（非标准 SQLite3 数据库格式）")
	}

	newID := "prj_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	newFilename := newID + ".ltopo"
	dstPath := filepath.Join(s.projectsDir, newFilename)

	if err := copyFile(tempPath, dstPath); err != nil {
		return nil, fmt.Errorf("写入导入项目文件失败: %w", err)
	}

	pdb, err := database.OpenAndMigrateProjectFile(dstPath)
	if err != nil {
		_ = os.Remove(dstPath)
		return nil, fmt.Errorf("无效的 .ltopo 工程数据库文件: %w", err)
	}

	meta := readProjectMeta(pdb)
	if strings.TrimSpace(overrideName) != "" {
		meta.Name = strings.TrimSpace(overrideName)
	}
	if meta.Name == "" {
		meta.Name = "导入工程_" + time.Now().Format("0102_1504")
	}
	if meta.Version == "" {
		meta.Version = "v1.0"
	}
	meta.ID = newID
	_ = writeProjectMeta(pdb, &meta)

	syncedCount := 0
	if syncCustom {
		syncedCount = s.syncEmbeddedTemplatesFromProjectDB(pdb)
	}
	_ = pdb.Close()

	now := time.Now().Format("2006-01-02 15:04:05")
	_, err = s.globalDB.Exec(`
		INSERT INTO projects_registry (
			id, name, db_filename, project_code, customer, author, version, description, last_opened_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, newID, meta.Name, newFilename, meta.ProjectCode, meta.Customer, meta.Author, meta.Version, meta.Description, now, now, now)
	if err != nil {
		_ = os.Remove(dstPath)
		return nil, err
	}

	proj, err := s.GetProject(newID, false)
	if err != nil {
		return nil, err
	}
	logger.Info("project_svc", "Imported .ltopo project id=%s name=%s synced_templates=%d", newID, proj.Name, syncedCount)
	return &ImportProjectResult{
		Project:               proj,
		SyncedCustomTemplates: syncedCount,
	}, nil
}

func (s *ProjectService) syncEmbeddedTemplatesFromProjectDB(pdb *sql.DB) int {
	rows, err := pdb.Query(`SELECT DISTINCT template_snapshot_json FROM project_devices WHERE template_snapshot_json != '' AND template_snapshot_json != '{}'`)
	if err != nil {
		return 0
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var snap string
		if err := rows.Scan(&snap); err != nil {
			continue
		}
		var tpl model.DeviceTemplate
		if err := json.Unmarshal([]byte(snap), &tpl); err != nil || strings.TrimSpace(tpl.Model) == "" {
			continue
		}
		existing, _ := s.devCenter.FindTemplateByModel(tpl.Model)
		if existing != nil {
			continue
		}
		tpl.IsBuiltin = false
		if _, err := s.devCenter.CreateTemplate(&tpl); err == nil {
			count++
		}
	}
	return count
}

func writeProjectMeta(pdb *sql.DB, p *model.ProjectRegistry) error {
	pairs := map[string]string{
		"project_id":   p.ID,
		"name":         p.Name,
		"project_code": p.ProjectCode,
		"customer":     p.Customer,
		"author":       p.Author,
		"version":      p.Version,
		"description":  p.Description,
	}
	for k, v := range pairs {
		if _, err := pdb.Exec(`INSERT INTO project_meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			return err
		}
	}
	return nil
}

func readProjectMeta(pdb *sql.DB) model.ProjectRegistry {
	var p model.ProjectRegistry
	rows, err := pdb.Query(`SELECT key, value FROM project_meta`)
	if err != nil {
		return p
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			continue
		}
		switch k {
		case "name":
			p.Name = v
		case "project_code":
			p.ProjectCode = v
		case "customer":
			p.Customer = v
		case "author":
			p.Author = v
		case "version":
			p.Version = v
		case "description":
			p.Description = v
		}
	}
	return p
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func sanitizeFilename(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return strings.TrimSpace(replacer.Replace(name))
}
