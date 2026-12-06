package service

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"lingtopo/internal/filter"
	"lingtopo/internal/model"
)

func keywordFieldExec(t *testing.T, e *ioTagsFixture, query string, args ...any) {
	t.Helper()
	if _, err := e.db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func keywordFieldPattern(mode, value string) string {
	if mode == "regex" {
		return "^" + regexp.QuoteMeta(value) + "$"
	}
	return strings.ToLower(value)
}

func keywordFieldExportKeys(t *testing.T, e *ioTagsFixture, scope string, flt TableExportFilter) []string {
	t.Helper()
	keys := []string{}
	for _, row := range regexExportRows(t, e, scope, flt) {
		switch scope {
		case "links":
			keys = append(keys, row["源设备名称"]+"/"+row["目的设备名称"])
		case "ports":
			keys = append(keys, row["设备名称"]+"/"+row["端口名称"])
		default:
			keys = append(keys, row["设备名称"])
		}
	}
	return keys
}

func TestKeywordFieldLocalScopesIsolationAndExports(t *testing.T) {
	e := newIOTagsFixture(t)
	a := e.device(t, "ATCB111-RackB-LCD-Drawer", []string{"业务", "网络", "TagSentinel"}, "SrcRoomSentinel", "10.23.45.67")
	b := e.device(t, "DstHostSentinel", nil, "DstRoomSentinel", "")
	c := e.device(t, "other-source", nil, "other-room", "")
	d := e.device(t, "other-target", nil, "other-room", "")
	ai, _ := e.devices.ListDeviceInterfaces(e.project.ID, a.ID)
	bi, _ := e.devices.ListDeviceInterfaces(e.project.ID, b.ID)
	ci, _ := e.devices.ListDeviceInterfaces(e.project.ID, c.ID)
	di, _ := e.devices.ListDeviceInterfaces(e.project.ID, d.ID)
	links, err := e.links.CreateLinks(e.project.ID, []CreateLinkInput{
		{SrcDeviceID: a.ID, SrcInterfaceID: ai[0].ID, DstDeviceID: b.ID, DstInterfaceID: bi[0].ID, LinkUsage: "mgmt", ForceOverride: true},
		{SrcDeviceID: c.ID, SrcInterfaceID: ci[0].ID, DstDeviceID: d.ID, DstInterfaceID: di[0].ID, LinkUsage: "normal", ForceOverride: true},
	})
	if err != nil || len(links) != 2 {
		t.Fatalf("links=%v err=%v", links, err)
	}
	keywordFieldExec(t, e, "UPDATE project_devices SET model=?,serial_no=?,region=?,cabinet=?,role=?,tier=? WHERE id=?", "ModelSentinel", "SerialSentinel", "RegionSentinel", "Rack B", "RoleSentinel", "TierSentinel", a.ID)
	keywordFieldExec(t, e, "UPDATE device_interfaces SET port_name=? WHERE id=?", "SrcPortSentinel", ai[0].ID)
	keywordFieldExec(t, e, "UPDATE device_interfaces SET port_name=? WHERE id=?", "DstPortSentinel", bi[0].ID)
	keywordFieldExec(t, e, "UPDATE project_links SET src_optic_type=?,dst_optic_type=?,link_group=? WHERE id=?", "SrcOpticSentinel", "DstOpticSentinel", "GroupSentinel", links[0].ID)
	cases := []struct {
		scope, id, exportKey string
		fields               []struct{ field, value string }
	}{
		{"devices", a.ID, a.Hostname, []struct{ field, value string }{
			{"hostname", a.Hostname}, {"mgmt_ip", "10.23.45.67"}, {"model", "ModelSentinel"}, {"serial_no", "SerialSentinel"},
			{"region", "RegionSentinel"}, {"room", "SrcRoomSentinel"}, {"cabinet", "Rack B"}, {"role", "RoleSentinel"}, {"tier", "TierSentinel"}, {"tags", "TagSentinel"},
		}},
		{"links", links[0].ID, a.Hostname + "/" + b.Hostname, []struct{ field, value string }{
			{"src_hostname", a.Hostname}, {"dst_hostname", b.Hostname}, {"src_port_name", "SrcPortSentinel"}, {"dst_port_name", "DstPortSentinel"},
			{"src_room", "SrcRoomSentinel"}, {"dst_room", "DstRoomSentinel"}, {"src_optic_type", "SrcOpticSentinel"}, {"dst_optic_type", "DstOpticSentinel"}, {"link_usage", "mgmt"}, {"link_group", "GroupSentinel"},
		}},
		{"oob", a.ID, a.Hostname, []struct{ field, value string }{{"hostname", a.Hostname}, {"mgmt_ip", "10.23.45.67"}, {"room", "SrcRoomSentinel"}}},
	}
	for _, tc := range cases {
		for _, selected := range tc.fields {
			for _, mode := range []string{"text", "regex"} {
				t.Run(tc.scope+"/"+selected.field+"/"+mode, func(t *testing.T) {
					for _, candidate := range tc.fields {
						ids, err := e.devices.ListProjectFilterMatchesWithField(context.Background(), e.project.ID, tc.scope, keywordFieldPattern(mode, candidate.value), filter.KeywordMode(mode), selected.field)
						if err != nil {
							t.Fatal(err)
						}
						want := []string{}
						if selected.field == candidate.field {
							want = []string{tc.id}
						}
						regexAssertSet(t, ids, want)
					}
					flt := TableExportFilter{KeywordMode: mode, Keyword: keywordFieldPattern(mode, selected.value), KeywordField: selected.field, Tags: []string{"TagSentinel"}, LinkTagScope: "either"}
					regexAssertSet(t, keywordFieldExportKeys(t, e, tc.scope, flt), []string{tc.exportKey})
					flt.Keyword = keywordFieldPattern(mode, "absent-value")
					regexAssertSet(t, keywordFieldExportKeys(t, e, tc.scope, flt), []string{})
				})
			}
		}
	}
	// The reported B$ case distinguishes the cabinet from the hostname.
	for _, tc := range []struct {
		field string
		want  []string
	}{
		{"", []string{a.ID}}, {"all", []string{a.ID}}, {"hostname", []string{}}, {"cabinet", []string{a.ID}},
	} {
		ids, err := e.devices.ListProjectFilterMatchesWithField(context.Background(), e.project.ID, "devices", "B$", filter.KeywordModeRegex, tc.field)
		if err != nil {
			t.Fatal(err)
		}
		regexAssertSet(t, ids, tc.want)
		rows := keywordFieldExportKeys(t, e, "devices", TableExportFilter{KeywordMode: "regex", Keyword: "B$", KeywordField: tc.field})
		want := []string{}
		if len(tc.want) > 0 {
			want = []string{a.Hostname}
		}
		regexAssertSet(t, rows, want)
	}
	for _, scope := range []string{"devices", "links", "oob"} {
		for _, mode := range []filter.KeywordMode{filter.KeywordModeText, filter.KeywordModeRegex} {
			legacy, err := e.devices.ListProjectFilterMatches(context.Background(), e.project.ID, scope, "Sentinel", mode)
			if err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"", "all"} {
				ids, err := e.devices.ListProjectFilterMatchesWithField(context.Background(), e.project.ID, scope, "Sentinel", mode, field)
				if err != nil {
					t.Fatal(err)
				}
				regexAssertSet(t, ids, append([]string{}, legacy...))
			}
		}
	}
	// Tags remain independent values, and no other scope starts searching them.
	for _, mode := range []string{"text", "regex"} {
		for _, value := range []string{"业务网络", "业务 网络"} {
			ids, err := e.devices.ListProjectFilterMatchesWithField(context.Background(), e.project.ID, "devices", keywordFieldPattern(mode, value), filter.KeywordMode(mode), "tags")
			if err != nil {
				t.Fatal(err)
			}
			regexAssertSet(t, ids, []string{})
			regexAssertSet(t, keywordFieldExportKeys(t, e, "devices", TableExportFilter{KeywordMode: mode, Keyword: keywordFieldPattern(mode, value), KeywordField: "tags"}), []string{})
		}
		for _, value := range []string{"业务", "网络"} {
			ids, err := e.devices.ListProjectFilterMatchesWithField(context.Background(), e.project.ID, "devices", keywordFieldPattern(mode, value), filter.KeywordMode(mode), "tags")
			if err != nil {
				t.Fatal(err)
			}
			regexAssertSet(t, ids, []string{a.ID})
		}
		for _, scope := range []string{"links", "oob"} {
			regexAssertSet(t, keywordFieldExportKeys(t, e, scope, TableExportFilter{KeywordMode: mode, Keyword: keywordFieldPattern(mode, "TagSentinel")}), []string{})
		}
	}
	// Empty selected values are skipped by regex, but an empty keyword is inactive.
	for _, scope := range []string{"devices", "oob"} {
		ids, err := e.devices.ListProjectFilterMatchesWithField(context.Background(), e.project.ID, scope, "^$", filter.KeywordModeRegex, "mgmt_ip")
		if err != nil {
			t.Fatal(err)
		}
		regexAssertSet(t, ids, []string{})
		ids, err = e.devices.ListProjectFilterMatchesWithField(context.Background(), e.project.ID, scope, "", filter.KeywordModeRegex, "mgmt_ip")
		if err != nil {
			t.Fatal(err)
		}
		regexAssertSet(t, ids, []string{a.ID, b.ID, c.ID, d.ID})
	}
}

func TestKeywordFieldPortIsolationPeersAndExports(t *testing.T) {
	e := newIOTagsFixture(t)
	a := e.device(t, "HostPortSentinel", []string{"PortTag"}, "RoomPortSentinel", "")
	b := e.device(t, "PeerHostSentinel+&#中文", nil, "other-room", "")
	self := e.device(t, "SelfHost", nil, "other-room", "")
	ai, _ := e.devices.ListDeviceInterfaces(e.project.ID, a.ID)
	bi, _ := e.devices.ListDeviceInterfaces(e.project.ID, b.ID)
	si, _ := e.devices.ListDeviceInterfaces(e.project.ID, self.ID)
	links, err := e.links.CreateLinks(e.project.ID, []CreateLinkInput{
		{SrcDeviceID: a.ID, SrcInterfaceID: ai[0].ID, DstDeviceID: b.ID, DstInterfaceID: bi[0].ID, ForceOverride: true},
		{SrcDeviceID: self.ID, SrcInterfaceID: si[0].ID, DstDeviceID: self.ID, DstInterfaceID: si[1].ID, ForceOverride: true},
		{SrcDeviceID: a.ID, SrcInterfaceID: ai[4].ID, DstDeviceID: b.ID, DstInterfaceID: bi[4].ID, ForceOverride: true},
		{SrcDeviceID: a.ID, SrcInterfaceID: ai[5].ID, DstDeviceID: b.ID, DstInterfaceID: bi[5].ID, ForceOverride: true},
	})
	if err != nil || len(links) != 4 {
		t.Fatalf("links=%v err=%v", links, err)
	}
	keywordFieldExec(t, e, "UPDATE project_devices SET model=? WHERE id=?", "ModelPortSentinel", a.ID)
	keywordFieldExec(t, e, "UPDATE device_interfaces SET port_name=?,port_rate=?,supported_rates_json=?,connector=?,port_role=? WHERE id=?", "NamePortSentinel", "10G", `["10G"]`, "ConnPortSentinel", "field-target", ai[0].ID)
	keywordFieldExec(t, e, "UPDATE device_interfaces SET port_name=? WHERE id=?", "NamePeerSentinel", bi[0].ID)
	keywordFieldExec(t, e, "UPDATE device_interfaces SET port_name=? WHERE id=?", "self-src", si[0].ID)
	keywordFieldExec(t, e, "UPDATE device_interfaces SET port_name=? WHERE id=?", "self-dst", si[1].ID)
	keywordFieldExec(t, e, "UPDATE device_interfaces SET occupied_link_id=? WHERE id=?", "missing-link", ai[2].ID)
	linkBySrc := map[string]string{}
	for _, link := range links {
		linkBySrc[link.SrcInterfaceID] = link.ID
	}
	keywordFieldExec(t, e, "UPDATE device_interfaces SET occupied_link_id=? WHERE id=?", linkBySrc[ai[0].ID], ai[3].ID)
	// Valid foreign keys can still carry a device/interface ownership mismatch.
	keywordFieldExec(t, e, "UPDATE project_links SET src_device_id=? WHERE id=?", b.ID, linkBySrc[ai[4].ID])
	// Simulate a legacy broken endpoint on this temporary database only.
	conn, err := e.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = conn.ExecContext(context.Background(), "PRAGMA foreign_keys=OFF"); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.ExecContext(context.Background(), "DELETE FROM device_interfaces WHERE id=?", bi[5].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.ExecContext(context.Background(), "PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	if err = conn.Close(); err != nil {
		t.Fatal(err)
	}

	fields := []struct{ field, value string }{
		{"hostname", a.Hostname}, {"device_model", "ModelPortSentinel"}, {"room", a.Room}, {"port_name", "NamePortSentinel"},
		{"port_rate", "10G"}, {"connector", "ConnPortSentinel"}, {"peer_hostname", b.Hostname}, {"peer_port_name", "NamePeerSentinel"},
	}
	for _, selected := range fields {
		for _, mode := range []string{"text", "regex"} {
			t.Run(selected.field+"/"+mode, func(t *testing.T) {
				for _, candidate := range fields {
					page, err := e.devices.ListProjectInterfaces(e.project.ID, model.ProjectInterfacesFilter{DeviceID: a.ID, PortRole: "field-target", KeywordMode: mode, KeywordField: selected.field, Keyword: keywordFieldPattern(mode, candidate.value)})
					if err != nil {
						t.Fatal(err)
					}
					want := []string{}
					if candidate.field == selected.field {
						want = []string{ai[0].ID}
					}
					ids := []string{}
					for _, row := range page.Items {
						ids = append(ids, row.ID)
					}
					regexAssertSet(t, ids, want)
					if page.Total != len(want) || page.FreeCount != 0 {
						t.Fatalf("total/free=%d/%d want=%d/0", page.Total, page.FreeCount, len(want))
					}
				}
				flt := TableExportFilter{DeviceID: a.ID, PortRole: "field-target", KeywordMode: mode, KeywordField: selected.field, Keyword: keywordFieldPattern(mode, selected.value), Tags: []string{"PortTag"}}
				regexAssertSet(t, keywordFieldExportKeys(t, e, "ports", flt), []string{a.Hostname + "/NamePortSentinel"})
				flt.Keyword = keywordFieldPattern(mode, "absent-value")
				regexAssertSet(t, keywordFieldExportKeys(t, e, "ports", flt), []string{})
			})
		}
	}
	for _, mode := range []string{"text", "regex"} {
		for _, tc := range []struct {
			field, value string
			want         []string
		}{
			{"peer_hostname", b.Hostname, []string{ai[0].ID}},
			{"peer_hostname", a.Hostname, []string{bi[0].ID}},
			{"peer_port_name", "NamePeerSentinel", []string{ai[0].ID}},
			{"peer_port_name", "NamePortSentinel", []string{bi[0].ID}},
			{"peer_hostname", self.Hostname, []string{si[0].ID, si[1].ID}},
			{"peer_port_name", "self-src", []string{si[1].ID}},
			{"peer_port_name", "self-dst", []string{si[0].ID}},
			{"port_name", "self-src", []string{si[0].ID}},
			{"all", "self-src", []string{si[0].ID, si[1].ID}},
		} {
			page, err := e.devices.ListProjectInterfaces(e.project.ID, model.ProjectInterfacesFilter{KeywordMode: mode, KeywordField: tc.field, Keyword: keywordFieldPattern(mode, tc.value), PageSize: 200})
			if err != nil {
				t.Fatal(err)
			}
			ids := []string{}
			for _, row := range page.Items {
				ids = append(ids, row.ID)
				switch row.ID {
				case ai[0].ID:
					if row.PeerDeviceID != b.ID || row.PeerSummary != b.Hostname+" (NamePeerSentinel)" {
						t.Fatalf("forward peer=%+v", row)
					}
				case bi[0].ID:
					if row.PeerDeviceID != a.ID || row.PeerSummary != a.Hostname+" (NamePortSentinel)" {
						t.Fatalf("reverse peer=%+v", row)
					}
				case si[0].ID:
					if row.PeerDeviceID != self.ID || row.PeerSummary != self.Hostname+" (self-dst)" {
						t.Fatalf("self src peer=%+v", row)
					}
				case si[1].ID:
					if row.PeerDeviceID != self.ID || row.PeerSummary != self.Hostname+" (self-src)" {
						t.Fatalf("self dst peer=%+v", row)
					}
				}
			}
			if len(ids) != len(tc.want) {
				t.Fatalf("mode=%s field=%s value=%s rows=%+v want=%v", mode, tc.field, tc.value, page.Items, tc.want)
			}
			regexAssertSet(t, ids, tc.want)
			if page.Total != len(tc.want) || page.FreeCount != 0 {
				t.Fatalf("peer totals=%+v", page)
			}
		}
		for _, field := range []string{"peer_hostname", "peer_port_name"} {
			patterns := []string{"%", "_"}
			if mode == "regex" {
				patterns = []string{".*", ".+"}
			}
			for _, pattern := range patterns {
				page, err := e.devices.ListProjectInterfaces(e.project.ID, model.ProjectInterfacesFilter{KeywordMode: mode, KeywordField: field, Keyword: pattern, PageSize: 200})
				if err != nil {
					t.Fatal(err)
				}
				ids := []string{}
				for _, row := range page.Items {
					ids = append(ids, row.ID)
				}
				regexAssertSet(t, ids, []string{ai[0].ID, bi[0].ID, si[0].ID, si[1].ID})
				if page.Total != 4 || page.FreeCount != 0 {
					t.Fatalf("wildcard peer totals=%+v", page)
				}
				regexAssertSet(t, keywordFieldExportKeys(t, e, "ports", TableExportFilter{KeywordMode: mode, KeywordField: field, Keyword: pattern}), []string{a.Hostname + "/NamePortSentinel", b.Hostname + "/NamePeerSentinel", self.Hostname + "/self-src", self.Hostname + "/self-dst"})
			}
		}
		// Both empty keyword forms disable the peer constraint, preserving free and broken rows.
		page, err := e.devices.ListProjectInterfaces(e.project.ID, model.ProjectInterfacesFilter{DeviceID: a.ID, KeywordMode: mode, KeywordField: "peer_hostname"})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != len(ai) || page.FreeCount != len(ai)-5 {
			t.Fatalf("empty peer totals=%d/%d", page.Total, page.FreeCount)
		}
		for _, row := range page.Items {
			if row.ID != ai[0].ID && (row.PeerDeviceID != "" || row.PeerSummary != "") {
				t.Fatalf("invalid peer displayed=%+v", row)
			}
		}
		// All retains the original raw endpoint candidate array, including stale occupied references.
		for _, field := range []string{"", "all"} {
			page, err := e.devices.ListProjectInterfaces(e.project.ID, model.ProjectInterfacesFilter{DeviceID: a.ID, KeywordMode: mode, KeywordField: field, Keyword: keywordFieldPattern(mode, b.Hostname)})
			if err != nil {
				t.Fatal(err)
			}
			ids := []string{}
			for _, row := range page.Items {
				ids = append(ids, row.ID)
			}
			regexAssertSet(t, ids, []string{ai[0].ID, ai[3].ID, ai[4].ID, ai[5].ID})
		}
	}
}

func TestKeywordFieldPortPaginationTotalsAndSingleScanExport(t *testing.T) {
	e := newIOTagsFixture(t)
	wantIDs := []string{}
	wantKeys := []string{}
	devices := []*model.ProjectDevice{}
	interfaces := [][]model.DeviceInterface{}
	candidateCount := 0
	for i := 0; i < 11; i++ {
		hostname := fmt.Sprintf("000-unmatched-%02d", i)
		if i >= 3 {
			hostname = fmt.Sprintf("keep-%02d", i)
		}
		d := e.device(t, hostname, []string{"PageTag"}, "PageRoom", "")
		ports, err := e.devices.ListDeviceInterfaces(e.project.ID, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		candidateCount += len(ports)
		if i >= 3 {
			devices = append(devices, d)
			interfaces = append(interfaces, ports)
			for _, p := range ports {
				wantIDs = append(wantIDs, p.ID)
				wantKeys = append(wantKeys, hostname+"/"+p.PortName)
			}
		}
	}
	for i := 0; i < 6; i += 2 {
		_, err := e.links.CreateLinks(e.project.ID, []CreateLinkInput{{SrcDeviceID: devices[i].ID, SrcInterfaceID: interfaces[i][0].ID, DstDeviceID: devices[i+1].ID, DstInterfaceID: interfaces[i+1][0].ID, ForceOverride: true}})
		if err != nil {
			t.Fatal(err)
		}
	}
	keywordFieldExec(t, e, "UPDATE device_interfaces SET occupied_link_id='' WHERE id=?", interfaces[0][1].ID)
	var textOrder []string
	for _, mode := range []string{"text", "regex"} {
		pattern := "keep-"
		if mode == "regex" {
			pattern = "^keep-"
		}
		flt := model.ProjectInterfacesFilter{KeywordMode: mode, KeywordField: "hostname", Keyword: pattern, Tags: []string{"PageTag"}, Room: "PageRoom", PageSize: 17}
		ids := []string{}
		lastPage := (len(wantIDs) + flt.PageSize - 1) / flt.PageSize
		for pageNo := 1; pageNo <= lastPage+1; pageNo++ {
			flt.Page = pageNo
			page, err := e.devices.ListProjectInterfaces(e.project.ID, flt)
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != len(wantIDs) || page.FreeCount != len(wantIDs)-6 {
				t.Fatalf("%s page%d totals=%d/%d", mode, pageNo, page.Total, page.FreeCount)
			}
			wantLen := min(flt.PageSize, max(0, len(wantIDs)-(pageNo-1)*flt.PageSize))
			if len(page.Items) != wantLen {
				t.Fatalf("page%d size=%d want=%d", pageNo, len(page.Items), wantLen)
			}
			for _, row := range page.Items {
				ids = append(ids, row.ID)
			}
		}
		if mode == "text" {
			textOrder = append([]string{}, ids...)
		} else if !reflect.DeepEqual(ids, textOrder) {
			t.Fatal("SQL and regex pagination order differ")
		}
		regexAssertSet(t, ids, append([]string{}, wantIDs...))
		regexAssertSet(t, keywordFieldExportKeys(t, e, "ports", TableExportFilter{KeywordMode: mode, KeywordField: "hostname", Keyword: pattern, Tags: []string{"PageTag"}, Room: "PageRoom"}), append([]string{}, wantKeys...))
		if mode == "regex" {
			matcher, err := filter.CompileKeyword(filter.KeywordModeRegex, pattern)
			if err != nil {
				t.Fatal(err)
			}
			matched := 0
			scanned, err := e.devices.iterateProjectInterfacesRegex(context.Background(), e.project.ID, flt, matcher, func(row model.ProjectInterfaceRow) error { matched++; return nil })
			if err != nil || scanned != candidateCount || matched != len(wantIDs) {
				t.Fatalf("iterator scanned/matched=%d/%d err=%v", scanned, matched, err)
			}
		}
		flt.Occupied = "free"
		flt.Page = 1
		flt.PageSize = 200
		page, err := e.devices.ListProjectInterfaces(e.project.ID, flt)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != len(wantIDs)-6 || page.FreeCount != len(wantIDs)-6 {
			t.Fatalf("free totals=%d/%d", page.Total, page.FreeCount)
		}
	}
}

func TestKeywordFieldTextExportUnicodeAndRawRegexCompatibility(t *testing.T) {
	e := newIOTagsFixture(t)
	a := e.device(t, "İ", []string{"ΟΣ"}, "UnicodeRoom", "")
	b := e.device(t, "plain", nil, "other-room", "")
	ai, _ := e.devices.ListDeviceInterfaces(e.project.ID, a.ID)
	bi, _ := e.devices.ListDeviceInterfaces(e.project.ID, b.ID)
	links, err := e.links.CreateLinks(e.project.ID, []CreateLinkInput{{SrcDeviceID: a.ID, SrcInterfaceID: ai[0].ID, DstDeviceID: b.ID, DstInterfaceID: bi[0].ID, LinkGroup: "ΟΣ", ForceOverride: true}})
	if err != nil || len(links) != 1 {
		t.Fatalf("links=%v err=%v", links, err)
	}
	for _, tc := range []struct{ scope, field, keyword, key string }{
		{"devices", "hostname", "  i̇  ", a.Hostname},
		{"devices", "tags", "  ος  ", a.Hostname},
		{"links", "src_hostname", "  i̇  ", a.Hostname + "/" + b.Hostname},
		{"links", "link_group", "  ος  ", a.Hostname + "/" + b.Hostname},
		{"oob", "hostname", "  i̇  ", a.Hostname},
	} {
		regexAssertSet(t, keywordFieldExportKeys(t, e, tc.scope, TableExportFilter{KeywordField: tc.field, Keyword: tc.keyword}), []string{tc.key})
	}
	// The port text path keeps SQL LIKE wildcards and trims only its text source.
	for _, pattern := range []string{"%", "_", "  PLAIN  "} {
		page, err := e.devices.ListProjectInterfaces(e.project.ID, model.ProjectInterfacesFilter{DeviceID: b.ID, KeywordField: "hostname", Keyword: pattern, PageSize: 200})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != len(bi) || page.FreeCount != len(bi)-1 || len(page.Items) != len(bi) {
			t.Fatalf("text %q totals=%d/%d rows=%d", pattern, page.Total, page.FreeCount, len(page.Items))
		}
	}
	for _, tc := range []struct {
		scope, field, keyword string
		want                  []string
	}{
		{"devices", "hostname", " ^plain$ ", []string{}},
		{"links", "link_group", " ^ΟΣ$ ", []string{}},
		{"oob", "hostname", " ^plain$ ", []string{}},
	} {
		ids, err := e.devices.ListProjectFilterMatchesWithField(context.Background(), e.project.ID, tc.scope, tc.keyword, filter.KeywordModeRegex, tc.field)
		if err != nil {
			t.Fatal(err)
		}
		regexAssertSet(t, ids, tc.want)
		regexAssertSet(t, keywordFieldExportKeys(t, e, tc.scope, TableExportFilter{KeywordMode: "regex", KeywordField: tc.field, Keyword: tc.keyword}), []string{})
	}
	page, err := e.devices.ListProjectInterfaces(e.project.ID, model.ProjectInterfacesFilter{KeywordMode: "regex", KeywordField: "hostname", Keyword: " ^plain$ "})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("regex source was trimmed: %+v", page)
	}
	regexAssertSet(t, keywordFieldExportKeys(t, e, "ports", TableExportFilter{KeywordMode: "regex", KeywordField: "hostname", Keyword: " ^plain$ "}), []string{})
}

func TestKeywordFieldValidationBeforeEmptyData(t *testing.T) {
	e := newIOTagsFixture(t)
	for _, mode := range []string{"text", "regex"} {
		for _, tc := range []struct{ scope, field string }{{"devices", "peer_hostname"}, {"links", "hostname"}, {"oob", "tags"}, {"ports", "model"}} {
			assertError := func(err error) {
				t.Helper()
				kind, field, ok := filter.ValidationKind(err)
				if !ok || kind != "invalid_keyword_field" || field != "keyword_field" {
					t.Fatalf("error=%v kind=%s field=%s", err, kind, field)
				}
			}
			if tc.scope != "ports" {
				_, err := e.devices.ListProjectFilterMatchesWithField(context.Background(), e.project.ID, tc.scope, "", filter.KeywordMode(mode), tc.field)
				assertError(err)
			} else {
				_, err := e.devices.ListProjectInterfacesContext(context.Background(), e.project.ID, model.ProjectInterfacesFilter{KeywordMode: mode, KeywordField: tc.field})
				assertError(err)
			}
			_, _, err := e.lld.ExportTableXLSXFilteredContext(context.Background(), e.project.ID, tc.scope, TableExportFilter{KeywordMode: mode, KeywordField: tc.field})
			assertError(err)
		}
	}
}
