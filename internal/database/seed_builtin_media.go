package database

import (
	"strings"

	"lingtopo/internal/model"
)

func builtinOpticModules(specs []model.InterfaceTypeDict) []model.OpticModuleDict {
	seen := make(map[string]bool)
	var out []model.OpticModuleDict

	add := func(m model.OpticModuleDict) {
		if m.Model == "" || seen[m.Model] {
			return
		}
		seen[m.Model] = true
		out = append(out, m)
	}

	for _, sp := range specs {
		for _, opt := range sp.AllowedParts {
			for _, rawModel := range opt.OpticModels {
				add(deriveOpticModuleFromSpec(rawModel, opt.Rate, sp.Connector))
			}
		}
	}

	// Supplement standard BiDi paired transceivers
	bidiPairs := []model.OpticModuleDict{
		{
			Model: "GE-SFP-BiDi-BX10-U (Tx1310/Rx1490)", Rate: "1G", Connector: "eSFP",
			FiberMode: "BiDi", FiberCores: 1, OpticalInterface: "LC", NominalDistance: "10km",
			InteropGroup: "1G-BIDI-TX1310-RX1490", PairGroup: "1G-BIDI-1310-1490", Remark: "千兆单纤双向光模块(上行端)",
		},
		{
			Model: "GE-SFP-BiDi-BX10-D (Tx1490/Rx1310)", Rate: "1G", Connector: "eSFP",
			FiberMode: "BiDi", FiberCores: 1, OpticalInterface: "LC", NominalDistance: "10km",
			InteropGroup: "1G-BIDI-TX1490-RX1310", PairGroup: "1G-BIDI-1310-1490", Remark: "千兆单纤双向光模块(下行端)",
		},
		{
			Model: "10G-SFP+-BiDi-BX10-U (Tx1270/Rx1330)", Rate: "10G", Connector: "SFP+",
			FiberMode: "BiDi", FiberCores: 1, OpticalInterface: "LC", NominalDistance: "10km",
			InteropGroup: "10G-BIDI-TX1270-RX1330", PairGroup: "10G-BIDI-1270-1330", Remark: "万兆单纤双向光模块(上行端)",
		},
		{
			Model: "10G-SFP+-BiDi-BX10-D (Tx1330/Rx1270)", Rate: "10G", Connector: "SFP+",
			FiberMode: "BiDi", FiberCores: 1, OpticalInterface: "LC", NominalDistance: "10km",
			InteropGroup: "10G-BIDI-TX1330-RX1270", PairGroup: "10G-BIDI-1270-1330", Remark: "万兆单纤双向光模块(下行端)",
		},
		{
			Model: "25G-SFP28-BiDi-BX10-U (Tx1270/Rx1330)", Rate: "25G", Connector: "SFP28",
			FiberMode: "BiDi", FiberCores: 1, OpticalInterface: "LC", NominalDistance: "10km",
			InteropGroup: "25G-BIDI-TX1270-RX1330", PairGroup: "25G-BIDI-1270-1330", Remark: "25G单纤双向光模块(上行端)",
		},
		{
			Model: "25G-SFP28-BiDi-BX10-D (Tx1330/Rx1270)", Rate: "25G", Connector: "SFP28",
			FiberMode: "BiDi", FiberCores: 1, OpticalInterface: "LC", NominalDistance: "10km",
			InteropGroup: "25G-BIDI-TX1330-RX1270", PairGroup: "25G-BIDI-1270-1330", Remark: "25G单纤双向光模块(下行端)",
		},
	}
	for _, b := range bidiPairs {
		add(b)
	}

	return out
}

func deriveOpticModuleFromSpec(rawModel, fallbackRate, fallbackConn string) model.OpticModuleDict {
	u := strings.ToUpper(rawModel)
	rate := fallbackRate
	switch {
	case strings.HasPrefix(u, "800G-"):
		rate = "800G"
	case strings.HasPrefix(u, "400G-"):
		rate = "400G"
	case strings.HasPrefix(u, "200G-"):
		rate = "200G"
	case strings.Contains(u, "160G"):
		rate = "160G"
	case strings.HasPrefix(u, "100G-"):
		rate = "100G"
	case strings.HasPrefix(u, "50G-"):
		rate = "50G"
	case strings.HasPrefix(u, "40G-"):
		rate = "40G"
	case strings.HasPrefix(u, "25G-"):
		rate = "25G"
	case strings.HasPrefix(u, "10G-"):
		rate = "10G"
	case strings.HasPrefix(u, "2.5G-"):
		rate = "2.5G"
	case strings.HasPrefix(u, "GE-"):
		rate = "1G"
	}

	conn := fallbackConn
	switch {
	case strings.Contains(u, "OSFP800"):
		conn = "OSFP800"
	case strings.Contains(u, "QSFP-DD"):
		conn = "QSFP-DD"
	case strings.Contains(u, "QSFP112"):
		conn = "QSFP112"
	case strings.Contains(u, "QSFP56"):
		conn = "QSFP56"
	case strings.Contains(u, "QSFP28"):
		conn = "QSFP28"
	case strings.Contains(u, "QSFP+"):
		conn = "QSFP+"
	case strings.Contains(u, "DSFP"):
		conn = "DSFP"
	case strings.Contains(u, "SFP56"):
		conn = "SFP56"
	case strings.Contains(u, "SFP28"):
		conn = "SFP28"
	case strings.Contains(u, "SFP+"):
		conn = "SFP+"
	case strings.Contains(u, "ESFP"):
		conn = "eSFP"
	case strings.Contains(u, "CFP2"):
		conn = "CFP2"
	case strings.Contains(u, "SFP"):
		conn = "SFP"
	}

	m := model.OpticModuleDict{
		Model:            rawModel,
		Rate:             rate,
		Connector:        conn,
		FiberMode:        "MM",
		FiberCores:       2,
		OpticalInterface: "LC",
		NominalDistance:  "300m",
		InteropGroup:     rate + "-SR",
		IsBuiltin:        true,
	}

	switch {
	case strings.Contains(u, "COPPER") || strings.Contains(rawModel, "光电"):
		m.FiberMode = "Copper"
		m.FiberCores = 0
		m.OpticalInterface = "RJ45"
		m.NominalDistance = "100m"
		m.InteropGroup = rate + "-COPPER"
	case strings.Contains(u, "SR8"):
		m.FiberMode = "MM"
		m.FiberCores = 16
		m.OpticalInterface = "MPO-16"
		m.NominalDistance = "100m"
		m.InteropGroup = rate + "-SR8"
	case strings.Contains(u, "2VR4") || strings.Contains(u, "2SR4"):
		m.FiberMode = "MM"
		m.FiberCores = 16
		m.OpticalInterface = "MPO-16"
		m.NominalDistance = "100m"
		m.InteropGroup = rate + "-2SR4"
	case strings.Contains(u, "2DR4"):
		m.FiberMode = "SM"
		m.FiberCores = 16
		m.OpticalInterface = "MPO-16"
		m.NominalDistance = "500m"
		m.InteropGroup = rate + "-2DR4"
	case strings.Contains(u, "2FR4"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "2km"
		m.InteropGroup = rate + "-2FR4"
	case strings.Contains(u, "ESR4"):
		m.FiberMode = "MM"
		m.FiberCores = 12
		m.OpticalInterface = "MPO-12"
		m.NominalDistance = "300m"
		m.InteropGroup = rate + "-SR4"
	case strings.Contains(u, "SR4"):
		m.FiberMode = "MM"
		m.FiberCores = 12
		m.OpticalInterface = "MPO-12"
		m.NominalDistance = "100m"
		m.InteropGroup = rate + "-SR4"
	case strings.Contains(u, "DR4"):
		m.FiberMode = "SM"
		m.FiberCores = 12
		m.OpticalInterface = "MPO-12"
		m.NominalDistance = "500m"
		m.InteropGroup = rate + "-DR4"
	case strings.Contains(u, "SR2"):
		m.FiberMode = "MM"
		if conn == "DSFP" {
			m.FiberCores = 2
			m.OpticalInterface = "LC"
		} else {
			m.FiberCores = 12
			m.OpticalInterface = "MPO-12"
		}
		m.NominalDistance = "100m"
		m.InteropGroup = rate + "-SR2"
	case strings.Contains(u, "CWDM4"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "2km"
		m.InteropGroup = rate + "-CWDM4"
	case strings.Contains(u, "FR4"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "2km"
		m.InteropGroup = rate + "-FR4"
	case strings.Contains(u, "LR4"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "10km"
		m.InteropGroup = rate + "-LR4"
	case strings.Contains(u, "ER4"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "40km"
		m.InteropGroup = rate + "-ER4"
	case strings.Contains(u, "LX4"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "2km"
		m.InteropGroup = rate + "-LX4"
	case strings.Contains(u, "CFP2-PEN"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "10km"
		m.InteropGroup = "160G-PEN"
	case strings.Contains(u, "CWDM"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "40km"
		m.InteropGroup = rate + "-CWDM"
	case strings.Contains(u, "DWDM"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "80km"
		m.InteropGroup = rate + "-DWDM"
	case strings.Contains(u, "-ZR"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "80km"
		m.InteropGroup = rate + "-ZR"
	case strings.Contains(u, "-ER"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "40km"
		m.InteropGroup = rate + "-ER"
	case strings.Contains(u, "LH40"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "40km"
		m.InteropGroup = rate + "-LH40"
	case strings.Contains(u, "-DR"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "500m"
		m.InteropGroup = rate + "-DR"
	case strings.Contains(u, "-LR") || strings.Contains(u, "-LX") || strings.Contains(u, "SM1310") || strings.Contains(rawModel, "单模"):
		m.FiberMode = "SM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "10km"
		m.InteropGroup = rate + "-LR"
	case strings.Contains(u, "-SX") || strings.Contains(u, "-SR") || strings.Contains(u, "MM850") || strings.Contains(rawModel, "多模"):
		m.FiberMode = "MM"
		m.FiberCores = 2
		m.OpticalInterface = "LC"
		m.NominalDistance = "300m"
		m.InteropGroup = rate + "-SR"
	}

	return m
}

func builtinFiberTypes() []model.FiberTypeDict {
	return []model.FiberTypeDict{
		{Name: "LC-LC OM3多模双芯光纤", FiberMode: "MM", FiberCores: 2, OpticalInterface: "LC", IsBuiltin: true, Remark: "常规多模LC双芯跳线(300m内)"},
		{Name: "LC-LC OM4多模双芯光纤", FiberMode: "MM", FiberCores: 2, OpticalInterface: "LC", IsBuiltin: true, Remark: "高性能多模LC双芯跳线"},
		{Name: "LC-LC OS2单模双芯光纤", FiberMode: "SM", FiberCores: 2, OpticalInterface: "LC", IsBuiltin: true, Remark: "单模LC双芯光纤(跨机房/长距)"},
		{Name: "LC-LC OS2单模单芯光纤(BiDi)", FiberMode: "SM", FiberCores: 1, OpticalInterface: "LC", IsBuiltin: true, Remark: "单模单芯光纤(配合BiDi单纤双向模块)"},
		{Name: "MPO-MPO OM3多模光纤(8/12芯)", FiberMode: "MM", FiberCores: 12, OpticalInterface: "MPO-12", IsBuiltin: true, Remark: "MPO-12并行多模跳线(SR4/eSR4)"},
		{Name: "MPO-MPO OM4多模光纤(8/12芯)", FiberMode: "MM", FiberCores: 12, OpticalInterface: "MPO-12", IsBuiltin: true, Remark: "MPO-12 OM4并行多模跳线(SR4/eSR4)"},
		{Name: "MPO-MPO OM4多模光纤(16/12芯)", FiberMode: "MM", FiberCores: 16, OpticalInterface: "MPO-16", IsBuiltin: true, Remark: "MPO-16并行多模跳线(400G SR8)"},
		{Name: "MPO-MPO OM4多模光纤(16芯/双8芯)", FiberMode: "MM", FiberCores: 16, OpticalInterface: "MPO-16", IsBuiltin: true, Remark: "MPO-16/双8芯OM4跳线(800G)"},
		{Name: "MPO-MPO OS2单模光纤", FiberMode: "SM", FiberCores: 12, OpticalInterface: "MPO-12", IsBuiltin: true, Remark: "MPO-12并行单模跳线(DR4)"},
		{Name: "MPO-MPO OS2单模光纤(16芯)", FiberMode: "SM", FiberCores: 16, OpticalInterface: "MPO-16", IsBuiltin: true, Remark: "MPO-16并行单模跳线(800G 2DR4)"},
		{Name: "Cat5e网线", FiberMode: "Copper", FiberCores: 0, OpticalInterface: "RJ45", IsBuiltin: true, Remark: "超五类双绞线"},
		{Name: "Cat6非屏蔽网线", FiberMode: "Copper", FiberCores: 0, OpticalInterface: "RJ45", IsBuiltin: true, Remark: "六类非屏蔽以太网线"},
		{Name: "Cat6A屏蔽网线", FiberMode: "Copper", FiberCores: 0, OpticalInterface: "RJ45", IsBuiltin: true, Remark: "超六类屏蔽网线(支持10GBASE-T)"},
		{Name: "SFP+高速电缆(DAC)", FiberMode: "DAC", FiberCores: 0, OpticalInterface: "DAC", IsBuiltin: true, Remark: "10G SFP+直连铜缆"},
		{Name: "SFP28高速电缆(DAC)", FiberMode: "DAC", FiberCores: 0, OpticalInterface: "DAC", IsBuiltin: true, Remark: "25G SFP28直连铜缆"},
		{Name: "QSFP+高速电缆(DAC)", FiberMode: "DAC", FiberCores: 0, OpticalInterface: "DAC", IsBuiltin: true, Remark: "40G QSFP+直连铜缆"},
		{Name: "QSFP28高速电缆(DAC)", FiberMode: "DAC", FiberCores: 0, OpticalInterface: "DAC", IsBuiltin: true, Remark: "100G QSFP28直连铜缆"},
		{Name: "QSFP56高速电缆(DAC)", FiberMode: "DAC", FiberCores: 0, OpticalInterface: "DAC", IsBuiltin: true, Remark: "200G QSFP56直连铜缆"},
		{Name: "QSFP112高速电缆(DAC)", FiberMode: "DAC", FiberCores: 0, OpticalInterface: "DAC", IsBuiltin: true, Remark: "400G QSFP112直连铜缆"},
		{Name: "QSFP-DD高速电缆(DAC)", FiberMode: "DAC", FiberCores: 0, OpticalInterface: "DAC", IsBuiltin: true, Remark: "400G QSFP-DD直连铜缆"},
		{Name: "SFP+ AOC有源光线缆", FiberMode: "AOC", FiberCores: 0, OpticalInterface: "AOC", IsBuiltin: true, Remark: "10G SFP+有源光缆"},
		{Name: "SFP28 AOC有源光线缆", FiberMode: "AOC", FiberCores: 0, OpticalInterface: "AOC", IsBuiltin: true, Remark: "25G SFP28有源光缆"},
		{Name: "100GE DSFP AOC有源光线缆", FiberMode: "AOC", FiberCores: 0, OpticalInterface: "AOC", IsBuiltin: true, Remark: "100G DSFP有源光缆"},
		{Name: "QSFP+ AOC有源光线缆", FiberMode: "AOC", FiberCores: 0, OpticalInterface: "AOC", IsBuiltin: true, Remark: "40G QSFP+有源光缆"},
		{Name: "QSFP28 AOC有源光线缆", FiberMode: "AOC", FiberCores: 0, OpticalInterface: "AOC", IsBuiltin: true, Remark: "100G QSFP28有源光缆"},
		{Name: "QSFP56 AOC有源光线缆", FiberMode: "AOC", FiberCores: 0, OpticalInterface: "AOC", IsBuiltin: true, Remark: "200G QSFP56有源光缆"},
		{Name: "QSFP112 AOC有源光线缆", FiberMode: "AOC", FiberCores: 0, OpticalInterface: "AOC", IsBuiltin: true, Remark: "400G QSFP112有源光缆"},
		{Name: "QSFP-DD AOC有源光线缆", FiberMode: "AOC", FiberCores: 0, OpticalInterface: "AOC", IsBuiltin: true, Remark: "400G QSFP-DD有源光缆"},
		{Name: "SFP+专用堆叠电缆", FiberMode: "Stack", FiberCores: 0, OpticalInterface: "Stack", IsBuiltin: true, Remark: "SFP+专用堆叠线"},
		{Name: "SFP28专用堆叠电缆", FiberMode: "Stack", FiberCores: 0, OpticalInterface: "Stack", IsBuiltin: true, Remark: "SFP28专用堆叠线"},
		{Name: "QSFP+专用堆叠电缆", FiberMode: "Stack", FiberCores: 0, OpticalInterface: "Stack", IsBuiltin: true, Remark: "QSFP+专用堆叠线"},
		{Name: "QSFP28专用堆叠电缆", FiberMode: "Stack", FiberCores: 0, OpticalInterface: "Stack", IsBuiltin: true, Remark: "QSFP28专用堆叠线"},
		{Name: "Console通信线缆", FiberMode: "Console", FiberCores: 0, OpticalInterface: "Console", IsBuiltin: true, Remark: "Console串口线"},
		{Name: "USB Console线缆", FiberMode: "Console", FiberCores: 0, OpticalInterface: "USB", IsBuiltin: true, Remark: "USB Console管理线缆"},
	}
}
