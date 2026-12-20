package service

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"lingtopo/internal/filter"
	"lingtopo/internal/model"
)

// PortKeywordFields uses raw endpoint columns, never the formatted peer summary.
func PortKeywordFields(row model.ProjectInterfaceRow, srcHostname, dstHostname, srcPort, dstPort string) []string {
	return []string{row.Hostname, row.DeviceModel, row.Room, row.PortName, row.PortRate, row.Connector, srcHostname, dstHostname, srcPort, dstPort}
}

// projectInterfaceStructuredWhere applies all existing filters except the keyword.
func projectInterfaceStructuredWhere(flt model.ProjectInterfacesFilter) (string, []any, error) {
	parts := []string{"1=1"}
	args := []any{}
	tags, tagArgs, err := projectInterfaceTagsSQL(flt)
	if err != nil {
		return "", nil, err
	}
	if tags != "" {
		parts = append(parts, tags)
		args = append(args, tagArgs...)
	}
	for _, condition := range []struct{ column, value string }{
		{"i.device_id", flt.DeviceID}, {"TRIM(COALESCE(d.room, ''))", flt.Room}, {"d.role", flt.Role},
		{"i.port_rate", flt.PortRate}, {"i.connector", flt.Connector}, {"i.port_role", flt.PortRole},
	} {
		if value := strings.TrimSpace(condition.value); value != "" {
			parts = append(parts, condition.column+" = ?")
			args = append(args, value)
		}
	}
	switch strings.TrimSpace(flt.Occupied) {
	case "free":
		parts = append(parts, "(i.occupied_link_id IS NULL OR i.occupied_link_id = '')")
	case "used":
		parts = append(parts, "(i.occupied_link_id IS NOT NULL AND i.occupied_link_id != '')")
	}
	return strings.Join(parts, " AND "), args, nil
}

// iterateProjectInterfacesRegex scans the SQL candidates once in stable order.
// Both pagination and export consume this iterator; neither re-queries matched pages.
func (s *DeviceService) iterateProjectInterfacesRegex(ctx context.Context, projectID string, flt model.ProjectInterfacesFilter, matcher *filter.Matcher, visit func(model.ProjectInterfaceRow) error) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	field, err := filter.NormalizeKeywordField("ports", flt.KeywordField)
	if err != nil {
		return 0, err
	}
	where, args, err := projectInterfaceStructuredWhere(flt)
	if err != nil {
		return 0, err
	}
	colWhere, colArgs, _, err := projectInterfaceColumnFiltersSQL(flt.ColFilters)
	if err != nil {
		return 0, err
	}
	if colWhere != "" {
		where += " AND " + colWhere
		args = append(args, colArgs...)
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return 0, err
	}
	query := `SELECT i.id,i.device_id,d.hostname,d.model,d.role,
 COALESCE(d.region,''),COALESCE(d.room,''),COALESCE(d.cabinet,''),
 i.slot_no,i.interface_spec_code,i.port_name,i.port_index,i.connector,i.port_rate,i.supported_rates_json,i.port_role,i.occupied_link_id,
 COALESCE(src_d.hostname,''),COALESCE(dst_d.hostname,''),COALESCE(src_i.port_name,''),COALESCE(dst_i.port_name,''),
 COALESCE(l.src_interface_id,''),COALESCE(l.dst_interface_id,''),COALESCE(src_d.id,''),COALESCE(dst_d.id,''),
 COALESCE(src_i.device_id,''),COALESCE(dst_i.device_id,''),COALESCE(l.link_usage,''),COALESCE(l.fiber_type,''),l.cable_length
 FROM device_interfaces i JOIN project_devices d ON i.device_id=d.id
 LEFT JOIN project_links l ON i.occupied_link_id=l.id
 LEFT JOIN project_devices src_d ON l.src_device_id=src_d.id
 LEFT JOIN project_devices dst_d ON l.dst_device_id=dst_d.id
 LEFT JOIN device_interfaces src_i ON l.src_interface_id=src_i.id
 LEFT JOIN device_interfaces dst_i ON l.dst_interface_id=dst_i.id
 WHERE ` + where + ` ORDER BY d.hostname ASC, CASE WHEN i.slot_no = '' THEN 0 ELSE CAST(i.slot_no AS INTEGER) END ASC,
 i.slot_no ASC,i.port_index ASC,i.port_name ASC,i.id ASC`
	rows, err := pdb.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	scanned := 0
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return scanned, err
		}
		scanned++
		var row model.ProjectInterfaceRow
		var ratesJSON string
		var src, dst portKeywordEndpoint
		var occ sql.NullString
		var length sql.NullFloat64
		if err := rows.Scan(&row.ID, &row.DeviceID, &row.Hostname, &row.DeviceModel, &row.DeviceRole, &row.Region, &row.Room, &row.Cabinet,
			&row.SlotNo, &row.InterfaceSpecCode, &row.PortName, &row.PortIndex, &row.Connector, &row.PortRate, &ratesJSON, &row.PortRole, &occ,
			&src.hostname, &dst.hostname, &src.portName, &dst.portName, &src.interfaceID, &dst.interfaceID, &src.deviceID, &dst.deviceID,
			&src.interfaceDeviceID, &dst.interfaceDeviceID, &row.LinkUsage, &row.FiberType, &length); err != nil {
			return scanned, err
		}
		peer := portKeywordPeer(row, src, dst)
		if !matcher.MatchFields(portKeywordFields(row, src, dst, peer, field)...) {
			continue
		}
		row.SupportedRates, err = model.DecodeSupportedRatesJSON(ratesJSON)
		if err != nil {
			return scanned, fmt.Errorf("设备 [%s] 接口 [%s] supported_rates_json 损坏: %w", row.DeviceID, row.PortName, err)
		}
		if err := model.ValidateStoredPortRates(row.PortRate, row.SupportedRates); err != nil {
			return scanned, fmt.Errorf("设备 [%s] 接口 [%s] 速率能力无效: %w", row.DeviceID, row.PortName, err)
		}
		if occ.Valid && occ.String != "" {
			v := occ.String
			row.OccupiedLinkID = &v
		}
		if length.Valid {
			v := length.Float64
			row.CableLength = &v
		}
		if peer.interfaceID != "" {
			row.PeerDeviceID = peer.deviceID
			row.PeerSummary = peer.hostname + " (" + peer.portName + ")"
		}
		if err := visit(row); err != nil {
			return scanned, err
		}
	}
	if err := rows.Err(); err != nil {
		return scanned, err
	}
	return scanned, ctx.Err()
}

func (s *DeviceService) listProjectInterfacesRegex(ctx context.Context, projectID string, flt model.ProjectInterfacesFilter, matcher *filter.Matcher) (*model.ProjectInterfacesPage, error) {
	page, size := flt.Page, flt.PageSize
	if page < 1 {
		page = 1
	}
	if size <= 0 {
		size = 50
	}
	if size > 200 {
		size = 200
	}
	result := &model.ProjectInterfacesPage{Items: make([]model.ProjectInterfaceRow, 0, size), Page: page, PageSize: size, AvailableRates: []string{}, AvailableConnectors: []string{}}
	// Guard arbitrary client page numbers from integer overflow.
	maxOffset := int64(^uint64(0) >> 1)
	offset := maxOffset
	if int64(page-1) <= maxOffset/int64(size) {
		offset = int64(page-1) * int64(size)
	}
	if flt.SortBy == "" {
		_, err := s.iterateProjectInterfacesRegex(ctx, projectID, flt, matcher, func(row model.ProjectInterfaceRow) error {
			if row.OccupiedLinkID == nil {
				result.FreeCount++
			}
			if int64(result.Total) >= offset && len(result.Items) < size {
				result.Items = append(result.Items, row)
			}
			result.Total++
			return nil
		})
		if err != nil {
			return nil, err
		}
	} else {
		matched := make([]model.ProjectInterfaceRow, 0, size)
		_, err := s.iterateProjectInterfacesRegex(ctx, projectID, flt, matcher, func(row model.ProjectInterfaceRow) error {
			if row.OccupiedLinkID == nil {
				result.FreeCount++
			}
			matched = append(matched, row)
			return nil
		})
		if err != nil {
			return nil, err
		}
		sortProjectInterfaceRows(matched, flt.SortBy, flt.SortOrder)
		result.Total = len(matched)
		if offset < int64(len(matched)) {
			start := int(offset)
			end := start + size
			if end > len(matched) {
				end = len(matched)
			}
			result.Items = append(result.Items, matched[start:end]...)
		}
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	for _, facet := range []struct {
		column string
		target *[]string
	}{{"port_rate", &result.AvailableRates}, {"connector", &result.AvailableConnectors}} {
		rows, err := pdb.QueryContext(ctx, "SELECT DISTINCT "+facet.column+" FROM device_interfaces WHERE "+facet.column+" != '' ORDER BY "+facet.column+" ASC")
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var value string
			if err := rows.Scan(&value); err != nil {
				rows.Close()
				return nil, err
			}
			if strings.TrimSpace(value) != "" {
				*facet.target = append(*facet.target, value)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return result, ctx.Err()
}
