package database

import "lingtopo/internal/model"

// builtinPortAliases returns multi-vendor CLI interface name prefix aliases normalized to canonical LingTopo prefixes (B7).
func builtinPortAliases() []model.PortAliasDict {
	return []model.PortAliasDict{
		// Huawei
		{Alias: "XGigabitEthernet", Canonical: "10GE", Vendor: "Huawei", IsBuiltin: true, Remark: "华为 10GE 万兆接口全称"},
		{Alias: "GigabitEthernet", Canonical: "GE", Vendor: "Huawei", IsBuiltin: true, Remark: "千兆以太网接口全称 (通用)"},
		{Alias: "MultiGE", Canonical: "MGE", Vendor: "Huawei", IsBuiltin: true, Remark: "多速率电接口 (2.5G/5G/10G)"},
		{Alias: "MEth", Canonical: "ETH", Vendor: "Huawei", IsBuiltin: true, Remark: "华为管理网口前缀"},
		{Alias: "Eth-Mgmt", Canonical: "ETH", Vendor: "Huawei", IsBuiltin: true, Remark: "管理网口别名"},

		// H3C
		{Alias: "Ten-GigabitEthernet", Canonical: "10GE", Vendor: "H3C", IsBuiltin: true, Remark: "H3C 10GE 万兆接口全称"},
		{Alias: "Twenty-FiveGigE", Canonical: "25GE", Vendor: "H3C", IsBuiltin: true, Remark: "H3C 25GE 接口全称"},
		{Alias: "FortyGigE", Canonical: "40GE", Vendor: "H3C", IsBuiltin: true, Remark: "H3C 40GE 接口全称"},
		{Alias: "HundredGigE", Canonical: "100GE", Vendor: "H3C", IsBuiltin: true, Remark: "H3C 100GE 接口全称"},
		{Alias: "TwoHundredGigE", Canonical: "200GE", Vendor: "H3C", IsBuiltin: true, Remark: "H3C 200GE 接口全称"},
		{Alias: "FourHundredGigE", Canonical: "400GE", Vendor: "H3C", IsBuiltin: true, Remark: "H3C 400GE 接口全称"},
		{Alias: "XGE", Canonical: "10GE", Vendor: "H3C", IsBuiltin: true, Remark: "H3C 万兆简写"},
		{Alias: "FGE", Canonical: "40GE", Vendor: "H3C", IsBuiltin: true, Remark: "H3C 40G简写"},
		{Alias: "HGE", Canonical: "100GE", Vendor: "H3C", IsBuiltin: true, Remark: "H3C 100G简写"},
		{Alias: "M-GigabitEthernet", Canonical: "ETH", Vendor: "H3C", IsBuiltin: true, Remark: "H3C 带外管理口"},

		// Cisco
		{Alias: "TenGigabitEthernet", Canonical: "10GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 10GE 接口全称"},
		{Alias: "TwentyFiveGigE", Canonical: "25GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 25GE 接口全称"},
		{Alias: "FortyGigabitEthernet", Canonical: "40GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 40GE 接口全称"},
		{Alias: "HundredGigabitEthernet", Canonical: "100GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 100GE 接口全称"},
		{Alias: "TwoHundredGigabitEthernet", Canonical: "200GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 200GE 接口全称"},
		{Alias: "FourHundredGigabitEthernet", Canonical: "400GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 400GE 接口全称"},
		{Alias: "Te", Canonical: "10GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 10GE 简写 (Te1/0/1)"},
		{Alias: "Gi", Canonical: "GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco GE 简写 (Gi1/0/1)"},
		{Alias: "Tw", Canonical: "25GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 25GE 简写 (Tw1/0/1)"},
		{Alias: "Fo", Canonical: "40GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 40GE 简写 (Fo1/0/1)"},
		{Alias: "Hu", Canonical: "100GE", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 100GE 简写 (Hu1/0/1)"},
		{Alias: "Mgmt", Canonical: "ETH", Vendor: "Cisco", IsBuiltin: true, Remark: "Cisco 带外管理口"},

		// Ruijie & Generic
		{Alias: "TFGigabitEthernet", Canonical: "25GE", Vendor: "Ruijie", IsBuiltin: true, Remark: "锐捷 25GE 接口全称"},
		{Alias: "EightHundredGigabitEthernet", Canonical: "800GE", Vendor: "Generic", IsBuiltin: true, Remark: "800GE 接口全称"},
		{Alias: "EightHundredGigE", Canonical: "800GE", Vendor: "Generic", IsBuiltin: true, Remark: "800GE 接口简称"},
	}
}
