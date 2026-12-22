package service

import (
	"fmt"
	"sort"
	"strings"

	"lingtopo/internal/model"
)

func portAllowsVLAN(cfg *model.DevicePortL2L3Config, vlanID int) bool {
	if cfg == nil {
		return false
	}
	switch cfg.PortMode {
	case "peer_link", "stack":
		return true
	case "l2_access":
		return cfg.PVIDVLANID != nil && *cfg.PVIDVLANID == vlanID
	case "l2_trunk", "l3_subif_parent":
		if cfg.PVIDVLANID != nil && *cfg.PVIDVLANID == vlanID {
			return true
		}
		ids, isAll, err := ParseVLANListExpr(cfg.AllowedVLANsExpr)
		if err != nil {
			return false
		}
		if isAll {
			return true
		}
		for _, v := range ids {
			if v == vlanID {
				return true
			}
		}
		return false
	case "l2_hybrid":
		if cfg.PVIDVLANID != nil && *cfg.PVIDVLANID == vlanID {
			return true
		}
		for _, expr := range []string{cfg.UntaggedVLANsExpr, cfg.TaggedVLANsExpr} {
			ids, isAll, err := ParseVLANListExpr(expr)
			if err != nil {
				continue
			}
			if isAll {
				return true
			}
			for _, v := range ids {
				if v == vlanID {
					return true
				}
			}
		}
		return false
	default:
		return false
	}
}

// TraceVLAN performs BFS over physical links (inheriting LAG L2/L3 configs when present)
// to identify carrying paths, asymmetric/blocked faults, connected islands, and L3 gateways.
func (s *NetworkService) TraceVLAN(projectID, vlanRefID string) (*model.VLANTraceResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return traceVLANQ(pdb, vlanRefID)
}

func traceVLANQ(q sqlQuerier, vlanRefID string) (*model.VLANTraceResult, error) {
	var v model.ProjectVLAN
	if err := q.QueryRow(`SELECT id, vlan_domain, vlan_id, name, color FROM project_vlans WHERE id = ?`, vlanRefID).
		Scan(&v.ID, &v.VLANDomain, &v.VLANID, &v.Name, &v.Color); err != nil {
		return nil, fmt.Errorf("VLAN 不存在")
	}
	if strings.TrimSpace(v.Color) == "" {
		v.Color = DefaultVLANColor(v.VLANID)
	}
	res := &model.VLANTraceResult{
		VLANRefID:     v.ID,
		VLANDomain:    v.VLANDomain,
		VLANID:        v.VLANID,
		VLANName:      v.Name,
		VLANColor:     v.Color,
		DeviceIDs:     []string{},
		CarryingLinks: []model.VLANTraceLink{},
		FaultLinks:    []model.VLANTraceLink{},
		Gateways:      []model.VLANTraceGateway{},
		Islands:       [][]string{},
	}

	// Build port config & LAG lookup maps
	lagByDevName := make(map[string]string)
	lgRows, _ := q.Query(`SELECT id, device_id, lag_name FROM device_lags`)
	if lgRows != nil {
		for lgRows.Next() {
			var id, did, name string
			if lgRows.Scan(&id, &did, &name) == nil {
				lagByDevName[did+"::"+strings.ToLower(strings.TrimSpace(name))] = id
			}
		}
		_ = lgRows.Close()
	}
	cfgs, _ := listPortConfigsQ(q, "")
	cfgByTarget := make(map[string]*model.DevicePortL2L3Config, len(cfgs))
	for i := range cfgs {
		cfgByTarget[cfgs[i].TargetType+"::"+cfgs[i].TargetID] = &cfgs[i]
	}

	// Load links
	type linkRow struct{ id, sd, si, dd, di, grp, usage string }
	var links []linkRow
	lRows, _ := q.Query(`SELECT id, src_device_id, src_interface_id, dst_device_id, dst_interface_id, link_group, link_usage FROM project_links`)
	if lRows != nil {
		for lRows.Next() {
			var lr linkRow
			if lRows.Scan(&lr.id, &lr.sd, &lr.si, &lr.dd, &lr.di, &lr.grp, &lr.usage) == nil {
				links = append(links, lr)
			}
		}
		_ = lRows.Close()
	}

	resolveCfg := func(devID, ifID, grp string) *model.DevicePortL2L3Config {
		if g := strings.TrimSpace(grp); g != "" {
			if lagID, ok := lagByDevName[devID+"::"+strings.ToLower(g)]; ok {
				if c, cok := cfgByTarget["lag::"+lagID]; cok {
					return c
				}
			}
		}
		return cfgByTarget["interface::"+ifID]
	}

	adj := make(map[string][]string)
	devSet := make(map[string]bool)
	addDev := func(did string) {
		devSet[did] = true
	}

	for _, lr := range links {
		sCfg := resolveCfg(lr.sd, lr.si, lr.grp)
		dCfg := resolveCfg(lr.dd, lr.di, lr.grp)
		sMode, dMode := "unconfigured", "unconfigured"
		if sCfg != nil {
			sMode = sCfg.PortMode
		}
		if dCfg != nil {
			dMode = dCfg.PortMode
		}
		isHA := lr.usage == "peer-link" || lr.usage == "stack-link"
		sAllows := isHA || portAllowsVLAN(sCfg, v.VLANID)
		dAllows := isHA || portAllowsVLAN(dCfg, v.VLANID)
		if !sAllows && !dAllows {
			continue
		}
		tl := model.VLANTraceLink{
			LinkID:    lr.id,
			SrcDevID:  lr.sd,
			DstDevID:  lr.dd,
			SrcMode:   sMode,
			DstMode:   dMode,
			SrcAllows: sAllows,
			DstAllows: dAllows,
		}
		addDev(lr.sd)
		addDev(lr.dd)
		if sAllows && dAllows {
			if isHA {
				tl.Status = "ha_carry"
			} else {
				tl.Status = "carry"
			}
			res.CarryingLinks = append(res.CarryingLinks, tl)
			adj[lr.sd] = append(adj[lr.sd], lr.dd)
			adj[lr.dd] = append(adj[lr.dd], lr.sd)
		} else if sAllows && !dAllows {
			tl.Status = "fault_missing_dst"
			tl.Reason = fmt.Sprintf("源端放行 VLAN %d，但目端 (%s) 未放行", v.VLANID, dMode)
			res.FaultLinks = append(res.FaultLinks, tl)
		} else {
			tl.Status = "fault_missing_src"
			tl.Reason = fmt.Sprintf("目端放行 VLAN %d，但源端 (%s) 未放行", v.VLANID, sMode)
			res.FaultLinks = append(res.FaultLinks, tl)
		}
	}

	// Gateways terminating this VLAN
	gRows, _ := q.Query(`
		SELECT l.id, l.device_id, COALESCE(d.hostname,''), l.if_name, l.vrf_id,
		       COALESCE(a.ip_addr,''), COALESCE(a.prefix_len, 24),
		       COALESCE(gm.member_role,''), COALESCE(gg.mode,'single'), COALESCE(gg.virtual_ip,'')
		FROM device_l3_interfaces l
		LEFT JOIN project_devices d ON d.id = l.device_id
		LEFT JOIN project_ip_addresses a ON a.l3_interface_id = l.id AND a.is_secondary = 0
		LEFT JOIN gateway_group_members gm ON gm.l3_interface_id = l.id
		LEFT JOIN project_gateway_groups gg ON gg.id = gm.group_id
		WHERE l.vlan_ref_id = ? OR l.dot1q_vlan_id = ?
	`, v.ID, v.VLANID)
	if gRows != nil {
		for gRows.Next() {
			var gw model.VLANTraceGateway
			if gRows.Scan(&gw.L3InterfaceID, &gw.DeviceID, &gw.Hostname, &gw.IfName, &gw.VRFId, &gw.IPAddr, &gw.PrefixLen, &gw.MemberRole, &gw.GatewayMode, &gw.VirtualIP) == nil {
				res.Gateways = append(res.Gateways, gw)
				addDev(gw.DeviceID)
			}
		}
		_ = gRows.Close()
	}

	for did := range devSet {
		res.DeviceIDs = append(res.DeviceIDs, did)
	}
	sort.Strings(res.DeviceIDs)

	// Connected components (islands) over carrying links
	visited := make(map[string]bool)
	for _, did := range res.DeviceIDs {
		if visited[did] {
			continue
		}
		var comp []string
		queue := []string{did}
		visited[did] = true
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			comp = append(comp, cur)
			for _, nxt := range adj[cur] {
				if !visited[nxt] {
					visited[nxt] = true
					queue = append(queue, nxt)
				}
			}
		}
		sort.Strings(comp)
		res.Islands = append(res.Islands, comp)
	}
	res.IslandCount = len(res.Islands)
	return res, nil
}
