package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	mu         sync.Mutex
	globalDB   *sql.DB
	projMgr    *database.ProjectDBManager
	backupsDir string
}

func NewBackupService(globalDB *sql.DB, projMgr *database.ProjectDBManager, backupsDir string) *BackupService {
	return &BackupService{
		globalDB:   globalDB,
		projMgr:    projMgr,
		backupsDir: backupsDir,
	}
}

// CreateBackup checkpoints WAL and creates a point-in-time .ltopo backup in backups/<projectID>/.
func (s *BackupService) CreateBackup(projectID, reason string) (*model.BackupItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createBackupLocked(projectID, reason)
}

func (s *BackupService) createBackupLocked(projectID, reason string) (*model.BackupItem, error) {
	if s.backupsDir == "" {
		return nil, fmt.Errorf("未配置备份目录")
	}
	srcPath, err := s.projMgr.ResolveProjectDBPath(projectID)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(srcPath); err != nil {
		return nil, fmt.Errorf("工程文件不存在: %w", err)
	}
	if err := s.projMgr.CheckpointProject(projectID); err != nil {
		return nil, fmt.Errorf("工程 WAL 落盘失败，已中止备份（原工程数据不受影响）: %w", err)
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
		}
		filename = fmt.Sprintf("%s_%03d_%s.ltopo", ts, seq, reasonClean)
		dstPath = filepath.Join(projDir, filename)
	}

	if err := copyFileAtomic(srcPath, dstPath); err != nil {
		return nil, fmt.Errorf("写入备份文件失败: %w", err)
	}
	pruneProjectBackups(projDir, maxBackupsPerProject)

	info, _ := os.Stat(dstPath)
	var sz int64
	if info != nil {
		sz = info.Size()
	}
	logger.Info("backup_svc", "Created backup proj=%s file=%s reason=%s", projectID, filename, reasonClean)
	return &model.BackupItem{
		ID:        filename,
		ProjectID: projectID,
		Filename:  filename,
		Reason:    reasonClean,
		SizeBytes: sz,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}, nil
}

// ArchiveDeletedProject saves a final snapshot to backups/_deleted_projects/ before deleting a project.
func (s *BackupService) ArchiveDeletedProject(projectID, srcPath string) {
	if s.backupsDir == "" || srcPath == "" {
		return
	}
	if _, err := os.Stat(srcPath); err != nil {
		return
	}
	dir := filepath.Join(s.backupsDir, "_deleted_projects")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return
	}
	dst := filepath.Join(dir, fmt.Sprintf("%s_%s.ltopo", filepath.Base(projectID), time.Now().Format("20060102_150405")))
	if err := copyFileAtomic(srcPath, dst); err != nil {
		logger.Warn("backup_svc", "Archive deleted project %s failed: %v", projectID, err)
	}
	_ = os.RemoveAll(filepath.Join(s.backupsDir, filepath.Base(projectID)))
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
	if _, err := s.projMgr.ResolveProjectDBPath(projectID); err != nil {
		return nil, err
	}
	projDir := filepath.Join(s.backupsDir, filepath.Base(projectID))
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
		info, err := ent.Info()
		if err != nil {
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

// RestoreBackup saves a pre_restore snapshot, safely closes the live DB, replaces the .ltopo file, and reloads it.
func (s *BackupService) RestoreBackup(projectID, backupID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	safeID := filepath.Base(strings.TrimSpace(backupID))
	if safeID == "" || safeID == "." || safeID == ".." || safeID != backupID || !strings.HasSuffix(safeID, ".ltopo") {
		return fmt.Errorf("无效的备份文件名")
	}

	livePath, err := s.projMgr.ResolveProjectDBPath(projectID)
	if err != nil {
		return err
	}
	backupPath := filepath.Join(s.backupsDir, filepath.Base(projectID), safeID)
	if err := validateBackupSQLiteIntegrity(backupPath); err != nil {
		return err
	}

	// Stage backup into sibling temp file first so interrupted copies never corrupt the live .ltopo
	tmpPath := livePath + ".restore.tmp"
	if err := copyFileAtomic(backupPath, tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("暂存待恢复备份文件失败: %w", err)
	}

	// Save safety snapshot before overwriting live project DB (fail fast if snapshot cannot be taken)
	if _, err := s.createBackupLocked(projectID, "pre_restore"); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("恢复前创建安全保护快照失败，已中止覆盖: %w", err)
	}

	// Close the live handle and replace the file while holding the project manager lock,
	// so a concurrent GetProjectDB cannot re-open the .ltopo between close and rename
	// (open handles make os.Rename fail on Windows and leave the project closed with the old DB).
	if err := s.projMgr.SwapProjectFile(projectID, func() error {
		for _, suffix := range []string{"-wal", "-shm"} {
			_ = os.Remove(livePath + suffix)
		}
		if err := os.Rename(tmpPath, livePath); err != nil {
			return fmt.Errorf("原子替换工程文件失败: %w", err)
		}
		return nil
	}); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return fmt.Errorf("重新加载已恢复的项目失败: %w", err)
	}
	meta := readProjectMeta(pdb)
	if meta.Name != "" {
		now := time.Now().Format("2006-01-02 15:04:05")
		if _, regErr := s.globalDB.Exec(`
			UPDATE projects_registry SET name=?, project_code=?, customer=?, author=?, version=?, description=?, updated_at=?
			WHERE id=?
		`, meta.Name, meta.ProjectCode, meta.Customer, meta.Author, emptyFallback(meta.Version, "v1.0"), meta.Description, now, projectID); regErr != nil {
			logger.Warn("backup_svc", "Restore proj=%s succeeded but registry metadata sync failed: %v", projectID, regErr)
			return fmt.Errorf("工程文件已恢复，但同步工程注册表元数据失败，项目列表显示的名称/编号可能滞后: %w", regErr)
		}
	}
	logger.Info("backup_svc", "Restored backup proj=%s from=%s", projectID, safeID)
	return nil
}

// DeleteBackup removes a specific backup snapshot file.
func (s *BackupService) DeleteBackup(projectID, backupID string) error {
	safeID := filepath.Base(strings.TrimSpace(backupID))
	if safeID == "" || safeID != backupID || !strings.HasSuffix(safeID, ".ltopo") {
		return fmt.Errorf("无效的备份文件名")
	}
	backupPath := filepath.Join(s.backupsDir, filepath.Base(projectID), safeID)
	if err := os.Remove(backupPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// --- Recycle Bin (Soft-Deleted Devices & Links) ---

type recycleDeviceRow struct {
	ID                   string  `json:"id"`
	Hostname             string  `json:"hostname"`
	TemplateID           string  `json:"template_id"`
	TemplateSnapshotJSON string  `json:"template_snapshot_json"`
	Vendor               string  `json:"vendor"`
	Category             string  `json:"category"`
	FormFactor           string  `json:"form_factor"`
	Model                string  `json:"model"`
	Role                 string  `json:"role"`
	Tier                 string  `json:"tier"`
	Status               string  `json:"status"`
	SerialNo             string  `json:"serial_no"`
	Region               string  `json:"region"`
	Room                 string  `json:"room"`
	Cabinet              string  `json:"cabinet"`
	UStart               *int    `json:"u_start"`
	UHeight              int     `json:"u_height"`
	PowerW               float64 `json:"power_w"`
	WeightKg             float64 `json:"weight_kg"`
	MgmtIP               string  `json:"mgmt_ip"`
	ChassisReady         int     `json:"chassis_ready"`
	OnCanvas             int     `json:"on_canvas"`
	CanvasX              float64 `json:"canvas_x"`
	CanvasY              float64 `json:"canvas_y"`
	CanvasColor          string  `json:"canvas_color"`
	Remark               string  `json:"remark"`
	CreatedAt            string  `json:"created_at"`
	UpdatedAt            string  `json:"updated_at"`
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
	ID             string   `json:"id"`
	SrcDeviceID    string   `json:"src_device_id"`
	SrcInterfaceID string   `json:"src_interface_id"`
	DstDeviceID    string   `json:"dst_device_id"`
	DstInterfaceID string   `json:"dst_interface_id"`
	PartCategory   string   `json:"part_category"`
	SrcOpticType   string   `json:"src_optic_type"`
	DstOpticType   string   `json:"dst_optic_type"`
	FiberType      string   `json:"fiber_type"`
	CableLength    *float64 `json:"cable_length"`
	LinkGroup      string   `json:"link_group"`
	LinkUsage      string   `json:"link_usage"`
	SpaceType      string   `json:"space_type"`
	IsCrossRoom    string   `json:"is_cross_room"`
	IsCrossCabinet string   `json:"is_cross_cabinet"`
	Remark         string   `json:"remark"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
	SrcHostname    string   `json:"src_hostname"`
	SrcPortName    string   `json:"src_port_name"`
	DstHostname    string   `json:"dst_hostname"`
	DstPortName    string   `json:"dst_port_name"`
}

type recycleDeviceSnapshot struct {
	Device     recycleDeviceRow        `json:"device"`
	Cards      []recycleChassisCardRow `json:"cards"`
	Interfaces []recycleInterfaceRow   `json:"interfaces"`
	Links      []recycleLinkSnapshot   `json:"links"`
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
	var uStart sql.NullInt64
	err := tx.QueryRow(`
		SELECT id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
		       role, tier, status, serial_no, region, room, cabinet, u_start, u_height, power_w, weight_kg, mgmt_ip,
		       chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, remark, created_at, updated_at
		FROM project_devices WHERE id = ?
	`, deviceID).Scan(
		&d.ID, &d.Hostname, &d.TemplateID, &d.TemplateSnapshotJSON, &d.Vendor, &d.Category, &d.FormFactor, &d.Model,
		&d.Role, &d.Tier, &d.Status, &d.SerialNo, &d.Region, &d.Room, &d.Cabinet, &uStart, &d.UHeight, &d.PowerW, &d.WeightKg, &d.MgmtIP,
		&d.ChassisReady, &d.OnCanvas, &d.CanvasX, &d.CanvasY, &d.CanvasColor, &d.Remark, &d.CreatedAt, &d.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return "", "", 0, nil
	}
	if err != nil {
		return "", "", 0, err
	}
	if uStart.Valid {
		v := int(uStart.Int64)
		d.UStart = &v
	}

	snap := recycleDeviceSnapshot{Device: d}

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
	iRows.Close()

	lRows, err := tx.Query(`
		SELECT l.id, l.src_device_id, l.src_interface_id, l.dst_device_id, l.dst_interface_id,
		       l.part_category, l.src_optic_type, l.dst_optic_type, l.fiber_type, l.cable_length,
		       l.link_group, l.link_usage, l.space_type, l.is_cross_room, l.is_cross_cabinet,
		       l.remark, l.created_at, l.updated_at,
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
		if err := lRows.Scan(
			&lk.ID, &lk.SrcDeviceID, &lk.SrcInterfaceID, &lk.DstDeviceID, &lk.DstInterfaceID,
			&lk.PartCategory, &lk.SrcOpticType, &lk.DstOpticType, &lk.FiberType, &cl,
			&lk.LinkGroup, &lk.LinkUsage, &lk.SpaceType, &lk.IsCrossRoom, &lk.IsCrossCabinet,
			&lk.Remark, &lk.CreatedAt, &lk.UpdatedAt,
			&lk.SrcHostname, &lk.SrcPortName, &lk.DstHostname, &lk.DstPortName,
		); err != nil {
			lRows.Close()
			return "", "", 0, err
		}
		if cl.Valid {
			v := cl.Float64
			lk.CableLength = &v
		}
		snap.Links = append(snap.Links, lk)
	}
	lRows.Close()

	payload, _ := json.Marshal(snap)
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
	err := tx.QueryRow(`
		SELECT l.id, l.src_device_id, l.src_interface_id, l.dst_device_id, l.dst_interface_id,
		       l.part_category, l.src_optic_type, l.dst_optic_type, l.fiber_type, l.cable_length,
		       l.link_group, l.link_usage, l.space_type, l.is_cross_room, l.is_cross_cabinet,
		       l.remark, l.created_at, l.updated_at,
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
		&lk.Remark, &lk.CreatedAt, &lk.UpdatedAt,
		&lk.SrcHostname, &lk.SrcPortName, &lk.DstHostname, &lk.DstPortName,
	)
	if err == sql.ErrNoRows {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if cl.Valid {
		v := cl.Float64
		lk.CableLength = &v
	}

	payload, _ := json.Marshal(lk)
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
				role, tier, status, serial_no, region, room, cabinet, u_start, u_height, power_w, weight_kg, mgmt_ip,
				chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, remark, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, d.ID, d.Hostname, d.TemplateID, d.TemplateSnapshotJSON, d.Vendor, d.Category, d.FormFactor, d.Model,
			d.Role, d.Tier, emptyFallback(d.Status, "new"), d.SerialNo, d.Region, d.Room, d.Cabinet, d.UStart, maxIntLocal(1, d.UHeight), d.PowerW, d.WeightKg, d.MgmtIP,
			d.ChassisReady, d.OnCanvas, d.CanvasX, d.CanvasY, d.CanvasColor, d.Remark, d.CreatedAt, now); err != nil {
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
		for _, lk := range snap.Links {
			ok, reason := tryRestoreLinkTx(tx, lk, now)
			if ok {
				res.RestoredLinks++
				_, _ = tx.Exec(`DELETE FROM recycle_bin_items WHERE item_type = 'link' AND entity_id = ?`, lk.ID)
			} else if reason != "" {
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
		ok, reason := tryRestoreLinkTx(tx, lk, now)
		if !ok {
			return nil, fmt.Errorf("无法恢复连线：%s", reason)
		}
		res.RestoredLinks = 1
		res.Message = fmt.Sprintf("已恢复连线 %s(%s) ↔ %s(%s)", lk.SrcHostname, lk.SrcPortName, lk.DstHostname, lk.DstPortName)

	default:
		return nil, fmt.Errorf("不支持的回收站类型: %s", itemType)
	}

	if _, err := tx.Exec(`DELETE FROM recycle_bin_items WHERE id = ?`, itemID); err != nil {
		return nil, err
	}
	if len(skippedSnaps) > 0 {
		nowStr := time.Now().Format("2006-01-02 15:04:05")
		for _, sk := range skippedSnaps {
			skJSON, _ := json.Marshal(sk)
			rbID := "rb_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
			title := fmt.Sprintf("%s:%s ↔ %s:%s", sk.SrcHostname, sk.SrcPortName, sk.DstHostname, sk.DstPortName)
			summary := fmt.Sprintf("%s | %s (恢复设备时端口冲突保留)", UsageDisplayLabel(sk.LinkUsage), emptyFallback(sk.FiberType, sk.PartCategory))
			if _, err := tx.Exec(`
				INSERT INTO recycle_bin_items (id, item_type, entity_id, batch_id, title, summary, payload_json, deleted_at)
				VALUES (?, 'link', ?, '', ?, ?, ?, ?)
			`, rbID, sk.ID, title, summary, string(skJSON), nowStr); err != nil {
				return nil, err
			}
		}
	}
	if err := EnsureProjectCabinetsMaterializedTx(tx, GetProjectDefaultRackU(tx)); err != nil {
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
	seenLinkKeys := make(map[string]bool)
	appendUniqueLink := func(lk recycleLinkSnapshot) {
		key := lk.ID
		if key == "" {
			key = lk.SrcInterfaceID + "::" + lk.DstInterfaceID
		}
		if seenLinkKeys[key] {
			return
		}
		seenLinkKeys[key] = true
		pendingLinks = append(pendingLinks, lk)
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
					role, tier, status, serial_no, region, room, cabinet, u_start, u_height, power_w, weight_kg, mgmt_ip,
					chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, remark, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, d.ID, d.Hostname, d.TemplateID, d.TemplateSnapshotJSON, d.Vendor, d.Category, d.FormFactor, d.Model,
				d.Role, d.Tier, emptyFallback(d.Status, "new"), d.SerialNo, d.Region, d.Room, d.Cabinet, d.UStart, maxIntLocal(1, d.UHeight), d.PowerW, d.WeightKg, d.MgmtIP,
				d.ChassisReady, d.OnCanvas, d.CanvasX, d.CanvasY, d.CanvasColor, d.Remark, d.CreatedAt, now); err != nil {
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
			res.RestoredDevices++
			for _, lk := range snap.Links {
				appendUniqueLink(lk)
			}
		case "link":
			var lk recycleLinkSnapshot
			if err := json.Unmarshal([]byte(ent.payloadJSON), &lk); err != nil {
				return nil, fmt.Errorf("解析连线回收站快照失败: %w", err)
			}
			appendUniqueLink(lk)
		default:
			return nil, fmt.Errorf("不支持的回收站类型: %s", ent.itemType)
		}
	}

	// Phase B: Deduplicated restoration of all attached links across the batch
	var skippedSnaps []recycleLinkSnapshot
	for _, lk := range pendingLinks {
		ok, reason := tryRestoreLinkTx(tx, lk, now)
		if ok {
			res.RestoredLinks++
			_, _ = tx.Exec(`DELETE FROM recycle_bin_items WHERE item_type = 'link' AND entity_id = ?`, lk.ID)
		} else if reason != "" {
			res.SkippedLinks = append(res.SkippedLinks, reason)
			skippedSnaps = append(skippedSnaps, lk)
		}
	}

	if res.RestoredDevices == 0 && len(pendingLinks) > 0 && res.RestoredLinks == 0 {
		return nil, fmt.Errorf("整批连线恢复失败：%s", strings.Join(res.SkippedLinks, "；"))
	}

	if _, err := tx.Exec(`DELETE FROM recycle_bin_items WHERE batch_id = ?`, cleanBatch); err != nil {
		return nil, err
	}
	for _, sk := range skippedSnaps {
		skJSON, _ := json.Marshal(sk)
		rbID := "rb_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		title := fmt.Sprintf("%s:%s ↔ %s:%s", sk.SrcHostname, sk.SrcPortName, sk.DstHostname, sk.DstPortName)
		summary := fmt.Sprintf("%s | %s (整批恢复时端口冲突保留)", UsageDisplayLabel(sk.LinkUsage), emptyFallback(sk.FiberType, sk.PartCategory))
		if _, err := tx.Exec(`
			INSERT INTO recycle_bin_items (id, item_type, entity_id, batch_id, title, summary, payload_json, deleted_at)
			VALUES (?, 'link', ?, '', ?, ?, ?, ?)
		`, rbID, sk.ID, title, summary, string(skJSON), now); err != nil {
			return nil, err
		}
	}

	if err := EnsureProjectCabinetsMaterializedTx(tx, GetProjectDefaultRackU(tx)); err != nil {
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
	var cnt int
	if err := pdb.QueryRow(`SELECT COUNT(*) FROM recycle_bin_items`).Scan(&cnt); err != nil {
		return err
	}
	if cnt > 0 && s.backupsDir != "" {
		if _, bErr := s.CreateBackup(projectID, "before_empty_recycle"); bErr != nil {
			return fmt.Errorf("清空回收站前创建保护备份失败: %w", bErr)
		}
	}
	_, err = pdb.Exec(`DELETE FROM recycle_bin_items`)
	return err
}

func tryRestoreLinkTx(tx *sql.Tx, lk recycleLinkSnapshot, now string) (bool, string) {
	var srcOcc, dstOcc sql.NullString
	err1 := tx.QueryRow(`SELECT occupied_link_id FROM device_interfaces WHERE id = ? AND device_id = ?`, lk.SrcInterfaceID, lk.SrcDeviceID).Scan(&srcOcc)
	if err1 != nil {
		return false, fmt.Sprintf("%s:%s 接口已不存在", lk.SrcHostname, lk.SrcPortName)
	}
	err2 := tx.QueryRow(`SELECT occupied_link_id FROM device_interfaces WHERE id = ? AND device_id = ?`, lk.DstInterfaceID, lk.DstDeviceID).Scan(&dstOcc)
	if err2 != nil {
		return false, fmt.Sprintf("%s:%s 接口已不存在", lk.DstHostname, lk.DstPortName)
	}
	if srcOcc.Valid && srcOcc.String != "" {
		return false, fmt.Sprintf("%s:%s 已被其他连线占用", lk.SrcHostname, lk.SrcPortName)
	}
	if dstOcc.Valid && dstOcc.String != "" {
		return false, fmt.Sprintf("%s:%s 已被其他连线占用", lk.DstHostname, lk.DstPortName)
	}

	var existingID int
	_ = tx.QueryRow(`SELECT COUNT(*) FROM project_links WHERE id = ?`, lk.ID).Scan(&existingID)
	linkID := lk.ID
	if existingID > 0 {
		linkID = "lnk_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	}

	if _, err := tx.Exec(`
		INSERT INTO project_links (
			id, src_device_id, src_interface_id, dst_device_id, dst_interface_id,
			part_category, src_optic_type, dst_optic_type, fiber_type, cable_length,
			link_group, link_usage, space_type, is_cross_room, is_cross_cabinet,
			remark, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, linkID, lk.SrcDeviceID, lk.SrcInterfaceID, lk.DstDeviceID, lk.DstInterfaceID,
		lk.PartCategory, lk.SrcOpticType, lk.DstOpticType, lk.FiberType, lk.CableLength,
		lk.LinkGroup, lk.LinkUsage, lk.SpaceType, lk.IsCrossRoom, lk.IsCrossCabinet,
		lk.Remark, lk.CreatedAt, now); err != nil {
		return false, err.Error()
	}
	if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = ? WHERE id IN (?, ?)`,
		linkID, lk.SrcInterfaceID, lk.DstInterfaceID); err != nil {
		return false, err.Error()
	}
	return true, ""
}

func pruneProjectBackups(projDir string, keep int) {
	if keep <= 0 {
		return
	}
	entries, err := os.ReadDir(projDir)
	if err != nil {
		return
	}
	type bkFile struct {
		name    string
		modTime time.Time
	}
	var files []bkFile
	for _, ent := range entries {
		if !ent.IsDir() && strings.HasSuffix(ent.Name(), ".ltopo") {
			info, iErr := ent.Info()
			mt := time.Time{}
			if iErr == nil {
				mt = info.ModTime()
			}
			files = append(files, bkFile{name: ent.Name(), modTime: mt})
		}
	}
	if len(files) <= keep {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.After(files[j].modTime)
		}
		return files[i].name > files[j].name
	})
	for _, f := range files[keep:] {
		_ = os.Remove(filepath.Join(projDir, f.name))
	}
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
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("无法打开备份数据库: %w", err)
	}
	defer db.Close()
	_, _ = db.Exec(`PRAGMA query_only = ON;`)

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
	if safeName == "" || safeName == "." || safeName == ".." || !strings.HasSuffix(safeName, ".ltopo") || strings.Contains(safeName, "..") {
		return "", fmt.Errorf("无效的快照文件名: %s", backupID)
	}
	full := filepath.Join(s.backupsDir, filepath.Base(projectID), safeName)
	if _, err := os.Stat(full); err != nil {
		return "", fmt.Errorf("快照文件不存在: %s", safeName)
	}
	return full, nil
}
