package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	globalDB    *sql.DB
	projMgr     *database.ProjectDBManager
	devCenter   *DeviceCenterService
	backupSvc   *BackupService
	projectsDir string
	exportsDir  string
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
	if tbCfg, tbErr := s.GetGlobalTitleBlock(); tbErr == nil && tbCfg != nil {
		if strings.TrimSpace(tbCfg.Designer) == "" {
			tbCfg.Designer = strings.TrimSpace(req.Author)
		}
		if tbBytes, mErr := json.Marshal(tbCfg); mErr == nil {
			_, _ = pdb.Exec(`INSERT INTO project_meta(key, value) VALUES('settings_title_block_json', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(tbBytes))
		}
	}
	_, _ = pdb.Exec(`INSERT INTO project_meta(key, value) VALUES('settings_setup_completed', '0') ON CONFLICT(key) DO UPDATE SET value=excluded.value`)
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

// DeleteProject safely closes the project's SQLite file handle, archives a safety backup, and removes its .ltopo file and registry row.
func (s *ProjectService) DeleteProject(id string) error {
	p, err := s.GetProject(id, false)
	if err != nil {
		return err
	}
	_ = s.projMgr.CloseProject(id)

	fullPath := filepath.Join(s.projectsDir, filepath.Base(p.DBFilename))
	if s.backupSvc != nil {
		s.backupSvc.ArchiveDeletedProject(id, fullPath)
	}
	_, err = s.globalDB.Exec(`DELETE FROM projects_registry WHERE id = ?`, id)
	if err != nil {
		return err
	}

	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(fullPath + suffix)
	}
	if s.exportsDir != "" {
		safeHist := sanitizeFilename(filepath.Base(id))
		if safeHist != "" {
			_ = os.RemoveAll(filepath.Join(s.exportsDir, "history", safeHist))
		}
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
	return copyFileAtomic(src, dst)
}

func sanitizeFilename(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return strings.TrimSpace(replacer.Replace(name))
}

// GetProjectSettings reads project-level region/room settings from project_meta and merges any locations already used by devices/cabinets.
func (s *ProjectService) GetProjectSettings(projectID string) (*model.ProjectSettings, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	meta := make(map[string]string)
	rows, err := pdb.Query(`SELECT key, value FROM project_meta WHERE key LIKE 'settings_%'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			meta[k] = v
		}
	}
	rows.Close()

	settings := &model.ProjectSettings{
		Regions:              []string{},
		Rooms:                []model.ProjectRoomItem{},
		DefaultRegion:        strings.TrimSpace(meta["settings_default_region"]),
		DefaultRoom:          strings.TrimSpace(meta["settings_default_room"]),
		DefaultRackU:         GetProjectDefaultRackU(pdb),
		HealthDisabledRules:  []string{},
		HostnameRegex:        strings.TrimSpace(meta["settings_hostname_regex"]),
		MgmtSubnetCIDR:       strings.TrimSpace(meta["settings_mgmt_subnet_cidr"]),
		AutoRoundCableLength: meta["settings_auto_round_cable_length"] == "1" || strings.EqualFold(meta["settings_auto_round_cable_length"], "true"),
		StandardCableLengths: DefaultStandardCableLengths(),
	}

	if raw := strings.TrimSpace(meta["settings_standard_cable_lengths_json"]); raw != "" {
		var parsed map[string][]float64
		if json.Unmarshal([]byte(raw), &parsed) == nil && len(parsed) > 0 {
			for k, v := range parsed {
				if len(v) > 0 {
					settings.StandardCableLengths[k] = v
				}
			}
		}
	}
	if raw := strings.TrimSpace(meta["settings_health_disabled_rules_json"]); raw != "" {
		_ = json.Unmarshal([]byte(raw), &settings.HealthDisabledRules)
	}
	if settings.HealthDisabledRules == nil {
		settings.HealthDisabledRules = []string{}
	}
	if raw := strings.TrimSpace(meta["settings_regions_json"]); raw != "" {
		_ = json.Unmarshal([]byte(raw), &settings.Regions)
	}
	if raw := strings.TrimSpace(meta["settings_rooms_json"]); raw != "" {
		_ = json.Unmarshal([]byte(raw), &settings.Rooms)
	}
	if rawTB := strings.TrimSpace(meta["settings_title_block_json"]); rawTB != "" {
		var tb model.TitleBlockConfig
		if json.Unmarshal([]byte(rawTB), &tb) == nil {
			settings.TitleBlock = tb
		}
	} else {
		if globalTB, tbErr := s.GetGlobalTitleBlock(); tbErr == nil && globalTB != nil {
			settings.TitleBlock = *globalTB
		}
	}

	regionSet := make(map[string]bool)
	var cleanRegions []string
	addRegion := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" || r == "默认区域" || regionSet[r] {
			return
		}
		regionSet[r] = true
		cleanRegions = append(cleanRegions, r)
	}
	for _, r := range settings.Regions {
		addRegion(r)
	}

	roomSet := make(map[string]bool)
	var cleanRooms []model.ProjectRoomItem
	addRoom := func(name, region, remark string) {
		name = strings.TrimSpace(name)
		region = strings.TrimSpace(region)
		if region == "默认区域" {
			region = ""
		}
		if name == "" || roomSet[name] {
			return
		}
		roomSet[name] = true
		if region != "" {
			addRegion(region)
		}
		cleanRooms = append(cleanRooms, model.ProjectRoomItem{
			Name:   name,
			Region: region,
			Remark: strings.TrimSpace(remark),
		})
	}
	for _, rm := range settings.Rooms {
		addRoom(rm.Name, rm.Region, rm.Remark)
	}

	// Merge distinct regions/rooms already present on devices or cabinets
	dRows, err := pdb.Query(`SELECT DISTINCT TRIM(region), TRIM(room) FROM project_devices WHERE TRIM(region) != '' OR TRIM(room) != ''`)
	if err == nil {
		for dRows.Next() {
			var reg, rm string
			if dRows.Scan(&reg, &rm) == nil {
				addRegion(reg)
				if rm != "" {
					addRoom(rm, reg, "")
				}
			}
		}
		dRows.Close()
	}
	cRows, err := pdb.Query(`SELECT DISTINCT TRIM(region), TRIM(room) FROM project_cabinets WHERE TRIM(region) != '' OR TRIM(room) != ''`)
	if err == nil {
		for cRows.Next() {
			var reg, rm string
			if cRows.Scan(&reg, &rm) == nil {
				addRegion(reg)
				if rm != "" {
					addRoom(rm, reg, "")
				}
			}
		}
		cRows.Close()
	}

	if cleanRegions == nil {
		cleanRegions = []string{}
	}
	if cleanRooms == nil {
		cleanRooms = []model.ProjectRoomItem{}
	}
	settings.Regions = cleanRegions
	settings.Rooms = cleanRooms

	if rawFlag, exists := meta["settings_setup_completed"]; exists {
		settings.SetupCompleted = rawFlag == "1" || strings.EqualFold(rawFlag, "true")
	} else {
		var devCount int
		_ = pdb.QueryRow(`SELECT COUNT(*) FROM project_devices`).Scan(&devCount)
		settings.SetupCompleted = devCount > 0 || len(cleanRegions) > 0 || len(cleanRooms) > 0
	}

	return settings, nil
}

// UpdateProjectSettings persists project-level region/room definitions and cascades renames to devices, cabinets, and links.
func (s *ProjectService) UpdateProjectSettings(projectID string, req model.UpdateProjectSettingsRequest) (*model.ProjectSettings, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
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

	roomSet := make(map[string]bool)
	rooms := []model.ProjectRoomItem{}
	for _, rm := range req.Rooms {
		name := strings.TrimSpace(rm.Name)
		if name == "" || roomSet[name] {
			continue
		}
		reg := strings.TrimSpace(rm.Region)
		if reg != "" {
			addRegion(reg)
		}
		roomSet[name] = true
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
	if defaultRoom != "" && !roomSet[defaultRoom] {
		defaultRoom = ""
	}

	oldDefaultRackU := GetProjectDefaultRackU(pdb)
	targetRackU := req.DefaultRackU
	if targetRackU <= 0 {
		targetRackU = oldDefaultRackU
	} else if err := ValidateRackU(targetRackU); err != nil {
		return nil, err
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if req.ApplyRackUToAll || (req.DefaultRackU > 0 && targetRackU != oldDefaultRackU) {
		if _, err := BatchUpdateProjectRackUSmartTx(tx, oldDefaultRackU, targetRackU, req.ApplyRackUToAll); err != nil {
			return nil, err
		}
	}

	renamed := false
	now := time.Now().Format("2006-01-02 15:04:05")

	for oldName, newName := range req.RegionRenames {
		oldClean := strings.TrimSpace(oldName)
		newClean := strings.TrimSpace(newName)
		if oldClean == "" || newClean == "" || oldClean == newClean {
			continue
		}
		renamed = true
		if _, err := tx.Exec(`UPDATE project_devices SET region = ?, updated_at = ? WHERE TRIM(region) = ?`, newClean, now, oldClean); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`UPDATE OR IGNORE project_cabinets SET region = ? WHERE TRIM(region) = ?`, newClean, oldClean); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM project_cabinets WHERE TRIM(region) = ?`, oldClean); err != nil {
			return nil, err
		}
	}

	for oldName, newName := range req.RoomRenames {
		oldClean := strings.TrimSpace(oldName)
		newClean := strings.TrimSpace(newName)
		if oldClean == "" || newClean == "" || oldClean == newClean {
			continue
		}
		renamed = true
		if _, err := tx.Exec(`UPDATE project_devices SET room = ?, updated_at = ? WHERE TRIM(room) = ?`, newClean, now, oldClean); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`UPDATE OR IGNORE project_cabinets SET room = ? WHERE TRIM(room) = ?`, newClean, oldClean); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM project_cabinets WHERE TRIM(room) = ?`, oldClean); err != nil {
			return nil, err
		}
	}

	var mediaWarnings []string
	if renamed {
		var wErr error
		mediaWarnings, wErr = RecalculateAllLinksSpaceTx(tx, now)
		if wErr != nil {
			return nil, wErr
		}
	}

	regionsJSON, _ := json.Marshal(regions)
	roomsJSON, _ := json.Marshal(rooms)
	disabledRulesJSON, _ := json.Marshal(req.HealthDisabledRules)
	stdLengths := DefaultStandardCableLengths()
	for k, v := range req.StandardCableLengths {
		if len(v) > 0 {
			stdLengths[k] = v
		}
	}
	stdLengthsJSON, _ := json.Marshal(stdLengths)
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
	if req.TitleBlock != nil {
		cleanTB := sanitizeTitleBlockConfig(*req.TitleBlock)
		if tbBytes, mErr := json.Marshal(cleanTB); mErr == nil {
			pairs["settings_title_block_json"] = string(tbBytes)
		}
	}
	for k, v := range pairs {
		if _, err := tx.Exec(`INSERT INTO project_meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	logger.Info("project_svc", "Updated project settings proj=%s regions=%d rooms=%d setup_completed=%s",
		projectID, len(regions), len(rooms), setupStr)
	res, err := s.GetProjectSettings(projectID)
	if err != nil {
		return nil, err
	}
	res.MediaWarnings = mediaWarnings
	return res, nil
}

func isSafeRasterLogoDataURL(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	if low == "" {
		return false
	}
	return strings.HasPrefix(low, "data:image/png;base64,") ||
		strings.HasPrefix(low, "data:image/jpeg;base64,") ||
		strings.HasPrefix(low, "data:image/jpg;base64,") ||
		strings.HasPrefix(low, "data:image/webp;base64,")
}

func sanitizeTitleBlockConfig(cfg model.TitleBlockConfig) model.TitleBlockConfig {
	logo := strings.TrimSpace(cfg.LogoDataURL)
	if !isSafeRasterLogoDataURL(logo) {
		logo = ""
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
	}
}

// GetGlobalTitleBlock reads the global default title block configuration (A6) from global_meta.
func (s *ProjectService) GetGlobalTitleBlock() (*model.TitleBlockConfig, error) {
	var raw string
	err := s.globalDB.QueryRow(`SELECT value FROM global_meta WHERE key='default_title_block_json'`).Scan(&raw)
	if err != nil {
		return &model.TitleBlockConfig{}, nil
	}
	var cfg model.TitleBlockConfig
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	cleaned := sanitizeTitleBlockConfig(cfg)
	return &cleaned, nil
}

// SaveGlobalTitleBlock persists the global default title block configuration (A6) in global_meta.
func (s *ProjectService) SaveGlobalTitleBlock(cfg model.TitleBlockConfig) (*model.TitleBlockConfig, error) {
	cleaned := sanitizeTitleBlockConfig(cfg)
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
