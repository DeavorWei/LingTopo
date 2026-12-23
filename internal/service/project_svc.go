package service

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// ProjectService manages multi-project lifecycle, isolation, cloning, and .ltopo file import/export.
type ProjectService struct {
	globalDB          *sql.DB
	projMgr           *database.ProjectDBManager
	devCenter         *DeviceCenterService
	backupSvc         *BackupService
	projectsDir       string
	exportsDir        string
	fileOperationHook projectFileOperationHook
}

// GetProjectDB resolves the isolated project database through the manager's recovery guard.
func (s *ProjectService) GetProjectDB(projectID string) (*sql.DB, error) {
	return s.projMgr.GetProjectDB(projectID)
}

func NewProjectService(globalDB *sql.DB, projMgr *database.ProjectDBManager, devCenter *DeviceCenterService, projectsDir string) *ProjectService {
	return &ProjectService{
		globalDB:    globalDB,
		projMgr:     projMgr,
		devCenter:   devCenter,
		projectsDir: projectsDir,
	}
}

// SetExportsDir attaches exportsDir so deleted projects also clean up stored export history files.
func (s *ProjectService) SetExportsDir(dir string) {
	s.exportsDir = dir
}

// SetBackupService attaches BackupService for automatic safety backups before destructive project operations.
func (s *ProjectService) SetBackupService(b *BackupService) {
	s.backupSvc = b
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
	if err := rows.Close(); err != nil {
		return nil, err
	}

	for i := range list {
		devices, links, err := s.projMgr.ReadProjectSummary(list[i].ID)
		if err != nil {
			logger.Warn("project_svc", "Read project summary id=%s failed: %v", list[i].ID, err)
			continue
		}
		list[i].DeviceCount, list[i].LinkCount = devices, links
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

	stageDir, err := os.MkdirTemp(s.projectsDir, ".project-stage-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stageDir)
	stagedPath := filepath.Join(stageDir, "new.ltopo")
	pdb, err := database.OpenAndMigrateProjectFile(stagedPath)
	if err != nil {
		return nil, err
	}
	defer pdb.Close()
	if err := writeProjectMeta(pdb, &model.ProjectRegistry{
		ID:          id,
		Name:        req.Name,
		ProjectCode: req.ProjectCode,
		Customer:    req.Customer,
		Author:      req.Author,
		Version:     req.Version,
		Description: req.Description,
	}); err != nil {
		return nil, fmt.Errorf("初始化工程元数据失败: %w", err)
	}
	tbCfg, tbErr := s.GetGlobalTitleBlock()
	if tbErr != nil {
		return nil, fmt.Errorf("读取全局默认图签失败: %w", tbErr)
	}
	if tbCfg != nil {
		if strings.TrimSpace(tbCfg.Designer) == "" {
			tbCfg.Designer = strings.TrimSpace(req.Author)
		}
		tbBytes, err := json.Marshal(tbCfg)
		if err != nil {
			return nil, fmt.Errorf("初始化工程图签失败: %w", err)
		}
		if _, err := pdb.Exec(`INSERT INTO project_meta(key, value) VALUES('settings_title_block_json', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(tbBytes)); err != nil {
			return nil, fmt.Errorf("初始化工程图签失败: %w", err)
		}
	}
	if _, err := pdb.Exec(`INSERT INTO project_meta(key, value) VALUES('settings_setup_completed', '0') ON CONFLICT(key) DO UPDATE SET value=excluded.value`); err != nil {
		return nil, fmt.Errorf("初始化工程设置失败: %w", err)
	}
	if err := errors.Join(database.CheckpointDB(pdb), pdb.Close()); err != nil {
		return nil, fmt.Errorf("保存新工程失败: %w", err)
	}

	meta := *req
	meta.ID = id
	if _, err := s.registerStagedProject(&meta, dbFilename, stagedPath, now, nil); err != nil {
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

	req.ID = id
	now := time.Now().Format("2006-01-02 15:04:05")
	// A single SQLite transaction covers the registry and attached project. Hold
	// the manager lock so restore/delete cannot replace the attached file.
	err = s.projMgr.WithProjectDBFile(id, func(path string) (applyErr error) {
		conn, err := s.globalDB.Conn(context.Background())
		if err != nil {
			return err
		}
		defer conn.Close()
		absPath, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		uriPath := filepath.ToSlash(absPath)
		if !strings.HasPrefix(uriPath, "/") {
			uriPath = "/" + uriPath
		}
		u := url.URL{Scheme: "file", Path: uriPath}
		u.RawQuery = "mode=rw"
		if _, err := conn.ExecContext(context.Background(), `ATTACH DATABASE ? AS project_metadata`, u.String()); err != nil {
			return fmt.Errorf("打开工程元数据失败: %w", err)
		}
		defer func() {
			if _, err := conn.ExecContext(context.Background(), `DETACH DATABASE project_metadata`); err != nil {
				// Do not return a connection with an unexpected attachment to the pool.
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
				applyErr = errors.Join(applyErr, fmt.Errorf("关闭工程元数据连接失败: %w", err))
			}
		}()
		tx, err := conn.BeginTx(context.Background(), nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		result, err := tx.Exec(`UPDATE projects_registry SET
			name=?, project_code=?, customer=?, author=?, version=?, description=?, updated_at=? WHERE id=?`,
			req.Name, req.ProjectCode, req.Customer, req.Author, req.Version, req.Description, now, id)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return fmt.Errorf("更新工程注册记录失败 (更新行数=%d): %w", n, errors.Join(err, fmt.Errorf("工程注册记录不存在或不唯一")))
		}
		for key, value := range projectMetaPairs(req) {
			if _, err := tx.Exec(`INSERT INTO project_metadata.project_meta(key,value) VALUES(?,?)
				ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value); err != nil {
				return fmt.Errorf("更新工程文件元数据失败: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			_, rollbackErr := conn.ExecContext(context.Background(), `ROLLBACK`)
			return errors.Join(err, rollbackErr)
		}
		return nil
	})
	if err != nil {
		return nil, err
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

	newName = strings.TrimSpace(newName)
	if newName == "" {
		newName = src.Name + " (副本)"
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	newID := "prj_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	newFilename := newID + ".ltopo"
	stageDir, err := os.MkdirTemp(s.projectsDir, ".project-stage-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stageDir)
	dstPath := filepath.Join(stageDir, "new.ltopo")
	if err := s.projMgr.SnapshotProject(sourceID, dstPath); err != nil {
		return nil, fmt.Errorf("复制项目实例文件失败: %w", err)
	}
	pdb, err := database.OpenAndMigrateProjectFile(dstPath)
	if err != nil {
		return nil, err
	}
	clonedMeta, metaErr := readProjectMetaChecked(pdb)
	clonedMeta.ID = newID
	clonedMeta.Name = newName
	clonedMeta.Version = emptyFallback(clonedMeta.Version, "v1.0")
	if metaErr == nil {
		metaErr = writeProjectMeta(pdb, &clonedMeta)
	}
	if err := errors.Join(metaErr, database.CheckpointDB(pdb), pdb.Close()); err != nil {
		return nil, fmt.Errorf("初始化克隆工程元数据失败: %w", err)
	}
	if _, err := s.registerStagedProject(&clonedMeta, newFilename, dstPath, now, nil); err != nil {
		return nil, err
	}
	logger.Info("project_svc", "Cloned project %s -> %s (%s)", sourceID, newID, newName)
	return s.GetProject(newID, false)
}

// DeleteProject archives the final state and retains existing backup history.
// SQL failures restore the original file; archive/checkpoint failures abort deletion.
func (s *ProjectService) DeleteProject(id string) error {
	return s.deleteProject(id, true)
}

// Failed starter initialization must not create a deleted-project archive.
func (s *ProjectService) deleteProject(id string, archive bool) error {
	if s.backupSvc != nil {
		// All backup operations acquire this mutex before the manager lock.
		s.backupSvc.mu.Lock()
		defer s.backupSvc.mu.Unlock()
	}
	var p model.ProjectRegistry
	err := s.globalDB.QueryRow("SELECT name, db_filename FROM projects_registry WHERE id=?", id).Scan(&p.Name, &p.DBFilename)
	if err == sql.ErrNoRows {
		return fmt.Errorf("项目不存在: %s", id)
	}
	if err != nil {
		return err
	}
	fullPath := filepath.Join(s.projectsDir, filepath.Base(p.DBFilename))
	// SwapProjectFile checkpoints existing files and cannot handle missing files.
	// Recheck under the file lock before removing an orphan registry entry.
	if _, statErr := os.Stat(fullPath); os.IsNotExist(statErr) {
		return s.projMgr.WithFileOperations(func() error {
			var pending int
			if _, err := s.globalDB.Exec(projectFileJournalDDL); err != nil {
				return err
			}
			if err := s.globalDB.QueryRow("SELECT COUNT(*) FROM project_file_operations WHERE project_id=?", id).Scan(&pending); err != nil {
				return err
			}
			if pending != 0 {
				return fmt.Errorf("工程文件操作尚待恢复: %s", id)
			}
			if _, err := os.Stat(fullPath); !os.IsNotExist(err) {
				return errors.Join(err, fmt.Errorf("工程文件状态已变化，请重试删除: %s", id))
			}
			if err := removeSQLiteSidecars(fullPath); err != nil {
				return err
			}
			_, err := s.globalDB.Exec("DELETE FROM projects_registry WHERE id=?", id)
			return err
		})
	} else if statErr != nil {
		return statErr
	}
	err = s.projMgr.SwapProjectFile(id, func() error {
		if archive && s.backupSvc != nil {
			if err := s.backupSvc.archiveDeletedProjectLocked(id, fullPath); err != nil {
				return err
			}
		}
		return runProjectFileOperation(s.globalDB, id, "delete", fullPath, "", s.fileOperationHook, func(tx *sql.Tx) error {
			result, err := tx.Exec("DELETE FROM projects_registry WHERE id=?", id)
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				return errors.Join(err, fmt.Errorf("删除工程注册记录失败 (更新行数=%d)", n))
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	if s.exportsDir != "" {
		safeHist := sanitizeFilename(filepath.Base(id))
		if safeHist != "" {
			if err := os.RemoveAll(filepath.Join(s.exportsDir, "history", safeHist)); err != nil {
				logger.Warn("project_svc", "Project %s deleted; export history cleanup failed: %v", id, err)
			}
		}
	}
	logger.Info("project_svc", "Deleted project id=%s name=%s", id, p.Name)
	return nil
}

// ExportProjectFile returns an independent consistent SQLite snapshot. The caller
// owns the returned temporary file and must remove it after sending the download.
func (s *ProjectService) ExportProjectFile(id string) (filePath string, downloadName string, err error) {
	p, err := s.GetProject(id, false)
	if err != nil {
		return "", "", err
	}
	tmp, err := os.CreateTemp("", "lingtopo-export-*.ltopo")
	if err != nil {
		return "", "", err
	}
	path := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(path)
		return "", "", err
	}
	if err := s.projMgr.SnapshotProject(id, path); err != nil {
		_ = os.Remove(path)
		return "", "", fmt.Errorf("创建工程导出快照失败: %w", err)
	}
	safeName := sanitizeFilename(p.Name)
	if safeName == "" {
		safeName = p.ID
	}
	return path, safeName + ".ltopo", nil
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
	n, readErr := io.ReadFull(hf, header)
	closeErr := hf.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, fmt.Errorf("读取上传工程文件失败: %w", err)
	}
	if n < 16 || string(header) != "SQLite format 3\x00" {
		return nil, fmt.Errorf("无效的 .ltopo 工程文件（非标准 SQLite3 数据库格式）")
	}

	newID := "prj_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	newFilename := newID + ".ltopo"
	stageDir, err := os.MkdirTemp(s.projectsDir, ".project-stage-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stageDir)
	dstPath := filepath.Join(stageDir, "new.ltopo")
	if err := database.SnapshotSQLiteFile(tempPath, dstPath); err != nil {
		return nil, fmt.Errorf("写入导入项目文件失败: %w", err)
	}
	pdb, err := database.OpenAndMigrateProjectFile(dstPath)
	if err != nil {
		return nil, fmt.Errorf("无效的 .ltopo 工程数据库文件: %w", err)
	}
	defer pdb.Close()

	meta, err := readProjectMetaChecked(pdb)
	if err != nil {
		return nil, fmt.Errorf("读取导入工程元数据失败: %w", err)
	}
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
	if err := writeProjectMeta(pdb, &meta); err != nil {
		return nil, fmt.Errorf("初始化导入工程元数据失败: %w", err)
	}

	var templates []model.DeviceTemplate
	if syncCustom {
		templates, err = s.embeddedTemplatesFromProjectDB(pdb)
		if err != nil {
			return nil, fmt.Errorf("读取导入工程设备模板失败: %w", err)
		}
	}
	if err := errors.Join(database.CheckpointDB(pdb), pdb.Close()); err != nil {
		return nil, fmt.Errorf("保存导入工程失败: %w", err)
	}

	// Catalog changes and registry registration share the committed decision.
	now := time.Now().Format("2006-01-02 15:04:05")
	syncedCount, err := s.registerStagedProject(&meta, newFilename, dstPath, now, templates)
	if err != nil {
		return nil, err
	}
	proj, err := s.GetProject(newID, false)
	if err != nil {
		return nil, err
	}
	logger.Info("project_svc", "Imported .ltopo project id=%s name=%s synced_templates=%d", newID, proj.Name, syncedCount)
	return &ImportProjectResult{Project: proj, SyncedCustomTemplates: syncedCount}, nil
}

func (s *ProjectService) embeddedTemplatesFromProjectDB(pdb *sql.DB) ([]model.DeviceTemplate, error) {
	if s.devCenter == nil {
		return nil, fmt.Errorf("设备中心不可用")
	}
	rows, err := pdb.Query(`SELECT DISTINCT template_snapshot_json FROM project_devices
		WHERE TRIM(template_snapshot_json) != '' AND TRIM(template_snapshot_json) != '{}' ORDER BY template_snapshot_json`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var templates []model.DeviceTemplate
	seen := map[string]bool{}
	for rows.Next() {
		var snapshot string
		if err := rows.Scan(&snapshot); err != nil {
			return nil, err
		}
		var tpl model.DeviceTemplate
		if err := json.Unmarshal([]byte(snapshot), &tpl); err != nil {
			return nil, fmt.Errorf("设备模板快照 JSON 损坏: %w", err)
		}
		if strings.TrimSpace(tpl.Model) == "" {
			return nil, fmt.Errorf("设备模板快照缺少型号")
		}
		key := strings.ToLower(strings.TrimSpace(tpl.Model))
		if seen[key] {
			continue
		}
		seen[key] = true
		existing, err := s.devCenter.FindTemplateByModel(tpl.Model)
		if err != nil {
			return nil, fmt.Errorf("查询设备模板 %q 失败: %w", tpl.Model, err)
		}
		if existing != nil {
			continue
		}
		if err := s.devCenter.normalizeAndValidateTemplate(&tpl, false); err != nil {
			return nil, fmt.Errorf("设备模板 %q 无效: %w", tpl.Model, err)
		}
		templates = append(templates, tpl)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return templates, nil
}

func syncEmbeddedTemplatesTx(tx *sql.Tx, templates []model.DeviceTemplate) (int, error) {
	count := 0
	now := time.Now().Format("2006-01-02 15:04:05")
	for _, tpl := range templates {
		var existingID string
		err := tx.QueryRow("SELECT id FROM device_templates WHERE LOWER(TRIM(model))=LOWER(TRIM(?)) LIMIT 1", tpl.Model).Scan(&existingID)
		if err == nil {
			continue
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
		pgJSON, err := json.Marshal(tpl.PortGroups)
		if err != nil {
			return 0, err
		}
		csJSON, err := json.Marshal(tpl.ChassisSlots)
		if err != nil {
			return 0, err
		}
		id := "custom_dev_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		_, err = tx.Exec(`INSERT INTO device_templates (
			id, vendor, category, form_factor, model, display_name, u_height, power_w, weight_kg, icon_type,
			port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			id, tpl.Vendor, tpl.Category, tpl.FormFactor, tpl.Model, tpl.DisplayName, tpl.UHeight,
			tpl.PowerW, tpl.WeightKg, tpl.IconType, string(pgJSON), string(csJSON), tpl.Remark, now, now)
		if err != nil {
			return 0, err
		}
		count++
	}
	return count, nil
}

func projectMetaPairs(p *model.ProjectRegistry) map[string]string {
	return map[string]string{
		"project_id":   p.ID,
		"name":         p.Name,
		"project_code": p.ProjectCode,
		"customer":     p.Customer,
		"author":       p.Author,
		"version":      p.Version,
		"description":  p.Description,
	}
}

func writeProjectMeta(pdb *sql.DB, p *model.ProjectRegistry) error {
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range projectMetaPairs(p) {
		if _, err := tx.Exec(`INSERT INTO project_meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func readProjectMetaChecked(pdb *sql.DB) (model.ProjectRegistry, error) {
	var p model.ProjectRegistry
	rows, err := pdb.Query(`SELECT key, value FROM project_meta`)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return p, err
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
	return p, rows.Err()
}

func copyFile(src, dst string) error {
	return copyFileAtomic(src, dst)
}

func sanitizeFilename(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return strings.TrimSpace(replacer.Replace(name))
}

// GetProjectSettings reads the explicitly registered locations from project_meta.
// Observed device/cabinet locations are returned separately as non-authoritative UI suggestions.
func (s *ProjectService) GetProjectSettings(projectID string) (*model.ProjectSettings, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	global, err := s.readProjectSettingsGlobalSnapshot()
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	settings, err := s.readProjectSettingsSnapshot(tx, global)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return settings, nil
}

type projectSettingsReader interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

// The caller owns the snapshot so response validation can also precede a write commit.
func (s *ProjectService) readProjectSettingsDB(pdb projectSettingsReader) (*model.ProjectSettings, error) {
	global, err := s.readProjectSettingsGlobalSnapshot()
	if err != nil {
		return nil, err
	}
	return s.readProjectSettingsSnapshot(pdb, global)
}

type projectSettingsGlobalSnapshot struct {
	titleBlock  *model.TitleBlockConfig
	templates   []string
	optics      []string
	titleErr    error
	templateErr error
	opticErr    error
}

// Never call this while holding an engineering database transaction: metadata
// updates acquire globalDB before the engineering database (the opposite order).
func (s *ProjectService) readProjectSettingsGlobalSnapshot() (*projectSettingsGlobalSnapshot, error) {
	global := &projectSettingsGlobalSnapshot{}
	global.titleBlock, global.titleErr = s.GetGlobalTitleBlock()
	global.templates, global.templateErr = queryBuiltinTemplateIDs(s.globalDB)
	global.optics, global.opticErr = queryBuiltinOpticModels(s.globalDB)
	// A broken default must fail only when inherited, not prevent repairing an
	// explicitly configured project which does not use that global value.
	return global, nil
}

func (s *ProjectService) readProjectSettingsSnapshot(pdb projectSettingsReader, global *projectSettingsGlobalSnapshot) (*model.ProjectSettings, error) {
	meta := make(map[string]string)
	rows, err := pdb.Query(`SELECT key, value FROM project_meta WHERE key LIKE 'settings_%'`)
	if err != nil {
		return nil, fmt.Errorf("读取项目设置失败: %w", err)
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return nil, fmt.Errorf("读取项目设置记录失败: %w", err)
		}
		meta[k] = v
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("遍历项目设置失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("关闭项目设置读取失败: %w", err)
	}
	defaultU, err := GetProjectDefaultRackU(pdb)
	if err != nil {
		return nil, err
	}
	settings := &model.ProjectSettings{
		Regions: []string{}, Rooms: []model.ProjectRoomItem{},
		SuggestedRegions: []string{}, SuggestedRooms: []model.ProjectRoomItem{},
		DefaultRegion: strings.TrimSpace(meta["settings_default_region"]),
		DefaultRoom:   strings.TrimSpace(meta["settings_default_room"]),
		DefaultRackU:  defaultU, HealthDisabledRules: []string{},
		HostnameRegex:        strings.TrimSpace(meta["settings_hostname_regex"]),
		MgmtSubnetCIDR:       strings.TrimSpace(meta["settings_mgmt_subnet_cidr"]),
		StandardCableLengths: DefaultStandardCableLengths(),
		DefaultGatewayPolicy: strings.TrimSpace(meta["settings_default_gateway_policy"]),
	}
	if settings.DefaultGatewayPolicy != "last" {
		settings.DefaultGatewayPolicy = "first"
	}
	if raw, exists := meta["settings_enable_vlan_domains"]; exists {
		if parsed, parseErr := strconv.ParseBool(strings.TrimSpace(raw)); parseErr == nil {
			settings.EnableVLANDomains = parsed
		}
	}
	if raw, exists := meta["settings_vlan_ranges_json"]; exists {
		var ranges []model.VLANRangeRule
		if err := decodeProjectSettingsJSON("settings_vlan_ranges_json", raw, &ranges, '['); err != nil {
			return nil, err
		}
		settings.VLANRanges = ranges
	}
	settings.LinkColorRules = model.DefaultLinkColorRulesConfig()
	if raw, exists := meta["settings_link_color_rules_json"]; exists {
		var parsed model.LinkColorRulesConfig
		if err := decodeProjectSettingsJSON("settings_link_color_rules_json", raw, &parsed, '{'); err != nil {
			return nil, err
		}
		// Stored legacy configs may still carry removed condition types; drop only
		// the now-invalid rules so the project keeps loading with the valid ones.
		sanitized := model.SanitizeLegacyLinkColorRulesConfig(parsed)
		normalized, err := model.NormalizeLinkColorRulesConfig(sanitized)
		if err != nil {
			return nil, fmt.Errorf("settings_link_color_rules_json 无效: %w", err)
		}
		settings.LinkColorRules = normalized
	}
	if raw, exists := meta["settings_tag_colors_json"]; exists {
		settings.TagColors, err = decodeDeviceTagColors(raw)
		if err != nil {
			return nil, err
		}
	}
	if raw, exists := meta["settings_auto_round_cable_length"]; exists {
		settings.AutoRoundCableLength, err = strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("settings_auto_round_cable_length 不是有效布尔值: %w", err)
		}
	}
	if raw, exists := meta["settings_standard_cable_lengths_json"]; exists {
		var parsed map[string][]float64
		if err := decodeProjectSettingsJSON("settings_standard_cable_lengths_json", raw, &parsed, '{'); err != nil {
			return nil, err
		}
		if err := validateProjectStandardCableLengths(parsed); err != nil {
			return nil, err
		}
		for k, v := range parsed {
			settings.StandardCableLengths[k] = v
		}
	}
	if raw, exists := meta["settings_health_disabled_rules_json"]; exists {
		if err := decodeProjectSettingsJSON("settings_health_disabled_rules_json", raw, &settings.HealthDisabledRules, '['); err != nil {
			return nil, err
		}
		for _, rule := range settings.HealthDisabledRules {
			if strings.TrimSpace(rule) == "" {
				return nil, fmt.Errorf("settings_health_disabled_rules_json 包含空规则")
			}
		}
	}
	if raw, exists := meta["settings_regions_json"]; exists {
		if err := decodeProjectSettingsJSON("settings_regions_json", raw, &settings.Regions, '['); err != nil {
			return nil, err
		}
	}
	if raw, exists := meta["settings_rooms_json"]; exists {
		if err := decodeProjectSettingsJSON("settings_rooms_json", raw, &settings.Rooms, '['); err != nil {
			return nil, err
		}
	}
	if raw, exists := meta["settings_title_block_json"]; exists {
		if err := decodeProjectSettingsJSON("settings_title_block_json", raw, &settings.TitleBlock, '{'); err != nil {
			return nil, err
		}
		cleaned, err := sanitizeTitleBlockConfig(settings.TitleBlock)
		if err != nil {
			return nil, fmt.Errorf("项目图签配置无效: %w", err)
		}
		settings.TitleBlock = cleaned
	} else {
		if global.titleErr != nil {
			return nil, fmt.Errorf("继承全局默认图签失败: %w", global.titleErr)
		}
		globalTB := global.titleBlock
		if globalTB == nil {
			return nil, fmt.Errorf("继承全局默认图签失败: 返回空配置")
		}
		settings.TitleBlock = *globalTB
	}

	scope, err := LoadProjectCatalogScope(pdb, nil)
	if err != nil {
		return nil, err
	}
	if !scope.TemplateScopeRestricted {
		if global.templateErr != nil {
			return nil, fmt.Errorf("读取内置设备型号清单失败: %w", global.templateErr)
		}
		scope.AllowedTemplateIDs = global.templates
	}
	if !scope.OpticScopeRestricted {
		if global.opticErr != nil {
			return nil, fmt.Errorf("读取内置光模块清单失败: %w", global.opticErr)
		}
		scope.AllowedOpticModels = global.optics
	}
	settings.AllowedTemplateIDs = scope.AllowedTemplateIDs
	settings.AllowedOpticModels = scope.AllowedOpticModels
	settings.TemplateScopeRestricted = scope.TemplateScopeRestricted
	settings.OpticScopeRestricted = scope.OpticScopeRestricted

	// Normalize only explicit entries. Nothing observed below may register a location.
	regions := []string{}
	regionSet := make(map[string]bool)
	for _, region := range settings.Regions {
		region = strings.TrimSpace(region)
		if region == "" {
			return nil, fmt.Errorf("settings_regions_json 包含空区域名称")
		}
		if !regionSet[region] {
			regionSet[region] = true
			regions = append(regions, region)
		}
	}
	rooms := []model.ProjectRoomItem{}
	type roomKey struct{ region, name string }
	roomSet := make(map[roomKey]bool)
	for _, room := range settings.Rooms {
		room.Name, room.Region, room.Remark = strings.TrimSpace(room.Name), strings.TrimSpace(room.Region), strings.TrimSpace(room.Remark)
		if room.Name == "" {
			return nil, fmt.Errorf("settings_rooms_json 包含空机房名称")
		}
		key := roomKey{room.Region, room.Name}
		if !roomSet[key] {
			roomSet[key] = true
			rooms = append(rooms, room)
		}
	}
	settings.Regions, settings.Rooms = regions, rooms
	settings.SuggestedRegions = append(settings.SuggestedRegions, regions...)
	settings.SuggestedRooms = append(settings.SuggestedRooms, rooms...)
	addSuggestion := func(region, name string) {
		region, name = strings.TrimSpace(region), strings.TrimSpace(name)
		if region != "" && region != "默认区域" && !regionSet[region] {
			regionSet[region] = true
			settings.SuggestedRegions = append(settings.SuggestedRegions, region)
		}
		key := roomKey{region, name}
		if name != "" && !roomSet[key] {
			roomSet[key] = true
			settings.SuggestedRooms = append(settings.SuggestedRooms, model.ProjectRoomItem{Name: name, Region: region})
		}
	}
	for _, room := range rooms {
		addSuggestion(room.Region, room.Name)
	}
	for _, source := range []struct{ name, query string }{
		{"设备", `SELECT DISTINCT TRIM(region), TRIM(room) FROM project_devices WHERE TRIM(region) != '' OR TRIM(room) != '' ORDER BY 1, 2`},
		{"机柜", `SELECT DISTINCT TRIM(region), TRIM(room) FROM project_cabinets WHERE TRIM(region) != '' OR TRIM(room) != '' ORDER BY 1, 2`},
	} {
		locationRows, err := pdb.Query(source.query)
		if err != nil {
			return nil, fmt.Errorf("读取%s位置建议失败: %w", source.name, err)
		}
		for locationRows.Next() {
			var region, room string
			if err := locationRows.Scan(&region, &room); err != nil {
				locationRows.Close()
				return nil, fmt.Errorf("读取%s位置建议记录失败: %w", source.name, err)
			}
			addSuggestion(region, room)
		}
		if err := locationRows.Err(); err != nil {
			locationRows.Close()
			return nil, fmt.Errorf("遍历%s位置建议失败: %w", source.name, err)
		}
		if err := locationRows.Close(); err != nil {
			return nil, fmt.Errorf("关闭%s位置建议读取失败: %w", source.name, err)
		}
	}
	if raw, exists := meta["settings_setup_completed"]; exists {
		settings.SetupCompleted, err = strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("settings_setup_completed 不是有效布尔值: %w", err)
		}
	} else {
		var devCount int
		if err := pdb.QueryRow(`SELECT COUNT(*) FROM project_devices`).Scan(&devCount); err != nil {
			return nil, fmt.Errorf("读取项目初始化状态失败: %w", err)
		}
		settings.SetupCompleted = devCount > 0 || len(regions) > 0 || len(rooms) > 0
	}
	return settings, nil
}

// Persisted JSON settings must have the expected root and must not contain nulls.
// In particular, null/partial arrays must never be mistaken for an empty registry.
func decodeProjectSettingsJSON(key, raw string, out any, root byte) error {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw[0] != root {
		return fmt.Errorf("项目设置 %s 的 JSON 结构无效", key)
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return fmt.Errorf("解析项目设置 %s 失败: %w", key, err)
	}
	var containsNull func(any) bool
	containsNull = func(value any) bool {
		switch v := value.(type) {
		case nil:
			return true
		case []any:
			for _, item := range v {
				if containsNull(item) {
					return true
				}
			}
		case map[string]any:
			for _, item := range v {
				if containsNull(item) {
					return true
				}
			}
		}
		return false
	}
	if containsNull(value) {
		return fmt.Errorf("项目设置 %s 的 JSON 包含无效 null", key)
	}
	if err := json.Unmarshal([]byte(raw), out); err != nil {
		return fmt.Errorf("解析项目设置 %s 结构失败: %w", key, err)
	}
	return nil
}

func validateProjectStandardCableLengths(lengths map[string][]float64) error {
	for kind, values := range lengths {
		if strings.TrimSpace(kind) == "" || len(values) == 0 {
			return fmt.Errorf("settings_standard_cable_lengths_json 包含空介质类别或空长度列表")
		}
		for _, value := range values {
			if !(value > 0) {
				return fmt.Errorf("settings_standard_cable_lengths_json 中 %s 的长度必须为正数", kind)
			}
		}
	}
	if _, err := json.Marshal(lengths); err != nil {
		return fmt.Errorf("settings_standard_cable_lengths_json 包含无效长度: %w", err)
	}
	return nil
}

// UpdateProjectSettings persists project-level region/room definitions and cascades renames to devices, cabinets, and links.
func (s *ProjectService) UpdateProjectSettings(projectID string, req model.UpdateProjectSettingsRequest) (*model.ProjectSettings, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	global, err := s.readProjectSettingsGlobalSnapshot()
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Retain omitted metadata by not writing it. Decode a retained registry only
	// when an explicitly supplied default needs validation against that registry.
	// Reading all old settings here would prevent explicit repairs of bad JSON.
	for _, registry := range []struct {
		field, defaultField, key string
		out                      any
	}{
		{"regions", "default_region", "settings_regions_json", &req.Regions},
		{"rooms", "default_room", "settings_rooms_json", &req.Rooms},
	} {
		if req.HasField(registry.field) || !req.HasField(registry.defaultField) {
			continue
		}
		var raw string
		err := tx.QueryRow("SELECT value FROM project_meta WHERE key=?", registry.key).Scan(&raw)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if err == nil {
			if err := decodeProjectSettingsJSON(registry.key, raw, registry.out, '['); err != nil {
				return nil, err
			}
		}
	}
	tagColors, err := normalizeDeviceTagColors(req.TagColors)
	if err != nil {
		return nil, err
	}

	regionSet := make(map[string]bool)
	regions := []string{}
	addRegion := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" || regionSet[r] {
			return
		}
		regionSet[r] = true
		regions = append(regions, r)
	}
	for _, r := range req.Regions {
		addRegion(r)
	}

	type roomKey struct{ region, name string }
	roomSet := make(map[roomKey]bool)
	roomNames := make(map[string]bool)
	rooms := []model.ProjectRoomItem{}
	for _, rm := range req.Rooms {
		name := strings.TrimSpace(rm.Name)
		reg := strings.TrimSpace(rm.Region)
		key := roomKey{reg, name}
		if name == "" || roomSet[key] {
			continue
		}
		if reg != "" {
			addRegion(reg)
		}
		roomSet[key] = true
		roomNames[name] = true
		rooms = append(rooms, model.ProjectRoomItem{
			Name:   name,
			Region: reg,
			Remark: strings.TrimSpace(rm.Remark),
		})
	}

	defaultRegion := strings.TrimSpace(req.DefaultRegion)
	if defaultRegion != "" && !regionSet[defaultRegion] {
		defaultRegion = ""
	}
	defaultRoom := strings.TrimSpace(req.DefaultRoom)
	if defaultRoom != "" && !roomNames[defaultRoom] {
		defaultRoom = ""
	}

	if req.DefaultRackU != 0 {
		if err := ValidateRackU(req.DefaultRackU); err != nil {
			return nil, err
		}
	}
	if err := validateProjectStandardCableLengths(req.StandardCableLengths); err != nil {
		return nil, err
	}

	oldDefaultRackU, err := GetProjectDefaultRackU(tx)
	if err != nil {
		return nil, err
	}
	targetRackU := req.DefaultRackU
	if targetRackU == 0 {
		targetRackU = oldDefaultRackU
	}

	if req.ApplyRackUToAll || (req.DefaultRackU > 0 && targetRackU != oldDefaultRackU) {
		if _, err := BatchUpdateProjectRackUSmartTx(tx, oldDefaultRackU, targetRackU, req.ApplyRackUToAll); err != nil {
			return nil, err
		}
	}

	var mediaWarnings []string
	now := time.Now().Format("2006-01-02 15:04:05")

	regionRenameKeys := make([]string, 0, len(req.RegionRenames))
	for oldName := range req.RegionRenames {
		regionRenameKeys = append(regionRenameKeys, oldName)
	}
	sort.Strings(regionRenameKeys)
	for _, oldName := range regionRenameKeys {
		newName := req.RegionRenames[oldName]
		oldClean := strings.TrimSpace(oldName)
		newClean := strings.TrimSpace(newName)
		if oldClean == "" || newClean == "" || oldClean == newClean {
			continue
		}
		if _, warns, cErr := CascadeSpaceRelocateTx(tx, SpaceRelocateOp{
			Kind:      "region",
			OldRegion: oldClean,
			NewRegion: newClean,
		}, now); cErr != nil {
			return nil, cErr
		} else if len(warns) > 0 {
			mediaWarnings = append(mediaWarnings, warns...)
		}
	}

	roomRenameKeys := make([]string, 0, len(req.RoomRenames))
	for oldName := range req.RoomRenames {
		roomRenameKeys = append(roomRenameKeys, oldName)
	}
	sort.Strings(roomRenameKeys)
	for _, oldName := range roomRenameKeys {
		newName := req.RoomRenames[oldName]
		oldClean := strings.TrimSpace(oldName)
		newClean := strings.TrimSpace(newName)
		if oldClean == "" || newClean == "" || oldClean == newClean {
			continue
		}
		if _, warns, cErr := CascadeSpaceRelocateTx(tx, SpaceRelocateOp{
			Kind:    "room",
			OldRoom: oldClean,
			NewRoom: newClean,
		}, now); cErr != nil {
			return nil, cErr
		} else if len(warns) > 0 {
			mediaWarnings = append(mediaWarnings, warns...)
		}
	}

	regionsJSON, _ := json.Marshal(regions)
	roomsJSON, _ := json.Marshal(rooms)
	disabledRules := append([]string{}, req.HealthDisabledRules...)
	for _, rule := range disabledRules {
		if strings.TrimSpace(rule) == "" {
			return nil, fmt.Errorf("禁用自检规则不能为空")
		}
	}
	disabledRulesJSON, err := json.Marshal(disabledRules)
	if err != nil {
		return nil, fmt.Errorf("编码禁用自检规则失败: %w", err)
	}
	stdLengths := DefaultStandardCableLengths()
	for k, v := range req.StandardCableLengths {
		if len(v) > 0 {
			stdLengths[k] = v
		}
	}
	stdLengthsJSON, err := json.Marshal(stdLengths)
	if err != nil {
		return nil, fmt.Errorf("编码标准线长失败: %w", err)
	}
	autoRoundStr := "0"
	if req.AutoRoundCableLength {
		autoRoundStr = "1"
	}
	setupStr := "0"
	if req.SetupCompleted {
		setupStr = "1"
	}

	pairs := map[string]string{
		"settings_regions_json":                string(regionsJSON),
		"settings_rooms_json":                  string(roomsJSON),
		"settings_default_region":              defaultRegion,
		"settings_default_room":                defaultRoom,
		"settings_default_rack_u":              strconv.Itoa(targetRackU),
		"settings_setup_completed":             setupStr,
		"settings_health_disabled_rules_json":  string(disabledRulesJSON),
		"settings_hostname_regex":              strings.TrimSpace(req.HostnameRegex),
		"settings_mgmt_subnet_cidr":            strings.TrimSpace(req.MgmtSubnetCIDR),
		"settings_auto_round_cable_length":     autoRoundStr,
		"settings_standard_cable_lengths_json": string(stdLengthsJSON),
	}
	if tagColors != nil {
		encoded, err := json.Marshal(tagColors)
		if err != nil {
			return nil, err
		}
		pairs["settings_tag_colors_json"] = string(encoded)
	}
	if req.LinkColorRules != nil {
		normalized, err := model.NormalizeLinkColorRulesConfig(*req.LinkColorRules)
		if err != nil {
			return nil, fmt.Errorf("染色规则无效: %w", err)
		}
		encoded, err := json.Marshal(normalized)
		if err != nil {
			return nil, fmt.Errorf("编码染色规则失败: %w", err)
		}
		pairs["settings_link_color_rules_json"] = string(encoded)
	}
	if req.TitleBlock != nil {
		cleanTB, err := sanitizeTitleBlockConfig(*req.TitleBlock)
		if err != nil {
			return nil, err
		}
		tbBytes, err := json.Marshal(cleanTB)
		if err != nil {
			return nil, fmt.Errorf("编码项目图签失败: %w", err)
		}
		pairs["settings_title_block_json"] = string(tbBytes)
	}
	if req.DefaultGatewayPolicy != nil {
		policy := strings.ToLower(strings.TrimSpace(*req.DefaultGatewayPolicy))
		if policy != "last" {
			policy = "first"
		}
		pairs["settings_default_gateway_policy"] = policy
	}
	if req.EnableVLANDomains != nil {
		pairs["settings_enable_vlan_domains"] = strconv.FormatBool(*req.EnableVLANDomains)
	}
	if req.VLANRanges != nil {
		rangesBytes, err := json.Marshal(*req.VLANRanges)
		if err != nil {
			return nil, fmt.Errorf("编码 VLAN 号段规则失败: %w", err)
		}
		pairs["settings_vlan_ranges_json"] = string(rangesBytes)
	}
	for key, field := range map[string]string{
		"settings_regions_json": "regions", "settings_rooms_json": "rooms",
		"settings_default_region": "default_region", "settings_default_room": "default_room",
		"settings_default_rack_u": "default_rack_u", "settings_setup_completed": "setup_completed",
		"settings_health_disabled_rules_json": "health_disabled_rules", "settings_hostname_regex": "hostname_regex",
		"settings_mgmt_subnet_cidr": "mgmt_subnet_cidr", "settings_auto_round_cable_length": "auto_round_cable_length",
		"settings_standard_cable_lengths_json": "standard_cable_lengths",
	} {
		if !req.HasField(field) {
			delete(pairs, key)
		}
	}
	if req.ResetTemplateScope {
		if _, err := tx.Exec(`DELETE FROM project_meta WHERE key = ?`, metaKeyAllowedTemplateIDs); err != nil {
			return nil, err
		}
	} else if req.AllowedTemplateIDs != nil {
		norm, err := NormalizeStringListSetting(*req.AllowedTemplateIDs, "allowed_template_ids")
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(norm)
		if err != nil {
			return nil, fmt.Errorf("编码项目允许设备型号失败: %w", err)
		}
		pairs[metaKeyAllowedTemplateIDs] = string(b)
	}
	if req.ResetOpticScope {
		if _, err := tx.Exec(`DELETE FROM project_meta WHERE key = ?`, metaKeyAllowedOpticModels); err != nil {
			return nil, err
		}
	} else if req.AllowedOpticModels != nil {
		norm, err := NormalizeStringListSetting(*req.AllowedOpticModels, "allowed_optic_models")
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(norm)
		if err != nil {
			return nil, fmt.Errorf("编码项目允许光模块失败: %w", err)
		}
		pairs[metaKeyAllowedOpticModels] = string(b)
	}
	for k, v := range pairs {
		if _, err := tx.Exec(`INSERT INTO project_meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			return nil, err
		}
	}

	// Validate every retained setting and build the exact response before committing.
	// A damaged inherited/retained title block must roll back capacity and location writes.
	res, err := s.readProjectSettingsSnapshot(tx, global)
	if err != nil {
		return nil, err
	}
	res.MediaWarnings = mediaWarnings
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	logger.Info("project_svc", "Updated project settings proj=%s regions=%d rooms=%d setup_completed=%s",
		projectID, len(regions), len(rooms), setupStr)
	return res, nil
}

func isSafeRasterLogoDataURL(s string) bool {
	return validateRasterLogoDataURL(strings.TrimSpace(s)) == nil
}

const maxTitleBlockLogoBytes = 4 << 20

func validateRasterLogoDataURL(raw string) error {
	header, encoded, ok := strings.Cut(raw, ",")
	format := ""
	switch header {
	case "data:image/png;base64":
		format = "png"
	case "data:image/jpeg;base64":
		format = "jpeg"
	case "data:image/webp;base64":
		format = "webp"
	}
	if !ok || format == "" || len(encoded) > base64.StdEncoding.EncodedLen(maxTitleBlockLogoBytes) {
		return fmt.Errorf("图签 Logo 必须为不超过 4 MiB 的 PNG、JPEG 或 WebP Base64 Data URL")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(data) == 0 || len(data) > maxTitleBlockLogoBytes {
		return fmt.Errorf("图签 Logo 的 Base64 图片数据无效")
	}
	cfg, actual, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || actual != format {
		return fmt.Errorf("图签 Logo 图片无效或与 MIME 不符")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 4096 || cfg.Height > 4096 || int64(cfg.Width)*int64(cfg.Height) > 16_000_000 {
		return fmt.Errorf("图签 Logo 尺寸不得超过 4096×4096 或 1600 万像素")
	}
	return nil
}

// Register a bounded WebP config reader without introducing a new dependency.
// Like the standard PNG/JPEG DecodeConfig paths, this checks image headers rather
// than allocating/decoding pixels. Both VP8 and VP8L frame headers are supported.
func init() {
	image.RegisterFormat("webp", "RIFF????WEBP", func(io.Reader) (image.Image, error) {
		return nil, fmt.Errorf("WebP 仅支持读取图片配置")
	}, decodeTitleBlockWebPConfig)
}

func decodeTitleBlockWebPConfig(r io.Reader) (image.Config, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxTitleBlockLogoBytes+1))
	invalid := fmt.Errorf("无效的 WebP 图片头")
	if err != nil {
		return image.Config{}, err
	}
	if len(data) < 20 || len(data) > maxTitleBlockLogoBytes || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" || uint64(binary.LittleEndian.Uint32(data[4:8]))+8 != uint64(len(data)) {
		return image.Config{}, invalid
	}
	var width, height int
	var canvasW, canvasH int
	for pos := 12; pos < len(data); {
		if len(data)-pos < 8 {
			return image.Config{}, invalid
		}
		size := uint64(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		end := uint64(pos) + 8 + size
		if end+(size&1) > uint64(len(data)) {
			return image.Config{}, invalid
		}
		chunk := data[pos+8 : int(end)]
		switch string(data[pos : pos+4]) {
		case "VP8X":
			if len(chunk) != 10 || chunk[0]&0xc3 != 0 || chunk[1] != 0 || chunk[2] != 0 || chunk[3] != 0 {
				return image.Config{}, invalid
			}
			canvasW = 1 + int(chunk[4]) + int(chunk[5])<<8 + int(chunk[6])<<16
			canvasH = 1 + int(chunk[7]) + int(chunk[8])<<8 + int(chunk[9])<<16
		case "VP8 ":
			if len(chunk) < 10 || chunk[0]&1 != 0 || !bytes.Equal(chunk[3:6], []byte{0x9d, 0x01, 0x2a}) || width != 0 {
				return image.Config{}, invalid
			}
			width = int(binary.LittleEndian.Uint16(chunk[6:8]) & 0x3fff)
			height = int(binary.LittleEndian.Uint16(chunk[8:10]) & 0x3fff)
		case "VP8L":
			if len(chunk) < 5 || chunk[0] != 0x2f || chunk[4]&0xe0 != 0 || width != 0 {
				return image.Config{}, invalid
			}
			bits := binary.LittleEndian.Uint32(chunk[1:5])
			width, height = int(bits&0x3fff)+1, int((bits>>14)&0x3fff)+1
		}
		pos = int(end + (size & 1))
	}
	if width <= 0 || height <= 0 || (canvasW != 0 && (width != canvasW || height != canvasH)) {
		return image.Config{}, invalid
	}
	return image.Config{ColorModel: color.NRGBAModel, Width: width, Height: height}, nil
}

func sanitizeTitleBlockConfig(cfg model.TitleBlockConfig) (model.TitleBlockConfig, error) {
	logo := strings.TrimSpace(cfg.LogoDataURL)
	if logo != "" {
		if err := validateRasterLogoDataURL(logo); err != nil {
			return model.TitleBlockConfig{}, err
		}
	}
	return model.TitleBlockConfig{
		Company:      strings.TrimSpace(cfg.Company),
		LogoDataURL:  logo,
		DrawingTitle: strings.TrimSpace(cfg.DrawingTitle),
		DrawingNo:    strings.TrimSpace(cfg.DrawingNo),
		Designer:     strings.TrimSpace(cfg.Designer),
		Reviewer:     strings.TrimSpace(cfg.Reviewer),
		Approver:     strings.TrimSpace(cfg.Approver),
		Date:         strings.TrimSpace(cfg.Date),
	}, nil
}

// GetGlobalTitleBlock reads the global default title block configuration (A6) from global_meta.
func (s *ProjectService) GetGlobalTitleBlock() (*model.TitleBlockConfig, error) {
	var raw string
	err := s.globalDB.QueryRow(`SELECT value FROM global_meta WHERE key='default_title_block_json'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return &model.TitleBlockConfig{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取全局默认图签失败: %w", err)
	}
	var cfg model.TitleBlockConfig
	if err := decodeProjectSettingsJSON("default_title_block_json", raw, &cfg, '{'); err != nil {
		return nil, fmt.Errorf("全局默认图签无效: %w", err)
	}
	cleaned, err := sanitizeTitleBlockConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &cleaned, nil
}

// SaveGlobalTitleBlock persists the global default title block configuration (A6) in global_meta.
func (s *ProjectService) SaveGlobalTitleBlock(cfg model.TitleBlockConfig) (*model.TitleBlockConfig, error) {
	cleaned, err := sanitizeTitleBlockConfig(cfg)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(cleaned)
	if err != nil {
		return nil, err
	}
	if _, err := s.globalDB.Exec(`
		INSERT INTO global_meta(key, value) VALUES('default_title_block_json', ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value
	`, string(b)); err != nil {
		return nil, fmt.Errorf("保存全局默认图签失败: %w", err)
	}
	return &cleaned, nil
}
