package service

import (
	"database/sql"
	"encoding/binary"
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"github.com/google/uuid"
	"lingtopo/internal/model"
)

func ipv4ToUint32(addr netip.Addr) uint32 {
	b := addr.As4()
	return binary.BigEndian.Uint32(b[:])
}

func uint32ToIPv4(v uint32) netip.Addr {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return netip.AddrFrom4(b)
}

func usableHostsForPrefix(pfx netip.Prefix) int64 {
	if !pfx.IsValid() {
		return 0
	}
	if pfx.Addr().Is4() {
		bits := 32 - pfx.Bits()
		if bits == 0 {
			return 1
		}
		if bits == 1 {
			return 2 // RFC 3021 /31
		}
		total := int64(1) << bits
		if total >= 2 {
			return total - 2
		}
		return total
	}
	bits := 128 - pfx.Bits()
	if bits > 62 {
		return 1 << 62
	}
	return int64(1) << bits
}

func defaultGatewayForPrefix(pfx netip.Prefix, policy string) string {
	if !pfx.IsValid() || !pfx.Addr().Is4() {
		return ""
	}
	if pfx.Bits() >= 31 {
		return ""
	}
	start := ipv4ToUint32(pfx.Masked().Addr())
	end := start + (uint32(1) << uint32(32-pfx.Bits())) - 1
	if policy == "last" {
		return uint32ToIPv4(end - 1).String()
	}
	return uint32ToIPv4(start + 1).String()
}

func prefixesOverlap(a, b netip.Prefix) bool {
	return a.IsValid() && b.IsValid() && a.Overlaps(b)
}

func prefixStrictlyContains(outer, inner netip.Prefix) bool {
	if !outer.IsValid() || !inner.IsValid() {
		return false
	}
	return outer.Addr().Is4() == inner.Addr().Is4() && outer.Bits() < inner.Bits() && outer.Contains(inner.Addr())
}

// ComputeFreeGapsV4 computes contiguous unallocated CIDR blocks inside parent.
// Caps output at 64 blocks to keep UI and memory bounded on huge containers.
func ComputeFreeGapsV4(parent netip.Prefix, children []netip.Prefix) []model.FreePrefixGap {
	if !parent.IsValid() || !parent.Addr().Is4() {
		return nil
	}
	parent = parent.Masked()
	pStart := uint64(ipv4ToUint32(parent.Addr()))
	pSize := uint64(1) << uint64(32-parent.Bits())
	pEnd := pStart + pSize - 1

	type interval struct{ s, e uint64 }
	var used []interval
	for _, ch := range children {
		if !ch.IsValid() || !ch.Addr().Is4() || !parent.Overlaps(ch) {
			continue
		}
		cm := ch.Masked()
		cs := uint64(ipv4ToUint32(cm.Addr()))
		ce := cs + (uint64(1) << uint64(32-cm.Bits())) - 1
		if cs < pStart {
			cs = pStart
		}
		if ce > pEnd {
			ce = pEnd
		}
		used = append(used, interval{s: cs, e: ce})
	}
	sort.Slice(used, func(i, j int) bool {
		if used[i].s != used[j].s {
			return used[i].s < used[j].s
		}
		return used[i].e < used[j].e
	})
	var merged []interval
	for _, iv := range used {
		if len(merged) == 0 || iv.s > merged[len(merged)-1].e+1 {
			merged = append(merged, iv)
		} else if iv.e > merged[len(merged)-1].e {
			merged[len(merged)-1].e = iv.e
		}
	}

	var gaps []model.FreePrefixGap
	emitRange := func(lo, hi uint64) {
		cur := lo
		for cur <= hi && len(gaps) < 64 {
			rem := hi - cur + 1
			// Largest power-of-two block aligned at cur and <= rem
			var block uint64 = 1
			bits := 0
			for (block<<1) <= rem && (cur%(block<<1)) == 0 && bits < 32 {
				block <<= 1
				bits++
			}
			pfxLen := 32 - bits
			max24 := int64(0)
			if pfxLen <= 24 {
				max24 = int64(1) << (24 - pfxLen)
			}
			gaps = append(gaps, model.FreePrefixGap{
				CIDR:      fmt.Sprintf("%s/%d", uint32ToIPv4(uint32(cur)).String(), pfxLen),
				PrefixLen: pfxLen,
				Size:      int64(block),
				MaxSub24:  max24,
			})
			cur += block
		}
	}

	cursor := pStart
	for _, iv := range merged {
		if iv.s > cursor {
			emitRange(cursor, iv.s-1)
		}
		cursor = iv.e + 1
		if len(gaps) >= 64 {
			break
		}
	}
	if cursor <= pEnd && len(gaps) < 64 {
		emitRange(cursor, pEnd)
	}
	return gaps
}

func findNextFreeSubnetV4(parent netip.Prefix, targetBits int, existing []netip.Prefix) (netip.Prefix, bool) {
	parent = parent.Masked()
	if !parent.Addr().Is4() || targetBits <= parent.Bits() || targetBits > 31 {
		return netip.Prefix{}, false
	}
	step := uint64(1) << uint64(32-targetBits)
	pStart := uint64(ipv4ToUint32(parent.Addr()))
	pEnd := pStart + (uint64(1) << uint64(32-parent.Bits())) - 1
	type interval struct{ start, end uint64 }
	var used []interval
	for _, ex := range existing {
		if !ex.IsValid() || !ex.Addr().Is4() || !parent.Overlaps(ex) {
			continue
		}
		start := uint64(ipv4ToUint32(ex.Masked().Addr()))
		used = append(used, interval{start, start + (uint64(1) << uint64(32-ex.Bits())) - 1})
	}
	sort.Slice(used, func(i, j int) bool { return used[i].start < used[j].start })
	cur := pStart
	for _, ex := range used {
		if ex.end < cur {
			continue
		}
		if cur+step-1 < ex.start {
			break
		}
		cur = (ex.end + 1 + step - 1) / step * step
	}
	if cur+step-1 <= pEnd {
		return netip.PrefixFrom(uint32ToIPv4(uint32(cur)), targetBits), true
	}
	return netip.Prefix{}, false
}

// ---------- Prefix CRUD & Tree ----------

func (s *NetworkService) ListPrefixes(projectID, vrfID, nodeType string, includeTree bool) ([]model.ProjectIPPrefix, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return listPrefixesQ(pdb, vrfID, nodeType, includeTree)
}

func listPrefixesQ(q sqlQuerier, vrfID, nodeType string, includeTree bool) ([]model.ProjectIPPrefix, error) {
	query := `
		SELECT p.id, p.vrf_id, COALESCE(r.name,''), COALESCE(r.color,''),
		       p.parent_id, p.cidr, p.ip_version, p.prefix_len, p.node_type, p.status,
		       p.name, p.vlan_id, COALESCE(v.vlan_id,0), COALESCE(v.name,''),
		       p.gateway_ip, p.gateway_mode, p.dhcp_mode, p.dhcp_range,
		       p.region, p.room, p.remark, p.created_at, p.updated_at
		FROM project_ip_prefixes p
		LEFT JOIN project_vrfs r ON r.id = p.vrf_id
		LEFT JOIN project_vlans v ON v.id = p.vlan_id
		WHERE 1=1
	`
	var args []any
	if strings.TrimSpace(vrfID) != "" {
		query += ` AND p.vrf_id = ?`
		args = append(args, strings.TrimSpace(vrfID))
	}
	if strings.TrimSpace(nodeType) != "" {
		query += ` AND p.node_type = ?`
		args = append(args, strings.TrimSpace(nodeType))
	}
	query += ` ORDER BY p.vrf_id ASC, p.ip_version ASC, p.prefix_len ASC, p.cidr ASC`

	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	list := make([]model.ProjectIPPrefix, 0)
	idx := make(map[string]int)
	for rows.Next() {
		var p model.ProjectIPPrefix
		var parentID, vlanRefID sql.NullString
		if err := rows.Scan(
			&p.ID, &p.VRFId, &p.VRFName, &p.VRFColor,
			&parentID, &p.CIDR, &p.IPVersion, &p.PrefixLen, &p.NodeType, &p.Status,
			&p.Name, &vlanRefID, &p.VLANNumber, &p.VLANName,
			&p.GatewayIP, &p.GatewayMode, &p.DHCPMode, &p.DHCPRange,
			&p.Region, &p.Room, &p.Remark, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			_ = rows.Close()
			return nil, err
		}
		p.ParentID = nullStringPtr(parentID)
		p.VLANRefID = nullStringPtr(vlanRefID)
		if pfx, perr := netip.ParsePrefix(p.CIDR); perr == nil {
			p.UsableHosts = usableHostsForPrefix(pfx)
		}
		idx[p.ID] = len(list)
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	// IP counts per prefix
	ipRows, err := q.Query(`SELECT prefix_id, COUNT(*) FROM project_ip_addresses WHERE prefix_id IS NOT NULL AND status != 'deprecated' GROUP BY prefix_id`)
	if err == nil {
		for ipRows.Next() {
			var pid string
			var cnt int
			if ipRows.Scan(&pid, &cnt) == nil {
				if i, ok := idx[pid]; ok {
					list[i].AllocatedCount = cnt
				}
			}
		}
		_ = ipRows.Close()
	}

	// Build direct child map for counts & gaps
	childrenByParent := make(map[string][]netip.Prefix)
	childIDsByParent := make(map[string][]int)
	for i := range list {
		if list[i].ParentID != nil {
			pid := *list[i].ParentID
			if _, ok := idx[pid]; ok {
				childIDsByParent[pid] = append(childIDsByParent[pid], i)
				if pfx, perr := netip.ParsePrefix(list[i].CIDR); perr == nil {
					childrenByParent[pid] = append(childrenByParent[pid], pfx)
				}
			}
		}
	}
	for i := range list {
		list[i].ChildCount = len(childIDsByParent[list[i].ID])
		if list[i].NodeType == "container" || list[i].ChildCount > 0 {
			if pfx, perr := netip.ParsePrefix(list[i].CIDR); perr == nil && pfx.Addr().Is4() {
				list[i].FreeGaps = ComputeFreeGapsV4(pfx, childrenByParent[list[i].ID])
			}
		}
		if list[i].UsableHosts > 0 {
			util := float64(list[i].AllocatedCount) * 100.0 / float64(list[i].UsableHosts)
			if util > 100 {
				util = 100
			}
			list[i].Utilization = float64(int(util*10+0.5)) / 10
		}
	}

	if !includeTree {
		return list, nil
	}
	// Construct nested tree
	var build func(parentID string) []model.ProjectIPPrefix
	build = func(parentID string) []model.ProjectIPPrefix {
		out := make([]model.ProjectIPPrefix, 0)
		for _, childIdx := range childIDsByParent[parentID] {
			node := list[childIdx]
			node.Children = build(node.ID)
			out = append(out, node)
		}
		return out
	}
	roots := make([]model.ProjectIPPrefix, 0)
	for i := range list {
		if list[i].ParentID == nil {
			node := list[i]
			node.Children = build(node.ID)
			roots = append(roots, node)
		} else if _, ok := idx[*list[i].ParentID]; !ok {
			node := list[i]
			node.Children = build(node.ID)
			roots = append(roots, node)
		}
	}
	return roots, nil
}

func recomputePrefixParentsTx(tx sqlQuerier, vrfID string) error {
	rows, err := tx.Query(`SELECT id, cidr, ip_version FROM project_ip_prefixes WHERE vrf_id = ?`, vrfID)
	if err != nil {
		return err
	}
	type item struct {
		id  string
		pfx netip.Prefix
		ver int
	}
	var items []item
	for rows.Next() {
		var it item
		var cidr string
		if rows.Scan(&it.id, &cidr, &it.ver) == nil {
			if p, perr := netip.ParsePrefix(cidr); perr == nil {
				it.pfx = p.Masked()
				items = append(items, it)
			}
		}
	}
	_ = rows.Close()

	for i := range items {
		var bestID string
		bestBits := -1
		for j := range items {
			if i == j || items[i].ver != items[j].ver {
				continue
			}
			if prefixStrictlyContains(items[j].pfx, items[i].pfx) && items[j].pfx.Bits() > bestBits {
				bestBits = items[j].pfx.Bits()
				bestID = items[j].id
			}
		}
		if _, err := tx.Exec(`UPDATE project_ip_prefixes SET parent_id = ? WHERE id = ?`, nullableStrVal(bestID), items[i].id); err != nil {
			return err
		}
	}

	// Also re-assign IP addresses to their longest containing prefix in this VRF
	ipRows, err := tx.Query(`SELECT id, ip_addr, ip_version FROM project_ip_addresses WHERE vrf_id = ?`, vrfID)
	if err != nil {
		return err
	}
	type ipItem struct {
		id   string
		addr netip.Addr
		ver  int
	}
	var ips []ipItem
	for ipRows.Next() {
		var it ipItem
		var raw string
		if ipRows.Scan(&it.id, &raw, &it.ver) == nil {
			if a, aerr := netip.ParseAddr(raw); aerr == nil {
				it.addr = a
				ips = append(ips, it)
			}
		}
	}
	_ = ipRows.Close()

	for _, ip := range ips {
		var bestID string
		bestBits := -1
		for _, pf := range items {
			if ip.ver != pf.ver {
				continue
			}
			if pf.pfx.Contains(ip.addr) && pf.pfx.Bits() > bestBits {
				bestBits = pf.pfx.Bits()
				bestID = pf.id
			}
		}
		if _, err := tx.Exec(`UPDATE project_ip_addresses SET prefix_id = ? WHERE id = ?`, nullableStrVal(bestID), ip.id); err != nil {
			return err
		}
	}
	return nil
}

func validateLeafOverlapTx(tx sqlQuerier, vrfID, excludeID, nodeType string, pfx netip.Prefix) error {
	if nodeType == "container" || nodeType == "p2p_pool" {
		return nil
	}
	rows, err := tx.Query(`SELECT id, cidr FROM project_ip_prefixes WHERE vrf_id = ? AND node_type NOT IN ('container', 'p2p_pool') AND id != ?`, vrfID, excludeID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var oid, ocidr string
		if err := rows.Scan(&oid, &ocidr); err != nil {
			return err
		}
		if op, oerr := netip.ParsePrefix(ocidr); oerr == nil && prefixesOverlap(pfx, op.Masked()) {
			return fmt.Errorf("网段 %s 与同 VRF 下已有网段 %s 重叠", pfx.String(), op.Masked().String())
		}
	}
	return rows.Err()
}

func (s *NetworkService) CreatePrefix(projectID string, req model.ProjectIPPrefix) (*model.ProjectIPPrefix, error) {
	pfx, err := netip.ParsePrefix(strings.TrimSpace(req.CIDR))
	if err != nil {
		return nil, fmt.Errorf("CIDR 格式无效: %s", req.CIDR)
	}
	pfx = pfx.Masked()
	ver := 4
	if pfx.Addr().Is6() {
		ver = 6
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
	nodeType := emptyFallback(strings.TrimSpace(req.NodeType), "subnet")
	if err := validateLeafOverlapTx(tx, vrfID, "", nodeType, pfx); err != nil {
		return nil, err
	}
	gwIP := strings.TrimSpace(req.GatewayIP)
	if gwIP != "" {
		a, aerr := netip.ParseAddr(gwIP)
		if aerr != nil {
			return nil, fmt.Errorf("默认网关 IP 格式无效: %s", gwIP)
		}
		if !pfx.Contains(a) {
			return nil, fmt.Errorf("默认网关 %s 不在网段 %s 内", gwIP, pfx.String())
		}
		gwIP = a.String()
	}
	id := "pfx_" + uuid.NewString()[:12]
	now := nowTimestamp()
	_, err = tx.Exec(`
		INSERT INTO project_ip_prefixes (
			id, vrf_id, parent_id, cidr, ip_version, prefix_len, node_type, status,
			name, vlan_id, gateway_ip, gateway_mode, dhcp_mode, dhcp_range, region, room, remark, created_at, updated_at
		) VALUES (?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, vrfID, pfx.String(), ver, pfx.Bits(), nodeType, emptyFallback(strings.TrimSpace(req.Status), "active"),
		strings.TrimSpace(req.Name), nullableStr(req.VLANRefID), gwIP,
		emptyFallback(strings.TrimSpace(req.GatewayMode), "single"),
		emptyFallback(strings.TrimSpace(req.DHCPMode), "none"),
		strings.TrimSpace(req.DHCPRange), strings.TrimSpace(req.Region), strings.TrimSpace(req.Room),
		strings.TrimSpace(req.Remark), now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("同 VRF 下已存在网段 %s", pfx.String())
		}
		return nil, err
	}
	if err := recomputePrefixParentsTx(tx, vrfID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getPrefixByID(pdb, id)
}

func (s *NetworkService) UpdatePrefix(projectID, id string, req model.ProjectIPPrefix) (*model.ProjectIPPrefix, error) {
	pfx, err := netip.ParsePrefix(strings.TrimSpace(req.CIDR))
	if err != nil {
		return nil, fmt.Errorf("CIDR 格式无效: %s", req.CIDR)
	}
	pfx = pfx.Masked()
	ver := 4
	if pfx.Addr().Is6() {
		ver = 6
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

	var oldVRF string
	if err := tx.QueryRow(`SELECT vrf_id FROM project_ip_prefixes WHERE id = ?`, id).Scan(&oldVRF); err != nil {
		return nil, fmt.Errorf("网段不存在")
	}
	vrfID, err := ensureVRFExistsQ(tx, req.VRFId)
	if err != nil {
		return nil, err
	}
	nodeType := emptyFallback(strings.TrimSpace(req.NodeType), "subnet")
	if err := validateLeafOverlapTx(tx, vrfID, id, nodeType, pfx); err != nil {
		return nil, err
	}
	gwIP := strings.TrimSpace(req.GatewayIP)
	if gwIP != "" {
		a, aerr := netip.ParseAddr(gwIP)
		if aerr != nil {
			return nil, fmt.Errorf("默认网关 IP 格式无效: %s", gwIP)
		}
		if !pfx.Contains(a) {
			return nil, fmt.Errorf("默认网关 %s 不在网段 %s 内", gwIP, pfx.String())
		}
		gwIP = a.String()
	}
	now := nowTimestamp()
	_, err = tx.Exec(`
		UPDATE project_ip_prefixes SET
			vrf_id=?, cidr=?, ip_version=?, prefix_len=?, node_type=?, status=?,
			name=?, vlan_id=?, gateway_ip=?, gateway_mode=?, dhcp_mode=?, dhcp_range=?,
			region=?, room=?, remark=?, updated_at=?
		WHERE id=?
	`, vrfID, pfx.String(), ver, pfx.Bits(), nodeType, emptyFallback(strings.TrimSpace(req.Status), "active"),
		strings.TrimSpace(req.Name), nullableStr(req.VLANRefID), gwIP,
		emptyFallback(strings.TrimSpace(req.GatewayMode), "single"),
		emptyFallback(strings.TrimSpace(req.DHCPMode), "none"),
		strings.TrimSpace(req.DHCPRange), strings.TrimSpace(req.Region), strings.TrimSpace(req.Room),
		strings.TrimSpace(req.Remark), now, id)
	if err != nil {
		return nil, err
	}
	if err := recomputePrefixParentsTx(tx, oldVRF); err != nil {
		return nil, err
	}
	if oldVRF != vrfID {
		if err := recomputePrefixParentsTx(tx, vrfID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getPrefixByID(pdb, id)
}

func (s *NetworkService) DeletePrefix(projectID, id string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var vrfID string
	if err := tx.QueryRow(`SELECT vrf_id FROM project_ip_prefixes WHERE id = ?`, id).Scan(&vrfID); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("网段不存在")
		}
		return err
	}
	if _, err := tx.Exec(`DELETE FROM project_ip_prefixes WHERE id = ?`, id); err != nil {
		return err
	}
	if err := recomputePrefixParentsTx(tx, vrfID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *NetworkService) getPrefixByID(q sqlQuerier, id string) (*model.ProjectIPPrefix, error) {
	list, err := listPrefixesQ(q, "", "", false)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("网段不存在")
}

// ---------- VLSM Split & Merge ----------

func (s *NetworkService) PreviewSplitPrefix(projectID, parentID string, req model.PrefixSplitRequest) (*model.PrefixSplitPreview, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return previewSplitPrefixQ(pdb, parentID, req)
}

func previewSplitPrefixQ(pdb sqlQuerier, parentID string, req model.PrefixSplitRequest) (*model.PrefixSplitPreview, error) {
	var cidrStr, vrfID string
	if err := pdb.QueryRow(`SELECT cidr, vrf_id FROM project_ip_prefixes WHERE id = ?`, parentID).Scan(&cidrStr, &vrfID); err != nil {
		return nil, fmt.Errorf("父网段不存在")
	}
	parent, err := netip.ParsePrefix(cidrStr)
	if err != nil || !parent.Addr().Is4() {
		return nil, fmt.Errorf("当前 VLSM 拆分仅支持 IPv4 网段")
	}
	parent = parent.Masked()

	// Subdividable parent pools are not occupied leaf ranges.
	cRows, err := pdb.Query(`SELECT cidr FROM project_ip_prefixes WHERE vrf_id = ? AND node_type NOT IN ('container', 'p2p_pool') AND id != ?`, vrfID, parentID)
	if err != nil {
		return nil, err
	}
	var existing []netip.Prefix
	for cRows.Next() {
		var c string
		if err := cRows.Scan(&c); err != nil {
			_ = cRows.Close()
			return nil, err
		}
		if p, perr := netip.ParsePrefix(c); perr == nil && p.Addr().Is4() && parent.Overlaps(p) {
			existing = append(existing, p.Masked())
		}
	}
	if err := cRows.Err(); err != nil {
		_ = cRows.Close()
		return nil, err
	}
	_ = cRows.Close()

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "equal"
	}
	namePrefix := strings.TrimSpace(req.NamePrefix)
	if namePrefix == "" {
		namePrefix = "Subnet"
	}

	preview := &model.PrefixSplitPreview{
		ParentID:   parentID,
		ParentCIDR: parent.String(),
		Items:      []model.PrefixSplitPlanItem{},
	}
	allocated := append([]netip.Prefix{}, existing...)

	if mode == "equal" {
		target := req.TargetPrefixLen
		if target <= parent.Bits() || target > 31 {
			return nil, fmt.Errorf("目标掩码长度必须在 %d ~ 31 之间", parent.Bits()+1)
		}
		if len(existing) > 0 {
			return nil, fmt.Errorf("该网段下已存在子网，无法等分；请使用 VLSM 按需拆分或先清理子网")
		}
		count := uint64(1) << uint64(target-parent.Bits())
		if count > 256 {
			return nil, fmt.Errorf("单次等分数量 (%d) 超过上限 256 个", count)
		}
		step := uint64(1) << uint64(32-target)
		base := uint64(ipv4ToUint32(parent.Addr()))
		for i := uint64(0); i < count; i++ {
			sub := netip.PrefixFrom(uint32ToIPv4(uint32(base+i*step)), target)
			allocated = append(allocated, sub)
			preview.Items = append(preview.Items, model.PrefixSplitPlanItem{
				CIDR:        sub.String(),
				PrefixLen:   target,
				Name:        fmt.Sprintf("%s-%d", namePrefix, i+1),
				NodeType:    "subnet",
				UsableHosts: usableHostsForPrefix(sub),
			})
		}
	} else {
		if len(req.Demands) == 0 {
			return nil, fmt.Errorf("请至少填写一条子网需求")
		}
		if len(req.Demands) > 128 {
			return nil, fmt.Errorf("单次 VLSM 需求数量不能超过 128")
		}
		// Sort demands largest-first for optimal CIDR alignment
		demands := make([]model.PrefixSplitDemandItem, len(req.Demands))
		copy(demands, req.Demands)
		sort.SliceStable(demands, func(i, j int) bool {
			return demands[i].NeededHosts > demands[j].NeededHosts
		})
		for idx, d := range demands {
			if d.NeededHosts < 1 {
				return nil, fmt.Errorf("需求主机数必须 >= 1")
			}
			// Need NeededHosts + 2 (except exact /31 = 2)
			total := d.NeededHosts + 2
			if d.NeededHosts == 2 {
				total = 2
			}
			bits := 0
			for (1<<bits) < total && bits < 32 {
				bits++
			}
			targetLen := 32 - bits
			if targetLen <= parent.Bits() {
				return nil, fmt.Errorf("需求 [%s] (%d 台主机) 超出父网段 %s 容量", d.Name, d.NeededHosts, parent.String())
			}
			sub, ok := findNextFreeSubnetV4(parent, targetLen, allocated)
			if !ok {
				return nil, fmt.Errorf("父网段 %s 剩余空间不足以分配 [%s] (/%d)", parent.String(), d.Name, targetLen)
			}
			allocated = append(allocated, sub)
			nodeType := emptyFallback(strings.TrimSpace(d.NodeType), "subnet")
			name := strings.TrimSpace(d.Name)
			if name == "" {
				name = fmt.Sprintf("%s-%d", namePrefix, idx+1)
			}
			preview.Items = append(preview.Items, model.PrefixSplitPlanItem{
				CIDR:        sub.String(),
				PrefixLen:   sub.Bits(),
				Name:        name,
				NodeType:    nodeType,
				UsableHosts: usableHostsForPrefix(sub),
				NeededHosts: d.NeededHosts,
			})
		}
	}
	preview.Remaining = ComputeFreeGapsV4(parent, allocated)
	return preview, nil
}

func (s *NetworkService) CommitSplitPrefix(projectID, parentID string, req model.PrefixSplitRequest) ([]model.ProjectIPPrefix, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var activeIPs, gatewayGroups int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_ip_addresses WHERE prefix_id = ? AND status != 'deprecated'`, parentID).Scan(&activeIPs); err != nil {
		return nil, err
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_gateway_groups WHERE prefix_id = ?`, parentID).Scan(&gatewayGroups); err != nil {
		return nil, err
	}
	if activeIPs > 0 || gatewayGroups > 0 {
		return nil, fmt.Errorf("父网段仍有直属活跃 IP 或网关组，不能拆分")
	}
	preview, err := previewSplitPrefixQ(tx, parentID, req)
	if err != nil {
		return nil, err
	}
	var vrfID string
	if err := tx.QueryRow(`SELECT vrf_id FROM project_ip_prefixes WHERE id = ?`, parentID).Scan(&vrfID); err != nil {
		return nil, fmt.Errorf("父网段不存在")
	}
	// Promote parent to container
	if _, err := tx.Exec(`UPDATE project_ip_prefixes SET node_type = 'container' WHERE id = ?`, parentID); err != nil {
		return nil, err
	}
	now := nowTimestamp()
	createdIDs := make([]string, 0, len(preview.Items))
	for _, it := range preview.Items {
		pfx, err := netip.ParsePrefix(it.CIDR)
		if err != nil {
			return nil, err
		}
		if err := validateLeafOverlapTx(tx, vrfID, parentID, it.NodeType, pfx); err != nil {
			return nil, err
		}
		id := "pfx_" + uuid.NewString()[:12]
		if _, err := tx.Exec(`
			INSERT INTO project_ip_prefixes (id, vrf_id, parent_id, cidr, ip_version, prefix_len, node_type, status, name, vlan_id, gateway_ip, gateway_mode, dhcp_mode, dhcp_range, region, room, remark, created_at, updated_at)
			VALUES (?, ?, ?, ?, 4, ?, ?, 'active', ?, NULL, '', 'single', 'none', '', '', '', '', ?, ?)
		`, id, vrfID, parentID, it.CIDR, it.PrefixLen, it.NodeType, it.Name, now, now); err != nil {
			return nil, err
		}
		createdIDs = append(createdIDs, id)
	}
	if err := recomputePrefixParentsTx(tx, vrfID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	all, err := listPrefixesQ(pdb, vrfID, "", false)
	if err != nil {
		return nil, err
	}
	set := make(map[string]struct{}, len(createdIDs))
	for _, id := range createdIDs {
		set[id] = struct{}{}
	}
	out := make([]model.ProjectIPPrefix, 0, len(createdIDs))
	for _, p := range all {
		if _, ok := set[p.ID]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func (s *NetworkService) MergePrefixes(projectID string, req model.PrefixMergeRequest) (*model.ProjectIPPrefix, error) {
	if len(req.PrefixIDs) < 2 {
		return nil, fmt.Errorf("请至少选择 2 个相邻子网进行合并")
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

	type rowInfo struct {
		id, vrf, name string
		pfx           netip.Prefix
	}
	var infos []rowInfo
	var vrfRef string
	var bitsRef int
	for _, pid := range req.PrefixIDs {
		var id, vrf, cidr, name string
		if err := tx.QueryRow(`SELECT id, vrf_id, cidr, name FROM project_ip_prefixes WHERE id = ?`, pid).Scan(&id, &vrf, &cidr, &name); err != nil {
			return nil, fmt.Errorf("网段 %s 不存在", pid)
		}
		var ipCnt, childCnt int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM project_ip_addresses WHERE prefix_id = ?`, id).Scan(&ipCnt)
		_ = tx.QueryRow(`SELECT COUNT(*) FROM project_ip_prefixes WHERE parent_id = ?`, id).Scan(&childCnt)
		if ipCnt > 0 || childCnt > 0 {
			return nil, fmt.Errorf("网段 %s 内仍有已分配 IP 或子网，不能合并", cidr)
		}
		p, perr := netip.ParsePrefix(cidr)
		if perr != nil || !p.Addr().Is4() {
			return nil, fmt.Errorf("仅支持合并 IPv4 网段")
		}
		p = p.Masked()
		if len(infos) == 0 {
			vrfRef = vrf
			bitsRef = p.Bits()
		} else {
			if vrf != vrfRef {
				return nil, fmt.Errorf("待合并网段必须属于同一 VRF")
			}
			if p.Bits() != bitsRef {
				return nil, fmt.Errorf("待合并网段掩码长度必须一致")
			}
		}
		infos = append(infos, rowInfo{id: id, vrf: vrf, name: name, pfx: p})
	}
	// Check power-of-two contiguous range aligned to merged prefix
	n := len(infos)
	if n&(n-1) != 0 {
		return nil, fmt.Errorf("待合并网段数量必须为 2 的幂 (2, 4, 8...)")
	}
	sort.Slice(infos, func(i, j int) bool {
		return ipv4ToUint32(infos[i].pfx.Addr()) < ipv4ToUint32(infos[j].pfx.Addr())
	})
	step := uint64(1) << uint64(32-bitsRef)
	base := uint64(ipv4ToUint32(infos[0].pfx.Addr()))
	for i := 1; i < n; i++ {
		if uint64(ipv4ToUint32(infos[i].pfx.Addr())) != base+uint64(i)*step {
			return nil, fmt.Errorf("所选网段不连续，无法合并为单一 CIDR")
		}
	}
	mergeBits := bitsRef
	for k := n; k > 1; k >>= 1 {
		mergeBits--
	}
	merged := netip.PrefixFrom(infos[0].pfx.Addr(), mergeBits)
	if merged.Masked().Addr() != infos[0].pfx.Addr() {
		return nil, fmt.Errorf("所选连续网段未对齐至 %s 边界，无法合并", merged.Masked().String())
	}
	for _, info := range infos {
		if _, err := tx.Exec(`DELETE FROM project_ip_prefixes WHERE id = ?`, info.id); err != nil {
			return nil, err
		}
	}
	newID := "pfx_" + uuid.NewString()[:12]
	if err := validateLeafOverlapTx(tx, vrfRef, "", "subnet", merged); err != nil {
		return nil, err
	}
	now := nowTimestamp()
	if _, err := tx.Exec(`
		INSERT INTO project_ip_prefixes (id, vrf_id, parent_id, cidr, ip_version, prefix_len, node_type, status, name, vlan_id, gateway_ip, gateway_mode, dhcp_mode, dhcp_range, region, room, remark, created_at, updated_at)
		VALUES (?, ?, NULL, ?, 4, ?, 'subnet', 'active', ?, NULL, '', 'single', 'none', '', '', '', '', ?, ?)
	`, newID, vrfRef, merged.String(), mergeBits, infos[0].name+" (合并)", now, now); err != nil {
		return nil, err
	}
	if err := recomputePrefixParentsTx(tx, vrfRef); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getPrefixByID(pdb, newID)
}

// ---------- IP Address CRUD & Next-IP Allocation ----------

func (s *NetworkService) ListIPAddresses(projectID, vrfID, prefixID, deviceID string) ([]model.ProjectIPAddress, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return listIPAddressesQ(pdb, vrfID, prefixID, deviceID)
}

func listIPAddressesQ(q sqlQuerier, vrfID, prefixID, deviceID string) ([]model.ProjectIPAddress, error) {
	query := `
		SELECT a.id, a.vrf_id, COALESCE(r.name,''), a.prefix_id, COALESCE(p.cidr,''),
		       a.ip_addr, a.prefix_len, a.ip_version, a.role, a.status,
		       a.device_id, COALESCE(d.hostname,''), a.l3_interface_id, COALESCE(l.if_name,''),
		       a.gateway_group_id, a.owner_label, a.is_secondary, a.remark, a.created_at, a.updated_at
		FROM project_ip_addresses a
		LEFT JOIN project_vrfs r ON r.id = a.vrf_id
		LEFT JOIN project_ip_prefixes p ON p.id = a.prefix_id
		LEFT JOIN project_devices d ON d.id = a.device_id
		LEFT JOIN device_l3_interfaces l ON l.id = a.l3_interface_id
		WHERE 1=1
	`
	var args []any
	if strings.TrimSpace(vrfID) != "" {
		query += ` AND a.vrf_id = ?`
		args = append(args, strings.TrimSpace(vrfID))
	}
	if strings.TrimSpace(prefixID) != "" {
		query += ` AND a.prefix_id = ?`
		args = append(args, strings.TrimSpace(prefixID))
	}
	if strings.TrimSpace(deviceID) != "" {
		query += ` AND a.device_id = ?`
		args = append(args, strings.TrimSpace(deviceID))
	}
	query += ` ORDER BY a.vrf_id ASC, a.ip_addr ASC`
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := make([]model.ProjectIPAddress, 0)
	for rows.Next() {
		var it model.ProjectIPAddress
		var prefixID, devID, l3ID, gwGID sql.NullString
		var isSec int
		if err := rows.Scan(
			&it.ID, &it.VRFId, &it.VRFName, &prefixID, &it.PrefixCIDR,
			&it.IPAddr, &it.PrefixLen, &it.IPVersion, &it.Role, &it.Status,
			&devID, &it.Hostname, &l3ID, &it.L3IfName,
			&gwGID, &it.OwnerLabel, &isSec, &it.Remark, &it.CreatedAt, &it.UpdatedAt,
		); err != nil {
			return nil, err
		}
		it.PrefixID = nullStringPtr(prefixID)
		it.DeviceID = nullStringPtr(devID)
		it.L3InterfaceID = nullStringPtr(l3ID)
		it.GatewayGroupID = nullStringPtr(gwGID)
		it.IsSecondary = isSec == 1
		list = append(list, it)
	}
	return list, rows.Err()
}

func checkIPConflictTx(tx sqlQuerier, vrfID, ipAddr, role string, gwGroupID *string, excludeID string) error {
	rows, err := tx.Query(`
		SELECT id, role, gateway_group_id, status
		FROM project_ip_addresses
		WHERE vrf_id = ? AND ip_addr = ? AND id != ? AND status != 'deprecated'
	`, vrfID, ipAddr, excludeID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var oid, orole, ostatus string
		var ogw sql.NullString
		if err := rows.Scan(&oid, &orole, &ogw, &ostatus); err != nil {
			return err
		}
		// Exempt same gateway group Anycast / VRRP VIP sharing
		if gwGroupID != nil && *gwGroupID != "" && ogw.Valid && ogw.String == *gwGroupID &&
			(role == "anycast_gw" || role == "vip_vrrp") && (orole == "anycast_gw" || orole == "vip_vrrp") {
			continue
		}
		return fmt.Errorf("同 VRF 下 IP 地址 %s 已被占用 (记录 %s)", ipAddr, oid)
	}
	return rows.Err()
}

func findLongestContainingPrefixTx(tx sqlQuerier, vrfID string, addr netip.Addr) (*string, int) {
	ver := 4
	if addr.Is6() {
		ver = 6
	}
	rows, err := tx.Query(`SELECT id, cidr FROM project_ip_prefixes WHERE vrf_id = ? AND ip_version = ?`, vrfID, ver)
	if err != nil {
		return nil, -1
	}
	defer func() { _ = rows.Close() }()
	var bestID string
	bestBits := -1
	for rows.Next() {
		var id, cidr string
		if rows.Scan(&id, &cidr) == nil {
			if p, perr := netip.ParsePrefix(cidr); perr == nil && p.Contains(addr) && p.Bits() > bestBits {
				bestBits = p.Bits()
				bestID = id
			}
		}
	}
	if bestID == "" {
		return nil, -1
	}
	return &bestID, bestBits
}

func validateAddressPrefixTx(q sqlQuerier, prefixID, vrfID string, addr netip.Addr) (int, error) {
	var cidr, prefixVRF string
	if err := q.QueryRow(`SELECT cidr, vrf_id FROM project_ip_prefixes WHERE id = ?`, prefixID).Scan(&cidr, &prefixVRF); err != nil {
		return -1, fmt.Errorf("指定网段不存在: %w", err)
	}
	pfx, err := netip.ParsePrefix(cidr)
	if err != nil || prefixVRF != vrfID || !pfx.Contains(addr) {
		return -1, fmt.Errorf("指定网段必须属于同一 VRF 且包含 IP %s", addr)
	}
	return pfx.Bits(), nil
}

func (s *NetworkService) CreateIPAddress(projectID string, req model.ProjectIPAddress) (*model.ProjectIPAddress, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(req.IPAddr))
	if err != nil {
		return nil, fmt.Errorf("IP 地址格式无效: %s", req.IPAddr)
	}
	ver := 4
	if addr.Is6() {
		ver = 6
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
	role := emptyFallback(strings.TrimSpace(req.Role), "host")
	status := emptyFallback(strings.TrimSpace(req.Status), "active")
	if status != "deprecated" {
		if err := checkIPConflictTx(tx, vrfID, addr.String(), role, req.GatewayGroupID, ""); err != nil {
			return nil, err
		}
	}
	prefixID, pfxBits := findLongestContainingPrefixTx(tx, vrfID, addr)
	if req.PrefixID != nil && *req.PrefixID != "" {
		pfxBits, err = validateAddressPrefixTx(tx, *req.PrefixID, vrfID, addr)
		if err != nil {
			return nil, err
		}
		prefixID = req.PrefixID
	}
	maskLen := req.PrefixLen
	if maskLen <= 0 {
		if pfxBits >= 0 {
			maskLen = pfxBits
		} else if ver == 4 {
			maskLen = 32
		} else {
			maskLen = 128
		}
	}
	id := "ip_" + uuid.NewString()[:12]
	now := nowTimestamp()
	_, err = tx.Exec(`
		INSERT INTO project_ip_addresses (
			id, vrf_id, prefix_id, ip_addr, prefix_len, ip_version, role, status,
			device_id, l3_interface_id, gateway_group_id, owner_label, is_secondary, remark, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, vrfID, nullableStr(prefixID), addr.String(), maskLen, ver, role, status,
		nullableStr(req.DeviceID), nullableStr(req.L3InterfaceID), nullableStr(req.GatewayGroupID),
		strings.TrimSpace(req.OwnerLabel), boolToInt(req.IsSecondary), strings.TrimSpace(req.Remark), now, now)
	if err != nil {
		return nil, err
	}
	// Bi-directional mgmt_ip sync
	if role == "mgmt" && req.DeviceID != nil && strings.TrimSpace(*req.DeviceID) != "" {
		if _, err := tx.Exec(`UPDATE project_devices SET mgmt_ip = ?, updated_at = ? WHERE id = ?`, addr.String(), now, *req.DeviceID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getIPAddressByID(pdb, id)
}

func (s *NetworkService) UpdateIPAddress(projectID, id string, req model.ProjectIPAddress) (*model.ProjectIPAddress, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(req.IPAddr))
	if err != nil {
		return nil, fmt.Errorf("IP 地址格式无效: %s", req.IPAddr)
	}
	ver := 4
	if addr.Is6() {
		ver = 6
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

	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_ip_addresses WHERE id = ?`, id).Scan(&exists); err != nil || exists == 0 {
		return nil, fmt.Errorf("IP 记录不存在")
	}
	vrfID, err := ensureVRFExistsQ(tx, req.VRFId)
	if err != nil {
		return nil, err
	}
	role := emptyFallback(strings.TrimSpace(req.Role), "host")
	status := emptyFallback(strings.TrimSpace(req.Status), "active")
	if status != "deprecated" {
		if err := checkIPConflictTx(tx, vrfID, addr.String(), role, req.GatewayGroupID, id); err != nil {
			return nil, err
		}
	}
	prefixID, pfxBits := findLongestContainingPrefixTx(tx, vrfID, addr)
	maskLen := req.PrefixLen
	if maskLen <= 0 {
		if pfxBits >= 0 {
			maskLen = pfxBits
		} else if ver == 4 {
			maskLen = 32
		} else {
			maskLen = 128
		}
	}
	now := nowTimestamp()
	_, err = tx.Exec(`
		UPDATE project_ip_addresses SET
			vrf_id=?, prefix_id=?, ip_addr=?, prefix_len=?, ip_version=?, role=?, status=?,
			device_id=?, l3_interface_id=?, gateway_group_id=?, owner_label=?, is_secondary=?, remark=?, updated_at=?
		WHERE id=?
	`, vrfID, nullableStr(prefixID), addr.String(), maskLen, ver, role, status,
		nullableStr(req.DeviceID), nullableStr(req.L3InterfaceID), nullableStr(req.GatewayGroupID),
		strings.TrimSpace(req.OwnerLabel), boolToInt(req.IsSecondary), strings.TrimSpace(req.Remark), now, id)
	if err != nil {
		return nil, err
	}
	if role == "mgmt" && req.DeviceID != nil && strings.TrimSpace(*req.DeviceID) != "" {
		if _, err := tx.Exec(`UPDATE project_devices SET mgmt_ip = ?, updated_at = ? WHERE id = ?`, addr.String(), now, *req.DeviceID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getIPAddressByID(pdb, id)
}

func (s *NetworkService) DeleteIPAddress(projectID, id string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var role string
	var devID sql.NullString
	var ipAddr string
	if err := tx.QueryRow(`SELECT role, device_id, ip_addr FROM project_ip_addresses WHERE id = ?`, id).Scan(&role, &devID, &ipAddr); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("IP 记录不存在")
		}
		return err
	}
	if _, err := tx.Exec(`DELETE FROM project_ip_addresses WHERE id = ?`, id); err != nil {
		return err
	}
	if role == "mgmt" && devID.Valid && devID.String != "" {
		// Clear device mgmt_ip only if it matches the deleted IP
		_, _ = tx.Exec(`UPDATE project_devices SET mgmt_ip = '', updated_at = ? WHERE id = ? AND (mgmt_ip = ? OR mgmt_ip LIKE ?)`, nowTimestamp(), devID.String, ipAddr, ipAddr+"/%")
	}
	return tx.Commit()
}

func (s *NetworkService) getIPAddressByID(q sqlQuerier, id string) (*model.ProjectIPAddress, error) {
	list, err := listIPAddressesQ(q, "", "", "")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("IP 记录不存在")
}

func (s *NetworkService) AllocateNextIP(projectID string, req model.AllocateNextIPRequest) (*model.AllocateNextIPResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var vrfID, cidrStr, name, nodeType string
	if err := tx.QueryRow(`SELECT vrf_id, cidr, name, node_type FROM project_ip_prefixes WHERE id = ?`, req.PrefixID).Scan(&vrfID, &cidrStr, &name, &nodeType); err != nil {
		return nil, fmt.Errorf("目标网段或地址池不存在")
	}
	pfx, err := netip.ParsePrefix(cidrStr)
	if err != nil || !pfx.Addr().Is4() {
		return nil, fmt.Errorf("当前自动分配仅支持 IPv4 网段")
	}
	pfx = pfx.Masked()
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "single"
	}
	now := nowTimestamp()
	res := &model.AllocateNextIPResult{Addresses: []model.ProjectIPAddress{}}

	if mode == "p2p_30" || mode == "p2p_31" {
		if nodeType != "container" && nodeType != "p2p_pool" {
			return nil, fmt.Errorf("仅允许在容器网段(container)或P2P地址池(p2p_pool)下分配互联子网")
		}
		targetLen := 30
		if mode == "p2p_31" {
			targetLen = 31
		}
		var existing []netip.Prefix
		pRows, err := tx.Query(`SELECT cidr FROM project_ip_prefixes WHERE vrf_id = ? AND ip_version = 4 AND node_type NOT IN ('container', 'p2p_pool') AND id != ?`, vrfID, req.PrefixID)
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
		sub, ok := findNextFreeSubnetV4(pfx, targetLen, existing)
		if !ok {
			return nil, fmt.Errorf("地址池 %s 中没有可用的 /%d 互联子网", pfx.String(), targetLen)
		}
		subID := "pfx_" + uuid.NewString()[:12]
		if _, err := tx.Exec(`
			INSERT INTO project_ip_prefixes (id, vrf_id, parent_id, cidr, ip_version, prefix_len, node_type, status, name, vlan_id, gateway_ip, gateway_mode, dhcp_mode, dhcp_range, region, room, remark, created_at, updated_at)
			VALUES (?, ?, ?, ?, 4, ?, 'subnet', 'active', ?, NULL, '', 'none', 'none', '', '', '', ?, ?, ?)
		`, subID, vrfID, req.PrefixID, sub.String(), targetLen, emptyFallback(req.OwnerLabel, "P2P互联"), strings.TrimSpace(req.Remark), now, now); err != nil {
			return nil, err
		}
		base := ipv4ToUint32(sub.Addr())
		var ip1, ip2 string
		if targetLen == 31 {
			ip1 = uint32ToIPv4(base).String()
			ip2 = uint32ToIPv4(base + 1).String()
		} else {
			ip1 = uint32ToIPv4(base + 1).String()
			ip2 = uint32ToIPv4(base + 2).String()
		}
		for _, ip := range []string{ip1, ip2} {
			aid := "ip_" + uuid.NewString()[:12]
			if _, err := tx.Exec(`
				INSERT INTO project_ip_addresses (id, vrf_id, prefix_id, ip_addr, prefix_len, ip_version, role, status, device_id, l3_interface_id, gateway_group_id, owner_label, is_secondary, remark, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, 4, 'p2p', 'active', NULL, NULL, NULL, ?, 0, ?, ?, ?)
			`, aid, vrfID, subID, ip, targetLen, strings.TrimSpace(req.OwnerLabel), strings.TrimSpace(req.Remark), now, now); err != nil {
				return nil, err
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		res.AllocatedPrefix, _ = s.getPrefixByID(pdb, subID)
		res.Addresses, _ = listIPAddressesQ(pdb, vrfID, subID, "")
		return res, nil
	}

	// Single IP allocation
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
	var chosen string
	start := uint64(ipv4ToUint32(pfx.Addr()))
	size := uint64(1) << uint64(32-pfx.Bits())
	lo, hi := start+1, start+size-2
	if pfx.Bits() == 32 {
		lo, hi = start, start
	} else if pfx.Bits() == 31 {
		lo, hi = start, start+1
	}
	for cur, iter := lo, 0; cur <= hi && iter < 4096; cur, iter = cur+1, iter+1 {
		cand := uint32ToIPv4(uint32(cur)).String()
		if !used[cand] {
			chosen = cand
			break
		}
	}
	if chosen == "" {
		return nil, fmt.Errorf("网段 %s 已无可用 IP 地址", pfx.String())
	}
	aid := "ip_" + uuid.NewString()[:12]
	role := emptyFallback(strings.TrimSpace(req.Role), "host")
	status := emptyFallback(strings.TrimSpace(req.Status), "active")
	devPtr := nullableStrVal(req.DeviceID)
	if _, err := tx.Exec(`
		INSERT INTO project_ip_addresses (id, vrf_id, prefix_id, ip_addr, prefix_len, ip_version, role, status, device_id, l3_interface_id, gateway_group_id, owner_label, is_secondary, remark, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 4, ?, ?, ?, NULL, NULL, ?, 0, ?, ?, ?)
	`, aid, vrfID, req.PrefixID, chosen, pfx.Bits(), role, status, devPtr, strings.TrimSpace(req.OwnerLabel), strings.TrimSpace(req.Remark), now, now); err != nil {
		return nil, err
	}
	if role == "mgmt" && strings.TrimSpace(req.DeviceID) != "" {
		_, _ = tx.Exec(`UPDATE project_devices SET mgmt_ip = ?, updated_at = ? WHERE id = ?`, chosen, now, strings.TrimSpace(req.DeviceID))
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	created, err := s.getIPAddressByID(pdb, aid)
	if err == nil && created != nil {
		res.Addresses = append(res.Addresses, *created)
	}
	return res, nil
}

// syncDeviceMgmtIPToIPAMTx keeps project_ip_addresses (role='mgmt') in sync when project_devices.mgmt_ip changes.
// Safe to call inside existing device transactions on pre-v11 databases (no-op if table missing).
func syncDeviceMgmtIPToIPAMTx(tx sqlQuerier, deviceID, hostname, rawMgmtIP, now string) error {
	if !tableExistsQ(tx, "project_ip_addresses") {
		return nil
	}
	ipOnly := stripCIDRSuffix(strings.TrimSpace(rawMgmtIP))
	if ipOnly == "" {
		// Remove previously synced mgmt IP record for this device
		_, err := tx.Exec(`DELETE FROM project_ip_addresses WHERE device_id = ? AND role = 'mgmt'`, deviceID)
		return err
	}
	addr, err := netip.ParseAddr(ipOnly)
	if err != nil {
		return nil // Do not block device save on custom legacy text
	}
	ver := 4
	if addr.Is6() {
		ver = 6
	}
	// Check existing mgmt record for this device
	var existingID string
	qErr := tx.QueryRow(`SELECT id FROM project_ip_addresses WHERE device_id = ? AND role = 'mgmt' LIMIT 1`, deviceID).Scan(&existingID)
	pfxID, pfxBits := findLongestContainingPrefixTx(tx, model.DefaultVRFId, addr)
	maskLen := 32
	if ver == 6 {
		maskLen = 128
	}
	if pfxBits >= 0 {
		maskLen = pfxBits
	}
	if qErr == nil && existingID != "" {
		_, err = tx.Exec(`
			UPDATE project_ip_addresses SET ip_addr=?, prefix_id=?, prefix_len=?, ip_version=?, owner_label=?, updated_at=?
			WHERE id=?
		`, addr.String(), nullableStr(pfxID), maskLen, ver, hostname+" 管理IP", now, existingID)
		return err
	}
	// Avoid duplicating if another record already tracks same IP & device
	var dupCount int
	_ = tx.QueryRow(`SELECT COUNT(*) FROM project_ip_addresses WHERE vrf_id = ? AND ip_addr = ? AND device_id = ?`, model.DefaultVRFId, addr.String(), deviceID).Scan(&dupCount)
	if dupCount > 0 {
		return nil
	}
	aid := "ip_" + uuid.NewString()[:12]
	_, err = tx.Exec(`
		INSERT INTO project_ip_addresses (id, vrf_id, prefix_id, ip_addr, prefix_len, ip_version, role, status, device_id, l3_interface_id, gateway_group_id, owner_label, is_secondary, remark, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 'mgmt', 'active', ?, NULL, NULL, ?, 0, '从设备管理IP同步', ?, ?)
	`, aid, model.DefaultVRFId, nullableStr(pfxID), addr.String(), maskLen, ver, deviceID, hostname+" 管理IP", now, now)
	return err
}
