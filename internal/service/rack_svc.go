package service

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

const (
	MinRackU     = 4
	MaxRackU     = 60
	DefaultRackU = 42
)

// ValidateRackU ensures a rack U height falls within the supported [MinRackU, MaxRackU] range.
func ValidateRackU(totalU int) error {
	if totalU < MinRackU || totalU > MaxRackU {
		return fmt.Errorf("机柜总 U 高须在 %dU ~ %dU 之间", MinRackU, MaxRackU)
	}
	return nil
}

// GetProjectDefaultRackU defaults to 42 only when the setting is absent.
// Query, Scan, malformed values and out-of-range capacities are errors.
func GetProjectDefaultRackU(q interface{ QueryRow(string, ...any) *sql.Row }) (int, error) {
	var raw string
	if err := q.QueryRow(`SELECT value FROM project_meta WHERE key = 'settings_default_rack_u'`).Scan(&raw); err != nil {
		if err == sql.ErrNoRows {
			return DefaultRackU, nil
		}
		return 0, fmt.Errorf("读取项目默认机柜 U 高失败: %w", err)
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("项目默认机柜 U 高 %q 不是有效整数: %w", raw, err)
	}
	if err := ValidateRackU(v); err != nil {
		return 0, fmt.Errorf("项目默认机柜 U 高 %q 无效: %w", raw, err)
	}
	return v, nil
}

// EnsureProjectCabinetsMaterializedTx creates missing project_cabinets rows for devices using defaultU.
func EnsureProjectCabinetsMaterializedTx(q interface {
	Exec(string, ...any) (sql.Result, error)
}, defaultU int) error {
	if err := ValidateRackU(defaultU); err != nil {
		return fmt.Errorf("无法使用无效默认 U 高创建机柜: %w", err)
	}
	_, err := q.Exec(`
		INSERT OR IGNORE INTO project_cabinets (id, region, room, cabinet, total_u, sort_order, remark)
		SELECT 'cab_' || lower(hex(randomblob(6))),
		       COALESCE(NULLIF(TRIM(region), ''), '默认区域'),
		       TRIM(room),
		       TRIM(cabinet),
		       ?, 0, ''
		FROM project_devices
		WHERE TRIM(room) != '' AND TRIM(cabinet) != ''
		GROUP BY COALESCE(NULLIF(TRIM(region), ''), '默认区域'), TRIM(room), TRIM(cabinet)
	`, defaultU)
	return err
}

// BatchUpdateProjectRackUTx updates project_meta default rack U and batch-updates all cabinets in the project.
func BatchUpdateProjectRackUTx(tx *sql.Tx, totalU int) (int64, error) {
	return BatchUpdateProjectRackUSmartTx(tx, 0, totalU, true)
}

// BatchUpdateProjectRackUSmartTx updates project default rack U and selectively updates cabinets (B8):
// when applyToAll is false and oldDefaultU > 0, only cabinets matching oldDefaultU are updated so manually customized cabinets stay intact.
func BatchUpdateProjectRackUSmartTx(tx *sql.Tx, oldDefaultU, targetU int, applyToAll bool) (int64, error) {
	if err := ValidateRackU(targetU); err != nil {
		return 0, err
	}
	currentDefault, err := GetProjectDefaultRackU(tx)
	if err != nil {
		return 0, err
	}
	if err := EnsureProjectCabinetsMaterializedTx(tx, currentDefault); err != nil {
		return 0, err
	}
	// Check every selected cabinet before changing either the default or any row.
	rows, err := tx.Query(`
		SELECT d.hostname, d.u_start, d.u_height, c.room, c.cabinet
		FROM project_devices d
		JOIN project_cabinets c ON COALESCE(NULLIF(TRIM(d.region), ''), '默认区域') = COALESCE(NULLIF(TRIM(c.region), ''), '默认区域')
		 AND TRIM(d.room) = TRIM(c.room) AND TRIM(d.cabinet) = TRIM(c.cabinet)
		WHERE d.u_start IS NOT NULL AND c.total_u > ? AND (? OR c.total_u = ?)
		 AND d.u_start + MAX(d.u_height, 1) - 1 > ?
		ORDER BY d.hostname
	`, targetU, applyToAll || oldDefaultU <= 0, oldDefaultU, targetU)
	if err != nil {
		return 0, err
	}
	var overflows []string
	for rows.Next() {
		var host, room, cabinet string
		var start, height int
		if err := rows.Scan(&host, &start, &height, &room, &cabinet); err != nil {
			rows.Close()
			return 0, err
		}
		overflows = append(overflows, fmt.Sprintf("%s/%s: %s(%s)", room, cabinet, host, model.FormatURange(&start, height)))
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(overflows) > 0 {
		return 0, &ErrDeviceUConflict{Message: fmt.Sprintf("缩容保护：目标 %dU 无法容纳设备：%s", targetU, strings.Join(overflows, "、"))}
	}
	if _, err := tx.Exec(
		`INSERT INTO project_meta(key, value) VALUES('settings_default_rack_u', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		strconv.Itoa(targetU),
	); err != nil {
		return 0, err
	}
	var res sql.Result
	if applyToAll || oldDefaultU <= 0 {
		res, err = tx.Exec(`UPDATE project_cabinets SET total_u = ?`, targetU)
	} else {
		res, err = tx.Exec(`UPDATE project_cabinets SET total_u = ? WHERE total_u = ?`, targetU, oldDefaultU)
	}
	if err != nil {
		return 0, err
	}
	aff, _ := res.RowsAffected()
	return aff, nil
}

// RackService handles structured U-position validation, conflict detection, and rack elevation views.
type RackService struct {
	projMgr *database.ProjectDBManager
}

func NewRackService(projMgr *database.ProjectDBManager) *RackService {
	return &RackService{projMgr: projMgr}
}

// EnsureCabinetAndValidateUTx ensures (region, room, cabinet) is registered in project_cabinets
// and validates that [uStart, uStart+uHeight-1] fits within total_u and does not overlap other devices.
// Invalid placement returns an ordinary error; hasConflict is reserved for actual U-slot overlaps.
func EnsureCabinetAndValidateUTx(
	tx *sql.Tx,
	excludeDeviceID string,
	region, room, cabinet string,
	uStart *int,
	uHeight int,
	rackSlot ...string,
) (hasConflict bool, conflictDetail string, err error) {
	if uHeight < 1 {
		return false, "", fmt.Errorf("设备 U 高必须大于 0")
	}
	slot := model.RackSlotFull
	if len(rackSlot) > 0 {
		slot, err = model.ParseRackSlot(rackSlot[0])
		if err != nil {
			return false, "", err
		}
	}
	if uStart != nil && *uStart < 1 {
		return false, "", fmt.Errorf("U位越界：起始 U 位必须大于等于 1")
	}
	room = strings.TrimSpace(room)
	cabinet = strings.TrimSpace(cabinet)
	region = strings.TrimSpace(region)
	if region == "" {
		region = "默认区域"
	}

	if room == "" || cabinet == "" {
		if uStart != nil {
			return false, "", fmt.Errorf("填写起始 U 位前请先填写所属机房和机柜编号")
		}
		return false, "", nil
	}

	// Ensure cabinet row exists with project default U height
	var cabID string
	var totalU int
	qErr := tx.QueryRow(`
		SELECT id, total_u FROM project_cabinets
		WHERE COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ? AND TRIM(room) = ? AND TRIM(cabinet) = ?
	`, region, room, cabinet).Scan(&cabID, &totalU)
	if qErr == sql.ErrNoRows {
		cabID = "cab_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		totalU, err = GetProjectDefaultRackU(tx)
		if err != nil {
			return false, "", err
		}
		if _, insErr := tx.Exec(`
			INSERT INTO project_cabinets (id, region, room, cabinet, total_u, sort_order, remark)
			VALUES (?, ?, ?, ?, ?, 0, '')
		`, cabID, region, room, cabinet, totalU); insErr != nil {
			return false, "", insErr
		}
	} else if qErr != nil {
		return false, "", qErr
	}

	if uStart == nil {
		return false, "", nil
	}
	startA := *uStart
	// Compare remaining capacity before addition so large inputs cannot overflow.
	if startA > totalU || uHeight > totalU-startA+1 {
		return false, "", fmt.Errorf("U位越界：机柜 [%s-%s] 总高度为 %dU，无法在 U%d 放置 %dU 设备",
			room, cabinet, totalU, startA, uHeight)
	}
	endA := startA + uHeight - 1

	rows, err := tx.Query(`
		SELECT hostname, u_start, u_height, rack_slot FROM project_devices
		WHERE COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ?
		  AND TRIM(room) = ?
		  AND TRIM(cabinet) = ?
		  AND u_start IS NOT NULL
		  AND id != ?
	`, region, room, cabinet, excludeDeviceID)
	if err != nil {
		return false, "", err
	}
	defer rows.Close()

	var overlaps []string
	for rows.Next() {
		var otherHost, otherSlot string
		var otherStart, otherHeight int
		if err := rows.Scan(&otherHost, &otherStart, &otherHeight, &otherSlot); err != nil {
			return false, "", err
		}
		if otherHeight < 1 {
			otherHeight = 1
		}
		otherEnd := otherStart + otherHeight - 1
		if startA <= otherEnd && otherStart <= endA && model.RackSlotsOverlap(slot, otherSlot) {
			overlaps = append(overlaps, fmt.Sprintf("%s (%s)", otherHost, model.FormatURangeWithSlot(&otherStart, otherHeight, otherSlot)))
		}
	}
	if err := rows.Err(); err != nil {
		return false, "", err
	}
	if len(overlaps) > 0 {
		return true, fmt.Sprintf("同机柜 U 位重叠冲突：%s 与同机柜 [%s-%s] 设备 %s 重叠",
			model.FormatURangeWithSlot(uStart, uHeight, slot), room, cabinet, strings.Join(overlaps, "、")), nil
	}

	return false, "", nil
}

// ComputeDeviceUConflicts computes live U-slot conflicts for all devices in a project DB.
func ComputeDeviceUConflicts(pdb *sql.DB) (map[string]string, error) {
	return computeDeviceUConflicts(context.Background(), pdb)
}

func computeDeviceUConflicts(ctx context.Context, pdb interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}) (map[string]string, error) {
	defaultU, err := GetProjectDefaultRackU(pdb)
	if err != nil {
		return nil, err
	}
	cabTotals := make(map[string]int)
	cRows, err := pdb.Query(`SELECT region, room, cabinet, total_u FROM project_cabinets`)
	if err != nil {
		return nil, err
	}
	for cRows.Next() {
		var reg, rm, cab string
		var tu int
		if err := cRows.Scan(&reg, &rm, &cab, &tu); err != nil {
			cRows.Close()
			return nil, err
		}
		cabTotals[rackKey(reg, rm, cab)] = tu
	}
	if err := cRows.Err(); err != nil {
		cRows.Close()
		return nil, err
	}
	cRows.Close()

	type devSlot struct {
		id       string
		host     string
		reg      string
		room     string
		cab      string
		uStart   int
		uHeight  int
		uEnd     int
		rackSlot string
	}
	rows, err := pdb.Query(`
		SELECT id, hostname, region, room, cabinet, u_start, u_height, rack_slot
		FROM project_devices
		WHERE u_start IS NOT NULL AND TRIM(room) != '' AND TRIM(cabinet) != ''
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byRack := make(map[string][]devSlot)
	for rows.Next() {
		var d devSlot
		if err := rows.Scan(&d.id, &d.host, &d.reg, &d.room, &d.cab, &d.uStart, &d.uHeight, &d.rackSlot); err != nil {
			return nil, err
		}
		d.rackSlot = model.NormalizeRackSlot(d.rackSlot)
		if d.uHeight < 1 {
			d.uHeight = 1
		}
		d.uEnd = d.uStart + d.uHeight - 1
		k := rackKey(d.reg, d.room, d.cab)
		byRack[k] = append(byRack[k], d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	conflicts := make(map[string]string)
	for k, devs := range byRack {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		totalU := cabTotals[k]
		if totalU <= 0 {
			totalU = defaultU
		}
		for i, a := range devs {
			var reasons []string
			if a.uStart < 1 || a.uEnd > totalU {
				reasons = append(reasons, fmt.Sprintf("超出机柜容量(%dU)", totalU))
			}
			for j, b := range devs {
				if j%256 == 0 {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				if i == j {
					continue
				}
				if a.uStart <= b.uEnd && b.uStart <= a.uEnd && model.RackSlotsOverlap(a.rackSlot, b.rackSlot) {
					uStartCopy := b.uStart
					reasons = append(reasons, fmt.Sprintf("与 %s(%s) 重叠", b.host, model.FormatURangeWithSlot(&uStartCopy, b.uHeight, b.rackSlot)))
				}
			}
			if len(reasons) > 0 {
				conflicts[a.id] = strings.Join(reasons, "；")
			}
		}
	}
	return conflicts, nil
}

// ListRacks returns all cabinets in a project with full U-slot device placement and conflict info.
func (s *RackService) ListRacks(projectID string) ([]model.ProjectCabinet, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	defaultU, err := GetProjectDefaultRackU(pdb)
	if err != nil {
		return nil, err
	}

	// Ensure any (region, room, cabinet) referenced by project_devices is materialized in project_cabinets
	if err := EnsureProjectCabinetsMaterializedTx(pdb, defaultU); err != nil {
		return nil, err
	}

	conflictMap, err := ComputeDeviceUConflicts(pdb)
	if err != nil {
		return nil, err
	}

	cRows, err := pdb.Query(`
		SELECT id, region, room, cabinet, total_u, sort_order, remark, max_power_w, max_weight_kg
		FROM project_cabinets
		ORDER BY region ASC, room ASC, sort_order ASC, cabinet ASC
	`)
	if err != nil {
		return nil, err
	}
	defer cRows.Close()

	var cabinets []model.ProjectCabinet
	cabIdx := make(map[string]int)
	for cRows.Next() {
		var c model.ProjectCabinet
		if err := cRows.Scan(&c.ID, &c.Region, &c.Room, &c.Cabinet, &c.TotalU, &c.SortOrder, &c.Remark, &c.MaxPowerW, &c.MaxWeightKg); err != nil {
			return nil, err
		}
		if c.TotalU <= 0 {
			c.TotalU = defaultU
		}
		if c.MaxPowerW <= 0 {
			c.MaxPowerW = 5000
		}
		if c.MaxWeightKg <= 0 {
			c.MaxWeightKg = 800
		}
		c.Devices = []model.RackDeviceSlot{}
		c.Conflicts = []string{}
		cabIdx[rackKey(c.Region, c.Room, c.Cabinet)] = len(cabinets)
		cabinets = append(cabinets, c)
	}
	if err := cRows.Err(); err != nil {
		return nil, err
	}

	dRows, err := pdb.Query(`
		SELECT id, hostname, model, category, form_factor, role, region, room, cabinet, u_start, u_height, rack_slot, power_w, weight_kg, mgmt_ip
		FROM project_devices
		WHERE TRIM(room) != '' AND TRIM(cabinet) != '' AND u_start IS NOT NULL
		ORDER BY u_start DESC, rack_slot ASC, hostname ASC
	`)
	if err != nil {
		return nil, err
	}
	defer dRows.Close()

	for dRows.Next() {
		var slot model.RackDeviceSlot
		var reg, rm, cab string
		if err := dRows.Scan(
			&slot.DeviceID, &slot.Hostname, &slot.Model, &slot.Category, &slot.FormFactor,
			&slot.Role, &reg, &rm, &cab, &slot.UStart, &slot.UHeight, &slot.RackSlot, &slot.PowerW, &slot.WeightKg, &slot.MgmtIP,
		); err != nil {
			return nil, err
		}
		slot.RackSlot = model.NormalizeRackSlot(slot.RackSlot)
		if slot.UHeight < 1 {
			slot.UHeight = 1
		}
		slot.UEnd = slot.UStart + slot.UHeight - 1
		if cMsg, bad := conflictMap[slot.DeviceID]; bad {
			slot.HasConflict = true
			idx, exists := cabIdx[rackKey(reg, rm, cab)]
			if exists {
				cabinets[idx].HasConflict = true
				cabinets[idx].Conflicts = append(cabinets[idx].Conflicts, fmt.Sprintf("%s: %s", slot.Hostname, cMsg))
			}
		}
		if idx, exists := cabIdx[rackKey(reg, rm, cab)]; exists {
			cabinets[idx].Devices = append(cabinets[idx].Devices, slot)
			cabinets[idx].DeviceCount++
			cabinets[idx].TotalPowerW = math.Round((cabinets[idx].TotalPowerW+slot.PowerW)*10) / 10
			cabinets[idx].TotalWeightKg = math.Round((cabinets[idx].TotalWeightKg+slot.WeightKg)*10) / 10
		}
	}

	if err := dRows.Err(); err != nil {
		return nil, err
	}

	// Calculate UsedU accurately by bitset/map (even if overlapping)
	for i := range cabinets {
		occupied := make(map[int]bool)
		for _, dv := range cabinets[i].Devices {
			for u := dv.UStart; u <= dv.UEnd; u++ {
				if u >= 1 && u <= cabinets[i].TotalU {
					occupied[u] = true
				}
			}
		}
		cabinets[i].UsedU = len(occupied)
		sort.Slice(cabinets[i].Devices, func(a, b int) bool {
			if cabinets[i].Devices[a].UStart != cabinets[i].Devices[b].UStart {
				return cabinets[i].Devices[a].UStart > cabinets[i].Devices[b].UStart
			}
			return cabinets[i].Devices[a].RackSlot < cabinets[i].Devices[b].RackSlot
		})
	}

	return cabinets, nil
}

// UpdateCabinet modifies cabinet total_u (4~60), sort_order, or remark with B8 shrink-overflow guard unless force is true.
func (s *RackService) UpdateCabinet(projectID, cabinetID string, totalU, sortOrder int, remark string, force ...bool) error {
	forceShrink := len(force) > 0 && force[0]
	_, err := s.updateCabinetDetailed(projectID, cabinetID, model.UpdateCabinetRequest{
		TotalU:    totalU,
		SortOrder: sortOrder,
		Remark:    remark,
		Force:     forceShrink,
	}, true)
	return err
}

// SpaceRelocateOp defines a unified normalized spatial rename/migration operation.
type SpaceRelocateOp struct {
	Kind       string // region | room | cabinet
	CabinetID  string
	OldRegion  string
	OldRoom    string
	OldCabinet string
	NewRegion  string
	NewRoom    string
	NewCabinet string
}

// NormalizeRegion normalizes blank region strings to "默认区域" to match project_cabinets natural keys.
func NormalizeRegion(region string) string {
	r := strings.TrimSpace(region)
	if r == "" {
		return "默认区域"
	}
	return r
}

// relocateSpaceCabinetsTx preflights the projected layout before merging any
// cabinets. Room names are scoped by region: a legacy project-wide rename may
// affect several regions, but can never merge cabinets across those regions.
func relocateSpaceCabinetsTx(tx *sql.Tx, op SpaceRelocateOp) error {
	defaultU, err := GetProjectDefaultRackU(tx)
	if err != nil {
		return err
	}
	if err := EnsureProjectCabinetsMaterializedTx(tx, defaultU); err != nil {
		return err
	}
	project := func(region, room, cabinet string) (string, string, string, bool) {
		region, room, cabinet = NormalizeRegion(region), strings.TrimSpace(room), strings.TrimSpace(cabinet)
		if op.Kind == "region" && region == NormalizeRegion(op.OldRegion) {
			return NormalizeRegion(op.NewRegion), room, cabinet, true
		}
		if op.Kind == "room" && room == strings.TrimSpace(op.OldRoom) &&
			(strings.TrimSpace(op.OldRegion) == "" || region == NormalizeRegion(op.OldRegion)) {
			return region, strings.TrimSpace(op.NewRoom), cabinet, true
		}
		return region, room, cabinet, false
	}
	type cabinetGroup struct {
		region, room, cabinet string
		members               []model.ProjectCabinet
		keeper                int
		totalU                int
		power, weight         float64
		affected              bool
	}
	groups := make(map[string]*cabinetGroup)
	rows, err := tx.Query(`SELECT id, region, room, cabinet, total_u, max_power_w, max_weight_kg FROM project_cabinets ORDER BY id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var c model.ProjectCabinet
		if err := rows.Scan(&c.ID, &c.Region, &c.Room, &c.Cabinet, &c.TotalU, &c.MaxPowerW, &c.MaxWeightKg); err != nil {
			rows.Close()
			return err
		}
		reg, room, cab, moved := project(c.Region, c.Room, c.Cabinet)
		key := rackKey(reg, room, cab)
		g := groups[key]
		if g == nil {
			g = &cabinetGroup{region: reg, room: room, cabinet: cab}
			groups[key] = g
		}
		if !moved {
			g.keeper = len(g.members) // Prefer the existing target's ID and other metadata.
		}
		g.members = append(g.members, c)
		g.affected = g.affected || moved
		totalU := c.TotalU
		if ValidateRackU(totalU) != nil {
			totalU = defaultU
		}
		if totalU > g.totalU {
			g.totalU = totalU
		}
		power, weight := c.MaxPowerW, c.MaxWeightKg
		if power <= 0 || math.IsNaN(power) || math.IsInf(power, 0) {
			power = 5000
		}
		if weight <= 0 || math.IsNaN(weight) || math.IsInf(weight, 0) {
			weight = 800
		}
		g.power = math.Max(g.power, power)
		g.weight = math.Max(g.weight, weight)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	type placement struct {
		host, slot    string
		start, height int
	}
	placements := make(map[string][]placement)
	rows, err = tx.Query(`SELECT hostname, region, room, cabinet, u_start, u_height, rack_slot
		FROM project_devices WHERE u_start IS NOT NULL AND TRIM(room) != '' AND TRIM(cabinet) != ''`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var p placement
		var reg, room, cab string
		if err := rows.Scan(&p.host, &reg, &room, &cab, &p.start, &p.height, &p.slot); err != nil {
			rows.Close()
			return err
		}
		reg, room, cab, _ = project(reg, room, cab)
		key := rackKey(reg, room, cab)
		if g := groups[key]; g != nil && g.affected {
			if p.height < 1 {
				p.height = 1
			}
			placements[key] = append(placements[key], p)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for key, g := range groups {
		if !g.affected {
			continue
		}
		if g.totalU <= 0 {
			g.totalU = defaultU
		}
		for i, p := range placements[key] {
			if p.start < 1 || p.start > g.totalU || p.height > g.totalU-p.start+1 {
				return fmt.Errorf("空间迁移失败：机柜 [%s / %s / %s] 合并后设备 [%s] U位越界（总高 %dU）", g.region, g.room, g.cabinet, p.host, g.totalU)
			}
			for _, other := range placements[key][:i] {
				if p.start <= other.start+other.height-1 && other.start <= p.start+p.height-1 && model.RackSlotsOverlap(p.slot, other.slot) {
					return &ErrDeviceUConflict{Message: fmt.Sprintf("空间迁移失败：机柜 [%s / %s / %s] 合并后设备 [%s] 与 [%s] U位槽位重叠冲突", g.region, g.room, g.cabinet, p.host, other.host)}
				}
			}
		}
	}
	// Only write after all affected destination layouts have passed validation.
	for _, g := range groups {
		if !g.affected {
			continue
		}
		for i, c := range g.members {
			if i != g.keeper {
				if _, err := tx.Exec(`DELETE FROM project_cabinets WHERE id = ?`, c.ID); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(`UPDATE project_cabinets SET region=?, room=?, cabinet=?, total_u=?, max_power_w=?, max_weight_kg=? WHERE id=?`,
			g.region, g.room, g.cabinet, g.totalU, g.power, g.weight, g.members[g.keeper].ID); err != nil {
			return err
		}
	}
	return nil
}

// CascadeSpaceRelocateTx atomically cascades region, room, or cabinet triplet renames/relocations across
// project_cabinets and project_devices using unified normalized predicates, then recalculates all link spaces.
func CascadeSpaceRelocateTx(tx *sql.Tx, op SpaceRelocateOp, now string) (int64, []string, error) {
	if strings.TrimSpace(now) == "" {
		now = time.Now().Format("2006-01-02 15:04:05")
	}
	var affected int64
	changed := false

	switch op.Kind {
	case "region":
		oldNorm := NormalizeRegion(op.OldRegion)
		newNorm := NormalizeRegion(op.NewRegion)
		if oldNorm == newNorm {
			return 0, nil, nil
		}
		if err := relocateSpaceCabinetsTx(tx, op); err != nil {
			return 0, nil, err
		}
		changed = true
		res, err := tx.Exec(`
			UPDATE project_devices
			SET region = ?, updated_at = ?
			WHERE COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ?
		`, newNorm, now, oldNorm)
		if err != nil {
			return 0, nil, err
		}
		affected, _ = res.RowsAffected()

	case "room":
		oldClean := strings.TrimSpace(op.OldRoom)
		newClean := strings.TrimSpace(op.NewRoom)
		if oldClean == "" || newClean == "" || oldClean == newClean {
			return 0, nil, nil
		}
		if strings.TrimSpace(op.OldRegion) == "" {
			// Resolve an unambiguous legacy room name to its region before
			// updating. Ambiguous names are preflighted independently per region.
			var count int
			var region sql.NullString
			if err := tx.QueryRow(`SELECT COUNT(*), MIN(region) FROM (
				SELECT COALESCE(NULLIF(TRIM(region), ''), '默认区域') AS region FROM project_devices WHERE TRIM(room) = ?
				UNION
				SELECT COALESCE(NULLIF(TRIM(region), ''), '默认区域') AS region FROM project_cabinets WHERE TRIM(room) = ?
			)`, oldClean, oldClean).Scan(&count, &region); err != nil {
				return 0, nil, err
			}
			if count == 1 {
				op.OldRegion = region.String
			}
		}
		if err := relocateSpaceCabinetsTx(tx, op); err != nil {
			return 0, nil, err
		}
		changed = true
		res, err := tx.Exec(`
			UPDATE project_devices
			SET room = ?, updated_at = ?
			WHERE TRIM(room) = ?
			  AND (? = '' OR COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ?)
		`, newClean, now, oldClean, strings.TrimSpace(op.OldRegion), NormalizeRegion(op.OldRegion))
		if err != nil {
			return 0, nil, err
		}
		affected, _ = res.RowsAffected()

	case "cabinet":
		oldReg := NormalizeRegion(op.OldRegion)
		oldRm := strings.TrimSpace(op.OldRoom)
		oldCab := strings.TrimSpace(op.OldCabinet)
		newReg := NormalizeRegion(op.NewRegion)
		newRm := strings.TrimSpace(op.NewRoom)
		newCab := strings.TrimSpace(op.NewCabinet)
		if newRm == "" || newCab == "" {
			return 0, nil, fmt.Errorf("机房名称与机柜编号不能为空")
		}
		if oldReg == newReg && oldRm == newRm && oldCab == newCab {
			return 0, nil, nil
		}
		var dup int
		if err := tx.QueryRow(`
			SELECT COUNT(*) FROM project_cabinets
			WHERE COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ?
			  AND TRIM(room) = ?
			  AND TRIM(cabinet) = ?
			  AND id != ?
		`, newReg, newRm, newCab, op.CabinetID).Scan(&dup); err != nil {
			return 0, nil, err
		}
		if dup > 0 {
			return 0, nil, fmt.Errorf("目标空间 [%s / %s / %s] 已存在同名机柜", newReg, newRm, newCab)
		}
		changed = true
		if _, err := tx.Exec(`
			UPDATE project_cabinets SET region = ?, room = ?, cabinet = ? WHERE id = ?
		`, newReg, newRm, newCab, op.CabinetID); err != nil {
			return 0, nil, err
		}
		res, err := tx.Exec(`
			UPDATE project_devices
			SET region = ?, room = ?, cabinet = ?, updated_at = ?
			WHERE COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ?
			  AND TRIM(room) = ?
			  AND TRIM(cabinet) = ?
		`, newReg, newRm, newCab, now, oldReg, oldRm, oldCab)
		if err != nil {
			return 0, nil, err
		}
		affected, _ = res.RowsAffected()
	}

	if !changed {
		return 0, nil, nil
	}
	warnings, err := RecalculateAllLinksSpaceTx(tx, now)
	if err != nil {
		return affected, nil, err
	}
	return affected, warnings, nil
}

// CreateCabinet explicitly creates a standalone cabinet row under a normalized (region, room, cabinet) triplet.
func (s *RackService) CreateCabinet(projectID string, req model.CreateCabinetRequest) (*model.ProjectCabinet, error) {
	room := strings.TrimSpace(req.Room)
	cabinet := strings.TrimSpace(req.Cabinet)
	if room == "" || cabinet == "" {
		return nil, fmt.Errorf("所属机房与机柜编号不能为空")
	}
	region := NormalizeRegion(req.Region)
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	totalU := req.TotalU
	if totalU == 0 {
		totalU, err = GetProjectDefaultRackU(tx)
		if err != nil {
			return nil, err
		}
	}
	if err := ValidateRackU(totalU); err != nil {
		return nil, err
	}
	maxPowerW := req.MaxPowerW
	if maxPowerW <= 0 {
		maxPowerW = 5000
	}
	maxWeightKg := req.MaxWeightKg
	if maxWeightKg <= 0 {
		maxWeightKg = 800
	}

	var exists int
	if err := tx.QueryRow(`
		SELECT COUNT(*) FROM project_cabinets
		WHERE COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ?
		  AND TRIM(room) = ?
		  AND TRIM(cabinet) = ?
	`, region, room, cabinet).Scan(&exists); err != nil {
		return nil, err
	}
	if exists > 0 {
		return nil, fmt.Errorf("机柜 [%s / %s / %s] 已存在", region, room, cabinet)
	}

	cabID := "cab_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	if _, err := tx.Exec(`
		INSERT INTO project_cabinets (id, region, room, cabinet, total_u, sort_order, remark, max_power_w, max_weight_kg)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, cabID, region, room, cabinet, totalU, req.SortOrder, strings.TrimSpace(req.Remark), maxPowerW, maxWeightKg); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &model.ProjectCabinet{
		ID:          cabID,
		Region:      region,
		Room:        room,
		Cabinet:     cabinet,
		TotalU:      totalU,
		SortOrder:   req.SortOrder,
		Remark:      strings.TrimSpace(req.Remark),
		MaxPowerW:   maxPowerW,
		MaxWeightKg: maxWeightKg,
		Conflicts:   []string{},
		Devices:     []model.RackDeviceSlot{},
	}, nil
}

// UpdateCabinetDetailed updates cabinet triplet (via CascadeSpaceRelocateTx), U height (with shrink guard), capacities, and remark.
func (s *RackService) UpdateCabinetDetailed(projectID, cabinetID string, req model.UpdateCabinetRequest) ([]string, error) {
	return s.updateCabinetDetailed(projectID, cabinetID, req, false)
}

func (s *RackService) updateCabinetDetailed(projectID, cabinetID string, req model.UpdateCabinetRequest, explicitMetadata bool) ([]string, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var oldRegion, oldRoom, oldCab, oldRemark string
	var oldTotalU, oldSort int
	var oldPower, oldWeight float64
	err = tx.QueryRow(`
		SELECT region, room, cabinet, total_u, sort_order, remark, max_power_w, max_weight_kg
		FROM project_cabinets WHERE id = ?
	`, cabinetID).Scan(&oldRegion, &oldRoom, &oldCab, &oldTotalU, &oldSort, &oldRemark, &oldPower, &oldWeight)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("未找到指定机柜记录")
	}
	if err != nil {
		return nil, err
	}

	targetTotalU := oldTotalU
	if req.TotalU != 0 {
		if err := ValidateRackU(req.TotalU); err != nil {
			return nil, err
		}
		targetTotalU = req.TotalU
	} else if targetTotalU <= 0 {
		targetTotalU, err = GetProjectDefaultRackU(tx)
		if err != nil {
			return nil, err
		}
	}

	oldRegNorm := NormalizeRegion(oldRegion)
	if !req.Force {
		dRows, err := tx.Query(`
			SELECT hostname, u_start, u_height FROM project_devices
			WHERE COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ?
			  AND TRIM(room) = ?
			  AND TRIM(cabinet) = ?
			  AND u_start IS NOT NULL
			ORDER BY u_start DESC
		`, oldRegNorm, strings.TrimSpace(oldRoom), strings.TrimSpace(oldCab))
		if err != nil {
			return nil, err
		}
		var overflows []string
		highestU := 0
		for dRows.Next() {
			var host string
			var us, uh int
			if err := dRows.Scan(&host, &us, &uh); err != nil {
				dRows.Close()
				return nil, err
			}
			if uh < 1 {
				uh = 1
			}
			uEnd := us + uh - 1
			if uEnd > targetTotalU {
				if uEnd > highestU {
					highestU = uEnd
				}
				overflows = append(overflows, fmt.Sprintf("%s(%s)", host, model.FormatURange(&us, uh)))
			}
		}
		if err := dRows.Err(); err != nil {
			dRows.Close()
			return nil, err
		}
		dRows.Close()
		if len(overflows) > 0 {
			return nil, &ErrDeviceUConflict{Message: fmt.Sprintf("缩容保护：机柜 [%s-%s] 当前最高已占至 U%d（超出目标 %dU），涉及设备：%s。请先调整设备 U 位或开启强制缩小",
				oldRoom, oldCab, highestU, targetTotalU, strings.Join(overflows, "、"))}
		}
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	newRegion := oldRegNorm
	if strings.TrimSpace(req.Region) != "" {
		newRegion = NormalizeRegion(req.Region)
	}
	newRoom := strings.TrimSpace(oldRoom)
	if strings.TrimSpace(req.Room) != "" {
		newRoom = strings.TrimSpace(req.Room)
	}
	newCab := strings.TrimSpace(oldCab)
	if strings.TrimSpace(req.Cabinet) != "" {
		newCab = strings.TrimSpace(req.Cabinet)
	}

	var warnings []string
	if newRegion != oldRegNorm || newRoom != strings.TrimSpace(oldRoom) || newCab != strings.TrimSpace(oldCab) {
		var cErr error
		_, warnings, cErr = CascadeSpaceRelocateTx(tx, SpaceRelocateOp{
			Kind:       "cabinet",
			CabinetID:  cabinetID,
			OldRegion:  oldRegNorm,
			OldRoom:    oldRoom,
			OldCabinet: oldCab,
			NewRegion:  newRegion,
			NewRoom:    newRoom,
			NewCabinet: newCab,
		}, now)
		if cErr != nil {
			return nil, cErr
		}
	}

	targetPower := oldPower
	if req.MaxPowerW != nil && *req.MaxPowerW > 0 {
		targetPower = *req.MaxPowerW
	} else if targetPower <= 0 {
		targetPower = 5000
	}
	targetWeight := oldWeight
	if req.MaxWeightKg != nil && *req.MaxWeightKg > 0 {
		targetWeight = *req.MaxWeightKg
	} else if targetWeight <= 0 {
		targetWeight = 800
	}

	targetSort := oldSort
	// Detailed requests use value fields: zero/empty means omitted. The legacy
	// UpdateCabinet API supplies metadata explicitly and can still reset it.
	if req.SortOrder != 0 || explicitMetadata {
		targetSort = req.SortOrder
	}
	targetRemark := oldRemark
	if remark := strings.TrimSpace(req.Remark); remark != "" || explicitMetadata {
		targetRemark = remark
	}
	if _, err := tx.Exec(`
		UPDATE project_cabinets
		SET total_u = ?, sort_order = ?, remark = ?, max_power_w = ?, max_weight_kg = ?
		WHERE id = ?
	`, targetTotalU, targetSort, targetRemark, targetPower, targetWeight, cabinetID); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return warnings, nil
}

// DeleteCabinet removes a cabinet record, optionally evicting placed devices back to the unmounted pool (keeping room/region).
func (s *RackService) DeleteCabinet(projectID, cabinetID string, evictDevices bool) (*model.DeleteCabinetResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var cabReg, cabRoom, cabName string
	err = tx.QueryRow(`SELECT region, room, cabinet FROM project_cabinets WHERE id = ?`, cabinetID).
		Scan(&cabReg, &cabRoom, &cabName)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("未找到指定机柜记录")
	}
	if err != nil {
		return nil, err
	}
	regNorm := NormalizeRegion(cabReg)
	rmTrim := strings.TrimSpace(cabRoom)
	cabTrim := strings.TrimSpace(cabName)

	var devCount int
	if err := tx.QueryRow(`
		SELECT COUNT(*) FROM project_devices
		WHERE COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ?
		  AND TRIM(room) = ?
		  AND TRIM(cabinet) = ?
	`, regNorm, rmTrim, cabTrim).Scan(&devCount); err != nil {
		return nil, err
	}

	if devCount > 0 && !evictDevices {
		return nil, fmt.Errorf("机柜 [%s - %s] 内仍有 %d 台设备，请先移出设备或选择清出设备并删柜", rmTrim, cabTrim, devCount)
	}

	evicted := 0
	now := time.Now().Format("2006-01-02 15:04:05")
	if devCount > 0 {
		res, err := tx.Exec(`
			UPDATE project_devices
			SET cabinet = '', u_start = NULL, rack_slot = 'full', updated_at = ?
			WHERE COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ?
			  AND TRIM(room) = ?
			  AND TRIM(cabinet) = ?
		`, now, regNorm, rmTrim, cabTrim)
		if err != nil {
			return nil, err
		}
		if aff, _ := res.RowsAffected(); aff > 0 {
			evicted = int(aff)
		}
		if _, err := RecalculateAllLinksSpaceTx(tx, now); err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(`DELETE FROM project_cabinets WHERE id = ?`, cabinetID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &model.DeleteCabinetResult{
		Deleted:        true,
		EvictedDevices: evicted,
		CabinetLabel:   fmt.Sprintf("%s / %s", rmTrim, cabTrim),
	}, nil
}

// UpdateCabinetCapacities updates E3 max_power_w and max_weight_kg thresholds on a cabinet.
func (s *RackService) UpdateCabinetCapacities(projectID, cabinetID string, maxPowerW, maxWeightKg float64) error {
	if maxPowerW <= 0 || maxWeightKg <= 0 {
		return fmt.Errorf("机柜最大功耗与最大承重额定值必须大于 0")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	res, err := pdb.Exec(`UPDATE project_cabinets SET max_power_w=?, max_weight_kg=? WHERE id=?`, maxPowerW, maxWeightKg, cabinetID)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return fmt.Errorf("未找到指定机柜记录")
	}
	return nil
}

// BatchUpdateTotalU sets the project default rack U height and batch-updates cabinets in the project.
func (s *RackService) BatchUpdateTotalU(projectID string, totalU int, onlyDefault ...bool) (int64, error) {
	if err := ValidateRackU(totalU); err != nil {
		return 0, err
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

	onlyDef := len(onlyDefault) > 0 && onlyDefault[0]
	oldDef, err := GetProjectDefaultRackU(tx)
	if err != nil {
		return 0, err
	}
	affected, err := BatchUpdateProjectRackUSmartTx(tx, oldDef, totalU, !onlyDef)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return affected, nil
}

func rackKey(region, room, cabinet string) string {
	reg := strings.TrimSpace(region)
	if reg == "" {
		reg = "默认区域"
	}
	return reg + "::" + strings.TrimSpace(room) + "::" + strings.TrimSpace(cabinet)
}
