package service

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/database"
	"lingtopo/internal/filter"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// ErrDeviceUConflict reports a valid placement that conflicts with occupied rack units.
type ErrDeviceUConflict struct {
	Message string
}

func (e *ErrDeviceUConflict) Error() string { return e.Message }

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
	Tags        []string `json:"tags"`
	Hostname    string   `json:"hostname"`
	TemplateID  string   `json:"template_id"`
	Role        string   `json:"role"`
	Tier        string   `json:"tier"`
	Status      string   `json:"status"`
	SerialNo    string   `json:"serial_no"`
	Region      string   `json:"region"`
	Room        string   `json:"room"`
	Cabinet     string   `json:"cabinet"`
	UStart      *int     `json:"u_start"`
	UHeight     int      `json:"u_height"`
	RackSlot    string   `json:"rack_slot"`
	PowerW      *float64 `json:"power_w,omitempty"`
	WeightKg    *float64 `json:"weight_kg,omitempty"`
	MgmtIP      string   `json:"mgmt_ip"`
	OnCanvas    bool     `json:"on_canvas"`
	CanvasX     float64  `json:"canvas_x"`
	CanvasY     float64  `json:"canvas_y"`
	CanvasColor string   `json:"canvas_color"`
	Remark      string   `json:"remark"`
}

func (r *CreateDeviceRequest) UnmarshalJSON(data []byte) error {
	type plain CreateDeviceRequest
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if err := model.RejectDeviceTagFieldAliases(fields); err != nil {
		return err
	}
	if raw, ok := fields["tags"]; ok {
		tags, err := model.DecodeDeviceTagsJSON(string(raw))
		if err != nil {
			return err
		}
		value.Tags = tags
	}
	*r = CreateDeviceRequest(value)
	return nil
}

// UpdateDeviceRequest defines editable fields of a ProjectDevice.
type UpdateDeviceRequest struct {
	Tags        []string `json:"tags"`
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
	RackSlot    string   `json:"rack_slot"`
	PowerW      *float64 `json:"power_w,omitempty"`
	WeightKg    *float64 `json:"weight_kg,omitempty"`
	MgmtIP      string   `json:"mgmt_ip"`
	STPMode     *string  `json:"stp_mode,omitempty"`
	STPRole     *string  `json:"stp_role,omitempty"`
	STPPriority *int     `json:"stp_priority,omitempty"`
	OnCanvas    *bool    `json:"on_canvas"`
	CanvasX     *float64 `json:"canvas_x"`
	CanvasY     *float64 `json:"canvas_y"`
	CanvasColor *string  `json:"canvas_color"`
	Remark      string   `json:"remark"`
	present     map[string]json.RawMessage
}

// UnmarshalJSON records field presence while keeping source compatibility with Go callers.
// In JSON patches, an omitted field is preserved and an explicit empty value clears it.
func (r *UpdateDeviceRequest) UnmarshalJSON(data []byte) error {
	type plain UpdateDeviceRequest
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if err := model.RejectDeviceTagFieldAliases(fields); err != nil {
		return err
	}
	if raw, ok := fields["tags"]; ok {
		tags, err := model.DecodeDeviceTagsJSON(string(raw))
		if err != nil {
			return err
		}
		decoded.Tags = tags
	}
	*r = UpdateDeviceRequest(decoded)
	r.present = fields
	return nil
}

func (r UpdateDeviceRequest) hasField(name string, nonzero bool) bool {
	if r.present == nil {
		return nonzero
	}
	_, ok := r.present[name]
	return ok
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

// SlotCardConfigInput aliases model.SlotCardConfigInput for backward compatibility.
type SlotCardConfigInput = model.SlotCardConfigInput

// ListDevices returns all devices in the project enriched with port counts, chassis cards, and U-conflict status.
func (s *DeviceService) ListDevices(projectID string) ([]model.ProjectDevice, error) {
	return s.ListDevicesContext(context.Background(), projectID)
}

func (s *DeviceService) ListDevicesContext(ctx context.Context, projectID string) ([]model.ProjectDevice, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	conflictMap, err := computeDeviceUConflicts(ctx, contextQueryer{ctx, pdb})
	if err != nil {
		return nil, err
	}

	rows, err := pdb.QueryContext(ctx, `
		SELECT d.id, d.hostname, d.template_id, d.template_snapshot_json, d.vendor, d.category,
		       d.form_factor, d.model, d.role, d.tier, d.status, d.serial_no, d.region, d.room, d.cabinet, d.u_start, d.u_height, d.rack_slot,
		       d.power_w, d.weight_kg, d.mgmt_ip, d.stp_mode, d.stp_role, d.stp_priority, d.chassis_ready, d.on_canvas, d.canvas_x, d.canvas_y, d.canvas_color, d.remark,
		       d.tags_json, d.created_at, d.updated_at,
		       (SELECT COUNT(*) FROM device_interfaces i WHERE i.device_id = d.id) AS total_ports,
		       (SELECT COUNT(*) FROM device_interfaces i WHERE i.device_id = d.id AND i.occupied_link_id IS NOT NULL) AS used_ports
		FROM project_devices d
		ORDER BY d.region ASC, d.room ASC, d.cabinet ASC, COALESCE(d.u_start, 999) DESC, d.rack_slot ASC, d.hostname ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []model.ProjectDevice
	idxByID := make(map[string]int)
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var d model.ProjectDevice
		var uStart sql.NullInt64
		var stpPriority sql.NullInt64
		var tagsJSON string
		var chassisReady, onCanvas int
		if err := rows.Scan(
			&d.ID, &d.Hostname, &d.TemplateID, &d.TemplateSnapshotJSON, &d.Vendor, &d.Category,
			&d.FormFactor, &d.Model, &d.Role, &d.Tier, &d.Status, &d.SerialNo, &d.Region, &d.Room, &d.Cabinet, &uStart, &d.UHeight, &d.RackSlot,
			&d.PowerW, &d.WeightKg, &d.MgmtIP, &d.STPMode, &d.STPRole, &stpPriority, &chassisReady, &onCanvas, &d.CanvasX, &d.CanvasY, &d.CanvasColor, &d.Remark,
			&tagsJSON, &d.CreatedAt, &d.UpdatedAt, &d.TotalPorts, &d.UsedPorts,
		); err != nil {
			return nil, err
		}
		if stpPriority.Valid {
			v := int(stpPriority.Int64)
			d.STPPriority = &v
		}
		d.RackSlot = model.NormalizeRackSlot(d.RackSlot)
		d.Tags, err = model.DecodeDeviceTagsJSON(tagsJSON)
		if err != nil {
			return nil, fmt.Errorf("设备 [%s] tags_json 无效: %w", d.ID, err)
		}
		if d.Status == "" {
			d.Status = "new"
		}
		if uStart.Valid {
			v := int(uStart.Int64)
			d.UStart = &v
		}
		d.URangeText = model.FormatURangeWithSlot(d.UStart, d.UHeight, d.RackSlot)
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
	cRows, err := pdb.QueryContext(ctx, `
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

	if err := ctx.Err(); err != nil {
		return nil, err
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
	return devices, ctx.Err()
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
	tagsJSON, err := encodeDeviceTags(req.Tags)
	if err != nil {
		return nil, err
	}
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
	if uHeight > 48 {
		return nil, fmt.Errorf("占用 U 高需在 1 ~ 48U 之间")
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

	scope, err := LoadProjectCatalogScopeWithDevCenter(tx, s.devCenter)
	if err != nil {
		return nil, err
	}
	if err := scope.ValidateTemplateIDAllowed(tpl.ID, tpl.Model); err != nil {
		return nil, err
	}

	var dupCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE LOWER(hostname) = LOWER(?)`, req.Hostname).Scan(&dupCount); err != nil {
		return nil, err
	}
	if dupCount > 0 {
		return nil, fmt.Errorf("设备名称 [%s] 在当前项目中已存在", req.Hostname)
	}

	rackSlot, err := model.ParseRackSlot(req.RackSlot)
	if err != nil {
		return nil, err
	}

	hasConflict, conflictMsg, err := EnsureCabinetAndValidateUTx(tx, "", req.Region, req.Room, req.Cabinet, req.UStart, uHeight, rackSlot)
	if err != nil {
		return nil, err
	}
	if hasConflict {
		return nil, &ErrDeviceUConflict{Message: conflictMsg}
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
			role, tier, status, serial_no, region, room, cabinet, u_start, u_height, rack_slot, power_w, weight_kg, mgmt_ip, chassis_ready, on_canvas,
			canvas_x, canvas_y, canvas_color, remark, tags_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, devID, req.Hostname, tpl.ID, string(snapBytes), tpl.Vendor, tpl.Category, tpl.FormFactor, tpl.Model,
		strings.TrimSpace(req.Role), strings.TrimSpace(req.Tier), devStatus, strings.TrimSpace(req.SerialNo),
		strings.TrimSpace(req.Region), strings.TrimSpace(req.Room), strings.TrimSpace(req.Cabinet),
		req.UStart, uHeight, rackSlot, powerW, weightKg, mgmtIP, boolToInt(chassisReady), boolToInt(onCanvas),
		req.CanvasX, req.CanvasY, canvasColor, strings.TrimSpace(req.Remark), tagsJSON, now, now)
	if err != nil {
		return nil, fmt.Errorf("写入设备实例失败: %w", err)
	}

	if err := insertExpandedInterfacesTx(tx, devID, expandedPorts); err != nil {
		return nil, err
	}
	if mgmtIP != "" {
		if err := syncDeviceMgmtIPToIPAMTx(tx, devID, req.Hostname, mgmtIP, now); err != nil {
			return nil, err
		}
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

	desired, err := s.resolveDesiredChassisSlots(inputs)
	if err != nil {
		return nil, err
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	hostname, ready, err := configureChassisCardsTx(tx, deviceID, desired)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Configured chassis cards proj=%s dev=%s(%s) slots=%d ready=%d",
		projectID, hostname, deviceID, len(desired), ready)
	return s.GetDevice(projectID, deviceID)
}

func (s *DeviceService) resolveDesiredChassisSlots(inputs []SlotCardConfigInput) (map[string]*model.LinecardTemplate, error) {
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
	return desired, nil
}

func configureChassisCardsTx(tx *sql.Tx, deviceID string, desired map[string]*model.LinecardTemplate) (string, int, error) {
	var formFactor, hostname, snapshot string
	var onCanvas int
	err := tx.QueryRow(`SELECT hostname, form_factor, on_canvas, template_snapshot_json FROM project_devices WHERE id = ?`, deviceID).
		Scan(&hostname, &formFactor, &onCanvas, &snapshot)
	if err == sql.ErrNoRows {
		return "", 0, fmt.Errorf("设备不存在")
	}
	if err != nil {
		return "", 0, err
	}
	if formFactor != "chassis" {
		return "", 0, fmt.Errorf("设备 [%s] 不是框式设备，无法配置槽位业务板卡", hostname)
	}
	allowedSlots := make(map[string]bool)
	for _, slot := range extractLPUSlotsFromSnapshot(snapshot) {
		allowedSlots[strings.TrimSpace(slot)] = true
	}
	for slot := range desired {
		if !allowedSlots[slot] {
			return "", 0, fmt.Errorf("设备 [%s] 不存在业务板卡槽位 [%s]，请使用设备模板声明的 LPU 槽位", hostname, slot)
		}
	}
	if len(desired) == 0 && onCanvas == 1 {
		return "", 0, fmt.Errorf("框式设备 [%s] 当前已在拓扑画布上，至少需保留 1 块业务板卡", hostname)
	}

	existingCards := make(map[string]string) // slot_no -> card_template_id
	rows, err := tx.Query(`SELECT slot_no, card_template_id FROM device_chassis_cards WHERE device_id = ?`, deviceID)
	if err != nil {
		return "", 0, err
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
			continue
		}
		occRows, err := tx.Query(`
			SELECT port_name FROM device_interfaces
			WHERE device_id = ? AND slot_no = ? AND occupied_link_id IS NOT NULL
		`, deviceID, oldSlot)
		if err != nil {
			return "", 0, err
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
			return "", 0, fmt.Errorf("设备 [%s] 的槽位 Slot %s 上已有物理连线占用端口 (%s)，请先删除或迁移相关连线后再更换/拔除该槽位板卡",
				hostname, oldSlot, strings.Join(busyPorts, ", "))
		}

		if _, err := tx.Exec(`DELETE FROM device_port_l2l3_configs WHERE target_type = 'interface' AND target_id IN (SELECT id FROM device_interfaces WHERE device_id = ? AND slot_no = ?)`, deviceID, oldSlot); err != nil {
			return "", 0, err
		}
		if _, err := tx.Exec(`DELETE FROM device_interfaces WHERE device_id = ? AND slot_no = ?`, deviceID, oldSlot); err != nil {
			return "", 0, err
		}
		if _, err := tx.Exec(`DELETE FROM device_chassis_cards WHERE device_id = ? AND slot_no = ?`, deviceID, oldSlot); err != nil {
			return "", 0, err
		}
	}

	for slotNo, cardTpl := range desired {
		if oldCardID, ok := existingCards[slotNo]; ok && oldCardID == cardTpl.ID {
			continue
		}
		expanded, err := ExpandPortGroups(cardTpl.PortGroups, slotNo)
		if err != nil {
			return "", 0, fmt.Errorf("展开设备 [%s] 槽位 Slot %s 板卡端口失败: %w", hostname, slotNo, err)
		}
		pgJSON, _ := json.Marshal(cardTpl.PortGroups)
		ccID := "cc_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		if _, err := tx.Exec(`
			INSERT INTO device_chassis_cards (id, device_id, slot_no, card_template_id, card_model, port_groups_json)
			VALUES (?, ?, ?, ?, ?, ?)
		`, ccID, deviceID, slotNo, cardTpl.ID, cardTpl.CardModel, string(pgJSON)); err != nil {
			return "", 0, err
		}
		if err := insertExpandedInterfacesTx(tx, deviceID, expanded); err != nil {
			return "", 0, fmt.Errorf("生成设备 [%s] 槽位 Slot %s 端口失败: %w", hostname, slotNo, err)
		}
	}

	ready := 0
	if len(desired) > 0 {
		ready = 1
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	if _, err := tx.Exec(`UPDATE project_devices SET chassis_ready = ?, updated_at = ? WHERE id = ?`, ready, now, deviceID); err != nil {
		return "", 0, err
	}
	return hostname, ready, nil
}

// BatchConfigureChassisCards configures identical slot linecards across multiple same-template chassis devices atomically.
func (s *DeviceService) BatchConfigureChassisCards(projectID string, req model.BatchChassisCardsRequest) (*model.BatchChassisCardsResult, error) {
	cleanIDs := dedupNonEmptyIDs(req.DeviceIDs)
	if len(cleanIDs) == 0 {
		return nil, fmt.Errorf("请至少选择 1 台框式设备")
	}
	desired, err := s.resolveDesiredChassisSlots(req.Slots)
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

	// Verify targets in the same transaction used to configure them.
	placeholders := strings.TrimRight(strings.Repeat("?,", len(cleanIDs)), ",")
	args := make([]any, len(cleanIDs))
	for i, id := range cleanIDs {
		args[i] = id
	}
	rows, err := tx.Query(fmt.Sprintf(`SELECT id, hostname, form_factor, template_id FROM project_devices WHERE id IN (%s)`, placeholders), args...)
	if err != nil {
		return nil, err
	}
	var expectedTpl string
	foundCount := 0
	for rows.Next() {
		var id, host, ff, tplID string
		if scanErr := rows.Scan(&id, &host, &ff, &tplID); scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		foundCount++
		if ff != "chassis" {
			rows.Close()
			return nil, fmt.Errorf("设备 [%s] 不是框式设备，批量配置板卡仅支持同型号框式设备", host)
		}
		if expectedTpl == "" {
			expectedTpl = tplID
		} else if tplID != expectedTpl {
			rows.Close()
			return nil, fmt.Errorf("所选框式设备包含不同型号模板，请筛选同型号框式设备后再批量配卡")
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if foundCount != len(cleanIDs) {
		return nil, fmt.Errorf("部分选中设备不存在或已被删除")
	}

	for _, id := range cleanIDs {
		if _, _, err := configureChassisCardsTx(tx, id, desired); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	updatedDevs, _ := s.loadDevicesByIDs(projectID, cleanIDs)
	logger.Info("device_svc", "Batch configured chassis cards proj=%s devices=%d slots=%d", projectID, len(cleanIDs), len(desired))
	return &model.BatchChassisCardsResult{
		UpdatedCount: len(cleanIDs),
		Devices:      updatedDevs,
	}, nil
}

// UpdateDevice updates device attributes, validates U-slot conflicts, and automatically recalculates all attached links' space classification!
func (s *DeviceService) UpdateDevice(projectID, deviceID string, req UpdateDeviceRequest) (*UpdateDeviceResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var d model.ProjectDevice
	var tagsJSON string
	var uStartSQL sql.NullInt64
	var stpPrioritySQL sql.NullInt64
	var chassisReady, onCanvas int
	err = tx.QueryRow(`SELECT hostname, form_factor, chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color,
		u_start, u_height, rack_slot, status, power_w, weight_kg, role, tier, serial_no, region, room, cabinet, mgmt_ip, stp_mode, stp_role, stp_priority, remark, tags_json
		FROM project_devices WHERE id = ?`, deviceID).Scan(
		&d.Hostname, &d.FormFactor, &chassisReady, &onCanvas, &d.CanvasX, &d.CanvasY, &d.CanvasColor,
		&uStartSQL, &d.UHeight, &d.RackSlot, &d.Status, &d.PowerW, &d.WeightKg, &d.Role, &d.Tier, &d.SerialNo,
		&d.Region, &d.Room, &d.Cabinet, &d.MgmtIP, &d.STPMode, &d.STPRole, &stpPrioritySQL, &d.Remark, &tagsJSON)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("设备不存在")
	}
	if err != nil {
		return nil, err
	}
	if stpPrioritySQL.Valid {
		v := int(stpPrioritySQL.Int64)
		d.STPPriority = &v
	}
	d.RackSlot = model.NormalizeRackSlot(d.RackSlot)
	if uStartSQL.Valid {
		v := int(uStartSQL.Int64)
		d.UStart = &v
	}
	d.OnCanvas = onCanvas == 1
	d.Tags, err = model.DecodeDeviceTagsJSON(tagsJSON)
	if err != nil {
		return nil, err
	}
	if req.hasField("tags", req.Tags != nil) {
		d.Tags, err = model.NormalizeDeviceTags(req.Tags)
		if err != nil {
			return nil, err
		}
	}
	tagsJSON, err = encodeDeviceTags(d.Tags)
	if err != nil {
		return nil, err
	}

	setText := func(name, value string, target *string) {
		if req.hasField(name, value != "") {
			*target = strings.TrimSpace(value)
		}
	}
	setText("hostname", req.Hostname, &d.Hostname)
	setText("role", req.Role, &d.Role)
	setText("tier", req.Tier, &d.Tier)
	setText("serial_no", req.SerialNo, &d.SerialNo)
	setText("region", req.Region, &d.Region)
	setText("room", req.Room, &d.Room)
	setText("cabinet", req.Cabinet, &d.Cabinet)
	setText("mgmt_ip", req.MgmtIP, &d.MgmtIP)
	setText("remark", req.Remark, &d.Remark)
	if d.Hostname == "" {
		return nil, fmt.Errorf("设备名称不能为空")
	}
	var duplicates int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE LOWER(TRIM(hostname)) = LOWER(?) AND id != ?`, d.Hostname, deviceID).Scan(&duplicates); err != nil {
		return nil, err
	}
	if duplicates > 0 {
		return nil, fmt.Errorf("设备名称 [%s] 已存在", d.Hostname)
	}

	if req.hasField("u_start", req.UStart != nil) {
		d.UStart = req.UStart
		if d.UStart != nil {
			if *d.UStart < 0 {
				return nil, fmt.Errorf("起始 U 位不能为负数")
			}
			if *d.UStart == 0 {
				d.UStart = nil
			}
		}
	}
	if req.hasField("u_height", req.UHeight != 0) {
		d.UHeight = req.UHeight
	}
	if req.hasField("rack_slot", req.RackSlot != "") {
		parsedSlot, slotErr := model.ParseRackSlot(req.RackSlot)
		if slotErr != nil {
			return nil, slotErr
		}
		d.RackSlot = parsedSlot
	}
	if d.UHeight < 1 || d.UHeight > 48 {
		return nil, fmt.Errorf("占用 U 高需在 1 ~ 48U 之间")
	}
	if req.hasField("status", req.Status != "") {
		d.Status, err = NormalizeDeviceStatus(req.Status)
		if err != nil {
			return nil, err
		}
	} else if d.Status == "" {
		d.Status = "new"
	}
	d.MgmtIP, err = ValidateOptionalMgmtIP(d.MgmtIP)
	if err != nil {
		return nil, err
	}
	if req.PowerW != nil {
		if *req.PowerW < 0 {
			return nil, fmt.Errorf("设备功耗不能为负数")
		}
		d.PowerW = *req.PowerW
	}
	if req.WeightKg != nil {
		if *req.WeightKg < 0 {
			return nil, fmt.Errorf("设备重量不能为负数")
		}
		d.WeightKg = *req.WeightKg
	}
	if req.OnCanvas != nil {
		d.OnCanvas = *req.OnCanvas
	}
	if req.CanvasX != nil {
		d.CanvasX = *req.CanvasX
	}
	if req.CanvasY != nil {
		d.CanvasY = *req.CanvasY
	}
	if req.CanvasColor != nil {
		d.CanvasColor, err = normalizeOptionalHexColor(*req.CanvasColor)
		if err != nil {
			return nil, err
		}
	}
	if d.FormFactor == "chassis" && chassisReady == 0 && d.OnCanvas {
		return nil, fmt.Errorf("框式交换机 [%s] 尚未配置业务板卡，请先配置板卡后再放入拓扑画布", d.Hostname)
	}
	hasConflict, conflictMsg, err := EnsureCabinetAndValidateUTx(tx, deviceID, d.Region, d.Room, d.Cabinet, d.UStart, d.UHeight, d.RackSlot)
	if err != nil {
		return nil, err
	}
	if hasConflict {
		return nil, &ErrDeviceUConflict{Message: conflictMsg}
	}

	if req.STPMode != nil {
		d.STPMode = strings.ToLower(strings.TrimSpace(*req.STPMode))
	}
	if req.STPRole != nil {
		d.STPRole = strings.ToLower(strings.TrimSpace(*req.STPRole))
	}
	if req.hasField("stp_priority", req.STPPriority != nil) {
		d.STPPriority = req.STPPriority
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	_, err = tx.Exec(`UPDATE project_devices SET
		hostname=?, role=?, tier=?, status=?, serial_no=?, region=?, room=?, cabinet=?, u_start=?, u_height=?, rack_slot=?,
		power_w=?, weight_kg=?, mgmt_ip=?, stp_mode=?, stp_role=?, stp_priority=?, on_canvas=?, canvas_x=?, canvas_y=?, canvas_color=?, remark=?, tags_json=?, updated_at=?
		WHERE id=?`, d.Hostname, d.Role, d.Tier, d.Status, d.SerialNo, d.Region, d.Room, d.Cabinet, d.UStart, d.UHeight, d.RackSlot,
		d.PowerW, d.WeightKg, d.MgmtIP, d.STPMode, d.STPRole, d.STPPriority, boolToInt(d.OnCanvas), d.CanvasX, d.CanvasY, d.CanvasColor, d.Remark, tagsJSON, now, deviceID)
	if err != nil {
		return nil, err
	}
	if err := syncDeviceMgmtIPToIPAMTx(tx, deviceID, d.Hostname, d.MgmtIP, now); err != nil {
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
	logger.Info("device_svc", "Updated device proj=%s id=%s host=%s warnings=%d", projectID, deviceID, d.Hostname, len(warnings))
	return &UpdateDeviceResult{Device: dev, MediaWarnings: warnings}, nil
}

// UpdateDevicePositions preserves the original error-only API for Go callers.
func (s *DeviceService) UpdateDevicePositions(projectID string, patches []model.DevicePositionPatch) error {
	_, err := s.UpdateDevicePositionsDetailed(projectID, patches)
	return err
}

// UpdateDevicePositionsDetailed validates all targets atomically and counts unique devices.
// The last patch for a duplicate device ID wins; omitted JSON visual fields are preserved.
func (s *DeviceService) UpdateDevicePositionsDetailed(projectID string, patches []model.DevicePositionPatch) (int, error) {
	if len(patches) == 0 {
		return 0, nil
	}
	unique := make(map[string]model.DevicePositionPatch, len(patches))
	var ids []string
	for _, p := range patches {
		p.ID = strings.TrimSpace(p.ID)
		if p.ID == "" {
			return 0, fmt.Errorf("设备 ID 不能为空")
		}
		if _, exists := unique[p.ID]; !exists {
			ids = append(ids, p.ID)
		}
		unique[p.ID] = p
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return 0, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Format("2006-01-02 15:04:05")
	for _, id := range ids {
		p := unique[id]
		var host, form string
		var ready, onCanvas int
		var x, y float64
		err := tx.QueryRow(`SELECT hostname, form_factor, chassis_ready, on_canvas, canvas_x, canvas_y FROM project_devices WHERE id = ?`, id).Scan(&host, &form, &ready, &onCanvas, &x, &y)
		if err == sql.ErrNoRows {
			return 0, fmt.Errorf("设备 [%s] 不存在或已被删除", id)
		}
		if err != nil {
			return 0, err
		}
		if p.HasField("on_canvas") {
			onCanvas = boolToInt(p.OnCanvas)
		}
		if p.HasField("canvas_x") {
			x = p.CanvasX
		}
		if p.HasField("canvas_y") {
			y = p.CanvasY
		}
		if onCanvas == 1 && form == "chassis" && ready == 0 {
			return 0, fmt.Errorf("框式设备 [%s] 尚未配置板卡，无法放入拓扑画布", host)
		}
		if _, err := tx.Exec(`UPDATE project_devices SET on_canvas=?, canvas_x=?, canvas_y=?, updated_at=? WHERE id=?`, onCanvas, x, y, now, id); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// pruneDeletedDeviceCanvasReferencesTx removes deleted endpoints from live and saved visual state.
// Keep annotations themselves and preserve unrecognized layout JSON fields.
func pruneDeletedDeviceCanvasReferencesTx(tx *sql.Tx, deviceIDs, recycleIDs []string) error {
	deleted := make(map[string]bool, len(deviceIDs))
	now := time.Now().Format("2006-01-02 15:04:05")
	for _, id := range deviceIDs {
		deleted[id] = true
		if _, err := tx.Exec(`UPDATE canvas_annotations SET linked_device_id='', link_label='', updated_at=? WHERE linked_device_id=?`, now, id); err != nil {
			return err
		}
	}
	type layoutRow struct{ id, raw string }
	rows, err := tx.Query(`SELECT id, payload_json FROM canvas_layouts`)
	if err != nil {
		return err
	}
	var layouts []layoutRow
	for rows.Next() {
		var layout layoutRow
		if err := rows.Scan(&layout.id, &layout.raw); err != nil {
			rows.Close()
			return err
		}
		layouts = append(layouts, layout)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, layout := range layouts {
		var payload map[string]json.RawMessage
		if err := json.Unmarshal([]byte(layout.raw), &payload); err != nil {
			return fmt.Errorf("清理布局 [%s] 的设备引用失败: %w", layout.id, err)
		}
		var positions []json.RawMessage
		if err := json.Unmarshal(payload["positions"], &positions); len(payload["positions"]) > 0 && err != nil {
			return err
		}
		remaining := make([]json.RawMessage, 0, len(positions))
		changed, onCanvasCount := false, 0
		for _, raw := range positions {
			var position model.CanvasLayoutPosition
			if err := json.Unmarshal(raw, &position); err != nil {
				return err
			}
			if deleted[position.DeviceID] {
				changed = true
				continue
			}
			remaining = append(remaining, raw)
			if position.OnCanvas {
				onCanvasCount++
			}
		}
		if len(remaining) != len(positions) {
			payload["positions"], err = json.Marshal(remaining)
			if err != nil {
				return err
			}
		}
		var annotations []map[string]json.RawMessage
		if err := json.Unmarshal(payload["annotations"], &annotations); len(payload["annotations"]) > 0 && err != nil {
			return err
		}
		annotationsChanged := false
		for _, annotation := range annotations {
			var id string
			if err := json.Unmarshal(annotation["linked_device_id"], &id); len(annotation["linked_device_id"]) > 0 && err != nil {
				return err
			}
			if deleted[id] {
				annotation["linked_device_id"] = json.RawMessage(`""`)
				annotation["link_label"] = json.RawMessage(`""`)
				annotationsChanged = true
			}
		}
		if annotationsChanged {
			payload["annotations"], err = json.Marshal(annotations)
			if err != nil {
				return err
			}
			changed = true
		}
		if !changed {
			continue
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE canvas_layouts SET payload_json=?, device_count=?, updated_at=? WHERE id=?`, string(raw), onCanvasCount, now, layout.id); err != nil {
			return err
		}
	}
	return finalizeRecycleVisualRefsTx(tx, deviceIDs, recycleIDs)
}

// DeleteDevice snapshots the device and its links to recycle_bin_items, deletes it, and frees peer interfaces.
func (s *DeviceService) DeleteDevice(projectID, deviceID string) error {
	_, err := s.DeleteDeviceDetailed(projectID, deviceID)
	return err
}

// DeleteDeviceDetailed soft-deletes a single device and returns its recycle bin metadata for immediate undo.
func (s *DeviceService) DeleteDeviceDetailed(projectID, deviceID string) (*model.DeleteDeviceResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	recID, hostname, linkCount, err := SnapshotDeviceToRecycleBinDetailTx(tx, deviceID, "")
	if err != nil {
		return nil, fmt.Errorf("保存设备回收站快照失败: %w", err)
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
		return nil, err
	}

	if _, err := tx.Exec(`DELETE FROM project_links WHERE src_device_id = ? OR dst_device_id = ?`, deviceID, deviceID); err != nil {
		return nil, err
	}
	if err := pruneDeletedDeviceCanvasReferencesTx(tx, []string{deviceID}, []string{recID}); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM project_ip_addresses WHERE role = 'mgmt' AND device_id = ?`, deviceID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM project_devices WHERE id = ?`, deviceID); err != nil {
		return nil, err
	}
	if err := PruneRecycleBinTx(tx, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Deleted device proj=%s id=%s rec=%s links=%d", projectID, deviceID, recID, linkCount)
	return &model.DeleteDeviceResult{
		Deleted:          true,
		RecycleID:        recID,
		Hostname:         hostname,
		DeletedLinkCount: linkCount,
	}, nil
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
	// A backup may have taken time: recheck every selected existing device under
	// the deletion transaction before taking snapshots or modifying relations.
	for _, id := range validIDs {
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE id = ?`, id).Scan(&exists); err != nil {
			return nil, err
		}
		if exists != 1 {
			return nil, fmt.Errorf("设备 [%s] 已被删除，请刷新后重试", id)
		}
	}

	// Step 1: Snapshot every device BEFORE deleting any links so attached links are captured intact on each snapshot
	recycleIDs := make([]string, 0, len(validIDs))
	for _, id := range validIDs {
		recycleID, _, _, err := SnapshotDeviceToRecycleBinDetailTx(tx, id, batchID)
		if err != nil {
			return nil, fmt.Errorf("保存批量删除回收站快照失败: %w", err)
		}
		recycleIDs = append(recycleIDs, recycleID)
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
	if err := pruneDeletedDeviceCanvasReferencesTx(tx, validIDs, recycleIDs); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`DELETE FROM project_ip_addresses WHERE role = 'mgmt' AND device_id IN (%s)`, vp), vArgs...); err != nil {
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
		it.SupportedRates, err = model.DecodeSupportedRatesJSON(ratesJSON)
		if err != nil {
			return nil, fmt.Errorf("设备 [%s] 接口 [%s] supported_rates_json 损坏: %w", it.DeviceID, it.PortName, err)
		}
		if err := model.ValidateStoredPortRates(it.PortRate, it.SupportedRates); err != nil {
			return nil, fmt.Errorf("设备 [%s] 接口 [%s] 速率能力无效: %w", it.DeviceID, it.PortName, err)
		}
		if occ.Valid && occ.String != "" {
			s := occ.String
			it.OccupiedLinkID = &s
		}
		list = append(list, it)
	}
	return list, rows.Err()
}

// ListAllDeviceInterfaces returns all expanded physical ports in a project grouped by device_id in a single query.
func (s *DeviceService) ListAllDeviceInterfaces(projectID string) (map[string][]model.DeviceInterface, error) {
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
		ORDER BY i.device_id ASC,
		         CASE WHEN i.slot_no = '' THEN 0 ELSE CAST(i.slot_no AS INTEGER) END ASC,
		         i.slot_no ASC, i.port_index ASC, i.port_name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	grouped := make(map[string][]model.DeviceInterface)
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
		it.SupportedRates, err = model.DecodeSupportedRatesJSON(ratesJSON)
		if err != nil {
			return nil, fmt.Errorf("设备 [%s] 接口 [%s] supported_rates_json 损坏: %w", it.DeviceID, it.PortName, err)
		}
		if err := model.ValidateStoredPortRates(it.PortRate, it.SupportedRates); err != nil {
			return nil, fmt.Errorf("设备 [%s] 接口 [%s] 速率能力无效: %w", it.DeviceID, it.PortName, err)
		}
		if occ.Valid && occ.String != "" {
			s := occ.String
			it.OccupiedLinkID = &s
		}
		grouped[it.DeviceID] = append(grouped[it.DeviceID], it)
	}
	return grouped, rows.Err()
}

// ListProjectInterfaces returns server-side filtered & paginated project-wide physical interfaces with peer link context.
func (s *DeviceService) ListProjectInterfaces(projectID string, flt model.ProjectInterfacesFilter) (*model.ProjectInterfacesPage, error) {
	return s.ListProjectInterfacesContext(context.Background(), projectID, flt)
}

// ListProjectInterfacesContext preserves SQL text lookup and uses a single candidate scan for regex.
func (s *DeviceService) ListProjectInterfacesContext(ctx context.Context, projectID string, flt model.ProjectInterfacesFilter) (*model.ProjectInterfacesPage, error) {
	matcher, err := filter.CompileKeyword(filter.KeywordMode(flt.KeywordMode), flt.Keyword)
	if err != nil {
		return nil, err
	}
	field, err := filter.NormalizeKeywordField("ports", flt.KeywordField)
	if err != nil {
		return nil, err
	}
	flt.KeywordField = string(field)
	validColFilters, err := filter.ValidateColumnFilters("ports", flt.ColFilters)
	if err != nil {
		return nil, err
	}
	flt.ColFilters = validColFilters
	sortBy, sortOrder, err := filter.NormalizeTableSort("ports", flt.SortBy, flt.SortOrder)
	if err != nil {
		return nil, err
	}
	flt.SortBy = sortBy
	flt.SortOrder = sortOrder
	if flt.KeywordMode == string(filter.KeywordModeRegex) {
		return s.listProjectInterfacesRegex(ctx, projectID, flt, matcher)
	}
	return s.listProjectInterfacesText(ctx, projectID, flt)
}

func (s *DeviceService) listProjectInterfacesText(ctx context.Context, projectID string, flt model.ProjectInterfacesFilter) (*model.ProjectInterfacesPage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	page := flt.Page
	if page < 1 {
		page = 1
	}
	pageSize := flt.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 200 {
		pageSize = 200
	}
	offset := (page - 1) * pageSize

	whereSQL, args, err := projectInterfaceStructuredWhere(flt)
	if err != nil {
		return nil, err
	}
	colWhereSQL, colArgs, colJoin, err := projectInterfaceColumnFiltersSQL(flt.ColFilters)
	if err != nil {
		return nil, err
	}
	if colWhereSQL != "" {
		whereSQL += " AND " + colWhereSQL
		args = append(args, colArgs...)
	}
	keywordSQL, keywordArgs, err := projectInterfaceKeywordSQL(flt)
	if err != nil {
		return nil, err
	}
	orderBySQL, _, err := projectInterfaceOrderBySQL(flt.SortBy, flt.SortOrder)
	if err != nil {
		return nil, err
	}

	countFromSQL := `FROM device_interfaces i JOIN project_devices d ON i.device_id = d.id`
	if colJoin || keywordSQL != "" {
		countFromSQL += portLinkJoinSQL
	}
	if keywordSQL != "" {
		whereSQL += " AND " + keywordSQL
		args = append(args, keywordArgs...)
	}

	var total, freeCount int
	countQuery := fmt.Sprintf(`
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN i.occupied_link_id IS NULL OR i.occupied_link_id = '' THEN 1 ELSE 0 END), 0)
		%s
		WHERE %s
	`, countFromSQL, whereSQL)
	if err := pdb.QueryRowContext(ctx, countQuery, args...).Scan(&total, &freeCount); err != nil {
		return nil, err
	}

	pageArgs := make([]any, 0, len(args)+2)
	pageArgs = append(pageArgs, args...)
	pageArgs = append(pageArgs, pageSize, offset)

	dataQuery := fmt.Sprintf(`
		SELECT i.id, i.device_id, d.hostname, d.model, d.role,
		       COALESCE(d.region, ''), COALESCE(d.room, ''), COALESCE(d.cabinet, ''),
		       i.slot_no, i.interface_spec_code, i.port_name, i.port_index,
		       i.connector, i.port_rate, i.supported_rates_json, i.port_role, i.occupied_link_id,
		       %s AS peer_summary,
		       %s AS peer_device_id,
		       COALESCE(l.link_usage, ''),
		       COALESCE(l.fiber_type, ''),
		       l.cable_length
		FROM device_interfaces i
		JOIN project_devices d ON i.device_id = d.id
		%s
		WHERE %s
		ORDER BY %s
		LIMIT ? OFFSET ?
	`, portPeerSummarySQL, portPeerDeviceIDSQL, portLinkJoinSQL, whereSQL, orderBySQL)

	rows, err := pdb.QueryContext(ctx, dataQuery, pageArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]model.ProjectInterfaceRow, 0, pageSize)
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var it model.ProjectInterfaceRow
		var ratesJSON string
		var occ sql.NullString
		var cabLen sql.NullFloat64
		if err := rows.Scan(
			&it.ID, &it.DeviceID, &it.Hostname, &it.DeviceModel, &it.DeviceRole,
			&it.Region, &it.Room, &it.Cabinet,
			&it.SlotNo, &it.InterfaceSpecCode, &it.PortName, &it.PortIndex,
			&it.Connector, &it.PortRate, &ratesJSON, &it.PortRole, &occ,
			&it.PeerSummary, &it.PeerDeviceID, &it.LinkUsage, &it.FiberType, &cabLen,
		); err != nil {
			return nil, err
		}
		it.SupportedRates, err = model.DecodeSupportedRatesJSON(ratesJSON)
		if err != nil {
			return nil, fmt.Errorf("设备 [%s] 接口 [%s] supported_rates_json 损坏: %w", it.DeviceID, it.PortName, err)
		}
		if err := model.ValidateStoredPortRates(it.PortRate, it.SupportedRates); err != nil {
			return nil, fmt.Errorf("设备 [%s] 接口 [%s] 速率能力无效: %w", it.DeviceID, it.PortName, err)
		}
		if occ.Valid && occ.String != "" {
			v := occ.String
			it.OccupiedLinkID = &v
		}
		if cabLen.Valid {
			v := cabLen.Float64
			it.CableLength = &v
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rates := make([]string, 0)
	if rRows, rErr := pdb.QueryContext(ctx, `SELECT DISTINCT port_rate FROM device_interfaces WHERE port_rate != '' ORDER BY port_rate ASC`); rErr == nil {
		for rRows.Next() {
			var r string
			if rRows.Scan(&r) == nil && strings.TrimSpace(r) != "" {
				rates = append(rates, r)
			}
		}
		rRows.Close()
	}

	conns := make([]string, 0)
	if cRows, cErr := pdb.QueryContext(ctx, `SELECT DISTINCT connector FROM device_interfaces WHERE connector != '' ORDER BY connector ASC`); cErr == nil {
		for cRows.Next() {
			var c string
			if cRows.Scan(&c) == nil && strings.TrimSpace(c) != "" {
				conns = append(conns, c)
			}
		}
		cRows.Close()
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &model.ProjectInterfacesPage{
		Items:               items,
		Total:               total,
		FreeCount:           freeCount,
		Page:                page,
		PageSize:            pageSize,
		AvailableRates:      rates,
		AvailableConnectors: conns,
	}, nil
}

// SwitchInterfaceRate updates active port_rate for free multi-rate ports (for linked ports, use SwitchInterfaceRateWithConfirm).
func (s *DeviceService) SwitchInterfaceRate(projectID, interfaceID, newRate string) error {
	_, err := s.SwitchInterfaceRateWithConfirm(projectID, interfaceID, newRate, false)
	return err
}

// SwitchInterfaceRateWithConfirm updates a supported rate atomically and invalidates prior media confirmation.
func (s *DeviceService) SwitchInterfaceRateWithConfirm(projectID, interfaceID, newRate string, confirmLinked bool) (*model.SwitchInterfaceRateResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var ratesJSON, portName, curRate, specCode, connector string
	var occupied sql.NullString
	err = tx.QueryRow("SELECT port_name, port_rate, supported_rates_json, occupied_link_id, interface_spec_code, connector FROM device_interfaces WHERE id=?", interfaceID).Scan(&portName, &curRate, &ratesJSON, &occupied, &specCode, &connector)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("接口不存在")
	}
	if err != nil {
		return nil, err
	}
	supported, err := model.DecodeSupportedRatesJSON(ratesJSON)
	if err != nil {
		return nil, fmt.Errorf("接口 [%s] supported_rates_json 损坏: %w", portName, err)
	}
	if err := model.ValidateStoredPortRates(curRate, supported); err != nil {
		return nil, fmt.Errorf("接口 [%s] 速率能力无效: %w", portName, err)
	}
	newRate = strings.TrimSpace(newRate)
	if newRate == "" {
		return nil, fmt.Errorf("目标速率不能为空")
	}
	canonical := ""
	for _, rate := range supported {
		if strings.EqualFold(strings.TrimSpace(rate), newRate) {
			canonical = strings.TrimSpace(rate)
			break
		}
	}
	if canonical == "" {
		return nil, fmt.Errorf("该接口不支持切换至速率 %s（支持范围: %s）", newRate, strings.Join(supported, "/"))
	}
	newRate = canonical
	if s.devCenter == nil {
		return nil, fmt.Errorf("无法校验接口切速率能力：设备规格服务不可用")
	}
	specs, err := s.devCenter.GetInterfaceTypeMap()
	if err != nil {
		return nil, err
	}
	group := model.PortGroupDef{InterfaceSpecCode: specCode, Connector: connector, DefaultRate: newRate, SupportedRates: supported}
	if strings.TrimSpace(specCode) != "" {
		if err := model.NormalizePortGroupSpec(&group, specs); err != nil {
			return nil, fmt.Errorf("接口 [%s] 能力与字典不符: %w", portName, err)
		}
	} else {
		// Historical ports may omit a spec code, but their explicit capabilities
		// still need a matching registered connector and rate set.
		proven := false
		for code, spec := range specs {
			if strings.TrimSpace(connector) == "" || !strings.EqualFold(strings.TrimSpace(connector), strings.TrimSpace(spec.Connector)) {
				continue
			}
			candidate := group
			candidate.InterfaceSpecCode = code
			if model.NormalizePortGroupSpec(&candidate, specs) == nil {
				proven = true
				break
			}
		}
		if !proven {
			return nil, fmt.Errorf("接口 [%s] 缺少有效的封装和速率能力证明", portName)
		}
	}
	res := &model.SwitchInterfaceRateResult{Updated: true, Warnings: []string{}}
	changed := newRate != curRate
	if occupied.Valid && strings.TrimSpace(occupied.String) != "" && changed {
		linkID := strings.TrimSpace(occupied.String)
		links, err := queryEnrichedLinks(tx, "l.id = ?", []any{linkID})
		if err != nil {
			return nil, err
		}
		if len(links) != 1 {
			return nil, fmt.Errorf("接口 [%s] 占用连线 [%s] 不存在", portName, linkID)
		}
		link := links[0]
		summary := fmt.Sprintf("%s(%s) ↔ %s(%s)", link.SrcHostname, link.SrcPortName, link.DstHostname, link.DstPortName)
		if !confirmLinked {
			return nil, &ErrLinkedPortRateSwitch{AffectedLinkID: linkID, AffectedLinkSummary: summary, Message: fmt.Sprintf("接口 [%s] 已被物理连线 [%s] 占用，确认切换速率为 %s 并同步复核模块/对端速率吗？", portName, summary, newRate)}
		}
		res.AffectedLinkID, res.AffectedLinkSummary = linkID, summary
	}
	if _, err := tx.Exec("UPDATE device_interfaces SET port_rate=? WHERE id=?", newRate, interfaceID); err != nil {
		return nil, err
	}
	if res.AffectedLinkID != "" {
		links, err := queryEnrichedLinks(tx, "l.id = ?", []any{res.AffectedLinkID})
		if err != nil {
			return nil, err
		}
		if len(links) != 1 {
			return nil, fmt.Errorf("连线 [%s] 不存在", res.AffectedLinkID)
		}
		var optics map[string]model.OpticModuleDict
		var fibers map[string]model.FiberTypeDict
		if s.devCenter != nil {
			optics, fibers, err = s.devCenter.GetMediaDicts()
			if err != nil {
				return nil, err
			}
		}
		link := links[0]
		validation := ValidateLinkMedia(LinkMediaContextFromProjectLink(link), optics, fibers)
		res.Warnings = append(res.Warnings, validation.Errors...)
		res.Warnings = append(res.Warnings, validation.Warnings...)
		if !strings.EqualFold(link.SrcPortRate, link.DstPortRate) && link.SrcPortRate != "" && link.DstPortRate != "" {
			res.Warnings = append(res.Warnings, fmt.Sprintf("当前连线两端端口速率不一致 (%s ↔ %s)，请记得同步调整对端或模块型号", link.SrcPortRate, link.DstPortRate))
		}
		if err := StoreLinkMediaConfirmationTx(tx, link.ID, nil); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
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

// BatchUpdateDeviceColors preserves the original error-only API for Go callers.
func (s *DeviceService) BatchUpdateDeviceColors(projectID string, deviceIDs []string, color string) error {
	_, err := s.BatchUpdateDeviceColorsDetailed(projectID, deviceIDs, color)
	return err
}

// BatchUpdateDeviceColorsDetailed sets/clears colors atomically and reports unique existing targets.
func (s *DeviceService) BatchUpdateDeviceColorsDetailed(projectID string, deviceIDs []string, color string) (int, error) {
	if len(deviceIDs) == 0 {
		return 0, nil
	}
	for _, id := range deviceIDs {
		if strings.TrimSpace(id) == "" {
			return 0, fmt.Errorf("设备 ID 不能为空")
		}
	}
	ids := dedupNonEmptyIDs(deviceIDs)
	normColor, err := normalizeOptionalHexColor(color)
	if err != nil {
		return 0, err
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return 0, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Format("2006-01-02 15:04:05")
	for _, id := range ids {
		res, err := tx.Exec(`UPDATE project_devices SET canvas_color = ?, updated_at = ? WHERE id = ?`, normColor, now, id)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		if n != 1 {
			return 0, fmt.Errorf("设备 [%s] 不存在或已被删除", id)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(ids), nil
}

func (s *DeviceService) loadDevicesByIDs(projectID string, ids []string) ([]model.ProjectDevice, error) {
	allDevs, err := s.ListDevices(projectID)
	if err != nil {
		return nil, err
	}
	idSet := make(map[string]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	out := make([]model.ProjectDevice, 0, len(ids))
	for _, d := range allDevs {
		if idSet[d.ID] {
			out = append(out, d)
		}
	}
	return out, nil
}

func cloneSingleDeviceInTx(
	tx *sql.Tx,
	src *model.ProjectDevice,
	snapJSON string,
	newHost string,
	placeOnCanvas bool,
	canvasX, canvasY float64,
	now string,
) (string, error) {
	var duplicates int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE LOWER(TRIM(hostname)) = LOWER(?)`, newHost).Scan(&duplicates); err != nil {
		return "", err
	}
	if duplicates > 0 {
		return "", fmt.Errorf("设备名称 [%s] 已存在", newHost)
	}
	tagsJSON, err := encodeDeviceTags(src.Tags)
	if err != nil {
		return "", err
	}
	devID := "dev_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	_, err = tx.Exec(`
		INSERT INTO project_devices (
			id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
			role, tier, status, serial_no, region, room, cabinet, u_start, u_height, power_w, weight_kg, mgmt_ip,
			chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, remark, tags_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, NULL, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, devID, newHost, src.TemplateID, snapJSON, src.Vendor, src.Category, src.FormFactor, src.Model,
		src.Role, src.Tier, emptyFallback(src.Status, "new"), src.Region, src.Room, src.Cabinet, maxInt(1, src.UHeight),
		src.PowerW, src.WeightKg, boolToInt(src.ChassisReady), boolToInt(placeOnCanvas && src.ChassisReady), canvasX, canvasY,
		src.CanvasColor, src.Remark, tagsJSON, now, now)
	if err != nil {
		return "", fmt.Errorf("复制设备 [%s] 失败: %w", newHost, err)
	}

	if src.FormFactor == "chassis" {
		for _, cc := range src.ChassisCards {
			pgJSON, _ := json.Marshal(cc.PortGroups)
			ccID := "cc_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
			if _, err := tx.Exec(`
				INSERT INTO device_chassis_cards (id, device_id, slot_no, card_template_id, card_model, port_groups_json)
				VALUES (?, ?, ?, ?, ?, ?)
			`, ccID, devID, cc.SlotNo, cc.CardTemplateID, cc.CardModel, string(pgJSON)); err != nil {
				return "", err
			}
			expanded, expErr := ExpandPortGroups(cc.PortGroups, cc.SlotNo)
			if expErr != nil {
				return "", expErr
			}
			if err := insertExpandedInterfacesTx(tx, devID, expanded); err != nil {
				return "", err
			}
		}
	} else {
		var tpl model.DeviceTemplate
		if json.Unmarshal([]byte(snapJSON), &tpl) == nil {
			expanded, expErr := ExpandPortGroups(tpl.PortGroups, "")
			if expErr != nil {
				return "", expErr
			}
			if err := insertExpandedInterfacesTx(tx, devID, expanded); err != nil {
				return "", err
			}
		}
	}
	return devID, nil
}

func (s *DeviceService) loadCloneSourceTx(tx *sql.Tx, deviceID string) (*model.ProjectDevice, error) {
	var d model.ProjectDevice
	var ready, onCanvas int
	var tagsJSON string
	err := tx.QueryRow(`SELECT id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
		role, tier, status, region, room, cabinet, u_height, power_w, weight_kg, chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, remark, tags_json
		FROM project_devices WHERE id = ?`, deviceID).Scan(
		&d.ID, &d.Hostname, &d.TemplateID, &d.TemplateSnapshotJSON, &d.Vendor, &d.Category, &d.FormFactor, &d.Model,
		&d.Role, &d.Tier, &d.Status, &d.Region, &d.Room, &d.Cabinet, &d.UHeight, &d.PowerW, &d.WeightKg,
		&ready, &onCanvas, &d.CanvasX, &d.CanvasY, &d.CanvasColor, &d.Remark, &tagsJSON)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("所选设备 [%s] 不存在或已被删除", deviceID)
	}
	if err != nil {
		return nil, err
	}
	d.Tags, err = model.DecodeDeviceTagsJSON(tagsJSON)
	if err != nil {
		return nil, fmt.Errorf("源设备标签损坏: %w", err)
	}
	d.ChassisReady, d.OnCanvas = ready == 1, onCanvas == 1
	if s.devCenter == nil {
		return nil, fmt.Errorf("无法校验源设备快照：设备规格服务不可用")
	}
	var snapshot model.DeviceTemplate
	var rawSnapshot map[string]json.RawMessage
	if !strings.HasPrefix(strings.TrimSpace(d.TemplateSnapshotJSON), "{") {
		return nil, fmt.Errorf("源设备 [%s] 模板快照必须为 JSON 对象", d.Hostname)
	}
	if err := json.Unmarshal([]byte(d.TemplateSnapshotJSON), &rawSnapshot); err != nil {
		return nil, fmt.Errorf("源设备模板快照损坏: %w", err)
	}
	if err := json.Unmarshal([]byte(d.TemplateSnapshotJSON), &snapshot); err != nil {
		return nil, fmt.Errorf("源设备模板快照损坏: %w", err)
	}
	snapshot.FormFactor, snapshot.Category = d.FormFactor, d.Category
	if err := decodeStoredPortGroups(string(rawSnapshot["port_groups"]), &snapshot.PortGroups, d.FormFactor == "chassis" || d.Category == "Accessory"); err != nil {
		return nil, fmt.Errorf("源设备端口快照损坏: %w", err)
	}
	if err := s.devCenter.validateStoredTemplateCapabilities(&snapshot); err != nil {
		return nil, fmt.Errorf("源设备 [%s] 快照能力无效: %w", d.Hostname, err)
	}
	resolvedSnapshot, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	d.TemplateSnapshotJSON = string(resolvedSnapshot)
	specs, err := s.devCenter.GetInterfaceTypeMap()
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(`SELECT slot_no, card_template_id, card_model, port_groups_json FROM device_chassis_cards WHERE device_id = ? ORDER BY slot_no`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var card model.DeviceChassisCard
		var raw string
		if err := rows.Scan(&card.SlotNo, &card.CardTemplateID, &card.CardModel, &raw); err != nil {
			return nil, err
		}
		if err := decodeStoredPortGroups(raw, &card.PortGroups, false); err != nil {
			return nil, fmt.Errorf("源设备板卡端口快照无效: %w", err)
		}
		if err := enrichAndValidatePortGroups(card.PortGroups, specs, card.SlotNo); err != nil {
			return nil, fmt.Errorf("源设备板卡 [%s] 快照能力无效: %w", card.CardModel, err)
		}
		d.ChassisCards = append(d.ChassisCards, card)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &d, nil
}

func loadCloneHostnamesTx(tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.Query(`SELECT hostname FROM project_devices`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := make(map[string]bool)
	for rows.Next() {
		var hostname string
		if err := rows.Scan(&hostname); err != nil {
			return nil, err
		}
		names[strings.ToLower(strings.TrimSpace(hostname))] = true
	}
	return names, rows.Err()
}

// CloneDevice reads its source and reserves a case-insensitive hostname in the same transaction.
func (s *DeviceService) CloneDevice(projectID, sourceDeviceID string, offsetX, offsetY float64) (*model.ProjectDevice, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	src, err := s.loadCloneSourceTx(tx, sourceDeviceID)
	if err != nil {
		return nil, err
	}
	scope, err := LoadProjectCatalogScopeWithDevCenter(tx, s.devCenter)
	if err != nil {
		return nil, err
	}
	if err := scope.ValidateTemplateIDAllowed(src.TemplateID, src.Model); err != nil {
		return nil, err
	}
	names, err := loadCloneHostnamesTx(tx)
	if err != nil {
		return nil, err
	}
	newHost := generateNextCloneHostname(src.Hostname, names)
	if offsetX == 0 && offsetY == 0 {
		offsetX, offsetY = 40, 40
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	id, err := cloneSingleDeviceInTx(tx, src, src.TemplateSnapshotJSON, newHost, src.ChassisReady, src.CanvasX+offsetX, src.CanvasY+offsetY, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Cloned device proj=%s src=%s -> id=%s host=%s", projectID, sourceDeviceID, id, newHost)
	return s.GetDevice(projectID, id)
}

// BatchCloneDevices atomically clones sources, clearing serial numbers, management IPs, and U-slots.
func (s *DeviceService) BatchCloneDevices(projectID string, req model.BatchCloneDevicesRequest) (*model.BatchCloneDevicesResult, error) {
	ids := dedupNonEmptyIDs(req.DeviceIDs)
	if len(ids) == 0 {
		return nil, fmt.Errorf("请至少选择 1 台要克隆的设备")
	}
	countPer := req.CountPerDevice
	if countPer <= 0 {
		countPer = 1
	}
	if countPer > 20 {
		return nil, fmt.Errorf("每台设备单次最多克隆 20 份（当前指定 %d 份）", countPer)
	}
	if len(ids)*countPer > 100 {
		return nil, fmt.Errorf("单次批量克隆总量上限为 100 台（当前 %d 台 × %d 份 = %d 台）", len(ids), countPer, len(ids)*countPer)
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
	names, err := loadCloneHostnamesTx(tx)
	if err != nil {
		return nil, err
	}
	createdIDs := make([]string, 0, len(ids)*countPer)
	scope, err := LoadProjectCatalogScopeWithDevCenter(tx, s.devCenter)
	if err != nil {
		return nil, err
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	for _, srcID := range ids {
		src, err := s.loadCloneSourceTx(tx, srcID)
		if err != nil {
			return nil, err
		}
		if err := scope.ValidateTemplateIDAllowed(src.TemplateID, src.Model); err != nil {
			return nil, err
		}
		for copyIdx := 1; copyIdx <= countPer; copyIdx++ {
			host := generateNextCloneHostname(src.Hostname, names)
			names[strings.ToLower(host)] = true
			id, err := cloneSingleDeviceInTx(tx, src, src.TemplateSnapshotJSON, host, req.PlaceOnCanvas,
				src.CanvasX+float64(40*copyIdx), src.CanvasY+float64(40*copyIdx), now)
			if err != nil {
				return nil, err
			}
			createdIDs = append(createdIDs, id)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	devices, err := s.loadDevicesByIDs(projectID, createdIDs)
	if err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Batch cloned devices proj=%s sources=%d total_cloned=%d", projectID, len(ids), len(createdIDs))
	return &model.BatchCloneDevicesResult{ClonedCount: len(createdIDs), Devices: devices}, nil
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
	for {
		candidate := trimmed + "-" + uuid.NewString()[:8]
		if !existingLower[strings.ToLower(candidate)] {
			return candidate
		}
	}
}

// PreviewBatchCreateDevices performs read-only validation on rule-generated device rows against
// existing project hostnames, batch duplicates, IPv4 syntax, actual cabinet total_u heights, and U-slot overlaps.
func (s *DeviceService) PreviewBatchCreateDevices(projectID string, req model.BatchCreateDevicesRequest) (*model.BatchCreateDevicesPreview, error) {
	defaultTags, err := model.NormalizeDeviceTags(req.Tags)
	if err != nil {
		return nil, err
	}
	if len(req.Items) == 0 {
		return &model.BatchCreateDevicesPreview{CanCreate: false, Rows: []model.BatchCreatePreviewRow{}}, nil
	}
	if len(req.Items) > 200 {
		return nil, fmt.Errorf("单次批量创建上限为 200 台设备（当前 %d 台）", len(req.Items))
	}
	tpl, err := s.devCenter.GetTemplate(req.TemplateID)
	if err != nil {
		return nil, err
	}
	if _, stErr := NormalizeDeviceStatus(req.Status); stErr != nil {
		return nil, stErr
	}

	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	defaultRackU, err := GetProjectDefaultRackU(pdb)
	if err != nil {
		return nil, err
	}
	scope, err := LoadProjectCatalogScopeWithDevCenter(pdb, s.devCenter)
	if err != nil {
		return nil, err
	}
	if err := scope.ValidateTemplateIDAllowed(tpl.ID, tpl.Model); err != nil {
		return nil, err
	}

	type cabKey struct{ region, room, cabinet string }
	type occSpan struct {
		hostname string
		start    int
		end      int
		rackSlot string
	}

	cabTotalU := make(map[cabKey]int)
	cRows, err := pdb.Query(`
		SELECT COALESCE(NULLIF(TRIM(region), ''), '默认区域'), TRIM(room), TRIM(cabinet), total_u
		FROM project_cabinets
	`)
	if err != nil {
		return nil, err
	}
	for cRows.Next() {
		var reg, rm, cab string
		var tu int
		if cRows.Scan(&reg, &rm, &cab, &tu) == nil {
			cabTotalU[cabKey{reg, rm, cab}] = tu
		}
	}
	cRows.Close()

	existingHosts := make(map[string]bool)
	occupiedByCab := make(map[cabKey][]occSpan)
	dRows, err := pdb.Query(`
		SELECT hostname, COALESCE(NULLIF(TRIM(region), ''), '默认区域'), TRIM(room), TRIM(cabinet), u_start, u_height, rack_slot
		FROM project_devices
	`)
	if err != nil {
		return nil, err
	}
	for dRows.Next() {
		var host, reg, rm, cab, rSlot string
		var uStart sql.NullInt64
		var uH int
		if dRows.Scan(&host, &reg, &rm, &cab, &uStart, &uH, &rSlot) == nil {
			existingHosts[strings.ToLower(strings.TrimSpace(host))] = true
			if rm != "" && cab != "" && uStart.Valid && uStart.Int64 > 0 {
				if uH < 1 {
					uH = 1
				}
				st := int(uStart.Int64)
				key := cabKey{reg, rm, cab}
				occupiedByCab[key] = append(occupiedByCab[key], occSpan{hostname: host, start: st, end: st + uH - 1, rackSlot: model.NormalizeRackSlot(rSlot)})
			}
		}
	}
	dRows.Close()

	batchHosts := make(map[string]bool, len(req.Items))
	rowsOut := make([]model.BatchCreatePreviewRow, 0, len(req.Items))
	conflictCount := 0

	for idx, it := range req.Items {
		host := strings.TrimSpace(it.Hostname)
		reg := strings.TrimSpace(it.Region)
		rm := strings.TrimSpace(it.Room)
		cab := strings.TrimSpace(it.Cabinet)
		normReg := emptyFallback(reg, "默认区域")
		uH := it.UHeight
		if uH <= 0 {
			uH = maxInt(1, tpl.UHeight)
		}
		key := cabKey{normReg, rm, cab}
		totalU := defaultRackU
		if rm != "" && cab != "" {
			if tu, ok := cabTotalU[key]; ok && tu > 0 {
				totalU = tu
			}
		}

		var issues []string
		if uH > 48 {
			issues = append(issues, "占用 U 高需在 1 ~ 48U 之间")
		}
		if it.UStart != nil && *it.UStart < 1 {
			issues = append(issues, "起始 U 位必须大于等于 1")
		}
		tags, tagErr := batchCreateTags(defaultTags, it.Tags)
		if tagErr != nil {
			issues = append(issues, tagErr.Error())
		}
		lowerHost := strings.ToLower(host)
		if host == "" {
			issues = append(issues, "设备名称空")
		} else if existingHosts[lowerHost] {
			issues = append(issues, "项目内重名")
		} else if batchHosts[lowerHost] {
			issues = append(issues, "批内重名")
		}
		if host != "" {
			batchHosts[lowerHost] = true
		}

		if strings.TrimSpace(it.MgmtIP) != "" {
			if _, ipErr := ValidateOptionalMgmtIP(it.MgmtIP); ipErr != nil {
				issues = append(issues, "管理IP格式无效")
			}
		}

		rackSlot, slotErr := model.ParseRackSlot(it.RackSlot)
		if slotErr != nil {
			issues = append(issues, slotErr.Error())
			rackSlot = model.RackSlotFull
		}

		if it.UStart != nil && *it.UStart > 0 {
			st := *it.UStart
			en := st + uH - 1
			if rm == "" || cab == "" {
				issues = append(issues, "填U位需先填机房和机柜")
			} else {
				if st < 1 || en > totalU {
					issues = append(issues, fmt.Sprintf("超出%dU(%s-%s)", totalU, cab, fmt.Sprintf("U%d~U%d", st, en)))
				}
				var hits []string
				for _, sp := range occupiedByCab[key] {
					if st <= sp.end && sp.start <= en && model.RackSlotsOverlap(rackSlot, sp.rackSlot) {
						hits = append(hits, sp.hostname)
					}
				}
				if len(hits) > 0 {
					issues = append(issues, fmt.Sprintf("与 %s U位冲突", strings.Join(hits, ",")))
				}
				occupiedByCab[key] = append(occupiedByCab[key], occSpan{hostname: emptyFallback(host, fmt.Sprintf("#%d", idx+1)), start: st, end: en, rackSlot: rackSlot})
			}
		}

		var uCopy *int
		if it.UStart != nil {
			v := *it.UStart
			uCopy = &v
		}
		issueText := strings.Join(issues, "；")
		hasConflict := len(issues) > 0
		if hasConflict {
			conflictCount++
		}
		rowsOut = append(rowsOut, model.BatchCreatePreviewRow{
			Tags:          tags,
			Idx:           idx + 1,
			Hostname:      host,
			Region:        reg,
			Room:          rm,
			Cabinet:       cab,
			UStart:        uCopy,
			UHeight:       uH,
			RackSlot:      rackSlot,
			CabinetTotalU: totalU,
			MgmtIP:        strings.TrimSpace(it.MgmtIP),
			Conflict:      hasConflict,
			Issue:         issueText,
		})
	}

	return &model.BatchCreateDevicesPreview{
		CanCreate:     conflictCount == 0 && len(rowsOut) > 0,
		TotalCount:    len(rowsOut),
		ConflictCount: conflictCount,
		Rows:          rowsOut,
	}, nil
}

// BatchCreateDevices creates multiple devices from one template atomically with U-slot validation and canvas auto-placement (C1).
func (s *DeviceService) BatchCreateDevices(projectID string, req model.BatchCreateDevicesRequest) (*model.BatchCreateDevicesResult, error) {
	defaultTags, err := model.NormalizeDeviceTags(req.Tags)
	if err != nil {
		return nil, err
	}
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

	scope, err := LoadProjectCatalogScopeWithDevCenter(tx, s.devCenter)
	if err != nil {
		return nil, err
	}
	if err := scope.ValidateTemplateIDAllowed(tpl.ID, tpl.Model); err != nil {
		return nil, err
	}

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
		tags, tagErr := batchCreateTags(defaultTags, it.Tags)
		if tagErr != nil {
			return nil, fmt.Errorf("第 %d 条标签无效: %w", idx+1, tagErr)
		}
		tagsJSON, tagErr := encodeDeviceTags(tags)
		if tagErr != nil {
			return nil, tagErr
		}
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
		if uHeight > 48 {
			return nil, fmt.Errorf("第 %d 条占用 U 高需在 1 ~ 48U 之间", idx+1)
		}

		reg := strings.TrimSpace(it.Region)
		rm := strings.TrimSpace(it.Room)
		cab := strings.TrimSpace(it.Cabinet)
		mgmtIP, ipErr := ValidateOptionalMgmtIP(it.MgmtIP)
		if ipErr != nil {
			return nil, fmt.Errorf("第 %d 条 [%s] %v", idx+1, host, ipErr)
		}
		rackSlot, slotErr := model.ParseRackSlot(it.RackSlot)
		if slotErr != nil {
			return nil, fmt.Errorf("第 %d 条 [%s] %v", idx+1, host, slotErr)
		}
		hasConflict, conflictMsg, cErr := EnsureCabinetAndValidateUTx(tx, "", reg, rm, cab, it.UStart, uHeight, rackSlot)
		if cErr != nil {
			return nil, cErr
		}
		if hasConflict {
			return nil, &ErrDeviceUConflict{Message: fmt.Sprintf("第 %d 条 [%s] %s", idx+1, host, conflictMsg)}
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
				role, tier, status, serial_no, region, room, cabinet, u_start, u_height, rack_slot, power_w, weight_kg, mgmt_ip,
				chassis_ready, on_canvas, canvas_x, canvas_y, canvas_color, remark, tags_json, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?)
		`, devID, host, tpl.ID, string(snapBytes), tpl.Vendor, tpl.Category, tpl.FormFactor, tpl.Model,
			strings.TrimSpace(req.Role), strings.TrimSpace(req.Tier), devStatus, strings.TrimSpace(it.SerialNo),
			reg, rm, cab, it.UStart, uHeight, rackSlot, tpl.PowerW, tpl.WeightKg, mgmtIP,
			boolToInt(chassisReady), boolToInt(placeOnCanvas), cx, cy, strings.TrimSpace(it.Remark), tagsJSON, now, now); err != nil {
			return nil, fmt.Errorf("批量创建第 %d 条 [%s] 失败: %w", idx+1, host, err)
		}
		if err := insertExpandedInterfacesTx(tx, devID, expandedPorts); err != nil {
			return nil, err
		}
		if mgmtIP != "" {
			if err := syncDeviceMgmtIPToIPAMTx(tx, devID, host, mgmtIP, now); err != nil {
				return nil, fmt.Errorf("同步设备 [%s] 管理 IP 失败: %w", host, err)
			}
		}
		createdIDs = append(createdIDs, devID)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	res.CreatedCount = len(createdIDs)
	res.Devices, _ = s.loadDevicesByIDs(projectID, createdIDs)
	logger.Info("device_svc", "Batch created devices proj=%s count=%d model=%s", projectID, res.CreatedCount, tpl.Model)
	return res, nil
}

// BatchUpdateDevices updates location/role/tier/status/u_height/power_w/weight_kg/canvas_color/rack-clear attributes
// for selected devices atomically and recalculates link spaces.
func (s *DeviceService) BatchUpdateDevices(projectID string, req model.BatchUpdateDevicesRequest) (*model.BatchUpdateDevicesResult, error) {
	req.DeviceIDs = dedupNonEmptyIDs(req.DeviceIDs)
	requestedTags, err := model.NormalizeDeviceTags(req.Tags)
	if err != nil {
		return nil, err
	}
	if req.TagOp != "" && req.TagOp != "append" && req.TagOp != "remove" && req.TagOp != "replace" {
		return nil, fmt.Errorf("tag_op 必须为 append、remove 或 replace")
	}
	// Missing tags always preserves labels; clearing requires an explicit [].
	if req.Tags == nil {
		req.TagOp = ""
	}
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
	if req.UHeight != nil && (*req.UHeight < 1 || *req.UHeight > 48) {
		return nil, fmt.Errorf("占用 U 高需在 1 ~ 48U 之间")
	}
	if req.PowerW != nil && *req.PowerW < 0 {
		return nil, fmt.Errorf("设备功耗不能为负数")
	}
	if req.WeightKg != nil && *req.WeightKg < 0 {
		return nil, fmt.Errorf("设备重量不能为负数")
	}
	var normColor string
	if req.CanvasColor != nil {
		c, cErr := normalizeOptionalHexColor(*req.CanvasColor)
		if cErr != nil {
			return nil, cErr
		}
		normColor = c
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
	defaultRackU, err := GetProjectDefaultRackU(tx)
	if err != nil {
		return nil, err
	}
	updated := 0

	for _, id := range req.DeviceIDs {
		var hostname, curReg, curRm, curCab, curRackSlot, curRole, curTier, curStatus, curColor, tagsJSON string
		var curUStart sql.NullInt64
		var curUH int
		var curPowerW, curWeightKg float64
		err := tx.QueryRow(`
			SELECT hostname, region, room, cabinet, u_start, u_height, rack_slot, role, tier, status, power_w, weight_kg, canvas_color, tags_json
			FROM project_devices WHERE id = ?
		`, id).Scan(&hostname, &curReg, &curRm, &curCab, &curUStart, &curUH, &curRackSlot, &curRole, &curTier, &curStatus, &curPowerW, &curWeightKg, &curColor, &tagsJSON)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		curRackSlot = model.NormalizeRackSlot(curRackSlot)
		currentTags, err := model.DecodeDeviceTagsJSON(tagsJSON)
		if err != nil {
			return nil, fmt.Errorf("设备 [%s] 标签无效: %w", hostname, err)
		}
		nextTags, err := applyDeviceTagOperation(currentTags, requestedTags, req.TagOp)
		if err != nil {
			return nil, fmt.Errorf("设备 [%s] 标签更新失败: %w", hostname, err)
		}
		tagsJSON, err = encodeDeviceTags(nextTags)
		if err != nil {
			return nil, err
		}
		origReg, origRm, origCab := curReg, curRm, curCab
		if req.Region != nil {
			curReg = strings.TrimSpace(*req.Region)
		}
		if req.Room != nil {
			curRm = strings.TrimSpace(*req.Room)
		}
		if req.Cabinet != nil {
			curCab = strings.TrimSpace(*req.Cabinet)
		}
		locChanged := emptyFallback(strings.TrimSpace(curReg), "默认区域") != emptyFallback(strings.TrimSpace(origReg), "默认区域") ||
			strings.TrimSpace(curRm) != strings.TrimSpace(origRm) ||
			strings.TrimSpace(curCab) != strings.TrimSpace(origCab)

		if req.Role != nil {
			curRole = strings.TrimSpace(*req.Role)
		}
		if req.Tier != nil {
			curTier = strings.TrimSpace(*req.Tier)
		}
		if req.Status != nil {
			curStatus = normStatus
		}
		if req.UHeight != nil {
			curUH = *req.UHeight
		}
		if curUH < 1 {
			curUH = 1
		}
		slotChanged := false
		if req.RackSlot != nil {
			parsedSlot, slotErr := model.ParseRackSlot(*req.RackSlot)
			if slotErr != nil {
				return nil, fmt.Errorf("设备 [%s] %v", hostname, slotErr)
			}
			slotChanged = parsedSlot != curRackSlot
			curRackSlot = parsedSlot
		}
		if req.PowerW != nil {
			curPowerW = *req.PowerW
		}
		if req.WeightKg != nil {
			curWeightKg = *req.WeightKg
		}
		if req.CanvasColor != nil {
			curColor = normColor
		}

		var finalUStart *int
		if curUStart.Valid && curUStart.Int64 > 0 {
			v := int(curUStart.Int64)
			finalUStart = &v
		}
		if req.ClearRack {
			curCab = ""
			finalUStart = nil
			curRackSlot = model.RackSlotFull
		} else if req.ClearUStart {
			finalUStart = nil
			curRackSlot = model.RackSlotFull
		}

		if curRm != "" && curCab != "" {
			if (locChanged || req.UHeight != nil || slotChanged) && finalUStart != nil {
				hasConflict, conflictMsg, uErr := EnsureCabinetAndValidateUTx(tx, id, curReg, curRm, curCab, finalUStart, curUH, curRackSlot)
				clearOnMove := locChanged && req.ClearUStartOnMove
				if uErr != nil && !(clearOnMove && strings.HasPrefix(uErr.Error(), "U位越界：")) {
					return nil, uErr
				}
				if hasConflict || uErr != nil {
					if clearOnMove {
						finalUStart = nil
						curRackSlot = model.RackSlotFull
					} else {
						return nil, &ErrDeviceUConflict{Message: fmt.Sprintf("设备 [%s] 批量变更失败：%s", hostname, conflictMsg)}
					}
				}
			} else {
				regNorm := emptyFallback(curReg, "默认区域")
				cabID := "cab_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
				_, _ = tx.Exec(`
					INSERT OR IGNORE INTO project_cabinets (id, region, room, cabinet, total_u, sort_order, remark)
					VALUES (?, ?, ?, ?, ?, 0, '')
				`, cabID, regNorm, curRm, curCab, defaultRackU)
			}
		} else if finalUStart != nil {
			// Cannot keep u_start if device has no room or no cabinet
			finalUStart = nil
		}

		if _, err := tx.Exec(`
			UPDATE project_devices
			SET region=?, room=?, cabinet=?, u_start=?, u_height=?, rack_slot=?, role=?, tier=?, status=?, power_w=?, weight_kg=?, canvas_color=?, tags_json=?, updated_at=?
			WHERE id=?
		`, curReg, curRm, curCab, finalUStart, curUH, curRackSlot, curRole, curTier, curStatus, curPowerW, curWeightKg, curColor, tagsJSON, now, id); err != nil {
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

// AllocateMgmtIPs assigns sequential unused IPv4 addresses within a subnet to devices lacking management IPs (supports dry_run preview).
func (s *DeviceService) AllocateMgmtIPs(projectID string, req model.AllocateMgmtIPRequest) (*model.AllocateMgmtIPResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	cidrStr := strings.TrimSpace(req.CIDR)
	if cidrStr == "" {
		if err := tx.QueryRow(`SELECT value FROM project_meta WHERE key = 'settings_mgmt_subnet_cidr'`).Scan(&cidrStr); err != nil && err != sql.ErrNoRows {
			return nil, err
		}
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
	baseBytes := pfx.Addr().As4()
	// Use uint64 so /0 and a /32 ending at 255.255.255.255 cannot wrap.
	netInt := uint64(binary.BigEndian.Uint32(baseBytes[:]))
	bcastInt := netInt + (uint64(1) << (32 - bits)) - 1
	startInt, endInt := netInt, bcastInt
	// RFC 3021 /31 links and /32 hosts have no excluded boundary addresses.
	if bits < 31 {
		startInt++
		endInt--
	}

	if strings.TrimSpace(req.StartIP) != "" {
		stAddr, sErr := netip.ParseAddr(strings.TrimSpace(req.StartIP))
		if sErr != nil || !stAddr.Is4() || !pfx.Contains(stAddr) {
			return nil, fmt.Errorf("起始 IP [%s] 无效或不在网段 %s 内", req.StartIP, pfx.String())
		}
		sb := stAddr.As4()
		v := uint64(binary.BigEndian.Uint32(sb[:]))
		if v < startInt || v > endInt {
			return nil, fmt.Errorf("起始 IP [%s] 必须位于网段 %s 的有效主机范围内，不能使用网络地址或广播地址", req.StartIP, pfx.String())
		}
		startInt = v
	}
	// Bound work relative to the requested start, never by truncating the subnet.
	if endInt-startInt+1 > 1<<20 {
		endInt = startInt + (1 << 20) - 1
	}

	rows, err := tx.Query(`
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
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	targetSet := make(map[string]bool, len(req.DeviceIDs))
	for _, id := range req.DeviceIDs {
		if strings.TrimSpace(id) != "" {
			targetSet[id] = true
		}
	}

	usedIPs := make(map[string]bool)
	reassignDevices := make(map[string]bool)
	if req.Overwrite {
		for _, d := range allDevs {
			if d.status != "retired" && (len(targetSet) == 0 || targetSet[d.id]) {
				reassignDevices[d.id] = true
			}
		}
	}
	reservedRows, err := tx.Query(`
		SELECT ip_addr, role, device_id FROM project_ip_addresses WHERE status != 'deprecated'
		UNION ALL
		SELECT gateway_ip, '', NULL FROM project_ip_prefixes WHERE TRIM(gateway_ip) != ''
	`)
	if err != nil {
		return nil, err
	}
	for reservedRows.Next() {
		var raw, role string
		var deviceID sql.NullString
		if err := reservedRows.Scan(&raw, &role, &deviceID); err != nil {
			reservedRows.Close()
			return nil, err
		}
		if role == "mgmt" && deviceID.Valid && reassignDevices[deviceID.String] {
			continue
		}
		if addr, err := netip.ParseAddr(stripCIDRSuffix(raw)); err == nil && addr.Is4() {
			usedIPs[addr.String()] = true
		}
	}
	if err := reservedRows.Err(); err != nil {
		reservedRows.Close()
		return nil, err
	}
	reservedRows.Close()
	var queue []devRow
	var skippedItems []model.AllocateMgmtIPItem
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
			skippedItems = append(skippedItems, model.AllocateMgmtIPItem{
				DeviceID:  d.id,
				Hostname:  d.hostname,
				MgmtIP:    d.mgmtIP,
				OldMgmtIP: d.mgmtIP,
				Action:    "skip",
				Reason:    "退网设备跳过",
			})
			continue
		}
		if !req.Overwrite && strings.TrimSpace(d.mgmtIP) != "" {
			if ip := stripCIDRSuffix(d.mgmtIP); ip != "" {
				usedIPs[ip] = true
			}
			skipped++
			skippedItems = append(skippedItems, model.AllocateMgmtIPItem{
				DeviceID:  d.id,
				Hostname:  d.hostname,
				MgmtIP:    d.mgmtIP,
				OldMgmtIP: d.mgmtIP,
				Action:    "skip",
				Reason:    "已有管理 IP（未勾选覆盖）",
			})
			continue
		}
		queue = append(queue, d)
	}

	cursor := startInt
	assignments := make([]model.AllocateMgmtIPItem, 0, len(queue))
	for _, d := range queue {
		assigned := ""
		for cursor <= endInt {
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], uint32(cursor))
			cursor++
			cand := netip.AddrFrom4(b).String()
			if !usedIPs[cand] {
				usedIPs[cand] = true
				assigned = cand
				break
			}
		}
		if assigned == "" {
			return nil, fmt.Errorf("网段 %s 可用主机 IP 地址不足或已达到从起始 IP 向后最多 1048576 个地址的扫描上限（已分配 %d 台，剩余 %d 台）",
				pfx.String(), len(assignments), len(queue)-len(assignments))
		}
		assignments = append(assignments, model.AllocateMgmtIPItem{
			DeviceID:  d.id,
			Hostname:  d.hostname,
			MgmtIP:    assigned,
			OldMgmtIP: d.mgmtIP,
			Action:    "assign",
		})
	}

	allItems := make([]model.AllocateMgmtIPItem, 0, len(assignments)+len(skippedItems))
	allItems = append(allItems, assignments...)
	allItems = append(allItems, skippedItems...)

	if req.DryRun || len(assignments) == 0 {
		return &model.AllocateMgmtIPResult{
			AssignedCount: len(assignments),
			SkippedCount:  skipped,
			DryRun:        req.DryRun,
			Assignments:   assignments,
			Items:         allItems,
		}, nil
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	for _, item := range assignments {
		if _, err := tx.Exec(`UPDATE project_devices SET mgmt_ip = ?, updated_at = ? WHERE id = ?`, item.MgmtIP, now, item.DeviceID); err != nil {
			return nil, err
		}
		if err := syncDeviceMgmtIPToIPAMTx(tx, item.DeviceID, item.Hostname, item.MgmtIP, now); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("device_svc", "Allocated %d mgmt IPs in %s proj=%s", len(assignments), pfx.String(), projectID)
	return &model.AllocateMgmtIPResult{
		AssignedCount: len(assignments),
		SkippedCount:  skipped,
		Assignments:   assignments,
		Items:         allItems,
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

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var hostname, oldModel, oldForm string
	var oldUHeight int
	err = tx.QueryRow(`SELECT hostname, model, form_factor, u_height FROM project_devices WHERE id = ?`, deviceID).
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

	occList, err := loadOccupiedInterfacesForDevice(tx, deviceID)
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

	var opticMap map[string]model.OpticModuleDict
	var fiberMap map[string]model.FiberTypeDict
	if s.devCenter != nil {
		opticMap, fiberMap, err = s.devCenter.GetMediaDicts()
		if err != nil {
			return nil, fmt.Errorf("加载换型介质校验字典失败: %w", err)
		}
	}
	proposed := make(map[string]ExpandedPortItem, len(matched))
	for _, mapping := range matched {
		for _, port := range targetPorts {
			if port.PortName == mapping.NewPortName {
				proposed[mapping.OldInterfaceID] = port
				break
			}
		}
	}
	mediaWarnings, mediaErr := validateDeviceTemplateLinksTx(tx, deviceID, opticMap, fiberMap, proposed)
	warnings = append(warnings, mediaWarnings...)
	if mediaErr != nil {
		warnings = append(warnings, mediaErr.Error())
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
		CanMigrateSafely:     len(unmatched) == 0 && mediaErr == nil,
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

	var opticMap map[string]model.OpticModuleDict
	var fiberMap map[string]model.FiberTypeDict
	if s.devCenter != nil {
		opticMap, fiberMap, err = s.devCenter.GetMediaDicts()
		if err != nil {
			return nil, fmt.Errorf("加载换型介质校验字典失败: %w", err)
		}
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	scope, err := LoadProjectCatalogScopeWithDevCenter(tx, s.devCenter)
	if err != nil {
		return nil, err
	}
	if err := scope.ValidateTemplateIDAllowed(tpl.ID, tpl.Model); err != nil {
		return nil, err
	}

	var hostname, region, room, cabinet, rackSlot string
	var uStartSQL sql.NullInt64
	var oldUHeight, curOnCanvas int
	var tagsJSON string
	err = tx.QueryRow(`
		SELECT hostname, region, room, cabinet, u_start, u_height, rack_slot, on_canvas, tags_json
		FROM project_devices WHERE id = ?
	`, deviceID).Scan(&hostname, &region, &room, &cabinet, &uStartSQL, &oldUHeight, &rackSlot, &curOnCanvas, &tagsJSON)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("设备不存在")
	}
	if err != nil {
		return nil, err
	}

	if _, err := model.DecodeDeviceTagsJSON(tagsJSON); err != nil {
		return nil, fmt.Errorf("源设备标签无效: %w", err)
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

	occList, err := loadOccupiedInterfacesForDevice(tx, deviceID)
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
		usedNewPorts[m.NewPortName] = true
	}

	if len(autoUnmatched) > 0 && !req.DeleteUnmatchedLinks {
		return nil, fmt.Errorf("有 %d 条已占用连线在新模板中没有对应端口，请手动指定映射或勾选“删除无法映射的连线（将移入回收站）”", len(autoUnmatched))
	}

	if finalUHeight != oldUHeight {
		hasConflict, conflictMsg, cErr := EnsureCabinetAndValidateUTx(tx, deviceID, region, room, cabinet, uStart, finalUHeight, rackSlot)
		if cErr != nil {
			return nil, cErr
		}
		if hasConflict {
			return nil, &ErrDeviceUConflict{Message: "更换模板更新 U 高失败：" + conflictMsg}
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

	// Capture original names before the temporary rename for same-name config migration.
	oldIDRows, err := tx.Query(`SELECT id, port_name FROM device_interfaces WHERE device_id = ?`, deviceID)
	if err != nil {
		return nil, err
	}
	var oldIfIDs []string
	oldPortNames := make(map[string]string)
	for oldIDRows.Next() {
		var oid, portName string
		if err := oldIDRows.Scan(&oid, &portName); err != nil {
			oldIDRows.Close()
			return nil, err
		}
		oldIfIDs = append(oldIfIDs, oid)
		oldPortNames[oid] = portName
	}
	if err := oldIDRows.Err(); err != nil {
		oldIDRows.Close()
		return nil, err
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
	migratedLinkIDs := make(map[string]bool)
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
		if !migratedLinkIDs[occ.linkID] {
			migratedCount++
		}
		migratedLinkIDs[occ.linkID] = true
	}

	// Migrate mapped port configuration before deleting interfaces and triggering FK actions.
	for _, oid := range oldIfIDs {
		targetName, mapped := chosenByOldIf[oid]
		if !mapped {
			oldPortName := oldPortNames[oid]
			if newIfByPortName[oldPortName] != "" && !usedNewPorts[oldPortName] {
				targetName, mapped = oldPortName, true
				usedNewPorts[oldPortName] = true
			}
		}
		if mapped {
			newIfID := newIfByPortName[targetName]
			if newIfID == "" {
				return nil, fmt.Errorf("内部错误：未找到新接口 ID (%s)", targetName)
			}
			if _, err := tx.Exec(`UPDATE device_port_l2l3_configs SET target_id = ? WHERE target_type = 'interface' AND target_id = ?`, newIfID, oid); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(`UPDATE device_l3_interfaces SET physical_interface_id = ? WHERE physical_interface_id = ?`, newIfID, oid); err != nil {
				return nil, err
			}
		} else if _, err := tx.Exec(`DELETE FROM device_port_l2l3_configs WHERE target_type = 'interface' AND target_id = ?`, oid); err != nil {
			return nil, err
		}
	}

	// Delete old interface rows cleanly, including polymorphic targets without FKs.
	for _, oid := range oldIfIDs {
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

	warnings, err := validateDeviceTemplateLinksTx(tx, deviceID, opticMap, fiberMap, nil)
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
	logger.Info("device_svc", "Changed device template proj=%s dev=%s(%s) new_model=%s migrated=%d deleted=%d",
		projectID, hostname, deviceID, tpl.Model, migratedCount, deletedCount)
	return &model.ChangeTemplateResult{
		Device:        dev,
		MigratedLinks: migratedCount,
		DeletedLinks:  deletedCount,
		Warnings:      warnings,
	}, nil
}

// validateDeviceTemplateLinksTx checks final endpoints, or proposed ports in a read-only preview.
// A nil proposal applies negotiated rates inside the caller's model-change transaction.
func validateDeviceTemplateLinksTx(tx *sql.Tx, deviceID string, optics map[string]model.OpticModuleDict, fibers map[string]model.FiberTypeDict, proposed map[string]ExpandedPortItem) ([]string, error) {
	links, err := queryEnrichedLinks(tx, "l.src_device_id = ? OR l.dst_device_id = ?", []any{deviceID, deviceID})
	if err != nil {
		return nil, err
	}
	warnings := []string{}
	for _, link := range links {
		src, err := inspectInterfaceTx(tx, link.SrcInterfaceID)
		if err != nil {
			return nil, err
		}
		dst, err := inspectInterfaceTx(tx, link.DstInterfaceID)
		if err != nil {
			return nil, err
		}
		applyProposed := func(info *inspectedInterface, interfaceID string) {
			if port, ok := proposed[interfaceID]; ok {
				info.specCode = port.InterfaceSpecCode
				info.portName, info.connector, info.portRate = port.PortName, port.Connector, port.PortRate
				info.supportedRates, info.portRole = port.SupportedRates, port.PortRole
			}
		}
		applyProposed(&src, link.SrcInterfaceID)
		applyProposed(&dst, link.DstInterfaceID)
		effSrc, effDst, targetSrc, targetDst, warning, rateError := NegotiatePortRates(
			src.hostname, src.portName, src.portRate, src.supportedRates,
			dst.hostname, dst.portName, dst.portRate, dst.supportedRates)
		if rateError != "" {
			return nil, fmt.Errorf("更换模板速率校验失败：%s", rateError)
		}
		validation := ValidateLinkMedia(LinkMediaContext{
			SrcHostname: src.hostname, SrcPortName: src.portName, SrcConnector: src.connector,
			SrcInterfaceSpecCode: src.specCode,
			SrcPortRate:          effSrc, SrcSupportedRates: src.supportedRates, SrcPortRole: src.portRole,
			DstHostname: dst.hostname, DstPortName: dst.portName, DstConnector: dst.connector,
			DstInterfaceSpecCode: dst.specCode,
			DstPortRate:          effDst, DstSupportedRates: dst.supportedRates, DstPortRole: dst.portRole,
			PartCategory: link.PartCategory, SrcOpticType: link.SrcOpticType, DstOpticType: link.DstOpticType,
			FiberType: link.FiberType, SpaceType: link.SpaceType,
		}, optics, fibers)
		if len(validation.Errors) > 0 {
			return nil, fmt.Errorf("更换模板介质校验失败 [%s:%s ↔ %s:%s]：%s", src.hostname, src.portName, dst.hostname, dst.portName, strings.Join(validation.Errors, "；"))
		}
		if proposed == nil && targetSrc != "" {
			if _, err := tx.Exec(`UPDATE device_interfaces SET port_rate=? WHERE id=?`, targetSrc, link.SrcInterfaceID); err != nil {
				return nil, err
			}
		}
		if proposed == nil && targetDst != "" {
			if _, err := tx.Exec(`UPDATE device_interfaces SET port_rate=? WHERE id=?`, targetDst, link.DstInterfaceID); err != nil {
				return nil, err
			}
		}
		if warning != "" {
			warnings = append(warnings, warning)
		}
		warnings = append(warnings, validation.Warnings...)
		if proposed == nil {
			if err := StoreLinkMediaConfirmationTx(tx, link.ID, nil); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(`UPDATE project_links SET updated_at=? WHERE id=?`, time.Now().Format("2006-01-02 15:04:05"), link.ID); err != nil {
				return nil, err
			}
		}
	}
	return warnings, nil
}

func loadOccupiedInterfacesForDevice(pdb interface {
	Query(string, ...any) (*sql.Rows, error)
}, deviceID string) ([]occupiedIfMigrationInfo, error) {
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

	var curRegion, curRoom, curCabinet, curRackSlot string
	var uHeight int
	err = tx.QueryRow(`SELECT region, room, cabinet, u_height, rack_slot FROM project_devices WHERE id = ?`, deviceID).
		Scan(&curRegion, &curRoom, &curCabinet, &uHeight, &curRackSlot)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("设备不存在")
	}
	if err != nil {
		return nil, err
	}
	if uHeight < 1 {
		uHeight = 1
	}
	targetSlot := model.NormalizeRackSlot(curRackSlot)
	if strings.TrimSpace(req.RackSlot) != "" {
		parsedSlot, slotErr := model.ParseRackSlot(req.RackSlot)
		if slotErr != nil {
			return nil, slotErr
		}
		targetSlot = parsedSlot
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
	hasConflict, conflictMsg, err := EnsureCabinetAndValidateUTx(tx, deviceID, targetRegion, targetRoom, targetCab, &uStart, uHeight, targetSlot)
	if err != nil {
		return nil, err
	}
	if hasConflict {
		return nil, &ErrDeviceUConflict{Message: conflictMsg}
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	if _, err := tx.Exec(`
		UPDATE project_devices SET region = ?, room = ?, cabinet = ?, u_start = ?, rack_slot = ?, updated_at = ? WHERE id = ?
	`, targetRegion, targetRoom, targetCab, uStart, targetSlot, now, deviceID); err != nil {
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
