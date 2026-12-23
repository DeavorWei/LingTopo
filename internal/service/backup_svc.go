package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

const maxBackupsPerProject = 20

// BackupService handles automatic & manual .ltopo backups and per-project soft-delete recycle bin recovery.
type BackupService struct {
	mu                sync.Mutex
	globalDB          *sql.DB
	projMgr           *database.ProjectDBManager
	backupsDir        string
	prune             func(string, int, ...string) error
	fileOperationHook projectFileOperationHook
}

func NewBackupService(globalDB *sql.DB, projMgr *database.ProjectDBManager, backupsDir string) *BackupService {
	return &BackupService{
		globalDB:   globalDB,
		projMgr:    projMgr,
		backupsDir: backupsDir,
		prune:      pruneProjectBackups,
	}
}

// BackupPruneWarning means Backup is complete and usable, but retention cleanup
// failed. CreateBackup returns the same non-nil item alongside this warning.
// Callers may proceed using the snapshot and must surface the maintenance warning.
type BackupPruneWarning struct {
	Backup *model.BackupItem
	Err    error
}

func (w *BackupPruneWarning) Error() string {
	return fmt.Sprintf("安全快照 %s 已完整创建，但历史快照清理失败: %v", w.Backup.Filename, w.Err)
}

func (w *BackupPruneWarning) Unwrap() error { return w.Err }

// CreateBackup checkpoints WAL and creates a point-in-time .ltopo backup in backups/<projectID>/.
// A non-nil BackupPruneWarning is returned WITH a usable item; other errors
// return a nil item and must block operations requiring a safety snapshot.
func (s *BackupService) CreateBackup(projectID, reason string) (*model.BackupItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createBackupLocked(projectID, reason)
}

func (s *BackupService) createBackupLocked(projectID, reason string) (*model.BackupItem, error) {
	if s.backupsDir == "" {
		return nil, fmt.Errorf("未配置备份目录")
	}
	projDir := filepath.Join(s.backupsDir, filepath.Base(projectID))
	if err := os.MkdirAll(projDir, 0755); err != nil {
		return nil, err
	}

	reasonClean := sanitizeBackupReason(reason)
	ts := time.Now().Format("20060102_150405")
	filename := fmt.Sprintf("%s_000_%s.ltopo", ts, reasonClean)
	dstPath := filepath.Join(projDir, filename)
	for seq := 1; ; seq++ {
		if _, err := os.Stat(dstPath); os.IsNotExist(err) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("检查备份文件路径失败: %w", err)
		}
		filename = fmt.Sprintf("%s_%03d_%s.ltopo", ts, seq, reasonClean)
		dstPath = filepath.Join(projDir, filename)
	}

	if err := s.projMgr.SnapshotProject(projectID, dstPath); err != nil {
		return nil, fmt.Errorf("创建工程安全快照失败，已中止备份: %w", err)
	}
	info, err := os.Stat(dstPath)
	if err != nil {
		return nil, fmt.Errorf("验证新快照文件失败: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, fmt.Errorf("新快照文件不可用: %s", dstPath)
	}
	logger.Info("backup_svc", "Created backup proj=%s file=%s reason=%s", projectID, filename, reasonClean)
	item := &model.BackupItem{
		ID:        filename,
		ProjectID: projectID,
		Filename:  filename,
		Reason:    reasonClean,
		SizeBytes: info.Size(),
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	prune := s.prune
	if prune == nil {
		prune = pruneProjectBackups
	}
	if err := prune(projDir, maxBackupsPerProject, filename); err != nil {
		return item, &BackupPruneWarning{Backup: item, Err: err}
	}
	return item, nil
}

// ArchiveDeletedProject saves a final snapshot and retains the project's existing
// backup history. Failure must abort deletion instead of silently losing recovery data.
func (s *BackupService) ArchiveDeletedProject(projectID, srcPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.archiveDeletedProjectLocked(projectID, srcPath)
}

func (s *BackupService) archiveDeletedProjectLocked(projectID, srcPath string) error {
	if s.backupsDir == "" {
		return fmt.Errorf("未配置备份目录，已中止删除工程")
	}
	dir := filepath.Join(s.backupsDir, "_deleted_projects")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	dst := filepath.Join(dir, fmt.Sprintf("%s_%s.ltopo", filepath.Base(projectID), time.Now().Format("20060102_150405.000000000")))
	if err := database.SnapshotSQLiteFile(srcPath, dst); err != nil {
		return fmt.Errorf("归档已删除工程失败: %w", err)
	}
	return nil
}

// BackupAllOpenProjects creates backups for every currently active/open project (used on graceful shutdown).
func (s *BackupService) BackupAllOpenProjects(reason string) {
	ids := s.projMgr.GetOpenProjectIDs()
	for _, pid := range ids {
		if _, err := s.CreateBackup(pid, reason); err != nil {
			logger.Warn("backup_svc", "Backup open project %s (%s) failed: %v", pid, reason, err)
		}
	}
}

// ListBackups lists stored .ltopo snapshots for a project sorted newest-first.
func (s *BackupService) ListBackups(projectID string) ([]model.BackupItem, error) {
	if s.backupsDir == "" {
		return nil, fmt.Errorf("未配置备份目录")
	}
	if _, err := s.projMgr.ResolveProjectDBPath(projectID); err != nil {
		return nil, err
	}
	projDir := filepath.Join(s.backupsDir, filepath.Base(projectID))
	dirInfo, err := os.Lstat(projDir)
	if os.IsNotExist(err) {
		return []model.BackupItem{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !dirInfo.IsDir() {
		return nil, fmt.Errorf("备份工程目录无效或为符号链接: %s", projDir)
	}
	entries, err := os.ReadDir(projDir)
	if os.IsNotExist(err) {
		return []model.BackupItem{}, nil
	}
	if err != nil {
		return nil, err
	}

	var items []model.BackupItem
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".ltopo") {
			continue
		}
		info, err := os.Lstat(filepath.Join(projDir, ent.Name()))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		items = append(items, model.BackupItem{
			ID:        ent.Name(),
			ProjectID: projectID,
			Filename:  ent.Name(),
			Reason:    extractBackupReason(ent.Name()),
			SizeBytes: info.Size(),
			CreatedAt: info.ModTime().Format("2006-01-02 15:04:05"),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt != items[j].CreatedAt {
			return items[i].CreatedAt > items[j].CreatedAt
		}
		return items[i].Filename > items[j].Filename
	})
	return items, nil
}

// RestoreBackup stages and validates a backup before touching the live project.
// The original file is retained until the registry transaction commits, allowing
// any SQL failure to restore the original project and registry together.
func (s *BackupService) RestoreBackup(projectID, backupID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	backupPath, err := s.ResolveBackupPath(projectID, backupID)
	if err != nil {
		return err
	}
	livePath, err := s.projMgr.ResolveProjectDBPath(projectID)
	if err != nil {
		return err
	}
	stageDir, err := os.MkdirTemp(filepath.Dir(livePath), ".restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)
	// Pin the source inode before copying. Never reopen the caller-controlled
	// backup path with SQLite after validation: it may have been replaced.
	sourceInfo, err := os.Lstat(backupPath)
	if err != nil {
		return fmt.Errorf("读取待恢复备份状态失败: %w", err)
	}
	if !sourceInfo.Mode().IsRegular() {
		return fmt.Errorf("待恢复备份必须为普通文件，不能为符号链接")
	}
	source, err := os.Open(backupPath)
	if err != nil {
		return fmt.Errorf("打开待恢复备份失败: %w", err)
	}
	defer source.Close()
	openedInfo, err := source.Stat()
	if err != nil {
		return fmt.Errorf("读取待恢复备份句柄状态失败: %w", err)
	}
	currentInfo, err := os.Lstat(backupPath)
	if err != nil {
		return fmt.Errorf("复核待恢复备份状态失败: %w", err)
	}
	if !openedInfo.Mode().IsRegular() || !currentInfo.Mode().IsRegular() ||
		!os.SameFile(sourceInfo, openedInfo) || !os.SameFile(currentInfo, openedInfo) {
		return fmt.Errorf("待恢复备份已被替换或不是普通文件")
	}
	privatePath := filepath.Join(stageDir, "source.ltopo")
	private, err := os.OpenFile(privatePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("创建私有备份暂存文件失败: %w", err)
	}
	_, copyErr := io.Copy(private, source)
	if err := errors.Join(copyErr, private.Close()); err != nil {
		return fmt.Errorf("复制待恢复备份到私有暂存文件失败: %w", err)
	}
	if err := validateBackupSQLiteIntegrity(privatePath); err != nil {
		return err
	}
	tmpPath := filepath.Join(stageDir, "staged.ltopo")
	if err := database.SnapshotSQLiteFile(privatePath, tmpPath); err != nil {
		return fmt.Errorf("暂存待恢复备份文件失败: %w", err)
	}
	if err := validateBackupSQLiteIntegrity(tmpPath); err != nil {
		return err
	}
	staged, err := database.OpenAndMigrateProjectFile(tmpPath)
	if err != nil {
		return fmt.Errorf("迁移待恢复备份失败: %w", err)
	}
	meta, metaErr := readProjectMetaChecked(staged)
	if metaErr == nil && meta.Name == "" {
		metaErr = s.globalDB.QueryRow(`SELECT name, project_code, customer, author, version, description FROM projects_registry WHERE id = ?`, projectID).
			Scan(&meta.Name, &meta.ProjectCode, &meta.Customer, &meta.Author, &meta.Version, &meta.Description)
	}
	meta.ID = projectID
	meta.Version = emptyFallback(meta.Version, "v1.0")
	if metaErr == nil {
		metaErr = writeProjectMeta(staged, &meta)
	}
	if err := errors.Join(metaErr, database.CheckpointDB(staged), staged.Close()); err != nil {
		return fmt.Errorf("读取或初始化待恢复工程元数据失败: %w", err)
	}
	var maintenanceWarning error
	if item, err := s.createBackupLocked(projectID, "pre_restore"); err != nil {
		var warning *BackupPruneWarning
		if item == nil || !errors.As(err, &warning) {
			return fmt.Errorf("恢复前创建安全保护快照失败，已中止覆盖: %w", err)
		}
		maintenanceWarning = err
	}

	err = s.projMgr.SwapProjectFile(projectID, func() error {
		return runProjectFileOperation(s.globalDB, projectID, "replace", livePath, tmpPath, s.fileOperationHook, func(tx *sql.Tx) error {
			result, err := tx.Exec("UPDATE projects_registry SET name=?, project_code=?, customer=?, author=?, version=?, description=?, updated_at=? WHERE id=?",
				meta.Name, meta.ProjectCode, meta.Customer, meta.Author, meta.Version, meta.Description, time.Now().Format("2006-01-02 15:04:05"), projectID)
			if err != nil {
				return fmt.Errorf("同步工程注册表失败: %w", err)
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				return errors.Join(err, fmt.Errorf("同步工程注册表失败 (更新行数=%d)", n))
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	logger.Info("backup_svc", "Restored backup proj=%s from=%s", projectID, backupID)
	return maintenanceWarning
}

func removeSQLiteSidecars(path string) error {
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("清理工程 SQLite 附属文件失败: %w", err)
		}
	}
	return nil
}

// DeleteBackup removes a specific backup snapshot file.
func (s *BackupService) DeleteBackup(projectID, backupID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	backupPath, err := s.ResolveBackupPath(projectID, backupID)
	if err != nil {
		return err
	}
	if err := os.Remove(backupPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// --- Recycle Bin (Soft-Deleted Devices & Links) ---

type recycleDeviceRow struct {
	ID                   string   `json:"id"`
	Hostname             string   `json:"hostname"`
	TemplateID           string   `json:"template_id"`
	TemplateSnapshotJSON string   `json:"template_snapshot_json"`
	Vendor               string   `json:"vendor"`
	Category             string   `json:"category"`
	FormFactor           string   `json:"form_factor"`
	Model                string   `json:"model"`
	Role                 string   `json:"role"`
	Tier                 string   `json:"tier"`
	Status               string   `json:"status"`
	SerialNo             string   `json:"serial_no"`
	Tags                 []string `json:"tags"`
	Region               string   `json:"region"`
	Room                 string   `json:"room"`
	Cabinet              string   `json:"cabinet"`
	UStart               *int     `json:"u_start"`
	UHeight              int      `json:"u_height"`
	RackSlot             string   `json:"rack_slot"`
	PowerW               float64  `json:"power_w"`
	WeightKg             float64  `json:"weight_kg"`
	MgmtIP               string   `json:"mgmt_ip"`
	ChassisReady         int      `json:"chassis_ready"`
	OnCanvas             int      `json:"on_canvas"`
	CanvasX              float64  `json:"canvas_x"`
	CanvasY              float64  `json:"canvas_y"`
	CanvasColor          string   `json:"canvas_color"`
	Remark               string   `json:"remark"`
	CreatedAt            string   `json:"created_at"`
	UpdatedAt            string   `json:"updated_at"`
}

// Missing tags belongs to old snapshots. An explicit malformed tags value must
// fail before restoration, preserving the recycle item and any batch rollback.
func (d *recycleDeviceRow) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if err := model.RejectDeviceTagFieldAliases(fields); err != nil {
		return err
	}
	tags := []string{}
	if raw, present := fields["tags"]; present {
		var err error
		tags, err = model.DecodeDeviceTagsJSON(string(raw))
		if err != nil {
			return fmt.Errorf("设备回收站标签损坏: %w", err)
		}
	}
	type plain recycleDeviceRow
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	value.Tags = tags
	*d = recycleDeviceRow(value)
	return nil
}

func (d recycleDeviceRow) restoreTagsJSON() (string, error) {
	tags, err := model.NormalizeDeviceTags(d.Tags)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(tags)
	return string(raw), err
}

type recycleChassisCardRow struct {
	ID             string `json:"id"`
	DeviceID       string `json:"device_id"`
	SlotNo         string `json:"slot_no"`
	CardTemplateID string `json:"card_template_id"`
	CardModel      string `json:"card_model"`
	PortGroupsJSON string `json:"port_groups_json"`
}

type recycleInterfaceRow struct {
	ID                 string `json:"id"`
	DeviceID           string `json:"device_id"`
	SlotNo             string `json:"slot_no"`
	InterfaceSpecCode  string `json:"interface_spec_code"`
	PortName           string `json:"port_name"`
	PortIndex          int    `json:"port_index"`
	Connector          string `json:"connector"`
	PortRate           string `json:"port_rate"`
	SupportedRatesJSON string `json:"supported_rates_json"`
	PortRole           string `json:"port_role"`
}

type recycleLinkSnapshot struct {
	ID                string                       `json:"id"`
	Tags              []string                     `json:"tags,omitempty"`
	SrcDeviceID       string                       `json:"src_device_id"`
	SrcInterfaceID    string                       `json:"src_interface_id"`
	DstDeviceID       string                       `json:"dst_device_id"`
	DstInterfaceID    string                       `json:"dst_interface_id"`
	PartCategory      string                       `json:"part_category"`
	SrcOpticType      string                       `json:"src_optic_type"`
	DstOpticType      string                       `json:"dst_optic_type"`
	FiberType         string                       `json:"fiber_type"`
	CableLength       *float64                     `json:"cable_length"`
	LinkGroup         string                       `json:"link_group"`
	LinkUsage         string                       `json:"link_usage"`
	SpaceType         string                       `json:"space_type"`
	IsCrossRoom       string                       `json:"is_cross_room"`
	IsCrossCabinet    string                       `json:"is_cross_cabinet"`
	Remark            string                       `json:"remark"`
	CreatedAt         string                       `json:"created_at"`
	UpdatedAt         string                       `json:"updated_at"`
	SrcHostname       string                       `json:"src_hostname"`
	SrcPortName       string                       `json:"src_port_name"`
	DstHostname       string                       `json:"dst_hostname"`
	DstPortName       string                       `json:"dst_port_name"`
	MediaConfirmation *model.LinkMediaConfirmation `json:"media_confirmation,omitempty"`
}

type recycleDeviceSnapshot struct {
	Device     recycleDeviceRow         `json:"device"`
	Cards      []recycleChassisCardRow  `json:"cards"`
	Interfaces []recycleInterfaceRow    `json:"interfaces"`
	Links      []recycleLinkSnapshot    `json:"links"`
	VisualRefs *recycleDeviceVisualRefs `json:"visual_refs,omitempty"`
}

// enrichRecycleLinkSnapshotTx captures current placement and explicit evidence;
// cached derived columns and a remark alone are never restoration authority.
func enrichRecycleLinkSnapshotTx(tx *sql.Tx, lk *recycleLinkSnapshot) error {
	var sr, sm, sc, dr, dm, dc string
	if err := tx.QueryRow("SELECT s.region,s.room,s.cabinet,d.region,d.room,d.cabinet FROM project_devices s JOIN project_devices d ON d.id=? WHERE s.id=?", lk.DstDeviceID, lk.SrcDeviceID).Scan(&sr, &sm, &sc, &dr, &dm, &dc); err != nil {
		return fmt.Errorf("读取连线 [%s] 实时位置失败: %w", lk.ID, err)
	}
	lk.SpaceType, lk.IsCrossRoom, lk.IsCrossCabinet = ComputeSpaceClassification(sr, sm, sc, dr, dm, dc)
	var err error
	lk.MediaConfirmation, err = LoadLinkMediaConfirmation(tx, lk.ID)
	if err != nil {
		return fmt.Errorf("保存连线 [%s] 人工确认证据失败: %w", lk.ID, err)
	}
	return nil
}

// SnapshotDeviceToRecycleBinTx captures full device + cards + interfaces + attached links before deletion.
func SnapshotDeviceToRecycleBinTx(tx *sql.Tx, deviceID string) error {
	return SnapshotDeviceToRecycleBinWithBatchTx(tx, deviceID, "")
}

// SnapshotDeviceToRecycleBinWithBatchTx captures full device + cards + interfaces + attached links with an optional batch_id.
func SnapshotDeviceToRecycleBinWithBatchTx(tx *sql.Tx, deviceID, batchID string) error {
	_, _, _, err := SnapshotDeviceToRecycleBinDetailTx(tx, deviceID, batchID)
	return err
}

// SnapshotDeviceToRecycleBinDetailTx captures full device + cards + interfaces + attached links and returns the recycle row metadata.
func SnapshotDeviceToRecycleBinDetailTx(tx *sql.Tx, deviceID, batchID string) (string, string, int, error) {
	var d recycleDeviceRow
	var tagsJSON string
	var uStart sql.NullInt64
	err := tx.QueryRow(`
		SELECT id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
		       role, tier, status, serial_no, region, room, cabinet, u_start, u_height, rack_slot, power_w, weight_kg, mgmt_ip,
		       chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, tags_json, remark, created_at, updated_at
		FROM project_devices WHERE id = ?
	`, deviceID).Scan(
		&d.ID, &d.Hostname, &d.TemplateID, &d.TemplateSnapshotJSON, &d.Vendor, &d.Category, &d.FormFactor, &d.Model,
		&d.Role, &d.Tier, &d.Status, &d.SerialNo, &d.Region, &d.Room, &d.Cabinet, &uStart, &d.UHeight, &d.RackSlot, &d.PowerW, &d.WeightKg, &d.MgmtIP,
		&d.ChassisReady, &d.OnCanvas, &d.CanvasX, &d.CanvasY, &d.CanvasColor, &tagsJSON, &d.Remark, &d.CreatedAt, &d.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return "", "", 0, nil
	}
	if err != nil {
		return "", "", 0, err
	}
	d.RackSlot = model.NormalizeRackSlot(d.RackSlot)
	d.Tags, err = model.DecodeDeviceTagsJSON(tagsJSON)
	if err != nil {
		return "", "", 0, fmt.Errorf("保存设备 [%s] 标签快照失败: %w", d.Hostname, err)
	}
	if uStart.Valid {
		v := int(uStart.Int64)
		d.UStart = &v
	}

	visualRefs, err := captureRecycleVisualRefsTx(tx, deviceID)
	if err != nil {
		return "", "", 0, fmt.Errorf("保存设备视觉引用快照失败: %w", err)
	}
	snap := recycleDeviceSnapshot{Device: d, VisualRefs: visualRefs}

	cRows, err := tx.Query(`SELECT id, device_id, slot_no, card_template_id, card_model, port_groups_json FROM device_chassis_cards WHERE device_id = ?`, deviceID)
	if err != nil {
		return "", "", 0, err
	}
	for cRows.Next() {
		var c recycleChassisCardRow
		if err := cRows.Scan(&c.ID, &c.DeviceID, &c.SlotNo, &c.CardTemplateID, &c.CardModel, &c.PortGroupsJSON); err != nil {
			cRows.Close()
			return "", "", 0, err
		}
		snap.Cards = append(snap.Cards, c)
	}
	if err := cRows.Err(); err != nil {
		cRows.Close()
		return "", "", 0, err
	}
	cRows.Close()

	iRows, err := tx.Query(`
		SELECT id, device_id, slot_no, interface_spec_code, port_name, port_index,
		       connector, port_rate, supported_rates_json, port_role
		FROM device_interfaces WHERE device_id = ?
	`, deviceID)
	if err != nil {
		return "", "", 0, err
	}
	for iRows.Next() {
		var it recycleInterfaceRow
		if err := iRows.Scan(
			&it.ID, &it.DeviceID, &it.SlotNo, &it.InterfaceSpecCode, &it.PortName,
			&it.PortIndex, &it.Connector, &it.PortRate, &it.SupportedRatesJSON, &it.PortRole,
		); err != nil {
			iRows.Close()
			return "", "", 0, err
		}
		snap.Interfaces = append(snap.Interfaces, it)
	}
	if err := iRows.Err(); err != nil {
		iRows.Close()
		return "", "", 0, err
	}
	iRows.Close()

	lRows, err := tx.Query(`
		SELECT l.id, l.src_device_id, l.src_interface_id, l.dst_device_id, l.dst_interface_id,
		       l.part_category, l.src_optic_type, l.dst_optic_type, l.fiber_type, l.cable_length,
		       l.link_group, l.link_usage, l.space_type, l.is_cross_room, l.is_cross_cabinet,
		       l.remark, l.tags_json, l.created_at, l.updated_at,
		       sd.hostname, si.port_name, dd.hostname, di.port_name
		FROM project_links l
		JOIN project_devices sd ON l.src_device_id = sd.id
		JOIN device_interfaces si ON l.src_interface_id = si.id
		JOIN project_devices dd ON l.dst_device_id = dd.id
		JOIN device_interfaces di ON l.dst_interface_id = di.id
		WHERE l.src_device_id = ? OR l.dst_device_id = ?
	`, deviceID, deviceID)
	if err != nil {
		return "", "", 0, err
	}
	for lRows.Next() {
		var lk recycleLinkSnapshot
		var cl sql.NullFloat64
		var tagsJSON string
		if err := lRows.Scan(
			&lk.ID, &lk.SrcDeviceID, &lk.SrcInterfaceID, &lk.DstDeviceID, &lk.DstInterfaceID,
			&lk.PartCategory, &lk.SrcOpticType, &lk.DstOpticType, &lk.FiberType, &cl,
			&lk.LinkGroup, &lk.LinkUsage, &lk.SpaceType, &lk.IsCrossRoom, &lk.IsCrossCabinet,
			&lk.Remark, &tagsJSON, &lk.CreatedAt, &lk.UpdatedAt,
			&lk.SrcHostname, &lk.SrcPortName, &lk.DstHostname, &lk.DstPortName,
		); err != nil {
			lRows.Close()
			return "", "", 0, err
		}
		lk.Tags, err = model.DecodeLinkTagsJSON(tagsJSON)
		if err != nil {
			lRows.Close()
			return "", "", 0, fmt.Errorf("连线 [%s] 标签损坏: %w", lk.ID, err)
		}
		if cl.Valid {
			v := cl.Float64
			lk.CableLength = &v
		}
		snap.Links = append(snap.Links, lk)
	}
	if err := lRows.Err(); err != nil {
		lRows.Close()
		return "", "", 0, err
	}
	lRows.Close()
	for i := range snap.Links {
		if err := enrichRecycleLinkSnapshotTx(tx, &snap.Links[i]); err != nil {
			return "", "", 0, err
		}
	}

	payload, err := json.Marshal(snap)
	if err != nil {
		return "", "", 0, err
	}
	recID := "rb_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	now := time.Now().Format("2006-01-02 15:04:05")
	summary := fmt.Sprintf("%s | %d 个端口 | 关联 %d 条连线", d.Model, len(snap.Interfaces), len(snap.Links))
	_, err = tx.Exec(`
		INSERT INTO recycle_bin_items (id, item_type, entity_id, batch_id, title, summary, payload_json, deleted_at)
		VALUES (?, 'device', ?, ?, ?, ?, ?, ?)
	`, recID, d.ID, strings.TrimSpace(batchID), d.Hostname, summary, string(payload), now)
	if err != nil {
		return "", "", 0, err
	}
	return recID, d.Hostname, len(snap.Links), nil
}

// SnapshotLinkToRecycleBinTx captures a physical link snapshot before deletion.
func SnapshotLinkToRecycleBinTx(tx *sql.Tx, linkID string) error {
	return SnapshotLinkToRecycleBinWithBatchTx(tx, linkID, "")
}

// SnapshotLinkToRecycleBinWithBatchTx captures a physical link snapshot with an optional batch_id before deletion.
func SnapshotLinkToRecycleBinWithBatchTx(tx *sql.Tx, linkID, batchID string) error {
	_, _, err := SnapshotLinkToRecycleBinDetailTx(tx, linkID, batchID)
	return err
}

// SnapshotLinkToRecycleBinDetailTx captures a physical link snapshot and returns (recycle_id, summary, err).
func SnapshotLinkToRecycleBinDetailTx(tx *sql.Tx, linkID, batchID string) (string, string, error) {
	var lk recycleLinkSnapshot
	var cl sql.NullFloat64
	var tagsJSON string
	err := tx.QueryRow(`
		SELECT l.id, l.src_device_id, l.src_interface_id, l.dst_device_id, l.dst_interface_id,
		       l.part_category, l.src_optic_type, l.dst_optic_type, l.fiber_type, l.cable_length,
		       l.link_group, l.link_usage, l.space_type, l.is_cross_room, l.is_cross_cabinet,
		       l.remark, l.tags_json, l.created_at, l.updated_at,
		       sd.hostname, si.port_name, dd.hostname, di.port_name
		FROM project_links l
		JOIN project_devices sd ON l.src_device_id = sd.id
		JOIN device_interfaces si ON l.src_interface_id = si.id
		JOIN project_devices dd ON l.dst_device_id = dd.id
		JOIN device_interfaces di ON l.dst_interface_id = di.id
		WHERE l.id = ?
	`, linkID).Scan(
		&lk.ID, &lk.SrcDeviceID, &lk.SrcInterfaceID, &lk.DstDeviceID, &lk.DstInterfaceID,
		&lk.PartCategory, &lk.SrcOpticType, &lk.DstOpticType, &lk.FiberType, &cl,
		&lk.LinkGroup, &lk.LinkUsage, &lk.SpaceType, &lk.IsCrossRoom, &lk.IsCrossCabinet,
		&lk.Remark, &tagsJSON, &lk.CreatedAt, &lk.UpdatedAt,
		&lk.SrcHostname, &lk.SrcPortName, &lk.DstHostname, &lk.DstPortName,
	)
	if err == sql.ErrNoRows {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	lk.Tags, err = model.DecodeLinkTagsJSON(tagsJSON)
	if err != nil {
		return "", "", fmt.Errorf("连线 [%s] 标签损坏: %w", lk.ID, err)
	}
	if cl.Valid {
		v := cl.Float64
		lk.CableLength = &v
	}
	if err := enrichRecycleLinkSnapshotTx(tx, &lk); err != nil {
		return "", "", err
	}

	payload, err := json.Marshal(lk)
	if err != nil {
		return "", "", err
	}
	recID := "rb_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	now := time.Now().Format("2006-01-02 15:04:05")
	title := fmt.Sprintf("%s(%s) ↔ %s(%s)", lk.SrcHostname, lk.SrcPortName, lk.DstHostname, lk.DstPortName)
	summary := fmt.Sprintf("%s | %s", UsageDisplayLabel(lk.LinkUsage), emptyFallback(lk.FiberType, "未指定线缆"))
	_, err = tx.Exec(`
		INSERT INTO recycle_bin_items (id, item_type, entity_id, batch_id, title, summary, payload_json, deleted_at)
		VALUES (?, 'link', ?, ?, ?, ?, ?, ?)
	`, recID, lk.ID, strings.TrimSpace(batchID), title, summary, string(payload), now)
	if err != nil {
		return "", "", err
	}
	return recID, title, nil
}

// PruneRecycleBinTx trims expired (>30 days) and excess (>200 rows, batch-aligned, exempting latestBatchID) recycle bin records.
func PruneRecycleBinTx(tx *sql.Tx, latestBatchID string) error {
	cleanLatest := strings.TrimSpace(latestBatchID)
	cutoff := time.Now().AddDate(0, 0, -30).Format("2006-01-02 15:04:05")
	if cleanLatest != "" {
		if _, err := tx.Exec(`DELETE FROM recycle_bin_items WHERE deleted_at != '' AND deleted_at < ? AND COALESCE(batch_id, '') != ?`, cutoff, cleanLatest); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec(`DELETE FROM recycle_bin_items WHERE deleted_at != '' AND deleted_at < ?`, cutoff); err != nil {
			return err
		}
	}

	rows, err := tx.Query(`SELECT id, COALESCE(batch_id, '') FROM recycle_bin_items ORDER BY deleted_at DESC, rowid DESC`)
	if err != nil {
		return err
	}
	type rbEntry struct {
		id      string
		batchID string
	}
	var all []rbEntry
	for rows.Next() {
		var e rbEntry
		if scanErr := rows.Scan(&e.id, &e.batchID); scanErr != nil {
			rows.Close()
			return scanErr
		}
		all = append(all, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if len(all) <= 200 {
		return nil
	}

	type rbGroup struct {
		key string
		ids []string
	}
	var groups []rbGroup
	groupIdx := make(map[string]int)
	for _, e := range all {
		key := "single:" + e.id
		if e.batchID != "" {
			key = "batch:" + e.batchID
		}
		if idx, ok := groupIdx[key]; ok {
			groups[idx].ids = append(groups[idx].ids, e.id)
		} else {
			groupIdx[key] = len(groups)
			groups = append(groups, rbGroup{key: key, ids: []string{e.id}})
		}
	}

	keptCount := 0
	var deleteIDs []string
	for gIdx, g := range groups {
		isProtectedLatest := gIdx == 0 || (cleanLatest != "" && g.key == "batch:"+cleanLatest)
		if isProtectedLatest {
			keptCount += len(g.ids)
			continue
		}
		if keptCount+len(g.ids) > 200 {
			deleteIDs = append(deleteIDs, g.ids...)
			for j := gIdx + 1; j < len(groups); j++ {
				if cleanLatest != "" && groups[j].key == "batch:"+cleanLatest {
					continue
				}
				deleteIDs = append(deleteIDs, groups[j].ids...)
			}
			break
		}
		keptCount += len(g.ids)
	}

	if len(deleteIDs) == 0 {
		return nil
	}
	const chunkSize = 200
	for start := 0; start < len(deleteIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(deleteIDs) {
			end = len(deleteIDs)
		}
		chunk := deleteIDs[start:end]
		placeholders := strings.TrimRight(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		if _, err := tx.Exec(fmt.Sprintf(`DELETE FROM recycle_bin_items WHERE id IN (%s)`, placeholders), args...); err != nil {
			return err
		}
	}
	return nil
}

// ListRecycleBin returns all soft-deleted items in the project's recycle bin.
func (s *BackupService) ListRecycleBin(projectID string) ([]model.RecycleBinItem, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	rows, err := pdb.Query(`SELECT id, item_type, entity_id, COALESCE(batch_id, ''), title, summary, deleted_at FROM recycle_bin_items ORDER BY deleted_at DESC, rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []model.RecycleBinItem{}
	for rows.Next() {
		var it model.RecycleBinItem
		if err := rows.Scan(&it.ID, &it.ItemType, &it.EntityID, &it.BatchID, &it.Title, &it.Summary, &it.DeletedAt); err != nil {
			return nil, err
		}
		list = append(list, it)
	}
	return list, rows.Err()
}

// RestoreRecycleBinItem restores a deleted device (and any still-free links) or a deleted link.
func (s *BackupService) RestoreRecycleBinItem(projectID, itemID string) (*model.RestoreRecycleResult, error) {
	opticMap, fiberMap, err := NewDeviceCenterService(s.globalDB).GetMediaDicts()
	if err != nil {
		return nil, fmt.Errorf("读取回收恢复介质字典失败: %w", err)
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var itemType, entityID, payloadJSON string
	err = tx.QueryRow(`SELECT item_type, entity_id, payload_json FROM recycle_bin_items WHERE id = ?`, itemID).
		Scan(&itemType, &entityID, &payloadJSON)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("回收站条目不存在或已被清理")
	}
	if err != nil {
		return nil, err
	}

	res := &model.RestoreRecycleResult{
		ItemType:     itemType,
		EntityID:     entityID,
		SkippedLinks: []string{},
	}

	var skippedSnaps []recycleLinkSnapshot
	switch itemType {
	case "device":
		var snap recycleDeviceSnapshot
		if err := json.Unmarshal([]byte(payloadJSON), &snap); err != nil {
			return nil, fmt.Errorf("解析设备回收站快照失败: %w", err)
		}
		d := snap.Device
		tagsJSON, err := d.restoreTagsJSON()
		if err != nil {
			return nil, fmt.Errorf("恢复设备 [%s] 标签失败: %w", d.Hostname, err)
		}
		var dup int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE LOWER(hostname) = LOWER(?) OR id = ?`, d.Hostname, d.ID).Scan(&dup); err != nil {
			return nil, err
		}
		if dup > 0 {
			return nil, fmt.Errorf("恢复失败：当前项目中已存在同名设备 [%s]，请先重命名或删除冲突设备", d.Hostname)
		}
		now := time.Now().Format("2006-01-02 15:04:05")
		if _, err := tx.Exec(`
			INSERT INTO project_devices (
				id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
				role, tier, status, serial_no, region, room, cabinet, u_start, u_height, rack_slot, power_w, weight_kg, mgmt_ip,
				chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, tags_json, remark, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, d.ID, d.Hostname, d.TemplateID, d.TemplateSnapshotJSON, d.Vendor, d.Category, d.FormFactor, d.Model,
			d.Role, d.Tier, emptyFallback(d.Status, "new"), d.SerialNo, d.Region, d.Room, d.Cabinet, d.UStart, maxIntLocal(1, d.UHeight), model.NormalizeRackSlot(d.RackSlot), d.PowerW, d.WeightKg, d.MgmtIP,
			d.ChassisReady, d.OnCanvas, d.CanvasX, d.CanvasY, d.CanvasColor, tagsJSON, d.Remark, d.CreatedAt, now); err != nil {
			return nil, fmt.Errorf("恢复设备记录失败: %w", err)
		}
		for _, c := range snap.Cards {
			if _, err := tx.Exec(`
				INSERT INTO device_chassis_cards (id, device_id, slot_no, card_template_id, card_model, port_groups_json)
				VALUES (?, ?, ?, ?, ?, ?)
			`, c.ID, c.DeviceID, c.SlotNo, c.CardTemplateID, c.CardModel, c.PortGroupsJSON); err != nil {
				return nil, err
			}
		}
		for _, ifc := range snap.Interfaces {
			if _, err := tx.Exec(`
				INSERT INTO device_interfaces (
					id, device_id, slot_no, interface_spec_code, port_name, port_index,
					connector, port_rate, supported_rates_json, port_role, occupied_link_id
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
			`, ifc.ID, ifc.DeviceID, ifc.SlotNo, ifc.InterfaceSpecCode, ifc.PortName, ifc.PortIndex,
				ifc.Connector, ifc.PortRate, ifc.SupportedRatesJSON, ifc.PortRole); err != nil {
				return nil, err
			}
		}
		if err := restoreRecycleVisualRefsTx(tx, d.ID, snap.VisualRefs); err != nil {
			return nil, fmt.Errorf("恢复设备视觉引用失败: %w", err)
		}
		for _, lk := range snap.Links {
			restored, reason, err := tryRestoreLinkTx(tx, lk, now, opticMap, fiberMap)
			if err != nil {
				return nil, err
			}
			if reason == "" {
				if restored {
					res.RestoredLinks++
				}
				if err := clearMatchingRecycleLinksTx(tx, lk); err != nil {
					return nil, err
				}
			} else {
				res.SkippedLinks = append(res.SkippedLinks, reason)
				skippedSnaps = append(skippedSnaps, lk)
			}
		}
		res.RestoredDevices = 1
		if len(skippedSnaps) > 0 {
			res.Message = fmt.Sprintf("已恢复设备 [%s]（恢复关联连线 %d 条；%d 条冲突连线已转存为独立回收站条目待二次恢复）", d.Hostname, res.RestoredLinks, len(skippedSnaps))
		} else {
			res.Message = fmt.Sprintf("已恢复设备 [%s]（恢复关联连线 %d 条）", d.Hostname, res.RestoredLinks)
		}

	case "link":
		var lk recycleLinkSnapshot
		if err := json.Unmarshal([]byte(payloadJSON), &lk); err != nil {
			return nil, fmt.Errorf("解析连线回收站快照失败: %w", err)
		}
		now := time.Now().Format("2006-01-02 15:04:05")
		restored, reason, err := tryRestoreLinkTx(tx, lk, now, opticMap, fiberMap)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			return nil, fmt.Errorf("无法恢复连线：%s", reason)
		}
		if restored {
			res.RestoredLinks = 1
			res.Message = fmt.Sprintf("已恢复连线 %s(%s) ↔ %s(%s)", lk.SrcHostname, lk.SrcPortName, lk.DstHostname, lk.DstPortName)
		} else {
			res.Message = "连线已存在，已清理重复的回收站快照"
		}
		if err := clearMatchingRecycleLinksTx(tx, lk); err != nil {
			return nil, err
		}

	default:
		return nil, fmt.Errorf("不支持的回收站类型: %s", itemType)
	}

	if _, err := tx.Exec(`DELETE FROM recycle_bin_items WHERE id = ?`, itemID); err != nil {
		return nil, err
	}
	if len(skippedSnaps) > 0 {
		nowStr := time.Now().Format("2006-01-02 15:04:05")
		for _, sk := range skippedSnaps {
			if err := preserveRecycleLinkTx(tx, sk, nowStr); err != nil {
				return nil, err
			}
		}
	}
	defaultRackU, err := GetProjectDefaultRackU(tx)
	if err != nil {
		return nil, err
	}
	if err := EnsureProjectCabinetsMaterializedTx(tx, defaultRackU); err != nil {
		return nil, err
	}
	if _, err := RecalculateAllLinksSpaceTx(tx, time.Now().Format("2006-01-02 15:04:05")); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("backup_svc", "Restored recycle item proj=%s type=%s id=%s links=%d", projectID, itemType, entityID, res.RestoredLinks)
	return res, nil
}

// RestoreRecycleBatch performs two-phase transactional restoration for a recycle bin batch:
// Phase A restores all devices/cards/interfaces first; Phase B deduplicates and restores all links.
func (s *BackupService) RestoreRecycleBatch(projectID, batchID string) (*model.RestoreRecycleResult, error) {
	opticMap, fiberMap, err := NewDeviceCenterService(s.globalDB).GetMediaDicts()
	if err != nil {
		return nil, fmt.Errorf("读取回收恢复介质字典失败: %w", err)
	}
	cleanBatch := strings.TrimSpace(batchID)
	if cleanBatch == "" {
		return nil, fmt.Errorf("批次编号不能为空")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	type batchRow struct {
		id          string
		itemType    string
		entityID    string
		payloadJSON string
	}
	rows, err := tx.Query(`SELECT id, item_type, entity_id, payload_json FROM recycle_bin_items WHERE batch_id = ? ORDER BY rowid ASC`, cleanBatch)
	if err != nil {
		return nil, err
	}
	var entries []batchRow
	for rows.Next() {
		var r batchRow
		if scanErr := rows.Scan(&r.id, &r.itemType, &r.entityID, &r.payloadJSON); scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		entries = append(entries, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	if len(entries) == 0 {
		return nil, fmt.Errorf("该回收站批次不存在或已被清理")
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	res := &model.RestoreRecycleResult{
		ItemType:     "batch",
		EntityID:     cleanBatch,
		BatchID:      cleanBatch,
		SkippedLinks: []string{},
	}

	var pendingLinks []recycleLinkSnapshot
	var pendingVisualRefs []recycleDeviceSnapshot
	seenLinkKeys := make(map[string]recycleLinkSnapshot)
	appendUniqueLink := func(lk recycleLinkSnapshot) error {
		key := lk.ID
		if key == "" {
			return fmt.Errorf("连线回收站快照缺少编号")
		}
		if prior, exists := seenLinkKeys[key]; exists {
			if !reflect.DeepEqual(prior, lk) {
				return fmt.Errorf("批次包含相同编号且端点不同或内容/证据不同的连线快照: %s", key)
			}
			return nil
		}
		seenLinkKeys[key] = lk
		pendingLinks = append(pendingLinks, lk)
		return nil
	}

	// Phase A: Restore all devices, chassis linecards, and interfaces first
	for _, ent := range entries {
		switch ent.itemType {
		case "device":
			var snap recycleDeviceSnapshot
			if err := json.Unmarshal([]byte(ent.payloadJSON), &snap); err != nil {
				return nil, fmt.Errorf("解析设备回收站快照失败: %w", err)
			}
			d := snap.Device
			tagsJSON, err := d.restoreTagsJSON()
			if err != nil {
				return nil, fmt.Errorf("恢复设备 [%s] 标签失败: %w", d.Hostname, err)
			}
			var dup int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE LOWER(hostname) = LOWER(?) OR id = ?`, d.Hostname, d.ID).Scan(&dup); err != nil {
				return nil, err
			}
			if dup > 0 {
				return nil, fmt.Errorf("整批恢复失败：当前项目中已存在同名或同ID设备 [%s]，请先重命名或删除冲突设备", d.Hostname)
			}
			if _, err := tx.Exec(`
				INSERT INTO project_devices (
					id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
					role, tier, status, serial_no, region, room, cabinet, u_start, u_height, rack_slot, power_w, weight_kg, mgmt_ip,
					chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, tags_json, remark, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, d.ID, d.Hostname, d.TemplateID, d.TemplateSnapshotJSON, d.Vendor, d.Category, d.FormFactor, d.Model,
				d.Role, d.Tier, emptyFallback(d.Status, "new"), d.SerialNo, d.Region, d.Room, d.Cabinet, d.UStart, maxIntLocal(1, d.UHeight), model.NormalizeRackSlot(d.RackSlot), d.PowerW, d.WeightKg, d.MgmtIP,
				d.ChassisReady, d.OnCanvas, d.CanvasX, d.CanvasY, d.CanvasColor, tagsJSON, d.Remark, d.CreatedAt, now); err != nil {
				return nil, fmt.Errorf("恢复设备 [%s] 失败: %w", d.Hostname, err)
			}
			for _, c := range snap.Cards {
				if _, err := tx.Exec(`
					INSERT INTO device_chassis_cards (id, device_id, slot_no, card_template_id, card_model, port_groups_json)
					VALUES (?, ?, ?, ?, ?, ?)
				`, c.ID, c.DeviceID, c.SlotNo, c.CardTemplateID, c.CardModel, c.PortGroupsJSON); err != nil {
					return nil, err
				}
			}
			for _, ifc := range snap.Interfaces {
				if _, err := tx.Exec(`
					INSERT INTO device_interfaces (
						id, device_id, slot_no, interface_spec_code, port_name, port_index,
						connector, port_rate, supported_rates_json, port_role, occupied_link_id
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
				`, ifc.ID, ifc.DeviceID, ifc.SlotNo, ifc.InterfaceSpecCode, ifc.PortName, ifc.PortIndex,
					ifc.Connector, ifc.PortRate, ifc.SupportedRatesJSON, ifc.PortRole); err != nil {
					return nil, err
				}
			}
			pendingVisualRefs = append(pendingVisualRefs, snap)
			res.RestoredDevices++
			for _, lk := range snap.Links {
				if err := appendUniqueLink(lk); err != nil {
					return nil, err
				}
			}
		case "link":
			var lk recycleLinkSnapshot
			if err := json.Unmarshal([]byte(ent.payloadJSON), &lk); err != nil {
				return nil, fmt.Errorf("解析连线回收站快照失败: %w", err)
			}
			if err := appendUniqueLink(lk); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("不支持的回收站类型: %s", ent.itemType)
		}
	}

	// Restore visual references only after every device exists again; the helper
	// compares current visual state before filling references removed by deletion.
	for _, snap := range pendingVisualRefs {
		if err := restoreRecycleVisualRefsTx(tx, snap.Device.ID, snap.VisualRefs); err != nil {
			return nil, fmt.Errorf("恢复设备 [%s] 视觉引用失败: %w", snap.Device.Hostname, err)
		}
	}

	// Phase B: Deduplicated restoration of all attached links across the batch
	var skippedSnaps []recycleLinkSnapshot
	handledLinks := 0
	for _, lk := range pendingLinks {
		restored, reason, err := tryRestoreLinkTx(tx, lk, now, opticMap, fiberMap)
		if err != nil {
			return nil, err
		}
		if reason == "" {
			handledLinks++
			if restored {
				res.RestoredLinks++
			}
			if err := clearMatchingRecycleLinksTx(tx, lk); err != nil {
				return nil, err
			}
		} else {
			res.SkippedLinks = append(res.SkippedLinks, reason)
			skippedSnaps = append(skippedSnaps, lk)
		}
	}

	if res.RestoredDevices == 0 && len(pendingLinks) > 0 && handledLinks == 0 {
		return nil, fmt.Errorf("整批连线恢复失败：%s", strings.Join(res.SkippedLinks, "；"))
	}

	if _, err := tx.Exec(`DELETE FROM recycle_bin_items WHERE batch_id = ?`, cleanBatch); err != nil {
		return nil, err
	}
	for _, sk := range skippedSnaps {
		if err := preserveRecycleLinkTx(tx, sk, now); err != nil {
			return nil, err
		}
	}

	defaultRackU, err := GetProjectDefaultRackU(tx)
	if err != nil {
		return nil, err
	}
	if err := EnsureProjectCabinetsMaterializedTx(tx, defaultRackU); err != nil {
		return nil, err
	}
	if _, err := RecalculateAllLinksSpaceTx(tx, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	if res.RestoredDevices > 0 {
		if len(skippedSnaps) > 0 {
			res.Message = fmt.Sprintf("已整批恢复 %d 台设备与 %d 条关联连线（%d 条端口冲突连线已保留在回收站）", res.RestoredDevices, res.RestoredLinks, len(skippedSnaps))
		} else {
			res.Message = fmt.Sprintf("已整批恢复 %d 台设备与 %d 条关联连线", res.RestoredDevices, res.RestoredLinks)
		}
	} else {
		res.Message = fmt.Sprintf("已整批恢复 %d 条物理连线", res.RestoredLinks)
	}
	logger.Info("backup_svc", "Restored recycle batch proj=%s batch=%s devs=%d links=%d", projectID, cleanBatch, res.RestoredDevices, res.RestoredLinks)
	return res, nil
}

// PurgeRecycleBatch permanently removes all recycle bin items belonging to a batch_id.
func (s *BackupService) PurgeRecycleBatch(projectID, batchID string) error {
	cleanBatch := strings.TrimSpace(batchID)
	if cleanBatch == "" {
		return fmt.Errorf("批次编号不能为空")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	_, err = pdb.Exec(`DELETE FROM recycle_bin_items WHERE batch_id = ?`, cleanBatch)
	return err
}

// PurgeRecycleBinItem permanently removes one item from the recycle bin.
func (s *BackupService) PurgeRecycleBinItem(projectID, itemID string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	_, err = pdb.Exec(`DELETE FROM recycle_bin_items WHERE id = ?`, itemID)
	return err
}

// EmptyRecycleBin creates a safety backup snapshot when non-empty and permanently clears the recycle bin.
func (s *BackupService) EmptyRecycleBin(projectID string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	rows, err := pdb.Query(`SELECT id FROM recycle_bin_items`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	var maintenanceWarning error
	if s.backupsDir != "" {
		if item, bErr := s.CreateBackup(projectID, "before_empty_recycle"); bErr != nil {
			var warning *BackupPruneWarning
			if item == nil || !errors.As(bErr, &warning) {
				return fmt.Errorf("清空回收站前创建保护备份失败: %w", bErr)
			}
			maintenanceWarning = bErr
		}
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if _, err := tx.Exec(`DELETE FROM recycle_bin_items WHERE id = ?`, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return maintenanceWarning
}

// matchingRecycleLinksTx refuses to discard a conflicting historical snapshot
// merely because its entity ID matches the one being restored.
func matchingRecycleLinksTx(tx *sql.Tx, lk recycleLinkSnapshot) (bool, error) {
	rows, err := tx.Query(`SELECT payload_json FROM recycle_bin_items WHERE item_type='link' AND entity_id=?`, lk.ID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	exists := false
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return false, err
		}
		var prior recycleLinkSnapshot
		if err := json.Unmarshal([]byte(payload), &prior); err != nil {
			return false, fmt.Errorf("读取已有连线回收站快照失败: %w", err)
		}
		if !reflect.DeepEqual(prior, lk) {
			return false, fmt.Errorf("回收站包含相同编号且端点不同或内容/证据不同的连线快照: %s", lk.ID)
		}
		exists = true
	}
	return exists, rows.Err()
}

func clearMatchingRecycleLinksTx(tx *sql.Tx, lk recycleLinkSnapshot) error {
	if _, err := matchingRecycleLinksTx(tx, lk); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM recycle_bin_items WHERE item_type='link' AND entity_id=?`, lk.ID)
	return err
}

// preserveRecycleLinkTx avoids creating another independent snapshot when the
// same link is already retained by a different device's deletion.
func preserveRecycleLinkTx(tx *sql.Tx, lk recycleLinkSnapshot, now string) error {
	exists, err := matchingRecycleLinksTx(tx, lk)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	payload, err := json.Marshal(lk)
	if err != nil {
		return err
	}
	rbID := "rb_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	title := fmt.Sprintf("%s:%s ↔ %s:%s", lk.SrcHostname, lk.SrcPortName, lk.DstHostname, lk.DstPortName)
	summary := fmt.Sprintf("%s | %s (端口冲突保留)", UsageDisplayLabel(lk.LinkUsage), emptyFallback(lk.FiberType, lk.PartCategory))
	_, err = tx.Exec(`INSERT INTO recycle_bin_items (id, item_type, entity_id, batch_id, title, summary, payload_json, deleted_at)
		VALUES (?, 'link', ?, '', ?, ?, ?, ?)`, rbID, lk.ID, title, summary, string(payload), now)
	return err
}

func sameRecycleLinkEndpoints(a, b recycleLinkSnapshot) bool {
	// Confirmation fingerprints are directional. A reverse link is not the
	// same persisted identity for idempotent restoration.
	return a.SrcDeviceID == b.SrcDeviceID && a.SrcInterfaceID == b.SrcInterfaceID && a.DstDeviceID == b.DstDeviceID && a.DstInterfaceID == b.DstInterfaceID
}

// tryRestoreLinkTx distinguishes expected conflicts from SQL failures. A false
// restored result with no reason means the same link already exists (idempotent).
func tryRestoreLinkTx(tx *sql.Tx, lk recycleLinkSnapshot, now string, opticMap map[string]model.OpticModuleDict, fiberMap map[string]model.FiberTypeDict) (restored bool, reason string, err error) {
	if lk.ID == "" || lk.SrcInterfaceID == lk.DstInterfaceID {
		return false, "连线快照缺少编号或两端使用同一端口", nil
	}
	var srcDevice, srcInterface, dstDevice, dstInterface string
	err = tx.QueryRow(`SELECT src_device_id, src_interface_id, dst_device_id, dst_interface_id FROM project_links WHERE id = ?`, lk.ID).
		Scan(&srcDevice, &srcInterface, &dstDevice, &dstInterface)
	exists := err == nil
	if err != nil && err != sql.ErrNoRows {
		return false, "", fmt.Errorf("检查已恢复连线失败: %w", err)
	}
	if exists && !sameRecycleLinkEndpoints(recycleLinkSnapshot{SrcDeviceID: srcDevice, SrcInterfaceID: srcInterface, DstDeviceID: dstDevice, DstInterfaceID: dstInterface}, lk) {
		return false, "相同编号的连线已存在且端点不同", nil
	}
	var srcOcc, dstOcc sql.NullString
	if err := tx.QueryRow(`SELECT occupied_link_id FROM device_interfaces WHERE id = ? AND device_id = ?`, lk.SrcInterfaceID, lk.SrcDeviceID).Scan(&srcOcc); err != nil {
		if err == sql.ErrNoRows {
			return false, fmt.Sprintf("%s:%s 接口已不存在", lk.SrcHostname, lk.SrcPortName), nil
		}
		return false, "", fmt.Errorf("读取源接口占用失败: %w", err)
	}
	if err := tx.QueryRow(`SELECT occupied_link_id FROM device_interfaces WHERE id = ? AND device_id = ?`, lk.DstInterfaceID, lk.DstDeviceID).Scan(&dstOcc); err != nil {
		if err == sql.ErrNoRows {
			return false, fmt.Sprintf("%s:%s 接口已不存在", lk.DstHostname, lk.DstPortName), nil
		}
		return false, "", fmt.Errorf("读取目标接口占用失败: %w", err)
	}
	if srcOcc.Valid && srcOcc.String != "" && srcOcc.String != lk.ID {
		return false, fmt.Sprintf("%s:%s 已被其他连线占用", lk.SrcHostname, lk.SrcPortName), nil
	}
	if dstOcc.Valid && dstOcc.String != "" && dstOcc.String != lk.ID {
		return false, fmt.Sprintf("%s:%s 已被其他连线占用", lk.DstHostname, lk.DstPortName), nil
	}
	// Check both endpoint columns; old/stale occupied_link_id markers must not
	// allow an interface already used as the opposite endpoint to be reused.
	var conflicts int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_links WHERE id != ? AND
		(src_interface_id IN (?, ?) OR dst_interface_id IN (?, ?))`,
		lk.ID, lk.SrcInterfaceID, lk.DstInterfaceID, lk.SrcInterfaceID, lk.DstInterfaceID).Scan(&conflicts); err != nil {
		return false, "", fmt.Errorf("检查连线端口冲突失败: %w", err)
	}
	if conflicts > 0 {
		return false, "端口已被其他连线使用", nil
	}
	// Re-read both endpoints and current dictionaries. Only identical complete
	// saved evidence can authorize the original blocking media issue set.
	src, err := inspectInterfaceTx(tx, lk.SrcInterfaceID)
	if err != nil {
		return false, "", fmt.Errorf("读取源接口能力失败: %w", err)
	}
	dst, err := inspectInterfaceTx(tx, lk.DstInterfaceID)
	if err != nil {
		return false, "", fmt.Errorf("读取目标接口能力失败: %w", err)
	}
	if src.devID != lk.SrcDeviceID || dst.devID != lk.DstDeviceID {
		return false, "快照端口所属设备已改变", nil
	}
	lk.SpaceType, lk.IsCrossRoom, lk.IsCrossCabinet = ComputeSpaceClassification(src.region, src.room, src.cabinet, dst.region, dst.room, dst.cabinet)
	ctx := LinkMediaContext{
		SrcInterfaceSpecCode: src.specCode, DstInterfaceSpecCode: dst.specCode,
		SrcHostname: src.hostname, SrcPortName: src.portName, SrcConnector: src.connector, SrcPortRate: src.portRate, SrcSupportedRates: src.supportedRates, SrcPortRole: src.portRole,
		DstHostname: dst.hostname, DstPortName: dst.portName, DstConnector: dst.connector, DstPortRate: dst.portRate, DstSupportedRates: dst.supportedRates, DstPortRole: dst.portRole,
		PartCategory: lk.PartCategory, SrcOpticType: lk.SrcOpticType, DstOpticType: lk.DstOpticType, FiberType: lk.FiberType, SpaceType: lk.SpaceType,
	}
	_, _, _, _, _, rateErr := NegotiatePortRates(src.hostname, src.portName, src.portRate, src.supportedRates, dst.hostname, dst.portName, dst.portRate, dst.supportedRates)
	if rateErr != "" {
		return false, "连线速率不兼容：" + rateErr, nil
	}
	media := ValidateLinkMedia(ctx, opticMap, fiberMap)
	var evidence *model.LinkMediaConfirmation
	if len(media.Errors) > 0 {
		link := model.ProjectLink{ID: lk.ID, SrcDeviceID: lk.SrcDeviceID, SrcInterfaceID: lk.SrcInterfaceID, DstDeviceID: lk.DstDeviceID, DstInterfaceID: lk.DstInterfaceID}
		matched, err := MatchesLinkMediaConfirmation(lk.MediaConfirmation, link, ctx, media, opticMap, fiberMap)
		if err != nil {
			return false, "", err
		}
		if !matched {
			return false, "介质校验失败或原人工确认证据已失效：" + strings.Join(media.Errors, "；"), nil
		}
		evidence = lk.MediaConfirmation
	}
	if exists {
		var part, srcOpt, dstOpt, fiber string
		if err := tx.QueryRow("SELECT part_category,src_optic_type,dst_optic_type,fiber_type FROM project_links WHERE id=?", lk.ID).Scan(&part, &srcOpt, &dstOpt, &fiber); err != nil {
			return false, "", err
		}
		if part != lk.PartCategory || srcOpt != lk.SrcOpticType || dstOpt != lk.DstOpticType || fiber != lk.FiberType {
			return false, "相同编号的连线已存在且介质配置不同", nil
		}
	}
	if !exists {
		restoredTags, tagErr := model.NormalizeLinkTags(lk.Tags)
		if tagErr != nil {
			return false, "", fmt.Errorf("恢复连线标签失败: %w", tagErr)
		}
		restoredTagsJSON, _ := json.Marshal(restoredTags)
		if _, err := tx.Exec(`
			INSERT INTO project_links (
				id, src_device_id, src_interface_id, dst_device_id, dst_interface_id,
				part_category, src_optic_type, dst_optic_type, fiber_type, cable_length,
				link_group, link_usage, space_type, is_cross_room, is_cross_cabinet,
				remark, tags_json, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, lk.ID, lk.SrcDeviceID, lk.SrcInterfaceID, lk.DstDeviceID, lk.DstInterfaceID,
			lk.PartCategory, lk.SrcOpticType, lk.DstOpticType, lk.FiberType, lk.CableLength,
			lk.LinkGroup, lk.LinkUsage, lk.SpaceType, lk.IsCrossRoom, lk.IsCrossCabinet,
			lk.Remark, string(restoredTagsJSON), lk.CreatedAt, now); err != nil {
			return false, "", fmt.Errorf("恢复连线记录失败: %w", err)
		}
	}
	result, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = ? WHERE id IN (?, ?)
		AND (occupied_link_id IS NULL OR occupied_link_id = '' OR occupied_link_id = ?)`,
		lk.ID, lk.SrcInterfaceID, lk.DstInterfaceID, lk.ID)
	if err != nil {
		return false, "", fmt.Errorf("恢复接口占用失败: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, "", err
	}
	if n != 2 {
		return false, "", fmt.Errorf("恢复接口占用失败：预期更新 2 个接口，实际 %d", n)
	}
	if err := StoreLinkMediaConfirmationTx(tx, lk.ID, evidence); err != nil {
		return false, "", fmt.Errorf("恢复连线人工确认证据失败: %w", err)
	}
	return !exists, "", nil
}

func pruneProjectBackups(projDir string, keep int, protected ...string) error {
	return pruneProjectBackupsWithFS(projDir, keep, os.ReadDir, os.Remove, protected...)
}

// Read/Info failures abort before pruning: an unknown timestamp must not make a
// valid backup appear oldest. Individual removal failures are collected so the
// remaining excess files can still be cleaned and the operation can be retried.
func pruneProjectBackupsWithFS(projDir string, keep int, readDir func(string) ([]os.DirEntry, error), remove func(string) error, protected ...string) error {
	if keep <= 0 {
		return nil
	}
	entries, err := readDir(projDir)
	if err != nil {
		return fmt.Errorf("读取快照保留目录 %s 失败: %w", projDir, err)
	}
	type bkFile struct {
		name      string
		modTime   time.Time
		protected bool
	}
	var files []bkFile
	var infoErrors []error
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".ltopo") {
			continue
		}
		info, err := ent.Info()
		if err != nil {
			infoErrors = append(infoErrors, fmt.Errorf("读取快照 %s 信息失败: %w", ent.Name(), err))
			continue
		}
		isProtected := false
		for _, name := range protected {
			if ent.Name() == name {
				isProtected = true
				break
			}
		}
		files = append(files, bkFile{name: ent.Name(), modTime: info.ModTime(), protected: isProtected})
	}
	if err := errors.Join(infoErrors...); err != nil {
		return err
	}
	if len(files) <= keep {
		return nil
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].protected != files[j].protected {
			return files[i].protected
		}
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.After(files[j].modTime)
		}
		return files[i].name > files[j].name
	})
	var removeErrors []error
	for _, f := range files[keep:] {
		if f.protected {
			continue
		}
		if err := remove(filepath.Join(projDir, f.name)); err != nil && !os.IsNotExist(err) {
			removeErrors = append(removeErrors, fmt.Errorf("删除过期快照 %s 失败: %w", f.name, err))
		}
	}
	return errors.Join(removeErrors...)
}

func sanitizeBackupReason(reason string) string {
	r := sanitizeFilename(strings.TrimSpace(reason))
	r = strings.ReplaceAll(r, " ", "_")
	r = strings.ReplaceAll(r, "..", "_")
	if r == "" || r == "." {
		return "manual"
	}
	return r
}

func extractBackupReason(filename string) string {
	stem := strings.TrimSuffix(filename, ".ltopo")
	// Format: 20060102_150405_000_reason or legacy 20060102_150405_reason
	parts := strings.SplitN(stem, "_", 4)
	if len(parts) == 4 && len(parts[2]) == 3 {
		return parts[3]
	}
	legacy := strings.SplitN(stem, "_", 3)
	if len(legacy) < 3 {
		return stem
	}
	return legacy[2]
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	_, cpErr := io.Copy(out, in)
	syncErr := out.Sync()
	closeErr := out.Close()
	if cpErr != nil {
		_ = os.Remove(tmp)
		return cpErr
	}
	if syncErr != nil {
		_ = os.Remove(tmp)
		return syncErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func validateBackupSQLiteIntegrity(path string) error {
	if !isValidSQLiteFile(path) {
		return fmt.Errorf("备份文件不存在或非有效 SQLite 文件")
	}
	db, err := database.OpenExistingSQLite(path, true)
	if err != nil {
		return fmt.Errorf("无法打开备份数据库: %w", err)
	}
	defer db.Close()

	if _, err := db.Exec(`PRAGMA trusted_schema = OFF`); err != nil {
		return fmt.Errorf("禁用备份数据库可信模式失败: %w", err)
	}
	var objectName string
	err = db.QueryRow(`SELECT name FROM sqlite_master WHERE type IN ('trigger', 'view') OR UPPER(COALESCE(sql, '')) LIKE 'CREATE VIRTUAL TABLE%' LIMIT 1`).Scan(&objectName)
	if err == nil {
		return fmt.Errorf("备份包含不允许的数据库对象: %s", objectName)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("检查备份数据库对象失败: %w", err)
	}
	var qc string
	if err := db.QueryRow(`PRAGMA quick_check`).Scan(&qc); err != nil || !strings.EqualFold(strings.TrimSpace(qc), "ok") {
		return fmt.Errorf("备份数据库完整性校验失败 (%v / %s)", err, qc)
	}
	var uv int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&uv); err != nil {
		return fmt.Errorf("读取备份版本号失败: %w", err)
	}
	if uv > config.ProjectSchemaVersion {
		return fmt.Errorf("备份版本 (v%d) 高于当前软件支持版本 (v%d)", uv, config.ProjectSchemaVersion)
	}
	var tbl string
	if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name='project_devices'`).Scan(&tbl); err != nil {
		return fmt.Errorf("备份缺少核心数据表 project_devices，无法恢复")
	}
	return nil
}

func isValidSQLiteFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	hdr := make([]byte, 16)
	n, _ := io.ReadFull(f, hdr)
	return n == 16 && string(hdr) == "SQLite format 3\x00"
}

func maxIntLocal(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ResolveBackupPath validates and returns the on-disk .ltopo backup path for a project (F2).
func (s *BackupService) ResolveBackupPath(projectID, backupID string) (string, error) {
	if s.backupsDir == "" {
		return "", fmt.Errorf("未配置备份目录")
	}
	if _, err := s.projMgr.ResolveProjectDBPath(projectID); err != nil {
		return "", err
	}
	safeName := filepath.Base(strings.TrimSpace(backupID))
	if safeName == "" || safeName == "." || safeName == ".." || safeName != backupID || !strings.HasSuffix(safeName, ".ltopo") || strings.Contains(safeName, "..") {
		return "", fmt.Errorf("无效的快照文件名: %s", backupID)
	}
	projDir := filepath.Join(s.backupsDir, filepath.Base(projectID))
	if info, err := os.Lstat(projDir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("备份工程目录无效或为符号链接: %s", projDir)
	}
	full := filepath.Join(projDir, safeName)
	info, err := os.Lstat(full)
	if err != nil {
		return "", fmt.Errorf("读取快照文件 %s 失败: %w", safeName, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("快照必须为普通文件，不能为符号链接: %s", safeName)
	}
	return full, nil
}
