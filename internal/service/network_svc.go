package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

// sqlQuerier abstracts *sql.DB and *sql.Tx so internal helpers never re-enter
// *sql.DB while a transaction holds the single SQLite connection.
type sqlQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

// NetworkService manages L2/L3 planning entities inside each project's .ltopo DB.
type NetworkService struct {
	projMgr *database.ProjectDBManager
}

func NewNetworkService(projMgr *database.ProjectDBManager) *NetworkService {
	return &NetworkService{projMgr: projMgr}
}

func nowTimestamp() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

func tableExistsQ(q sqlQuerier, name string) bool {
	var cnt int
	if err := q.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&cnt); err != nil {
		return false
	}
	return cnt > 0
}

func normalizeVLANDomain(raw string) string {
	d := strings.TrimSpace(raw)
	if d == "" {
		return "Global"
	}
	return d
}

// ParseVLANListExpr parses compact expressions like "10,20,100-120" or "all".
// Returns sorted unique VLAN IDs and an isAll flag. Rejects IDs outside 1..4094.
func ParseVLANListExpr(expr string) ([]int, bool, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" || strings.EqualFold(trimmed, "none") || trimmed == "-" {
		return []int{}, false, nil
	}
	if strings.EqualFold(trimmed, "all") {
		return nil, true, nil
	}
	// Replace Chinese commas / whitespace separators cleanly.
	replacer := strings.NewReplacer("，", ",", "；", ",", ";", ",", "～", "-", "~", "-", "—", "-")
	clean := replacer.Replace(trimmed)
	set := make(map[int]struct{})
	for _, tok := range strings.Split(clean, ",") {
		part := strings.TrimSpace(tok)
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			bounds := strings.SplitN(part, "-", 2)
			start, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
			end, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
			if err1 != nil || err2 != nil || start < 1 || end > 4094 || start > end {
				return nil, false, fmt.Errorf("无效的 VLAN 区间 [%s]，合法范围 1~4094", part)
			}
			for v := start; v <= end; v++ {
				set[v] = struct{}{}
			}
		} else {
			v, err := strconv.Atoi(part)
			if err != nil || v < 1 || v > 4094 {
				return nil, false, fmt.Errorf("无效的 VLAN ID [%s]，合法范围 1~4094", part)
			}
			set[v] = struct{}{}
		}
	}
	out := make([]int, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Ints(out)
	return out, false, nil
}

// FormatVLANListExpr compacts sorted VLAN IDs into "10,20,100-120".
func FormatVLANListExpr(ids []int) string {
	if len(ids) == 0 {
		return ""
	}
	uniq := make([]int, 0, len(ids))
	seen := make(map[int]struct{}, len(ids))
	for _, id := range ids {
		if id < 1 || id > 4094 {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			uniq = append(uniq, id)
		}
	}
	sort.Ints(uniq)
	var parts []string
	for i := 0; i < len(uniq); {
		j := i
		for j+1 < len(uniq) && uniq[j+1] == uniq[j]+1 {
			j++
		}
		if i == j {
			parts = append(parts, strconv.Itoa(uniq[i]))
		} else if j == i+1 {
			parts = append(parts, strconv.Itoa(uniq[i]), strconv.Itoa(uniq[j]))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", uniq[i], uniq[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}

// DefaultVLANColor returns a deterministic soft color for a VLAN ID.
func DefaultVLANColor(vlanID int) string {
	palette := []string{
		"#2563eb", "#0d9488", "#7c3aed", "#d97706", "#059669",
		"#db2777", "#0891b2", "#4f46e5", "#ea580c", "#65a30d",
	}
	if vlanID < 0 {
		vlanID = -vlanID
	}
	return palette[vlanID%len(palette)]
}

var defaultVRFPalette = []string{
	"#2563eb", "#10b981", "#8b5cf6", "#f59e0b", "#ec4899",
	"#06b6d4", "#ef4444", "#84cc16", "#6366f1", "#14b8a6",
}

func validateHexColorOrDefault(raw, fallback string) string {
	c := strings.TrimSpace(raw)
	if len(c) == 7 && c[0] == '#' {
		ok := true
		for i := 1; i < 7; i++ {
			ch := c[i]
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
				ok = false
				break
			}
		}
		if ok {
			return strings.ToLower(c)
		}
	}
	return fallback
}

func nullStringPtr(ns sql.NullString) *string {
	if !ns.Valid || strings.TrimSpace(ns.String) == "" {
		return nil
	}
	v := ns.String
	return &v
}

func nullIntPtr(ni sql.NullInt64) *int {
	if !ni.Valid {
		return nil
	}
	v := int(ni.Int64)
	return &v
}

func nullableStr(s *string) any {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	return strings.TrimSpace(*s)
}

func nullableStrVal(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}

func ensureVRFExistsQ(q sqlQuerier, vrfID string) (string, error) {
	id := strings.TrimSpace(vrfID)
	if id == "" {
		return model.DefaultVRFId, nil
	}
	var found string
	if err := q.QueryRow(`SELECT id FROM project_vrfs WHERE id = ?`, id).Scan(&found); err != nil {
		if err == sql.ErrNoRows {
			return "", fmt.Errorf("VRF 不存在: %s", id)
		}
		return "", err
	}
	return found, nil
}

// ---------- VRF CRUD ----------

func (s *NetworkService) ListVRFs(projectID string) ([]model.ProjectVRF, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return listVRFsQ(pdb)
}

func listVRFsQ(q sqlQuerier) ([]model.ProjectVRF, error) {
	rows, err := q.Query(`
		SELECT id, name, display_name, rd, rt_import, rt_export, color, is_default, remark, created_at, updated_at
		FROM project_vrfs
		ORDER BY is_default DESC, LOWER(name) ASC
	`)
	if err != nil {
		return nil, err
	}
	list := make([]model.ProjectVRF, 0)
	idx := make(map[string]int)
	for rows.Next() {
		var v model.ProjectVRF
		var isDef int
		if err := rows.Scan(&v.ID, &v.Name, &v.DisplayName, &v.RD, &v.RTImport, &v.RTExport, &v.Color, &isDef, &v.Remark, &v.CreatedAt, &v.UpdatedAt); err != nil {
			_ = rows.Close()
			return nil, err
		}
		v.IsDefault = isDef == 1
		v.DeviceIDs = []string{}
		idx[v.ID] = len(list)
		list = append(list, v)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	// Device memberships
	dRows, err := q.Query(`SELECT vrf_id, device_id FROM device_vrfs ORDER BY device_id ASC`)
	if err == nil {
		for dRows.Next() {
			var vid, did string
			if dRows.Scan(&vid, &did) == nil {
				if i, ok := idx[vid]; ok {
					list[i].DeviceIDs = append(list[i].DeviceIDs, did)
				}
			}
		}
		_ = dRows.Close()
	}
	for i := range list {
		list[i].DeviceCount = len(list[i].DeviceIDs)
	}

	// Counts (each query closes rows before next query on single SQLite conn)
	countInto := func(sqlText string, assign func(i int, n int)) {
		cr, cerr := q.Query(sqlText)
		if cerr != nil {
			return
		}
		for cr.Next() {
			var vid string
			var cnt int
			if cr.Scan(&vid, &cnt) == nil {
				if i, ok := idx[vid]; ok {
					assign(i, cnt)
				}
			}
		}
		_ = cr.Close()
	}
	countInto(`SELECT vrf_id, COUNT(*) FROM project_vlans WHERE vrf_id IS NOT NULL GROUP BY vrf_id`, func(i, n int) { list[i].VLANCount = n })
	countInto(`SELECT vrf_id, COUNT(*) FROM project_ip_prefixes GROUP BY vrf_id`, func(i, n int) { list[i].PrefixCount = n })
	countInto(`SELECT vrf_id, COUNT(*) FROM project_ip_addresses GROUP BY vrf_id`, func(i, n int) { list[i].IPCount = n })
	return list, nil
}

func (s *NetworkService) CreateVRF(projectID string, req model.ProjectVRF) (*model.ProjectVRF, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("VRF 名称不能为空")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	id := "vrf_" + uuid.NewString()[:12]
	now := nowTimestamp()
	color := validateHexColorOrDefault(req.Color, defaultVRFPalette[int(time.Now().UnixNano()%int64(len(defaultVRFPalette)))])
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`
		INSERT INTO project_vrfs (id, name, display_name, rd, rt_import, rt_export, color, is_default, remark, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?)
	`, id, name, strings.TrimSpace(req.DisplayName), strings.TrimSpace(req.RD), strings.TrimSpace(req.RTImport), strings.TrimSpace(req.RTExport), color, strings.TrimSpace(req.Remark), now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("VRF 名称 [%s] 已存在", name)
		}
		return nil, err
	}
	for _, raw := range req.DeviceIDs {
		if did := strings.TrimSpace(raw); did != "" {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO device_vrfs (device_id, vrf_id) VALUES (?, ?)`, did, id); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getVRFByID(pdb, id)
}

func (s *NetworkService) UpdateVRF(projectID, vrfID string, req model.ProjectVRF) (*model.ProjectVRF, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	var isDef int
	var curName, curColor string
	if err := pdb.QueryRow(`SELECT name, color, is_default FROM project_vrfs WHERE id = ?`, vrfID).Scan(&curName, &curColor, &isDef); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("VRF 不存在")
		}
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if isDef == 1 {
		name = curName // Protect default VRF name
	} else if name == "" {
		return nil, fmt.Errorf("VRF 名称不能为空")
	}
	color := validateHexColorOrDefault(req.Color, curColor)
	now := nowTimestamp()
	_, err = pdb.Exec(`
		UPDATE project_vrfs SET name=?, display_name=?, rd=?, rt_import=?, rt_export=?, color=?, remark=?, updated_at=?
		WHERE id=?
	`, name, strings.TrimSpace(req.DisplayName), strings.TrimSpace(req.RD), strings.TrimSpace(req.RTImport), strings.TrimSpace(req.RTExport), color, strings.TrimSpace(req.Remark), now, vrfID)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("VRF 名称 [%s] 已存在", name)
		}
		return nil, err
	}
	return s.getVRFByID(pdb, vrfID)
}

func (s *NetworkService) DeleteVRF(projectID, vrfID string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	var isDef int
	if err := pdb.QueryRow(`SELECT is_default FROM project_vrfs WHERE id = ?`, vrfID).Scan(&isDef); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("VRF 不存在")
		}
		return err
	}
	if isDef == 1 || vrfID == model.DefaultVRFId {
		return fmt.Errorf("全局默认 VRF (default) 不可删除")
	}
	var refCount int
	_ = pdb.QueryRow(`SELECT COUNT(*) FROM project_ip_prefixes WHERE vrf_id = ?`, vrfID).Scan(&refCount)
	if refCount > 0 {
		return fmt.Errorf("该 VRF 下仍有 %d 个 IP 网段，请先迁移或删除后再删 VRF", refCount)
	}
	_ = pdb.QueryRow(`SELECT COUNT(*) FROM project_ip_addresses WHERE vrf_id = ?`, vrfID).Scan(&refCount)
	if refCount > 0 {
		return fmt.Errorf("该 VRF 下仍有 %d 个 IP 地址记录，请先清理后再删 VRF", refCount)
	}
	_ = pdb.QueryRow(`SELECT COUNT(*) FROM device_l3_interfaces WHERE vrf_id = ?`, vrfID).Scan(&refCount)
	if refCount > 0 {
		return fmt.Errorf("该 VRF 仍被 %d 个三层接口引用，请先解绑后再删 VRF", refCount)
	}
	_, err = pdb.Exec(`DELETE FROM project_vrfs WHERE id = ?`, vrfID)
	return err
}

func (s *NetworkService) SetVRFDevices(projectID, vrfID string, deviceIDs []string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	if _, err := ensureVRFExistsQ(pdb, vrfID); err != nil {
		return err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM device_vrfs WHERE vrf_id = ?`, vrfID); err != nil {
		return err
	}
	seen := make(map[string]struct{})
	for _, raw := range deviceIDs {
		did := strings.TrimSpace(raw)
		if did == "" {
			continue
		}
		if _, ok := seen[did]; ok {
			continue
		}
		seen[did] = struct{}{}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO device_vrfs (device_id, vrf_id) VALUES (?, ?)`, did, vrfID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *NetworkService) getVRFByID(q sqlQuerier, id string) (*model.ProjectVRF, error) {
	list, err := listVRFsQ(q)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("VRF 不存在")
}

// ---------- VLAN CRUD & Batch ----------

func (s *NetworkService) ListVLANs(projectID, domain, vrfID string) ([]model.ProjectVLAN, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return listVLANsQ(pdb, domain, vrfID)
}

func listVLANsQ(q sqlQuerier, domain, vrfID string) ([]model.ProjectVLAN, error) {
	query := `
		SELECT v.id, v.vlan_domain, v.vlan_id, v.name, v.display_name, v.purpose,
		       COALESCE(v.vrf_id, ''), COALESCE(r.name, ''), COALESCE(r.color, ''),
		       v.is_l2_only, v.status, v.color, v.tags_json, v.remark, v.created_at, v.updated_at
		FROM project_vlans v
		LEFT JOIN project_vrfs r ON r.id = v.vrf_id
		WHERE 1=1
	`
	var args []any
	if strings.TrimSpace(domain) != "" {
		query += ` AND v.vlan_domain = ?`
		args = append(args, strings.TrimSpace(domain))
	}
	if strings.TrimSpace(vrfID) != "" {
		query += ` AND v.vrf_id = ?`
		args = append(args, strings.TrimSpace(vrfID))
	}
	query += ` ORDER BY v.vlan_domain ASC, v.vlan_id ASC`
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	list := make([]model.ProjectVLAN, 0)
	idx := make(map[string]int)
	for rows.Next() {
		var item model.ProjectVLAN
		var l2Only int
		var tagsJSON string
		if err := rows.Scan(
			&item.ID, &item.VLANDomain, &item.VLANID, &item.Name, &item.DisplayName, &item.Purpose,
			&item.VRFId, &item.VRFName, &item.VRFColor,
			&l2Only, &item.Status, &item.Color, &tagsJSON, &item.Remark, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			_ = rows.Close()
			return nil, err
		}
		item.IsL2Only = l2Only == 1
		if strings.TrimSpace(item.Color) == "" {
			item.Color = DefaultVLANColor(item.VLANID)
		}
		if tags, decErr := model.DecodeDeviceTagsJSON(tagsJSON); decErr == nil {
			item.Tags = tags
		} else {
			item.Tags = []string{}
		}
		idx[item.ID] = len(list)
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	// Enrich primary subnet & gateway info
	pRows, err := q.Query(`
		SELECT vlan_id, cidr, gateway_ip, gateway_mode
		FROM project_ip_prefixes
		WHERE vlan_id IS NOT NULL AND vlan_id != ''
		ORDER BY prefix_len DESC, cidr ASC
	`)
	if err == nil {
		for pRows.Next() {
			var vid, cidr, gw, gwMode string
			if pRows.Scan(&vid, &cidr, &gw, &gwMode) == nil {
				if i, ok := idx[vid]; ok {
					list[i].PrefixCount++
					if list[i].PrimaryCIDR == "" {
						list[i].PrimaryCIDR = cidr
						list[i].GatewayIP = gw
						list[i].GatewayMode = gwMode
					}
				}
			}
		}
		_ = pRows.Close()
	}

	// Enrich device counts from port configs and L3 interfaces
	devSets := make(map[string]map[string]struct{})
	addDev := func(vid, did string) {
		if devSets[vid] == nil {
			devSets[vid] = make(map[string]struct{})
		}
		devSets[vid][did] = struct{}{}
	}
	byKey := make(map[string]string, len(list))
	for _, v := range list {
		byKey[fmt.Sprintf("%s::%d", v.VLANDomain, v.VLANID)] = v.ID
	}
	cfgRows, err := q.Query(`SELECT device_id, vlan_domain, pvid_vlan_id, allowed_vlans_expr, untagged_vlans_expr, tagged_vlans_expr FROM device_port_l2l3_configs`)
	if err == nil {
		type pCfg struct {
			did, dom, allowed, untag, tag string
			pvid                          sql.NullInt64
		}
		var cfgs []pCfg
		for cfgRows.Next() {
			var c pCfg
			if cfgRows.Scan(&c.did, &c.dom, &c.pvid, &c.allowed, &c.untag, &c.tag) == nil {
				cfgs = append(cfgs, c)
			}
		}
		_ = cfgRows.Close()
		for _, c := range cfgs {
			dom := normalizeVLANDomain(c.dom)
			if c.pvid.Valid {
				if vid, ok := byKey[fmt.Sprintf("%s::%d", dom, int(c.pvid.Int64))]; ok {
					addDev(vid, c.did)
				}
			}
			for _, expr := range []string{c.allowed, c.untag, c.tag} {
				ids, isAll, perr := ParseVLANListExpr(expr)
				if perr != nil {
					continue
				}
				if isAll {
					for _, v := range list {
						if v.VLANDomain == dom {
							addDev(v.ID, c.did)
						}
					}
					continue
				}
				for _, vlanNum := range ids {
					if vid, ok := byKey[fmt.Sprintf("%s::%d", dom, vlanNum)]; ok {
						addDev(vid, c.did)
					}
				}
			}
		}
	}
	l3Rows, err := q.Query(`SELECT device_id, vlan_ref_id FROM device_l3_interfaces WHERE vlan_ref_id IS NOT NULL AND vlan_ref_id != ''`)
	if err == nil {
		for l3Rows.Next() {
			var did, vid string
			if l3Rows.Scan(&did, &vid) == nil {
				addDev(vid, did)
			}
		}
		_ = l3Rows.Close()
	}
	for i := range list {
		list[i].DeviceCount = len(devSets[list[i].ID])
	}
	return list, nil
}

func (s *NetworkService) CreateVLAN(projectID string, req model.ProjectVLAN) (*model.ProjectVLAN, error) {
	if req.VLANID < 1 || req.VLANID > 4094 {
		return nil, fmt.Errorf("VLAN ID 必须在 1 ~ 4094 之间")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	domain := normalizeVLANDomain(req.VLANDomain)
	vrfID := strings.TrimSpace(req.VRFId)
	if req.IsL2Only && vrfID == "" {
		vrfID = ""
	} else {
		vrfID, err = ensureVRFExistsQ(pdb, vrfID)
		if err != nil {
			return nil, err
		}
	}
	tags, err := model.NormalizeDeviceTags(req.Tags)
	if err != nil {
		tags = []string{}
	}
	tagsBytes, _ := json.Marshal(tags)
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("VLAN_%d", req.VLANID)
	}
	purpose := strings.TrimSpace(req.Purpose)
	if purpose == "" {
		purpose = "service"
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = "active"
	}
	color := ""
	if strings.TrimSpace(req.Color) != "" {
		color = validateHexColorOrDefault(req.Color, DefaultVLANColor(req.VLANID))
	}
	id := "vlan_" + uuid.NewString()[:12]
	now := nowTimestamp()
	_, err = pdb.Exec(`
		INSERT INTO project_vlans (id, vlan_domain, vlan_id, name, display_name, purpose, vrf_id, is_l2_only, status, color, tags_json, remark, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, domain, req.VLANID, name, strings.TrimSpace(req.DisplayName), purpose, nullableStrVal(vrfID), boolToInt(req.IsL2Only), status, color, string(tagsBytes), strings.TrimSpace(req.Remark), now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("作用域 [%s] 下 VLAN %d 已存在", domain, req.VLANID)
		}
		return nil, err
	}
	return s.getVLANByID(pdb, id)
}

func (s *NetworkService) UpdateVLAN(projectID, id string, req model.ProjectVLAN) (*model.ProjectVLAN, error) {
	if req.VLANID < 1 || req.VLANID > 4094 {
		return nil, fmt.Errorf("VLAN ID 必须在 1 ~ 4094 之间")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	var exists int
	if err := pdb.QueryRow(`SELECT COUNT(*) FROM project_vlans WHERE id = ?`, id).Scan(&exists); err != nil || exists == 0 {
		return nil, fmt.Errorf("VLAN 不存在")
	}
	domain := normalizeVLANDomain(req.VLANDomain)
	vrfID := strings.TrimSpace(req.VRFId)
	if req.IsL2Only && vrfID == "" {
		vrfID = ""
	} else {
		vrfID, err = ensureVRFExistsQ(pdb, vrfID)
		if err != nil {
			return nil, err
		}
	}
	tags, err := model.NormalizeDeviceTags(req.Tags)
	if err != nil {
		tags = []string{}
	}
	tagsBytes, _ := json.Marshal(tags)
	color := ""
	if strings.TrimSpace(req.Color) != "" {
		color = validateHexColorOrDefault(req.Color, DefaultVLANColor(req.VLANID))
	}
	now := nowTimestamp()
	_, err = pdb.Exec(`
		UPDATE project_vlans SET vlan_domain=?, vlan_id=?, name=?, display_name=?, purpose=?, vrf_id=?, is_l2_only=?, status=?, color=?, tags_json=?, remark=?, updated_at=?
		WHERE id=?
	`, domain, req.VLANID, strings.TrimSpace(req.Name), strings.TrimSpace(req.DisplayName), emptyFallback(strings.TrimSpace(req.Purpose), "service"),
		nullableStrVal(vrfID), boolToInt(req.IsL2Only), emptyFallback(strings.TrimSpace(req.Status), "active"),
		color, string(tagsBytes), strings.TrimSpace(req.Remark), now, id)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("作用域 [%s] 下 VLAN %d 已存在", domain, req.VLANID)
		}
		return nil, err
	}
	return s.getVLANByID(pdb, id)
}

func (s *NetworkService) DeleteVLAN(projectID, id string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	_, err = pdb.Exec(`DELETE FROM project_vlans WHERE id = ?`, id)
	return err
}

func (s *NetworkService) BatchCreateVLANs(projectID string, req model.BatchCreateVLANRequest) (*model.BatchCreateVLANResult, error) {
	if req.StartID < 1 || req.EndID > 4094 || req.StartID > req.EndID {
		return nil, fmt.Errorf("VLAN 起始/结束编号不合法 (1~4094)")
	}
	step := req.Step
	if step <= 0 {
		step = 1
	}
	total := (req.EndID-req.StartID)/step + 1
	if total > 500 {
		return nil, fmt.Errorf("单次批量创建 VLAN 不能超过 500 个")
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

	domain := normalizeVLANDomain(req.VLANDomain)
	vrfID := strings.TrimSpace(req.VRFId)
	if req.IsL2Only && vrfID == "" {
		vrfID = ""
	} else {
		vrfID, err = ensureVRFExistsQ(tx, vrfID)
		if err != nil {
			return nil, err
		}
	}
	nameTpl := strings.TrimSpace(req.NameTemplate)
	if nameTpl == "" {
		nameTpl = "VLAN_{id}"
	}
	dispTpl := strings.TrimSpace(req.DisplayTemplate)
	purpose := emptyFallback(strings.TrimSpace(req.Purpose), "service")
	status := emptyFallback(strings.TrimSpace(req.Status), "active")
	now := nowTimestamp()

	// Optional auto-subnetting setup
	var parentPfx netip.Prefix
	var canAutoSub bool
	var existingPFXs []netip.Prefix
	subLen := req.SubnetPrefixLen
	if subLen <= 0 {
		subLen = 24
	}
	gwPolicy := req.GatewayPolicy
	if gwPolicy != "last" {
		gwPolicy = "first"
	}
	if strings.TrimSpace(req.ParentPrefixID) != "" && !req.IsL2Only {
		var cidrStr, pvrf string
		if err := tx.QueryRow(`SELECT cidr, vrf_id FROM project_ip_prefixes WHERE id = ?`, req.ParentPrefixID).Scan(&cidrStr, &pvrf); err != nil {
			return nil, fmt.Errorf("父容器网段不存在")
		}
		if vrfID == "" {
			vrfID = pvrf
		}
		if pvrf != vrfID {
			return nil, fmt.Errorf("父容器网段所属 VRF 与 VLAN 不一致")
		}
		if p, perr := netip.ParsePrefix(cidrStr); perr == nil && p.Addr().Is4() && subLen > p.Bits() && subLen <= 31 {
			parentPfx = p.Masked()
			canAutoSub = true
			pRows, err := tx.Query(`SELECT cidr FROM project_ip_prefixes WHERE vrf_id = ? AND ip_version = 4 AND node_type NOT IN ('container', 'p2p_pool') AND id != ?`, vrfID, req.ParentPrefixID)
			if err != nil {
				return nil, err
			}
			if err == nil {
				for pRows.Next() {
					var c string
					if pRows.Scan(&c) == nil {
						if ep, eerr := netip.ParsePrefix(c); eerr == nil {
							existingPFXs = append(existingPFXs, ep.Masked())
						}
					}
				}
				_ = pRows.Close()
			}
		}
	}

	res := &model.BatchCreateVLANResult{VLANs: []model.ProjectVLAN{}}
	createdIDs := make([]string, 0, total)
	for vid := req.StartID; vid <= req.EndID; vid += step {
		var dup int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM project_vlans WHERE vlan_domain = ? AND vlan_id = ?`, domain, vid).Scan(&dup)
		if dup > 0 {
			res.SkippedVLANs++
			continue
		}
		id := "vlan_" + uuid.NewString()[:12]
		name := strings.ReplaceAll(nameTpl, "{id}", strconv.Itoa(vid))
		disp := strings.ReplaceAll(dispTpl, "{id}", strconv.Itoa(vid))
		if _, err := tx.Exec(`
			INSERT INTO project_vlans (id, vlan_domain, vlan_id, name, display_name, purpose, vrf_id, is_l2_only, status, color, tags_json, remark, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', '[]', ?, ?, ?)
		`, id, domain, vid, name, disp, purpose, nullableStrVal(vrfID), boolToInt(req.IsL2Only), status, strings.TrimSpace(req.Remark), now, now); err != nil {
			return nil, err
		}
		res.CreatedVLANs++
		createdIDs = append(createdIDs, id)

		if canAutoSub {
			nextSub, ok := findNextFreeSubnetV4(parentPfx, subLen, existingPFXs)
			if ok {
				existingPFXs = append(existingPFXs, nextSub)
				gwIP := defaultGatewayForPrefix(nextSub, gwPolicy)
				pid := "pfx_" + uuid.NewString()[:12]
				if _, err := tx.Exec(`
					INSERT INTO project_ip_prefixes (id, vrf_id, parent_id, cidr, ip_version, prefix_len, node_type, status, name, vlan_id, gateway_ip, gateway_mode, dhcp_mode, dhcp_range, region, room, remark, created_at, updated_at)
					VALUES (?, ?, ?, ?, 4, ?, 'subnet', 'active', ?, ?, ?, 'single', 'none', '', '', '', '', ?, ?)
				`, pid, vrfID, req.ParentPrefixID, nextSub.String(), nextSub.Bits(), emptyFallback(disp, name), id, gwIP, now, now); err == nil {
					res.CreatedPrefixes++
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	all, err := listVLANsQ(pdb, domain, "")
	if err == nil {
		set := make(map[string]struct{}, len(createdIDs))
		for _, id := range createdIDs {
			set[id] = struct{}{}
		}
		for _, v := range all {
			if _, ok := set[v.ID]; ok {
				res.VLANs = append(res.VLANs, v)
			}
		}
	}
	return res, nil
}

func (s *NetworkService) getVLANByID(q sqlQuerier, id string) (*model.ProjectVLAN, error) {
	list, err := listVLANsQ(q, "", "")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("VLAN 不存在")
}

// GetProjectNetworkSnapshot loads all L2/L3 planning records in one pass.
func (s *NetworkService) GetProjectNetworkSnapshot(projectID string) (*model.ProjectNetworkSnapshot, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return loadNetworkSnapshotQ(pdb)
}

func loadNetworkSnapshotQ(q sqlQuerier) (*model.ProjectNetworkSnapshot, error) {
	snap := &model.ProjectNetworkSnapshot{
		VRFs:          []model.ProjectVRF{},
		VLANs:         []model.ProjectVLAN{},
		Prefixes:      []model.ProjectIPPrefix{},
		IPAddresses:   []model.ProjectIPAddress{},
		LAGs:          []model.DeviceLAG{},
		PortConfigs:   []model.DevicePortL2L3Config{},
		L3Interfaces:  []model.DeviceL3Interface{},
		GatewayGroups: []model.GatewayGroup{},
		HADomains:     []model.HADomain{},
	}
	if !tableExistsQ(q, "project_vrfs") {
		return snap, nil
	}
	var err error
	if snap.VRFs, err = listVRFsQ(q); err != nil {
		return nil, err
	}
	if snap.VLANs, err = listVLANsQ(q, "", ""); err != nil {
		return nil, err
	}
	if snap.Prefixes, err = listPrefixesQ(q, "", "", false); err != nil {
		return nil, err
	}
	if snap.IPAddresses, err = listIPAddressesQ(q, "", "", ""); err != nil {
		return nil, err
	}
	if snap.LAGs, err = listLAGsQ(q, ""); err != nil {
		return nil, err
	}
	if snap.PortConfigs, err = listPortConfigsQ(q, ""); err != nil {
		return nil, err
	}
	if snap.L3Interfaces, err = listL3InterfacesQ(q, "", ""); err != nil {
		return nil, err
	}
	if snap.GatewayGroups, err = listGatewayGroupsQ(q); err != nil {
		return nil, err
	}
	if snap.HADomains, err = listHADomainsQ(q); err != nil {
		return nil, err
	}
	snap.HasL2L3Data = len(snap.VRFs) > 1 || len(snap.VLANs) > 0 || len(snap.Prefixes) > 0 ||
		len(snap.IPAddresses) > 0 || len(snap.LAGs) > 0 || len(snap.PortConfigs) > 0 ||
		len(snap.L3Interfaces) > 0 || len(snap.GatewayGroups) > 0 || len(snap.HADomains) > 0
	return snap, nil
}
