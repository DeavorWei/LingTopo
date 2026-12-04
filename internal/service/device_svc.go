package service

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// ErrLinkedPortRateSwitch indicates B3 blocked a rate change on an occupied port until the caller explicitly confirms.
type ErrLinkedPortRateSwitch struct {
	AffectedLinkID      string
	AffectedLinkSummary string
	Message             string
}

func (e *ErrLinkedPortRateSwitch) Error() string {
	return e.Message
}

// ValidateOptionalMgmtIP validates optional IPv4 or IPv4/CIDR management address syntax (B6).
func ValidateOptionalMgmtIP(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.Contains(trimmed, "/") {
		pfx, err := netip.ParsePrefix(trimmed)
		if err != nil || !pfx.Addr().Is4() {
			return "", fmt.Errorf("管理 IP 格式无效 [%s]（请输入合法的 IPv4 地址或 CIDR，例如 10.0.0.1 或 10.0.0.1/24）", raw)
		}
		return trimmed, nil
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil || !addr.Is4() {
		return "", fmt.Errorf("管理 IP 格式无效 [%s]（请输入合法的 IPv4 地址，例如 10.0.0.1）", raw)
	}
	return addr.String(), nil
}

// DeviceService handles project device lifecycle, chassis linecard configuration, and port pool management.
type DeviceService struct {
	projMgr   *database.ProjectDBManager
	devCenter *DeviceCenterService
	backupSvc *BackupService
}

func NewDeviceService(projMgr *database.ProjectDBManager, devCenter *DeviceCenterService) *DeviceService {
	return &DeviceService{
		projMgr:   projMgr,
		devCenter: devCenter,
	}
}

// SetBackupService injects BackupService for pre-mass-delete protective snapshots.
func (s *DeviceService) SetBackupService(b *BackupService) {
	s.backupSvc = b
}

// CreateDeviceRequest defines parameters to instantiate a device inside a project.
type CreateDeviceRequest struct {
	Hostname   string  `json:"hostname"`
	TemplateID string  `json:"template_id"`
	Role       string  `json:"role"`
	Tier       string  `json:"tier"`
	Status     string  `json:"status"`
	SerialNo   string  `json:"serial_no"`
	Region     string  `json:"region"`
	Room       string  `json:"room"`
	Cabinet    string  `json:"cabinet"`
	UStart     *int     `json:"u_start"`
	UHeight    int      `json:"u_height"`
	PowerW     *float64 `json:"power_w,omitempty"`
	WeightKg   *float64 `json:"weight_kg,omitempty"`
	MgmtIP     string   `json:"mgmt_ip"`
	OnCanvas    bool    `json:"on_canvas"`
	CanvasX     float64 `json:"canvas_x"`
	CanvasY     float64 `json:"canvas_y"`
	CanvasColor string  `json:"canvas_color"`
	Remark      string  `json:"remark"`
}

// UpdateDeviceRequest defines editable fields of a ProjectDevice.
type UpdateDeviceRequest struct {
	Hostname    string   `json:"hostname"`
	Role        string   `json:"role"`
	Tier        string   `json:"tier"`
	Status      string   `json:"status"`
	SerialNo    string   `json:"serial_no"`
	Region      string   `json:"region"`
	Room        string   `json:"room"`
	Cabinet     string   `json:"cabinet"`
	UStart      *int     `json:"u_start"`
	UHeight     int      `json:"u_height"`
	PowerW      *float64 `json:"power_w,omitempty"`
	WeightKg    *float64 `json:"weight_kg,omitempty"`
	MgmtIP      string   `json:"mgmt_ip"`
	OnCanvas    *bool    `json:"on_canvas"`
	CanvasX     *float64 `json:"canvas_x"`
	CanvasY     *float64 `json:"canvas_y"`
	CanvasColor *string  `json:"canvas_color"`
	Remark      string   `json:"remark"`
}

// NormalizeDeviceStatus validates and normalizes device lifecycle status ("new", "reused", "relocated", "retired").
func NormalizeDeviceStatus(raw string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	switch s {
	case "", "new", "新增", "新购":
		return "new", nil
	case "reused", "利旧":
		return "reused", nil
	case "relocated", "搬迁":
		return "relocated", nil
	case "retired", "替换退网", "退网", "替换":
		return "retired", nil
	default:
		return "", fmt.Errorf("无效的设备状态 [%s]（可选：新增/利旧/搬迁/替换退网）", raw)
	}
}

// UpdateDeviceResult wraps the updated device and any cross-room media change warnings.
type UpdateDeviceResult struct {
	Device        *model.ProjectDevice `json:"device"`
	MediaWarnings []string             `json:"media_warnings"`
}

// SlotCardConfigInput defines a single slot's assigned linecard template.
type SlotCardConfigInput struct {
	SlotNo         string `json:"slot_no"`
	CardTemplateID string `json:"card_template_id"`
}

// ListDevices returns all devices in the project enriched with port counts, chassis cards, and U-conflict status.
func (s *DeviceService) ListDevices(projectID string) ([]model.ProjectDevice, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	conflictMap, err := ComputeDeviceUConflicts(pdb)
	if err != nil {
		return nil, err
	}

	rows, err := pdb.Query(`
		SELECT d.id, d.hostname, d.template_id, d.template_snapshot_json, d.vendor, d.category,
		       d.form_factor, d.model, d.role, d.tier, d.status, d.serial_no, d.region, d.room, d.cabinet, d.u_start, d.u_height,
		       d.power_w, d.weight_kg, d.mgmt_ip, d.chassis_ready, d.on_canvas, d.canvas_x, d.canvas_y, d.canvas_color, d.remark,
		       d.created_at, d.updated_at,
		       (SELECT COUNT(*) FROM device_interfaces i WHERE i.device_id = d.id) AS total_ports,
		       (SELECT COUNT(*) FROM device_interfaces i WHERE i.device_id = d.id AND i.occupied_link_id IS NOT NULL) AS used_ports
		FROM project_devices d
		ORDER BY d.region ASC, d.room ASC, d.cabinet ASC, COALESCE(d.u_start, 999) DESC, d.hostname ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []model.ProjectDevice
	idxByID := make(map[string]int)
	for rows.Next() {
		var d model.ProjectDevice
		var uStart sql.NullInt64
		var chassisReady, onCanvas int
		if err := rows.Scan(
			&d.ID, &d.Hostname, &d.TemplateID, &d.TemplateSnapshotJSON, &d.Vendor, &d.Category,
			&d.FormFactor, &d.Model, &d.Role, &d.Tier, &d.Status, &d.SerialNo, &d.Region, &d.Room, &d.Cabinet, &uStart, &d.UHeight,
			&d.PowerW, &d.WeightKg, &d.MgmtIP, &chassisReady, &onCanvas, &d.CanvasX, &d.CanvasY, &d.CanvasColor, &d.Remark,
			&d.CreatedAt, &d.UpdatedAt, &d.TotalPorts, &d.UsedPorts,
		); err != nil {
			return nil, err
		}
		if d.Status == "" {
			d.Status = "new"
		}
		if uStart.Valid {
			v := int(uStart.Int64)
			d.UStart = &v
		}
		d.URangeText = model.FormatURange(d.UStart, d.UHeight)
		d.ChassisReady = chassisReady == 1
		d.OnCanvas = onCanvas == 1
		d.ChassisCards = []model.DeviceChassisCard{}
		d.LPUSlots = extractLPUSlotsFromSnapshot(d.TemplateSnapshotJSON)

		if msg, bad := conflictMap[d.ID]; bad {
			d.UConflict = true
			d.UConflictDetail = msg
		}
		idxByID[d.ID] = len(devices)
		devices = append(devices, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Attach chassis cards
	cRows, err := pdb.Query(`
		SELECT id, device_id, slot_no, card_template_id, card_model, port_groups_json
		FROM device_chassis_cards
		ORDER BY CAST(slot_no AS INTEGER) ASC, slot_no ASC
	`)
	if err == nil {
		defer cRows.Close()
		for cRows.Next() {
			var cc model.DeviceChassisCard
			var pgJSON string
			if cRows.Scan(&cc.ID, &cc.DeviceID, &cc.SlotNo, &cc.CardTemplateID, &cc.CardModel, &pgJSON) == nil {
				_ = json.Unmarshal([]byte(pgJSON), &cc.PortGroups)
				if idx, ok := idxByID[cc.DeviceID]; ok {
					devices[idx].ChassisCards = append(devices[idx].ChassisCards, cc)
				}
			}
		}
	}

	for i := range devices {
		if len(devices[i].ChassisCards) > 0 {
			var parts []string
			for _, cc := range devices[i].ChassisCards {
				parts = append(parts, fmt.Sprintf("Slot%s:%s", cc.SlotNo, cc.CardModel))
			}
			devices[i].CardsSummary = strings.Join(parts, "; ")
		}
		// Omit bulky snapshot JSON in list view
		devices[i].TemplateSnapshotJSON = ""
	}
	return devices, nil
}

// GetDevice returns a single enriched ProjectDevice.
func (s *DeviceService) GetDevice(projectID, deviceID string) (*model.ProjectDevice, error) {
	list, err := s.ListDevices(projectID)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == deviceID {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("设备不存在: %s", deviceID)
}

// CreateDevice instantiates a device from global Device Center into the project's .ltopo DB.
func (s *DeviceService) CreateDevice(projectID string, req CreateDeviceRequest) (*model.ProjectDevice, error) {
	req.Hostname = strings.TrimSpace(req.Hostname)
	if req.Hostname == "" {
		return nil, fmt.Errorf("设备名称不能为空")
	}

	tpl, err := s.devCenter.GetTemplate(req.TemplateID)
	if err != nil {
		return nil, err
	}

	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	uHeight := req.UHeight
	if uHeight <= 0 {
		uHeight = tpl.UHeight
	}
	if uHeight <= 0 {
		uHeight = 1
	}

	// Enforce rule: modular chassis switches MUST configure linecards before entering topology canvas!
	chassisReady := tpl.FormFactor != "chassis"
	onCanvas := req.OnCanvas
	if !chassisReady {
		onCanvas = false
	}

	expandedPorts, err := ExpandPortGroups(tpl.PortGroups, "")
	if err != nil {
		return nil, err
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var dupCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE LOWER(hostname) = LOWER(?)`, req.Hostname).Scan(&dupCount); err != nil {
		return nil, err
	}
	if dupCount > 0 {
		return nil, fmt.Errorf("设备名称 [%s] 在当前项目中已存在", req.Hostname)
	}

	hasConflict, conflictMsg, err := EnsureCabinetAndValidateUTx(tx, "", req.Region, req.Room, req.Cabinet, req.UStart, uHeight)
	if err != nil {
		return nil, err
	}
	if hasConflict {
		return nil, fmt.Errorf("%s", conflictMsg)
	}

	devID := "dev_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	now := time.Now().Format("2006-01-02 15:04:05")
	snapBytes, _ := json.Marshal(tpl)
	devStatus, statusErr := NormalizeDeviceStatus(req.Status)
	if statusErr != nil {
		return nil, statusErr
	}

	mgmtIP, ipErr := ValidateOptionalMgmtIP(req.MgmtIP)
	if ipErr != nil {
		return nil, ipErr
	}

	canvasColor, colorErr := normalizeOptionalHexColor(req.CanvasColor)
	if colorErr != nil {
		return nil, colorErr
	}

	powerW := tpl.PowerW
	if req.PowerW != nil && *req.PowerW >= 0 {
		powerW = *req.PowerW
	}
	weightKg := tpl.WeightKg
	if req.WeightKg != nil && *req.WeightKg >= 0 {
		weightKg = *req.WeightKg
	}

	_, err = tx.Exec(`
		INSERT INTO project_devices (
			id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
			role, tier, status, serial_no, region, room, cabinet, u_start, u_height, power_w, weight_kg, mgmt_ip, chassis_ready, on_canvas,
			canvas_x, canvas_y, canvas_color, remark, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, devID, req.Hostname, tpl.ID, string(snapBytes), tpl.Vendor, tpl.Category, tpl.FormFactor, tpl.Model,
		strings.TrimSpace(req.Role), strings.TrimSpace(req.Tier), devStatus, strings.TrimSpace(req.SerialNo),
		strings.TrimSpace(req.Region), strings.TrimSpace(req.Room), strings.TrimSpace(req.Cabinet),
		req.UStart, uHeight, powerW, weightKg, mgmtIP, boolToInt(chassisReady), boolToInt(onCanvas),
		req.CanvasX, req.CanvasY, canvasColor, strings.TrimSpace(req.Remark), now, now)
	if err != nil {
		return nil, fmt.Errorf("写入设备实例失败: %w", err)
	}

	if err := insertExpandedInterfacesTx(tx, devID, expandedPorts); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Created project device proj=%s id=%s host=%s model=%s form=%s ports=%d",
		projectID, devID, req.Hostname, tpl.Model, tpl.FormFactor, len(expandedPorts))
	return s.GetDevice(projectID, devID)
}

// ConfigureChassisCards configures linecards in slots of a chassis switch, protects occupied ports, and unlocks canvas placement.
func (s *DeviceService) ConfigureChassisCards(projectID, deviceID string, inputs []SlotCardConfigInput) (*model.ProjectDevice, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	var formFactor, hostname string
	var onCanvas int
	err = pdb.QueryRow(`SELECT hostname, form_factor, on_canvas FROM project_devices WHERE id = ?`, deviceID).
		Scan(&hostname, &formFactor, &onCanvas)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("设备不存在")
	}
	if err != nil {
		return nil, err
	}
	if formFactor != "chassis" {
		return nil, fmt.Errorf("仅框式设备支持配置槽位业务板卡")
	}

	// Build desired slot -> cardTemplate map
	desired := make(map[string]*model.LinecardTemplate)
	for _, in := range inputs {
		slot := strings.TrimSpace(in.SlotNo)
		cardID := strings.TrimSpace(in.CardTemplateID)
		if slot == "" || cardID == "" {
			continue
		}
		if _, dup := desired[slot]; dup {
			return nil, fmt.Errorf("槽位 %s 重复指定了多块板卡", slot)
		}
		cardTpl, err := s.devCenter.GetLinecard(cardID)
		if err != nil {
			return nil, err
		}
		desired[slot] = cardTpl
	}

	if len(desired) == 0 && onCanvas == 1 {
		return nil, fmt.Errorf("框式设备 [%s] 当前已在拓扑画布上，至少需保留 1 块业务板卡", hostname)
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// Query existing cards
	existingCards := make(map[string]string) // slot_no -> card_template_id
	rows, err := tx.Query(`SELECT slot_no, card_template_id FROM device_chassis_cards WHERE device_id = ?`, deviceID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sl, cid string
		if rows.Scan(&sl, &cid) == nil {
			existingCards[sl] = cid
		}
	}
	rows.Close()

	// Check removed or changed slots for occupied links!
	for oldSlot, oldCardID := range existingCards {
		newCard, stillPresent := desired[oldSlot]
		if stillPresent && newCard.ID == oldCardID {
			continue // Unchanged slot: keep interfaces & existing links intact!
		}
		// Check if any port in oldSlot is occupied
		occRows, err := tx.Query(`
			SELECT port_name FROM device_interfaces
			WHERE device_id = ? AND slot_no = ? AND occupied_link_id IS NOT NULL
		`, deviceID, oldSlot)
		if err != nil {
			return nil, err
		}
		var busyPorts []string
		for occRows.Next() {
			var pn string
			if occRows.Scan(&pn) == nil {
				busyPorts = append(busyPorts, pn)
			}
		}
		occRows.Close()
		if len(busyPorts) > 0 {
			return nil, fmt.Errorf("槽位 Slot %s 上已有物理连线占用端口 (%s)，请先删除或迁移相关连线后再更换/拔除该槽位板卡",
				oldSlot, strings.Join(busyPorts, ", "))
		}

		// Safe to remove old slot interfaces & card record
		if _, err := tx.Exec(`DELETE FROM device_interfaces WHERE device_id = ? AND slot_no = ?`, deviceID, oldSlot); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM device_chassis_cards WHERE device_id = ? AND slot_no = ?`, deviceID, oldSlot); err != nil {
			return nil, err
		}
	}

	// Add newly configured or replaced slots
	for slotNo, cardTpl := range desired {
		if oldCardID, ok := existingCards[slotNo]; ok && oldCardID == cardTpl.ID {
			continue
		}
		expanded, err := ExpandPortGroups(cardTpl.PortGroups, slotNo)
		if err != nil {
			return nil, fmt.Errorf("展开槽位 Slot %s 板卡端口失败: %w", slotNo, err)
		}
		pgJSON, _ := json.Marshal(cardTpl.PortGroups)
		ccID := "cc_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		if _, err := tx.Exec(`
			INSERT INTO device_chassis_cards (id, device_id, slot_no, card_template_id, card_model, port_groups_json)
			VALUES (?, ?, ?, ?, ?, ?)
		`, ccID, deviceID, slotNo, cardTpl.ID, cardTpl.CardModel, string(pgJSON)); err != nil {
			return nil, err
		}
		if err := insertExpandedInterfacesTx(tx, deviceID, expanded); err != nil {
			return nil, fmt.Errorf("生成槽位 Slot %s 端口失败: %w", slotNo, err)
		}
	}

	ready := 0
	if len(desired) > 0 {
		ready = 1
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	if _, err := tx.Exec(`UPDATE project_devices SET chassis_ready = ?, updated_at = ? WHERE id = ?`, ready, now, deviceID); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Configured chassis cards proj=%s dev=%s(%s) slots=%d ready=%d",
		projectID, hostname, deviceID, len(desired), ready)
	return s.GetDevice(projectID, deviceID)
}

// UpdateDevice updates device attributes, validates U-slot conflicts, and automatically recalculates all attached links' space classification!
func (s *DeviceService) UpdateDevice(projectID, deviceID string, req UpdateDeviceRequest) (*UpdateDeviceResult, error) {
	req.Hostname = strings.TrimSpace(req.Hostname)
	if req.Hostname == "" {
		return nil, fmt.Errorf("设备名称不能为空")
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

	var formFactor, curStatus, curColor string
	var chassisReady, curOnCanvas, curUHeight int
	var curX, curY, curPowerW, curWeightKg float64
	err = tx.QueryRow(`
		SELECT form_factor, chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, u_height, status, power_w, weight_kg
		FROM project_devices WHERE id = ?
	`, deviceID).Scan(&formFactor, &chassisReady, &curOnCanvas, &curX, &curY, &curColor, &curUHeight, &curStatus, &curPowerW, &curWeightKg)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("设备不存在")
	}
	if err != nil {
		return nil, err
	}

	var dupCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE LOWER(hostname) = LOWER(?) AND id != ?`, req.Hostname, deviceID).Scan(&dupCount); err != nil {
		return nil, err
	}
	if dupCount > 0 {
		return nil, fmt.Errorf("设备名称 [%s] 已存在", req.Hostname)
	}

	uHeight := req.UHeight
	if uHeight <= 0 {
		uHeight = curUHeight
	}
	if uHeight < 1 || uHeight > 48 {
		return nil, fmt.Errorf("占用 U 高需在 1 ~ 48U 之间")
	}

	onCanvas := curOnCanvas == 1
	if req.OnCanvas != nil {
		onCanvas = *req.OnCanvas
	}
	if formFactor == "chassis" && chassisReady == 0 && onCanvas {
		return nil, fmt.Errorf("框式交换机 [%s] 尚未配置业务板卡，请先配置板卡后再放入拓扑画布", req.Hostname)
	}

	canvasX := curX
	if req.CanvasX != nil {
		canvasX = *req.CanvasX
	}
	canvasY := curY
	if req.CanvasY != nil {
		canvasY = *req.CanvasY
	}

	hasConflict, conflictMsg, err := EnsureCabinetAndValidateUTx(tx, deviceID, req.Region, req.Room, req.Cabinet, req.UStart, uHeight)
	if err != nil {
		return nil, err
	}
	if hasConflict {
		return nil, fmt.Errorf("%s", conflictMsg)
	}

	devStatus := curStatus
	if strings.TrimSpace(req.Status) != "" {
		var statusErr error
		devStatus, statusErr = NormalizeDeviceStatus(req.Status)
		if statusErr != nil {
			return nil, statusErr
		}
	} else if devStatus == "" {
		devStatus = "new"
	}

	mgmtIP, ipErr := ValidateOptionalMgmtIP(req.MgmtIP)
	if ipErr != nil {
		return nil, ipErr
	}

	canvasColor := curColor
	if req.CanvasColor != nil {
		var colorErr error
		canvasColor, colorErr = normalizeOptionalHexColor(*req.CanvasColor)
		if colorErr != nil {
			return nil, colorErr
		}
	}

	powerW := curPowerW
	if req.PowerW != nil && *req.PowerW >= 0 {
		powerW = *req.PowerW
	}
	weightKg := curWeightKg
	if req.WeightKg != nil && *req.WeightKg >= 0 {
		weightKg = *req.WeightKg
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	_, err = tx.Exec(`
		UPDATE project_devices SET
			hostname=?, role=?, tier=?, status=?, serial_no=?, region=?, room=?, cabinet=?, u_start=?, u_height=?,
			power_w=?, weight_kg=?, mgmt_ip=?, on_canvas=?, canvas_x=?, canvas_y=?, canvas_color=?, remark=?, updated_at=?
		WHERE id=?
	`, req.Hostname, strings.TrimSpace(req.Role), strings.TrimSpace(req.Tier), devStatus, strings.TrimSpace(req.SerialNo),
		strings.TrimSpace(req.Region), strings.TrimSpace(req.Room), strings.TrimSpace(req.Cabinet), req.UStart, uHeight,
		powerW, weightKg, mgmtIP, boolToInt(onCanvas), canvasX, canvasY, canvasColor,
		strings.TrimSpace(req.Remark), now, deviceID)
	if err != nil {
		return nil, err
	}

	// Global SSoT linkage: recalculate space classification for all links touching this device!
	warnings, err := RecalculateDeviceLinksSpaceTx(tx, deviceID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	dev, err := s.GetDevice(projectID, deviceID)
	if err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Updated device proj=%s id=%s host=%s warnings=%d", projectID, deviceID, req.Hostname, len(warnings))
	return &UpdateDeviceResult{
		Device:        dev,
		MediaWarnings: warnings,
	}, nil
}

// UpdateDevicePositions batch-updates canvas coordinates and on_canvas state (enforcing chassis_ready guard).
func (s *DeviceService) UpdateDevicePositions(projectID string, patches []model.DevicePositionPatch) error {
	if len(patches) == 0 {
		return nil
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().Format("2006-01-02 15:04:05")
	for _, p := range patches {
		if p.OnCanvas {
			var host, ff string
			var ready int
			err := tx.QueryRow(`SELECT hostname, form_factor, chassis_ready FROM project_devices WHERE id = ?`, p.ID).
				Scan(&host, &ff, &ready)
			if err == nil && ff == "chassis" && ready == 0 {
				return fmt.Errorf("框式设备 [%s] 尚未配置板卡，无法放入拓扑画布", host)
			}
		}
		if _, err := tx.Exec(`
			UPDATE project_devices SET on_canvas=?, canvas_x=?, canvas_y=?, updated_at=? WHERE id=?
		`, boolToInt(p.OnCanvas), p.CanvasX, p.CanvasY, now, p.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteDevice snapshots the device and its links to recycle_bin_items, deletes it, and frees peer interfaces.
func (s *DeviceService) DeleteDevice(projectID, deviceID string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := SnapshotDeviceToRecycleBinTx(tx, deviceID); err != nil {
		return fmt.Errorf("保存设备回收站快照失败: %w", err)
	}

	// Release peer interfaces occupied by links connected to this device
	_, err = tx.Exec(`
		UPDATE device_interfaces
		SET occupied_link_id = NULL
		WHERE occupied_link_id IN (
			SELECT id FROM project_links WHERE src_device_id = ? OR dst_device_id = ?
		)
	`, deviceID, deviceID)
	if err != nil {
		return err
	}

	if _, err := tx.Exec(`DELETE FROM project_links WHERE src_device_id = ? OR dst_device_id = ?`, deviceID, deviceID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM project_devices WHERE id = ?`, deviceID); err != nil {
		return err
	}
	if err := PruneRecycleBinTx(tx, ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	logger.Info("device_svc", "Deleted device proj=%s id=%s", projectID, deviceID)
	return nil
}

func dedupNonEmptyIDs(raw []string) []string {
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, id := range raw {
		clean := strings.TrimSpace(id)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

// PreviewBatchDeleteDevices returns exact device/link impact counts prior to batch deletion confirmation.
func (s *DeviceService) PreviewBatchDeleteDevices(projectID string, deviceIDs []string) (*model.BatchDeleteDevicesPreview, error) {
	cleanIDs := dedupNonEmptyIDs(deviceIDs)
	if len(cleanIDs) == 0 {
		return &model.BatchDeleteDevicesPreview{DeviceHostnamesSample: []string{}}, nil
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	placeholders := strings.TrimRight(strings.Repeat("?,", len(cleanIDs)), ",")
	args := make([]any, len(cleanIDs))
	for i, id := range cleanIDs {
		args[i] = id
	}

	rows, err := pdb.Query(fmt.Sprintf(`SELECT id, hostname FROM project_devices WHERE id IN (%s) ORDER BY hostname ASC`, placeholders), args...)
	if err != nil {
		return nil, err
	}
	var validIDs []string
	var samples []string
	for rows.Next() {
		var id, host string
		if scanErr := rows.Scan(&id, &host); scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		validIDs = append(validIDs, id)
		if len(samples) < 5 {
			samples = append(samples, host)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	if len(validIDs) == 0 {
		return &model.BatchDeleteDevicesPreview{DeviceHostnamesSample: []string{}}, nil
	}

	vp := strings.TrimRight(strings.Repeat("?,", len(validIDs)), ",")
	vArgs := make([]any, len(validIDs))
	for i, id := range validIDs {
		vArgs[i] = id
	}
	twoArgs := make([]any, 0, len(validIDs)*2)
	twoArgs = append(twoArgs, vArgs...)
	twoArgs = append(twoArgs, vArgs...)

	lRows, err := pdb.Query(fmt.Sprintf(`
		SELECT id, src_device_id, dst_device_id FROM project_links
		WHERE src_device_id IN (%s) OR dst_device_id IN (%s)
	`, vp, vp), twoArgs...)
	if err != nil {
		return nil, err
	}
	validSet := make(map[string]bool, len(validIDs))
	for _, id := range validIDs {
		validSet[id] = true
	}
	devsWithLinks := make(map[string]bool)
	linkCount := 0
	for lRows.Next() {
		var lid, srcID, dstID string
		if scanErr := lRows.Scan(&lid, &srcID, &dstID); scanErr != nil {
			lRows.Close()
			return nil, scanErr
		}
		linkCount++
		if validSet[srcID] {
			devsWithLinks[srcID] = true
		}
		if validSet[dstID] {
			devsWithLinks[dstID] = true
		}
	}
	if err := lRows.Err(); err != nil {
		lRows.Close()
		return nil, err
	}
	lRows.Close()

	return &model.BatchDeleteDevicesPreview{
		DeviceCount:           len(validIDs),
		DevicesWithLinks:      len(devsWithLinks),
		AffectedLinkCount:     linkCount,
		DeviceHostnamesSample: samples,
	}, nil
}

// BatchDeleteDevices atomically snapshots all selected devices & attached links into one recycle batch,
// releases peer ports, deletes links & devices, and prunes recycle bin history.
func (s *DeviceService) BatchDeleteDevices(projectID string, deviceIDs []string) (*model.BatchDeleteDevicesResult, error) {
	cleanIDs := dedupNonEmptyIDs(deviceIDs)
	if len(cleanIDs) == 0 {
		return nil, fmt.Errorf("请至少选择 1 台要删除的设备")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	// Resolve valid existing device IDs before taking protective mass-delete backup
	placeholders := strings.TrimRight(strings.Repeat("?,", len(cleanIDs)), ",")
	args := make([]any, len(cleanIDs))
	for i, id := range cleanIDs {
		args[i] = id
	}
	dRows, err := pdb.Query(fmt.Sprintf(`SELECT id, hostname FROM project_devices WHERE id IN (%s) ORDER BY hostname ASC`, placeholders), args...)
	if err != nil {
		return nil, err
	}
	var validIDs []string
	var firstHost string
	for dRows.Next() {
		var id, host string
		if scanErr := dRows.Scan(&id, &host); scanErr != nil {
			dRows.Close()
			return nil, scanErr
		}
		if firstHost == "" {
			firstHost = host
		}
		validIDs = append(validIDs, id)
	}
	if err := dRows.Err(); err != nil {
		dRows.Close()
		return nil, err
	}
	dRows.Close()

	if len(validIDs) == 0 {
		return nil, fmt.Errorf("所选设备不存在或已被删除")
	}

	if len(validIDs) >= 100 && s.backupSvc != nil {
		if _, bErr := s.backupSvc.CreateBackup(projectID, "before_mass_delete"); bErr != nil {
			return nil, fmt.Errorf("大规模批删前创建保护快照失败: %w", bErr)
		}
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	batchID := "batch_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")

	// Step 1: Snapshot every device BEFORE deleting any links so attached links are captured intact on each snapshot
	for _, id := range validIDs {
		if err := SnapshotDeviceToRecycleBinWithBatchTx(tx, id, batchID); err != nil {
			return nil, fmt.Errorf("保存批量删除回收站快照失败: %w", err)
		}
	}

	vp := strings.TrimRight(strings.Repeat("?,", len(validIDs)), ",")
	vArgs := make([]any, len(validIDs))
	for i, id := range validIDs {
		vArgs[i] = id
	}
	twoArgs := make([]any, 0, len(validIDs)*2)
	twoArgs = append(twoArgs, vArgs...)
	twoArgs = append(twoArgs, vArgs...)

	var affectedLinks int
	_ = tx.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM project_links WHERE src_device_id IN (%s) OR dst_device_id IN (%s)`, vp, vp), twoArgs...).Scan(&affectedLinks)

	// Step 2: Release peer interfaces occupied by links touching any deleted device
	if _, err := tx.Exec(fmt.Sprintf(`
		UPDATE device_interfaces
		SET occupied_link_id = NULL
		WHERE occupied_link_id IN (
			SELECT id FROM project_links WHERE src_device_id IN (%s) OR dst_device_id IN (%s)
		)
	`, vp, vp), twoArgs...); err != nil {
		return nil, err
	}

	// Step 3: Delete links & devices
	if _, err := tx.Exec(fmt.Sprintf(`DELETE FROM project_links WHERE src_device_id IN (%s) OR dst_device_id IN (%s)`, vp, vp), twoArgs...); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`DELETE FROM project_devices WHERE id IN (%s)`, vp), vArgs...); err != nil {
		return nil, err
	}

	// Step 4: Prune old recycle bin items while protecting current batchID
	if err := PruneRecycleBinTx(tx, batchID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("已批量删除 %d 台设备（%s 等）及 %d 条关联连线", len(validIDs), firstHost, affectedLinks)
	if len(validIDs) == 1 {
		summary = fmt.Sprintf("已删除设备 %s 及 %d 条关联连线", firstHost, affectedLinks)
	}
	logger.Info("device_svc", "Batch deleted devices proj=%s count=%d links=%d batch=%s", projectID, len(validIDs), affectedLinks, batchID)
	return &model.BatchDeleteDevicesResult{
		DeletedDeviceCount: len(validIDs),
		DeletedLinkCount:   affectedLinks,
		BatchID:            batchID,
		Summary:            summary,
	}, nil
}

// ListDeviceInterfaces returns all expanded physical ports for a device with peer connection summary.
func (s *DeviceService) ListDeviceInterfaces(projectID, deviceID string) ([]model.DeviceInterface, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	rows, err := pdb.Query(`
		SELECT i.id, i.device_id, i.slot_no, i.interface_spec_code, i.port_name, i.port_index,
		       i.connector, i.port_rate, i.supported_rates_json, i.port_role, i.occupied_link_id,
		       CASE
		           WHEN l.id IS NULL THEN ''
		           WHEN l.src_interface_id = i.id THEN dst_d.hostname || ' (' || dst_i.port_name || ')'
		           ELSE src_d.hostname || ' (' || src_i.port_name || ')'
		       END AS peer_summary
		FROM device_interfaces i
		LEFT JOIN project_links l ON i.occupied_link_id = l.id
		LEFT JOIN project_devices src_d ON l.src_device_id = src_d.id
		LEFT JOIN device_interfaces src_i ON l.src_interface_id = src_i.id
		LEFT JOIN project_devices dst_d ON l.dst_device_id = dst_d.id
		LEFT JOIN device_interfaces dst_i ON l.dst_interface_id = dst_i.id
		WHERE i.device_id = ?
		ORDER BY CASE WHEN i.slot_no = '' THEN 0 ELSE CAST(i.slot_no AS INTEGER) END ASC,
		         i.slot_no ASC, i.port_index ASC, i.port_name ASC
	`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []model.DeviceInterface
	for rows.Next() {
		var it model.DeviceInterface
		var ratesJSON string
		var occ sql.NullString
		if err := rows.Scan(
			&it.ID, &it.DeviceID, &it.SlotNo, &it.InterfaceSpecCode, &it.PortName, &it.PortIndex,
			&it.Connector, &it.PortRate, &ratesJSON, &it.PortRole, &occ, &it.PeerSummary,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(ratesJSON), &it.SupportedRates)
		if occ.Valid && occ.String != "" {
			s := occ.String
			it.OccupiedLinkID = &s
		}
		list = append(list, it)
	}
	return list, rows.Err()
}

// SwitchInterfaceRate updates active port_rate for free multi-rate ports (for linked ports, use SwitchInterfaceRateWithConfirm).
func (s *DeviceService) SwitchInterfaceRate(projectID, interfaceID, newRate string) error {
	_, err := s.SwitchInterfaceRateWithConfirm(projectID, interfaceID, newRate, false)
	return err
}

// SwitchInterfaceRateWithConfirm updates active port_rate for multi-rate ports with B3 occupied-link guard & media re-validation.
func (s *DeviceService) SwitchInterfaceRateWithConfirm(projectID, interfaceID, newRate string, confirmLinked bool) (*model.SwitchInterfaceRateResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	var ratesJSON, portName, curRate string
	var occupied sql.NullString
	err = pdb.QueryRow(`
		SELECT port_name, port_rate, supported_rates_json, occupied_link_id
		FROM device_interfaces WHERE id = ?
	`, interfaceID).Scan(&portName, &curRate, &ratesJSON, &occupied)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("接口不存在")
	}
	if err != nil {
		return nil, err
	}
	var supported []string
	_ = json.Unmarshal([]byte(ratesJSON), &supported)
	newRate = strings.TrimSpace(newRate)
	if newRate == "" {
		return nil, fmt.Errorf("目标速率不能为空")
	}
	if len(supported) > 0 && !slices.Contains(supported, newRate) {
		return nil, fmt.Errorf("该接口不支持切换至速率 %s（支持范围: %s）", newRate, strings.Join(supported, "/"))
	}

	res := &model.SwitchInterfaceRateResult{
		Updated:  true,
		Warnings: []string{},
	}

	if occupied.Valid && strings.TrimSpace(occupied.String) != "" && newRate != curRate {
		linkID := strings.TrimSpace(occupied.String)
		links, lErr := queryEnrichedLinks(pdb, "l.id = ?", []any{linkID})
		linkSummary := linkID
		if lErr == nil && len(links) > 0 {
			l := links[0]
			linkSummary = fmt.Sprintf("%s(%s) ↔ %s(%s)", l.SrcHostname, l.SrcPortName, l.DstHostname, l.DstPortName)
		}
		if !confirmLinked {
			return nil, &ErrLinkedPortRateSwitch{
				AffectedLinkID:      linkID,
				AffectedLinkSummary: linkSummary,
				Message:             fmt.Sprintf("接口 [%s] 已被物理连线 [%s] 占用，确认切换速率为 %s 并同步复核模块/对端速率吗？", portName, linkSummary, newRate),
			}
		}
		res.AffectedLinkID = linkID
		res.AffectedLinkSummary = linkSummary
	}

	if _, err := pdb.Exec(`UPDATE device_interfaces SET port_rate = ? WHERE id = ?`, newRate, interfaceID); err != nil {
		return nil, err
	}

	// Re-validate attached link after rate switch so user receives immediate mismatch warnings
	if res.AffectedLinkID != "" {
		links, lErr := queryEnrichedLinks(pdb, "l.id = ?", []any{res.AffectedLinkID})
		if lErr == nil && len(links) > 0 {
			l := links[0]
			var opticMap map[string]model.OpticModuleDict
			var fiberMap map[string]model.FiberTypeDict
			dictOK := s.devCenter == nil // no devCenter means the whole path is already degraded; keep legacy behaviour
			if s.devCenter != nil {
				var dictErr error
				opticMap, fiberMap, dictErr = s.devCenter.GetMediaDicts()
				dictOK = dictErr == nil
				if dictErr != nil {
					res.Warnings = append(res.Warnings, "光模块/光纤字典加载失败，已跳过速率切换后的介质复核，请稍后手动执行自检: "+dictErr.Error())
					logger.Warn("device_svc", "SwitchInterfaceRate re-validate skipped, media dict load failed: %v", dictErr)
				}
			}
			if dictOK {
				valRes := ValidateLinkMedia(LinkMediaContext{
					SrcHostname:       l.SrcHostname,
					SrcPortName:       l.SrcPortName,
					SrcConnector:      l.SrcConnector,
					SrcPortRate:       l.SrcPortRate,
					SrcSupportedRates: l.SrcSupportedRates,
					DstHostname:       l.DstHostname,
					DstPortName:       l.DstPortName,
					DstConnector:      l.DstConnector,
					DstPortRate:       l.DstPortRate,
					DstSupportedRates: l.DstSupportedRates,
					PartCategory:      l.PartCategory,
					SrcOpticType:      l.SrcOpticType,
					DstOpticType:      l.DstOpticType,
					FiberType:         l.FiberType,
					SpaceType:         l.SpaceType,
				}, opticMap, fiberMap)
				res.Warnings = append(res.Warnings, valRes.Errors...)
				res.Warnings = append(res.Warnings, valRes.Warnings...)
			}
			if !strings.EqualFold(l.SrcPortRate, l.DstPortRate) && l.SrcPortRate != "" && l.DstPortRate != "" {
				res.Warnings = append(res.Warnings, fmt.Sprintf("当前连线两端端口速率不一致 (%s ↔ %s)，请记得同步调整对端或模块型号", l.SrcPortRate, l.DstPortRate))
			}
		}
	}

	return res, nil
}

func insertExpandedInterfacesTx(tx *sql.Tx, deviceID string, ports []ExpandedPortItem) error {
	if len(ports) == 0 {
		return nil
	}
	stmt, err := tx.Prepare(`
		INSERT INTO device_interfaces (
			id, device_id, slot_no, interface_spec_code, port_name, port_index,
			connector, port_rate, supported_rates_json, port_role, occupied_link_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, p := range ports {
		iid := "if_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		ratesJSON, _ := json.Marshal(p.SupportedRates)
		if _, err := stmt.Exec(
			iid, deviceID, p.SlotNo, p.InterfaceSpecCode, p.PortName, p.PortIndex,
			p.Connector, p.PortRate, string(ratesJSON), p.PortRole,
		); err != nil {
			return err
		}
	}
	return nil
}

func extractLPUSlotsFromSnapshot(snap string) []string {
	if snap == "" || snap == "{}" {
		return nil
	}
	var tpl model.DeviceTemplate
	if json.Unmarshal([]byte(snap), &tpl) == nil {
		return tpl.ChassisSlots.LPUSlots
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

var hexColorPattern = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

func normalizeOptionalHexColor(raw string) (string, error) {
	c := strings.TrimSpace(raw)
	if c == "" {
		return "", nil
	}
	if !hexColorPattern.MatchString(c) {
		return "", fmt.Errorf("无效的颜色代码 [%s]，请使用 #RRGGBB 或 #RGB 格式", raw)
	}
	return strings.ToLower(c), nil
}

// BatchUpdateDeviceColors sets or clears canvas_color across multiple selected devices atomically.
func (s *DeviceService) BatchUpdateDeviceColors(projectID string, deviceIDs []string, color string) error {
	if len(deviceIDs) == 0 {
		return nil
	}
	normColor, err := normalizeOptionalHexColor(color)
	if err != nil {
		return err
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().Format("2006-01-02 15:04:05")
	for _, id := range deviceIDs {
		if strings.TrimSpace(id) == "" {
			continue
		}
		if _, err := tx.Exec(`UPDATE project_devices SET canvas_color = ?, updated_at = ? WHERE id = ?`, normColor, now, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CloneDevice duplicates an existing device (including chassis cards & expanded ports, excluding occupied links and U-slot to avoid conflicts).
func (s *DeviceService) CloneDevice(projectID, sourceDeviceID string, offsetX, offsetY float64) (*model.ProjectDevice, error) {
	src, err := s.GetDevice(projectID, sourceDeviceID)
	if err != nil {
		return nil, err
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	var snapJSON string
	if err := pdb.QueryRow(`SELECT template_snapshot_json FROM project_devices WHERE id = ?`, sourceDeviceID).Scan(&snapJSON); err != nil {
		return nil, err
	}

	existingNames := make(map[string]bool)
	rows, err := pdb.Query(`SELECT hostname FROM project_devices`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var h string
		if rows.Scan(&h) == nil {
			existingNames[strings.ToLower(strings.TrimSpace(h))] = true
		}
	}
	rows.Close()

	newHost := generateNextCloneHostname(src.Hostname, existingNames)
	if offsetX == 0 && offsetY == 0 {
		offsetX = 40
		offsetY = 40
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	devID := "dev_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	now := time.Now().Format("2006-01-02 15:04:05")
	_, err = tx.Exec(`
		INSERT INTO project_devices (
			id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
			role, tier, status, serial_no, region, room, cabinet, u_start, u_height, power_w, weight_kg, mgmt_ip,
			chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, remark, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, NULL, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?)
	`, devID, newHost, src.TemplateID, snapJSON, src.Vendor, src.Category, src.FormFactor, src.Model,
		src.Role, src.Tier, emptyFallback(src.Status, "new"), src.Region, src.Room, src.Cabinet, maxInt(1, src.UHeight),
		src.PowerW, src.WeightKg, boolToInt(src.ChassisReady), boolToInt(src.ChassisReady), src.CanvasX+offsetX, src.CanvasY+offsetY,
		src.CanvasColor, src.Remark, now, now)
	if err != nil {
		return nil, fmt.Errorf("复制设备失败: %w", err)
	}

	if src.FormFactor == "chassis" {
		for _, cc := range src.ChassisCards {
			pgJSON, _ := json.Marshal(cc.PortGroups)
			ccID := "cc_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
			if _, err := tx.Exec(`
				INSERT INTO device_chassis_cards (id, device_id, slot_no, card_template_id, card_model, port_groups_json)
				VALUES (?, ?, ?, ?, ?, ?)
			`, ccID, devID, cc.SlotNo, cc.CardTemplateID, cc.CardModel, string(pgJSON)); err != nil {
				return nil, err
			}
			expanded, expErr := ExpandPortGroups(cc.PortGroups, cc.SlotNo)
			if expErr != nil {
				return nil, expErr
			}
			if err := insertExpandedInterfacesTx(tx, devID, expanded); err != nil {
				return nil, err
			}
		}
	} else {
		var tpl model.DeviceTemplate
		if json.Unmarshal([]byte(snapJSON), &tpl) == nil {
			expanded, expErr := ExpandPortGroups(tpl.PortGroups, "")
			if expErr != nil {
				return nil, expErr
			}
			if err := insertExpandedInterfacesTx(tx, devID, expanded); err != nil {
				return nil, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Cloned device proj=%s src=%s -> id=%s host=%s", projectID, sourceDeviceID, devID, newHost)
	return s.GetDevice(projectID, devID)
}

var trailingDigitsRegex = regexp.MustCompile(`^(.*?)(\d+)$`)

func generateNextCloneHostname(base string, existingLower map[string]bool) string {
	trimmed := strings.TrimSpace(base)
	if m := trailingDigitsRegex.FindStringSubmatch(trimmed); len(m) == 3 {
		prefix := m[1]
		numStr := m[2]
		width := len(numStr)
		val, err := strconv.Atoi(numStr)
		if err == nil {
			for step := 1; step <= 999; step++ {
				cand := fmt.Sprintf("%s%0*d", prefix, width, val+step)
				if !existingLower[strings.ToLower(cand)] {
					return cand
				}
			}
		}
	}
	for step := 1; step <= 999; step++ {
		cand := fmt.Sprintf("%s-Copy%d", trimmed, step)
		if !existingLower[strings.ToLower(cand)] {
			return cand
		}
	}
	return trimmed + "-" + uuid.NewString()[:4]
}

// BatchCreateDevices creates multiple devices from one template atomically with U-slot validation and canvas auto-placement (C1).
func (s *DeviceService) BatchCreateDevices(projectID string, req model.BatchCreateDevicesRequest) (*model.BatchCreateDevicesResult, error) {
	if len(req.Items) == 0 {
		return nil, fmt.Errorf("请至少提供 1 条待创建设备记录")
	}
	if len(req.Items) > 200 {
		return nil, fmt.Errorf("单次批量创建上限为 200 台设备（当前 %d 台）", len(req.Items))
	}

	tpl, err := s.devCenter.GetTemplate(req.TemplateID)
	if err != nil {
		return nil, err
	}
	devStatus, statusErr := NormalizeDeviceStatus(req.Status)
	if statusErr != nil {
		return nil, statusErr
	}
	expandedPorts, err := ExpandPortGroups(tpl.PortGroups, "")
	if err != nil {
		return nil, err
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

	// Preload existing hostnames case-insensitively + current canvas count
	existingHosts := make(map[string]bool)
	hRows, err := tx.Query(`SELECT hostname FROM project_devices`)
	if err != nil {
		return nil, err
	}
	for hRows.Next() {
		var h string
		if hRows.Scan(&h) == nil {
			existingHosts[strings.ToLower(strings.TrimSpace(h))] = true
		}
	}
	hRows.Close()

	var baseCanvasIdx int
	_ = tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE on_canvas = 1`).Scan(&baseCanvasIdx)

	chassisReady := tpl.FormFactor != "chassis"
	placeOnCanvas := req.OnCanvas && chassisReady
	snapBytes, _ := json.Marshal(tpl)
	now := time.Now().Format("2006-01-02 15:04:05")

	res := &model.BatchCreateDevicesResult{
		Devices: make([]model.ProjectDevice, 0, len(req.Items)),
	}
	createdIDs := make([]string, 0, len(req.Items))

	for idx, it := range req.Items {
		host := strings.TrimSpace(it.Hostname)
		if host == "" {
			return nil, fmt.Errorf("第 %d 条设备名称不能为空", idx+1)
		}
		lowerHost := strings.ToLower(host)
		if existingHosts[lowerHost] {
			return nil, fmt.Errorf("第 %d 条设备名称 [%s] 重复或已在项目中存在", idx+1, host)
		}
		existingHosts[lowerHost] = true

		uHeight := it.UHeight
		if uHeight <= 0 {
			uHeight = tpl.UHeight
		}
		if uHeight <= 0 {
			uHeight = 1
		}

		reg := strings.TrimSpace(it.Region)
		rm := strings.TrimSpace(it.Room)
		cab := strings.TrimSpace(it.Cabinet)
		mgmtIP, ipErr := ValidateOptionalMgmtIP(it.MgmtIP)
		if ipErr != nil {
			return nil, fmt.Errorf("第 %d 条 [%s] %v", idx+1, host, ipErr)
		}
		hasConflict, conflictMsg, cErr := EnsureCabinetAndValidateUTx(tx, "", reg, rm, cab, it.UStart, uHeight)
		if cErr != nil {
			return nil, cErr
		}
		if hasConflict {
			return nil, fmt.Errorf("第 %d 条 [%s] %s", idx+1, host, conflictMsg)
		}

		var cx, cy float64
		if placeOnCanvas {
			cx = float64(120 + (baseCanvasIdx%6)*185)
			cy = float64(120 + (baseCanvasIdx/6)*145)
			baseCanvasIdx++
			res.AutoPlacedCount++
		}

		devID := "dev_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		if _, err := tx.Exec(`
			INSERT INTO project_devices (
				id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
				role, tier, status, serial_no, region, room, cabinet, u_start, u_height, power_w, weight_kg, mgmt_ip,
				chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, remark, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?)
		`, devID, host, tpl.ID, string(snapBytes), tpl.Vendor, tpl.Category, tpl.FormFactor, tpl.Model,
			strings.TrimSpace(req.Role), strings.TrimSpace(req.Tier), devStatus, strings.TrimSpace(it.SerialNo),
			reg, rm, cab, it.UStart, uHeight, tpl.PowerW, tpl.WeightKg, mgmtIP,
			boolToInt(chassisReady), boolToInt(placeOnCanvas), cx, cy, strings.TrimSpace(it.Remark), now, now); err != nil {
			return nil, fmt.Errorf("批量创建第 %d 条 [%s] 失败: %w", idx+1, host, err)
		}
		if err := insertExpandedInterfacesTx(tx, devID, expandedPorts); err != nil {
			return nil, err
		}
		createdIDs = append(createdIDs, devID)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	res.CreatedCount = len(createdIDs)
	allDevs, err := s.ListDevices(projectID)
	if err == nil {
		idSet := make(map[string]bool, len(createdIDs))
		for _, id := range createdIDs {
			idSet[id] = true
		}
		for _, d := range allDevs {
			if idSet[d.ID] {
				res.Devices = append(res.Devices, d)
			}
		}
	}
	logger.Info("device_svc", "Batch created devices proj=%s count=%d model=%s", projectID, res.CreatedCount, tpl.Model)
	return res, nil
}

// BatchUpdateDevices updates location/role/tier/status for selected devices and recalculates link spaces (C5).
func (s *DeviceService) BatchUpdateDevices(projectID string, req model.BatchUpdateDevicesRequest) (*model.BatchUpdateDevicesResult, error) {
	if len(req.DeviceIDs) == 0 {
		return &model.BatchUpdateDevicesResult{MediaWarnings: []string{}}, nil
	}
	var normStatus string
	if req.Status != nil {
		st, stErr := NormalizeDeviceStatus(*req.Status)
		if stErr != nil {
			return nil, stErr
		}
		normStatus = st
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

	now := time.Now().Format("2006-01-02 15:04:05")
	defaultRackU := GetProjectDefaultRackU(tx)
	updated := 0

	for _, id := range req.DeviceIDs {
		var hostname, curReg, curRm, curCab, curRole, curTier, curStatus string
		var curUStart sql.NullInt64
		var curUH int
		err := tx.QueryRow(`SELECT hostname, region, room, cabinet, u_start, u_height, role, tier, status FROM project_devices WHERE id = ?`, id).
			Scan(&hostname, &curReg, &curRm, &curCab, &curUStart, &curUH, &curRole, &curTier, &curStatus)
		if err != nil {
			continue
		}
		locChanged := false
		if req.Region != nil {
			curReg = strings.TrimSpace(*req.Region)
			locChanged = true
		}
		if req.Room != nil {
			curRm = strings.TrimSpace(*req.Room)
			locChanged = true
		}
		if req.Cabinet != nil {
			curCab = strings.TrimSpace(*req.Cabinet)
			locChanged = true
		}
		if req.Role != nil {
			curRole = strings.TrimSpace(*req.Role)
		}
		if req.Tier != nil {
			curTier = strings.TrimSpace(*req.Tier)
		}
		if req.Status != nil {
			curStatus = normStatus
		}

		if curRm != "" && curCab != "" {
			if locChanged && curUStart.Valid && curUStart.Int64 > 0 {
				uVal := int(curUStart.Int64)
				hasConflict, conflictMsg, uErr := EnsureCabinetAndValidateUTx(tx, id, curReg, curRm, curCab, &uVal, maxInt(1, curUH))
				if uErr != nil {
					return nil, uErr
				}
				if hasConflict {
					return nil, fmt.Errorf("设备 [%s] 批量变更机房/机柜失败：%s", hostname, conflictMsg)
				}
			} else {
				regNorm := emptyFallback(curReg, "默认区域")
				cabID := "cab_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
				_, _ = tx.Exec(`
					INSERT OR IGNORE INTO project_cabinets (id, region, room, cabinet, total_u, sort_order, remark)
					VALUES (?, ?, ?, ?, ?, 0, '')
				`, cabID, regNorm, curRm, curCab, defaultRackU)
			}
		}

		if _, err := tx.Exec(`
			UPDATE project_devices SET region=?, room=?, cabinet=?, role=?, tier=?, status=?, updated_at=? WHERE id=?
		`, curReg, curRm, curCab, curRole, curTier, curStatus, now, id); err != nil {
			return nil, err
		}
		updated++
	}

	warnings, err := RecalculateAllLinksSpaceTx(tx, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if warnings == nil {
		warnings = []string{}
	}
	logger.Info("device_svc", "Batch updated devices proj=%s count=%d", projectID, updated)
	return &model.BatchUpdateDevicesResult{
		UpdatedCount:  updated,
		MediaWarnings: warnings,
	}, nil
}

// AllocateMgmtIPs assigns sequential unused IPv4 addresses within a subnet to devices lacking management IPs (B6).
func (s *DeviceService) AllocateMgmtIPs(projectID string, req model.AllocateMgmtIPRequest) (*model.AllocateMgmtIPResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	cidrStr := strings.TrimSpace(req.CIDR)
	if cidrStr == "" {
		_ = pdb.QueryRow(`SELECT value FROM project_meta WHERE key = 'settings_mgmt_subnet_cidr'`).Scan(&cidrStr)
		cidrStr = strings.TrimSpace(cidrStr)
	}
	if cidrStr == "" {
		return nil, fmt.Errorf("请指定管理网段 CIDR（如 10.0.0.0/24）或在项目设置中预设管理网段")
	}
	pfx, err := netip.ParsePrefix(cidrStr)
	if err != nil || !pfx.Addr().Is4() {
		return nil, fmt.Errorf("管理网段 CIDR 格式无效 [%s]，请使用 IPv4 CIDR（如 10.0.0.0/24）", cidrStr)
	}
	pfx = pfx.Masked()
	bits := pfx.Bits()
	if bits > 30 {
		return nil, fmt.Errorf("管理网段掩码 /%d 过小，至少需要 /30 及以上网段", bits)
	}

	baseBytes := pfx.Addr().As4()
	netInt := binary.BigEndian.Uint32(baseBytes[:])
	hostBits := 32 - bits
	if hostBits > 20 {
		// Prevent absurdly large iteration; /12 covers >1M hosts
		hostBits = 20
	}
	bcastInt := netInt + (uint32(1) << hostBits) - 1
	startInt := netInt + 1
	endInt := bcastInt - 1

	if strings.TrimSpace(req.StartIP) != "" {
		stAddr, sErr := netip.ParseAddr(strings.TrimSpace(req.StartIP))
		if sErr != nil || !stAddr.Is4() || !pfx.Contains(stAddr) {
			return nil, fmt.Errorf("起始 IP [%s] 无效或不在网段 %s 内", req.StartIP, pfx.String())
		}
		sb := stAddr.As4()
		v := binary.BigEndian.Uint32(sb[:])
		if v > startInt && v <= endInt {
			startInt = v
		}
	}

	rows, err := pdb.Query(`
		SELECT id, hostname, tier, role, region, room, cabinet, mgmt_ip, status
		FROM project_devices
		ORDER BY tier ASC, role ASC, region ASC, room ASC, cabinet ASC, hostname ASC
	`)
	if err != nil {
		return nil, err
	}
	type devRow struct {
		id, hostname, tier, role, region, room, cab, mgmtIP, status string
	}
	var allDevs []devRow
	for rows.Next() {
		var d devRow
		if err := rows.Scan(&d.id, &d.hostname, &d.tier, &d.role, &d.region, &d.room, &d.cab, &d.mgmtIP, &d.status); err != nil {
			rows.Close()
			return nil, err
		}
		allDevs = append(allDevs, d)
	}
	rows.Close()

	targetSet := make(map[string]bool, len(req.DeviceIDs))
	for _, id := range req.DeviceIDs {
		if strings.TrimSpace(id) != "" {
			targetSet[id] = true
		}
	}

	usedIPs := make(map[string]bool)
	var queue []devRow
	skipped := 0
	for _, d := range allDevs {
		if len(targetSet) > 0 && !targetSet[d.id] {
			if ip := stripCIDRSuffix(d.mgmtIP); ip != "" {
				usedIPs[ip] = true
			}
			continue
		}
		if d.status == "retired" {
			if ip := stripCIDRSuffix(d.mgmtIP); ip != "" {
				usedIPs[ip] = true
			}
			skipped++
			continue
		}
		if !req.Overwrite && strings.TrimSpace(d.mgmtIP) != "" {
			if ip := stripCIDRSuffix(d.mgmtIP); ip != "" {
				usedIPs[ip] = true
			}
			skipped++
			continue
		}
		queue = append(queue, d)
	}

	if len(queue) == 0 {
		return &model.AllocateMgmtIPResult{
			AssignedCount: 0,
			SkippedCount:  skipped,
			Assignments:   []model.AllocateMgmtIPItem{},
		}, nil
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().Format("2006-01-02 15:04:05")
	cursor := startInt
	assignments := make([]model.AllocateMgmtIPItem, 0, len(queue))
	for _, d := range queue {
		assigned := ""
		for cursor <= endInt {
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], cursor)
			cursor++
			cand := netip.AddrFrom4(b).String()
			if !usedIPs[cand] {
				usedIPs[cand] = true
				assigned = cand
				break
			}
		}
		if assigned == "" {
			return nil, fmt.Errorf("网段 %s 可用主机 IP 地址不足，无法继续分配（已分配 %d 台，剩余 %d 台）",
				pfx.String(), len(assignments), len(queue)-len(assignments))
		}
		if _, err := tx.Exec(`UPDATE project_devices SET mgmt_ip = ?, updated_at = ? WHERE id = ?`, assigned, now, d.id); err != nil {
			return nil, err
		}
		assignments = append(assignments, model.AllocateMgmtIPItem{
			DeviceID: d.id,
			Hostname: d.hostname,
			MgmtIP:   assigned,
		})
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Allocated %d mgmt IPs in %s proj=%s", len(assignments), pfx.String(), projectID)
	return &model.AllocateMgmtIPResult{
		AssignedCount: len(assignments),
		SkippedCount:  skipped,
		Assignments:   assignments,
	}, nil
}

func stripCIDRSuffix(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, "/"); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

// --- B9: Device Model / Template Migration ---

type occupiedIfMigrationInfo struct {
	interfaceID string
	portName    string
	portRate    string
	connector   string
	portRole    string
	portIndex   int
	linkID      string
	linkSide    string
	peerSummary string
}

// PreviewChangeDeviceTemplate computes port-migration mappings and safety checks before replacing a device's template (B9).
func (s *DeviceService) PreviewChangeDeviceTemplate(projectID, deviceID, newTemplateID string) (*model.ChangeTemplatePreview, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tpl, err := s.devCenter.GetTemplate(strings.TrimSpace(newTemplateID))
	if err != nil {
		return nil, err
	}

	var hostname, oldModel, oldForm string
	var oldUHeight int
	err = pdb.QueryRow(`SELECT hostname, model, form_factor, u_height FROM project_devices WHERE id = ?`, deviceID).
		Scan(&hostname, &oldModel, &oldForm, &oldUHeight)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("设备不存在")
	}
	if err != nil {
		return nil, err
	}

	targetPorts, err := ExpandPortGroups(tpl.PortGroups, "")
	if err != nil {
		return nil, fmt.Errorf("展开目标设备模板端口失败: %w", err)
	}

	var aliases []model.PortAliasDict
	if s.devCenter != nil {
		aliases, _ = s.devCenter.ListPortAliases()
	}

	occList, err := loadOccupiedInterfacesForDevice(pdb, deviceID)
	if err != nil {
		return nil, err
	}

	matched, unmatched := matchOldPortsToNewTemplate(occList, targetPorts, aliases)

	avail := make([]model.ChangeTemplateTargetPort, 0, len(targetPorts))
	for _, p := range targetPorts {
		avail = append(avail, model.ChangeTemplateTargetPort{
			PortName:       p.PortName,
			Connector:      p.Connector,
			PortRate:       p.PortRate,
			SupportedRates: p.SupportedRates,
			PortRole:       p.PortRole,
		})
	}

	var warnings []string
	if tpl.FormFactor == "chassis" {
		warnings = append(warnings, "目标型号为框式设备：更换后将清除原有端口并需重新配置业务板卡后才可入画布。")
	}
	if oldForm == "chassis" && tpl.FormFactor != "chassis" {
		warnings = append(warnings, "原设备为框式设备，更换为固定端口机型后将移除现有板卡槽位记录。")
	}
	if tpl.UHeight != oldUHeight {
		warnings = append(warnings, fmt.Sprintf("目标模板默认高度 (%dU) 与当前设备高度 (%dU) 不同，可选择是否同步更新。", tpl.UHeight, oldUHeight))
	}

	return &model.ChangeTemplatePreview{
		DeviceID:             deviceID,
		Hostname:             hostname,
		OldModel:             oldModel,
		OldUHeight:           oldUHeight,
		NewTemplateID:        tpl.ID,
		NewModel:             tpl.Model,
		NewUHeight:           tpl.UHeight,
		TargetIsChassis:      tpl.FormFactor == "chassis",
		CanMigrateSafely:     len(unmatched) == 0,
		MatchedMappings:      matched,
		UnmatchedLinks:       unmatched,
		AvailableTargetPorts: avail,
		Warnings:             warnings,
	}, nil
}

// ChangeDeviceTemplate atomically switches a device's template/model and migrates (or recycle-bins) occupied links (B9).
func (s *DeviceService) ChangeDeviceTemplate(projectID, deviceID string, req model.ChangeDeviceTemplateRequest) (*model.ChangeTemplateResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tpl, err := s.devCenter.GetTemplate(strings.TrimSpace(req.NewTemplateID))
	if err != nil {
		return nil, err
	}

	var hostname, region, room, cabinet string
	var uStartSQL sql.NullInt64
	var oldUHeight, curOnCanvas int
	err = pdb.QueryRow(`
		SELECT hostname, region, room, cabinet, u_start, u_height, on_canvas
		FROM project_devices WHERE id = ?
	`, deviceID).Scan(&hostname, &region, &room, &cabinet, &uStartSQL, &oldUHeight, &curOnCanvas)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("设备不存在")
	}
	if err != nil {
		return nil, err
	}

	var uStart *int
	if uStartSQL.Valid {
		v := int(uStartSQL.Int64)
		uStart = &v
	}
	finalUHeight := oldUHeight
	if req.UpdateUHeight && tpl.UHeight > 0 {
		finalUHeight = tpl.UHeight
	}

	targetPorts, err := ExpandPortGroups(tpl.PortGroups, "")
	if err != nil {
		return nil, fmt.Errorf("展开目标设备模板端口失败: %w", err)
	}
	targetPortByName := make(map[string]ExpandedPortItem, len(targetPorts))
	for _, p := range targetPorts {
		targetPortByName[p.PortName] = p
	}

	var aliases []model.PortAliasDict
	if s.devCenter != nil {
		aliases, _ = s.devCenter.ListPortAliases()
	}

	occList, err := loadOccupiedInterfacesForDevice(pdb, deviceID)
	if err != nil {
		return nil, err
	}

	// Build final mapping plan respecting manual overrides first, then auto-match
	chosenByOldIf := make(map[string]string)
	usedNewPorts := make(map[string]bool)
	for _, occ := range occList {
		if manualName, ok := req.ManualMappings[occ.interfaceID]; ok && strings.TrimSpace(manualName) != "" {
			clean := strings.TrimSpace(manualName)
			if _, exists := targetPortByName[clean]; !exists {
				return nil, fmt.Errorf("目标型号不存在手工映射的端口 [%s]", clean)
			}
			if usedNewPorts[clean] {
				return nil, fmt.Errorf("目标端口 [%s] 被多次重复映射", clean)
			}
			chosenByOldIf[occ.interfaceID] = clean
			usedNewPorts[clean] = true
		}
	}

	var remainingOcc []occupiedIfMigrationInfo
	for _, occ := range occList {
		if _, done := chosenByOldIf[occ.interfaceID]; !done {
			remainingOcc = append(remainingOcc, occ)
		}
	}
	var remainingTargets []ExpandedPortItem
	for _, tp := range targetPorts {
		if !usedNewPorts[tp.PortName] {
			remainingTargets = append(remainingTargets, tp)
		}
	}
	autoMatched, autoUnmatched := matchOldPortsToNewTemplate(remainingOcc, remainingTargets, aliases)
	for _, m := range autoMatched {
		chosenByOldIf[m.OldInterfaceID] = m.NewPortName
	}

	if len(autoUnmatched) > 0 && !req.DeleteUnmatchedLinks {
		return nil, fmt.Errorf("有 %d 条已占用连线在新模板中没有对应端口，请手动指定映射或勾选“删除无法映射的连线（将移入回收站）”", len(autoUnmatched))
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if finalUHeight != oldUHeight {
		hasConflict, conflictMsg, cErr := EnsureCabinetAndValidateUTx(tx, deviceID, region, room, cabinet, uStart, finalUHeight)
		if cErr != nil {
			return nil, cErr
		}
		if hasConflict {
			return nil, fmt.Errorf("更换模板更新 U 高失败：%s", conflictMsg)
		}
	}

	// Snapshot & delete unmatched links safely
	deletedCount := 0
	deletedLinkIDs := make(map[string]bool)
	for _, um := range autoUnmatched {
		if deletedLinkIDs[um.LinkID] {
			continue
		}
		if err := SnapshotLinkToRecycleBinTx(tx, um.LinkID); err != nil {
			return nil, fmt.Errorf("备份待移除连线至回收站失败: %w", err)
		}
		if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = NULL WHERE occupied_link_id = ?`, um.LinkID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM project_links WHERE id = ?`, um.LinkID); err != nil {
			return nil, err
		}
		deletedLinkIDs[um.LinkID] = true
		deletedCount++
	}

	// Capture old interface IDs before inserting new ones
	oldIDRows, err := tx.Query(`SELECT id FROM device_interfaces WHERE device_id = ?`, deviceID)
	if err != nil {
		return nil, err
	}
	var oldIfIDs []string
	for oldIDRows.Next() {
		var oid string
		if oldIDRows.Scan(&oid) == nil {
			oldIfIDs = append(oldIfIDs, oid)
		}
	}
	oldIDRows.Close()

	// Temporarily rename old interfaces inside tx so UNIQUE(device_id, port_name) never collides with new template ports
	if _, err := tx.Exec(`UPDATE device_interfaces SET port_name = '__migrating_' || id WHERE device_id = ?`, deviceID); err != nil {
		return nil, err
	}

	// Insert new interfaces and collect portName -> newIfID
	newIfByPortName := make(map[string]string, len(targetPorts))
	if len(targetPorts) > 0 {
		stmt, err := tx.Prepare(`
			INSERT INTO device_interfaces (
				id, device_id, slot_no, interface_spec_code, port_name, port_index,
				connector, port_rate, supported_rates_json, port_role, occupied_link_id
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
		`)
		if err != nil {
			return nil, err
		}
		for _, p := range targetPorts {
			nid := "if_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
			ratesJSON, _ := json.Marshal(p.SupportedRates)
			if _, err := stmt.Exec(
				nid, deviceID, p.SlotNo, p.InterfaceSpecCode, p.PortName, p.PortIndex,
				p.Connector, p.PortRate, string(ratesJSON), p.PortRole,
			); err != nil {
				_ = stmt.Close()
				return nil, err
			}
			newIfByPortName[p.PortName] = nid
		}
		_ = stmt.Close()
	}

	// Re-point surviving occupied links to new interface IDs
	migratedCount := 0
	var migratedLinkIDs []string
	for _, occ := range occList {
		if deletedLinkIDs[occ.linkID] {
			continue
		}
		targetName, mapped := chosenByOldIf[occ.interfaceID]
		if !mapped {
			continue
		}
		newIfID := newIfByPortName[targetName]
		if newIfID == "" {
			return nil, fmt.Errorf("内部错误：未找到新接口 ID (%s)", targetName)
		}
		if occ.linkSide == "src" {
			if _, err := tx.Exec(`UPDATE project_links SET src_interface_id = ? WHERE id = ?`, newIfID, occ.linkID); err != nil {
				return nil, err
			}
		} else {
			if _, err := tx.Exec(`UPDATE project_links SET dst_interface_id = ? WHERE id = ?`, newIfID, occ.linkID); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = ? WHERE id = ?`, occ.linkID, newIfID); err != nil {
			return nil, err
		}
		migratedLinkIDs = append(migratedLinkIDs, occ.linkID)
		migratedCount++
	}

	// Delete old interface rows cleanly
	for _, oid := range oldIDRowsSlice(oldIfIDs) {
		if _, err := tx.Exec(`DELETE FROM device_interfaces WHERE id = ?`, oid); err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(`DELETE FROM device_chassis_cards WHERE device_id = ?`, deviceID); err != nil {
		return nil, err
	}

	chassisReady := tpl.FormFactor != "chassis"
	onCanvas := curOnCanvas == 1 && chassisReady
	snapBytes, _ := json.Marshal(tpl)
	now := time.Now().Format("2006-01-02 15:04:05")

	if _, err := tx.Exec(`
		UPDATE project_devices SET
			template_id=?, template_snapshot_json=?, vendor=?, category=?, form_factor=?, model=?,
			u_height=?, power_w=?, weight_kg=?, chassis_ready=?, on_canvas=?, updated_at=?
		WHERE id=?
	`, tpl.ID, string(snapBytes), tpl.Vendor, tpl.Category, tpl.FormFactor, tpl.Model,
		finalUHeight, tpl.PowerW, tpl.WeightKg, boolToInt(chassisReady), boolToInt(onCanvas), now, deviceID); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	// Re-validate migrated links against media dict
	var warnings []string
	if len(migratedLinkIDs) > 0 {
		var opticMap map[string]model.OpticModuleDict
		var fiberMap map[string]model.FiberTypeDict
		dictOK := s.devCenter == nil
		if s.devCenter != nil {
			var dictErr error
			opticMap, fiberMap, dictErr = s.devCenter.GetMediaDicts()
			dictOK = dictErr == nil
			if dictErr != nil {
				warnings = append(warnings, "光模块/光纤字典加载失败，已跳过模板迁移后的介质复核，请稍后手动执行自检: "+dictErr.Error())
				logger.Warn("device_svc", "ChangeDeviceTemplate re-validate skipped, media dict load failed: %v", dictErr)
			}
		}
		if dictOK {
			for _, lid := range migratedLinkIDs {
				ls, lErr := queryEnrichedLinks(pdb, "l.id = ?", []any{lid})
				if lErr != nil || len(ls) == 0 {
					continue
				}
				l := ls[0]
				vr := ValidateLinkMedia(LinkMediaContext{
					SrcHostname:       l.SrcHostname,
					SrcPortName:       l.SrcPortName,
					SrcConnector:      l.SrcConnector,
					SrcPortRate:       l.SrcPortRate,
					SrcSupportedRates: l.SrcSupportedRates,
					DstHostname:       l.DstHostname,
					DstPortName:       l.DstPortName,
					DstConnector:      l.DstConnector,
					DstPortRate:       l.DstPortRate,
					DstSupportedRates: l.DstSupportedRates,
					PartCategory:      l.PartCategory,
					SrcOpticType:      l.SrcOpticType,
					DstOpticType:      l.DstOpticType,
					FiberType:         l.FiberType,
					SpaceType:         l.SpaceType,
				}, opticMap, fiberMap)
				for _, e := range vr.Errors {
					warnings = append(warnings, fmt.Sprintf("[%s:%s ↔ %s:%s] %s", l.SrcHostname, l.SrcPortName, l.DstHostname, l.DstPortName, e))
				}
			}
		}
	}

	dev, err := s.GetDevice(projectID, deviceID)
	if err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Changed device template proj=%s dev=%s(%s) new_model=%s migrated=%d deleted=%d",
		projectID, hostname, deviceID, tpl.Model, migratedCount, deletedCount)
	return &model.ChangeTemplateResult{
		Device:        dev,
		MigratedLinks: migratedCount,
		DeletedLinks:  deletedCount,
		Warnings:      warnings,
	}, nil
}

func oldIDRowsSlice(ids []string) []string {
	return ids
}

func loadOccupiedInterfacesForDevice(pdb *sql.DB, deviceID string) ([]occupiedIfMigrationInfo, error) {
	rows, err := pdb.Query(`
		SELECT i.id, i.port_name, i.port_rate, i.connector, i.port_role, i.port_index,
		       l.id,
		       CASE WHEN l.src_interface_id = i.id THEN 'src' ELSE 'dst' END AS side,
		       CASE
		           WHEN l.src_interface_id = i.id THEN dst_d.hostname || '(' || dst_i.port_name || ')'
		           ELSE src_d.hostname || '(' || src_i.port_name || ')'
		       END AS peer_summary
		FROM device_interfaces i
		JOIN project_links l ON i.occupied_link_id = l.id
		JOIN project_devices src_d ON l.src_device_id = src_d.id
		JOIN device_interfaces src_i ON l.src_interface_id = src_i.id
		JOIN project_devices dst_d ON l.dst_device_id = dst_d.id
		JOIN device_interfaces dst_i ON l.dst_interface_id = dst_i.id
		WHERE i.device_id = ? AND i.occupied_link_id IS NOT NULL
		ORDER BY i.port_index ASC, i.port_name ASC
	`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []occupiedIfMigrationInfo
	for rows.Next() {
		var it occupiedIfMigrationInfo
		if err := rows.Scan(&it.interfaceID, &it.portName, &it.portRate, &it.connector, &it.portRole,
			&it.portIndex, &it.linkID, &it.linkSide, &it.peerSummary); err != nil {
			return nil, err
		}
		list = append(list, it)
	}
	return list, rows.Err()
}

func matchOldPortsToNewTemplate(
	occList []occupiedIfMigrationInfo,
	targets []ExpandedPortItem,
	aliases []model.PortAliasDict,
) ([]model.ChangeTemplatePortMapping, []model.ChangeTemplateUnmatchedLink) {
	matched := []model.ChangeTemplatePortMapping{}
	unmatched := []model.ChangeTemplateUnmatchedLink{}

	usedTargetIdx := make(map[int]bool)
	normPort := func(s string) string {
		compact := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
		return canonicalizePortAliasWithRules(compact, aliases)
	}

	sortOcc := append([]occupiedIfMigrationInfo(nil), occList...)
	sort.Slice(sortOcc, func(i, j int) bool {
		return sortOcc[i].portIndex < sortOcc[j].portIndex
	})

	for _, occ := range sortOcc {
		pickIdx := -1
		reason := ""

		// 1. Exact port name (case-insensitive)
		for idx, tp := range targets {
			if !usedTargetIdx[idx] && strings.EqualFold(strings.TrimSpace(tp.PortName), strings.TrimSpace(occ.portName)) {
				pickIdx = idx
				reason = "exact"
				break
			}
		}
		// 2. Canonical multi-vendor alias match
		if pickIdx < 0 {
			occNorm := normPort(occ.portName)
			for idx, tp := range targets {
				if !usedTargetIdx[idx] && normPort(tp.PortName) == occNorm {
					pickIdx = idx
					reason = "alias"
					break
				}
			}
		}
		// 3. Port role + connector + port_index fallback
		if pickIdx < 0 {
			for idx, tp := range targets {
				if !usedTargetIdx[idx] && tp.PortRole == occ.portRole && tp.PortIndex == occ.portIndex {
					pickIdx = idx
					reason = "role_index"
					break
				}
			}
		}

		if pickIdx >= 0 {
			usedTargetIdx[pickIdx] = true
			tp := targets[pickIdx]
			matched = append(matched, model.ChangeTemplatePortMapping{
				LinkID:         occ.linkID,
				LinkSide:       occ.linkSide,
				PeerSummary:    occ.peerSummary,
				OldInterfaceID: occ.interfaceID,
				OldPortName:    occ.portName,
				OldPortRate:    occ.portRate,
				OldConnector:   occ.connector,
				NewPortName:    tp.PortName,
				NewPortRate:    tp.PortRate,
				NewConnector:   tp.Connector,
				MatchReason:    reason,
			})
		} else {
			reasonMsg := "目标设备模板缺少同名或同类型空闲端口"
			if len(targets) == 0 {
				reasonMsg = "目标框式模板需先配置板卡才有物理端口"
			}
			unmatched = append(unmatched, model.ChangeTemplateUnmatchedLink{
				LinkID:         occ.linkID,
				LinkSide:       occ.linkSide,
				PeerSummary:    occ.peerSummary,
				OldInterfaceID: occ.interfaceID,
				OldPortName:    occ.portName,
				OldPortRate:    occ.portRate,
				OldConnector:   occ.connector,
				Reason:         reasonMsg,
			})
		}
	}

	return matched, unmatched
}

// MoveDeviceRackSlot updates only the rack placement (region, room, cabinet, u_start) for E1 rack elevation drag-and-drop,
// enforcing cabinet U-boundary/overlap validation and recalculating attached link space classification.
func (s *DeviceService) MoveDeviceRackSlot(projectID, deviceID string, req model.MoveDeviceRackSlotRequest) (*UpdateDeviceResult, error) {
	if req.UStart <= 0 {
		return nil, fmt.Errorf("目标起始 U 位必须大于 0")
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

	var curRegion, curRoom, curCabinet string
	var uHeight int
	err = tx.QueryRow(`SELECT region, room, cabinet, u_height FROM project_devices WHERE id = ?`, deviceID).
		Scan(&curRegion, &curRoom, &curCabinet, &uHeight)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("设备不存在")
	}
	if err != nil {
		return nil, err
	}
	if uHeight < 1 {
		uHeight = 1
	}

	targetRegion := strings.TrimSpace(req.Region)
	if targetRegion == "" {
		targetRegion = curRegion
	}
	targetRoom := strings.TrimSpace(req.Room)
	if targetRoom == "" {
		targetRoom = curRoom
	}
	targetCab := strings.TrimSpace(req.Cabinet)
	if targetCab == "" {
		targetCab = curCabinet
	}

	uStart := req.UStart
	hasConflict, conflictMsg, err := EnsureCabinetAndValidateUTx(tx, deviceID, targetRegion, targetRoom, targetCab, &uStart, uHeight)
	if err != nil {
		return nil, err
	}
	if hasConflict {
		return nil, fmt.Errorf("%s", conflictMsg)
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	if _, err := tx.Exec(`
		UPDATE project_devices SET region = ?, room = ?, cabinet = ?, u_start = ?, updated_at = ? WHERE id = ?
	`, targetRegion, targetRoom, targetCab, uStart, now, deviceID); err != nil {
		return nil, err
	}

	warnings, err := RecalculateDeviceLinksSpaceTx(tx, deviceID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	dev, err := s.GetDevice(projectID, deviceID)
	if err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Moved rack slot proj=%s dev=%s -> %s-%s U%d", projectID, dev.Hostname, targetRoom, targetCab, uStart)
	return &UpdateDeviceResult{
		Device:        dev,
		MediaWarnings: warnings,
	}, nil
}
