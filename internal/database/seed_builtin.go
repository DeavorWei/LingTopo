package database

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"lingtopo/internal/model"
)

// SeedBuiltinData idempotently upserts standard interface type specs (modeled after Huawei S6730-H48X6C-TV2)
// and essential out-of-the-box device & linecard templates into global.db.
func SeedBuiltinData(db *sql.DB) error {
	now := time.Now().Format("2006-01-02 15:04:05")
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	specs := builtinInterfaceSpecs()
	specMap := make(map[string]model.InterfaceTypeDict, len(specs))
	for _, spec := range specs {
		if err := model.ValidateInterfaceTypeSpec(spec); err != nil {
			return fmt.Errorf("内置接口规格: %w", err)
		}
		specMap[spec.Code] = spec
	}
	stmtSpec, err := tx.Prepare(`
		INSERT INTO interface_type_dict (
			code, name, connector, default_rate, supported_rates_json, port_role, default_prefix, description, allowed_parts_json, sort_order
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(code) DO UPDATE SET
			name=excluded.name,
			connector=excluded.connector,
			default_rate=excluded.default_rate,
			supported_rates_json=excluded.supported_rates_json,
			port_role=excluded.port_role,
			default_prefix=excluded.default_prefix,
			description=excluded.description,
			allowed_parts_json=excluded.allowed_parts_json
	`)
	if err != nil {
		return err
	}
	defer stmtSpec.Close()

	for _, sp := range specs {
		ratesJSON, _ := json.Marshal(sp.SupportedRates)
		partsJSON, _ := json.Marshal(sp.AllowedParts)
		if _, err := stmtSpec.Exec(
			sp.Code, sp.Name, sp.Connector, sp.DefaultRate, string(ratesJSON),
			sp.PortRole, sp.DefaultPrefix, sp.Description, string(partsJSON), sp.SortOrder,
		); err != nil {
			return err
		}
	}

	templates := builtinDeviceTemplates(now)
	if err := ensureUniqueTemplateModels(tx, templates); err != nil {
		return err
	}
	stmtTpl, err := tx.Prepare(`
		INSERT INTO device_templates (
			id, vendor, category, form_factor, model, display_name, u_height, power_w, weight_kg, icon_type,
			port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			vendor=excluded.vendor,
			category=excluded.category,
			form_factor=excluded.form_factor,
			model=excluded.model,
			display_name=excluded.display_name,
			u_height=excluded.u_height,
			power_w=excluded.power_w,
			weight_kg=excluded.weight_kg,
			icon_type=excluded.icon_type,
			port_groups_json=excluded.port_groups_json,
			chassis_slots_json=excluded.chassis_slots_json,
			remark=excluded.remark,
			is_builtin=1,
			updated_at=excluded.updated_at
	`)
	if err != nil {
		return err
	}
	defer stmtTpl.Close()

	for _, t := range templates {
		for i := range t.PortGroups {
			if err := model.NormalizePortGroupSpec(&t.PortGroups[i], specMap); err != nil {
				return fmt.Errorf("内置设备 %s: %w", t.Model, err)
			}
		}
		pw, wk := resolveTemplatePowerWeight(t)
		pgJSON, _ := json.Marshal(t.PortGroups)
		csJSON, _ := json.Marshal(t.ChassisSlots)
		if _, err := stmtTpl.Exec(
			t.ID, t.Vendor, t.Category, t.FormFactor, t.Model, t.DisplayName,
			t.UHeight, pw, wk, t.IconType, string(pgJSON), string(csJSON), t.Remark, now, now,
		); err != nil {
			return err
		}
	}

	cards := builtinLinecardTemplates(now)
	stmtCard, err := tx.Prepare(`
		INSERT INTO linecard_templates (
			id, vendor, card_model, card_desc, port_groups_json, is_builtin, created_at
		) VALUES (?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT(id) DO UPDATE SET
			vendor=excluded.vendor,
			card_model=excluded.card_model,
			card_desc=excluded.card_desc,
			port_groups_json=excluded.port_groups_json,
			is_builtin=1
	`)
	if err != nil {
		return err
	}
	defer stmtCard.Close()

	for _, c := range cards {
		for i := range c.PortGroups {
			if err := model.NormalizePortGroupSpec(&c.PortGroups[i], specMap); err != nil {
				return fmt.Errorf("内置板卡 %s: %w", c.CardModel, err)
			}
		}
		pgJSON, _ := json.Marshal(c.PortGroups)
		if _, err := stmtCard.Exec(c.ID, c.Vendor, c.CardModel, c.CardDesc, string(pgJSON), now); err != nil {
			return err
		}
	}

	// Seed B1 Optic Module & Fiber Type characteristics dictionaries
	stmtOptic, err := tx.Prepare(`
		INSERT INTO optic_module_dict (
			model, rate, connector, fiber_mode, fiber_cores, optical_interface,
			nominal_distance, interop_group, pair_group, is_builtin, remark
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)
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
		WHERE optic_module_dict.is_builtin = 1
	`)
	if err != nil {
		return err
	}
	defer stmtOptic.Close()

	for _, om := range builtinOpticModules(specs) {
		if _, err := stmtOptic.Exec(
			om.Model, om.Rate, om.Connector, om.FiberMode, om.FiberCores, om.OpticalInterface,
			om.NominalDistance, om.InteropGroup, om.PairGroup, om.Remark,
		); err != nil {
			return err
		}
	}

	stmtFiber, err := tx.Prepare(`
		INSERT INTO fiber_type_dict (
			name, fiber_mode, fiber_cores, optical_interface, is_builtin, remark
		) VALUES (?, ?, ?, ?, 1, ?)
		ON CONFLICT(name) DO UPDATE SET
			fiber_mode=excluded.fiber_mode,
			fiber_cores=excluded.fiber_cores,
			optical_interface=excluded.optical_interface,
			remark=excluded.remark
		WHERE fiber_type_dict.is_builtin = 1
	`)
	if err != nil {
		return err
	}
	defer stmtFiber.Close()

	for _, ft := range builtinFiberTypes() {
		if _, err := stmtFiber.Exec(ft.Name, ft.FiberMode, ft.FiberCores, ft.OpticalInterface, ft.Remark); err != nil {
			return err
		}
	}

	// Seed B7 Multi-vendor Port Aliases
	stmtAlias, err := tx.Prepare(`
		INSERT INTO port_alias_dict (alias, canonical, vendor, is_builtin, remark)
		VALUES (?, ?, ?, 1, ?)
		ON CONFLICT(alias) DO UPDATE SET
			canonical=excluded.canonical,
			vendor=excluded.vendor,
			remark=excluded.remark
		WHERE port_alias_dict.is_builtin = 1
	`)
	if err != nil {
		return err
	}
	defer stmtAlias.Close()

	for _, pa := range builtinPortAliases() {
		if _, err := stmtAlias.Exec(pa.Alias, pa.Canonical, pa.Vendor, pa.Remark); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`INSERT INTO global_meta(key, value) VALUES ('builtin_data_version', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, builtinDataVersion); err != nil {
		return err
	}
	return tx.Commit()
}

func builtinInterfaceSpecs() []model.InterfaceTypeDict {
	lcFibers := []string{
		"LC-LC OM3多模双芯光纤",
		"LC-LC OM4多模双芯光纤",
		"LC-LC OS2单模双芯光纤",
	}
	mpoFibers := []string{
		"MPO-MPO OM3多模光纤(8/12芯)",
		"MPO-MPO OM4多模光纤(8/12芯)",
		"LC-LC OS2单模双芯光纤",
	}
	ethCables := []string{
		"Cat6非屏蔽网线",
		"Cat6A屏蔽网线",
		"Cat5e网线",
	}

	return []model.InterfaceTypeDict{
		{
			Code:           "ETH_RJ45_1G",
			Name:           "10/100/1000M 以太网电接口",
			Connector:      "RJ45",
			DefaultRate:    "1G",
			SupportedRates: []string{"1G"},
			PortRole:       "service",
			DefaultPrefix:  "GE1/0/",
			Description:    "千兆自适应RJ45以太网电接口，直连双绞线网线，无需安装光模块。",
			SortOrder:      10,
			AllowedParts: []model.AllowedPartOption{
				{PartCategory: "rj45_cable", Label: "内置电口 + 以太网网线", Rate: "1G", OpticModels: nil, CableTypes: ethCables},
			},
		},
		{
			Code:           "ETH_RJ45_2_5G",
			Name:           "2.5GE Multi-GE 以太网电接口 (1G/2.5G)",
			Connector:      "RJ45",
			DefaultRate:    "2.5G",
			SupportedRates: []string{"1G", "2.5G"},
			PortRole:       "service",
			DefaultPrefix:  "MultiGE1/0/",
			Description:    "支持10M/100M/1000M/2.5GE自适应的Multi-GE RJ45电接口，配合Cat5e/Cat6网线支持2.5GE电口互联。",
			SortOrder:      15,
			AllowedParts: []model.AllowedPartOption{
				{PartCategory: "rj45_cable", Label: "内置2.5GE电口 + Cat5e/Cat6网线", Rate: "2.5G", OpticModels: nil, CableTypes: []string{"Cat6非屏蔽网线", "Cat6A屏蔽网线", "Cat5e网线"}},
			},
		},
		{
			Code:           "ETH_RJ45_MULTIGE",
			Name:           "Multi-GE 多速率以太网电接口 (1G/2.5G/5G/10G)",
			Connector:      "RJ45",
			DefaultRate:    "10G",
			SupportedRates: []string{"1G", "2.5G", "5G", "10G"},
			PortRole:       "service",
			DefaultPrefix:  "MultiGE1/0/",
			Description:    "多速率RJ45电接口，配合Cat6/Cat6A网线支持最高10GE电口互联。",
			SortOrder:      20,
			AllowedParts: []model.AllowedPartOption{
				{PartCategory: "rj45_cable", Label: "内置多速率电口 + Cat6/Cat6A网线", Rate: "10G", OpticModels: nil, CableTypes: []string{"Cat6A屏蔽网线", "Cat6非屏蔽网线"}},
			},
		},
		{
			Code:           "ETH_RJ45_10G",
			Name:           "10GBASE-T 万兆以太网电接口 (1G/10G)",
			Connector:      "RJ45",
			DefaultRate:    "10G",
			SupportedRates: []string{"1G", "10G"},
			PortRole:       "service",
			DefaultPrefix:  "10GE1/0/",
			Description:    "CloudEngine万兆RJ45电接口，支持1G/10G速率，配合Cat6A屏蔽网线支持100米万兆传输。",
			SortOrder:      22,
			AllowedParts: []model.AllowedPartOption{
				{PartCategory: "rj45_cable", Label: "内置10GE电口 + Cat6A屏蔽网线", Rate: "10G", OpticModels: nil, CableTypes: []string{"Cat6A屏蔽网线", "Cat6非屏蔽网线"}},
			},
		},
		{
			Code:           "OPTIC_ESFP_1G",
			Name:           "GE eSFP 以太网光接口",
			Connector:      "eSFP",
			DefaultRate:    "1G",
			SupportedRates: []string{"1G"},
			PortRole:       "service",
			DefaultPrefix:  "GE1/0/",
			Description:    "千兆SFP/eSFP封装光口，支持GE光模块、彩光模块及GE光电模块(转RJ45)。",
			SortOrder:      30,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "GE eSFP封装光模块 + 光纤",
					Rate:         "1G",
					OpticModels:  []string{"GE-eSFP-SX-MM850 (多模)", "GE-eSFP-LX-SM1310 (单模10km)", "GE-eSFP-LH40-SM1310 (单模40km)", "GE-CWDM-eSFP", "GE-DWDM-eSFP"},
					CableTypes:   lcFibers,
				},
				{
					PartCategory: "copper_module",
					Label:        "GE SFP封装光电模块 + 网线",
					Rate:         "1G",
					OpticModels:  []string{"GE-SFP-Copper-RJ45 (千兆光电模块)"},
					CableTypes:   ethCables,
				},
			},
		},
		{
			Code:           "COMBO_GE_RJ45_SFP",
			Name:           "Combo 千兆光电复用接口 (RJ45/SFP)",
			Connector:      "RJ45/SFP",
			DefaultRate:    "1G",
			SupportedRates: []string{"1G"},
			PortRole:       "service",
			DefaultPrefix:  "GE1/0/",
			Description:    "光电复用Combo接口，可在千兆RJ45电口与千兆SFP光口之间择一使用。",
			SortOrder:      32,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "rj45_cable",
					Label:        "Combo电口模式 + 以太网网线",
					Rate:         "1G",
					OpticModels:  nil,
					CableTypes:   ethCables,
				},
				{
					PartCategory: "optic_fiber",
					Label:        "Combo光口模式 + GE eSFP光模块 + 光纤",
					Rate:         "1G",
					OpticModels:  []string{"GE-eSFP-SX-MM850 (多模)", "GE-eSFP-LX-SM1310 (单模10km)", "GE-eSFP-LH40-SM1310 (单模40km)"},
					CableTypes:   lcFibers,
				},
			},
		},
		{
			Code:           "OPTIC_SFP_2_5G",
			Name:           "2.5GE SFP 以太网光接口",
			Connector:      "SFP",
			DefaultRate:    "2.5G",
			SupportedRates: []string{"1G", "2.5G"},
			PortRole:       "service",
			DefaultPrefix:  "2.5GE1/0/",
			Description:    "支持2.5GE/GE/FE速率的SFP封装光接口，兼容2.5GE与GE eSFP光模块及光电模块。",
			SortOrder:      35,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "2.5GE eSFP封装光模块 + 光纤",
					Rate:         "2.5G",
					OpticModels:  []string{"2.5G-eSFP-MM850", "2.5G-eSFP-SM1310", "GE-eSFP-SX-MM850 (兼容千兆多模)", "GE-eSFP-LX-SM1310 (兼容千兆单模)"},
					CableTypes:   lcFibers,
				},
				{
					PartCategory: "copper_module",
					Label:        "GE SFP封装光电模块 + 网线",
					Rate:         "1G",
					OpticModels:  []string{"GE-SFP-Copper-RJ45 (千兆光电模块)"},
					CableTypes:   ethCables,
				},
			},
		},
		{
			Code:           "OPTIC_SFP_PLUS_10G",
			Name:           "10GE SFP+ 以太网光接口",
			Connector:      "SFP+",
			DefaultRate:    "10G",
			SupportedRates: []string{"1G", "2.5G", "10G"},
			PortRole:       "service",
			DefaultPrefix:  "10GE1/0/",
			Description:    "参考S6730-H48X6C-TV2规范：支持GE/2.5GE/10GE光模块、光电模块、SFP+高速电缆(DAC)、AOC光线缆及SFP+专用堆叠电缆。",
			SortOrder:      40,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "10GE SFP+封装光模块 + 光纤",
					Rate:         "10G",
					OpticModels:  []string{"10G-SFP+-SR (多模)", "10G-SFP+-LR (单模10km)", "10G-SFP+-ER (单模40km)", "10G-SFP+-ZR (单模80km)", "10G-CWDM-SFP+", "10G-DWDM-SFP+"},
					CableTypes:   lcFibers,
				},
				{
					PartCategory: "copper_module",
					Label:        "10GE/GE SFP+封装光电模块 + 网线",
					Rate:         "10G",
					OpticModels:  []string{"10G-SFP+-Copper (万兆光电模块)", "GE-SFP-Copper-RJ45 (千兆光电模块)"},
					CableTypes:   ethCables,
				},
				{
					PartCategory: "optic_fiber",
					Label:        "GE / 2.5GE eSFP向下兼容光模块 + 光纤",
					Rate:         "1G",
					OpticModels:  []string{"GE-eSFP-SX-MM850 (多模)", "GE-eSFP-LX-SM1310 (单模10km)", "2.5G-eSFP-MM850", "2.5G-eSFP-SM1310"},
					CableTypes:   lcFibers,
				},
				{
					PartCategory: "dac",
					Label:        "SFP+ 高速电缆 (DAC直连铜缆)",
					Rate:         "10G",
					OpticModels:  nil,
					CableTypes:   []string{"SFP+高速电缆(DAC)"},
				},
				{
					PartCategory: "aoc",
					Label:        "SFP+ AOC 有源光线缆",
					Rate:         "10G",
					OpticModels:  nil,
					CableTypes:   []string{"SFP+ AOC有源光线缆"},
				},
				{
					PartCategory: "stack_cable",
					Label:        "SFP+ 专用堆叠电缆",
					Rate:         "10G",
					OpticModels:  nil,
					CableTypes:   []string{"SFP+专用堆叠电缆"},
				},
			},
		},
		{
			Code:           "OPTIC_SFP28_25G",
			Name:           "25GE SFP28 以太网光接口",
			Connector:      "SFP28",
			DefaultRate:    "25G",
			SupportedRates: []string{"1G", "2.5G", "10G", "25G"},
			PortRole:       "service",
			DefaultPrefix:  "25GE1/0/",
			Description:    "支持25GE SFP28光模块、向下兼容10GE SFP+光模块，以及SFP28高速电缆(DAC)、AOC与专用堆叠线缆。",
			SortOrder:      50,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "25GE SFP28封装光模块 + 光纤",
					Rate:         "25G",
					OpticModels:  []string{"25G-SFP28-SR (多模)", "25G-SFP28-LR (单模10km)", "10G-SFP+-SR (兼容10G多模)", "10G-SFP+-LR (兼容10G单模)"},
					CableTypes:   lcFibers,
				},
				{
					PartCategory: "dac",
					Label:        "SFP28 高速电缆 (DAC直连铜缆)",
					Rate:         "25G",
					OpticModels:  nil,
					CableTypes:   []string{"SFP28高速电缆(DAC)"},
				},
				{
					PartCategory: "aoc",
					Label:        "SFP28 AOC 有源光线缆",
					Rate:         "25G",
					OpticModels:  nil,
					CableTypes:   []string{"SFP28 AOC有源光线缆"},
				},
				{
					PartCategory: "stack_cable",
					Label:        "SFP28 专用堆叠电缆",
					Rate:         "25G",
					OpticModels:  nil,
					CableTypes:   []string{"SFP28专用堆叠电缆"},
				},
			},
		},
		{
			Code:           "OPTIC_QSFP_PLUS_40G",
			Name:           "40GE QSFP+ 以太网光接口",
			Connector:      "QSFP+",
			DefaultRate:    "40G",
			SupportedRates: []string{"40G"},
			PortRole:       "uplink",
			DefaultPrefix:  "40GE1/0/",
			Description:    "40GE QSFP+光口，支持40GE光模块、QSFP+高速电缆与AOC线缆。",
			SortOrder:      60,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "40GE QSFP+封装光模块 + 光纤",
					Rate:         "40G",
					OpticModels:  []string{"40G-QSFP+-SR4 (MPO多模)", "40G-QSFP+-eSR4 (MPO多模)", "40G-QSFP+-LR4 (LC单模10km)", "40G-QSFP+-LX4 (LC单模2km)"},
					CableTypes:   mpoFibers,
				},
				{
					PartCategory: "dac",
					Label:        "QSFP+ 高速电缆 (DAC)",
					Rate:         "40G",
					OpticModels:  nil,
					CableTypes:   []string{"QSFP+高速电缆(DAC)"},
				},
				{
					PartCategory: "aoc",
					Label:        "QSFP+ AOC 光线缆",
					Rate:         "40G",
					OpticModels:  nil,
					CableTypes:   []string{"QSFP+ AOC有源光线缆"},
				},
				{
					PartCategory: "stack_cable",
					Label:        "QSFP+ 专用堆叠电缆",
					Rate:         "40G",
					OpticModels:  nil,
					CableTypes:   []string{"QSFP+专用堆叠电缆"},
				},
			},
		},
		{
			Code:           "OPTIC_QSFP28_40_100G",
			Name:           "40GE/100GE QSFP28 以太网光接口",
			Connector:      "QSFP28",
			DefaultRate:    "100G",
			SupportedRates: []string{"40G", "100G"},
			PortRole:       "uplink",
			DefaultPrefix:  "100GE1/0/",
			Description:    "参考S6730-H48X6C-TV2规范：支持40GE/100GE双速切换，兼容40GE QSFP+与100GE QSFP28光模块、高速电缆(DAC)、AOC及专用堆叠电缆。",
			SortOrder:      70,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "100GE QSFP28封装光模块 + 光纤",
					Rate:         "100G",
					OpticModels:  []string{"100G-QSFP28-SR4 (MPO多模)", "100G-QSFP28-LR4 (LC单模10km)", "100G-QSFP28-CWDM4 (LC单模2km)", "100G-QSFP28-ER4 (LC单模40km)"},
					CableTypes:   mpoFibers,
				},
				{
					PartCategory: "optic_fiber",
					Label:        "40GE QSFP+封装光模块 + 光纤",
					Rate:         "40G",
					OpticModels:  []string{"40G-QSFP+-SR4 (MPO多模)", "40G-QSFP+-eSR4 (MPO多模)", "40G-QSFP+-LR4 (LC单模10km)"},
					CableTypes:   mpoFibers,
				},
				{
					PartCategory: "dac",
					Label:        "QSFP28 / QSFP+ 高速电缆 (DAC)",
					Rate:         "100G",
					OpticModels:  nil,
					CableTypes:   []string{"QSFP28高速电缆(DAC)", "QSFP+高速电缆(DAC)"},
				},
				{
					PartCategory: "aoc",
					Label:        "QSFP28 / QSFP+ AOC 光线缆",
					Rate:         "100G",
					OpticModels:  nil,
					CableTypes:   []string{"QSFP28 AOC有源光线缆", "QSFP+ AOC有源光线缆"},
				},
				{
					PartCategory: "stack_cable",
					Label:        "QSFP28 专用堆叠电缆",
					Rate:         "100G",
					OpticModels:  nil,
					CableTypes:   []string{"QSFP28专用堆叠电缆"},
				},
			},
		},
		{
			Code:           "OPTIC_QSFPD_400G",
			Name:           "200GE/400GE QSFP-DD 以太网光接口",
			Connector:      "QSFP-DD",
			DefaultRate:    "400G",
			SupportedRates: []string{"40G", "100G", "200G", "400G"},
			PortRole:       "uplink",
			DefaultPrefix:  "400GE1/0/",
			Description:    "超高速数据中心核心互联接口，支持QSFP-DD光模块、DAC及AOC线缆。",
			SortOrder:      80,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "400GE QSFP-DD光模块 + 光纤",
					Rate:         "400G",
					OpticModels:  []string{"400G-QSFP-DD-SR8 (MPO多模)", "400G-QSFP-DD-DR4 (多通道单模500m)", "400G-QSFP-DD-FR4 (LC单模2km)", "400G-QSFP-DD-LR4 (LC单模10km)"},
					CableTypes:   []string{"MPO-MPO OM4多模光纤(16/12芯)", "MPO-MPO OS2单模光纤", "LC-LC OS2单模双芯光纤"},
				},
				{
					PartCategory: "dac",
					Label:        "QSFP-DD 高速电缆 / AOC",
					Rate:         "400G",
					OpticModels:  nil,
					CableTypes:   []string{"QSFP-DD高速电缆(DAC)", "QSFP-DD AOC有源光线缆"},
				},
			},
		},
		{
			Code:           "OPTIC_SFP56_50G",
			Name:           "25GE/50GE SFP56 以太网光接口",
			Connector:      "SFP56",
			DefaultRate:    "25G",
			SupportedRates: []string{"1G", "10G", "25G", "50G"},
			PortRole:       "service",
			DefaultPrefix:  "25GE1/0/",
			Description:    "CloudEngine高速SFP56光接口，默认25GE并兼容1G/10G，支持通过License升级至50GE。",
			SortOrder:      55,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "50GE/25GE SFP56/SFP28光模块 + 光纤",
					Rate:         "25G",
					OpticModels:  []string{"50G-SFP56-SR (多模)", "50G-SFP56-LR (单模10km)", "25G-SFP28-SR (多模)", "25G-SFP28-LR (单模10km)", "10G-SFP+-SR (兼容10G多模)"},
					CableTypes:   lcFibers,
				},
				{
					PartCategory: "dac",
					Label:        "SFP56 / SFP28 高速电缆 (DAC)",
					Rate:         "25G",
					OpticModels:  nil,
					CableTypes:   []string{"SFP28高速电缆(DAC)", "SFP+高速电缆(DAC)"},
				},
				{
					PartCategory: "aoc",
					Label:        "SFP28 AOC 有源光线缆",
					Rate:         "25G",
					OpticModels:  nil,
					CableTypes:   []string{"SFP28 AOC有源光线缆"},
				},
			},
		},
		{
			Code:           "OPTIC_DSFP_100G",
			Name:           "100GE DSFP 高密以太网光接口",
			Connector:      "DSFP",
			DefaultRate:    "100G",
			SupportedRates: []string{"1G", "10G", "25G", "100G"},
			PortRole:       "service",
			DefaultPrefix:  "100GE1/0/",
			Description:    "CloudEngine 100GE DSFP双通道高密光接口，向下兼容25GE/10GE/1GE光模块及100G DSFP AOC。",
			SortOrder:      72,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "100GE DSFP / 25GE SFP28光模块 + 光纤",
					Rate:         "100G",
					OpticModels:  []string{"100G-DSFP-SR2 (多模)", "100G-DSFP-DR (单模500m)", "25G-SFP28-SR (兼容25G)", "10G-SFP+-SR (兼容10G)"},
					CableTypes:   lcFibers,
				},
				{
					PartCategory: "aoc",
					Label:        "100GE DSFP AOC 有源光线缆",
					Rate:         "100G",
					OpticModels:  nil,
					CableTypes:   []string{"100GE DSFP AOC有源光线缆"},
				},
			},
		},
		{
			Code:           "OPTIC_QSFP56_200G",
			Name:           "100GE/200GE QSFP56 以太网光接口",
			Connector:      "QSFP56",
			DefaultRate:    "200G",
			SupportedRates: []string{"40G", "100G", "200G"},
			PortRole:       "uplink",
			DefaultPrefix:  "200GE1/0/",
			Description:    "CloudEngine 200GE QSFP56高速光接口，兼容40GE QSFP+与100GE QSFP28光模块、DAC及AOC。",
			SortOrder:      75,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "200GE QSFP56光模块 + 光纤",
					Rate:         "200G",
					OpticModels:  []string{"200G-QSFP56-SR4 (MPO多模)", "200G-QSFP56-FR4 (LC单模2km)", "100G-QSFP28-SR4 (兼容100G多模)", "100G-QSFP28-LR4 (兼容100G单模)"},
					CableTypes:   mpoFibers,
				},
				{
					PartCategory: "dac",
					Label:        "QSFP56 / QSFP28 高速电缆 (DAC)",
					Rate:         "200G",
					OpticModels:  nil,
					CableTypes:   []string{"QSFP56高速电缆(DAC)", "QSFP28高速电缆(DAC)"},
				},
				{
					PartCategory: "aoc",
					Label:        "QSFP56 / QSFP28 AOC 光线缆",
					Rate:         "200G",
					OpticModels:  nil,
					CableTypes:   []string{"QSFP56 AOC有源光线缆", "QSFP28 AOC有源光线缆"},
				},
			},
		},
		{
			Code:           "OPTIC_QSFP112_400G",
			Name:           "200GE/400GE QSFP112 以太网光接口",
			Connector:      "QSFP112",
			DefaultRate:    "400G",
			SupportedRates: []string{"100G", "200G", "400G"},
			PortRole:       "uplink",
			DefaultPrefix:  "400GE1/0/",
			Description:    "CloudEngine单波100G PAM4架构的QSFP112高速光接口，支持400GE/200GE/100GE互联。",
			SortOrder:      82,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "400GE/200GE QSFP112光模块 + 光纤",
					Rate:         "400G",
					OpticModels:  []string{"400G-QSFP112-SR4 (MPO多模)", "400G-QSFP112-DR4 (MPO单模500m)", "400G-QSFP112-FR4 (LC单模2km)", "200G-QSFP112-SR2 (MPO多模)"},
					CableTypes:   []string{"MPO-MPO OM4多模光纤(8/12芯)", "MPO-MPO OS2单模光纤", "LC-LC OS2单模双芯光纤"},
				},
				{
					PartCategory: "dac",
					Label:        "QSFP112 高速电缆 / AOC",
					Rate:         "400G",
					OpticModels:  nil,
					CableTypes:   []string{"QSFP112高速电缆(DAC)", "QSFP112 AOC有源光线缆"},
				},
			},
		},
		{
			Code:           "OPTIC_OSFP_800G",
			Name:           "800GE OSFP800 超高速以太网光接口",
			Connector:      "OSFP800",
			DefaultRate:    "800G",
			SupportedRates: []string{"200G", "400G", "800G"},
			PortRole:       "uplink",
			DefaultPrefix:  "800GE1/0/",
			Description:    "CloudEngine AI/智算网络800GE OSFP800超高速光接口，支持800GE光模块（可1分4拆分为4×200GE）。",
			SortOrder:      84,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "800GE OSFP800光模块 + 光纤",
					Rate:         "800G",
					OpticModels:  []string{"800G-OSFP800-2VR4 (MPO多模)", "800G-OSFP800-2SR4 (MPO多模)", "800G-OSFP800-2DR4 (MPO单模500m)", "800G-OSFP800-2FR4 (LC单模2km)"},
					CableTypes:   []string{"MPO-MPO OM4多模光纤(16芯/双8芯)", "MPO-MPO OS2单模光纤"},
				},
			},
		},
		{
			Code:           "OPTIC_CFP2_PEN",
			Name:           "160G/40G CFP2 超融合光接口",
			Connector:      "CFP2",
			DefaultRate:    "160G",
			SupportedRates: []string{"40G", "160G"},
			PortRole:       "service",
			DefaultPrefix:  "CFP2-1/0/",
			Description:    "S6730-H6FX4Y2CZ-V2等超融合交换机CFP2 PEN中心光接口，单个CFP2口可提供16个10GE/2.5GE通道。",
			SortOrder:      85,
			AllowedParts: []model.AllowedPartOption{
				{
					PartCategory: "optic_fiber",
					Label:        "PEN中心CFP2光模块 + 单模光纤",
					Rate:         "160G",
					OpticModels:  []string{"CFP2-PEN-160G (PEN中心光模块)"},
					CableTypes:   []string{"LC-LC OS2单模双芯光纤"},
				},
			},
		},
		{
			Code:           "STACK_SFP_PLUS",
			Name:           "12GE SFP+ 专用堆叠接口",
			Connector:      "SFP+",
			DefaultRate:    "12G",
			SupportedRates: []string{"10G", "12G"},
			PortRole:       "stack",
			DefaultPrefix:  "Stack1/0/",
			Description:    "S5735-V2等盒式交换机专用免配置堆叠口，使用SFP+专用堆叠线缆时默认工作在12GE速率。",
			SortOrder:      88,
			AllowedParts: []model.AllowedPartOption{
				{PartCategory: "stack_cable", Label: "SFP+ 专用堆叠电缆 (12G)", Rate: "12G", OpticModels: nil, CableTypes: []string{"SFP+专用堆叠电缆"}},
				{PartCategory: "dac", Label: "SFP+ 高速电缆 (DAC)", Rate: "10G", OpticModels: nil, CableTypes: []string{"SFP+高速电缆(DAC)"}},
			},
		},
		{
			Code:           "MGMT_ETH_RJ45",
			Name:           "ETH 带外管理接口",
			Connector:      "RJ45",
			DefaultRate:    "1G",
			SupportedRates: []string{"1G"},
			PortRole:       "mgmt",
			DefaultPrefix:  "ETH",
			Description:    "参考S6730规范：带外管理以太网电接口(ETH / MEth0/0/0)，用于连接带外管理交换机或网管终端。",
			SortOrder:      90,
			AllowedParts: []model.AllowedPartOption{
				{PartCategory: "rj45_cable", Label: "ETH管理电口 + 网线", Rate: "1G", OpticModels: nil, CableTypes: ethCables},
			},
		},
		{
			Code:           "CONSOLE_USB",
			Name:           "USB Console 管理接口",
			Connector:      "USB",
			DefaultRate:    "Console",
			SupportedRates: []string{"Console"},
			PortRole:       "console",
			DefaultPrefix:  "Console",
			Description:    "采用USB连接器的Console接口，使用USB Console线缆连接管理终端。",
			SortOrder:      101,
			AllowedParts: []model.AllowedPartOption{
				{PartCategory: "console_cable", Label: "USB Console线缆", Rate: "Console", CableTypes: []string{"USB Console线缆"}},
			},
		},
		{
			Code:           "CONSOLE_RJ45",
			Name:           "Console 串口管理接口",
			Connector:      "RJ45",
			DefaultRate:    "Console",
			SupportedRates: []string{"Console"},
			PortRole:       "console",
			DefaultPrefix:  "Console",
			Description:    "参考S6730规范：连接控制台或串口服务器的Console通信接口。",
			SortOrder:      100,
			AllowedParts: []model.AllowedPartOption{
				{PartCategory: "console_cable", Label: "Console口 + Console通信线缆", Rate: "Console", OpticModels: nil, CableTypes: []string{"Console通信线缆"}},
			},
		},
	}
}

func builtinDeviceTemplates(now string) []model.DeviceTemplate {
	mgmtGroup := model.PortGroupDef{
		GroupName: "ETH管理接口", InterfaceSpecCode: "MGMT_ETH_RJ45", Connector: "RJ45",
		DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "ETH", StartIndex: 0, Count: 1, NoIndex: true, PortRole: "mgmt",
	}
	consoleGroup := model.PortGroupDef{
		GroupName: "Console接口", InterfaceSpecCode: "CONSOLE_RJ45", Connector: "RJ45",
		DefaultRate: "Console", SupportedRates: []string{"Console"}, Prefix: "Console", StartIndex: 0, Count: 1, NoIndex: true, PortRole: "console",
	}

	base := []model.DeviceTemplate{
		{
			ID:          "builtin_sw_24ge_4sfp",
			Vendor:      "Generic",
			Category:    "Switch",
			FormFactor:  "fixed",
			Model:       "SW-24T4S (24口千兆电+4千兆光)",
			DisplayName: "24×GE电口 + 4×GE光口交换机",
			UHeight:     1,
			IconType:    "switch_fixed",
			Remark:      "内置通用样板：24个千兆RJ45电口 + 4个千兆eSFP光口",
			PortGroups: []model.PortGroupDef{
				{GroupName: "千兆业务电口", InterfaceSpecCode: "ETH_RJ45_1G", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "GE1/0/", StartIndex: 1, Count: 24, PortRole: "service"},
				{GroupName: "千兆上联光口", InterfaceSpecCode: "OPTIC_ESFP_1G", Connector: "eSFP", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "GE1/0/", StartIndex: 25, Count: 4, PortRole: "uplink"},
				consoleGroup,
			},
		},
		{
			ID:          "builtin_sw_24ge_4x",
			Vendor:      "Generic",
			Category:    "Switch",
			FormFactor:  "fixed",
			Model:       "SW-24T4X (24口千兆电+4万兆光)",
			DisplayName: "24×GE电口 + 4×10GE SFP+光口交换机",
			UHeight:     1,
			IconType:    "switch_fixed",
			Remark:      "内置通用样板：24个千兆电口 + 4个万兆SFP+上联光口",
			PortGroups: []model.PortGroupDef{
				{GroupName: "千兆业务电口", InterfaceSpecCode: "ETH_RJ45_1G", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "GE1/0/", StartIndex: 1, Count: 24, PortRole: "service"},
				{GroupName: "万兆上联光口", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "2.5G", "10G"}, Prefix: "10GE1/0/", StartIndex: 1, Count: 4, PortRole: "uplink"},
				mgmtGroup,
				consoleGroup,
			},
		},
		{
			ID:          "builtin_sw_48ge_4x",
			Vendor:      "Generic",
			Category:    "Switch",
			FormFactor:  "fixed",
			Model:       "SW-48T4X (48口千兆电+4万兆光)",
			DisplayName: "48×GE电口 + 4×10GE SFP+光口交换机",
			UHeight:     1,
			IconType:    "switch_fixed",
			Remark:      "内置通用样板：48个千兆电口 + 4个万兆SFP+上联光口",
			PortGroups: []model.PortGroupDef{
				{GroupName: "千兆业务电口", InterfaceSpecCode: "ETH_RJ45_1G", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "GE1/0/", StartIndex: 1, Count: 48, PortRole: "service"},
				{GroupName: "万兆上联光口", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "2.5G", "10G"}, Prefix: "10GE1/0/", StartIndex: 1, Count: 4, PortRole: "uplink"},
				mgmtGroup,
				consoleGroup,
			},
		},
		{
			ID:          "builtin_sw_24x_6c",
			Vendor:      "Generic",
			Category:    "Switch",
			FormFactor:  "fixed",
			Model:       "SW-24X6C (24口万兆光+6口40/100G光)",
			DisplayName: "24×10GE SFP+ + 6×40/100GE QSFP28交换机",
			UHeight:     1,
			IconType:    "switch_fixed",
			Remark:      "内置通用样板：24个万兆SFP+光口 + 6个40G/100G QSFP28上联光口",
			PortGroups: []model.PortGroupDef{
				{GroupName: "10GE SFP+光口", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "2.5G", "10G"}, Prefix: "10GE1/0/", StartIndex: 1, Count: 24, PortRole: "service"},
				{GroupName: "40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE1/0/", StartIndex: 1, Count: 6, PortRole: "uplink"},
				mgmtGroup,
				consoleGroup,
			},
		},
		{
			ID:          "builtin_sw_48y_8c",
			Vendor:      "Generic",
			Category:    "Switch",
			FormFactor:  "fixed",
			Model:       "SW-48Y8C (48口25G光+8口100G光)",
			DisplayName: "48×25GE SFP28 + 8×100GE QSFP28 数据中心TOR交换机",
			UHeight:     1,
			IconType:    "switch_fixed",
			Remark:      "内置数据中心TOR交换机样板：48个25G SFP28光口 + 8个100G QSFP28上联口",
			PortGroups: []model.PortGroupDef{
				{GroupName: "25GE业务光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "25G", SupportedRates: []string{"10G", "25G"}, Prefix: "25GE1/0/", StartIndex: 1, Count: 48, PortRole: "service"},
				{GroupName: "100GE上联光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE1/0/", StartIndex: 1, Count: 8, PortRole: "uplink"},
				mgmtGroup,
				consoleGroup,
			},
		},
		{
			ID:          "builtin_chassis_4slot",
			Vendor:      "Generic",
			Category:    "Switch",
			FormFactor:  "chassis",
			Model:       "Chassis-SW-4Slot (4业务槽位框式交换机)",
			DisplayName: "4槽位模块化框式核心交换机",
			UHeight:     8,
			IconType:    "switch_chassis",
			Remark:      "通用4业务槽位框式交换机样板，添加至项目后请先配置各槽位板卡再放入拓扑",
			PortGroups:  []model.PortGroupDef{mgmtGroup, consoleGroup},
			ChassisSlots: model.ChassisSlotsSpec{
				LPUSlots: []string{"1", "2", "3", "4"},
				MPUSlots: []string{"5", "6"},
			},
		},
		{
			ID:          "builtin_chassis_8slot",
			Vendor:      "Generic",
			Category:    "Switch",
			FormFactor:  "chassis",
			Model:       "Chassis-SW-8Slot (8业务槽位框式交换机)",
			DisplayName: "8槽位模块化框式核心交换机",
			UHeight:     14,
			IconType:    "switch_chassis",
			Remark:      "通用8业务槽位框式核心交换机样板，添加至项目后请先配置各槽位板卡再放入拓扑",
			PortGroups:  []model.PortGroupDef{mgmtGroup, consoleGroup},
			ChassisSlots: model.ChassisSlotsSpec{
				LPUSlots: []string{"1", "2", "3", "4", "5", "6", "7", "8"},
				MPUSlots: []string{"9", "10"},
			},
		},
		{
			ID:          "builtin_fw_8ge_4x",
			Vendor:      "Huawei",
			Category:    "Firewall",
			FormFactor:  "fixed",
			Model:       "USG-8T4X (8千兆电+4万兆光防火墙)",
			DisplayName: "标准1U下一代防火墙 (8×GE电 + 4×10GE光)",
			UHeight:     1,
			IconType:    "firewall",
			Remark:      "内置安全防火墙样板，更多接口形态可在设备中心克隆自定义",
			PortGroups: []model.PortGroupDef{
				{GroupName: "千兆业务电口", InterfaceSpecCode: "ETH_RJ45_1G", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "GE1/0/", StartIndex: 1, Count: 8, PortRole: "service"},
				{GroupName: "万兆业务光口", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "10G"}, Prefix: "10GE1/0/", StartIndex: 1, Count: 4, PortRole: "service"},
				mgmtGroup,
				consoleGroup,
			},
		},
		{
			ID:          "builtin_rt_4ge_4x",
			Vendor:      "Huawei",
			Category:    "Router",
			FormFactor:  "fixed",
			Model:       "RT-4T4X (4千兆电+4万兆光路由器)",
			DisplayName: "标准2U企业出口路由器 (4×GE电 + 4×10GE光)",
			UHeight:     2,
			IconType:    "router",
			Remark:      "内置出口路由器样板",
			PortGroups: []model.PortGroupDef{
				{GroupName: "千兆WAN/LAN电口", InterfaceSpecCode: "ETH_RJ45_1G", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "GE0/0/", StartIndex: 1, Count: 4, PortRole: "service"},
				{GroupName: "万兆WAN/LAN光口", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "10G"}, Prefix: "10GE0/0/", StartIndex: 1, Count: 4, PortRole: "service"},
				mgmtGroup,
				consoleGroup,
			},
		},
		{
			ID:          "builtin_srv_2u_port1_9",
			Vendor:      "Generic",
			Category:    "Server",
			FormFactor:  "fixed",
			Model:       "2U通用机架服务器 (port1-9)",
			DisplayName: "2U通用服务器 (LAN port1~port9 + 独立 meth 管理口)",
			UHeight:     2,
			IconType:    "server",
			Remark:      "2U通用机架服务器，port1~port9 为千兆RJ45 LAN业务电口（从 port1 开始），另有独立RJ45管理口 meth，不占用LAN端口编号",
			PortGroups: []model.PortGroupDef{
				{GroupName: "服务器千兆LAN业务电口(port1-9)", InterfaceSpecCode: "ETH_RJ45_1G", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "port", StartIndex: 1, Count: 9, PortRole: "service"},
				{GroupName: "服务器独立管理电口(meth)", InterfaceSpecCode: "MGMT_ETH_RJ45", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "meth", StartIndex: 0, Count: 1, NoIndex: true, PortRole: "mgmt"},
			},
		},
		{
			ID:          "builtin_srv_1u_port1_9",
			Vendor:      "Generic",
			Category:    "Server",
			FormFactor:  "fixed",
			Model:       "1U通用机架服务器 (port1-9)",
			DisplayName: "1U通用服务器 (LAN port1~port9 + 独立 meth 管理口)",
			UHeight:     1,
			PowerW:      380,
			WeightKg:    14.5,
			IconType:    "server",
			Remark:      "1U通用机架服务器，port1~port9 为千兆RJ45 LAN业务电口（从 port1 开始），另有独立RJ45管理口 meth，不占用LAN端口编号",
			PortGroups: []model.PortGroupDef{
				{GroupName: "服务器千兆LAN业务电口(port1-9)", InterfaceSpecCode: "ETH_RJ45_1G", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "port", StartIndex: 1, Count: 9, PortRole: "service"},
				{GroupName: "服务器独立管理电口(meth)", InterfaceSpecCode: "MGMT_ETH_RJ45", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "meth", StartIndex: 0, Count: 1, NoIndex: true, PortRole: "mgmt"},
			},
		},
		// E2: Builtin zero-port rack accessory placeholders
		{
			ID:          "builtin_acc_cable_mgr_1u",
			Vendor:      "Generic",
			Category:    "Accessory",
			FormFactor:  "fixed",
			Model:       "1U水平理线器",
			DisplayName: "1U 机柜标准金属水平理线架",
			UHeight:     1,
			PowerW:      0,
			WeightKg:    1.2,
			IconType:    "accessory",
			Remark:      "机柜占位附件：不占物理连线端口，计入机柜 U 位与附件采购清单",
			PortGroups:  []model.PortGroupDef{},
		},
		{
			ID:          "builtin_acc_odf_24",
			Vendor:      "Generic",
			Category:    "Accessory",
			FormFactor:  "fixed",
			Model:       "1U 24口ODF光纤配线架",
			DisplayName: "1U 机架式 24芯 LC 双工 ODF 配线单元",
			UHeight:     1,
			PowerW:      0,
			WeightKg:    2.5,
			IconType:    "accessory",
			Remark:      "机柜占位附件：光纤配线架占位",
			PortGroups:  []model.PortGroupDef{},
		},
		{
			ID:          "builtin_acc_patch_24",
			Vendor:      "Generic",
			Category:    "Accessory",
			FormFactor:  "fixed",
			Model:       "1U 24口铜缆配线架",
			DisplayName: "1U 24口 Cat6A 屏蔽网络配线架",
			UHeight:     1,
			PowerW:      0,
			WeightKg:    2.0,
			IconType:    "accessory",
			Remark:      "机柜占位附件：网线配线架占位",
			PortGroups:  []model.PortGroupDef{},
		},
		{
			ID:          "builtin_acc_pdu_1u",
			Vendor:      "Generic",
			Category:    "Accessory",
			FormFactor:  "fixed",
			Model:       "1U机柜PDU电源分配单元",
			DisplayName: "1U 8位国标防雷机架式 PDU",
			UHeight:     1,
			PowerW:      0,
			WeightKg:    3.0,
			IconType:    "accessory",
			Remark:      "机柜占位附件：机柜横向安装 PDU",
			PortGroups:  []model.PortGroupDef{},
		},
		{
			ID:          "builtin_acc_blank_1u",
			Vendor:      "Generic",
			Category:    "Accessory",
			FormFactor:  "fixed",
			Model:       "1U机柜盲板/预留位",
			DisplayName: "1U 挡风盲板 / 扩容预留 U 位",
			UHeight:     1,
			PowerW:      0,
			WeightKg:    0.8,
			IconType:    "accessory",
			Remark:      "机柜占位附件：冷热通道封堵或预留空位",
			PortGroups:  []model.PortGroupDef{},
		},
	}
	all := append(base, builtinHuaweiSwitches()...)
	return append(all, builtinHuaweiCESwitches()...)
}

func resolveTemplatePowerWeight(t model.DeviceTemplate) (float64, float64) {
	if t.PowerW > 0 || t.WeightKg > 0 {
		return t.PowerW, t.WeightKg
	}
	switch {
	case t.Category == "Accessory":
		return 0, 1.5
	case t.FormFactor == "chassis":
		return 1800, 65.0
	case t.Category == "Firewall":
		return 180, 7.5
	case t.Category == "Router":
		return 220, 8.5
	case t.Category == "Server":
		return 550, 22.0
	case t.Category == "Storage":
		return 650, 28.0
	case len(t.PortGroups) > 0 && t.UHeight >= 2:
		return 320, 11.0
	default:
		// Typical 1U fixed switch: distinguish high-speed data center models by port group rates
		for _, pg := range t.PortGroups {
			if pg.DefaultRate == "100G" || pg.DefaultRate == "400G" || pg.DefaultRate == "25G" {
				return 240, 8.5
			}
		}
		return 65, 4.5
	}
}

func builtinLinecardTemplates(now string) []model.LinecardTemplate {
	return []model.LinecardTemplate{
		{
			ID:        "builtin_card_48ge_rj45",
			Vendor:    "Generic",
			CardModel: "LPU-48GE-RJ45 (48口千兆电接口板)",
			CardDesc:  "48端口10/100/1000M RJ45电接口业务线卡",
			PortGroups: []model.PortGroupDef{
				{GroupName: "48口千兆电口", InterfaceSpecCode: "ETH_RJ45_1G", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "GE{slot}/0/", StartIndex: 1, Count: 48, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_card_48x_sfp_plus",
			Vendor:    "Generic",
			CardModel: "LPU-48X-SFP+ (48口10GE万兆光接口板)",
			CardDesc:  "48端口10GE SFP+以太网光接口业务线卡",
			PortGroups: []model.PortGroupDef{
				{GroupName: "48口10GE光口", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "2.5G", "10G"}, Prefix: "10GE{slot}/0/", StartIndex: 1, Count: 48, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_card_24y_sfp28",
			Vendor:    "Generic",
			CardModel: "LPU-24Y-SFP28 (24口25GE光接口板)",
			CardDesc:  "24端口25GE SFP28以太网光接口业务线卡",
			PortGroups: []model.PortGroupDef{
				{GroupName: "24口25GE光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "25G", SupportedRates: []string{"10G", "25G"}, Prefix: "25GE{slot}/0/", StartIndex: 1, Count: 24, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_card_36c_qsfp28",
			Vendor:    "Generic",
			CardModel: "LPU-36C-QSFP28 (36口40/100GE光接口板)",
			CardDesc:  "36端口40GE/100GE QSFP28高密核心业务线卡",
			PortGroups: []model.PortGroupDef{
				{GroupName: "36口40/100GE光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 36, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_s7x08000",
			Vendor:    "Huawei",
			CardModel: "S7X08000 (8×10GE SFP+插卡)",
			CardDesc:  "8接口10GE SFP+或2接口25GE SFP28光接口后插卡(仅1/2口支持25GE)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "1~2口10/25GE光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "10G", SupportedRates: []string{"1G", "10G", "25G"}, Prefix: "10GE{slot}/0/", StartIndex: 1, Count: 2, PortRole: "service"},
				{GroupName: "3~8口10GE SFP+光口", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "10G"}, Prefix: "10GE{slot}/0/", StartIndex: 3, Count: 6, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_s7c02000",
			Vendor:    "Huawei",
			CardModel: "S7C02000 (2×100GE QSFP28接口板)",
			CardDesc:  "2端口100GE QSFP28接口板(02313UBV)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "2口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 2, PortRole: "uplink"},
			},
		},
		{
			ID:        "builtin_huawei_card_hsic_x08s000",
			Vendor:    "Huawei",
			CardModel: "HSIC-X08S000 (8×10GE SFP+插卡)",
			CardDesc:  "8个万兆SFP+或4个25GE SFP28光接口插卡(仅1/2/3/4口支持25GE, 02314VYH)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "1~4口10/25GE光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "10G", SupportedRates: []string{"1G", "10G", "25G"}, Prefix: "10GE{slot}/0/", StartIndex: 1, Count: 4, PortRole: "service"},
				{GroupName: "5~8口10GE SFP+光口", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "10G"}, Prefix: "10GE{slot}/0/", StartIndex: 5, Count: 4, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_hsic_y08s000",
			Vendor:    "Huawei",
			CardModel: "HSIC-Y08S000 (8×25GE SFP28插卡)",
			CardDesc:  "8个25GE SFP28光接口插卡(02314VPG)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "8口25GE SFP28光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "25G", SupportedRates: []string{"1G", "10G", "25G"}, Prefix: "25GE{slot}/0/", StartIndex: 1, Count: 8, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_xsic_m26b000",
			Vendor:    "Huawei",
			CardModel: "XSIC-M26B000 (24×10GE电+2×100GE光插卡)",
			CardDesc:  "24个1000M/10GBASE-T以太网电口 + 2个100GE QSFP28光口插卡(03035KKW)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "24口1G/10G BASE-T电口", InterfaceSpecCode: "ETH_RJ45_MULTIGE", Connector: "RJ45", DefaultRate: "10G", SupportedRates: []string{"1G", "10G"}, Prefix: "10GE{slot}/0/", StartIndex: 1, Count: 24, PortRole: "service"},
				{GroupName: "2口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 2, PortRole: "uplink"},
			},
		},
		{
			ID:        "builtin_huawei_card_xsic_x26b000",
			Vendor:    "Huawei",
			CardModel: "XSIC-X26B000 (24×10GE光+2×100GE光插卡)",
			CardDesc:  "24个10GE SFP+光口 + 2个100GE QSFP28光口插卡(03035KKX)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "24口10GE SFP+光口", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "2.5G", "10G"}, Prefix: "10GE{slot}/0/", StartIndex: 1, Count: 24, PortRole: "service"},
				{GroupName: "2口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 2, PortRole: "uplink"},
			},
		},
		{
			ID:        "builtin_huawei_card_xsic_y26b000",
			Vendor:    "Huawei",
			CardModel: "XSIC-Y26B000 (24×25GE光+2×100GE光插卡)",
			CardDesc:  "24个25GE SFP28光口 + 2个100GE QSFP28光口插卡(03035KKY)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "24口25GE SFP28光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "25G", SupportedRates: []string{"1G", "2.5G", "10G", "25G"}, Prefix: "25GE{slot}/0/", StartIndex: 1, Count: 24, PortRole: "service"},
				{GroupName: "2口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 2, PortRole: "uplink"},
			},
		},
		{
			ID:        "builtin_huawei_card_xsic_l16q000",
			Vendor:    "Huawei",
			CardModel: "XSIC-L16Q000 (16×40GE QSFP+插卡)",
			CardDesc:  "16个40GE QSFP+光接口插卡(03035KLB)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "16口40GE QSFP+光口", InterfaceSpecCode: "OPTIC_QSFP_PLUS_40G", Connector: "QSFP+", DefaultRate: "40G", SupportedRates: []string{"40G"}, Prefix: "40GE{slot}/0/", StartIndex: 1, Count: 16, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_xsic_c10h000",
			Vendor:    "Huawei",
			CardModel: "XSIC-C10H000 (10×100GE QSFP28插卡)",
			CardDesc:  "10个100GE QSFP28光接口插卡(03035KLA)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "10口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 10, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_xsic_c16h000",
			Vendor:    "Huawei",
			CardModel: "XSIC-C16H000 (16×100GE QSFP28插卡)",
			CardDesc:  "16个100GE QSFP28光接口插卡(03035KLC)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "16口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 16, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_xsic_d12b000",
			Vendor:    "Huawei",
			CardModel: "XSIC-D12B000 (8×25GE+4×400GE插卡)",
			CardDesc:  "8个25GE SFP28光口 + 4个400GE QSFP-DD光口插卡(03035KLD/03035KLD-001)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "8口25GE SFP28光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "25G", SupportedRates: []string{"10G", "25G"}, Prefix: "25GE{slot}/0/", StartIndex: 1, Count: 8, PortRole: "service"},
				{GroupName: "4口400GE QSFP-DD光口", InterfaceSpecCode: "OPTIC_QSFPD_400G", Connector: "QSFP-DD", DefaultRate: "400G", SupportedRates: []string{"40G", "100G", "400G"}, Prefix: "400GE{slot}/0/", StartIndex: 1, Count: 4, PortRole: "uplink"},
			},
		},
		{
			ID:        "builtin_huawei_card_ce88_d24t2cq_h",
			Vendor:    "Huawei",
			CardModel: "CE88-D24T2CQ-H (24×10GE电+2×100GE光插卡)",
			CardDesc:  "CE8865: 24端口10GE Base-T电口 + 2端口100GE QSFP28光口接口卡(0302041922/0302071958)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "24口10GE Base-T电口", InterfaceSpecCode: "ETH_RJ45_10G", Connector: "RJ45", DefaultRate: "10G", SupportedRates: []string{"1G", "10G"}, Prefix: "10GE{slot}/0/", StartIndex: 1, Count: 24, PortRole: "service"},
				{GroupName: "2口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 2, PortRole: "uplink"},
			},
		},
		{
			ID:        "builtin_huawei_card_ce88_d24ys2cq_h",
			Vendor:    "Huawei",
			CardModel: "CE88-D24YS2CQ-H (24×25GE光+2×100GE光插卡)",
			CardDesc:  "CE8865: 24端口25GE SFP28光口 + 2端口100GE QSFP28光口接口卡(0302041923)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "24口25GE SFP28光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "25G", SupportedRates: []string{"1G", "10G", "25G"}, Prefix: "25GE{slot}/0/", StartIndex: 1, Count: 24, PortRole: "service"},
				{GroupName: "2口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 2, PortRole: "uplink"},
			},
		},
		{
			ID:        "builtin_huawei_card_ce88_san_d26f_h",
			Vendor:    "Huawei",
			CardModel: "CE88-SAN-D26F-H (24×25GE光+2×100GE光插卡)",
			CardDesc:  "CE8865-SAN: 24端口25GE SFP28光口 + 2端口100GE QSFP28光口接口卡(03035BWC)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "24口25GE SFP28光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "25G", SupportedRates: []string{"1G", "10G", "25G"}, Prefix: "25GE{slot}/0/", StartIndex: 1, Count: 24, PortRole: "service"},
				{GroupName: "2口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 2, PortRole: "uplink"},
			},
		},
		{
			ID:        "builtin_huawei_card_ce88_d10cq_h",
			Vendor:    "Huawei",
			CardModel: "CE88-D10CQ-H (10×100GE QSFP28插卡)",
			CardDesc:  "CE8865: 10端口100GE QSFP28光接口卡(0302050806)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "10口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 10, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_ce88_d16cq_h",
			Vendor:    "Huawei",
			CardModel: "CE88-D16CQ-H (16×100GE QSFP28插卡)",
			CardDesc:  "CE8865: 16端口100GE QSFP28光接口卡(0302041929)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "16口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 16, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_ce88_san_d16cq_h",
			Vendor:    "Huawei",
			CardModel: "CE88-SAN-D16CQ-H (16×100GE QSFP28插卡)",
			CardDesc:  "CE8865-SAN: 16端口100GE QSFP28光接口卡(03035BWB)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "16口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 16, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_ce98_d32cq_f",
			Vendor:    "Huawei",
			CardModel: "CE98-D32CQ-F (32×100GE QSFP28插卡)",
			CardDesc:  "CE9865: 32端口40GE/100GE QSFP28光接口卡(03035LSP)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "32口40/100GE QSFP28光口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "100G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE{slot}/0/", StartIndex: 1, Count: 32, PortRole: "service"},
			},
		},
		{
			ID:        "builtin_huawei_card_ce88_d8ys4dq_h",
			Vendor:    "Huawei",
			CardModel: "CE88-D8YS4DQ-H (8×25GE+4×400GE插卡)",
			CardDesc:  "CE8865: 8端口25GE SFP28光口 + 4端口400GE QSFP-DD光口接口卡(0302050807)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "8口25GE SFP28光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "25G", SupportedRates: []string{"10G", "25G"}, Prefix: "25GE{slot}/0/", StartIndex: 1, Count: 8, PortRole: "service"},
				{GroupName: "4口400GE QSFP-DD光口", InterfaceSpecCode: "OPTIC_QSFPD_400G", Connector: "QSFP-DD", DefaultRate: "400G", SupportedRates: []string{"40G", "100G", "200G", "400G"}, Prefix: "400GE{slot}/0/", StartIndex: 1, Count: 4, PortRole: "uplink"},
			},
		},
		{
			ID:        "builtin_huawei_card_ce88_san_d12f_h",
			Vendor:    "Huawei",
			CardModel: "CE88-SAN-D12F-H (8×25GE+4×400GE插卡)",
			CardDesc:  "CE8865-SAN: 8端口25GE SFP28光口 + 4端口400GE QSFP-DD光口接口卡(03036FUM)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "8口25GE SFP28光口", InterfaceSpecCode: "OPTIC_SFP28_25G", Connector: "SFP28", DefaultRate: "25G", SupportedRates: []string{"10G", "25G"}, Prefix: "25GE{slot}/0/", StartIndex: 1, Count: 8, PortRole: "service"},
				{GroupName: "4口400GE QSFP-DD光口", InterfaceSpecCode: "OPTIC_QSFPD_400G", Connector: "QSFP-DD", DefaultRate: "400G", SupportedRates: []string{"40G", "100G", "200G", "400G"}, Prefix: "400GE{slot}/0/", StartIndex: 1, Count: 4, PortRole: "uplink"},
			},
		},
		{
			ID:        "builtin_huawei_card_ce98_d8dq_f",
			Vendor:    "Huawei",
			CardModel: "CE98-D8DQ-F (8×400GE QSFP-DD插卡)",
			CardDesc:  "CE9865: 8端口400GE QSFP-DD光接口卡(03035LSN)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "8口400GE QSFP-DD光口", InterfaceSpecCode: "OPTIC_QSFPD_400G", Connector: "QSFP-DD", DefaultRate: "400G", SupportedRates: []string{"40G", "100G", "200G", "400G"}, Prefix: "400GE{slot}/0/", StartIndex: 1, Count: 8, PortRole: "service"},
			},
		},
	}
}
