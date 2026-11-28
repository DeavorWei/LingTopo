package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// DeviceCenterService manages global interface specs, device templates, and linecard templates in global.db.
type DeviceCenterService struct {
	globalDB *sql.DB
}

func NewDeviceCenterService(globalDB *sql.DB) *DeviceCenterService {
	return &DeviceCenterService{globalDB: globalDB}
}

// ListInterfaceTypes returns all standard interface type specifications ordered by sort_order.
func (s *DeviceCenterService) ListInterfaceTypes() ([]model.InterfaceTypeDict, error) {
	rows, err := s.globalDB.Query(`
		SELECT code, name, connector, default_rate, supported_rates_json, port_role, default_prefix, description, allowed_parts_json, sort_order
		FROM interface_type_dict
		ORDER BY sort_order ASC, code ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []model.InterfaceTypeDict
	for rows.Next() {
		var item model.InterfaceTypeDict
		var ratesJSON, partsJSON string
		if err := rows.Scan(
			&item.Code, &item.Name, &item.Connector, &item.DefaultRate,
			&ratesJSON, &item.PortRole, &item.DefaultPrefix, &item.Description,
			&partsJSON, &item.SortOrder,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(ratesJSON), &item.SupportedRates)
		_ = json.Unmarshal([]byte(partsJSON), &item.AllowedParts)
		list = append(list, item)
	}
	return list, rows.Err()
}

// GetInterfaceTypeMap returns a lookup map of spec code -> InterfaceTypeDict.
func (s *DeviceCenterService) GetInterfaceTypeMap() (map[string]model.InterfaceTypeDict, error) {
	list, err := s.ListInterfaceTypes()
	if err != nil {
		return nil, err
	}
	m := make(map[string]model.InterfaceTypeDict, len(list))
	for _, it := range list {
		m[it.Code] = it
	}
	return m, nil
}

// ReorderInterfaceTypes updates sort_order in interface_type_dict according to the provided code sequence.
func (s *DeviceCenterService) ReorderInterfaceTypes(codes []string) ([]model.InterfaceTypeDict, error) {
	if len(codes) == 0 {
		return nil, fmt.Errorf("接口类型排序列表不能为空")
	}

	tx, err := s.globalDB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	seen := make(map[string]bool)
	order := 10
	for _, raw := range codes {
		code := strings.TrimSpace(raw)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		if _, err := tx.Exec(`UPDATE interface_type_dict SET sort_order = ? WHERE code = ?`, order, code); err != nil {
			return nil, err
		}
		order += 10
	}

	// Ensure any codes not included in the payload stay ordered after the provided list
	rows, err := tx.Query(`SELECT code FROM interface_type_dict ORDER BY sort_order ASC, code ASC`)
	if err != nil {
		return nil, err
	}
	var remaining []string
	for rows.Next() {
		var code string
		if rows.Scan(&code) == nil && !seen[code] {
			remaining = append(remaining, code)
		}
	}
	rows.Close()
	for _, code := range remaining {
		if _, err := tx.Exec(`UPDATE interface_type_dict SET sort_order = ? WHERE code = ?`, order, code); err != nil {
			return nil, err
		}
		order += 10
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("device_center", "Reordered %d interface types", len(seen))
	return s.ListInterfaceTypes()
}

// ListTemplates queries all device templates (builtin + custom) in global.db.
func (s *DeviceCenterService) ListTemplates(category, formFactor, keyword string) ([]model.DeviceTemplate, error) {
	query := `
		SELECT id, vendor, category, form_factor, model, display_name, u_height, icon_type,
		       port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at
		FROM device_templates
		WHERE 1=1
	`
	var args []any
	if category != "" {
		query += ` AND category = ?`
		args = append(args, category)
	}
	if formFactor != "" {
		query += ` AND form_factor = ?`
		args = append(args, formFactor)
	}
	if strings.TrimSpace(keyword) != "" {
		kw := "%" + strings.TrimSpace(keyword) + "%"
		query += ` AND (model LIKE ? OR display_name LIKE ? OR vendor LIKE ?)`
		args = append(args, kw, kw, kw)
	}
	query += ` ORDER BY is_builtin DESC, category ASC, model ASC`

	rows, err := s.globalDB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []model.DeviceTemplate
	for rows.Next() {
		t, err := scanDeviceTemplate(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}

// GetTemplate retrieves a single device template by ID.
func (s *DeviceCenterService) GetTemplate(id string) (*model.DeviceTemplate, error) {
	row := s.globalDB.QueryRow(`
		SELECT id, vendor, category, form_factor, model, display_name, u_height, icon_type,
		       port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at
		FROM device_templates WHERE id = ?
	`, id)
	t, err := scanDeviceTemplateRow(row)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("设备模板不存在: %s", id)
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// FindTemplateByModel finds a device template by exact model name (case-insensitive).
func (s *DeviceCenterService) FindTemplateByModel(modelName string) (*model.DeviceTemplate, error) {
	row := s.globalDB.QueryRow(`
		SELECT id, vendor, category, form_factor, model, display_name, u_height, icon_type,
		       port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at
		FROM device_templates WHERE LOWER(TRIM(model)) = LOWER(TRIM(?))
		ORDER BY is_builtin ASC LIMIT 1
	`, modelName)
	t, err := scanDeviceTemplateRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// CreateTemplate validates and saves a new custom device template into global.db so all projects can use it.
func (s *DeviceCenterService) CreateTemplate(req *model.DeviceTemplate) (*model.DeviceTemplate, error) {
	if err := s.normalizeAndValidateTemplate(req, false); err != nil {
		return nil, err
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	req.ID = "custom_dev_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	req.IsBuiltin = false
	req.CreatedAt = now
	req.UpdatedAt = now

	pgJSON, _ := json.Marshal(req.PortGroups)
	csJSON, _ := json.Marshal(req.ChassisSlots)

	_, err := s.globalDB.Exec(`
		INSERT INTO device_templates (
			id, vendor, category, form_factor, model, display_name, u_height, icon_type,
			port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
	`, req.ID, req.Vendor, req.Category, req.FormFactor, req.Model, req.DisplayName,
		req.UHeight, req.IconType, string(pgJSON), string(csJSON), req.Remark, now, now)
	if err != nil {
		return nil, fmt.Errorf("创建设备模板失败: %w", err)
	}

	req.TotalPorts = countPortGroups(req.PortGroups)
	logger.Info("device_center", "Created custom device template id=%s model=%s ports=%d", req.ID, req.Model, req.TotalPorts)
	return req, nil
}

// UpdateTemplate updates an existing user-created custom template in global.db.
func (s *DeviceCenterService) UpdateTemplate(id string, req *model.DeviceTemplate) (*model.DeviceTemplate, error) {
	existing, err := s.GetTemplate(id)
	if err != nil {
		return nil, err
	}
	if existing.IsBuiltin {
		return nil, fmt.Errorf("系统预置样板不可直接修改，请点击“克隆并新建”生成自定义设备型号")
	}

	if err := s.normalizeAndValidateTemplate(req, false); err != nil {
		return nil, err
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	pgJSON, _ := json.Marshal(req.PortGroups)
	csJSON, _ := json.Marshal(req.ChassisSlots)

	_, err = s.globalDB.Exec(`
		UPDATE device_templates SET
			vendor=?, category=?, form_factor=?, model=?, display_name=?, u_height=?,
			icon_type=?, port_groups_json=?, chassis_slots_json=?, remark=?, updated_at=?
		WHERE id=? AND is_builtin=0
	`, req.Vendor, req.Category, req.FormFactor, req.Model, req.DisplayName,
		req.UHeight, req.IconType, string(pgJSON), string(csJSON), req.Remark, now, id)
	if err != nil {
		return nil, fmt.Errorf("更新设备模板失败: %w", err)
	}

	logger.Info("device_center", "Updated custom device template id=%s model=%s", id, req.Model)
	return s.GetTemplate(id)
}

// CloneTemplate duplicates any builtin or custom template as a new user-editable custom template.
func (s *DeviceCenterService) CloneTemplate(sourceID, newModel string) (*model.DeviceTemplate, error) {
	src, err := s.GetTemplate(sourceID)
	if err != nil {
		return nil, err
	}
	cloned := *src
	cloned.ID = ""
	cloned.IsBuiltin = false
	newModel = strings.TrimSpace(newModel)
	if newModel == "" {
		newModel = src.Model + "-Custom"
	}
	cloned.Model = newModel
	return s.CreateTemplate(&cloned)
}

// DeleteTemplate deletes a custom template from global.db (existing project instances keep their snapshots safely).
func (s *DeviceCenterService) DeleteTemplate(id string) error {
	existing, err := s.GetTemplate(id)
	if err != nil {
		return err
	}
	if existing.IsBuiltin {
		return fmt.Errorf("系统预置样板受保护不可删除")
	}
	_, err = s.globalDB.Exec(`DELETE FROM device_templates WHERE id = ? AND is_builtin = 0`, id)
	if err == nil {
		logger.Info("device_center", "Deleted custom device template id=%s model=%s", id, existing.Model)
	}
	return err
}

// ListLinecards returns all modular linecard templates (builtin + custom).
func (s *DeviceCenterService) ListLinecards() ([]model.LinecardTemplate, error) {
	rows, err := s.globalDB.Query(`
		SELECT id, vendor, card_model, card_desc, port_groups_json, is_builtin, created_at
		FROM linecard_templates
		ORDER BY is_builtin DESC, card_model ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cards []model.LinecardTemplate
	for rows.Next() {
		var c model.LinecardTemplate
		var pgJSON string
		var isBuiltin int
		if err := rows.Scan(&c.ID, &c.Vendor, &c.CardModel, &c.CardDesc, &pgJSON, &isBuiltin, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.IsBuiltin = isBuiltin == 1
		_ = json.Unmarshal([]byte(pgJSON), &c.PortGroups)
		c.TotalPorts = countPortGroups(c.PortGroups)
		cards = append(cards, c)
	}
	return cards, rows.Err()
}

// GetLinecard retrieves a single linecard template by ID.
func (s *DeviceCenterService) GetLinecard(id string) (*model.LinecardTemplate, error) {
	var c model.LinecardTemplate
	var pgJSON string
	var isBuiltin int
	err := s.globalDB.QueryRow(`
		SELECT id, vendor, card_model, card_desc, port_groups_json, is_builtin, created_at
		FROM linecard_templates WHERE id = ?
	`, id).Scan(&c.ID, &c.Vendor, &c.CardModel, &c.CardDesc, &pgJSON, &isBuiltin, &c.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("板卡模板不存在: %s", id)
	}
	if err != nil {
		return nil, err
	}
	c.IsBuiltin = isBuiltin == 1
	_ = json.Unmarshal([]byte(pgJSON), &c.PortGroups)
	c.TotalPorts = countPortGroups(c.PortGroups)
	return &c, nil
}

// CreateLinecard saves a custom linecard template into global.db.
func (s *DeviceCenterService) CreateLinecard(req *model.LinecardTemplate) (*model.LinecardTemplate, error) {
	req.CardModel = strings.TrimSpace(req.CardModel)
	if req.CardModel == "" {
		return nil, fmt.Errorf("板卡型号/名称不能为空")
	}
	if strings.TrimSpace(req.Vendor) == "" {
		req.Vendor = "Custom"
	}
	if len(req.PortGroups) == 0 {
		return nil, fmt.Errorf("板卡至少需要配置一个接口组")
	}
	specMap, err := s.GetInterfaceTypeMap()
	if err != nil {
		return nil, err
	}
	if err := enrichAndValidatePortGroups(req.PortGroups, specMap, "1"); err != nil {
		return nil, err
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	req.ID = "custom_card_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	req.IsBuiltin = false
	req.CreatedAt = now
	req.TotalPorts = countPortGroups(req.PortGroups)
	pgJSON, _ := json.Marshal(req.PortGroups)

	_, err = s.globalDB.Exec(`
		INSERT INTO linecard_templates (id, vendor, card_model, card_desc, port_groups_json, is_builtin, created_at)
		VALUES (?, ?, ?, ?, ?, 0, ?)
	`, req.ID, req.Vendor, req.CardModel, req.CardDesc, string(pgJSON), now)
	if err != nil {
		return nil, fmt.Errorf("创建板卡模板失败: %w", err)
	}
	logger.Info("device_center", "Created custom linecard template id=%s model=%s", req.ID, req.CardModel)
	return req, nil
}

// DeleteLinecard removes a custom linecard template from global.db.
func (s *DeviceCenterService) DeleteLinecard(id string) error {
	c, err := s.GetLinecard(id)
	if err != nil {
		return err
	}
	if c.IsBuiltin {
		return fmt.Errorf("系统预置板卡样板不可删除")
	}
	_, err = s.globalDB.Exec(`DELETE FROM linecard_templates WHERE id = ? AND is_builtin = 0`, id)
	return err
}

// --- B1: Optical Module & Fiber Type Characteristic Dictionaries ---

// ListOpticModules returns all optical/copper module characteristic entries.
func (s *DeviceCenterService) ListOpticModules() ([]model.OpticModuleDict, error) {
	rows, err := s.globalDB.Query(`
		SELECT model, rate, connector, fiber_mode, fiber_cores, optical_interface,
		       nominal_distance, interop_group, pair_group, is_builtin, remark
		FROM optic_module_dict
		ORDER BY is_builtin DESC, rate ASC, model ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []model.OpticModuleDict{}
	for rows.Next() {
		var m model.OpticModuleDict
		var isBuiltin int
		if err := rows.Scan(
			&m.Model, &m.Rate, &m.Connector, &m.FiberMode, &m.FiberCores,
			&m.OpticalInterface, &m.NominalDistance, &m.InteropGroup, &m.PairGroup, &isBuiltin, &m.Remark,
		); err != nil {
			return nil, err
		}
		m.IsBuiltin = isBuiltin == 1
		list = append(list, m)
	}
	return list, rows.Err()
}

// SaveOpticModule upserts a custom optical module characteristic entry.
func (s *DeviceCenterService) SaveOpticModule(req *model.OpticModuleDict) (*model.OpticModuleDict, error) {
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		return nil, fmt.Errorf("光模块型号不能为空")
	}
	req.Rate = strings.TrimSpace(req.Rate)
	if req.Rate == "" {
		req.Rate = "10G"
	}
	req.Connector = strings.TrimSpace(req.Connector)
	if req.Connector == "" {
		req.Connector = "SFP+"
	}
	req.FiberMode = strings.TrimSpace(req.FiberMode)
	if req.FiberMode == "" {
		req.FiberMode = "SM"
	}
	if req.FiberCores < 0 {
		req.FiberCores = 2
	}
	req.OpticalInterface = strings.TrimSpace(req.OpticalInterface)
	if req.OpticalInterface == "" {
		req.OpticalInterface = "LC"
	}
	req.InteropGroup = strings.TrimSpace(req.InteropGroup)
	if req.InteropGroup == "" {
		req.InteropGroup = req.Rate + "-" + req.FiberMode
	}

	var existingBuiltin int
	err := s.globalDB.QueryRow(`SELECT is_builtin FROM optic_module_dict WHERE model = ?`, req.Model).Scan(&existingBuiltin)
	if err == nil && existingBuiltin == 1 {
		return nil, fmt.Errorf("系统预置光模块特性不可修改")
	}

	_, err = s.globalDB.Exec(`
		INSERT INTO optic_module_dict (
			model, rate, connector, fiber_mode, fiber_cores, optical_interface,
			nominal_distance, interop_group, pair_group, is_builtin, remark
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)
		ON CONFLICT(model) DO UPDATE SET
			rate=excluded.rate,
			connector=excluded.connector,
			fiber_mode=excluded.fiber_mode,
			fiber_cores=excluded.fiber_cores,
			optical_interface=excluded.optical_interface,
			nominal_distance=excluded.nominal_distance,
			interop_group=excluded.interop_group,
			pair_group=excluded.pair_group,
			remark=excluded.remark
	`, req.Model, req.Rate, req.Connector, req.FiberMode, req.FiberCores, req.OpticalInterface,
		strings.TrimSpace(req.NominalDistance), req.InteropGroup, strings.TrimSpace(req.PairGroup), strings.TrimSpace(req.Remark))
	if err != nil {
		return nil, err
	}
	req.IsBuiltin = false
	return req, nil
}

// DeleteOpticModule deletes a custom optical module dictionary entry.
func (s *DeviceCenterService) DeleteOpticModule(modelName string) error {
	var isBuiltin int
	err := s.globalDB.QueryRow(`SELECT is_builtin FROM optic_module_dict WHERE model = ?`, modelName).Scan(&isBuiltin)
	if err == sql.ErrNoRows {
		return fmt.Errorf("光模块条目不存在")
	}
	if err != nil {
		return err
	}
	if isBuiltin == 1 {
		return fmt.Errorf("系统预置光模块受保护不可删除")
	}
	_, err = s.globalDB.Exec(`DELETE FROM optic_module_dict WHERE model = ? AND is_builtin = 0`, modelName)
	return err
}

// ListFiberTypes returns all fiber/cable characteristic entries.
func (s *DeviceCenterService) ListFiberTypes() ([]model.FiberTypeDict, error) {
	rows, err := s.globalDB.Query(`
		SELECT name, fiber_mode, fiber_cores, optical_interface, is_builtin, remark
		FROM fiber_type_dict
		ORDER BY is_builtin DESC, fiber_mode ASC, name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []model.FiberTypeDict{}
	for rows.Next() {
		var ft model.FiberTypeDict
		var isBuiltin int
		if err := rows.Scan(&ft.Name, &ft.FiberMode, &ft.FiberCores, &ft.OpticalInterface, &isBuiltin, &ft.Remark); err != nil {
			return nil, err
		}
		ft.IsBuiltin = isBuiltin == 1
		list = append(list, ft)
	}
	return list, rows.Err()
}

// SaveFiberType upserts a custom fiber/cable characteristic entry.
func (s *DeviceCenterService) SaveFiberType(req *model.FiberTypeDict) (*model.FiberTypeDict, error) {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return nil, fmt.Errorf("光纤/线缆名称不能为空")
	}
	req.FiberMode = strings.TrimSpace(req.FiberMode)
	if req.FiberMode == "" {
		req.FiberMode = "SM"
	}
	req.OpticalInterface = strings.TrimSpace(req.OpticalInterface)
	if req.OpticalInterface == "" {
		req.OpticalInterface = "LC"
	}
	var existingBuiltin int
	err := s.globalDB.QueryRow(`SELECT is_builtin FROM fiber_type_dict WHERE name = ?`, req.Name).Scan(&existingBuiltin)
	if err == nil && existingBuiltin == 1 {
		return nil, fmt.Errorf("系统预置光纤/线缆类型不可修改")
	}

	_, err = s.globalDB.Exec(`
		INSERT INTO fiber_type_dict (name, fiber_mode, fiber_cores, optical_interface, is_builtin, remark)
		VALUES (?, ?, ?, ?, 0, ?)
		ON CONFLICT(name) DO UPDATE SET
			fiber_mode=excluded.fiber_mode,
			fiber_cores=excluded.fiber_cores,
			optical_interface=excluded.optical_interface,
			remark=excluded.remark
	`, req.Name, req.FiberMode, req.FiberCores, req.OpticalInterface, strings.TrimSpace(req.Remark))
	if err != nil {
		return nil, err
	}
	req.IsBuiltin = false
	return req, nil
}

// DeleteFiberType deletes a custom fiber/cable dictionary entry.
func (s *DeviceCenterService) DeleteFiberType(name string) error {
	var isBuiltin int
	err := s.globalDB.QueryRow(`SELECT is_builtin FROM fiber_type_dict WHERE name = ?`, name).Scan(&isBuiltin)
	if err == sql.ErrNoRows {
		return fmt.Errorf("光纤/线缆条目不存在")
	}
	if err != nil {
		return err
	}
	if isBuiltin == 1 {
		return fmt.Errorf("系统预置光纤/线缆类型不可删除")
	}
	_, err = s.globalDB.Exec(`DELETE FROM fiber_type_dict WHERE name = ? AND is_builtin = 0`, name)
	return err
}

// GetMediaDicts loads lookup maps for optical modules and fiber/cable types.
func (s *DeviceCenterService) GetMediaDicts() (map[string]model.OpticModuleDict, map[string]model.FiberTypeDict, error) {
	optics, err := s.ListOpticModules()
	if err != nil {
		return nil, nil, err
	}
	fibers, err := s.ListFiberTypes()
	if err != nil {
		return nil, nil, err
	}
	om := make(map[string]model.OpticModuleDict, len(optics))
	for _, o := range optics {
		om[o.Model] = o
	}
	fm := make(map[string]model.FiberTypeDict, len(fibers))
	for _, f := range fibers {
		fm[f.Name] = f
	}
	return om, fm, nil
}

func (s *DeviceCenterService) normalizeAndValidateTemplate(req *model.DeviceTemplate, isLinecard bool) error {
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		return fmt.Errorf("设备型号名称不能为空")
	}
	if strings.TrimSpace(req.Vendor) == "" {
		req.Vendor = "Custom"
	}
	if strings.TrimSpace(req.Category) == "" {
		req.Category = "Switch"
	}
	if req.FormFactor != "chassis" {
		req.FormFactor = "fixed"
	}
	if req.UHeight < 1 || req.UHeight > 48 {
		return fmt.Errorf("设备占用 U 高需在 1 ~ 48U 之间")
	}
	if req.IconType == "" {
		switch {
		case req.FormFactor == "chassis":
			req.IconType = "switch_chassis"
		case req.Category == "Firewall":
			req.IconType = "firewall"
		case req.Category == "Router":
			req.IconType = "router"
		case req.Category == "Server":
			req.IconType = "server"
		default:
			req.IconType = "switch_fixed"
		}
	}

	specMap, err := s.GetInterfaceTypeMap()
	if err != nil {
		return err
	}

	if req.FormFactor == "fixed" && len(req.PortGroups) == 0 && !isLinecard {
		return fmt.Errorf("固定接口设备至少需要配置 1 个接口组")
	}
	if req.FormFactor == "chassis" {
		if len(req.ChassisSlots.LPUSlots) == 0 {
			return fmt.Errorf("框式设备至少需要定义 1 个业务板槽位")
		}
	}
	if len(req.PortGroups) > 0 {
		if err := enrichAndValidatePortGroups(req.PortGroups, specMap, ""); err != nil {
			return err
		}
	}
	return nil
}

// ExpandedPortItem holds a single expanded physical interface definition.
type ExpandedPortItem struct {
	SlotNo            string
	InterfaceSpecCode string
	PortName          string
	PortIndex         int
	Connector         string
	PortRate          string
	SupportedRates    []string
	PortRole          string
}

var leadingSlotPattern = regexp.MustCompile(`^([A-Za-z-]+)\d+(/0/.*)$`)

// ExpandPortGroups expands batch PortGroupDefs into concrete physical ports, ensuring no duplicate names.
func ExpandPortGroups(groups []model.PortGroupDef, slotNo string) ([]ExpandedPortItem, error) {
	var out []ExpandedPortItem
	seen := make(map[string]struct{})
	seq := 1

	for _, g := range groups {
		if g.Count <= 0 {
			continue
		}
		if g.Count > 512 {
			return nil, fmt.Errorf("单组接口数量过大 (%d)，上限为 512", g.Count)
		}
		prefix := strings.TrimSpace(g.Prefix)
		if prefix == "" {
			prefix = "port"
		}
		if slotNo != "" {
			if strings.Contains(prefix, "{slot}") {
				prefix = strings.ReplaceAll(prefix, "{slot}", slotNo)
			} else if !g.NoIndex {
				if m := leadingSlotPattern.FindStringSubmatch(prefix); len(m) == 3 {
					prefix = m[1] + slotNo + m[2]
				} else {
					prefix = fmt.Sprintf("Slot%s-%s", slotNo, prefix)
				}
			}
		}

		connector := strings.TrimSpace(g.Connector)
		if connector == "" {
			connector = "SFP+"
		}
		rate := strings.TrimSpace(g.DefaultRate)
		if rate == "" {
			rate = "10G"
		}
		rates := g.SupportedRates
		if len(rates) == 0 {
			rates = []string{rate}
		}
		role := strings.TrimSpace(g.PortRole)
		if role == "" {
			role = "service"
		}

		for i := 0; i < g.Count; i++ {
			var name string
			if g.NoIndex && g.Count == 1 {
				name = prefix
			} else {
				start := g.StartIndex
				if start < 0 {
					start = 0
				}
				name = fmt.Sprintf("%s%d", prefix, start+i)
			}
			if _, dup := seen[name]; dup {
				return nil, fmt.Errorf("接口命名重复冲突: %s（请调整不同接口组的命名前缀或起始编号）", name)
			}
			seen[name] = struct{}{}
			out = append(out, ExpandedPortItem{
				SlotNo:            slotNo,
				InterfaceSpecCode: g.InterfaceSpecCode,
				PortName:          name,
				PortIndex:         seq,
				Connector:         connector,
				PortRate:          rate,
				SupportedRates:    rates,
				PortRole:          role,
			})
			seq++
		}
	}
	return out, nil
}

func enrichAndValidatePortGroups(groups []model.PortGroupDef, specMap map[string]model.InterfaceTypeDict, previewSlot string) error {
	for i := range groups {
		g := &groups[i]
		if sp, ok := specMap[g.InterfaceSpecCode]; ok {
			if g.Connector == "" {
				g.Connector = sp.Connector
			}
			if g.DefaultRate == "" {
				g.DefaultRate = sp.DefaultRate
			}
			if len(g.SupportedRates) == 0 {
				g.SupportedRates = sp.SupportedRates
			}
			if g.PortRole == "" {
				g.PortRole = sp.PortRole
			}
			if strings.TrimSpace(g.Prefix) == "" {
				g.Prefix = sp.DefaultPrefix
			}
			if strings.TrimSpace(g.GroupName) == "" {
				g.GroupName = sp.Name
			}
		}
		if g.Count <= 0 {
			return fmt.Errorf("接口组 [%s] 的端口数量必须大于 0", g.GroupName)
		}
		if g.Count == 1 && (g.Prefix == "ETH" || g.Prefix == "Console" || g.Prefix == "MEth0/0/0") {
			g.NoIndex = true
		}
	}
	_, err := ExpandPortGroups(groups, previewSlot)
	return err
}

func countPortGroups(groups []model.PortGroupDef) int {
	total := 0
	for _, g := range groups {
		if g.Count > 0 {
			total += g.Count
		}
	}
	return total
}

func scanDeviceTemplate(rows *sql.Rows) (model.DeviceTemplate, error) {
	var t model.DeviceTemplate
	var pgJSON, csJSON string
	var isBuiltin int
	err := rows.Scan(
		&t.ID, &t.Vendor, &t.Category, &t.FormFactor, &t.Model, &t.DisplayName,
		&t.UHeight, &t.IconType, &pgJSON, &csJSON, &t.Remark, &isBuiltin,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return t, err
	}
	t.IsBuiltin = isBuiltin == 1
	_ = json.Unmarshal([]byte(pgJSON), &t.PortGroups)
	_ = json.Unmarshal([]byte(csJSON), &t.ChassisSlots)
	t.TotalPorts = countPortGroups(t.PortGroups)
	return t, nil
}

func scanDeviceTemplateRow(row *sql.Row) (model.DeviceTemplate, error) {
	var t model.DeviceTemplate
	var pgJSON, csJSON string
	var isBuiltin int
	err := row.Scan(
		&t.ID, &t.Vendor, &t.Category, &t.FormFactor, &t.Model, &t.DisplayName,
		&t.UHeight, &t.IconType, &pgJSON, &csJSON, &t.Remark, &isBuiltin,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return t, err
	}
	t.IsBuiltin = isBuiltin == 1
	_ = json.Unmarshal([]byte(pgJSON), &t.PortGroups)
	_ = json.Unmarshal([]byte(csJSON), &t.ChassisSlots)
	t.TotalPorts = countPortGroups(t.PortGroups)
	return t, nil
}
