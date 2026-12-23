package service

import (
	"fmt"
	"strings"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

func (s *LLDExportService) buildSheet11VRFAndVLAN(f *excelize.File, sheet string, st lldStyleBundle, snap *model.ProjectNetworkSnapshot) {
	_ = f.SetCellValue(sheet, "A1", "11. VRF 隔离域与 VLAN 规划表")
	_ = f.MergeCell(sheet, "A1", "K1")
	_ = f.SetCellStyle(sheet, "A1", "K1", st.titleBanner)
	_ = f.SetRowHeight(sheet, 1, 28)

	_ = f.SetCellValue(sheet, "A2", "一、VRF 隔离域清单")
	_ = f.MergeCell(sheet, "A2", "K2")
	_ = f.SetCellStyle(sheet, "A2", "K2", st.sectionHeader)

	vrfHeaders := []string{"VRF 名称", "中文业务名", "RD", "Import RT", "Export RT", "颜色", "默认域", "部署设备数", "关联 VLAN 数", "关联网段数", "备注"}
	for i, h := range vrfHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 3)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thNavy)
	}
	r := 4
	for _, v := range snap.VRFs {
		defText := "否"
		if v.IsDefault {
			defText = "是"
		}
		vals := []any{v.Name, v.DisplayName, v.RD, v.RTImport, v.RTExport, v.Color, defText, v.DeviceCount, v.VLANCount, v.PrefixCount, v.Remark}
		for c, val := range vals {
			val = neutralizeExcelValue(val)
			cell, _ := excelize.CoordinatesToCellName(c+1, r)
			_ = f.SetCellValue(sheet, cell, val)
			_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
		}
		r++
	}

	r += 1
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", r), "二、VLAN 规划明细表")
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", r), fmt.Sprintf("K%d", r))
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", r), fmt.Sprintf("K%d", r), st.sectionHeader)
	r++

	vlanHeaders := []string{"作用域", "VLAN ID", "英文短名", "中文业务名", "用途", "所属 VRF", "纯二层", "绑定网段", "默认网关", "覆盖设备数", "备注"}
	for i, h := range vlanHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, r)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thTeal)
	}
	r++
	for _, v := range snap.VLANs {
		l2Text := "否"
		if v.IsL2Only {
			l2Text = "是"
		}
		vals := []any{v.VLANDomain, v.VLANID, v.Name, v.DisplayName, v.Purpose, v.VRFName, l2Text, v.PrimaryCIDR, v.GatewayIP, v.DeviceCount, v.Remark}
		for c, val := range vals {
			val = neutralizeExcelValue(val)
			cell, _ := excelize.CoordinatesToCellName(c+1, r)
			_ = f.SetCellValue(sheet, cell, val)
			_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
		}
		r++
	}
}

func (s *LLDExportService) buildSheet12IPAM(f *excelize.File, sheet string, st lldStyleBundle, snap *model.ProjectNetworkSnapshot) {
	_ = f.SetCellValue(sheet, "A1", "12. IP 网段与地址规划表 (IPAM)")
	_ = f.MergeCell(sheet, "A1", "L1")
	_ = f.SetCellStyle(sheet, "A1", "L1", st.titleBanner)
	_ = f.SetRowHeight(sheet, 1, 28)

	_ = f.SetCellValue(sheet, "A2", "一、IP 网段规划汇总表")
	_ = f.MergeCell(sheet, "A2", "L2")
	_ = f.SetCellStyle(sheet, "A2", "L2", st.sectionHeader)

	pHeaders := []string{"VRF", "CIDR", "类型", "网段名称", "关联 VLAN", "可用主机数", "已分配数", "利用率%", "默认网关", "网关模式", "DHCP模式/范围", "备注"}
	for i, h := range pHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 3)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thNavy)
	}
	r := 4
	for _, p := range snap.Prefixes {
		vlanText := ""
		if p.VLANNumber > 0 {
			vlanText = fmt.Sprintf("VLAN %d", p.VLANNumber)
		}
		dhcp := p.DHCPMode
		if p.DHCPRange != "" {
			dhcp += " (" + p.DHCPRange + ")"
		}
		vals := []any{p.VRFName, p.CIDR, p.NodeType, p.Name, vlanText, p.UsableHosts, p.AllocatedCount, p.Utilization, p.GatewayIP, p.GatewayMode, dhcp, p.Remark}
		for c, val := range vals {
			val = neutralizeExcelValue(val)
			cell, _ := excelize.CoordinatesToCellName(c+1, r)
			_ = f.SetCellValue(sheet, cell, val)
			_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
		}
		r++
	}

	r++
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", r), "二、已分配 IP 地址明细表")
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", r), fmt.Sprintf("L%d", r))
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", r), fmt.Sprintf("L%d", r), st.sectionHeader)
	r++

	ipHeaders := []string{"VRF", "归属网段", "IP 地址", "掩码", "角色", "状态", "归属设备", "绑定接口", "非拓扑对象说明", "Secondary", "备注", ""}
	for i := 0; i < 11; i++ {
		cell, _ := excelize.CoordinatesToCellName(i+1, r)
		_ = f.SetCellValue(sheet, cell, ipHeaders[i])
		_ = f.SetCellStyle(sheet, cell, cell, st.thTeal)
	}
	r++
	for _, ip := range snap.IPAddresses {
		sec := "否"
		if ip.IsSecondary {
			sec = "是"
		}
		vals := []any{ip.VRFName, ip.PrefixCIDR, ip.IPAddr, fmt.Sprintf("/%d", ip.PrefixLen), ip.Role, ip.Status, ip.Hostname, ip.L3IfName, ip.OwnerLabel, sec, ip.Remark}
		for c, val := range vals {
			val = neutralizeExcelValue(val)
			cell, _ := excelize.CoordinatesToCellName(c+1, r)
			_ = f.SetCellValue(sheet, cell, val)
			_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
		}
		r++
	}
}

func (s *LLDExportService) buildSheet13LogicalInterfaces(f *excelize.File, sheet string, st lldStyleBundle, snap *model.ProjectNetworkSnapshot) {
	_ = f.SetCellValue(sheet, "A1", "13. 设备逻辑接口与二三层端口配置表")
	_ = f.MergeCell(sheet, "A1", "J1")
	_ = f.SetCellStyle(sheet, "A1", "J1", st.titleBanner)
	_ = f.SetRowHeight(sheet, 1, 28)

	_ = f.SetCellValue(sheet, "A2", "一、三层逻辑接口清单 (VLANIF / LoopBack / 路由口 / 子接口)")
	_ = f.MergeCell(sheet, "A2", "J2")
	_ = f.SetCellStyle(sheet, "A2", "J2", st.sectionHeader)

	h1 := []string{"设备名称", "接口名称", "接口类型", "所属 VRF", "关联 VLAN", "IP 地址列表", "用途", "MTU", "描述", ""}
	for i := 0; i < 9; i++ {
		cell, _ := excelize.CoordinatesToCellName(i+1, 3)
		_ = f.SetCellValue(sheet, cell, h1[i])
		_ = f.SetCellStyle(sheet, cell, cell, st.thNavy)
	}
	r := 4
	for _, l3 := range snap.L3Interfaces {
		var ipStrs []string
		for _, ip := range l3.IPAddresses {
			ipStrs = append(ipStrs, fmt.Sprintf("%s/%d", ip.IPAddr, ip.PrefixLen))
		}
		vlanStr := ""
		if l3.VLANNumber > 0 {
			vlanStr = fmt.Sprintf("VLAN %d", l3.VLANNumber)
		} else if l3.Dot1QVLANID != nil {
			vlanStr = fmt.Sprintf("Dot1Q %d", *l3.Dot1QVLANID)
		}
		mtuStr := ""
		if l3.MTU != nil {
			mtuStr = fmt.Sprintf("%d", *l3.MTU)
		}
		vals := []any{l3.Hostname, l3.IfName, l3.IfType, l3.VRFName, vlanStr, strings.Join(ipStrs, ", "), l3.Purpose, mtuStr, l3.Description}
		for c, val := range vals {
			val = neutralizeExcelValue(val)
			cell, _ := excelize.CoordinatesToCellName(c+1, r)
			_ = f.SetCellValue(sheet, cell, val)
			_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
		}
		r++
	}

	r++
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", r), "二、物理端口与聚合口二三层配置表")
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", r), fmt.Sprintf("J%d", r))
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", r), fmt.Sprintf("J%d", r), st.sectionHeader)
	r++

	h2 := []string{"设备名称", "对象类型", "接口/聚合口名", "工作模式", "作用域", "PVID", "允许 VLAN", "STP 边缘口", "MTU", "描述"}
	for i, h := range h2 {
		cell, _ := excelize.CoordinatesToCellName(i+1, r)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thTeal)
	}
	r++
	for _, c := range snap.PortConfigs {
		pvid := ""
		if c.PVIDVLANID != nil {
			pvid = fmt.Sprintf("%d", *c.PVIDVLANID)
		}
		edge := "否"
		if c.STPEdge {
			edge = "是"
		}
		mtu := ""
		if c.MTU != nil {
			mtu = fmt.Sprintf("%d", *c.MTU)
		}
		vals := []any{c.Hostname, c.TargetType, c.TargetName, c.PortMode, c.VLANDomain, pvid, c.AllowedVLANsExpr, edge, mtu, c.Description}
		for ci, val := range vals {
			val = neutralizeExcelValue(val)
			cell, _ := excelize.CoordinatesToCellName(ci+1, r)
			_ = f.SetCellValue(sheet, cell, val)
			_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
		}
		r++
	}
}
