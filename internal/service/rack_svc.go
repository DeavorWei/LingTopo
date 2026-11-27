package service

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

// RackService handles structured U-position validation, conflict detection, and rack elevation views.
type RackService struct {
	projMgr *database.ProjectDBManager
}

func NewRackService(projMgr *database.ProjectDBManager) *RackService {
	return &RackService{projMgr: projMgr}
}

// EnsureCabinetAndValidateUTx ensures (region, room, cabinet) is registered in project_cabinets
// and validates that [uStart, uStart+uHeight-1] fits within total_u and does not overlap other devices.
func EnsureCabinetAndValidateUTx(
	tx *sql.Tx,
	excludeDeviceID string,
	region, room, cabinet string,
	uStart *int,
	uHeight int,
) (hasConflict bool, conflictDetail string, err error) {
	if uHeight < 1 {
		uHeight = 1
	}
	room = strings.TrimSpace(room)
	cabinet = strings.TrimSpace(cabinet)
	region = strings.TrimSpace(region)
	if region == "" {
		region = "默认区域"
	}

	if room == "" || cabinet == "" {
		if uStart != nil && *uStart > 0 {
			return true, "填写起始 U 位前请先填写所属机房和机柜编号", nil
		}
		return false, "", nil
	}

	// Ensure cabinet row exists with default 42U
	var cabID string
	var totalU int
	qErr := tx.QueryRow(`
		SELECT id, total_u FROM project_cabinets WHERE region = ? AND room = ? AND cabinet = ?
	`, region, room, cabinet).Scan(&cabID, &totalU)
	if qErr == sql.ErrNoRows {
		cabID = "cab_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		totalU = 42
		if _, insErr := tx.Exec(`
			INSERT INTO project_cabinets (id, region, room, cabinet, total_u, sort_order, remark)
			VALUES (?, ?, ?, ?, 42, 0, '')
		`, cabID, region, room, cabinet); insErr != nil {
			return false, "", insErr
		}
	} else if qErr != nil {
		return false, "", qErr
	}

	if uStart == nil {
		return false, "", nil
	}
	startA := *uStart
	endA := startA + uHeight - 1
	if startA < 1 || endA > totalU {
		return true, fmt.Sprintf("U位越界：机柜 [%s-%s] 总高度为 %dU，无法在 U%d 放置 %dU 设备（占用 U%d-U%d）",
			room, cabinet, totalU, startA, uHeight, startA, endA), nil
	}

	rows, err := tx.Query(`
		SELECT hostname, u_start, u_height FROM project_devices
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
		var otherHost string
		var otherStart, otherHeight int
		if err := rows.Scan(&otherHost, &otherStart, &otherHeight); err != nil {
			return false, "", err
		}
		if otherHeight < 1 {
			otherHeight = 1
		}
		otherEnd := otherStart + otherHeight - 1
		if startA <= otherEnd && otherStart <= endA {
			overlaps = append(overlaps, fmt.Sprintf("%s (%s)", otherHost, model.FormatURange(&otherStart, otherHeight)))
		}
	}
	if len(overlaps) > 0 {
		return true, fmt.Sprintf("同机柜 U 位重叠冲突：%s 与同机柜 [%s-%s] 设备 %s 重叠",
			model.FormatURange(uStart, uHeight), room, cabinet, strings.Join(overlaps, "、")), nil
	}

	return false, "", nil
}

// ComputeDeviceUConflicts computes live U-slot conflicts for all devices in a project DB.
func ComputeDeviceUConflicts(pdb *sql.DB) (map[string]string, error) {
	cabTotals := make(map[string]int)
	cRows, err := pdb.Query(`SELECT region, room, cabinet, total_u FROM project_cabinets`)
	if err == nil {
		for cRows.Next() {
			var reg, rm, cab string
			var tu int
			if cRows.Scan(&reg, &rm, &cab, &tu) == nil {
				cabTotals[rackKey(reg, rm, cab)] = tu
			}
		}
		cRows.Close()
	}

	type devSlot struct {
		id      string
		host    string
		reg     string
		room    string
		cab     string
		uStart  int
		uHeight int
		uEnd    int
	}
	rows, err := pdb.Query(`
		SELECT id, hostname, region, room, cabinet, u_start, u_height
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
		if err := rows.Scan(&d.id, &d.host, &d.reg, &d.room, &d.cab, &d.uStart, &d.uHeight); err != nil {
			return nil, err
		}
		if d.uHeight < 1 {
			d.uHeight = 1
		}
		d.uEnd = d.uStart + d.uHeight - 1
		k := rackKey(d.reg, d.room, d.cab)
		byRack[k] = append(byRack[k], d)
	}

	conflicts := make(map[string]string)
	for k, devs := range byRack {
		totalU := cabTotals[k]
		if totalU <= 0 {
			totalU = 42
		}
		for i, a := range devs {
			var reasons []string
			if a.uStart < 1 || a.uEnd > totalU {
				reasons = append(reasons, fmt.Sprintf("超出机柜容量(%dU)", totalU))
			}
			for j, b := range devs {
				if i == j {
					continue
				}
				if a.uStart <= b.uEnd && b.uStart <= a.uEnd {
					uStartCopy := b.uStart
					reasons = append(reasons, fmt.Sprintf("与 %s(%s) 重叠", b.host, model.FormatURange(&uStartCopy, b.uHeight)))
				}
			}
			if len(reasons) > 0 {
				conflicts[a.id] = strings.Join(reasons, "；")
			}
		}
	}
	return conflicts, nil
}

// ListRacks returns all cabinets in a project with full 42U->1U device placement and conflict info.
func (s *RackService) ListRacks(projectID string) ([]model.ProjectCabinet, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	// Ensure any (region, room, cabinet) referenced by project_devices is materialized in project_cabinets
	_, _ = pdb.Exec(`
		INSERT OR IGNORE INTO project_cabinets (id, region, room, cabinet, total_u, sort_order, remark)
		SELECT 'cab_' || lower(hex(randomblob(6))),
		       COALESCE(NULLIF(TRIM(region), ''), '默认区域'),
		       TRIM(room),
		       TRIM(cabinet),
		       42, 0, ''
		FROM project_devices
		WHERE TRIM(room) != '' AND TRIM(cabinet) != ''
		GROUP BY COALESCE(NULLIF(TRIM(region), ''), '默认区域'), TRIM(room), TRIM(cabinet)
	`)

	conflictMap, err := ComputeDeviceUConflicts(pdb)
	if err != nil {
		return nil, err
	}

	cRows, err := pdb.Query(`
		SELECT id, region, room, cabinet, total_u, sort_order, remark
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
		if err := cRows.Scan(&c.ID, &c.Region, &c.Room, &c.Cabinet, &c.TotalU, &c.SortOrder, &c.Remark); err != nil {
			return nil, err
		}
		if c.TotalU <= 0 {
			c.TotalU = 42
		}
		c.Devices = []model.RackDeviceSlot{}
		c.Conflicts = []string{}
		cabIdx[rackKey(c.Region, c.Room, c.Cabinet)] = len(cabinets)
		cabinets = append(cabinets, c)
	}

	dRows, err := pdb.Query(`
		SELECT id, hostname, model, category, form_factor, role, region, room, cabinet, u_start, u_height, mgmt_ip
		FROM project_devices
		WHERE TRIM(room) != '' AND TRIM(cabinet) != '' AND u_start IS NOT NULL
		ORDER BY u_start DESC, hostname ASC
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
			&slot.Role, &reg, &rm, &cab, &slot.UStart, &slot.UHeight, &slot.MgmtIP,
		); err != nil {
			return nil, err
		}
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
		}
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
			return cabinets[i].Devices[a].UStart > cabinets[i].Devices[b].UStart
		})
	}

	return cabinets, nil
}

// UpdateCabinet modifies cabinet total_u (4~60), sort_order, or remark.
func (s *RackService) UpdateCabinet(projectID, cabinetID string, totalU, sortOrder int, remark string) error {
	if totalU < 4 || totalU > 60 {
		return fmt.Errorf("机柜总 U 高须在 4U ~ 60U 之间")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	res, err := pdb.Exec(`UPDATE project_cabinets SET total_u=?, sort_order=?, remark=? WHERE id=?`,
		totalU, sortOrder, remark, cabinetID)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return fmt.Errorf("未找到指定机柜记录")
	}
	return nil
}

func rackKey(region, room, cabinet string) string {
	reg := strings.TrimSpace(region)
	if reg == "" {
		reg = "默认区域"
	}
	return reg + "::" + strings.TrimSpace(room) + "::" + strings.TrimSpace(cabinet)
}
