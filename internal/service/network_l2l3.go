package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"github.com/google/uuid"
	"lingtopo/internal/model"
)

// ---------- LAG CRUD & Sync from Links ----------

func (s *NetworkService) ListLAGs(projectID, deviceID string) ([]model.DeviceLAG, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return listLAGsQ(pdb, deviceID)
}

func listLAGsQ(q sqlQuerier, deviceID string) ([]model.DeviceLAG, error) {
	query := `
		SELECT g.id, g.device_id, COALESCE(d.hostname,''), g.lag_name, g.lag_mode, g.mlag_id, g.description, g.remark
		FROM device_lags g
		LEFT JOIN project_devices d ON d.id = g.device_id
		WHERE 1=1
	`
	var args []any
	if strings.TrimSpace(deviceID) != "" {
		query += ` AND g.device_id = ?`
		args = append(args, strings.TrimSpace(deviceID))
	}
	query += ` ORDER BY COALESCE(d.hostname,'') ASC, g.lag_name ASC`
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	list := make([]model.DeviceLAG, 0)
	idxByKey := make(map[string]int)
	idxByID := make(map[string]int)
	for rows.Next() {
		var it model.DeviceLAG
		var mlag sql.NullInt64
		if err := rows.Scan(&it.ID, &it.DeviceID, &it.Hostname, &it.LAGName, &it.LAGMode, &mlag, &it.Description, &it.Remark); err != nil {
			_ = rows.Close()
			return nil, err
		}
		it.MLAGID = nullIntPtr(mlag)
		it.MemberPorts = []string{}
		idxByKey[it.DeviceID+"::"+strings.ToLower(strings.TrimSpace(it.LAGName))] = len(list)
		idxByID[it.ID] = len(list)
		list = append(list, it)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	// Enrich member ports from project_links
	lRows, err := q.Query(`
		SELECT l.src_device_id, si.port_name, l.dst_device_id, di.port_name, l.link_group
		FROM project_links l
		JOIN device_interfaces si ON si.id = l.src_interface_id
		JOIN device_interfaces di ON di.id = l.dst_interface_id
		WHERE TRIM(l.link_group) != ''
	`)
	if err == nil {
		seen := make(map[string]bool)
		for lRows.Next() {
			var sd, sp, dd, dp, grp string
			if lRows.Scan(&sd, &sp, &dd, &dp, &grp) == nil {
				gkey := strings.ToLower(strings.TrimSpace(grp))
				for _, pair := range []struct{ did, pname string }{{sd, sp}, {dd, dp}} {
					if i, ok := idxByKey[pair.did+"::"+gkey]; ok {
						sk := list[i].ID + "::" + pair.pname
						if !seen[sk] {
							seen[sk] = true
							list[i].MemberPorts = append(list[i].MemberPorts, pair.pname)
						}
					}
				}
			}
		}
		_ = lRows.Close()
	}
	for i := range list {
		sort.Strings(list[i].MemberPorts)
		list[i].MemberCount = len(list[i].MemberPorts)
	}

	// Attach L2/L3 config
	cfgs, err := listPortConfigsQ(q, deviceID)
	if err == nil {
		for i := range cfgs {
			if cfgs[i].TargetType == "lag" {
				if idx, ok := idxByID[cfgs[i].TargetID]; ok {
					cp := cfgs[i]
					list[idx].Config = &cp
				}
			}
		}
	}
	return list, nil
}

func (s *NetworkService) CreateLAG(projectID string, req model.DeviceLAG) (*model.DeviceLAG, error) {
	if strings.TrimSpace(req.DeviceID) == "" || strings.TrimSpace(req.LAGName) == "" {
		return nil, fmt.Errorf("设备 ID 与聚合口名称不能为空")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	id := "lag_" + uuid.NewString()[:12]
	_, err = pdb.Exec(`
		INSERT INTO device_lags (id, device_id, lag_name, lag_mode, mlag_id, description, remark)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, id, strings.TrimSpace(req.DeviceID), strings.TrimSpace(req.LAGName), emptyFallback(strings.TrimSpace(req.LAGMode), "lacp_static"), req.MLAGID, strings.TrimSpace(req.Description), strings.TrimSpace(req.Remark))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("该设备上聚合口 [%s] 已存在", req.LAGName)
		}
		return nil, err
	}
	list, err := listLAGsQ(pdb, req.DeviceID)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("创建聚合口后读取失败")
}

func (s *NetworkService) UpdateLAG(projectID, id string, req model.DeviceLAG) (*model.DeviceLAG, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	_, err = pdb.Exec(`
		UPDATE device_lags SET lag_name=?, lag_mode=?, mlag_id=?, description=?, remark=?
		WHERE id=?
	`, strings.TrimSpace(req.LAGName), emptyFallback(strings.TrimSpace(req.LAGMode), "lacp_static"), req.MLAGID, strings.TrimSpace(req.Description), strings.TrimSpace(req.Remark), id)
	if err != nil {
		return nil, err
	}
	list, err := listLAGsQ(pdb, "")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("聚合口不存在")
}

func (s *NetworkService) DeleteLAG(projectID, id string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`DELETE FROM device_port_l2l3_configs WHERE target_type = 'lag' AND target_id = ?`, id)
	_, err = tx.Exec(`DELETE FROM device_lags WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func syncLAGsFromLinksTx(tx sqlQuerier) (int, error) {
	rows, err := tx.Query(`SELECT src_device_id, dst_device_id, link_group, link_usage FROM project_links WHERE TRIM(link_group) != ''`)
	if err != nil {
		return 0, err
	}
	type pair struct{ devID, name, usage string }
	var pairs []pair
	seen := make(map[string]bool)
	for rows.Next() {
		var sd, dd, grp, usage string
		if rows.Scan(&sd, &dd, &grp, &usage) == nil {
			g := strings.TrimSpace(grp)
			for _, did := range []string{sd, dd} {
				k := did + "::" + strings.ToLower(g)
				if !seen[k] {
					seen[k] = true
					pairs = append(pairs, pair{devID: did, name: g, usage: usage})
				}
			}
		}
	}
	_ = rows.Close()

	created := 0
	for _, p := range pairs {
		var exists int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM device_lags WHERE device_id = ? AND LOWER(TRIM(lag_name)) = LOWER(?)`, p.devID, p.name).Scan(&exists)
		if exists > 0 {
			continue
		}
		id := "lag_" + uuid.NewString()[:12]
		if _, err := tx.Exec(`INSERT INTO device_lags (id, device_id, lag_name, lag_mode, mlag_id, description, remark) VALUES (?, ?, ?, 'lacp_static', NULL, '', '')`, id, p.devID, p.name); err != nil {
			return created, err
		}
		created++
		// Seed port config mode for peer-link / stack-link automatically
		if p.usage == "peer-link" || p.usage == "stack-link" || p.usage == "dad" {
			mode := "peer_link"
			if p.usage == "stack-link" {
				mode = "stack"
			} else if p.usage == "dad" {
				mode = "dad"
			}
			cid := "pcfg_" + uuid.NewString()[:12]
			_, _ = tx.Exec(`INSERT OR IGNORE INTO device_port_l2l3_configs (id, device_id, target_type, target_id, port_mode, pvid_vlan_id, vlan_domain, allowed_vlans_expr, untagged_vlans_expr, tagged_vlans_expr, stp_edge, mtu, description, updated_at) VALUES (?, ?, 'lag', ?, ?, NULL, 'Global', '', '', '', 0, NULL, '', ?)`, cid, p.devID, id, mode, nowTimestamp())
		}
	}
	return created, nil
}

func (s *NetworkService) SyncLAGsFromLinks(projectID string) (int, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return 0, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := syncLAGsFromLinksTx(tx)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// ---------- Port / LAG L2/L3 Configs ----------

func (s *NetworkService) ListPortConfigs(projectID, deviceID string) ([]model.DevicePortL2L3Config, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return listPortConfigsQ(pdb, deviceID)
}

func listPortConfigsQ(q sqlQuerier, deviceID string) ([]model.DevicePortL2L3Config, error) {
	query := `
		SELECT c.id, c.device_id, COALESCE(d.hostname,''), c.target_type, c.target_id,
		       CASE WHEN c.target_type = 'lag' THEN COALESCE((SELECT g.lag_name FROM device_lags g WHERE g.id = c.target_id), '')
		            ELSE COALESCE((SELECT i.port_name FROM device_interfaces i WHERE i.id = c.target_id), '') END AS target_name,
		       c.port_mode, c.pvid_vlan_id, c.vlan_domain, c.allowed_vlans_expr, c.untagged_vlans_expr, c.tagged_vlans_expr,
		       c.stp_edge, c.mtu, c.description, c.updated_at
		FROM device_port_l2l3_configs c
		LEFT JOIN project_devices d ON d.id = c.device_id
		WHERE 1=1
	`
	var args []any
	if strings.TrimSpace(deviceID) != "" {
		query += ` AND c.device_id = ?`
		args = append(args, strings.TrimSpace(deviceID))
	}
	query += ` ORDER BY COALESCE(d.hostname,'') ASC, c.target_type ASC, target_name ASC`
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := make([]model.DevicePortL2L3Config, 0)
	for rows.Next() {
		var it model.DevicePortL2L3Config
		var pvid, mtu sql.NullInt64
		var edge int
		if err := rows.Scan(
			&it.ID, &it.DeviceID, &it.Hostname, &it.TargetType, &it.TargetID, &it.TargetName,
			&it.PortMode, &pvid, &it.VLANDomain, &it.AllowedVLANsExpr, &it.UntaggedVLANsExpr, &it.TaggedVLANsExpr,
			&edge, &mtu, &it.Description, &it.UpdatedAt,
		); err != nil {
			return nil, err
		}
		it.PVIDVLANID = nullIntPtr(pvid)
		it.MTU = nullIntPtr(mtu)
		it.STPEdge = edge == 1
		list = append(list, it)
	}
	return list, rows.Err()
}

func upsertPortConfigTx(tx sqlQuerier, cfg model.DevicePortL2L3Config) error {
	if cfg.TargetType != "interface" && cfg.TargetType != "lag" {
		return fmt.Errorf("无效的 target_type: %s", cfg.TargetType)
	}
	if strings.TrimSpace(cfg.TargetID) == "" || strings.TrimSpace(cfg.DeviceID) == "" {
		return fmt.Errorf("device_id 和 target_id 不能为空")
	}
	// Validate VLAN expressions
	for _, expr := range []string{cfg.AllowedVLANsExpr, cfg.UntaggedVLANsExpr, cfg.TaggedVLANsExpr} {
		if _, _, err := ParseVLANListExpr(expr); err != nil {
			return err
		}
	}
	if cfg.PVIDVLANID != nil && (*cfg.PVIDVLANID < 1 || *cfg.PVIDVLANID > 4094) {
		return fmt.Errorf("PVID VLAN ID 必须在 1 ~ 4094 之间")
	}
	id := cfg.ID
	if strings.TrimSpace(id) == "" {
		id = "pcfg_" + uuid.NewString()[:12]
	}
	now := nowTimestamp()
	_, err := tx.Exec(`
		INSERT INTO device_port_l2l3_configs (
			id, device_id, target_type, target_id, port_mode, pvid_vlan_id, vlan_domain,
			allowed_vlans_expr, untagged_vlans_expr, tagged_vlans_expr, stp_edge, mtu, description, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(target_type, target_id) DO UPDATE SET
			port_mode=excluded.port_mode, pvid_vlan_id=excluded.pvid_vlan_id, vlan_domain=excluded.vlan_domain,
			allowed_vlans_expr=excluded.allowed_vlans_expr, untagged_vlans_expr=excluded.untagged_vlans_expr,
			tagged_vlans_expr=excluded.tagged_vlans_expr, stp_edge=excluded.stp_edge, mtu=excluded.mtu,
			description=excluded.description, updated_at=excluded.updated_at
	`, id, strings.TrimSpace(cfg.DeviceID), cfg.TargetType, strings.TrimSpace(cfg.TargetID),
		emptyFallback(strings.TrimSpace(cfg.PortMode), "unconfigured"), cfg.PVIDVLANID, normalizeVLANDomain(cfg.VLANDomain),
		strings.TrimSpace(cfg.AllowedVLANsExpr), strings.TrimSpace(cfg.UntaggedVLANsExpr), strings.TrimSpace(cfg.TaggedVLANsExpr),
		boolToInt(cfg.STPEdge), cfg.MTU, strings.TrimSpace(cfg.Description), now)
	return err
}

func (s *NetworkService) UpsertPortConfigs(projectID string, configs []model.DevicePortL2L3Config) error {
	if len(configs) == 0 {
		return nil
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, cfg := range configs {
		if err := upsertPortConfigTx(tx, cfg); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---------- L3 Interfaces CRUD & Batch Loopbacks ----------

func (s *NetworkService) ListL3Interfaces(projectID, deviceID, vrfID string) ([]model.DeviceL3Interface, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return listL3InterfacesQ(pdb, deviceID, vrfID)
}

func listL3InterfacesQ(q sqlQuerier, deviceID, vrfID string) ([]model.DeviceL3Interface, error) {
	query := `
		SELECT l.id, l.device_id, COALESCE(d.hostname,''), l.if_type, l.if_name,
		       l.vrf_id, COALESCE(r.name,''), COALESCE(r.color,''),
		       l.vlan_ref_id, COALESCE(v.vlan_id,0), l.dot1q_vlan_id,
		       l.physical_interface_id, COALESCE(pi.port_name,''),
		       l.lag_id, COALESCE(lg.lag_name,''),
		       l.purpose, l.mtu, l.description, l.created_at, l.updated_at
		FROM device_l3_interfaces l
		LEFT JOIN project_devices d ON d.id = l.device_id
		LEFT JOIN project_vrfs r ON r.id = l.vrf_id
		LEFT JOIN project_vlans v ON v.id = l.vlan_ref_id
		LEFT JOIN device_interfaces pi ON pi.id = l.physical_interface_id
		LEFT JOIN device_lags lg ON lg.id = l.lag_id
		WHERE 1=1
	`
	var args []any
	if strings.TrimSpace(deviceID) != "" {
		query += ` AND l.device_id = ?`
		args = append(args, strings.TrimSpace(deviceID))
	}
	if strings.TrimSpace(vrfID) != "" {
		query += ` AND l.vrf_id = ?`
		args = append(args, strings.TrimSpace(vrfID))
	}
	query += ` ORDER BY COALESCE(d.hostname,'') ASC, l.if_type ASC, l.if_name ASC`
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	list := make([]model.DeviceL3Interface, 0)
	idx := make(map[string]int)
	for rows.Next() {
		var it model.DeviceL3Interface
		var vlanRef, physID, lagID sql.NullString
		var dot1q, mtu sql.NullInt64
		if err := rows.Scan(
			&it.ID, &it.DeviceID, &it.Hostname, &it.IfType, &it.IfName,
			&it.VRFId, &it.VRFName, &it.VRFColor,
			&vlanRef, &it.VLANNumber, &dot1q,
			&physID, &it.PhysicalPortName,
			&lagID, &it.LAGName,
			&it.Purpose, &mtu, &it.Description, &it.CreatedAt, &it.UpdatedAt,
		); err != nil {
			_ = rows.Close()
			return nil, err
		}
		it.VLANRefID = nullStringPtr(vlanRef)
		it.Dot1QVLANID = nullIntPtr(dot1q)
		it.PhysicalInterfaceID = nullStringPtr(physID)
		it.LAGID = nullStringPtr(lagID)
		it.MTU = nullIntPtr(mtu)
		it.IPAddresses = []model.ProjectIPAddress{}
		idx[it.ID] = len(list)
		list = append(list, it)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	// Attach IP addresses
	ips, err := listIPAddressesQ(q, vrfID, "", deviceID)
	if err == nil {
		for _, ip := range ips {
			if ip.L3InterfaceID != nil {
				if i, ok := idx[*ip.L3InterfaceID]; ok {
					list[i].IPAddresses = append(list[i].IPAddresses, ip)
				}
			}
		}
	}
	return list, nil
}

func (s *NetworkService) CreateL3Interface(projectID string, req model.DeviceL3Interface) (*model.DeviceL3Interface, error) {
	if strings.TrimSpace(req.DeviceID) == "" || strings.TrimSpace(req.IfName) == "" {
		return nil, fmt.Errorf("设备与三层接口名称不能为空")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	vrfID, err := ensureVRFExistsQ(tx, req.VRFId)
	if err != nil {
		return nil, err
	}
	id := "l3if_" + uuid.NewString()[:12]
	now := nowTimestamp()
	_, err = tx.Exec(`
		INSERT INTO device_l3_interfaces (
			id, device_id, if_type, if_name, vrf_id, vlan_ref_id, dot1q_vlan_id,
			physical_interface_id, lag_id, purpose, mtu, description, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, strings.TrimSpace(req.DeviceID), emptyFallback(strings.TrimSpace(req.IfType), "vlanif"),
		strings.TrimSpace(req.IfName), vrfID, nullableStr(req.VLANRefID), req.Dot1QVLANID,
		nullableStr(req.PhysicalInterfaceID), nullableStr(req.LAGID),
		strings.TrimSpace(req.Purpose), req.MTU, strings.TrimSpace(req.Description), now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("该设备上三层接口 [%s] 已存在", req.IfName)
		}
		return nil, err
	}
	// Auto-register device VRF membership
	_, _ = tx.Exec(`INSERT OR IGNORE INTO device_vrfs (device_id, vrf_id) VALUES (?, ?)`, strings.TrimSpace(req.DeviceID), vrfID)

	// Optional inline IP addresses
	for _, ipReq := range req.IPAddresses {
		addr, aerr := netip.ParseAddr(strings.TrimSpace(ipReq.IPAddr))
		if aerr != nil {
			return nil, fmt.Errorf("IP 地址格式无效: %s", ipReq.IPAddr)
		}
		role := emptyFallback(strings.TrimSpace(ipReq.Role), "host")
		if req.IfType == "loopback" && role == "host" {
			role = "loopback"
		} else if req.IfType == "vlanif" && role == "host" {
			role = "gateway"
		}
		if err := checkIPConflictTx(tx, vrfID, addr.String(), role, ipReq.GatewayGroupID, ""); err != nil {
			return nil, err
		}
		pfxID, pfxBits := findLongestContainingPrefixTx(tx, vrfID, addr)
		maskLen := ipReq.PrefixLen
		if maskLen <= 0 {
			if pfxBits >= 0 {
				maskLen = pfxBits
			} else {
				maskLen = 32
			}
		}
		ver := 4
		if addr.Is6() {
			ver = 6
		}
		aid := "ip_" + uuid.NewString()[:12]
		if _, err := tx.Exec(`
			INSERT INTO project_ip_addresses (id, vrf_id, prefix_id, ip_addr, prefix_len, ip_version, role, status, device_id, l3_interface_id, gateway_group_id, owner_label, is_secondary, remark, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?, ?, ?, ?)
		`, aid, vrfID, nullableStr(pfxID), addr.String(), maskLen, ver, role, strings.TrimSpace(req.DeviceID), id, nullableStr(ipReq.GatewayGroupID), strings.TrimSpace(ipReq.OwnerLabel), boolToInt(ipReq.IsSecondary), strings.TrimSpace(ipReq.Remark), now, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	list, err := listL3InterfacesQ(pdb, req.DeviceID, "")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("创建三层接口后读取失败")
}

func (s *NetworkService) UpdateL3Interface(projectID, id string, req model.DeviceL3Interface) (*model.DeviceL3Interface, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var devID, oldVRF string
	if err := tx.QueryRow(`SELECT device_id, vrf_id FROM device_l3_interfaces WHERE id = ?`, id).Scan(&devID, &oldVRF); err != nil {
		return nil, fmt.Errorf("三层接口不存在")
	}
	vrfID, err := ensureVRFExistsQ(tx, req.VRFId)
	if err != nil {
		return nil, err
	}
	now := nowTimestamp()
	_, err = tx.Exec(`
		UPDATE device_l3_interfaces SET
			if_type=?, if_name=?, vrf_id=?, vlan_ref_id=?, dot1q_vlan_id=?,
			physical_interface_id=?, lag_id=?, purpose=?, mtu=?, description=?, updated_at=?
		WHERE id=?
	`, emptyFallback(strings.TrimSpace(req.IfType), "vlanif"), strings.TrimSpace(req.IfName), vrfID,
		nullableStr(req.VLANRefID), req.Dot1QVLANID, nullableStr(req.PhysicalInterfaceID), nullableStr(req.LAGID),
		strings.TrimSpace(req.Purpose), req.MTU, strings.TrimSpace(req.Description), now, id)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO device_vrfs (device_id, vrf_id) VALUES (?, ?)`, devID, vrfID); err != nil {
		return nil, err
	}
	if oldVRF != vrfID {
		if err := moveInterfaceIPsTx(tx, id, vrfID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	list, err := listL3InterfacesQ(pdb, devID, "")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("三层接口不存在")
}

// moveInterfaceIPsTx validates and rebinds every address before the transaction commits.
func moveInterfaceIPsTx(tx sqlQuerier, interfaceID, vrfID string) error {
	rows, err := tx.Query(`SELECT id, ip_addr, role, gateway_group_id, status FROM project_ip_addresses WHERE l3_interface_id = ?`, interfaceID)
	if err != nil {
		return err
	}
	type address struct {
		id, ip, role, status string
		group                sql.NullString
	}
	var addresses []address
	for rows.Next() {
		var a address
		if err := rows.Scan(&a.id, &a.ip, &a.role, &a.group, &a.status); err != nil {
			_ = rows.Close()
			return err
		}
		addresses = append(addresses, a)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	for _, a := range addresses {
		addr, err := netip.ParseAddr(a.ip)
		if err != nil {
			return err
		}
		if !strings.EqualFold(a.status, "deprecated") {
			if err := checkIPConflictTx(tx, vrfID, addr.String(), a.role, nullStringPtr(a.group), a.id); err != nil {
				return err
			}
		}
		prefixID, _ := findLongestContainingPrefixTx(tx, vrfID, addr)
		if _, err := tx.Exec(`UPDATE project_ip_addresses SET vrf_id = ?, prefix_id = ?, updated_at = ? WHERE id = ?`, vrfID, nullableStr(prefixID), nowTimestamp(), a.id); err != nil {
			return err
		}
	}
	return nil
}

func (s *NetworkService) DeleteL3Interface(projectID, id string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	_, err = pdb.Exec(`DELETE FROM device_l3_interfaces WHERE id = ?`, id)
	return err
}

func (s *NetworkService) BatchCreateLoopbacks(projectID string, req model.BatchLoopbackRequest) (int, error) {
	if len(req.DeviceIDs) == 0 {
		return 0, fmt.Errorf("请至少选择一台设备")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return 0, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var vrfID, cidrStr string
	if err := tx.QueryRow(`SELECT vrf_id, cidr FROM project_ip_prefixes WHERE id = ?`, req.PrefixID).Scan(&vrfID, &cidrStr); err != nil {
		return 0, fmt.Errorf("Loopback 地址池不存在")
	}
	pfx, err := netip.ParsePrefix(cidrStr)
	if err != nil || !pfx.Addr().Is4() {
		return 0, fmt.Errorf("当前批量 Loopback 仅支持 IPv4 地址池")
	}
	pfx = pfx.Masked()
	used := make(map[string]bool)
	iRows, _ := tx.Query(`SELECT ip_addr FROM project_ip_addresses WHERE vrf_id = ? AND status != 'deprecated'`, vrfID)
	if iRows != nil {
		for iRows.Next() {
			var ip string
			if iRows.Scan(&ip) == nil {
				used[ip] = true
			}
		}
		_ = iRows.Close()
	}
	ifName := emptyFallback(strings.TrimSpace(req.IfName), "LoopBack0")
	purpose := emptyFallback(strings.TrimSpace(req.Purpose), "router_id")
	now := nowTimestamp()
	created := 0
	start := uint64(ipv4ToUint32(pfx.Addr()))
	end := start + (uint64(1) << uint64(32-pfx.Bits())) - 1
	cursor := start
	if pfx.Bits() < 31 {
		cursor = start + 1
		end = end - 1
	}
	for _, did := range req.DeviceIDs {
		var exists int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM device_l3_interfaces WHERE device_id = ? AND LOWER(if_name) = LOWER(?)`, did, ifName).Scan(&exists)
		if exists > 0 {
			continue
		}
		var chosen string
		for cursor <= end {
			cand := uint32ToIPv4(uint32(cursor)).String()
			cursor++
			if !used[cand] {
				chosen = cand
				used[cand] = true
				break
			}
		}
		if chosen == "" {
			return created, fmt.Errorf("地址池 %s 剩余地址不足", pfx.String())
		}
		l3ID := "l3if_" + uuid.NewString()[:12]
		if _, err := tx.Exec(`
			INSERT INTO device_l3_interfaces (id, device_id, if_type, if_name, vrf_id, vlan_ref_id, dot1q_vlan_id, physical_interface_id, lag_id, purpose, mtu, description, created_at, updated_at)
			VALUES (?, ?, 'loopback', ?, ?, NULL, NULL, NULL, NULL, ?, NULL, '批量生成 Loopback', ?, ?)
		`, l3ID, did, ifName, vrfID, purpose, now, now); err != nil {
			return created, err
		}
		_, _ = tx.Exec(`INSERT OR IGNORE INTO device_vrfs (device_id, vrf_id) VALUES (?, ?)`, did, vrfID)
		aid := "ip_" + uuid.NewString()[:12]
		if _, err := tx.Exec(`
			INSERT INTO project_ip_addresses (id, vrf_id, prefix_id, ip_addr, prefix_len, ip_version, role, status, device_id, l3_interface_id, gateway_group_id, owner_label, is_secondary, remark, created_at, updated_at)
			VALUES (?, ?, ?, ?, 32, 4, 'loopback', 'active', ?, ?, NULL, ?, 0, '', ?, ?)
		`, aid, vrfID, req.PrefixID, chosen, did, l3ID, ifName, now, now); err != nil {
			return created, err
		}
		created++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return created, nil
}

// ---------- Gateway Groups (VRRP / HSRP / Anycast) ----------

func (s *NetworkService) ListGatewayGroups(projectID string) ([]model.GatewayGroup, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return listGatewayGroupsQ(pdb)
}

func listGatewayGroupsQ(q sqlQuerier) ([]model.GatewayGroup, error) {
	rows, err := q.Query(`
		SELECT g.id, g.vlan_ref_id, COALESCE(v.vlan_id,0), COALESCE(v.name,''),
		       g.prefix_id, COALESCE(p.cidr,''), g.vrf_id, COALESCE(r.name,''),
		       g.mode, g.vrid, g.virtual_ip, g.remark, g.created_at, g.updated_at
		FROM project_gateway_groups g
		LEFT JOIN project_vlans v ON v.id = g.vlan_ref_id
		LEFT JOIN project_ip_prefixes p ON p.id = g.prefix_id
		LEFT JOIN project_vrfs r ON r.id = g.vrf_id
		ORDER BY COALESCE(v.vlan_id,0) ASC, g.virtual_ip ASC
	`)
	if err != nil {
		return nil, err
	}
	list := make([]model.GatewayGroup, 0)
	idx := make(map[string]int)
	for rows.Next() {
		var g model.GatewayGroup
		var vref, pref sql.NullString
		var vrid sql.NullInt64
		if err := rows.Scan(
			&g.ID, &vref, &g.VLANNumber, &g.VLANName,
			&pref, &g.PrefixCIDR, &g.VRFId, &g.VRFName,
			&g.Mode, &vrid, &g.VirtualIP, &g.Remark, &g.CreatedAt, &g.UpdatedAt,
		); err != nil {
			_ = rows.Close()
			return nil, err
		}
		g.VLANRefID = nullStringPtr(vref)
		g.PrefixID = nullStringPtr(pref)
		g.VRID = nullIntPtr(vrid)
		g.Members = []model.GatewayGroupMember{}
		idx[g.ID] = len(list)
		list = append(list, g)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	mRows, err := q.Query(`
		SELECT m.group_id, m.device_id, COALESCE(d.hostname,''), m.l3_interface_id, COALESCE(l.if_name,''),
		       m.member_role, m.priority, m.preempt,
		       COALESCE((SELECT ip_addr FROM project_ip_addresses a WHERE a.l3_interface_id = m.l3_interface_id LIMIT 1), '')
		FROM gateway_group_members m
		LEFT JOIN project_devices d ON d.id = m.device_id
		LEFT JOIN device_l3_interfaces l ON l.id = m.l3_interface_id
		ORDER BY COALESCE(m.priority,0) DESC, COALESCE(d.hostname,'') ASC
	`)
	if err == nil {
		for mRows.Next() {
			var m model.GatewayGroupMember
			var prio sql.NullInt64
			var preempt int
			if mRows.Scan(&m.GroupID, &m.DeviceID, &m.Hostname, &m.L3InterfaceID, &m.IfName, &m.MemberRole, &prio, &preempt, &m.IPAddr) == nil {
				m.Priority = nullIntPtr(prio)
				m.Preempt = preempt == 1
				if i, ok := idx[m.GroupID]; ok {
					list[i].Members = append(list[i].Members, m)
				}
			}
		}
		_ = mRows.Close()
	}
	return list, nil
}

func (s *NetworkService) SaveGatewayGroup(projectID string, req model.GatewayGroup) (*model.GatewayGroup, error) {
	vipAddr, err := netip.ParseAddr(strings.TrimSpace(req.VirtualIP))
	if err != nil {
		return nil, fmt.Errorf("网关虚地址 VIP 格式无效: %s", req.VirtualIP)
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	vrfID, err := ensureVRFExistsQ(tx, req.VRFId)
	if err != nil {
		return nil, err
	}
	mode := emptyFallback(strings.ToLower(strings.TrimSpace(req.Mode)), "vrrp")
	id := strings.TrimSpace(req.ID)
	now := nowTimestamp()
	if id == "" {
		id = "gwg_" + uuid.NewString()[:12]
		if _, err := tx.Exec(`
			INSERT INTO project_gateway_groups (id, vlan_ref_id, prefix_id, vrf_id, mode, vrid, virtual_ip, remark, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, id, nullableStr(req.VLANRefID), nullableStr(req.PrefixID), vrfID, mode, req.VRID, vipAddr.String(), strings.TrimSpace(req.Remark), now, now); err != nil {
			return nil, err
		}
	} else {
		if _, err := tx.Exec(`
			UPDATE project_gateway_groups SET vlan_ref_id=?, prefix_id=?, vrf_id=?, mode=?, vrid=?, virtual_ip=?, remark=?, updated_at=?
			WHERE id=?
		`, nullableStr(req.VLANRefID), nullableStr(req.PrefixID), vrfID, mode, req.VRID, vipAddr.String(), strings.TrimSpace(req.Remark), now, id); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM gateway_group_members WHERE group_id = ?`, id); err != nil {
			return nil, err
		}
	}
	for _, m := range req.Members {
		if strings.TrimSpace(m.L3InterfaceID) == "" || strings.TrimSpace(m.DeviceID) == "" {
			continue
		}
		if _, err := tx.Exec(`
			INSERT INTO gateway_group_members (group_id, device_id, l3_interface_id, member_role, priority, preempt)
			VALUES (?, ?, ?, ?, ?, ?)
		`, id, m.DeviceID, m.L3InterfaceID, emptyFallback(strings.TrimSpace(m.MemberRole), "master"), m.Priority, boolToInt(m.Preempt)); err != nil {
			return nil, err
		}
	}
	// Sync gateway IP entry for VIP/Anycast
	pfxID, pfxBits := findLongestContainingPrefixTx(tx, vrfID, vipAddr)
	if req.PrefixID != nil && *req.PrefixID != "" {
		pfxBits, err = validateAddressPrefixTx(tx, *req.PrefixID, vrfID, vipAddr)
		if err != nil {
			return nil, err
		}
		pfxID = req.PrefixID
	}
	maskLen := 24
	if vipAddr.Is6() {
		maskLen = 64
	}
	if pfxBits >= 0 {
		maskLen = pfxBits
	}
	role := "vip_vrrp"
	if mode == "anycast" {
		role = "anycast_gw"
	}
	if _, err := tx.Exec(`DELETE FROM project_ip_addresses WHERE gateway_group_id = ?`, id); err != nil {
		return nil, err
	}
	if err := checkIPConflictTx(tx, vrfID, vipAddr.String(), role, &id, ""); err != nil {
		return nil, err
	}
	ipVer := 4
	if vipAddr.Is6() {
		ipVer = 6
	}
	aid := "ip_" + uuid.NewString()[:12]
	if _, err := tx.Exec(`
		INSERT INTO project_ip_addresses (id, vrf_id, prefix_id, ip_addr, prefix_len, ip_version, role, status, device_id, l3_interface_id, gateway_group_id, owner_label, is_secondary, remark, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'active', NULL, NULL, ?, ?, 0, '', ?, ?)
	`, aid, vrfID, nullableStr(pfxID), vipAddr.String(), maskLen, ipVer, role, id, strings.ToUpper(mode)+" 网关VIP", now, now); err != nil {
		return nil, err
	}
	if req.PrefixID != nil && *req.PrefixID != "" {
		if _, err := tx.Exec(`UPDATE project_ip_prefixes SET gateway_ip = ?, gateway_mode = ? WHERE id = ?`, vipAddr.String(), mode, *req.PrefixID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	list, err := listGatewayGroupsQ(pdb)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("保存网关组后读取失败")
}

func (s *NetworkService) DeleteGatewayGroup(projectID, id string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`DELETE FROM project_ip_addresses WHERE gateway_group_id = ?`, id)
	_, err = tx.Exec(`DELETE FROM project_gateway_groups WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ---------- HA Domains (M-LAG / Stack) ----------

func (s *NetworkService) ListHADomains(projectID string) ([]model.HADomain, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return listHADomainsQ(pdb)
}

func listHADomainsQ(q sqlQuerier) ([]model.HADomain, error) {
	rows, err := q.Query(`SELECT id, name, domain_type, domain_id_num, member_devices_json, peer_link_group, dad_ip_info, virtual_mac, remark FROM project_ha_domains ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := make([]model.HADomain, 0)
	for rows.Next() {
		var h model.HADomain
		var num sql.NullInt64
		var mJSON string
		if err := rows.Scan(&h.ID, &h.Name, &h.DomainType, &num, &mJSON, &h.PeerLinkGroup, &h.DADIPInfo, &h.VirtualMAC, &h.Remark); err != nil {
			return nil, err
		}
		h.DomainIDNum = nullIntPtr(num)
		_ = json.Unmarshal([]byte(mJSON), &h.Members)
		if h.Members == nil {
			h.Members = []model.HADomainMember{}
		}
		list = append(list, h)
	}
	return list, rows.Err()
}

func (s *NetworkService) SaveHADomain(projectID string, req model.HADomain) (*model.HADomain, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, fmt.Errorf("高可用域名称不能为空")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	mBytes, _ := json.Marshal(req.Members)
	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = "ha_" + uuid.NewString()[:12]
		_, err = pdb.Exec(`
			INSERT INTO project_ha_domains (id, name, domain_type, domain_id_num, member_devices_json, peer_link_group, dad_ip_info, virtual_mac, remark)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, id, strings.TrimSpace(req.Name), emptyFallback(strings.TrimSpace(req.DomainType), "mlag"), req.DomainIDNum, string(mBytes), strings.TrimSpace(req.PeerLinkGroup), strings.TrimSpace(req.DADIPInfo), strings.TrimSpace(req.VirtualMAC), strings.TrimSpace(req.Remark))
	} else {
		_, err = pdb.Exec(`
			UPDATE project_ha_domains SET name=?, domain_type=?, domain_id_num=?, member_devices_json=?, peer_link_group=?, dad_ip_info=?, virtual_mac=?, remark=?
			WHERE id=?
		`, strings.TrimSpace(req.Name), emptyFallback(strings.TrimSpace(req.DomainType), "mlag"), req.DomainIDNum, string(mBytes), strings.TrimSpace(req.PeerLinkGroup), strings.TrimSpace(req.DADIPInfo), strings.TrimSpace(req.VirtualMAC), strings.TrimSpace(req.Remark), id)
	}
	if err != nil {
		return nil, err
	}
	list, err := listHADomainsQ(pdb)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("保存高可用域失败")
}

func (s *NetworkService) DeleteHADomain(projectID, id string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	_, err = pdb.Exec(`DELETE FROM project_ha_domains WHERE id = ?`, id)
	return err
}

// ---------- Quick Link L2/L3 Config Wizard (4 Templates) ----------

func (s *NetworkService) QuickConfigLink(projectID, linkID string, req model.QuickLinkL2L3ConfigRequest) (*model.QuickLinkL2L3ConfigResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var srcDev, srcIf, dstDev, dstIf, linkGroup string
	var srcHost, srcPort, dstHost, dstPort string
	err = tx.QueryRow(`
		SELECT l.src_device_id, l.src_interface_id, l.dst_device_id, l.dst_interface_id, l.link_group,
		       sd.hostname, si.port_name, dd.hostname, di.port_name
		FROM project_links l
		JOIN project_devices sd ON sd.id = l.src_device_id
		JOIN device_interfaces si ON si.id = l.src_interface_id
		JOIN project_devices dd ON dd.id = l.dst_device_id
		JOIN device_interfaces di ON di.id = l.dst_interface_id
		WHERE l.id = ?
	`, linkID).Scan(&srcDev, &srcIf, &dstDev, &dstIf, &linkGroup, &srcHost, &srcPort, &dstHost, &dstPort)
	if err != nil {
		return nil, fmt.Errorf("连线不存在")
	}

	resolveTarget := func(devID, ifID, portName string) (tType, tID, tName string) {
		grp := strings.TrimSpace(linkGroup)
		if grp != "" {
			var lagID string
			if tx.QueryRow(`SELECT id FROM device_lags WHERE device_id = ? AND LOWER(TRIM(lag_name)) = LOWER(?)`, devID, grp).Scan(&lagID) == nil && lagID != "" {
				return "lag", lagID, grp
			}
			// Auto-materialize LAG
			lagID = "lag_" + uuid.NewString()[:12]
			if _, ierr := tx.Exec(`INSERT OR IGNORE INTO device_lags (id, device_id, lag_name, lag_mode, description, remark) VALUES (?, ?, ?, 'lacp_static', '', '')`, lagID, devID, grp); ierr == nil {
				return "lag", lagID, grp
			}
		}
		return "interface", ifID, portName
	}
	sType, sTID, sName := resolveTarget(srcDev, srcIf, srcPort)
	dType, dTID, dName := resolveTarget(dstDev, dstIf, dstPort)
	dom := normalizeVLANDomain(req.VLANDomain)
	res := &model.QuickLinkL2L3ConfigResult{
		LinkID:    linkID,
		Template:  req.Template,
		SrcTarget: srcHost + ":" + sName,
		DstTarget: dstHost + ":" + dName,
	}
	now := nowTimestamp()

	switch req.Template {
	case "l2_trunk":
		if _, _, err := ParseVLANListExpr(req.AllowedVLANsExpr); err != nil {
			return nil, err
		}
		for _, side := range []struct {
			did, tt, tid string
		}{{srcDev, sType, sTID}, {dstDev, dType, dTID}} {
			if err := upsertPortConfigTx(tx, model.DevicePortL2L3Config{
				DeviceID: side.did, TargetType: side.tt, TargetID: side.tid,
				PortMode: "l2_trunk", PVIDVLANID: req.PVIDVLANID, VLANDomain: dom,
				AllowedVLANsExpr: req.AllowedVLANsExpr, MTU: req.MTU,
			}); err != nil {
				return nil, err
			}
		}
		res.SummaryMessage = fmt.Sprintf("已将 %s ↔ %s 配置为双向 Trunk (允许 VLAN: %s)", res.SrcTarget, res.DstTarget, emptyFallback(req.AllowedVLANsExpr, "无"))

	case "l2_access":
		if req.AccessVLANID == nil || *req.AccessVLANID < 1 || *req.AccessVLANID > 4094 {
			return nil, fmt.Errorf("请填写合法的 Access VLAN ID (1~4094)")
		}
		sideMode := emptyFallback(strings.ToLower(strings.TrimSpace(req.AccessSide)), "src")
		apply := func(did, tt, tid string) error {
			return upsertPortConfigTx(tx, model.DevicePortL2L3Config{
				DeviceID: did, TargetType: tt, TargetID: tid,
				PortMode: "l2_access", PVIDVLANID: req.AccessVLANID, VLANDomain: dom,
				STPEdge: req.STPEdge, MTU: req.MTU,
			})
		}
		if sideMode == "src" || sideMode == "both" {
			if err := apply(srcDev, sType, sTID); err != nil {
				return nil, err
			}
		}
		if sideMode == "dst" || sideMode == "both" {
			if err := apply(dstDev, dType, dTID); err != nil {
				return nil, err
			}
		}
		res.SummaryMessage = fmt.Sprintf("已配置 Access VLAN %d (%s)", *req.AccessVLANID, sideMode)

	case "l3_p2p":
		vrfID, err := ensureVRFExistsQ(tx, req.VRFId)
		if err != nil {
			return nil, err
		}
		var sub netip.Prefix
		var subID string
		var srcIP, dstIP string
		ipVersion := 4
		maskLen := req.P2PMaskLen
		if maskLen != 31 {
			maskLen = 30
		}
		if strings.TrimSpace(req.SrcIP) != "" || strings.TrimSpace(req.DstIP) != "" {
			sa, e1 := netip.ParseAddr(strings.TrimSpace(req.SrcIP))
			da, e2 := netip.ParseAddr(strings.TrimSpace(req.DstIP))
			if e1 != nil || e2 != nil || sa.Is4() != da.Is4() || sa == da || sa.Zone() != "" || da.Zone() != "" {
				return nil, fmt.Errorf("源目 IP 格式无效")
			}
			if sa.Is6() {
				ipVersion = 6
				maskLen = req.P2PMaskLen
				if maskLen == 0 {
					maskLen = 127
				}
				if maskLen < 1 || maskLen > 127 {
					return nil, fmt.Errorf("IPv6 P2P 掩码必须在 1~127 之间")
				}
			}
			srcIP, dstIP = sa.String(), da.String()
			sub = netip.PrefixFrom(sa, maskLen).Masked()
			if !sub.Contains(da) {
				return nil, fmt.Errorf("源目 IP 必须位于同一子网")
			}
		} else if strings.TrimSpace(req.P2PCIDR) != "" {
			p, perr := netip.ParsePrefix(strings.TrimSpace(req.P2PCIDR))
			if perr != nil || !p.Addr().Is4() || (p.Bits() != 30 && p.Bits() != 31) {
				return nil, fmt.Errorf("P2P CIDR 格式无效")
			}
			sub = p.Masked()
			maskLen = sub.Bits()
			base := ipv4ToUint32(sub.Addr())
			if maskLen == 31 {
				srcIP, dstIP = uint32ToIPv4(base).String(), uint32ToIPv4(base+1).String()
			} else {
				srcIP, dstIP = uint32ToIPv4(base+1).String(), uint32ToIPv4(base+2).String()
			}
		} else if strings.TrimSpace(req.P2PPoolID) != "" {
			var poolCIDR, nodeType string
			if err := tx.QueryRow(`SELECT vrf_id, cidr, node_type FROM project_ip_prefixes WHERE id = ?`, req.P2PPoolID).Scan(&vrfID, &poolCIDR, &nodeType); err != nil {
				return nil, fmt.Errorf("P2P 地址池不存在")
			}
			if nodeType != "container" && nodeType != "p2p_pool" {
				return nil, fmt.Errorf("仅允许在容器网段(container)或P2P地址池(p2p_pool)下分配互联子网")
			}
			pool, perr := netip.ParsePrefix(poolCIDR)
			if perr != nil || !pool.Addr().Is4() {
				return nil, fmt.Errorf("地址池格式无效")
			}
			var existing []netip.Prefix
			pRows, err := tx.Query(`SELECT cidr FROM project_ip_prefixes WHERE vrf_id = ? AND ip_version = 4 AND node_type NOT IN ('container', 'p2p_pool') AND id != ?`, vrfID, req.P2PPoolID)
			if err != nil {
				return nil, err
			}
			if pRows != nil {
				for pRows.Next() {
					var c string
					if pRows.Scan(&c) == nil {
						if ep, eerr := netip.ParsePrefix(c); eerr == nil {
							existing = append(existing, ep.Masked())
						}
					}
				}
				_ = pRows.Close()
			}
			var ok bool
			sub, ok = findNextFreeSubnetV4(pool, maskLen, existing)
			if !ok {
				return nil, fmt.Errorf("地址池 %s 中无可用 /%d 子网", poolCIDR, maskLen)
			}
			subID = "pfx_" + uuid.NewString()[:12]
			if _, err := tx.Exec(`INSERT INTO project_ip_prefixes (id, vrf_id, parent_id, cidr, ip_version, prefix_len, node_type, status, name, vlan_id, gateway_ip, gateway_mode, dhcp_mode, dhcp_range, region, room, remark, created_at, updated_at) VALUES (?, ?, ?, ?, 4, ?, 'subnet', 'active', ?, NULL, '', 'none', 'none', '', '', '', '', ?, ?)`,
				subID, vrfID, req.P2PPoolID, sub.String(), maskLen, fmt.Sprintf("P2P %s↔%s", srcHost, dstHost), now, now); err != nil {
				return nil, err
			}
			base := ipv4ToUint32(sub.Addr())
			if maskLen == 31 {
				srcIP, dstIP = uint32ToIPv4(base).String(), uint32ToIPv4(base+1).String()
			} else {
				srcIP, dstIP = uint32ToIPv4(base+1).String(), uint32ToIPv4(base+2).String()
			}
		} else {
			return nil, fmt.Errorf("请选择 P2P 地址池或填写子网 CIDR / 两端 IP")
		}
		if subID == "" {
			err := tx.QueryRow(`SELECT id FROM project_ip_prefixes WHERE vrf_id = ? AND cidr = ?`, vrfID, sub.String()).Scan(&subID)
			if err != nil && err != sql.ErrNoRows {
				return nil, err
			}
			if err := validateLeafOverlapTx(tx, vrfID, subID, "subnet", sub); err != nil {
				return nil, err
			}
			if subID == "" {
				subID = "pfx_" + uuid.NewString()[:12]
				if _, err := tx.Exec(`INSERT INTO project_ip_prefixes (id, vrf_id, parent_id, cidr, ip_version, prefix_len, node_type, status, name, vlan_id, gateway_ip, gateway_mode, dhcp_mode, dhcp_range, region, room, remark, created_at, updated_at) VALUES (?, ?, NULL, ?, ?, ?, 'subnet', 'active', ?, NULL, '', 'none', 'none', '', '', '', '', ?, ?)`,
					subID, vrfID, sub.String(), ipVersion, maskLen, fmt.Sprintf("P2P %s↔%s", srcHost, dstHost), now, now); err != nil {
					return nil, err
				}
			}
		}

		for _, side := range []struct {
			did, tt, tid, tname, ip string
		}{
			{srcDev, sType, sTID, sName, srcIP},
			{dstDev, dType, dTID, dName, dstIP},
		} {
			if err := upsertPortConfigTx(tx, model.DevicePortL2L3Config{
				DeviceID: side.did, TargetType: side.tt, TargetID: side.tid, PortMode: "l3_routed", MTU: req.MTU,
			}); err != nil {
				return nil, err
			}
			ifType := "routed_port"
			var physPtr, lagPtr *string
			if side.tt == "lag" {
				ifType = "routed_lag"
				lagPtr = &side.tid
			} else {
				physPtr = &side.tid
			}
			var l3ID, oldVRF string
			lookupErr := tx.QueryRow(`SELECT id, vrf_id FROM device_l3_interfaces WHERE device_id = ? AND LOWER(if_name) = LOWER(?)`, side.did, side.tname).Scan(&l3ID, &oldVRF)
			if lookupErr != nil && lookupErr != sql.ErrNoRows {
				return nil, lookupErr
			}
			if lookupErr == sql.ErrNoRows {
				l3ID = "l3if_" + uuid.NewString()[:12]
				if _, err := tx.Exec(`
					INSERT INTO device_l3_interfaces (id, device_id, if_type, if_name, vrf_id, vlan_ref_id, dot1q_vlan_id, physical_interface_id, lag_id, purpose, mtu, description, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, NULL, NULL, ?, ?, 'p2p', ?, '', ?, ?)
				`, l3ID, side.did, ifType, side.tname, vrfID, nullableStr(physPtr), nullableStr(lagPtr), req.MTU, now, now); err != nil {
					return nil, err
				}
			}
			// The old primary is replaced, not migrated; only retained addresses need validation.
			if _, err := tx.Exec(`DELETE FROM project_ip_addresses WHERE l3_interface_id = ? AND is_secondary = 0`, l3ID); err != nil {
				return nil, err
			}
			if lookupErr == nil && oldVRF != vrfID {
				if err := moveInterfaceIPsTx(tx, l3ID, vrfID); err != nil {
					return nil, err
				}
				if _, err := tx.Exec(`UPDATE device_l3_interfaces SET vrf_id = ?, updated_at = ? WHERE id = ?`, vrfID, now, l3ID); err != nil {
					return nil, err
				}
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO device_vrfs (device_id, vrf_id) VALUES (?, ?)`, side.did, vrfID); err != nil {
				return nil, err
			}
			if err := checkIPConflictTx(tx, vrfID, side.ip, "p2p", nil, ""); err != nil {
				return nil, err
			}
			aid := "ip_" + uuid.NewString()[:12]
			pfxRef, _ := findLongestContainingPrefixTx(tx, vrfID, netip.MustParseAddr(side.ip))
			if _, err := tx.Exec(`
				INSERT INTO project_ip_addresses (id, vrf_id, prefix_id, ip_addr, prefix_len, ip_version, role, status, device_id, l3_interface_id, gateway_group_id, owner_label, is_secondary, remark, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, 'p2p', 'active', ?, ?, NULL, '', 0, '', ?, ?)
			`, aid, vrfID, nullableStr(pfxRef), side.ip, maskLen, ipVersion, side.did, l3ID, now, now); err != nil {
				return nil, err
			}
		}
		res.AllocatedCIDR = sub.String()
		res.SrcIP = srcIP
		res.DstIP = dstIP
		if err := recomputePrefixParentsTx(tx, vrfID); err != nil {
			return nil, err
		}
		res.SummaryMessage = fmt.Sprintf("已配置三层 P2P %s (%s: %s ↔ %s: %s)", sub.String(), res.SrcTarget, srcIP, res.DstTarget, dstIP)

	case "l3_subif_trunk":
		ids, isAll, err := ParseVLANListExpr(req.AllowedVLANsExpr)
		if err != nil {
			return nil, err
		}
		if isAll || len(ids) == 0 {
			return nil, fmt.Errorf("请指定具体的子接口 VLAN 列表（如 10,20,30）")
		}
		vrfID, err := ensureVRFExistsQ(tx, req.VRFId)
		if err != nil {
			return nil, err
		}
		subSide := emptyFallback(strings.ToLower(strings.TrimSpace(req.SubIfSide)), "dst")
		trunkDev, trunkTT, trunkTID := srcDev, sType, sTID
		subDev, subTT, subTID, subName := dstDev, dType, dTID, dName
		if subSide == "src" {
			trunkDev, trunkTT, trunkTID = dstDev, dType, dTID
			subDev, subTT, subTID, subName = srcDev, sType, sTID, sName
		}
		if err := upsertPortConfigTx(tx, model.DevicePortL2L3Config{
			DeviceID: trunkDev, TargetType: trunkTT, TargetID: trunkTID,
			PortMode: "l2_trunk", PVIDVLANID: req.PVIDVLANID, VLANDomain: dom, AllowedVLANsExpr: FormatVLANListExpr(ids), MTU: req.MTU,
		}); err != nil {
			return nil, err
		}
		if err := upsertPortConfigTx(tx, model.DevicePortL2L3Config{
			DeviceID: subDev, TargetType: subTT, TargetID: subTID,
			PortMode: "l3_subif_parent", VLANDomain: dom, AllowedVLANsExpr: FormatVLANListExpr(ids), MTU: req.MTU,
		}); err != nil {
			return nil, err
		}
		created := 0
		for _, vid := range ids {
			ifName := fmt.Sprintf("%s.%d", subName, vid)
			var exists int
			_ = tx.QueryRow(`SELECT COUNT(*) FROM device_l3_interfaces WHERE device_id = ? AND LOWER(if_name) = LOWER(?)`, subDev, ifName).Scan(&exists)
			if exists > 0 {
				continue
			}
			var vlanRef sql.NullString
			_ = tx.QueryRow(`SELECT id FROM project_vlans WHERE vlan_domain = ? AND vlan_id = ?`, dom, vid).Scan(&vlanRef)
			var physPtr, lagPtr *string
			if subTT == "lag" {
				lagPtr = &subTID
			} else {
				physPtr = &subTID
			}
			l3ID := "l3if_" + uuid.NewString()[:12]
			if _, err := tx.Exec(`
				INSERT INTO device_l3_interfaces (id, device_id, if_type, if_name, vrf_id, vlan_ref_id, dot1q_vlan_id, physical_interface_id, lag_id, purpose, mtu, description, created_at, updated_at)
				VALUES (?, ?, 'sub_interface', ?, ?, ?, ?, ?, ?, 'gateway', ?, '', ?, ?)
			`, l3ID, subDev, ifName, vrfID, nullableStr(nullStringPtr(vlanRef)), vid, nullableStr(physPtr), nullableStr(lagPtr), req.MTU, now, now); err == nil {
				created++
			}
		}
		res.CreatedSubIfs = created
		res.SummaryMessage = fmt.Sprintf("已配置 Trunk ↔ 子接口父口，新建 %d 个 Dot1Q 子接口", created)

	default:
		return nil, fmt.Errorf("不支持的快捷模板: %s", req.Template)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return res, nil
}

// ---------- Bootstrap Skeleton from L1 Physical Topology ----------

func (s *NetworkService) BootstrapFromPhysical(projectID string, req model.BootstrapNetworkRequest) (*model.BootstrapNetworkResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res := &model.BootstrapNetworkResult{Messages: []string{}}
	now := nowTimestamp()

	if req.SyncLAGs {
		n, err := syncLAGsFromLinksTx(tx)
		if err != nil {
			return nil, err
		}
		res.CreatedLAGs = n
		res.Messages = append(res.Messages, fmt.Sprintf("已同步物化 %d 个聚合口 (Eth-Trunk/Bond)", n))
	}

	if req.SyncHADomains {
		lRows, _ := tx.Query(`SELECT src_device_id, dst_device_id, link_usage, link_group FROM project_links WHERE link_usage IN ('peer-link', 'stack-link')`)
		type haCand struct{ a, b, usage, grp string }
		seenPair := make(map[string]bool)
		var cands []haCand
		if lRows != nil {
			for lRows.Next() {
				var sd, dd, usage, grp string
				if lRows.Scan(&sd, &dd, &usage, &grp) == nil && sd != dd {
					a, b := canonicalPair(sd, dd)
					pk := a + "::" + b + "::" + usage
					if !seenPair[pk] {
						seenPair[pk] = true
						cands = append(cands, haCand{a: a, b: b, usage: usage, grp: grp})
					}
				}
			}
			_ = lRows.Close()
		}
		for _, c := range cands {
			var haHost string
			var hbHost string
			_ = tx.QueryRow(`SELECT hostname FROM project_devices WHERE id = ?`, c.a).Scan(&haHost)
			_ = tx.QueryRow(`SELECT hostname FROM project_devices WHERE id = ?`, c.b).Scan(&hbHost)
			dt := "mlag"
			label := "MLAG"
			if c.usage == "stack-link" {
				dt = "stack"
				label = "STACK"
			}
			name := fmt.Sprintf("%s-%s_%s", label, haHost, hbHost)
			var exists int
			_ = tx.QueryRow(`SELECT COUNT(*) FROM project_ha_domains WHERE name = ?`, name).Scan(&exists)
			if exists > 0 {
				continue
			}
			members := []model.HADomainMember{
				{DeviceID: c.a, Hostname: haHost, Role: "primary"},
				{DeviceID: c.b, Hostname: hbHost, Role: "secondary"},
			}
			mJSON, _ := json.Marshal(members)
			id := "ha_" + uuid.NewString()[:12]
			if _, err := tx.Exec(`INSERT INTO project_ha_domains (id, name, domain_type, domain_id_num, member_devices_json, peer_link_group, dad_ip_info, virtual_mac, remark) VALUES (?, ?, ?, NULL, ?, ?, '', '', '从物理拓扑推导')`,
				id, name, dt, string(mJSON), c.grp); err == nil {
				res.CreatedHADomains++
			}
		}
		res.Messages = append(res.Messages, fmt.Sprintf("已自动识别创建 %d 个高可用域 (M-LAG/堆叠)", res.CreatedHADomains))
	}

	if req.SyncMgmtIPs {
		var mgmtCIDR string
		_ = tx.QueryRow(`SELECT value FROM project_meta WHERE key = 'settings_mgmt_subnet_cidr'`).Scan(&mgmtCIDR)
		if strings.TrimSpace(mgmtCIDR) != "" {
			if p, perr := netip.ParsePrefix(strings.TrimSpace(mgmtCIDR)); perr == nil {
				p = p.Masked()
				var exists int
				_ = tx.QueryRow(`SELECT COUNT(*) FROM project_ip_prefixes WHERE vrf_id = ? AND cidr = ?`, model.DefaultVRFId, p.String()).Scan(&exists)
				if exists == 0 {
					pid := "pfx_" + uuid.NewString()[:12]
					ver := 4
					if p.Addr().Is6() {
						ver = 6
					}
					if _, err := tx.Exec(`INSERT INTO project_ip_prefixes (id, vrf_id, parent_id, cidr, ip_version, prefix_len, node_type, status, name, vlan_id, gateway_ip, gateway_mode, dhcp_mode, dhcp_range, region, room, remark, created_at, updated_at) VALUES (?, ?, NULL, ?, ?, ?, 'mgmt_pool', 'active', '带外管理网段', NULL, ?, 'single', 'none', '', '', '', '从项目设置导入', ?, ?)`,
						pid, model.DefaultVRFId, p.String(), ver, p.Bits(), defaultGatewayForPrefix(p, "first"), now, now); err == nil {
						res.CreatedPrefixes++
					}
				}
			}
		}
		dRows, _ := tx.Query(`SELECT id, hostname, mgmt_ip FROM project_devices WHERE TRIM(mgmt_ip) != ''`)
		type devIP struct{ id, host, ip string }
		var devs []devIP
		if dRows != nil {
			for dRows.Next() {
				var d devIP
				if dRows.Scan(&d.id, &d.host, &d.ip) == nil {
					devs = append(devs, d)
				}
			}
			_ = dRows.Close()
		}
		for _, d := range devs {
			if err := syncDeviceMgmtIPToIPAMTx(tx, d.id, d.host, d.ip, now); err == nil {
				res.SyncedMgmtIPs++
			}
		}
		res.Messages = append(res.Messages, fmt.Sprintf("已同步 %d 台设备的管理 IP 到 IPAM", res.SyncedMgmtIPs))
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	if strings.TrimSpace(req.LoopbackPoolID) != "" {
		tierSet := make(map[string]bool)
		for _, t := range req.LoopbackTiers {
			tierSet[strings.TrimSpace(t)] = true
		}
		dRows, _ := pdb.Query(`SELECT id, tier FROM project_devices WHERE status != 'retired' AND category != 'Accessory'`)
		var devIDs []string
		if dRows != nil {
			for dRows.Next() {
				var id, tier string
				if dRows.Scan(&id, &tier) == nil {
					if len(tierSet) == 0 || tierSet[strings.TrimSpace(tier)] {
						devIDs = append(devIDs, id)
					}
				}
			}
			_ = dRows.Close()
		}
		if len(devIDs) > 0 {
			lbCnt, err := s.BatchCreateLoopbacks(projectID, model.BatchLoopbackRequest{
				PrefixID: req.LoopbackPoolID, DeviceIDs: devIDs, IfName: "LoopBack0", Purpose: "router_id",
			})
			if err != nil {
				res.Messages = append(res.Messages, fmt.Sprintf("Loopback 分配部分完成 (%d 台): %v", lbCnt, err))
			} else {
				res.CreatedLoopbacks = lbCnt
				res.Messages = append(res.Messages, fmt.Sprintf("已批量生成 %d 个 LoopBack0 接口", lbCnt))
			}
		}
	}
	return res, nil
}
