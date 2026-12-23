package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"lingtopo/internal/config"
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
		if err := decodeCatalogArray(ratesJSON, &item.SupportedRates, false); err != nil {
			return nil, fmt.Errorf("接口规格 [%s] 速率数据损坏: %w", item.Code, err)
		}
		if err := decodeCatalogArray(partsJSON, &item.AllowedParts, false); err != nil {
			return nil, fmt.Errorf("接口规格 [%s] 部件数据损坏: %w", item.Code, err)
		}
		if err := model.ValidateInterfaceTypeSpec(item); err != nil {
			return nil, fmt.Errorf("接口规格 [%s] 能力数据损坏: %w", item.Code, err)
		}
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
		if err := rows.Scan(&code); err != nil {
			rows.Close()
			return nil, err
		}
		if !seen[code] {
			remaining = append(remaining, code)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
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

// ListBuiltinTemplateIDs returns all builtin device template IDs from global.db.
func (s *DeviceCenterService) ListBuiltinTemplateIDs() ([]string, error) {
	rows, err := s.globalDB.Query(`SELECT id FROM device_templates WHERE is_builtin = 1 ORDER BY category ASC, model ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ListBuiltinOpticModels returns all builtin optic module model names from global.db.
func (s *DeviceCenterService) ListBuiltinOpticModels() ([]string, error) {
	rows, err := s.globalDB.Query(`SELECT model FROM optic_module_dict WHERE is_builtin = 1 ORDER BY model ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	models := []string{}
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, rows.Err()
}

// ListTemplates queries all device templates (builtin + custom) in global.db.
func (s *DeviceCenterService) ListTemplates(category, formFactor, keyword string) ([]model.DeviceTemplate, error) {
	query := `
		SELECT id, vendor, category, form_factor, model, display_name, u_height, power_w, weight_kg, icon_type,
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
		kw := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(keyword)) + "%"
		query += ` AND (model LIKE ? ESCAPE '\' OR display_name LIKE ? ESCAPE '\' OR vendor LIKE ? ESCAPE '\')`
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
		SELECT id, vendor, category, form_factor, model, display_name, u_height, power_w, weight_kg, icon_type,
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
	if err := s.validateStoredTemplateCapabilities(&t); err != nil {
		return nil, fmt.Errorf("设备模板 [%s] 能力数据无效: %w", t.ID, err)
	}
	return &t, nil
}

// FindTemplateByModel finds a device template by exact model name (case-insensitive).
func (s *DeviceCenterService) FindTemplateByModel(modelName string) (*model.DeviceTemplate, error) {
	row := s.globalDB.QueryRow(`
		SELECT id, vendor, category, form_factor, model, display_name, u_height, power_w, weight_kg, icon_type,
		       port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at
		FROM device_templates WHERE lingtopo_normalize_name(model) = lingtopo_normalize_name(?)
		ORDER BY is_builtin DESC, id ASC LIMIT 1
	`, modelName)
	t, err := scanDeviceTemplateRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.validateStoredTemplateCapabilities(&t); err != nil {
		return nil, fmt.Errorf("设备模板 [%s] 能力数据无效: %w", t.ID, err)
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
			id, vendor, category, form_factor, model, display_name, u_height, power_w, weight_kg, icon_type,
			port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
	`, req.ID, req.Vendor, req.Category, req.FormFactor, req.Model, req.DisplayName,
		req.UHeight, req.PowerW, req.WeightKg, req.IconType, string(pgJSON), string(csJSON), req.Remark, now, now)
	if err != nil {
		return nil, fmt.Errorf("创建设备模板失败: %w", err)
	}

	req.TotalPorts = countPortGroups(req.PortGroups)
	logger.Info("device_center", "Created custom device template id=%s model=%s ports=%d", req.ID, req.Model, req.TotalPorts)
	return req, nil
}

// UpdateTemplate updates an existing user-created custom template in global.db.
func (s *DeviceCenterService) UpdateTemplate(id string, req *model.DeviceTemplate) (*model.DeviceTemplate, error) {
	existing, err := s.getTemplateMetadata(id)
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
			vendor=?, category=?, form_factor=?, model=?, display_name=?, u_height=?, power_w=?, weight_kg=?,
			icon_type=?, port_groups_json=?, chassis_slots_json=?, remark=?, updated_at=?
		WHERE id=? AND is_builtin=0
	`, req.Vendor, req.Category, req.FormFactor, req.Model, req.DisplayName,
		req.UHeight, req.PowerW, req.WeightKg, req.IconType, string(pgJSON), string(csJSON), req.Remark, now, id)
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
	existing, err := s.getTemplateMetadata(id)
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

// Metadata reads deliberately avoid decoding potentially damaged custom JSON.
func (s *DeviceCenterService) getTemplateMetadata(id string) (*model.DeviceTemplate, error) {
	var t model.DeviceTemplate
	var isBuiltin int
	err := s.globalDB.QueryRow(`SELECT id, is_builtin, model FROM device_templates WHERE id = ?`, id).Scan(&t.ID, &isBuiltin, &t.Model)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("设备模板不存在: %s", id)
	}
	if err != nil {
		return nil, err
	}
	t.IsBuiltin = isBuiltin == 1
	return &t, nil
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
		if err := decodeStoredPortGroups(pgJSON, &c.PortGroups, false); err != nil {
			return nil, fmt.Errorf("板卡 [%s] 端口组数据损坏: %w", c.ID, err)
		}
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
	if err := decodeStoredPortGroups(pgJSON, &c.PortGroups, false); err != nil {
		return nil, fmt.Errorf("板卡 [%s] 端口组数据损坏: %w", c.ID, err)
	}
	specs, err := s.GetInterfaceTypeMap()
	if err != nil {
		return nil, err
	}
	if err := enrichAndValidatePortGroups(c.PortGroups, specs, "1"); err != nil {
		return nil, fmt.Errorf("板卡 [%s] 能力数据无效: %w", c.ID, err)
	}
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
	var c model.LinecardTemplate
	var isBuiltin int
	err := s.globalDB.QueryRow(`SELECT id, is_builtin, card_model FROM linecard_templates WHERE id = ?`, id).Scan(&c.ID, &isBuiltin, &c.CardModel)
	if err == sql.ErrNoRows {
		return fmt.Errorf("板卡模板不存在: %s", id)
	}
	if err != nil {
		return err
	}
	if isBuiltin == 1 {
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

func normalizeAndValidateOpticModule(req *model.OpticModuleDict) error {
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		return fmt.Errorf("光模块型号不能为空")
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
		return fmt.Errorf("光模块纤芯数不能为负数")
	}
	req.OpticalInterface = strings.TrimSpace(req.OpticalInterface)
	if req.OpticalInterface == "" {
		req.OpticalInterface = "LC"
	}
	req.InteropGroup = strings.TrimSpace(req.InteropGroup)
	if req.InteropGroup == "" {
		req.InteropGroup = req.Rate + "-" + req.FiberMode
	}
	req.NominalDistance = strings.TrimSpace(req.NominalDistance)
	req.PairGroup = strings.TrimSpace(req.PairGroup)
	req.Remark = strings.TrimSpace(req.Remark)
	return nil
}

// SaveOpticModule upserts a custom optical module characteristic entry.
func (s *DeviceCenterService) SaveOpticModule(req *model.OpticModuleDict) (*model.OpticModuleDict, error) {
	if err := normalizeAndValidateOpticModule(req); err != nil {
		return nil, err
	}
	var existingBuiltin int
	err := s.globalDB.QueryRow(`SELECT is_builtin FROM optic_module_dict WHERE model = ?`, req.Model).Scan(&existingBuiltin)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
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
		WHERE is_builtin = 0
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

func normalizeAndValidateFiberType(req *model.FiberTypeDict) error {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return fmt.Errorf("光纤/线缆名称不能为空")
	}
	if req.FiberCores < 0 {
		return fmt.Errorf("光纤/线缆纤芯数不能为负数")
	}
	req.FiberMode = strings.TrimSpace(req.FiberMode)
	if req.FiberMode == "" {
		req.FiberMode = "SM"
	}
	req.OpticalInterface = strings.TrimSpace(req.OpticalInterface)
	if req.OpticalInterface == "" {
		req.OpticalInterface = "LC"
	}
	req.Remark = strings.TrimSpace(req.Remark)
	return nil
}

// SaveFiberType upserts a custom fiber/cable characteristic entry.
func (s *DeviceCenterService) SaveFiberType(req *model.FiberTypeDict) (*model.FiberTypeDict, error) {
	if err := normalizeAndValidateFiberType(req); err != nil {
		return nil, err
	}
	var existingBuiltin int
	err := s.globalDB.QueryRow(`SELECT is_builtin FROM fiber_type_dict WHERE name = ?`, req.Name).Scan(&existingBuiltin)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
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
		WHERE is_builtin = 0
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
	if err := validateTemplatePhysicalValues(req); err != nil {
		return err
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
		case req.Category == "Accessory":
			req.IconType = "accessory"
		default:
			req.IconType = "switch_fixed"
		}
	}

	specMap, err := s.GetInterfaceTypeMap()
	if err != nil {
		return err
	}

	if req.FormFactor == "fixed" && len(req.PortGroups) == 0 && !isLinecard && req.Category != "Accessory" {
		return fmt.Errorf("固定接口设备至少需要配置 1 个接口组")
	}
	if req.FormFactor == "chassis" {
		if len(req.ChassisSlots.LPUSlots) == 0 {
			return fmt.Errorf("框式设备至少需要定义 1 个业务板槽位")
		}
	}
	if err := validateChassisSlots(req.ChassisSlots, req.FormFactor == "chassis"); err != nil {
		return err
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

var leadingSlotPattern = regexp.MustCompile(`^([A-Za-z0-9.-]*[A-Za-z-])\d+(/0/.*)$`)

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
			} else if g.NoIndex {
				prefix = fmt.Sprintf("Slot%s-%s", slotNo, prefix)
			} else {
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
		if err := model.NormalizePortGroupSpec(g, specMap); err != nil {
			return err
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

// Validate historical snapshots when consumed; normalization only affects the detached in-memory copy.
func (s *DeviceCenterService) validateStoredTemplateCapabilities(t *model.DeviceTemplate) error {
	if len(t.PortGroups) == 0 && t.FormFactor != "chassis" && t.Category != "Accessory" {
		return fmt.Errorf("固定接口设备端口组不能为空")
	}
	if err := validateChassisSlots(t.ChassisSlots, t.FormFactor == "chassis"); err != nil {
		return err
	}
	specs, err := s.GetInterfaceTypeMap()
	if err != nil {
		return err
	}
	return enrichAndValidatePortGroups(t.PortGroups, specs, "")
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

// Empty groups are valid only for chassis and accessories; JSON null must not erase fixed-device ports.
func decodeCatalogArray(raw string, dest any, allowNull bool) error {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "[") && !(allowNull && trimmed == "null") {
		return fmt.Errorf("需要 JSON 数组")
	}
	return json.Unmarshal([]byte(trimmed), dest)
}

func decodeStoredPortGroups(raw string, groups *[]model.PortGroupDef, allowEmpty bool) error {
	if err := decodeCatalogArray(raw, groups, allowEmpty); err != nil {
		return err
	}
	if !allowEmpty && len(*groups) == 0 {
		return fmt.Errorf("端口组不能为空")
	}
	var rawGroups []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &rawGroups); err != nil {
		return err
	}
	for _, group := range rawGroups {
		if rates, exists := group["supported_rates"]; exists {
			decoded, err := model.DecodeSupportedRatesJSON(string(rates))
			if err != nil {
				return err
			}
			if len(decoded) == 0 {
				return fmt.Errorf("已存接口组显式支持速率为空，不能自动扩展字典能力")
			}
		}
	}
	for _, group := range *groups {
		if strings.TrimSpace(group.InterfaceSpecCode) == "" || group.Count <= 0 || group.Count > 512 {
			return fmt.Errorf("接口规格或端口数量无效")
		}
	}
	return nil
}

func decodeStoredChassisSlots(raw string, slots *model.ChassisSlotsSpec, required bool) error {
	if !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		return fmt.Errorf("需要 JSON 槽位对象")
	}
	if err := json.Unmarshal([]byte(raw), slots); err != nil {
		return err
	}
	return validateChassisSlots(*slots, required)
}

func validateChassisSlots(slots model.ChassisSlotsSpec, required bool) error {
	if required && len(slots.LPUSlots) == 0 {
		return fmt.Errorf("框式设备缺少业务板槽位")
	}
	seen := make(map[string]bool)
	for _, slot := range append(append([]string(nil), slots.LPUSlots...), slots.MPUSlots...) {
		key := strings.ToLower(strings.TrimSpace(slot))
		if key == "" || seen[key] {
			return fmt.Errorf("包含空白或重复槽位 %q", slot)
		}
		seen[key] = true
	}
	return nil
}

func scanDeviceTemplate(rows *sql.Rows) (model.DeviceTemplate, error) {
	var t model.DeviceTemplate
	var pgJSON, csJSON string
	var isBuiltin int
	err := rows.Scan(
		&t.ID, &t.Vendor, &t.Category, &t.FormFactor, &t.Model, &t.DisplayName,
		&t.UHeight, &t.PowerW, &t.WeightKg, &t.IconType, &pgJSON, &csJSON, &t.Remark, &isBuiltin,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return t, err
	}
	t.IsBuiltin = isBuiltin == 1
	if err := decodeStoredPortGroups(pgJSON, &t.PortGroups, t.FormFactor == "chassis" || t.Category == "Accessory"); err != nil {
		return t, fmt.Errorf("设备模板 [%s] 端口组数据损坏: %w", t.ID, err)
	}
	if err := decodeStoredChassisSlots(csJSON, &t.ChassisSlots, t.FormFactor == "chassis"); err != nil {
		return t, fmt.Errorf("设备模板 [%s] 槽位数据损坏: %w", t.ID, err)
	}
	t.TotalPorts = countPortGroups(t.PortGroups)
	return t, nil
}

func scanDeviceTemplateRow(row *sql.Row) (model.DeviceTemplate, error) {
	var t model.DeviceTemplate
	var pgJSON, csJSON string
	var isBuiltin int
	err := row.Scan(
		&t.ID, &t.Vendor, &t.Category, &t.FormFactor, &t.Model, &t.DisplayName,
		&t.UHeight, &t.PowerW, &t.WeightKg, &t.IconType, &pgJSON, &csJSON, &t.Remark, &isBuiltin,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return t, err
	}
	t.IsBuiltin = isBuiltin == 1
	if err := decodeStoredPortGroups(pgJSON, &t.PortGroups, t.FormFactor == "chassis" || t.Category == "Accessory"); err != nil {
		return t, fmt.Errorf("设备模板 [%s] 端口组数据损坏: %w", t.ID, err)
	}
	if err := decodeStoredChassisSlots(csJSON, &t.ChassisSlots, t.FormFactor == "chassis"); err != nil {
		return t, fmt.Errorf("设备模板 [%s] 槽位数据损坏: %w", t.ID, err)
	}
	t.TotalPorts = countPortGroups(t.PortGroups)
	return t, nil
}

// --- B7: Multi-Vendor Port Alias Dictionary CRUD ---

// ListPortAliases returns all configured multi-vendor interface aliases ordered by builtin status, vendor, and alias.
func (s *DeviceCenterService) ListPortAliases() ([]model.PortAliasDict, error) {
	rows, err := s.globalDB.Query(`
		SELECT alias, canonical, vendor, is_builtin, remark
		FROM port_alias_dict
		ORDER BY is_builtin DESC, LENGTH(alias) DESC, vendor ASC, alias ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []model.PortAliasDict{}
	for rows.Next() {
		var it model.PortAliasDict
		var isBuiltin int
		if err := rows.Scan(&it.Alias, &it.Canonical, &it.Vendor, &isBuiltin, &it.Remark); err != nil {
			return nil, err
		}
		it.IsBuiltin = isBuiltin == 1
		list = append(list, it)
	}
	return list, rows.Err()
}

// SavePortAlias creates or updates a custom interface alias entry (builtin entries are protected).
func (s *DeviceCenterService) SavePortAlias(req *model.PortAliasDict) (*model.PortAliasDict, error) {
	req.Alias = strings.TrimSpace(req.Alias)
	req.Canonical = strings.TrimSpace(req.Canonical)
	req.Vendor = strings.TrimSpace(req.Vendor)
	if req.Alias == "" || req.Canonical == "" {
		return nil, fmt.Errorf("别名前缀和标准规范前缀均不能为空")
	}
	if strings.ContainsAny(req.Alias, " \t\r\n/") || strings.ContainsAny(req.Canonical, " \t\r\n") {
		return nil, fmt.Errorf("别名前缀与规范前缀不能包含空格或斜杠")
	}
	if req.Vendor == "" {
		req.Vendor = "Custom"
	}

	var existingBuiltin int
	var existingAlias string
	err := s.globalDB.QueryRow(`SELECT alias, is_builtin FROM port_alias_dict WHERE lingtopo_normalize_name(alias) = lingtopo_normalize_name(?) ORDER BY is_builtin DESC, alias ASC LIMIT 1`, req.Alias).Scan(&existingAlias, &existingBuiltin)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	if err == nil && existingBuiltin == 1 {
		return nil, fmt.Errorf("系统预置接口别名 [%s] 不可直接修改", req.Alias)
	}

	if err == nil {
		req.Alias = existingAlias
	}
	_, err = s.globalDB.Exec(`
		INSERT INTO port_alias_dict (alias, canonical, vendor, is_builtin, remark)
		VALUES (?, ?, ?, 0, ?)
		ON CONFLICT(alias) DO UPDATE SET
			canonical=excluded.canonical,
			vendor=excluded.vendor,
			remark=excluded.remark
	`, req.Alias, req.Canonical, req.Vendor, strings.TrimSpace(req.Remark))
	if err != nil {
		return nil, err
	}
	req.IsBuiltin = false
	return req, nil
}

// DeletePortAlias deletes a custom port alias entry (builtin entries cannot be deleted).
func (s *DeviceCenterService) DeletePortAlias(alias string) error {
	clean := strings.TrimSpace(alias)
	if clean == "" {
		return fmt.Errorf("接口别名不能为空")
	}
	var isBuiltin int
	err := s.globalDB.QueryRow(`SELECT is_builtin FROM port_alias_dict WHERE alias = ?`, clean).Scan(&isBuiltin)
	if err == sql.ErrNoRows {
		return fmt.Errorf("接口别名 [%s] 不存在", clean)
	}
	if err != nil {
		return err
	}
	if isBuiltin == 1 {
		return fmt.Errorf("系统预置接口别名 [%s] 不可删除", clean)
	}
	_, err = s.globalDB.Exec(`DELETE FROM port_alias_dict WHERE alias = ? AND is_builtin = 0`, clean)
	return err
}

// --- C4: Device Center Pack Export / Import & Spec-Text Quick Port Group Builder ---

// ExportDeviceCenterPack bundles custom (or all) templates, linecards, media dicts, and port aliases as JSON.
func (s *DeviceCenterService) ExportDeviceCenterPack(includeBuiltin bool) (*model.DeviceCenterPack, error) {
	allTpls, err := s.ListTemplates("", "", "")
	if err != nil {
		return nil, err
	}
	allCards, err := s.ListLinecards()
	if err != nil {
		return nil, err
	}
	allOptics, err := s.ListOpticModules()
	if err != nil {
		return nil, err
	}
	allFibers, err := s.ListFiberTypes()
	if err != nil {
		return nil, err
	}
	allAliases, err := s.ListPortAliases()
	if err != nil {
		return nil, err
	}

	pack := &model.DeviceCenterPack{
		FormatVersion: "1.0",
		ExportedAt:    time.Now().Format("2006-01-02 15:04:05"),
		AppVersion:    config.AppVersion,
		Templates:     []model.DeviceTemplate{},
		Linecards:     []model.LinecardTemplate{},
		OpticModules:  []model.OpticModuleDict{},
		FiberTypes:    []model.FiberTypeDict{},
		PortAliases:   []model.PortAliasDict{},
	}

	for _, t := range allTpls {
		if includeBuiltin || !t.IsBuiltin {
			pack.Templates = append(pack.Templates, t)
		}
	}
	for _, c := range allCards {
		if includeBuiltin || !c.IsBuiltin {
			pack.Linecards = append(pack.Linecards, c)
		}
	}
	for _, o := range allOptics {
		if includeBuiltin || !o.IsBuiltin {
			pack.OpticModules = append(pack.OpticModules, o)
		}
	}
	for _, f := range allFibers {
		if includeBuiltin || !f.IsBuiltin {
			pack.FiberTypes = append(pack.FiberTypes, f)
		}
	}
	for _, a := range allAliases {
		if includeBuiltin || !a.IsBuiltin {
			pack.PortAliases = append(pack.PortAliases, a)
		}
	}
	return pack, nil
}

// ImportDeviceCenterPack imports a C4 JSON Device Center bundle idempotently without modifying builtin entries.
func (s *DeviceCenterService) ImportDeviceCenterPack(pack *model.DeviceCenterPack, overwrite bool) (*model.ImportDevicePackResult, error) {
	if pack == nil {
		return nil, fmt.Errorf("导入数据包不能为空")
	}
	if strings.TrimSpace(pack.FormatVersion) != "1.0" {
		return nil, fmt.Errorf("不支持的设备中心数据包版本 %q，仅支持 1.0", pack.FormatVersion)
	}

	specMap, err := s.GetInterfaceTypeMap()
	if err != nil {
		return nil, err
	}

	res := &model.ImportDevicePackResult{Warnings: []string{}}
	now := time.Now().Format("2006-01-02 15:04:05")

	tx, err := s.globalDB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 1. Templates (match by case-insensitive model)
	for _, rawTpl := range pack.Templates {
		if rawTpl.IsBuiltin {
			continue
		}
		tpl := rawTpl
		if err := normalizeAndValidateTemplateWithSpecs(&tpl, false, specMap); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("跳过设备型号 [%s]: %v", rawTpl.Model, err))
			res.SkippedCount++
			continue
		}

		var existID string
		var isBuiltin int
		qErr := tx.QueryRow(`SELECT id, is_builtin FROM device_templates WHERE lingtopo_normalize_name(model) = lingtopo_normalize_name(?) ORDER BY is_builtin DESC, id ASC LIMIT 1`, tpl.Model).Scan(&existID, &isBuiltin)
		if qErr != nil && qErr != sql.ErrNoRows {
			return nil, qErr
		}
		pgJSON, _ := json.Marshal(tpl.PortGroups)
		csJSON, _ := json.Marshal(tpl.ChassisSlots)

		switch {
		case qErr == sql.ErrNoRows:
			newID := "custom_dev_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
			if _, err := tx.Exec(`
				INSERT INTO device_templates (
					id, vendor, category, form_factor, model, display_name, u_height, power_w, weight_kg, icon_type,
					port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
			`, newID, tpl.Vendor, tpl.Category, tpl.FormFactor, tpl.Model, tpl.DisplayName,
				tpl.UHeight, tpl.PowerW, tpl.WeightKg, tpl.IconType, string(pgJSON), string(csJSON), tpl.Remark, now, now); err != nil {
				return nil, err
			}
			res.ImportedTemplates++
		case qErr == nil && isBuiltin == 0 && overwrite:
			if _, err := tx.Exec(`
				UPDATE device_templates SET
					vendor=?, category=?, form_factor=?, display_name=?, u_height=?, power_w=?, weight_kg=?,
					icon_type=?, port_groups_json=?, chassis_slots_json=?, remark=?, updated_at=?
				WHERE id=? AND is_builtin=0
			`, tpl.Vendor, tpl.Category, tpl.FormFactor, tpl.DisplayName, tpl.UHeight, tpl.PowerW, tpl.WeightKg,
				tpl.IconType, string(pgJSON), string(csJSON), tpl.Remark, now, existID); err != nil {
				return nil, err
			}
			res.ImportedTemplates++
		default:
			res.SkippedCount++
		}
	}

	// 2. Linecards (match by case-insensitive card_model)
	for _, rawCard := range pack.Linecards {
		if rawCard.IsBuiltin {
			continue
		}
		card := rawCard
		card.CardModel = strings.TrimSpace(card.CardModel)
		if card.CardModel == "" || len(card.PortGroups) == 0 {
			res.SkippedCount++
			continue
		}
		if strings.TrimSpace(card.Vendor) == "" {
			card.Vendor = "Custom"
		}
		if err := enrichAndValidatePortGroups(card.PortGroups, specMap, "1"); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("跳过板卡 [%s]: %v", card.CardModel, err))
			res.SkippedCount++
			continue
		}

		var existID string
		var isBuiltin int
		qErr := tx.QueryRow(`SELECT id, is_builtin FROM linecard_templates WHERE LOWER(TRIM(card_model)) = LOWER(TRIM(?)) ORDER BY is_builtin DESC, id ASC LIMIT 1`, card.CardModel).Scan(&existID, &isBuiltin)
		if qErr != nil && qErr != sql.ErrNoRows {
			return nil, qErr
		}
		pgJSON, _ := json.Marshal(card.PortGroups)

		switch {
		case qErr == sql.ErrNoRows:
			newID := "custom_card_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
			if _, err := tx.Exec(`
				INSERT INTO linecard_templates (id, vendor, card_model, card_desc, port_groups_json, is_builtin, created_at)
				VALUES (?, ?, ?, ?, ?, 0, ?)
			`, newID, card.Vendor, card.CardModel, card.CardDesc, string(pgJSON), now); err != nil {
				return nil, err
			}
			res.ImportedLinecards++
		case qErr == nil && isBuiltin == 0 && overwrite:
			if _, err := tx.Exec(`
				UPDATE linecard_templates SET vendor=?, card_desc=?, port_groups_json=? WHERE id=? AND is_builtin=0
			`, card.Vendor, card.CardDesc, string(pgJSON), existID); err != nil {
				return nil, err
			}
			res.ImportedLinecards++
		default:
			res.SkippedCount++
		}
	}

	// 3. Optic Modules
	for _, om := range pack.OpticModules {
		if om.IsBuiltin {
			continue
		}
		if err := normalizeAndValidateOpticModule(&om); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("跳过光模块 [%s]: %v", om.Model, err))
			res.SkippedCount++
			continue
		}
		var isBuiltin int
		qErr := tx.QueryRow(`SELECT is_builtin FROM optic_module_dict WHERE model = ?`, om.Model).Scan(&isBuiltin)
		if qErr != nil && qErr != sql.ErrNoRows {
			return nil, qErr
		}
		if qErr == nil && (isBuiltin == 1 || !overwrite) {
			res.SkippedCount++
			continue
		}
		if _, err := tx.Exec(`
			INSERT INTO optic_module_dict (
				model, rate, connector, fiber_mode, fiber_cores, optical_interface,
				nominal_distance, interop_group, pair_group, is_builtin, remark
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)
			ON CONFLICT(model) DO UPDATE SET
				rate=excluded.rate, connector=excluded.connector, fiber_mode=excluded.fiber_mode,
				fiber_cores=excluded.fiber_cores, optical_interface=excluded.optical_interface,
				nominal_distance=excluded.nominal_distance, interop_group=excluded.interop_group,
				pair_group=excluded.pair_group, remark=excluded.remark
			WHERE is_builtin = 0
		`, om.Model, om.Rate, om.Connector, om.FiberMode, om.FiberCores, om.OpticalInterface,
			om.NominalDistance, om.InteropGroup, om.PairGroup, om.Remark); err != nil {
			return nil, err
		}
		res.ImportedOptics++
	}

	// 4. Fiber Types
	for _, ft := range pack.FiberTypes {
		if ft.IsBuiltin {
			continue
		}
		if err := normalizeAndValidateFiberType(&ft); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("跳过光纤/线缆 [%s]: %v", ft.Name, err))
			res.SkippedCount++
			continue
		}
		var isBuiltin int
		qErr := tx.QueryRow(`SELECT is_builtin FROM fiber_type_dict WHERE name = ?`, ft.Name).Scan(&isBuiltin)
		if qErr != nil && qErr != sql.ErrNoRows {
			return nil, qErr
		}
		if qErr == nil && (isBuiltin == 1 || !overwrite) {
			res.SkippedCount++
			continue
		}
		if _, err := tx.Exec(`
			INSERT INTO fiber_type_dict (name, fiber_mode, fiber_cores, optical_interface, is_builtin, remark)
			VALUES (?, ?, ?, ?, 0, ?)
			ON CONFLICT(name) DO UPDATE SET
				fiber_mode=excluded.fiber_mode, fiber_cores=excluded.fiber_cores,
				optical_interface=excluded.optical_interface, remark=excluded.remark
			WHERE is_builtin = 0
		`, ft.Name, ft.FiberMode, ft.FiberCores, ft.OpticalInterface, ft.Remark); err != nil {
			return nil, err
		}
		res.ImportedFibers++
	}

	// 5. Port Aliases
	for _, pa := range pack.PortAliases {
		if pa.IsBuiltin {
			continue
		}
		pa.Alias = strings.TrimSpace(pa.Alias)
		pa.Canonical = strings.TrimSpace(pa.Canonical)
		if pa.Alias == "" || pa.Canonical == "" {
			res.SkippedCount++
			continue
		}
		if strings.ContainsAny(pa.Alias, " \t\r\n/") || strings.ContainsAny(pa.Canonical, " \t\r\n") {
			res.Warnings = append(res.Warnings, fmt.Sprintf("跳过无效接口别名 [%s]", pa.Alias))
			res.SkippedCount++
			continue
		}
		var isBuiltin int
		var existingAlias string
		qErr := tx.QueryRow(`SELECT alias, is_builtin FROM port_alias_dict WHERE lingtopo_normalize_name(alias) = lingtopo_normalize_name(?) ORDER BY is_builtin DESC, alias ASC LIMIT 1`, pa.Alias).Scan(&existingAlias, &isBuiltin)
		if qErr != nil && qErr != sql.ErrNoRows {
			return nil, qErr
		}
		if qErr == nil {
			pa.Alias = existingAlias
		}
		if qErr == nil && (isBuiltin == 1 || !overwrite) {
			res.SkippedCount++
			continue
		}
		if _, err := tx.Exec(`
			INSERT INTO port_alias_dict (alias, canonical, vendor, is_builtin, remark)
			VALUES (?, ?, ?, 0, ?)
			ON CONFLICT(alias) DO UPDATE SET
				canonical=excluded.canonical, vendor=excluded.vendor, remark=excluded.remark
		`, pa.Alias, pa.Canonical, emptyFallback(strings.TrimSpace(pa.Vendor), "Custom"), pa.Remark); err != nil {
			return nil, err
		}
		res.ImportedAliases++
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("device_center", "Imported device pack: tpls=%d cards=%d optics=%d fibers=%d aliases=%d skipped=%d",
		res.ImportedTemplates, res.ImportedLinecards, res.ImportedOptics, res.ImportedFibers, res.ImportedAliases, res.SkippedCount)
	return res, nil
}

func validateTemplatePhysicalValues(req *model.DeviceTemplate) error {
	if req.PowerW < 0 || math.IsNaN(req.PowerW) || math.IsInf(req.PowerW, 0) {
		return fmt.Errorf("设备功率必须为非负有限数值")
	}
	if req.WeightKg < 0 || math.IsNaN(req.WeightKg) || math.IsInf(req.WeightKg, 0) {
		return fmt.Errorf("设备重量必须为非负有限数值")
	}
	return nil
}

func normalizeAndValidateTemplateWithSpecs(req *model.DeviceTemplate, isLinecard bool, specMap map[string]model.InterfaceTypeDict) error {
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
	if err := validateTemplatePhysicalValues(req); err != nil {
		return err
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
		case req.Category == "Accessory":
			req.IconType = "accessory"
		default:
			req.IconType = "switch_fixed"
		}
	}
	if req.FormFactor == "fixed" && len(req.PortGroups) == 0 && !isLinecard && req.Category != "Accessory" {
		return fmt.Errorf("固定接口设备至少需要配置 1 个接口组")
	}
	if req.FormFactor == "chassis" && len(req.ChassisSlots.LPUSlots) == 0 {
		return fmt.Errorf("框式设备至少需要定义 1 个业务板槽位")
	}
	if err := validateChassisSlots(req.ChassisSlots, req.FormFactor == "chassis"); err != nil {
		return err
	}
	if len(req.PortGroups) > 0 {
		if err := enrichAndValidatePortGroups(req.PortGroups, specMap, ""); err != nil {
			return err
		}
	}
	return nil
}

var specTextCountPattern = regexp.MustCompile(`^(\d+)\s*[xX×\*]\s*(.+)$`)
var specTextPackagePattern = regexp.MustCompile(`(?i)(?:Q?SFP|OSFP)[0-9]*$`)
var specText5GPattern = regexp.MustCompile(`(^|[^0-9.])5G`)

func splitSpecText(raw string) []string {
	runes := []rune(raw)
	var tokens []string
	start := 0
	for i, r := range runes {
		separator := strings.ContainsRune(",，;；\n\r、", r)
		if r == '+' && !specTextPackagePattern.MatchString(string(runes[start:i])) {
			separator = (i > 0 && unicode.IsSpace(runes[i-1])) ||
				(i+1 < len(runes) && (unicode.IsSpace(runes[i+1]) || unicode.IsDigit(runes[i+1]) || strings.ContainsRune("xX×*", runes[i+1])))
		}
		if separator {
			tokens = append(tokens, string(runes[start:i]))
			start = i + 1
		}
	}
	return append(tokens, string(runes[start:]))
}

// ParseSpecTextToPortGroups parses concise spec strings such as "48×10GE SFP+ + 6×40/100GE QSFP28 + 1×ETH" into PortGroupDef slices (C4).
func (s *DeviceCenterService) ParseSpecTextToPortGroups(specText string) ([]model.PortGroupDef, []string, error) {
	raw := strings.TrimSpace(specText)
	if raw == "" {
		return nil, nil, fmt.Errorf("请输入规格描述文本，例如：48×10GE SFP+ + 6×40/100GE QSFP28")
	}

	specMap, err := s.GetInterfaceTypeMap()
	if err != nil {
		return nil, nil, err
	}

	// Preserve package suffixes such as SFP+ and '/' in rates such as 40/100GE.
	tokens := splitSpecText(raw)

	var groups []model.PortGroupDef
	var warnings []string
	prefixNextIdx := make(map[string]int)

	for _, tok := range tokens {
		part := strings.TrimSpace(tok)
		if part == "" {
			continue
		}
		count := 1
		desc := part
		if m := specTextCountPattern.FindStringSubmatch(part); len(m) == 3 {
			n, convErr := strconv.Atoi(m[1])
			if convErr != nil || n <= 0 || n > 512 {
				warnings = append(warnings, fmt.Sprintf("片段 [%s] 数量无效 (需在 1~512 之间)，已跳过", part))
				continue
			}
			count = n
			desc = strings.TrimSpace(m[2])
		}

		specCode := matchSpecCodeFromText(desc, specMap)
		sp, ok := specMap[specCode]
		if !ok {
			warnings = append(warnings, fmt.Sprintf("无法识别规格片段 [%s]，请手动选择接口类型", part))
			continue
		}

		startIdx := 1
		noIndex := count == 1 && (sp.DefaultPrefix == "ETH" || sp.DefaultPrefix == "Console" || sp.DefaultPrefix == "MEth0/0/0")
		if !noIndex {
			if prevNext, used := prefixNextIdx[sp.DefaultPrefix]; used && prevNext > 0 {
				startIdx = prevNext
			}
			prefixNextIdx[sp.DefaultPrefix] = startIdx + count
		}

		groups = append(groups, model.PortGroupDef{
			GroupName:         fmt.Sprintf("%s (%s)", sp.Name, desc),
			InterfaceSpecCode: sp.Code,
			Connector:         sp.Connector,
			DefaultRate:       sp.DefaultRate,
			SupportedRates:    sp.SupportedRates,
			Prefix:            sp.DefaultPrefix,
			StartIndex:        startIdx,
			Count:             count,
			NoIndex:           noIndex,
			PortRole:          sp.PortRole,
		})
	}

	if len(groups) == 0 {
		return nil, warnings, fmt.Errorf("未能从规格文本解析出任何有效端口组（示例：24×GE电口 + 4×10GE SFP+ + 2×100G QSFP28）")
	}

	// Deterministic sort only not needed: keep user order!
	_ = sort.StringsAreSorted
	return groups, warnings, nil
}

func matchSpecCodeFromText(desc string, specMap map[string]model.InterfaceTypeDict) string {
	u := strings.ToUpper(strings.TrimSpace(desc))
	compact := strings.ReplaceAll(u, " ", "")
	pick := func(candidates ...string) string {
		for _, c := range candidates {
			if _, ok := specMap[c]; ok {
				return c
			}
		}
		return ""
	}

	switch {
	case strings.Contains(compact, "CONSOLE") || strings.Contains(desc, "串口") || strings.Contains(desc, "控制口"):
		return pick("CONSOLE_RJ45")
	case strings.Contains(compact, "METH") || compact == "ETH" || strings.Contains(compact, "MGMT") || strings.Contains(desc, "带外") || strings.Contains(desc, "管理口"):
		return pick("MGMT_ETH_RJ45")
	case strings.Contains(compact, "STACK") || strings.Contains(desc, "堆叠"):
		return pick("STACK_SFP_PLUS")
	case strings.Contains(compact, "COMBO") || strings.Contains(desc, "光电复用"):
		return pick("COMBO_GE_RJ45_SFP")
	case strings.Contains(compact, "CFP2") || strings.Contains(compact, "160G"):
		return pick("OPTIC_CFP2_PEN")
	case strings.Contains(compact, "800G") || strings.Contains(compact, "OSFP"):
		return pick("OPTIC_OSFP_800G")
	case strings.Contains(compact, "QSFP112"):
		return pick("OPTIC_QSFP112_400G")
	case strings.Contains(compact, "400G") || strings.Contains(compact, "QSFP-DD") || strings.Contains(compact, "QSFPDD"):
		return pick("OPTIC_QSFPD_400G", "OPTIC_QSFP112_400G")
	case strings.Contains(compact, "200G") || strings.Contains(compact, "QSFP56"):
		return pick("OPTIC_QSFP56_200G")
	case strings.Contains(compact, "DSFP"):
		return pick("OPTIC_DSFP_100G")
	case strings.Contains(compact, "40/100G") || strings.Contains(compact, "100G") || strings.Contains(compact, "QSFP28"):
		return pick("OPTIC_QSFP28_40_100G")
	case strings.Contains(compact, "40G") || strings.Contains(compact, "QSFP+"):
		return pick("OPTIC_QSFP_PLUS_40G")
	case strings.Contains(compact, "50G") || strings.Contains(compact, "SFP56"):
		return pick("OPTIC_SFP56_50G")
	case strings.Contains(compact, "25G") || strings.Contains(compact, "SFP28") || strings.Contains(compact, "10/25G"):
		return pick("OPTIC_SFP28_25G")
	case strings.Contains(compact, "2.5G") && (strings.Contains(compact, "SFP") || strings.Contains(desc, "光口")):
		return pick("OPTIC_SFP_2_5G")
	case strings.Contains(compact, "2.5G"):
		return pick("ETH_RJ45_2_5G", "OPTIC_SFP_2_5G")
	case strings.Contains(compact, "MULTIGE") || specText5GPattern.MatchString(compact):
		return pick("ETH_RJ45_MULTIGE")
	case strings.Contains(compact, "10G") && (strings.Contains(compact, "RJ45") || strings.Contains(compact, "BASE-T") || strings.Contains(desc, "电口")):
		return pick("ETH_RJ45_10G", "ETH_RJ45_MULTIGE")
	case strings.Contains(compact, "10G") || strings.Contains(compact, "XGE") || strings.Contains(compact, "SFP+"):
		return pick("OPTIC_SFP_PLUS_10G")
	case (strings.Contains(compact, "1G") || strings.Contains(compact, "GE") || strings.Contains(compact, "1000M") || strings.Contains(compact, "SFP")) &&
		(strings.Contains(compact, "SFP") || strings.Contains(compact, "ESFP") || strings.Contains(desc, "光口")):
		return pick("OPTIC_ESFP_1G")
	case strings.Contains(compact, "1G") || strings.Contains(compact, "GE") || strings.Contains(compact, "RJ45") || strings.Contains(compact, "1000M") || strings.Contains(desc, "电口"):
		return pick("ETH_RJ45_1G")
	}
	return ""
}
