package service

import (
	"database/sql"
	"fmt"
	"strings"

	"lingtopo/internal/model"
)

const (
	metaKeyAllowedTemplateIDs = "settings_allowed_template_ids_json"
	metaKeyAllowedOpticModels = "settings_allowed_optic_models_json"
)

// ProjectCatalogScope describes which device templates and optic modules are allowed in a project.
// Default (unconfigured) projects expose all builtin devices/optics with *Restricted=false.
// Once explicitly saved in project_meta, *Restricted=true and enforcement is strictly active.
type ProjectCatalogScope struct {
	AllowedTemplateIDs      []string
	AllowedOpticModels      []string
	TemplateScopeRestricted bool
	OpticScopeRestricted    bool

	allowedTemplateSet   map[string]bool
	allowedOpticExact    map[string]bool
	allowedOpticLower    map[string]bool
	allowedOpticBaseName map[string]bool
}

// IsCablePartCategory returns true for cable/direct-attach schemes that are exempt from project optic restrictions.
func IsCablePartCategory(partCat string) bool {
	switch strings.TrimSpace(strings.ToLower(partCat)) {
	case "rj45_cable", "dac", "aoc", "stack_cable", "console_cable":
		return true
	default:
		return false
	}
}

// NormalizeStringListSetting trims, deduplicates, and rejects blank items in a persisted list setting.
func NormalizeStringListSetting(values []string, fieldLabel string) ([]string, error) {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		v := strings.TrimSpace(raw)
		if v == "" {
			return nil, fmt.Errorf("%s 包含空条目", fieldLabel)
		}
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out, nil
}

// LoadProjectCatalogScopeWithDevCenter loads the project's catalog scope using DeviceCenterService's globalDB.
func LoadProjectCatalogScopeWithDevCenter(pdb projectSettingsReader, dc *DeviceCenterService) (*ProjectCatalogScope, error) {
	var globalDB *sql.DB
	if dc != nil {
		globalDB = dc.globalDB
	}
	return LoadProjectCatalogScope(pdb, globalDB)
}

// LoadProjectCatalogScope loads allowed device templates and optic modules from project_meta,
// defaulting to all builtin items when unconfigured.
func LoadProjectCatalogScope(pdb projectSettingsReader, globalDB *sql.DB) (*ProjectCatalogScope, error) {
	scope := &ProjectCatalogScope{
		AllowedTemplateIDs: []string{},
		AllowedOpticModels: []string{},
	}

	var tplRaw string
	tplExists := false
	err := pdb.QueryRow(`SELECT value FROM project_meta WHERE key = ?`, metaKeyAllowedTemplateIDs).Scan(&tplRaw)
	if err == nil {
		tplExists = true
	} else if err != sql.ErrNoRows {
		return nil, fmt.Errorf("读取项目设备型号配置失败: %w", err)
	}

	var optRaw string
	optExists := false
	err = pdb.QueryRow(`SELECT value FROM project_meta WHERE key = ?`, metaKeyAllowedOpticModels).Scan(&optRaw)
	if err == nil {
		optExists = true
	} else if err != sql.ErrNoRows {
		return nil, fmt.Errorf("读取项目光模块配置失败: %w", err)
	}

	if tplExists {
		var parsed []string
		if err := decodeProjectSettingsJSON(metaKeyAllowedTemplateIDs, tplRaw, &parsed, '['); err != nil {
			return nil, err
		}
		norm, err := NormalizeStringListSetting(parsed, metaKeyAllowedTemplateIDs)
		if err != nil {
			return nil, err
		}
		scope.AllowedTemplateIDs = norm
		scope.TemplateScopeRestricted = true
	} else if globalDB != nil {
		ids, err := queryBuiltinTemplateIDs(globalDB)
		if err != nil {
			return nil, fmt.Errorf("读取内置设备型号清单失败: %w", err)
		}
		scope.AllowedTemplateIDs = ids
	}

	if optExists {
		var parsed []string
		if err := decodeProjectSettingsJSON(metaKeyAllowedOpticModels, optRaw, &parsed, '['); err != nil {
			return nil, err
		}
		norm, err := NormalizeStringListSetting(parsed, metaKeyAllowedOpticModels)
		if err != nil {
			return nil, err
		}
		scope.AllowedOpticModels = norm
		scope.OpticScopeRestricted = true
	} else if globalDB != nil {
		models, err := queryBuiltinOpticModels(globalDB)
		if err != nil {
			return nil, fmt.Errorf("读取内置光模块清单失败: %w", err)
		}
		scope.AllowedOpticModels = models
	}

	scope.rebuildSets()
	return scope, nil
}

func (s *ProjectCatalogScope) rebuildSets() {
	s.allowedTemplateSet = make(map[string]bool, len(s.AllowedTemplateIDs))
	for _, id := range s.AllowedTemplateIDs {
		s.allowedTemplateSet[id] = true
	}
	s.allowedOpticExact = make(map[string]bool, len(s.AllowedOpticModels))
	s.allowedOpticLower = make(map[string]bool, len(s.AllowedOpticModels))
	s.allowedOpticBaseName = make(map[string]bool, len(s.AllowedOpticModels))
	for _, m := range s.AllowedOpticModels {
		clean := strings.TrimSpace(m)
		if clean == "" {
			continue
		}
		s.allowedOpticExact[clean] = true
		s.allowedOpticLower[strings.ToLower(clean)] = true
		base := strings.ToLower(strings.TrimSpace(strings.Split(clean, "(")[0]))
		if base != "" {
			s.allowedOpticBaseName[base] = true
		}
	}
}

func queryBuiltinTemplateIDs(globalDB *sql.DB) ([]string, error) {
	rows, err := globalDB.Query(`SELECT id FROM device_templates WHERE is_builtin = 1 ORDER BY category ASC, model ASC`)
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

func queryBuiltinOpticModels(globalDB *sql.DB) ([]string, error) {
	rows, err := globalDB.Query(`SELECT model FROM optic_module_dict WHERE is_builtin = 1 ORDER BY model ASC`)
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

// ValidateTemplateIDAllowed checks whether templateID is enabled for this project.
func (s *ProjectCatalogScope) ValidateTemplateIDAllowed(templateID, modelName string) error {
	if s == nil || !s.TemplateScopeRestricted {
		return nil
	}
	if s.allowedTemplateSet[strings.TrimSpace(templateID)] {
		return nil
	}
	label := strings.TrimSpace(modelName)
	if label == "" {
		label = strings.TrimSpace(templateID)
	}
	return fmt.Errorf("设备型号 [%s] 未在当前项目允许的设备型号范围内，请先在「项目设置 → 设备与光模块」中启用", label)
}

func (s *ProjectCatalogScope) isOpticAllowed(raw string, opticMap map[string]model.OpticModuleDict) bool {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return false
	}
	if s.allowedOpticExact[clean] || s.allowedOpticLower[strings.ToLower(clean)] {
		return true
	}
	// Only a shorthand may use the base-name whitelist; an explicitly disabled
	// full variant must not inherit another variant's permission.
	if !strings.Contains(clean, "(") && s.allowedOpticBaseName[strings.ToLower(clean)] {
		return true
	}
	if om, ok := lookupOpticDict(opticMap, clean); ok {
		if s.allowedOpticExact[om.Model] || s.allowedOpticLower[strings.ToLower(om.Model)] {
			return true
		}
	}
	return false
}

// ValidateLinkMediaAllowed enforces project optic module and optical fiber restrictions.
// Cables (rj45_cable, dac, aoc, stack_cable, console_cable, and copper_module cable field) are exempt.
func (s *ProjectCatalogScope) ValidateLinkMediaAllowed(
	partCat, srcOptic, dstOptic, fiber string,
	opticMap map[string]model.OpticModuleDict,
	fiberMap map[string]model.FiberTypeDict,
) error {
	if s == nil || !s.OpticScopeRestricted || IsCablePartCategory(partCat) {
		return nil
	}

	cat := strings.TrimSpace(strings.ToLower(partCat))
	srcClean := strings.TrimSpace(srcOptic)
	dstClean := strings.TrimSpace(dstOptic)
	fiberClean := strings.TrimSpace(fiber)

	switch cat {
	case "optic_fiber":
		if srcClean == "" {
			return fmt.Errorf("源端光模块未在当前项目允许的光模块范围内，请先在「项目设置 → 设备与光模块」中启用")
		}
		if !s.isOpticAllowed(srcClean, opticMap) {
			return fmt.Errorf("源端光模块 [%s] 未在当前项目允许的光模块范围内，请先在「项目设置 → 设备与光模块」中启用", srcClean)
		}
		if dstClean == "" {
			return fmt.Errorf("目的端光模块未在当前项目允许的光模块范围内，请先在「项目设置 → 设备与光模块」中启用")
		}
		if !s.isOpticAllowed(dstClean, opticMap) {
			return fmt.Errorf("目的端光模块 [%s] 未在当前项目允许的光模块范围内，请先在「项目设置 → 设备与光模块」中启用", dstClean)
		}

		ft, hasFiber := lookupFiberDict(fiberMap, fiberClean)
		if !hasFiber || (ft.FiberMode != "MM" && ft.FiberMode != "SM") {
			return fmt.Errorf("光纤类型 [%s] 未在当前项目允许的光纤范围内（需为与项目光模块匹配的标准单模/多模光纤）", fiberClean)
		}
		if srcOpt, ok := lookupOpticDict(opticMap, srcClean); ok {
			var tmp MediaValidationResult
			checkOpticFiberCompatibility("源端", srcOpt, ft, &tmp)
			if len(tmp.Errors) > 0 {
				return fmt.Errorf("光纤类型 [%s] 与当前项目已选源端光模块 [%s] 不匹配：%s", fiberClean, srcOpt.Model, strings.Join(tmp.Errors, "；"))
			}
		}
		if dstOpt, ok := lookupOpticDict(opticMap, dstClean); ok {
			var tmp MediaValidationResult
			checkOpticFiberCompatibility("目的端", dstOpt, ft, &tmp)
			if len(tmp.Errors) > 0 {
				return fmt.Errorf("光纤类型 [%s] 与当前项目已选目的端光模块 [%s] 不匹配：%s", fiberClean, dstOpt.Model, strings.Join(tmp.Errors, "；"))
			}
		}

	case "copper_module":
		if srcClean != "" && !s.isOpticAllowed(srcClean, opticMap) {
			return fmt.Errorf("源端模块 [%s] 未在当前项目允许的光模块范围内，请先在「项目设置 → 设备与光模块」中启用", srcClean)
		}
		if dstClean != "" && !s.isOpticAllowed(dstClean, opticMap) {
			return fmt.Errorf("目的端模块 [%s] 未在当前项目允许的光模块范围内，请先在「项目设置 → 设备与光模块」中启用", dstClean)
		}
	default:
		return fmt.Errorf("未知或为空的链路介质类别 [%s]，无法校验项目光模块范围", partCat)
	}

	return nil
}
