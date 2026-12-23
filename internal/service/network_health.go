package service

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"lingtopo/internal/model"
)

// EvaluateNetworkHealth appends L2/L3 consistency rules R-24 ~ R-34 to an existing HealthCheckSummary.
// Safe to call when snapshot is nil or empty (no-op for pure L1 projects).
func EvaluateNetworkHealth(
	summary *model.HealthCheckSummary,
	settings *model.ProjectSettings,
	devices []model.ProjectDevice,
	links []model.ProjectLink,
	snap *model.ProjectNetworkSnapshot,
	vlanTraces []*model.VLANTraceResult,
) {
	if summary == nil || snap == nil || !snap.HasL2L3Data {
		return
	}
	disabled := make(map[string]bool)
	if settings != nil {
		for _, r := range settings.HealthDisabledRules {
			code := strings.ToUpper(strings.TrimSpace(r))
			if code != "" {
				disabled[code] = true
			}
		}
	}
	addIssue := func(issue model.HealthCheckIssue) {
		if disabled[issue.RuleID] {
			return
		}
		switch issue.Severity {
		case "error":
			summary.ErrorCount++
		case "warning":
			summary.WarningCount++
		default:
			summary.InfoCount++
		}
		summary.Issues = append(summary.Issues, issue)
	}

	vrfNameByID := make(map[string]string, len(snap.VRFs))
	for _, v := range snap.VRFs {
		vrfNameByID[v.ID] = v.Name
	}
	vlanByDomID := make(map[string]model.ProjectVLAN, len(snap.VLANs))
	usedVLANIDs := make(map[string]bool)
	for _, v := range snap.VLANs {
		vlanByDomID[fmt.Sprintf("%s::%d", normalizeVLANDomain(v.VLANDomain), v.VLANID)] = v
	}

	// Build prefix lookup
	type pfxEntry struct {
		p   model.ProjectIPPrefix
		pfx netip.Prefix
	}
	leafByVRF := make(map[string][]pfxEntry)
	allByVRF := make(map[string][]pfxEntry)
	for _, p := range snap.Prefixes {
		parsed, err := netip.ParsePrefix(p.CIDR)
		if err != nil {
			continue
		}
		ent := pfxEntry{p: p, pfx: parsed.Masked()}
		allByVRF[p.VRFId] = append(allByVRF[p.VRFId], ent)
		if p.NodeType != "container" && p.NodeType != "p2p_pool" {
			leafByVRF[p.VRFId] = append(leafByVRF[p.VRFId], ent)
		}
	}

	// R-25: Overlapping leaf CIDR prefixes within the same VRF
	for vrfID, list := range leafByVRF {
		for i := 0; i < len(list); i++ {
			for j := i + 1; j < len(list); j++ {
				if prefixesOverlap(list[i].pfx, list[j].pfx) {
					addIssue(model.HealthCheckIssue{
						RuleID: "R-25", RuleName: "同VRF网段CIDR重叠", Severity: "error",
						ObjectType: "project", ObjectID: list[i].p.ID, ObjectName: list[i].p.CIDR,
						Message:   fmt.Sprintf("VRF [%s] 下网段 %s 与 %s 存在重叠", emptyFallback(vrfNameByID[vrfID], vrfID), list[i].p.CIDR, list[j].p.CIDR),
						FixAction: "open_network_ipam", FixLabel: "核查IPAM",
					})
				}
			}
		}
	}

	// R-24: Duplicate IP address within the same VRF (exempting VRRP VIP & Anycast GW in same gateway group)
	ipGroups := make(map[string][]model.ProjectIPAddress)
	usedPrefixIDs := make(map[string]bool)
	for _, ip := range snap.IPAddresses {
		if ip.Status == "deprecated" {
			continue
		}
		if ip.PrefixID != nil && *ip.PrefixID != "" {
			usedPrefixIDs[*ip.PrefixID] = true
		}
		key := ip.VRFId + "::" + ip.IPAddr
		ipGroups[key] = append(ipGroups[key], ip)

		// R-30: IP outside any planned prefix or network/broadcast address (exempt /31 & /32)
		addr, aerr := netip.ParseAddr(ip.IPAddr)
		if aerr == nil && addr.Is4() {
			inside := false
			var matched *pfxEntry
			bestBits := -1
			for idx := range allByVRF[ip.VRFId] {
				ent := &allByVRF[ip.VRFId][idx]
				if ent.pfx.Contains(addr) && ent.pfx.Bits() > bestBits {
					inside = true
					bestBits = ent.pfx.Bits()
					matched = ent
				}
			}
			if !inside && len(allByVRF[ip.VRFId]) > 0 {
				addIssue(model.HealthCheckIssue{
					RuleID: "R-30", RuleName: "IP游离于已规划网段外", Severity: "warning",
					ObjectType: "project", ObjectID: ip.ID, ObjectName: ip.IPAddr,
					Message:   fmt.Sprintf("VRF [%s] 下 IP %s 未落入任何已规划网段", emptyFallback(vrfNameByID[ip.VRFId], ip.VRFId), ip.IPAddr),
					FixAction: "open_network_ipam", FixLabel: "核查IPAM",
				})
			} else if matched != nil && matched.pfx.Addr().Is4() && matched.pfx.Bits() <= 30 && matched.p.NodeType != "container" {
				base := ipv4ToUint32(matched.pfx.Addr())
				bcast := base + (uint32(1) << uint32(32-matched.pfx.Bits())) - 1
				cur := ipv4ToUint32(addr)
				if cur == base || cur == bcast {
					addIssue(model.HealthCheckIssue{
						RuleID: "R-30", RuleName: "误用网络号或广播地址", Severity: "warning",
						ObjectType: "project", ObjectID: ip.ID, ObjectName: ip.IPAddr,
						Message:   fmt.Sprintf("IP %s 是网段 %s 的网络号或广播地址", ip.IPAddr, matched.p.CIDR),
						FixAction: "open_network_ipam", FixLabel: "修改IP",
					})
				}
			}
		}
	}

	var dupKeys []string
	for k, list := range ipGroups {
		if len(list) > 1 {
			dupKeys = append(dupKeys, k)
		}
	}
	sort.Strings(dupKeys)
	for _, k := range dupKeys {
		list := ipGroups[k]
		// Check if all entries share same gateway group as vip_vrrp / anycast_gw
		allExempt := true
		var gwg string
		for _, ip := range list {
			if (ip.Role != "anycast_gw" && ip.Role != "vip_vrrp") || ip.GatewayGroupID == nil || *ip.GatewayGroupID == "" {
				allExempt = false
				break
			}
			if gwg == "" {
				gwg = *ip.GatewayGroupID
			} else if gwg != *ip.GatewayGroupID {
				allExempt = false
				break
			}
		}
		if allExempt {
			continue
		}
		addIssue(model.HealthCheckIssue{
			RuleID: "R-24", RuleName: "同VRF内IP地址冲突", Severity: "error",
			ObjectType: "project", ObjectID: list[0].ID, ObjectName: list[0].IPAddr,
			Message:   fmt.Sprintf("VRF [%s] 下 IP 地址 %s 被 %d 条记录重复占用", emptyFallback(vrfNameByID[list[0].VRFId], list[0].VRFId), list[0].IPAddr, len(list)),
			FixAction: "open_network_ipam", FixLabel: "处理冲突",
		})
	}

	// Build LAG / PortConfig / L3If lookup maps for R-26, R-27, R-29, R-32
	lagByDevName := make(map[string]string, len(snap.LAGs))
	for _, g := range snap.LAGs {
		lagByDevName[g.DeviceID+"::"+strings.ToLower(strings.TrimSpace(g.LAGName))] = g.ID
	}
	cfgByTarget := make(map[string]*model.DevicePortL2L3Config, len(snap.PortConfigs))
	for i := range snap.PortConfigs {
		c := &snap.PortConfigs[i]
		cfgByTarget[c.TargetType+"::"+c.TargetID] = c
	}
	resolvePortCfg := func(devID, ifID, grp string) *model.DevicePortL2L3Config {
		if g := strings.TrimSpace(grp); g != "" {
			if lagID, ok := lagByDevName[devID+"::"+strings.ToLower(g)]; ok {
				if c, cok := cfgByTarget["lag::"+lagID]; cok {
					return c
				}
			}
		}
		return cfgByTarget["interface::"+ifID]
	}

	// R-32: Undefined VLAN references in port configs
	missingVLANReported := make(map[string]bool)
	checkVLANRef := func(dom string, vid int, objType, objID, objName string) {
		key := fmt.Sprintf("%s::%d", normalizeVLANDomain(dom), vid)
		if v, ok := vlanByDomID[key]; ok {
			usedVLANIDs[v.ID] = true
			return
		}
		repKey := key + "::" + objID
		if missingVLANReported[repKey] {
			return
		}
		missingVLANReported[repKey] = true
		addIssue(model.HealthCheckIssue{
			RuleID: "R-32", RuleName: "引用未登记的VLAN", Severity: "warning",
			ObjectType: objType, ObjectID: objID, ObjectName: objName,
			Message:   fmt.Sprintf("[%s] 引用了尚未在 VLAN 规划表中登记的 VLAN %d (%s)", objName, vid, normalizeVLANDomain(dom)),
			FixAction: "open_network_vlans", FixLabel: "补录VLAN",
		})
	}
	for _, c := range snap.PortConfigs {
		label := fmt.Sprintf("%s:%s", c.Hostname, c.TargetName)
		if c.PVIDVLANID != nil && *c.PVIDVLANID > 1 {
			checkVLANRef(c.VLANDomain, *c.PVIDVLANID, "device", c.DeviceID, label)
		}
		for _, expr := range []string{c.AllowedVLANsExpr, c.UntaggedVLANsExpr, c.TaggedVLANsExpr} {
			ids, isAll, err := ParseVLANListExpr(expr)
			if err != nil || isAll {
				continue
			}
			for _, vid := range ids {
				checkVLANRef(c.VLANDomain, vid, "device", c.DeviceID, label)
			}
		}
	}

	// L3 interface lookup by physical/LAG target
	l3ByPhys := make(map[string]*model.DeviceL3Interface)
	l3ByLAG := make(map[string]*model.DeviceL3Interface)
	vlanHasL3 := make(map[string]bool)
	for i := range snap.L3Interfaces {
		l3 := &snap.L3Interfaces[i]
		if l3.VLANRefID != nil && *l3.VLANRefID != "" {
			usedVLANIDs[*l3.VLANRefID] = true
			vlanHasL3[*l3.VLANRefID] = true
		}
		if l3.Dot1QVLANID != nil && *l3.Dot1QVLANID > 0 {
			dom := l3VLANDomain(*l3, snap.VLANs, cfgByTarget)
			checkVLANRef(dom, *l3.Dot1QVLANID, "device", l3.DeviceID, l3.Hostname+":"+l3.IfName)
		}
		if l3.PhysicalInterfaceID != nil && *l3.PhysicalInterfaceID != "" {
			l3ByPhys[*l3.PhysicalInterfaceID] = l3
		}
		if l3.LAGID != nil && *l3.LAGID != "" {
			l3ByLAG[*l3.LAGID] = l3
		}
	}

	// R-26, R-27, R-29: Link endpoint symmetry checks
	for _, l := range links {
		sCfg := resolvePortCfg(l.SrcDeviceID, l.SrcInterfaceID, l.LinkGroup)
		dCfg := resolvePortCfg(l.DstDeviceID, l.DstInterfaceID, l.LinkGroup)
		if sCfg == nil && dCfg == nil {
			continue
		}
		sMode, dMode := "unconfigured", "unconfigured"
		if sCfg != nil {
			sMode = sCfg.PortMode
		}
		if dCfg != nil {
			dMode = dCfg.PortMode
		}
		if sMode == "unconfigured" && dMode == "unconfigured" {
			continue
		}
		linkLabel := fmt.Sprintf("%s:%s ↔ %s:%s", l.SrcHostname, l.SrcPortName, l.DstHostname, l.DstPortName)

		// R-26: Mode mismatch (exempt l2_trunk <-> l3_subif_parent)
		trunkSubIf := (sMode == "l2_trunk" && dMode == "l3_subif_parent") || (dMode == "l2_trunk" && sMode == "l3_subif_parent")
		if sMode != dMode && !trunkSubIf && sMode != "unconfigured" && dMode != "unconfigured" {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-26", RuleName: "链路两端二三层模式不匹配", Severity: "error",
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   fmt.Sprintf("链路 [%s] 两端模式不一致 (%s ↔ %s)", linkLabel, sMode, dMode),
				FixAction: "edit_link_l2l3", FixLabel: "对齐配置",
			})
		}

		// R-27: Trunk allowed VLAN / PVID mismatch
		if (sMode == "l2_trunk" && dMode == "l2_trunk") || trunkSubIf {
			sIDs, sAll, _ := ParseVLANListExpr(sCfg.AllowedVLANsExpr)
			dIDs, dAll, _ := ParseVLANListExpr(dCfg.AllowedVLANsExpr)
			if sAll != dAll || FormatVLANListExpr(sIDs) != FormatVLANListExpr(dIDs) {
				addIssue(model.HealthCheckIssue{
					RuleID: "R-27", RuleName: "Trunk允许VLAN列表不一致", Severity: "warning",
					ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
					Message:   fmt.Sprintf("链路 [%s] 两端放行 VLAN 不对称 (%s ↔ %s)", linkLabel, emptyFallback(sCfg.AllowedVLANsExpr, "空"), emptyFallback(dCfg.AllowedVLANsExpr, "空")),
					FixAction: "edit_link_l2l3", FixLabel: "一键对齐",
				})
			}
			if sMode == "l2_trunk" && dMode == "l2_trunk" {
				sp := 1
				dp := 1
				if sCfg.PVIDVLANID != nil {
					sp = *sCfg.PVIDVLANID
				}
				if dCfg.PVIDVLANID != nil {
					dp = *dCfg.PVIDVLANID
				}
				if sp != dp {
					addIssue(model.HealthCheckIssue{
						RuleID: "R-27", RuleName: "Trunk PVID不一致", Severity: "warning",
						ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
						Message:   fmt.Sprintf("链路 [%s] 两端 PVID 不一致 (%d ↔ %d)", linkLabel, sp, dp),
						FixAction: "edit_link_l2l3", FixLabel: "一键对齐",
					})
				}
			}
		}

		// R-29: L3 P2P subnet/VRF match check
		if sMode == "l3_routed" && dMode == "l3_routed" {
			findL3 := func(devID, ifID, grp string) *model.DeviceL3Interface {
				if g := strings.TrimSpace(grp); g != "" {
					if lagID, ok := lagByDevName[devID+"::"+strings.ToLower(g)]; ok {
						if l3, lok := l3ByLAG[lagID]; lok {
							return l3
						}
					}
				}
				return l3ByPhys[ifID]
			}
			sl3 := findL3(l.SrcDeviceID, l.SrcInterfaceID, l.LinkGroup)
			dl3 := findL3(l.DstDeviceID, l.DstInterfaceID, l.LinkGroup)
			if sl3 != nil && dl3 != nil {
				if sl3.VRFId != dl3.VRFId {
					addIssue(model.HealthCheckIssue{
						RuleID: "R-29", RuleName: "三层P2P两端VRF不一致", Severity: "error",
						ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
						Message:   fmt.Sprintf("三层链路 [%s] 两端 VRF 不一致 (%s ↔ %s)", linkLabel, sl3.VRFName, dl3.VRFName),
						FixAction: "edit_link_l2l3", FixLabel: "修改VRF",
					})
				}
				if len(sl3.IPAddresses) > 0 && len(dl3.IPAddresses) > 0 {
					sIP := sl3.IPAddresses[0]
					dIP := dl3.IPAddresses[0]
					sp, e1 := netip.ParsePrefix(fmt.Sprintf("%s/%d", sIP.IPAddr, sIP.PrefixLen))
					dp, e2 := netip.ParsePrefix(fmt.Sprintf("%s/%d", dIP.IPAddr, dIP.PrefixLen))
					if e1 == nil && e2 == nil && (sp.Bits() != dp.Bits() || sp.Masked() != dp.Masked()) {
						addIssue(model.HealthCheckIssue{
							RuleID: "R-29", RuleName: "三层P2P两端网段不匹配", Severity: "error",
							ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
							Message:   fmt.Sprintf("三层链路 [%s] 两端 IP 不在同一子网 (%s/%d ↔ %s/%d)", linkLabel, sIP.IPAddr, sIP.PrefixLen, dIP.IPAddr, dIP.PrefixLen),
							FixAction: "edit_link_l2l3", FixLabel: "修改IP",
						})
					}
				}
			}
		}
	}

	// R-28: VLAN L2 path break / islands
	for _, tr := range vlanTraces {
		if tr == nil {
			continue
		}
		if tr.IslandCount > 1 || len(tr.FaultLinks) > 0 {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-28", RuleName: "VLAN二层路径断层", Severity: "warning",
				ObjectType: "project", ObjectID: tr.VLANRefID, ObjectName: fmt.Sprintf("VLAN %d (%s)", tr.VLANID, tr.VLANName),
				Message:   fmt.Sprintf("VLAN %d 存在 %d 个不连通区域及 %d 条放行不对称链路", tr.VLANID, tr.IslandCount, len(tr.FaultLinks)),
				FixAction: "trace_vlan_canvas", FixLabel: "画布排查",
			})
		}
	}

	// R-31: Active subnet missing gateway or incomplete VRRP group
	gwgByPrefix := make(map[string]model.GatewayGroup)
	for _, g := range snap.GatewayGroups {
		if g.PrefixID != nil && *g.PrefixID != "" {
			gwgByPrefix[*g.PrefixID] = g
		}
		if g.Mode == "vrrp" || g.Mode == "hsrp" {
			hasMaster := false
			for _, m := range g.Members {
				if m.MemberRole == "master" {
					hasMaster = true
				}
			}
			if len(g.Members) < 2 || !hasMaster {
				addIssue(model.HealthCheckIssue{
					RuleID: "R-31", RuleName: "VRRP网关组成员不完整", Severity: "warning",
					ObjectType: "project", ObjectID: g.ID, ObjectName: fmt.Sprintf("%s %s", strings.ToUpper(g.Mode), g.VirtualIP),
					Message:   fmt.Sprintf("网关冗余组 %s (%s) 成员数=%d，主设备存在=%v", g.VirtualIP, strings.ToUpper(g.Mode), len(g.Members), hasMaster),
					FixAction: "open_network_interfaces", FixLabel: "完善网关",
				})
			}
		}
	}
	for _, p := range snap.Prefixes {
		if p.NodeType != "subnet" || p.Status != "active" || p.GatewayMode == "none" {
			continue
		}
		hasGW := strings.TrimSpace(p.GatewayIP) != ""
		_, hasGroup := gwgByPrefix[p.ID]
		hasVLANIF := p.VLANRefID != nil && vlanHasL3[*p.VLANRefID]
		if !hasGW && !hasGroup && !hasVLANIF {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-31", RuleName: "业务子网缺失网关", Severity: "warning",
				ObjectType: "project", ObjectID: p.ID, ObjectName: p.CIDR,
				Message:   fmt.Sprintf("业务子网 %s (%s) 未规划默认网关或三层接口", p.CIDR, p.Name),
				FixAction: "open_network_ipam", FixLabel: "补全网关",
			})
		}
	}

	// R-33: Unused active VLAN or empty leaf subnet (info)
	for _, v := range snap.VLANs {
		if v.Status == "active" && !usedVLANIDs[v.ID] && v.PrefixCount == 0 {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-33", RuleName: "VLAN未引用", Severity: "info",
				ObjectType: "project", ObjectID: v.ID, ObjectName: fmt.Sprintf("VLAN %d", v.VLANID),
				Message:   fmt.Sprintf("VLAN %d (%s) 当前未被任何端口、三层接口或网段引用", v.VLANID, v.Name),
				FixAction: "open_network_vlans", FixLabel: "查看VLAN",
			})
		}
	}
	for _, p := range snap.Prefixes {
		if p.NodeType == "subnet" && p.Status == "active" && !usedPrefixIDs[p.ID] && p.AllocatedCount == 0 {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-33", RuleName: "子网无已分配IP", Severity: "info",
				ObjectType: "project", ObjectID: p.ID, ObjectName: p.CIDR,
				Message:   fmt.Sprintf("子网 %s (%s) 当前没有任何已分配 IP 地址", p.CIDR, p.Name),
				FixAction: "open_network_ipam", FixLabel: "查看网段",
			})
		}
	}

	// R-34: device.mgmt_ip vs IPAM role='mgmt' consistency
	ipamMgmtByDev := make(map[string][]string)
	for _, ip := range snap.IPAddresses {
		if ip.Role == "mgmt" && ip.DeviceID != nil && *ip.DeviceID != "" && ip.Status != "deprecated" {
			ipamMgmtByDev[*ip.DeviceID] = append(ipamMgmtByDev[*ip.DeviceID], ip.IPAddr)
		}
	}
	for _, d := range devices {
		if d.Status == "retired" {
			continue
		}
		devIP := stripCIDRSuffix(strings.TrimSpace(d.MgmtIP))
		list := ipamMgmtByDev[d.ID]
		if devIP != "" && len(list) == 0 {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-34", RuleName: "管理IP未同步至IPAM", Severity: "info",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 管理 IP %s 尚未在 IPAM 中建立对应管理地址记录", d.Hostname, devIP),
				FixAction: "open_network_ipam", FixLabel: "同步管理IP",
			})
		} else if devIP != "" && len(list) > 0 {
			found := false
			for _, ip := range list {
				if ip == devIP {
					found = true
					break
				}
			}
			if !found {
				addIssue(model.HealthCheckIssue{
					RuleID: "R-34", RuleName: "管理IP与IPAM不一致", Severity: "warning",
					ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
					Message:   fmt.Sprintf("设备 [%s] 台账管理 IP (%s) 与 IPAM 管理记录 (%s) 不一致", d.Hostname, devIP, strings.Join(list, ", ")),
					FixAction: "open_network_ipam", FixLabel: "核查同步",
				})
			}
		}
	}
}
