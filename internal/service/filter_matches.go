package service

import (
	"context"
	"database/sql"
	"fmt"

	"lingtopo/internal/filter"
	"lingtopo/internal/model"
)

// contextQueryer adapts the existing enrichment helpers without losing request cancellation.
type contextQueryer struct {
	ctx context.Context
	db  *sql.DB
}

func (q contextQueryer) Query(query string, args ...any) (*sql.Rows, error) {
	return q.db.QueryContext(q.ctx, query, args...)
}
func (q contextQueryer) QueryRow(query string, args ...any) *sql.Row {
	return q.db.QueryRowContext(q.ctx, query, args...)
}

// DeviceKeywordFields contains individual raw fields, never display labels.
func DeviceKeywordFields(d model.ProjectDevice) []string {
	return append([]string{d.Hostname, d.Model, d.MgmtIP, d.SerialNo, d.Region, d.Room, d.Cabinet, d.Role, d.Tier}, d.Tags...)
}
func LinkKeywordFields(l model.ProjectLink) []string {
	return []string{l.SrcHostname, l.DstHostname, l.SrcPortName, l.DstPortName, l.SrcRoom, l.DstRoom, l.SrcOpticType, l.DstOpticType, l.LinkUsage, l.LinkGroup}
}
func OOBKeywordFields(d model.ProjectDevice) []string { return []string{d.Hostname, d.MgmtIP, d.Room} }

// ListProjectFilterMatches returns sorted IDs; the OOB base candidate set is all devices.
// Structured UI filters are deliberately left to the caller's existing table logic.
func (s *DeviceService) ListProjectFilterMatches(ctx context.Context, projectID, scope, keyword string, mode filter.KeywordMode) ([]string, error) {
	return s.ListProjectFilterMatchesWithField(ctx, projectID, scope, keyword, mode, "")
}

// ListProjectFilterMatchesWithField limits both text and regex to a validated raw field.
func (s *DeviceService) ListProjectFilterMatchesWithField(ctx context.Context, projectID, scope, keyword string, mode filter.KeywordMode, keywordField string) ([]string, error) {
	matcher, err := filter.CompileKeyword(mode, keyword)
	if err != nil {
		return nil, err
	}
	if scope != "devices" && scope != "links" && scope != "oob" {
		return nil, &filter.ValidationError{Kind: "invalid_scope", Field: "scope", Err: fmt.Errorf("scope 仅支持 devices、links 或 oob")}
	}
	field, err := filter.NormalizeKeywordField(scope, keywordField)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0)
	if scope == "devices" || scope == "oob" {
		rows, err := pdb.QueryContext(ctx, "SELECT id,hostname,model,mgmt_ip,serial_no,region,room,cabinet,role,tier,tags_json FROM project_devices ORDER BY id")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			var d model.ProjectDevice
			var tagsJSON string
			if err := rows.Scan(&d.ID, &d.Hostname, &d.Model, &d.MgmtIP, &d.SerialNo, &d.Region, &d.Room, &d.Cabinet, &d.Role, &d.Tier, &tagsJSON); err != nil {
				return nil, err
			}
			fields := oobKeywordFields(d, field)
			if scope == "devices" {
				d.Tags, err = model.DecodeDeviceTagsJSON(tagsJSON)
				if err != nil {
					return nil, fmt.Errorf("device %s tags_json: %w", d.ID, err)
				}
				fields = deviceKeywordFields(d, field)
			}
			if matcher.MatchFields(fields...) {
				ids = append(ids, d.ID)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		rows, err := pdb.QueryContext(ctx, "SELECT l.id,sd.hostname,si.port_name,sd.room,l.src_optic_type,dd.hostname,di.port_name,dd.room,l.dst_optic_type,l.link_usage,l.link_group FROM project_links l JOIN project_devices sd ON sd.id=l.src_device_id JOIN device_interfaces si ON si.id=l.src_interface_id JOIN project_devices dd ON dd.id=l.dst_device_id JOIN device_interfaces di ON di.id=l.dst_interface_id ORDER BY l.id")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			var l model.ProjectLink
			if err := rows.Scan(&l.ID, &l.SrcHostname, &l.SrcPortName, &l.SrcRoom, &l.SrcOpticType, &l.DstHostname, &l.DstPortName, &l.DstRoom, &l.DstOpticType, &l.LinkUsage, &l.LinkGroup); err != nil {
				return nil, err
			}
			if matcher.MatchFields(linkKeywordFields(l, field)...) {
				ids = append(ids, l.ID)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return ids, ctx.Err()
}
