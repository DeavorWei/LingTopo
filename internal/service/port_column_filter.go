package service

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"lingtopo/internal/filter"
	"lingtopo/internal/model"
)

const (
	portLocExprSQL    = `COALESCE(NULLIF(TRIM(d.room), ''), '-') || ' / ' || COALESCE(NULLIF(TRIM(d.cabinet), ''), '-')`
	portStatusExprSQL = `CASE WHEN i.occupied_link_id IS NOT NULL AND i.occupied_link_id != '' THEN 'used' ELSE 'free' END`
	portRateMbpsSQL   = `CASE
		WHEN TRIM(i.port_rate) GLOB '[0-9]*' AND UPPER(LTRIM(LTRIM(TRIM(i.port_rate), '0123456789.'), ' ')) LIKE 'T%' THEN CAST(TRIM(i.port_rate) AS REAL) * 1000000.0
		WHEN TRIM(i.port_rate) GLOB '[0-9]*' AND UPPER(LTRIM(LTRIM(TRIM(i.port_rate), '0123456789.'), ' ')) LIKE 'G%' THEN CAST(TRIM(i.port_rate) AS REAL) * 1000.0
		WHEN TRIM(i.port_rate) GLOB '[0-9]*' AND UPPER(LTRIM(LTRIM(TRIM(i.port_rate), '0123456789.'), ' ')) LIKE 'M%' THEN CAST(TRIM(i.port_rate) AS REAL)
		WHEN TRIM(i.port_rate) GLOB '[0-9]*' AND UPPER(LTRIM(LTRIM(TRIM(i.port_rate), '0123456789.'), ' ')) LIKE 'K%' THEN CAST(TRIM(i.port_rate) AS REAL) * 0.001
		ELSE NULL
	END`
	portDefaultOrderBySQL = `d.hostname ASC, CASE WHEN i.slot_no = '' THEN 0 ELSE CAST(i.slot_no AS INTEGER) END ASC, i.slot_no ASC, i.port_index ASC, i.port_name ASC, i.id ASC`
	portLinkJoinSQL       = `
		LEFT JOIN project_links l ON i.occupied_link_id = l.id
		LEFT JOIN project_devices src_d ON l.src_device_id = src_d.id
		LEFT JOIN device_interfaces src_i ON l.src_interface_id = src_i.id
		LEFT JOIN project_devices dst_d ON l.dst_device_id = dst_d.id
		LEFT JOIN device_interfaces dst_i ON l.dst_interface_id = dst_i.id`
)

func portColumnExprSQL(column string) (expr string, needsLinkJoin bool, ok bool) {
	switch column {
	case "hostname":
		return `TRIM(COALESCE(d.hostname, ''))`, false, true
	case "loc":
		return `CASE WHEN TRIM(COALESCE(d.room, '')) = '' AND TRIM(COALESCE(d.cabinet, '')) = '' THEN '' ELSE ` + portLocExprSQL + ` END`, false, true
	case "slot_no":
		return `TRIM(COALESCE(i.slot_no, ''))`, false, true
	case "port_name":
		return `TRIM(COALESCE(i.port_name, ''))`, false, true
	case "port_rate":
		return `TRIM(COALESCE(i.port_rate, ''))`, false, true
	case "connector":
		return `TRIM(COALESCE(i.connector, ''))`, false, true
	case "port_role":
		return `TRIM(COALESCE(i.port_role, ''))`, false, true
	case "status":
		return portStatusExprSQL, false, true
	case "peer_summary":
		return `TRIM(` + portPeerSummarySQL + `)`, true, true
	case "link_usage":
		return `TRIM(COALESCE(l.link_usage, ''))`, true, true
	default:
		return "", false, false
	}
}

func projectInterfaceColumnFiltersSQL(colFilters map[string][]string) (string, []any, bool, error) {
	valid, err := filter.ValidateColumnFilters("ports", colFilters)
	if err != nil {
		return "", nil, false, err
	}
	if len(valid) == 0 {
		return "", nil, false, nil
	}

	cols := make([]string, 0, len(valid))
	for col := range valid {
		cols = append(cols, col)
	}
	sort.Strings(cols)

	parts := make([]string, 0, len(cols))
	args := make([]any, 0)
	needsLinkJoin := false

	for _, col := range cols {
		expr, joinNeeded, ok := portColumnExprSQL(col)
		if !ok {
			return "", nil, false, fmt.Errorf("不支持按列 %q 筛选", col)
		}
		if joinNeeded {
			needsLinkJoin = true
		}

		values := valid[col]
		includeEmpty := false
		nonEmpty := make([]string, 0, len(values))
		for _, v := range values {
			if v == filter.EmptyColumnFilterValue {
				includeEmpty = true
				continue
			}
			if col == "status" {
				if v == "已占用" {
					v = "used"
				} else if v == "空闲" {
					v = "free"
				}
			}
			nonEmpty = append(nonEmpty, v)
		}

		orParts := make([]string, 0, 2)
		if len(nonEmpty) > 0 {
			placeholders := strings.Repeat("?,", len(nonEmpty))
			placeholders = placeholders[:len(placeholders)-1]
			orParts = append(orParts, expr+" IN ("+placeholders+")")
			for _, v := range nonEmpty {
				args = append(args, v)
			}
		}
		if includeEmpty {
			orParts = append(orParts, expr+" = ''")
		}
		if len(orParts) > 0 {
			parts = append(parts, "("+strings.Join(orParts, " OR ")+")")
		}
	}
	return strings.Join(parts, " AND "), args, needsLinkJoin, nil
}

func projectInterfaceOrderBySQL(sortBy, sortOrder string) (string, bool, error) {
	col, ord, err := filter.NormalizeTableSort("ports", sortBy, sortOrder)
	if err != nil {
		return "", false, err
	}
	if col == "" {
		return portDefaultOrderBySQL, false, nil
	}
	dir := "ASC"
	if ord == "desc" {
		dir = "DESC"
	}

	switch col {
	case "hostname":
		return fmt.Sprintf("CASE WHEN TRIM(COALESCE(d.hostname, '')) = '' THEN 1 ELSE 0 END ASC, d.hostname %s, %s", dir, portDefaultOrderBySQL), false, nil
	case "loc":
		return fmt.Sprintf("CASE WHEN TRIM(COALESCE(d.room, '')) = '' AND TRIM(COALESCE(d.cabinet, '')) = '' THEN 1 ELSE 0 END ASC, TRIM(COALESCE(d.room, '')) %s, TRIM(COALESCE(d.cabinet, '')) %s, %s", dir, dir, portDefaultOrderBySQL), false, nil
	case "slot_no":
		return fmt.Sprintf("CASE WHEN TRIM(COALESCE(i.slot_no, '')) = '' THEN 1 ELSE 0 END ASC, CAST(i.slot_no AS INTEGER) %s, i.slot_no %s, %s", dir, dir, portDefaultOrderBySQL), false, nil
	case "port_name":
		return fmt.Sprintf("CASE WHEN TRIM(COALESCE(i.port_name, '')) = '' THEN 1 ELSE 0 END ASC, i.port_index %s, i.port_name %s, %s", dir, dir, portDefaultOrderBySQL), false, nil
	case "port_rate":
		return fmt.Sprintf("CASE WHEN TRIM(COALESCE(i.port_rate, '')) = '' THEN 1 ELSE 0 END ASC, CASE WHEN (%s) IS NULL THEN 1 ELSE 0 END ASC, (%s) %s, i.port_rate %s, %s", portRateMbpsSQL, portRateMbpsSQL, dir, dir, portDefaultOrderBySQL), false, nil
	case "connector":
		return fmt.Sprintf("CASE WHEN TRIM(COALESCE(i.connector, '')) = '' THEN 1 ELSE 0 END ASC, i.connector %s, %s", dir, portDefaultOrderBySQL), false, nil
	case "port_role":
		return fmt.Sprintf("CASE WHEN TRIM(COALESCE(i.port_role, '')) = '' THEN 1 ELSE 0 END ASC, i.port_role %s, %s", dir, portDefaultOrderBySQL), false, nil
	case "status":
		return fmt.Sprintf("CASE WHEN i.occupied_link_id IS NOT NULL AND i.occupied_link_id != '' THEN 1 ELSE 0 END %s, %s", dir, portDefaultOrderBySQL), false, nil
	case "peer_summary":
		return fmt.Sprintf("CASE WHEN TRIM(%s) = '' THEN 1 ELSE 0 END ASC, TRIM(%s) %s, %s", portPeerSummarySQL, portPeerSummarySQL, dir, portDefaultOrderBySQL), true, nil
	case "link_usage":
		return fmt.Sprintf("CASE WHEN TRIM(COALESCE(l.link_usage, '')) = '' THEN 1 ELSE 0 END ASC, TRIM(COALESCE(l.link_usage, '')) %s, %s", dir, portDefaultOrderBySQL), true, nil
	default:
		return "", false, fmt.Errorf("不支持按列 %q 排序", col)
	}
}

func formatPortColumnLabel(column, value string) string {
	if value == "" || value == filter.EmptyColumnFilterValue {
		return "(空白)"
	}
	if column == "status" {
		if value == "used" {
			return "已占用"
		}
		if value == "free" {
			return "空闲"
		}
	}
	return value
}

func portRowColumnValue(row model.ProjectInterfaceRow, column string) string {
	switch column {
	case "hostname":
		return strings.TrimSpace(row.Hostname)
	case "loc":
		room := strings.TrimSpace(row.Room)
		if room == "" && strings.TrimSpace(row.Cabinet) == "" {
			return ""
		}
		if room == "" {
			room = "-"
		}
		cab := strings.TrimSpace(row.Cabinet)
		if cab == "" {
			cab = "-"
		}
		return room + " / " + cab
	case "slot_no":
		return strings.TrimSpace(row.SlotNo)
	case "port_name":
		return strings.TrimSpace(row.PortName)
	case "port_rate":
		return strings.TrimSpace(row.PortRate)
	case "connector":
		return strings.TrimSpace(row.Connector)
	case "port_role":
		return strings.TrimSpace(row.PortRole)
	case "status":
		if row.OccupiedLinkID != nil && *row.OccupiedLinkID != "" {
			return "used"
		}
		return "free"
	case "peer_summary":
		return strings.TrimSpace(row.PeerSummary)
	case "link_usage":
		return strings.TrimSpace(row.LinkUsage)
	default:
		return ""
	}
}

func sortPortOptionItems(column string, items []model.ColumnValueOption) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		aEmpty := a.Value == filter.EmptyColumnFilterValue
		bEmpty := b.Value == filter.EmptyColumnFilterValue
		if aEmpty != bEmpty {
			return !aEmpty
		}
		switch column {
		case "port_rate":
			ra, okA := filter.ParsePortRateMbps(a.Value)
			rb, okB := filter.ParsePortRateMbps(b.Value)
			if okA && okB && ra != rb {
				return ra < rb
			}
			if okA != okB {
				return okA
			}
		case "slot_no":
			sa, errA := strconv.Atoi(a.Value)
			sb, errB := strconv.Atoi(b.Value)
			if errA == nil && errB == nil && sa != sb {
				return sa < sb
			}
		case "status":
			if a.Value != b.Value {
				return a.Value == "free"
			}
		}
		return filter.NaturalCompare(a.Label, b.Label) < 0
	})
}

func sortProjectInterfaceRows(rows []model.ProjectInterfaceRow, sortBy, sortOrder string) {
	if sortBy == "" || len(rows) <= 1 {
		return
	}
	desc := strings.EqualFold(sortOrder, "desc")
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		va := portRowColumnValue(a, sortBy)
		vb := portRowColumnValue(b, sortBy)

		var aEmpty, bEmpty bool
		if sortBy == "loc" {
			aEmpty = strings.TrimSpace(a.Room) == "" && strings.TrimSpace(a.Cabinet) == ""
			bEmpty = strings.TrimSpace(b.Room) == "" && strings.TrimSpace(b.Cabinet) == ""
		} else if sortBy != "status" {
			aEmpty = va == ""
			bEmpty = vb == ""
		}
		if aEmpty && bEmpty {
			return false
		}
		if aEmpty {
			return false
		}
		if bEmpty {
			return true
		}

		cmp := 0
		switch sortBy {
		case "slot_no":
			na, errA := strconv.Atoi(va)
			nb, errB := strconv.Atoi(vb)
			if errA == nil && errB == nil && na != nb {
				if na < nb {
					cmp = -1
				} else {
					cmp = 1
				}
			} else {
				cmp = filter.NaturalCompare(va, vb)
			}
		case "port_name":
			if a.PortIndex != b.PortIndex {
				if a.PortIndex < b.PortIndex {
					cmp = -1
				} else {
					cmp = 1
				}
			} else {
				cmp = filter.NaturalCompare(va, vb)
			}
		case "port_rate":
			ra, okA := filter.ParsePortRateMbps(va)
			rb, okB := filter.ParsePortRateMbps(vb)
			if okA && okB && ra != rb {
				if ra < rb {
					cmp = -1
				} else {
					cmp = 1
				}
			} else if okA != okB {
				if okA {
					cmp = -1
				} else {
					cmp = 1
				}
			} else {
				cmp = filter.NaturalCompare(va, vb)
			}
		case "status":
			sa, sb := 0, 0
			if va == "used" {
				sa = 1
			}
			if vb == "used" {
				sb = 1
			}
			if sa < sb {
				cmp = -1
			} else if sa > sb {
				cmp = 1
			}
		default:
			cmp = filter.NaturalCompare(va, vb)
		}
		if cmp == 0 {
			return false
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}

// ListProjectInterfaceColumnValuesContext returns distinct values and counts for one port matrix column
// across all matched ports (excluding the target column's own active filter for Excel cross-filtering).
func (s *DeviceService) ListProjectInterfaceColumnValuesContext(
	ctx context.Context,
	projectID string,
	flt model.ProjectInterfacesFilter,
	column string,
	search string,
	limit int,
) (*model.ProjectInterfaceColumnValues, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	col := strings.TrimSpace(column)
	if !filter.IsAllowedTableColumn("ports", col) {
		return nil, fmt.Errorf("不支持查询列 %q 的筛选候选项", col)
	}
	if limit <= 0 || limit > 1000 {
		limit = 500
	}

	matcher, err := filter.CompileKeyword(filter.KeywordMode(flt.KeywordMode), flt.Keyword)
	if err != nil {
		return nil, err
	}
	field, err := filter.NormalizeKeywordField("ports", flt.KeywordField)
	if err != nil {
		return nil, err
	}
	flt.KeywordField = string(field)

	// Exclude the target column from active column filters so users can switch/add values in the same column.
	if len(flt.ColFilters) > 0 {
		scoped := make(map[string][]string, len(flt.ColFilters))
		for k, v := range flt.ColFilters {
			if strings.TrimSpace(k) == col {
				continue
			}
			scoped[k] = v
		}
		flt.ColFilters = scoped
	}
	if _, err := filter.ValidateColumnFilters("ports", flt.ColFilters); err != nil {
		return nil, err
	}

	searchLower := strings.ToLower(strings.TrimSpace(search))

	if flt.KeywordMode == string(filter.KeywordModeRegex) {
		counts := make(map[string]int)
		_, err := s.iterateProjectInterfacesRegex(ctx, projectID, flt, matcher, func(row model.ProjectInterfaceRow) error {
			val := portRowColumnValue(row, col)
			if val == "" {
				val = filter.EmptyColumnFilterValue
			}
			counts[val]++
			return nil
		})
		if err != nil {
			return nil, err
		}
		items := make([]model.ColumnValueOption, 0, len(counts))
		for val, cnt := range counts {
			label := formatPortColumnLabel(col, val)
			if searchLower != "" && !strings.Contains(strings.ToLower(label), searchLower) {
				continue
			}
			items = append(items, model.ColumnValueOption{Value: val, Label: label, Count: cnt})
		}
		sortPortOptionItems(col, items)
		totalDistinct := len(items)
		truncated := false
		if len(items) > limit {
			items = items[:limit]
			truncated = true
		}
		return &model.ProjectInterfaceColumnValues{
			Column:        col,
			Items:         items,
			TotalDistinct: totalDistinct,
			Truncated:     truncated,
		}, nil
	}

	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	whereSQL, args, err := projectInterfaceStructuredWhere(flt)
	if err != nil {
		return nil, err
	}
	colWhereSQL, colArgs, colJoin, err := projectInterfaceColumnFiltersSQL(flt.ColFilters)
	if err != nil {
		return nil, err
	}
	if colWhereSQL != "" {
		whereSQL += " AND " + colWhereSQL
		args = append(args, colArgs...)
	}
	keywordSQL, keywordArgs, err := projectInterfaceKeywordSQL(flt)
	if err != nil {
		return nil, err
	}
	targetExpr, targetJoin, _ := portColumnExprSQL(col)
	fromSQL := `FROM device_interfaces i JOIN project_devices d ON i.device_id = d.id`
	if colJoin || targetJoin || keywordSQL != "" {
		fromSQL += portLinkJoinSQL
	}
	if keywordSQL != "" {
		whereSQL += " AND " + keywordSQL
		args = append(args, keywordArgs...)
	}

	groupQuery := fmt.Sprintf(`SELECT %s AS col_val, COUNT(*) %s WHERE %s GROUP BY col_val`, targetExpr, fromSQL, whereSQL)
	rows, err := pdb.QueryContext(ctx, groupQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]model.ColumnValueOption, 0)
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var rawVal string
		var cnt int
		if err := rows.Scan(&rawVal, &cnt); err != nil {
			return nil, err
		}
		val := strings.TrimSpace(rawVal)
		if val == "" {
			val = filter.EmptyColumnFilterValue
		}
		label := formatPortColumnLabel(col, val)
		if searchLower != "" && !strings.Contains(strings.ToLower(label), searchLower) {
			continue
		}
		items = append(items, model.ColumnValueOption{Value: val, Label: label, Count: cnt})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortPortOptionItems(col, items)
	totalDistinct := len(items)
	truncated := false
	if len(items) > limit {
		items = items[:limit]
		truncated = true
	}
	return &model.ProjectInterfaceColumnValues{
		Column:        col,
		Items:         items,
		TotalDistinct: totalDistinct,
		Truncated:     truncated,
	}, nil
}
