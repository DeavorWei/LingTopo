package service

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

type ioTagsFixture struct {
	project  *model.ProjectRegistry
	manager  *database.ProjectDBManager
	db       *sql.DB
	devices  *DeviceService
	links    *LinkService
	projects *ProjectService
	backups  *BackupService
	excel    *ExcelImportService
	lld      *LLDExportService
	center   *DeviceCenterService
}

func newIOTagsFixture(t *testing.T) *ioTagsFixture {
	t.Helper()
	cfg, err := config.InitDataDirs(filepath.Join(t.TempDir(), "io-tags"), "127.0.0.1", 0, true, 10)
	if err != nil {
		t.Fatal(err)
	}
	global, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		t.Fatal(err)
	}
	manager := database.NewProjectDBManager(global, cfg.ProjectsDir)
	t.Cleanup(func() { manager.CloseAll(); global.Close() })
	center := NewDeviceCenterService(global)
	backups := NewBackupService(global, manager, cfg.BackupsDir)
	projects := NewProjectService(global, manager, center, cfg.ProjectsDir)
	projects.SetBackupService(backups)
	devices := NewDeviceService(manager, center)
	devices.SetBackupService(backups)
	links := NewLinkService(manager, center)
	project, err := projects.CreateProject(&model.ProjectRegistry{Name: "标签 I/O 回归"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := manager.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	return &ioTagsFixture{project: project, manager: manager, db: db, devices: devices, links: links, projects: projects, backups: backups, excel: NewExcelImportService(manager, center), lld: NewLLDExportService(projects, devices, links, NewRackService(manager), center), center: center}
}

func (e *ioTagsFixture) device(t *testing.T, hostname string, tags []string, room, ip string) *model.ProjectDevice {
	t.Helper()
	d, err := e.devices.CreateDevice(e.project.ID, CreateDeviceRequest{Hostname: hostname, TemplateID: "builtin_sw_24ge_4x", Tags: tags, Region: "区", Room: room, MgmtIP: ip, OnCanvas: true, CanvasX: 123, CanvasY: 456})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func ioTagsWorkbook(t *testing.T, headers []string, rows ...[]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		if err := f.SetCellValue("Sheet1", col+"1", h); err != nil {
			t.Fatal(err)
		}
	}
	for i, row := range rows {
		if err := f.SetSheetRow("Sheet1", fmt.Sprintf("A%d", i+2), &row); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func ioTagsOpen(t *testing.T, data []byte) *excelize.File {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func ioTagsAssertStored(t *testing.T, e *ioTagsFixture, id string, want []string) {
	t.Helper()
	var raw string
	if err := e.db.QueryRow("SELECT tags_json FROM project_devices WHERE id=?", id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	got, err := model.DecodeDeviceTagsJSON(raw)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("stored tags=%q (%v), want %q, raw=%s", got, err, want, raw)
	}
	if want != nil && len(want) == 0 && raw != "[]" {
		t.Fatalf("empty tags must be []: %s", raw)
	}
}

func TestBackendIOTagsExcelUpsertPreview(t *testing.T) {
	e := newIOTagsFixture(t)
	d := e.device(t, "keep", []string{"原网", "LAN"}, "R", "")
	originalJSON := `[ "原网", "LAN" ]`
	if _, err := e.db.Exec("UPDATE project_devices SET tags_json=? WHERE id=?", originalJSON, d.ID); err != nil {
		t.Fatal(err)
	}
	assertImport := func(headers []string, row []any, want []string) {
		t.Helper()
		data := ioTagsWorkbook(t, headers, row)
		before := []string{}
		var raw string
		if err := e.db.QueryRow("SELECT tags_json FROM project_devices WHERE id=?", d.ID).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(raw), &before); err != nil {
			t.Fatal(err)
		}
		preview, err := e.excel.PreviewDevicesExcel(e.project.ID, data)
		if err != nil || !preview.CanImport || len(preview.Rows) != 1 || !reflect.DeepEqual(preview.Rows[0].Tags, want) {
			t.Fatalf("preview=%+v err=%v want=%q", preview, err, want)
		}
		ioTagsAssertStored(t, e, d.ID, before)
		report, err := e.excel.ImportDevicesExcel(e.project.ID, data)
		if err != nil || report.UpdatedCount != 1 || len(report.RowErrors) > 0 {
			t.Fatalf("report=%+v err=%v", report, err)
		}
		ioTagsAssertStored(t, e, d.ID, want)
	}
	assertImport([]string{"设备名称", "设备型号"}, []any{d.Hostname, d.Model}, []string{"原网", "LAN"})
	assertImport([]string{"设备名称", "设备型号", "标签"}, []any{d.Hostname, d.Model, " "}, []string{"原网", "LAN"})
	var preservedJSON string
	if err := e.db.QueryRow("SELECT tags_json FROM project_devices WHERE id=?", d.ID).Scan(&preservedJSON); err != nil || preservedJSON != originalJSON {
		t.Fatalf("blank/legacy import changed raw tags_json: %q, err=%v", preservedJSON, err)
	}
	for _, alias := range []string{"标签", "设备标签", "子网标签", "所属子网", "Tags", "tAg"} {
		assertImport([]string{"设备名称", "设备型号", alias}, []any{d.Hostname, d.Model, " LAN,lan，存储;业务；管理、Dev|QA\nBackup\rDR"}, []string{"LAN", "存储", "业务", "管理", "Dev", "QA", "Backup", "DR"})
	}
	for _, clear := range []string{"-", "清空"} {
		assertImport([]string{"设备名称", "设备型号", "标签"}, []any{d.Hostname, d.Model, clear}, []string{})
	}
	// The tag failure rolls back the entire row in preview and submission.
	for _, bad := range []string{strings.Repeat("长", 33), "LAN\tbad", "a,b,c,d,e,f,g,h,i,j,k,l,m,n,o,p,q,r,s,t,u"} {
		data := ioTagsWorkbook(t, []string{"设备名称", "设备型号", "标签"}, []any{d.Hostname, d.Model, bad})
		preview, err := e.excel.PreviewDevicesExcel(e.project.ID, data)
		if err != nil || preview.CanImport || preview.ErrorCount != 1 {
			t.Fatalf("bad tags preview=%+v err=%v", preview, err)
		}
		report, err := e.excel.ImportDevicesExcel(e.project.ID, data)
		if err != nil || report.UpdatedCount != 0 || len(report.RowErrors) != 1 {
			t.Fatalf("bad tags import=%+v err=%v", report, err)
		}
		ioTagsAssertStored(t, e, d.ID, []string{})
	}
	data := ioTagsWorkbook(t, []string{"设备名称", "设备型号", "Tags"}, []any{"new-tagged", d.Model, "Prod|存储"}, []any{"new-blank", d.Model, ""})
	preview, err := e.excel.PreviewDevicesExcel(e.project.ID, data)
	if err != nil || preview.CreateCount != 2 || !reflect.DeepEqual(preview.Rows[0].Tags, []string{"Prod", "存储"}) || preview.Rows[1].Tags == nil {
		t.Fatalf("create preview=%+v err=%v", preview, err)
	}
	report, err := e.excel.ImportDevicesExcel(e.project.ID, data)
	if err != nil || report.CreatedCount != 2 || len(report.RowErrors) > 0 {
		t.Fatalf("create import=%+v err=%v", report, err)
	}
	devices, err := e.devices.ListDevices(e.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, created := range devices {
		if created.Hostname == "new-tagged" {
			ioTagsAssertStored(t, e, created.ID, []string{"Prod", "存储"})
		}
		if created.Hostname == "new-blank" {
			ioTagsAssertStored(t, e, created.ID, []string{})
		}
	}
	var x, y float64
	if err := e.db.QueryRow("SELECT canvas_x,canvas_y FROM project_devices WHERE id=?", d.ID).Scan(&x, &y); err != nil {
		t.Fatal(err)
	}
	if x != 123 || y != 456 {
		t.Fatalf("upsert moved device: %v %v", x, y)
	}
}

func TestBackendIOTagsTemplateAndLLDRoundTrip(t *testing.T) {
	e := newIOTagsFixture(t)
	d := e.device(t, "roundtrip", []string{"生产网", "Storage"}, "R", "")
	data, err := e.excel.GenerateDeviceImportTemplate()
	if err != nil {
		t.Fatal(err)
	}
	f := ioTagsOpen(t, data)
	rows, err := f.GetRows("设备清单")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows[0]) != 15 || rows[0][13] != "标签" || rows[0][14] != "备注" || len(rows[1]) != 15 {
		t.Fatalf("template column mismatch: %v", rows)
	}
	width, _ := f.GetColWidth("设备清单", "N")
	if width < 14 || width > 40 {
		t.Fatalf("tag column auto-fitted width=%v out of expected range [14, 40]", width)
	}
	for _, cell := range []string{"N1", "O1"} {
		style, _ := f.GetCellStyle("设备清单", cell)
		if style == 0 {
			t.Fatalf("unstyled %s", cell)
		}
	}
	validations, err := f.GetDataValidations("设备清单")
	if err != nil {
		t.Fatal(err)
	}
	ranges := map[string]bool{}
	for _, dv := range validations {
		ranges[dv.Sqref] = true
	}
	if !ranges["I2:I500"] || !ranges["J2:J500"] || len(ranges) != 2 {
		t.Fatalf("validation columns shifted: %v", ranges)
	}
	data, _, err = e.lld.GenerateLLDWorkbook(e.project.ID, LLDExportOptions{IncludePortAllocSheet: true})
	if err != nil {
		t.Fatal(err)
	}
	lld := ioTagsOpen(t, data)
	sheet := "2.设备清单与位置规划表"
	rows, err = lld.GetRows(sheet)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || len(rows[0]) != 19 || rows[0][17] != "标签" || rows[0][18] != "备注" || rows[1][17] != "生产网, Storage" {
		t.Fatalf("LLD tags/columns=%v", rows)
	}
	for _, cell := range []string{"R1", "S1", "R2", "S2"} {
		style, _ := lld.GetCellStyle(sheet, cell)
		if style == 0 {
			t.Fatalf("unstyled LLD %s", cell)
		}
	}
	if _, err := e.db.Exec("UPDATE project_devices SET tags_json='[]' WHERE id=?", d.ID); err != nil {
		t.Fatal(err)
	}
	preview, err := e.excel.PreviewDevicesExcel(e.project.ID, data)
	if err != nil || preview.UpdateCount != 1 || !reflect.DeepEqual(preview.Rows[0].Tags, d.Tags) {
		t.Fatalf("LLD reimport preview=%+v err=%v", preview, err)
	}
	report, err := e.excel.ImportDevicesExcel(e.project.ID, data)
	if err != nil || report.UpdatedCount != 1 || len(report.RowErrors) > 0 {
		t.Fatalf("LLD reimport=%+v err=%v", report, err)
	}
	ioTagsAssertStored(t, e, d.ID, d.Tags)
}

func TestBackendIOTagsExactFilterModes(t *testing.T) {
	cases := []struct {
		tags, wanted []string
		mode         string
		want         bool
	}{
		{[]string{"LAN"}, []string{"lan"}, "any", true},
		{[]string{"LAN-BACKUP"}, []string{"lan"}, "any", false},
		{[]string{"LAN", "mgmt"}, []string{"LAN", "MGMT"}, "all", true},
		{[]string{"LAN"}, []string{"LAN", "MGMT"}, "all", false},
		{nil, []string{"__untagged__"}, "exclude", true},
		{[]string{"LAN"}, []string{"__untagged__"}, "exclude", false},
		{nil, []string{"LAN", "__untagged__"}, "all", true},
		{nil, []string{"LAN", "__untagged__"}, "exclude", true},
		{[]string{"İ"}, []string{"i\u0307"}, "any", true},
		{[]string{"ΟΣ"}, []string{"ος"}, "all", true},
	}
	for _, tc := range cases {
		f, err := newLLDDeviceTagFilter(tc.wanted, tc.mode)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.matches(tc.tags); got != tc.want {
			t.Errorf("matches(%q,%q,%s)=%v", tc.tags, tc.wanted, tc.mode, got)
		}
	}
	wanted := make([]string, 30)
	for i := range wanted {
		wanted[i] = fmt.Sprintf("标签%d", i)
	}
	f, err := newLLDDeviceTagFilter(wanted, "any")
	if err != nil || !f.matches([]string{"标签29"}) {
		t.Fatalf("project filter should allow >20 tags: %v", err)
	}
	if _, err := newLLDDeviceTagFilter(nil, "invalid"); err == nil {
		t.Fatal("accepted invalid mode")
	}
}

func TestBackendIOTagsFilteredExportsAndFullProjectBOM(t *testing.T) {
	e := newIOTagsFixture(t)
	a := e.device(t, "alpha", []string{"LAN", "MGMT"}, "R1", "10.0.0.1")
	b := e.device(t, "beta", []string{"LAN-Backup"}, "R2", "")
	c := e.device(t, "gamma", []string{"lan"}, "R1", "")
	e.device(t, "delta", nil, "R1", "")
	z := e.device(t, "epsilon", []string{"Storage"}, "R2", "")
	connect := func(src, dst *model.ProjectDevice, si, di int, usage string) {
		t.Helper()
		sp, err := e.devices.ListDeviceInterfaces(e.project.ID, src.ID)
		if err != nil {
			t.Fatal(err)
		}
		dp, err := e.devices.ListDeviceInterfaces(e.project.ID, dst.ID)
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.links.CreateLinks(e.project.ID, []CreateLinkInput{{SrcDeviceID: src.ID, SrcInterfaceID: sp[si].ID, DstDeviceID: dst.ID, DstInterfaceID: dp[di].ID, PartCategory: "rj45_cable", FiberType: "Cat6非屏蔽网线", LinkUsage: usage}})
		if err != nil {
			t.Fatal(err)
		}
	}
	connect(a, c, 0, 0, "normal")
	connect(a, b, 1, 0, "mgmt")
	connect(b, z, 1, 0, "console")
	exportRows := func(tab string, flt TableExportFilter) [][]string {
		t.Helper()
		data, _, err := e.lld.ExportTableXLSXFiltered(e.project.ID, tab, flt)
		if err != nil {
			t.Fatal(err)
		}
		f := ioTagsOpen(t, data)
		rows, err := f.GetRows(f.GetSheetList()[0])
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	for _, tc := range []struct {
		tab    string
		filter TableExportFilter
		want   int
	}{
		{"devices", TableExportFilter{Tags: []string{"lAn"}}, 2},
		{"devices", TableExportFilter{Tags: []string{"lan", "mgmt"}, TagMode: "all", Room: "R1", Keyword: "MGMT"}, 1},
		{"devices", TableExportFilter{Tags: []string{"LAN"}, TagMode: "exclude"}, 3},
		{"devices", TableExportFilter{Tags: []string{"__untagged__"}, TagMode: "exclude"}, 1},
		{"links", TableExportFilter{Tags: []string{"LAN"}, LinkTagScope: "either"}, 2},
		{"links", TableExportFilter{Tags: []string{"LAN"}, LinkTagScope: "both"}, 1},
		{"links", TableExportFilter{Tags: []string{"LAN"}, UsageFilter: "mgmt", OnlyMissingLength: true, SpaceType: "cross_room"}, 1},
		{"oob", TableExportFilter{Tags: []string{"LAN"}, OOBOnlyMissing: true}, 1},
		{"oob", TableExportFilter{Tags: []string{"LAN"}, OOBOnlyMissingIP: true}, 1},
		{"oob", TableExportFilter{Tags: []string{"__untagged__"}, OOBOnlyMissing: true, OOBOnlyMissingIP: true}, 1},
		{"oob", TableExportFilter{Tags: []string{"LAN"}, Keyword: "R2"}, 0},
	} {
		rows := exportRows(tc.tab, tc.filter)
		if got := len(rows) - 1; got != tc.want {
			t.Errorf("tab=%s filter=%+v rows=%v want %d devices/links", tc.tab, tc.filter, rows, tc.want)
		}
	}
	// Coverage must include a peer outside the tag selection.
	rows := exportRows("oob", TableExportFilter{Tags: []string{"LAN"}, Keyword: "alpha"})
	if len(rows) != 2 || rows[1][5] != "1" || !strings.Contains(rows[1][6], "beta") {
		t.Fatalf("filtered OOB discarded outside peer: %v", rows)
	}
	// More than one 200-row port page must reach the workbook.
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 205; i++ {
		_, err = tx.Exec("INSERT INTO device_interfaces(id,device_id,port_name,port_index,connector,port_rate,supported_rates_json,port_role) VALUES(?,?,?,?,?,?,?,?)", fmt.Sprintf("extra-%d", i), a.ID, fmt.Sprintf("extra%d", i), 1000+i, "RJ45", "1G", `["1G"]`, "data")
		if err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	page, err := e.devices.ListProjectInterfaces(e.project.ID, model.ProjectInterfacesFilter{Tags: []string{"lan"}, DeviceID: a.ID, Occupied: "free", PageSize: 200})
	if err != nil {
		t.Fatal(err)
	}
	rows = exportRows("ports", TableExportFilter{Tags: []string{"LAN"}, DeviceID: a.ID, Occupied: "free"})
	if page.Total <= 200 || len(rows)-1 != page.Total {
		t.Fatalf("port export omitted pages: got=%d want=%d", len(rows)-1, page.Total)
	}
	for _, row := range rows[1:] {
		if row[1] != "alpha" || row[13] != "空闲" {
			t.Fatalf("port filters lost: %v", row)
		}
	}
	// BOM groups with equal fiber/length can arrive in either map iteration order.
	// Compare all data cells and counts, excluding only display sequence numbers.
	bomContents := func(rows [][]string) []string {
		values := make([]string, 0, len(rows))
		for _, row := range rows {
			if len(row) > 0 {
				if _, err := strconv.Atoi(row[0]); err == nil {
					row = row[1:]
				}
			}
			raw, _ := json.Marshal(row)
			values = append(values, string(raw))
		}
		sort.Strings(values)
		return values
	}
	for _, tab := range []string{"procurement", "optics", "cables"} {
		all := exportRows(tab, TableExportFilter{})
		filtered := exportRows(tab, TableExportFilter{Tags: []string{"missing"}, TagMode: "all", Keyword: "missing"})
		if !reflect.DeepEqual(bomContents(all), bomContents(filtered)) {
			t.Errorf("%s BOM was filtered: all=%v filtered=%v", tab, all, filtered)
		}
	}
	full, _, err := e.lld.GenerateLLDWorkbook(e.project.ID, LLDExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	f := ioTagsOpen(t, full)
	allDevices, err := f.GetRows("2.设备清单与位置规划表")
	if err != nil || len(allDevices) != 6 {
		t.Fatalf("full LLD was filtered: %v %v", allDevices, err)
	}
}

func TestBackendIOTagsLedgerExactFilters(t *testing.T) {
	e := newIOTagsFixture(t)
	upper := e.device(t, "tier-upper", []string{"LAN"}, "R1", "")
	lower := e.device(t, "tier-lower", []string{"lan"}, "R2", "")
	if _, err := e.db.Exec("UPDATE project_devices SET tier=?,region=?,room=?,cabinet=? WHERE id=?", "TOR", " 区 ", " R1 ", " A01 ", upper.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec("UPDATE project_devices SET tier=? WHERE id=?", "tor", lower.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		filter TableExportFilter
		want   []string
	}{
		{"tier-uppercase", TableExportFilter{Tier: "TOR"}, []string{upper.Hostname}},
		{"tier-lowercase", TableExportFilter{Tier: "tor"}, []string{lower.Hostname}},
		{"tier-mixedcase", TableExportFilter{Tier: "Tor"}, []string{}},
		{"tier-untrimmed", TableExportFilter{Tier: " TOR "}, []string{}},
		{"category-exact", TableExportFilter{Category: upper.Category}, []string{lower.Hostname, upper.Hostname}},
		{"category-case", TableExportFilter{Category: strings.ToUpper(upper.Category)}, []string{}},
		{"form-factor-case", TableExportFilter{FormFactor: strings.ToUpper(upper.FormFactor)}, []string{}},
		{"status-case", TableExportFilter{Status: "NEW"}, []string{}},
		{"combined-with-tags", TableExportFilter{Region: "区", Room: "R1", Cabinet: "A01", Category: upper.Category, FormFactor: upper.FormFactor, Tier: "TOR", Status: "new", OnCanvas: "true", KPIPreset: "new", Tags: []string{"lan"}, Keyword: "LAN"}, []string{upper.Hostname}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, _, err := e.lld.ExportTableXLSXFiltered(e.project.ID, "devices", tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			f := ioTagsOpen(t, data)
			rows, err := f.GetRows(f.GetSheetList()[0])
			if err != nil {
				t.Fatal(err)
			}
			hostnameColumn := -1
			for i, header := range rows[0] {
				if header == "设备名称" {
					hostnameColumn = i
				}
			}
			if hostnameColumn < 0 {
				t.Fatalf("missing hostname column: %v", rows[0])
			}
			names := make([]string, 0, len(rows)-1)
			for _, row := range rows[1:] {
				names = append(names, row[hostnameColumn])
			}
			sort.Strings(names)
			if !reflect.DeepEqual(names, tc.want) {
				t.Fatalf("filter=%+v names=%v want=%v", tc.filter, names, tc.want)
			}
		})
	}
}

func TestBackendIOTagsRecycleRejectsCorruptTags(t *testing.T) {
	for _, batch := range []bool{false, true} {
		t.Run(fmt.Sprintf("batch=%t", batch), func(t *testing.T) {
			e := newIOTagsFixture(t)
			a := e.device(t, "restore-first", []string{"LAN"}, "R", "")
			var batchID string
			wantDevices := 1
			if batch {
				b := e.device(t, "restore-later", []string{"Storage"}, "R", "")
				result, err := e.devices.BatchDeleteDevices(e.project.ID, []string{a.ID, b.ID})
				if err != nil {
					t.Fatal(err)
				}
				batchID = result.BatchID
				wantDevices = 2
			} else if err := e.devices.DeleteDevice(e.project.ID, a.ID); err != nil {
				t.Fatal(err)
			}
			// The batch restores rowid ASC; corrupt the later entry, after the first
			// device and its interfaces have been inserted into the transaction.
			var itemID, entityID string
			if err := e.db.QueryRow("SELECT id,entity_id FROM recycle_bin_items WHERE item_type='device' ORDER BY rowid DESC LIMIT 1").Scan(&itemID, &entityID); err != nil {
				t.Fatal(err)
			}
			payloads := func() map[string]string {
				t.Helper()
				rows, err := e.db.Query("SELECT id,payload_json FROM recycle_bin_items ORDER BY rowid")
				if err != nil {
					t.Fatal(err)
				}
				defer rows.Close()
				out := make(map[string]string)
				for rows.Next() {
					var id, payload string
					if err := rows.Scan(&id, &payload); err != nil {
						t.Fatal(err)
					}
					out[id] = payload
				}
				if err := rows.Err(); err != nil {
					t.Fatal(err)
				}
				return out
			}
			restore := func() (*model.RestoreRecycleResult, error) {
				if batch {
					return e.backups.RestoreRecycleBatch(e.project.ID, batchID)
				}
				return e.backups.RestoreRecycleBinItem(e.project.ID, itemID)
			}
			for _, raw := range []string{"null", "[null]", `["LAN",null]`, "[1]", `["LAN",1]`, `"LAN"`, "{}"} {
				if _, err := e.db.Exec("UPDATE recycle_bin_items SET payload_json=json_set(payload_json,'$.device.tags',json(?)) WHERE id=?", raw, itemID); err != nil {
					t.Fatal(err)
				}
				before := payloads()
				if _, err := restore(); err == nil || !strings.Contains(err.Error(), "标签") {
					t.Fatalf("restored corrupt tags=%s, err=%v", raw, err)
				}
				if after := payloads(); !reflect.DeepEqual(after, before) || len(after) != wantDevices {
					t.Fatalf("corrupt restore changed recycle items: before=%v after=%v", before, after)
				}
				for _, table := range []string{"project_devices", "device_interfaces"} {
					var count int
					if err := e.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
						t.Fatalf("corrupt tags=%s leaked %s rows=%d err=%v", raw, table, count, err)
					}
				}
			}
			// A repaired snapshot remains retryable after every rejected transaction.
			if _, err := e.db.Exec("UPDATE recycle_bin_items SET payload_json=json_set(payload_json,'$.device.tags',json('[]')) WHERE id=?", itemID); err != nil {
				t.Fatal(err)
			}
			result, err := restore()
			if err != nil || result.RestoredDevices != wantDevices {
				t.Fatalf("repaired restore=%+v err=%v", result, err)
			}
			ioTagsAssertStored(t, e, entityID, []string{})
			if len(payloads()) != 0 {
				t.Fatal("successful repair left recycle items")
			}
		})
	}
}

func TestBackendIOTagsRecycleSingleBatchLegacyAndBackupDiff(t *testing.T) {
	e := newIOTagsFixture(t)
	a := e.device(t, "restore-a", []string{"生产网", "Storage"}, "R", "")
	b := e.device(t, "restore-b", []string{"管理网"}, "R", "")
	if err := e.devices.DeleteDevice(e.project.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	items, err := e.backups.ListRecycleBin(e.project.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%v err=%v", items, err)
	}
	if _, err := e.backups.RestoreRecycleBinItem(e.project.ID, items[0].ID); err != nil {
		t.Fatal(err)
	}
	ioTagsAssertStored(t, e, a.ID, a.Tags)
	batch, err := e.devices.BatchDeleteDevices(e.project.ID, []string{a.ID, b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.backups.RestoreRecycleBatch(e.project.ID, batch.BatchID); err != nil {
		t.Fatal(err)
	}
	ioTagsAssertStored(t, e, a.ID, a.Tags)
	ioTagsAssertStored(t, e, b.ID, b.Tags)
	if err := e.devices.DeleteDevice(e.project.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	items, err = e.backups.ListRecycleBin(e.project.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("legacy items=%v err=%v", items, err)
	}
	if _, err := e.db.Exec("UPDATE recycle_bin_items SET payload_json=json_remove(payload_json,'$.device.tags') WHERE id=?", items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.backups.RestoreRecycleBinItem(e.project.ID, items[0].ID); err != nil {
		t.Fatal(err)
	}
	ioTagsAssertStored(t, e, b.ID, []string{})
	backup, err := e.backups.CreateBackup(e.project.ID, "tags-v7")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec("UPDATE project_devices SET tags_json=? WHERE id=?", `["新网","管理网"]`, a.ID); err != nil {
		t.Fatal(err)
	}
	diff := NewDesignDiffService(e.manager, e.projects, e.backups)
	report, err := diff.CompareSnapshots(e.project.ID, backup.ID, "current")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range report.DeviceDiffs {
		for _, change := range d.Changes {
			if change.Field == "tags" && change.Label == "标签" && change.Before == "生产网、Storage" && change.After == "新网、管理网" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("missing Chinese tag diff: %+v", report)
	}
	data, _, err := diff.ExportDesignDiffXLSX(e.project.ID, backup.ID, "current")
	if err != nil {
		t.Fatal(err)
	}
	f := ioTagsOpen(t, data)
	rows, err := f.GetRows("2.设备变更明细")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fmt.Sprint(rows), "标签") {
		t.Fatalf("tag diff missing from Excel: %v", rows)
	}
	// Simulate a historical v6 backup and ensure read-only diff probes its columns.
	path, err := e.backups.ResolveBackupPath(e.project.ID, backup.ID)
	if err != nil {
		t.Fatal(err)
	}
	old, err := database.OpenExistingSQLite(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec("ALTER TABLE project_devices DROP COLUMN tags_json"); err != nil {
		old.Close()
		t.Fatal(err)
	}
	if _, err := old.Exec("PRAGMA user_version=6"); err != nil {
		old.Close()
		t.Fatal(err)
	}
	old.Close()
	devs, _, err := loadSnapshotState(path)
	if err != nil || devs[a.Hostname].Tags != "" {
		t.Fatalf("v6 load=%v err=%v", devs, err)
	}
	report, err = diff.CompareSnapshots(e.project.ID, backup.ID, "current")
	if err != nil || report.ModifiedDevices < 1 {
		t.Fatalf("v6 diff=%+v err=%v", report, err)
	}
	old, err = database.OpenExistingSQLite(path, true)
	if err != nil {
		t.Fatal(err)
	}
	var version int
	err = old.QueryRow("PRAGMA user_version").Scan(&version)
	old.Close()
	if err != nil || version != 6 {
		t.Fatalf("diff migrated historical backup: v%d err=%v", version, err)
	}
}

func TestBackendIOTagsPunctuationRoundTrip(t *testing.T) {
	e := newIOTagsFixture(t)
	tags := []string{"研发,办公", "顿、号", "清空", "-", "[xx]", "中；文", "A|B", "全，角", "semi;colon"}
	d := e.device(t, "punctuation", tags, "R", "")
	cell := formatExcelDeviceTags(d.Tags)
	got, supplied, err := parseExcelDeviceTags(cell)
	if err != nil || !supplied || !strings.HasPrefix(cell, "[") || !reflect.DeepEqual(got, d.Tags) {
		t.Fatalf("punctuation format=%q parsed=%q supplied=%v err=%v", cell, got, supplied, err)
	}
	for _, raw := range []string{"[null]", "[1]", `["ok",null]`, "[xx]"} {
		if _, _, err := parseExcelDeviceTags(raw); err == nil {
			t.Errorf("accepted malformed JSON tags %q", raw)
		}
	}
	got, supplied, err = parseExcelDeviceTags("[]")
	if err != nil || !supplied || got == nil || len(got) != 0 {
		t.Fatalf("JSON explicit clear=%v %v %v", got, supplied, err)
	}
	for _, tag := range []string{"清空", "-", "[xx]", "a,b", "a、b"} {
		formatted := formatExcelDeviceTags([]string{tag})
		got, _, err := parseExcelDeviceTags(formatted)
		if err != nil || !reflect.DeepEqual(got, []string{tag}) {
			t.Errorf("single special tag %q -> %q -> %q err=%v", tag, formatted, got, err)
		}
	}
	for _, full := range []bool{true, false} {
		var data []byte
		if full {
			data, _, err = e.lld.GenerateLLDWorkbook(e.project.ID, LLDExportOptions{})
		} else {
			data, _, err = e.lld.ExportTableXLSXFiltered(e.project.ID, "devices", TableExportFilter{Tags: []string{"研发,办公"}})
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.db.Exec("UPDATE project_devices SET tags_json='[]' WHERE id=?", d.ID); err != nil {
			t.Fatal(err)
		}
		preview, err := e.excel.PreviewDevicesExcel(e.project.ID, data)
		if err != nil || !preview.CanImport || preview.UpdateCount != 1 || !reflect.DeepEqual(preview.Rows[0].Tags, tags) {
			t.Fatalf("full=%v punctuation preview=%+v err=%v", full, preview, err)
		}
		report, err := e.excel.ImportDevicesExcel(e.project.ID, data)
		if err != nil || report.UpdatedCount != 1 || len(report.RowErrors) > 0 {
			t.Fatalf("full=%v punctuation import=%+v err=%v", full, report, err)
		}
		ioTagsAssertStored(t, e, d.ID, tags)
	}
}

func TestBackendIOTagsDiffDistinguishesArrayFromPunctuation(t *testing.T) {
	e := newIOTagsFixture(t)
	d := e.device(t, "diff-punctuation", []string{"A", "B"}, "R", "")
	backup, err := e.backups.CreateBackup(e.project.ID, "diff-array")
	if err != nil {
		t.Fatal(err)
	}
	diff := NewDesignDiffService(e.manager, e.projects, e.backups)
	if _, err := e.db.Exec("UPDATE project_devices SET tags_json=? WHERE id=?", `[ "A", "B" ]`, d.ID); err != nil {
		t.Fatal(err)
	}
	report, err := diff.CompareSnapshots(e.project.ID, backup.ID, "current")
	if err != nil || report.ModifiedDevices != 0 {
		t.Fatalf("JSON whitespace generated diff: %+v %v", report, err)
	}
	if _, err := e.db.Exec("UPDATE project_devices SET tags_json=? WHERE id=?", `["A、B"]`, d.ID); err != nil {
		t.Fatal(err)
	}
	report, err = diff.CompareSnapshots(e.project.ID, backup.ID, "current")
	if err != nil || report.ModifiedDevices != 1 || len(report.DeviceDiffs) != 1 || len(report.DeviceDiffs[0].Changes) != 1 {
		t.Fatalf("array collision diff=%+v err=%v", report, err)
	}
	change := report.DeviceDiffs[0].Changes[0]
	if change.Field != "tags" || change.Label != "标签" || change.Before != "A、B" || change.After != `["A、B"]` {
		t.Fatalf("ambiguous tag diff display=%+v", change)
	}
}

func TestBackendIOTagsStarterOverlappingSubnets(t *testing.T) {
	e := newIOTagsFixture(t)
	starters := NewStarterTemplateService(e.projects, e.devices, e.links, e.center)
	p, err := starters.CreateProjectFromStarter("dc_spine_leaf", &model.ProjectRegistry{Name: "标签示例"})
	if err != nil {
		t.Fatal(err)
	}
	devices, err := e.devices.ListDevices(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"SPINE-01": {"生产网", "存储网", "管理网"}, "LEAF-01": {"生产网", "管理网"}, "LEAF-03": {"存储网", "管理网"}}
	for _, d := range devices {
		if tags, ok := want[d.Hostname]; ok && !reflect.DeepEqual(d.Tags, tags) {
			t.Errorf("%s tags=%v want=%v", d.Hostname, d.Tags, tags)
		}
	}
}
