package service

import (
	"database/sql"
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
	data, err := loadVLANTraceDataQ(q)
	if err != nil {
		return nil, err
	}
	v, ok := data.vlans[vlanRefID]
	if !ok {
		return nil, fmt.Errorf("VLAN 不存在")
	}
	return data.trace(v), nil
}

// TraceVLANsBatch loads project topology once; vlanIDs contains project VLAN record IDs.
// An empty list traces all planned VLANs.
func (s *NetworkService) TraceVLANsBatch(projectID string, vlanIDs []string) (map[string]*model.VLANTraceResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	data, err := loadVLANTraceDataQ(pdb)
	if err != nil {
		return nil, err
	}
	if len(vlanIDs) == 0 {
		for id := range data.vlans {
			vlanIDs = append(vlanIDs, id)
		}
		sort.Strings(vlanIDs)
	}
	results := make(map[string]*model.VLANTraceResult, len(vlanIDs))
	for _, id := range vlanIDs {
		v, ok := data.vlans[id]
		if !ok {
			return nil, fmt.Errorf("VLAN 不存在: %s", id)
		}
		results[id] = data.trace(v)
	}
	return results, nil
}

type vlanTraceLinkRow struct{ id, sd, si, dd, di, grp, usage string }
type vlanTraceGatewayRow struct {
	gw model.VLANTraceGateway
	l3 model.DeviceL3Interface
}
type vlanTraceData struct {
	vlans        map[string]model.ProjectVLAN
	lagByDevName map[string]string
	cfgByTarget  map[string]*model.DevicePortL2L3Config
	links        []vlanTraceLinkRow
	gateways     []vlanTraceGatewayRow
}

// l3VLANDomain uses an explicit VLAN reference first, otherwise the parent port's domain.
func l3VLANDomain(l3 model.DeviceL3Interface, vlans []model.ProjectVLAN, cfgs map[string]*model.DevicePortL2L3Config) string {
	if l3.VLANRefID != nil && *l3.VLANRefID != "" {
		for _, v := range vlans {
			if v.ID == *l3.VLANRefID {
				return normalizeVLANDomain(v.VLANDomain)
			}
		}
	}
	if l3.LAGID != nil {
		if c := cfgs["lag::"+*l3.LAGID]; c != nil {
			return normalizeVLANDomain(c.VLANDomain)
		}
	}
	if l3.PhysicalInterfaceID != nil {
		if c := cfgs["interface::"+*l3.PhysicalInterfaceID]; c != nil {
			return normalizeVLANDomain(c.VLANDomain)
		}
	}
	return normalizeVLANDomain("")
}

func loadVLANTraceDataQ(q sqlQuerier) (*vlanTraceData, error) {
	d := &vlanTraceData{
		vlans:        make(map[string]model.ProjectVLAN),
		lagByDevName: make(map[string]string),
		cfgByTarget:  make(map[string]*model.DevicePortL2L3Config),
	}
	// Close each result set before querying again on the project's single connection.
	readRows := func(query string, scan func(*sql.Rows) error) error {
		rows, err := q.Query(query)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	if err := readRows(`SELECT id, vlan_domain, vlan_id, name, color FROM project_vlans ORDER BY id`, func(rows *sql.Rows) error {
		var v model.ProjectVLAN
		if err := rows.Scan(&v.ID, &v.VLANDomain, &v.VLANID, &v.Name, &v.Color); err != nil {
			return err
		}
		d.vlans[v.ID] = v
		return nil
	}); err != nil {
		return nil, err
	}
	if err := readRows(`SELECT id, device_id, lag_name FROM device_lags`, func(rows *sql.Rows) error {
		var id, did, name string
		if err := rows.Scan(&id, &did, &name); err != nil {
			return err
		}
		d.lagByDevName[did+"::"+strings.ToLower(strings.TrimSpace(name))] = id
		return nil
	}); err != nil {
		return nil, err
	}
	cfgs, err := listPortConfigsQ(q, "")
	if err != nil {
		return nil, err
	}
	for i := range cfgs {
		d.cfgByTarget[cfgs[i].TargetType+"::"+cfgs[i].TargetID] = &cfgs[i]
	}
	if err := readRows(`SELECT id, src_device_id, src_interface_id, dst_device_id, dst_interface_id, link_group, link_usage FROM project_links ORDER BY id`, func(rows *sql.Rows) error {
		var lr vlanTraceLinkRow
		if err := rows.Scan(&lr.id, &lr.sd, &lr.si, &lr.dd, &lr.di, &lr.grp, &lr.usage); err != nil {
			return err
		}
		d.links = append(d.links, lr)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := readRows(`
		SELECT l.id, l.device_id, COALESCE(d.hostname,''), l.if_name, l.vrf_id,
		       COALESCE(a.ip_addr,''), COALESCE(a.prefix_len,24),
		       COALESCE(gm.member_role,''), COALESCE(gg.mode,'single'), COALESCE(gg.virtual_ip,''),
		       l.vlan_ref_id, l.dot1q_vlan_id, l.physical_interface_id, l.lag_id
		FROM device_l3_interfaces l
		LEFT JOIN project_devices d ON d.id = l.device_id
		LEFT JOIN project_ip_addresses a ON a.l3_interface_id = l.id AND a.is_secondary = 0
		LEFT JOIN gateway_group_members gm ON gm.l3_interface_id = l.id
		LEFT JOIN project_gateway_groups gg ON gg.id = gm.group_id
		ORDER BY l.id, a.id, gm.group_id`, func(rows *sql.Rows) error {
		var r vlanTraceGatewayRow
		var ref, phys, lag sql.NullString
		var dot1q sql.NullInt64
		g := &r.gw
		if err := rows.Scan(&g.L3InterfaceID, &g.DeviceID, &g.Hostname, &g.IfName, &g.VRFId,
			&g.IPAddr, &g.PrefixLen, &g.MemberRole, &g.GatewayMode, &g.VirtualIP,
			&ref, &dot1q, &phys, &lag); err != nil {
			return err
		}
		r.l3.VLANRefID, r.l3.PhysicalInterfaceID, r.l3.LAGID = nullStringPtr(ref), nullStringPtr(phys), nullStringPtr(lag)
		r.l3.Dot1QVLANID = nullIntPtr(dot1q)
		d.gateways = append(d.gateways, r)
		return nil
	}); err != nil {
		return nil, err
	}
	return d, nil
}

func (data *vlanTraceData) trace(v model.ProjectVLAN) *model.VLANTraceResult {
	v.VLANDomain = normalizeVLANDomain(v.VLANDomain)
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

	lagByDevName, cfgByTarget, links := data.lagByDevName, data.cfgByTarget, data.links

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
	allows := func(c *model.DevicePortL2L3Config) bool {
		return c != nil && c.PortMode != "peer_link" && c.PortMode != "stack" &&
			normalizeVLANDomain(c.VLANDomain) == v.VLANDomain && portAllowsVLAN(c, v.VLANID)
	}
	// Seed participation only from ordinary business ports and matching gateways.
	for _, c := range cfgByTarget {
		if allows(c) {
			addDev(c.DeviceID)
		}
	}
	var vlans []model.ProjectVLAN
	for _, planned := range data.vlans {
		vlans = append(vlans, planned)
	}
	for _, r := range data.gateways {
		matches := r.l3.VLANRefID != nil && *r.l3.VLANRefID == v.ID
		// Explicit references are authoritative; dot1q fallback is only for unbound interfaces.
		if r.l3.VLANRefID == nil && r.l3.Dot1QVLANID != nil && *r.l3.Dot1QVLANID == v.VLANID {
			matches = true
		}
		if matches && l3VLANDomain(r.l3, vlans, cfgByTarget) == v.VLANDomain {
			res.Gateways = append(res.Gateways, r.gw)
			addDev(r.gw.DeviceID)
		}
	}
	participants := make(map[string]bool, len(devSet))
	for did := range devSet {
		participants[did] = true
	}
	// Expand only through HA edges, keeping disconnected HA groups isolated.
	haAdj := make(map[string][]string)
	for _, lr := range links {
		if lr.usage == "peer-link" || lr.usage == "stack-link" {
			haAdj[lr.sd] = append(haAdj[lr.sd], lr.dd)
			haAdj[lr.dd] = append(haAdj[lr.dd], lr.sd)
		}
	}
	queue := make([]string, 0, len(participants))
	for did := range participants {
		queue = append(queue, did)
	}
	for i := 0; i < len(queue); i++ {
		for _, next := range haAdj[queue[i]] {
			if !participants[next] {
				participants[next] = true
				queue = append(queue, next)
			}
		}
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
		if isHA && (!participants[lr.sd] || !participants[lr.dd]) {
			continue
		}
		sAllows := isHA || allows(sCfg)
		dAllows := isHA || allows(dCfg)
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
	return res
}
