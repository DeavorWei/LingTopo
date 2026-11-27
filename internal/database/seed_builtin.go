package database

import (
	"database/sql"
	"encoding/json"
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
			allowed_parts_json=excluded.allowed_parts_json,
			sort_order=excluded.sort_order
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
	stmtTpl, err := tx.Prepare(`
		INSERT INTO device_templates (
			id, vendor, category, form_factor, model, display_name, u_height, icon_type,
			port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			vendor=excluded.vendor,
			category=excluded.category,
			form_factor=excluded.form_factor,
			model=excluded.model,
			display_name=excluded.display_name,
			u_height=excluded.u_height,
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
		pgJSON, _ := json.Marshal(t.PortGroups)
		csJSON, _ := json.Marshal(t.ChassisSlots)
		if _, err := stmtTpl.Exec(
			t.ID, t.Vendor, t.Category, t.FormFactor, t.Model, t.DisplayName,
			t.UHeight, t.IconType, string(pgJSON), string(csJSON), t.Remark, now, now,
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
		pgJSON, _ := json.Marshal(c.PortGroups)
		if _, err := stmtCard.Exec(c.ID, c.Vendor, c.CardModel, c.CardDesc, string(pgJSON), now); err != nil {
			return err
		}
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
			SupportedRates: []string{"10G", "25G"},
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
			SupportedRates: []string{"100G", "200G", "400G"},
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
					CableTypes:   []string{"MPO-MPO OM4多模光纤(16/12芯)", "LC-LC OS2单模双芯光纤"},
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

	return []model.DeviceTemplate{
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
			ID:          "builtin_huawei_s6730_h48x6c_tv2",
			Vendor:      "Huawei",
			Category:    "Switch",
			FormFactor:  "fixed",
			Model:       "S6730-H48X6C-TV2",
			DisplayName: "48×10GE SFP+ + 6×40/100GE QSFP28 万兆核心/汇聚交换机",
			UHeight:     1,
			IconType:    "switch_fixed",
			Remark:      "华为V600R025C00产品文档标杆样板(02354NGT)：48个10GE SFP+光口 + 6个40GE/100GE QSFP28光口(缺省40GE，License可升100GE) + 1个ETH管理口 + 1个Console口",
			PortGroups: []model.PortGroupDef{
				{GroupName: "10GE SFP+以太网光接口", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "2.5G", "10G"}, Prefix: "10GE1/0/", StartIndex: 1, Count: 48, PortRole: "service"},
				{GroupName: "40GE/100GE QSFP28以太网光接口", InterfaceSpecCode: "OPTIC_QSFP28_40_100G", Connector: "QSFP28", DefaultRate: "40G", SupportedRates: []string{"40G", "100G"}, Prefix: "100GE1/0/", StartIndex: 1, Count: 6, PortRole: "uplink"},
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
			DisplayName: "2U通用服务器 (默认 port1~port9)",
			UHeight:     2,
			IconType:    "server",
			Remark:      "默认按 port1~port9 编排端口(支持万兆/千兆光模块、光电模块、DAC等，也可在设备中心克隆自定义电口服务器)",
			PortGroups: []model.PortGroupDef{
				{GroupName: "服务器默认端口组(port1-9)", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "2.5G", "10G"}, Prefix: "port", StartIndex: 1, Count: 9, PortRole: "service"},
			},
		},
		{
			ID:          "builtin_srv_1u_port1_9",
			Vendor:      "Generic",
			Category:    "Server",
			FormFactor:  "fixed",
			Model:       "1U通用机架服务器 (port1-9)",
			DisplayName: "1U通用服务器 (默认 port1~port9)",
			UHeight:     1,
			IconType:    "server",
			Remark:      "1U通用机架服务器，默认按 port1~port9 编排端口",
			PortGroups: []model.PortGroupDef{
				{GroupName: "服务器默认端口组(port1-9)", InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "2.5G", "10G"}, Prefix: "port", StartIndex: 1, Count: 9, PortRole: "service"},
			},
		},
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
	}
}
