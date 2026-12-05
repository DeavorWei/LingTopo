package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"lingtopo/internal/filter"
	"lingtopo/internal/model"
)

func regexExportRows(t *testing.T, e *ioTagsFixture, tab string, flt TableExportFilter) []map[string]string {
	t.Helper()
	data, _, err := e.lld.ExportTableXLSXFilteredContext(context.Background(), e.project.ID, tab, flt)
	if err != nil {
		t.Fatal(err)
	}
	f := ioTagsOpen(t, data)
	sheets := f.GetSheetList()
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("missing table headers")
	}
	result := make([]map[string]string, 0, len(rows)-1)
	for _, row := range rows[1:] {
		if len(row) == 0 {
			continue
		}
		mapped := make(map[string]string)
		for i, value := range row {
			if i < len(rows[0]) {
				mapped[rows[0][i]] = value
			}
		}
		result = append(result, mapped)
	}
	return result
}

func regexAssertSet(t *testing.T, got, want []string) {
	t.Helper()
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("set mismatch: got=%q want=%q", got, want)
	}
}

func TestRegexValidationOnEmptyProject(t *testing.T) {
	e := newIOTagsFixture(t)
	for _, tc := range []struct{ mode, keyword, kind, field string }{
		{"bad", "", "invalid_keyword_mode", "keyword_mode"},
		{"regex", "(", "invalid_regex", "keyword"},
		{"regex", "(?=a)", "invalid_regex", "keyword"},
		{"regex", strings.Repeat("中", 171), "keyword_too_long", "keyword"},
	} {
		assertErr := func(t *testing.T, err error) {
			t.Helper()
			kind, field, ok := filter.ValidationKind(err)
			if !ok || kind != tc.kind || field != tc.field {
				t.Fatalf("typed validation=(%s,%s,%v), err=%v", kind, field, ok, err)
			}
		}
		for _, scope := range []string{"devices", "links", "oob"} {
			t.Run(tc.kind+"/"+scope, func(t *testing.T) {
				_, err := e.devices.ListProjectFilterMatches(context.Background(), e.project.ID, scope, tc.keyword, filter.KeywordMode(tc.mode))
				assertErr(t, err)
			})
		}
		_, err := e.devices.ListProjectInterfacesContext(context.Background(), e.project.ID, model.ProjectInterfacesFilter{KeywordMode: tc.mode, Keyword: tc.keyword})
		assertErr(t, err)
		for _, tab := range []string{"devices", "links", "ports", "oob"} {
			_, _, err := e.lld.ExportTableXLSXFilteredContext(context.Background(), e.project.ID, tab, TableExportFilter{KeywordMode: tc.mode, Keyword: tc.keyword})
			assertErr(t, err)
		}
	}
	if _, err := e.devices.ListProjectFilterMatches(context.Background(), e.project.ID, "bad", "", filter.KeywordModeRegex); err == nil {
		t.Fatal("invalid scope accepted")
	}
	for _, scope := range []string{"devices", "links", "oob"} {
		ids, err := e.devices.ListProjectFilterMatches(context.Background(), e.project.ID, scope, "", filter.KeywordModeRegex)
		if err != nil || ids == nil || len(ids) != 0 {
			t.Fatalf("empty IDs=%#v err=%v", ids, err)
		}
	}
	for _, tab := range []string{"devices", "links", "ports", "oob"} {
		if rows := regexExportRows(t, e, tab, TableExportFilter{KeywordMode: "regex", Keyword: "^absent$"}); len(rows) != 0 {
			t.Fatalf("empty export %s=%v", tab, rows)
		}
	}
}

func TestRegexIDsAndExportRawFieldsAndOOBCoverage(t *testing.T) {
	e := newIOTagsFixture(t)
	a := e.device(t, "SW+&#中文", []string{"LAN", "Prod"}, "R-A", "10.1.2.3")
	b := e.device(t, "peer-42", []string{"WAN"}, "R-B", "10.2.3.4")
	c := e.device(t, "spare", nil, "R-A", "")
	ai, _ := e.devices.ListDeviceInterfaces(e.project.ID, a.ID)
	bi, _ := e.devices.ListDeviceInterfaces(e.project.ID, b.ID)
	links, err := e.links.CreateLinks(e.project.ID, []CreateLinkInput{{SrcDeviceID: a.ID, SrcInterfaceID: ai[0].ID, DstDeviceID: b.ID, DstInterfaceID: bi[0].ID, LinkUsage: "mgmt", LinkGroup: "管理网", ForceOverride: true}})
	if err != nil || len(links) != 1 {
		t.Fatalf("link fixture: %v %v", links, err)
	}
	link := links[0]
	for _, tc := range []struct {
		scope, keyword string
		want           []string
	}{
		{"devices", `^sw\+&#中文$`, []string{a.ID}},
		{"devices", `^\D+$`, []string{a.ID, b.ID, c.ID}},
		{"devices", "^LAN$", []string{a.ID}},
		{"devices", "^LAN Prod$", []string{}},
		{"links", "^管理网$", []string{link.ID}},
		{"links", `^SW\+&#中文$`, []string{link.ID}},
		{"oob", `^SW\+&#中文$`, []string{a.ID}},
		{"oob", "^peer-42$", []string{b.ID}},
		{"oob", "^spare$", []string{c.ID}},
		{"oob", "^LAN$", []string{}},
	} {
		ids, err := e.devices.ListProjectFilterMatches(context.Background(), e.project.ID, tc.scope, tc.keyword, filter.KeywordModeRegex)
		if err != nil {
			t.Fatal(err)
		}
		regexAssertSet(t, ids, tc.want)
		rows := regexExportRows(t, e, tc.scope, TableExportFilter{KeywordMode: "regex", Keyword: tc.keyword})
		got := make([]string, 0, len(rows))
		for _, row := range rows {
			if tc.scope == "links" {
				if row["源设备名称"] != a.Hostname || row["目的设备名称"] != b.Hostname {
					t.Fatalf("unexpected link row %v", row)
				}
				got = append(got, link.ID)
			} else {
				for _, d := range []*model.ProjectDevice{a, b, c} {
					if row["设备名称"] == d.Hostname {
						got = append(got, d.ID)
					}
				}
			}
		}
		regexAssertSet(t, got, append([]string{}, tc.want...))
	}
	// Covered devices remain candidates; onlyMissing is an independent structured export filter.
	if rows := regexExportRows(t, e, "oob", TableExportFilter{KeywordMode: "regex", Keyword: `^SW\+&#中文$`, OOBOnlyMissing: true}); len(rows) != 0 {
		t.Fatalf("only missing exported covered device: %v", rows)
	}
	if _, err := e.db.Exec("UPDATE project_devices SET hostname=? WHERE id=?", " RAW ", c.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		keyword string
		want    []string
	}{{"^ RAW $", []string{c.ID}}, {"^RAW$", []string{}}, {" RAW ", []string{c.ID}}} {
		ids, err := e.devices.ListProjectFilterMatches(context.Background(), e.project.ID, "devices", tc.keyword, filter.KeywordModeRegex)
		if err != nil {
			t.Fatal(err)
		}
		regexAssertSet(t, ids, tc.want)
		if got := len(regexExportRows(t, e, "devices", TableExportFilter{KeywordMode: "regex", Keyword: tc.keyword})); got != len(tc.want) {
			t.Fatalf("raw spaces export rows=%d want=%d", got, len(tc.want))
		}
	}
	// Regex is OR across raw individual fields and AND with existing structured filters.
	rows := regexExportRows(t, e, "devices", TableExportFilter{KeywordMode: "regex", Keyword: "^LAN$", Room: "R-B"})
	if len(rows) != 0 {
		t.Fatalf("room ignored: %v", rows)
	}
	rows = regexExportRows(t, e, "links", TableExportFilter{KeywordMode: "regex", Keyword: "^管理网$", Tags: []string{"WAN"}, LinkTagScope: "both"})
	if len(rows) != 0 {
		t.Fatalf("both-end tags ignored: %v", rows)
	}
}

func TestRegexPortsPaginationExportAndOverflow(t *testing.T) {
	e := newIOTagsFixture(t)
	a := e.device(t, "A-source", []string{"LAN"}, "R-A", "")
	b := e.device(t, "Z-target", []string{"WAN"}, "R-B", "")
	for i := 0; i < 7; i++ {
		e.device(t, fmt.Sprintf("M-filler-%02d", i), nil, "R-A", "")
	}
	ai, _ := e.devices.ListDeviceInterfaces(e.project.ID, a.ID)
	bi, _ := e.devices.ListDeviceInterfaces(e.project.ID, b.ID)
	links, err := e.links.CreateLinks(e.project.ID, []CreateLinkInput{{SrcDeviceID: a.ID, SrcInterfaceID: ai[0].ID, DstDeviceID: b.ID, DstInterfaceID: bi[0].ID, LinkUsage: "normal", ForceOverride: true}})
	if err != nil || len(links) != 1 {
		t.Fatalf("link: %v", err)
	}
	cases := []model.ProjectInterfacesFilter{
		{Keyword: ".", KeywordMode: "regex"},
		{Keyword: "^Z-target$", KeywordMode: "regex"},
		{Keyword: "^Z-target$", KeywordMode: "regex", Occupied: "used"},
		{Keyword: "^Z-target$", KeywordMode: "regex", Occupied: "free"},
		{Keyword: ".", KeywordMode: "regex", Room: "R-A", Tags: []string{"LAN"}, TagMode: "all"},
		{Keyword: ".", KeywordMode: "regex", DeviceID: a.ID, PortRate: ai[0].PortRate, Connector: ai[0].Connector, PortRole: ai[0].PortRole},
		{Keyword: "no-such-row", KeywordMode: "regex"},
	}
	var fullKeys []string
	for _, flt := range cases {
		matcher, err := filter.CompileKeyword(filter.KeywordModeRegex, flt.Keyword)
		if err != nil {
			t.Fatal(err)
		}
		var all []model.ProjectInterfaceRow
		scanned, err := e.devices.iterateProjectInterfacesRegex(context.Background(), e.project.ID, flt, matcher, func(row model.ProjectInterfaceRow) error { all = append(all, row); return nil })
		if err != nil {
			t.Fatal(err)
		}
		if scanned < len(all) {
			t.Fatalf("scanned=%d matched=%d", scanned, len(all))
		}
		flt.PageSize = 7
		flt.Page = 1
		var got []string
		want := make([]string, 0, len(all))
		wantFree := 0
		for _, row := range all {
			want = append(want, row.ID)
			if row.OccupiedLinkID == nil {
				wantFree++
			}
		}
		for {
			page, err := e.devices.ListProjectInterfacesContext(context.Background(), e.project.ID, flt)
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != len(all) || page.FreeCount != wantFree {
				t.Fatalf("filter=%+v total/free=%d/%d want=%d/%d", flt, page.Total, page.FreeCount, len(all), wantFree)
			}
			if len(page.AvailableRates) == 0 || len(page.AvailableConnectors) == 0 {
				t.Fatal("project facets lost")
			}
			for _, row := range page.Items {
				got = append(got, row.ID)
			}
			if len(page.Items) == 0 || len(got) >= page.Total {
				break
			}
			flt.Page++
		}
		if len(want) == 0 {
			got = []string{}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("unstable/missing pages got=%q want=%q", got, want)
		}
		rows := regexExportRows(t, e, "ports", TableExportFilter{KeywordMode: "regex", Keyword: flt.Keyword, Occupied: flt.Occupied, Room: flt.Room, Tags: flt.Tags, TagMode: flt.TagMode, DeviceID: flt.DeviceID, PortRate: flt.PortRate, Connector: flt.Connector, PortRole: flt.PortRole})
		exportKeys := make([]string, 0, len(rows))
		wantKeys := make([]string, 0, len(all))
		for _, row := range rows {
			exportKeys = append(exportKeys, row["设备名称"]+"/"+row["端口名称"])
		}
		for _, row := range all {
			wantKeys = append(wantKeys, row.Hostname+"/"+row.PortName)
		}
		regexAssertSet(t, exportKeys, wantKeys)
		if flt.Keyword == "." && flt.Room == "" && flt.DeviceID == "" {
			fullKeys = wantKeys
			if scanned != len(all) || len(all) <= 200 {
				t.Fatalf("multi-page scan fixture candidates=%d matches=%d", scanned, len(all))
			}
		}
	}
	if strconv.IntSize == 64 {
		// This offset wraps to a small POSITIVE value when multiplication happens before checking.
		page, err := e.devices.ListProjectInterfacesContext(context.Background(), e.project.ID, model.ProjectInterfacesFilter{KeywordMode: "regex", Keyword: ".", Page: int(int64(math.MaxInt64)/100 + 2), PageSize: 200})
		if err != nil || len(page.Items) != 0 || page.Total != len(fullKeys) {
			t.Fatalf("positive offset overflow: page=%+v err=%v", page, err)
		}
	}
	// Ordinary mode deliberately retains SQL LIKE percent/underscore wildcard behavior.
	for _, kw := range []string{"%", "_"} {
		page, err := e.devices.ListProjectInterfacesContext(context.Background(), e.project.ID, model.ProjectInterfacesFilter{Keyword: kw})
		if err != nil || page.Total != len(fullKeys) {
			t.Fatalf("legacy LIKE %q total=%v err=%v", kw, page, err)
		}
	}
}

func TestRegexPortsStableNaturalOrder(t *testing.T) {
	e := newIOTagsFixture(t)
	d := e.device(t, "stable", nil, "R", "")
	if _, err := e.db.Exec("DELETE FROM device_interfaces WHERE device_id=?", d.ID); err != nil {
		t.Fatal(err)
	}
	// Insert out of order; compare an explicit natural slot + index + name order.
	for _, p := range []struct {
		id, slot, name string
		index          int
	}{
		{"id-10", "10", "PN-10", 1}, {"id-2", "2", "PN-2", 1}, {"id-a", "a", "PN-a", 1},
		{"id-02-z", "02", "PN-Z", 1}, {"id-02-a", "02", "PN-A", 1}, {"id-0", "", "PN-0", 9},
	} {
		_, err := e.db.Exec("INSERT INTO device_interfaces(id,device_id,slot_no,port_name,port_index,connector,port_rate,supported_rates_json) VALUES(?,?,?,?,?,?,?,?)", p.id, d.ID, p.slot, p.name, p.index, "RJ45", "1G", `["1G"]`)
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"id-0", "id-a", "id-02-a", "id-02-z", "id-2", "id-10"}
	for run := 0; run < 3; run++ {
		got := make([]string, 0, len(want))
		for page := 1; page <= 3; page++ {
			result, err := e.devices.ListProjectInterfacesContext(context.Background(), e.project.ID, model.ProjectInterfacesFilter{KeywordMode: "regex", Keyword: "^PN-", Page: page, PageSize: 2})
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range result.Items {
				got = append(got, row.ID)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("run=%d order=%q want=%q", run, got, want)
		}
	}
}

func TestRegexContextCancellation(t *testing.T) {
	e := newIOTagsFixture(t)
	e.device(t, "cancel", nil, "R", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, scope := range []string{"devices", "links", "oob"} {
		ids, err := e.devices.ListProjectFilterMatches(ctx, e.project.ID, scope, ".", filter.KeywordModeRegex)
		if !errors.Is(err, context.Canceled) || ids != nil {
			t.Fatalf("IDs cancel: %v %v", ids, err)
		}
	}
	for _, mode := range []string{"text", "regex"} {
		page, err := e.devices.ListProjectInterfacesContext(ctx, e.project.ID, model.ProjectInterfacesFilter{KeywordMode: mode, Keyword: "."})
		if !errors.Is(err, context.Canceled) || page != nil {
			t.Fatalf("page cancel: %v %v", page, err)
		}
		for _, tab := range []string{"devices", "links", "ports", "oob"} {
			data, _, err := e.lld.ExportTableXLSXFilteredContext(ctx, e.project.ID, tab, TableExportFilter{KeywordMode: mode, Keyword: "."})
			if !errors.Is(err, context.Canceled) || data != nil {
				t.Fatalf("export cancel %s/%s: %v", tab, mode, err)
			}
		}
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	matcher, _ := filter.CompileKeyword(filter.KeywordModeRegex, ".")
	visited := 0
	scanned, err := e.devices.iterateProjectInterfacesRegex(ctx, e.project.ID, model.ProjectInterfacesFilter{}, matcher, func(row model.ProjectInterfaceRow) error { visited++; cancel(); return nil })
	if !errors.Is(err, context.Canceled) || visited != 1 || scanned != 1 {
		t.Fatalf("mid scan cancellation scanned=%d visited=%d err=%v", scanned, visited, err)
	}
}
