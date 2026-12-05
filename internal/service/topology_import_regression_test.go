package service

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

type topologyImportAuditEnv struct {
	global, db *sql.DB
	projectID  string
	manager    *database.ProjectDBManager
	center     *DeviceCenterService
	projects   *ProjectService
	devices    *DeviceService
	links      *LinkService
	topology   *TopologyPlanService
	excel      *ExcelImportService
}

// Schema-only fixtures avoid paying for the complete built-in catalog in every regression.
func newTopologyImportAuditEnv(t *testing.T) *topologyImportAuditEnv {
	t.Helper()
	root := t.TempDir()
	globalPath := filepath.Join(root, "global.db")
	global, err := sql.Open("sqlite", globalPath)
	if err != nil {
		t.Fatal(err)
	}
	global.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = global.Close() })
	if err := database.MigrateGlobalDB(global, globalPath); err != nil {
		t.Fatal(err)
	}
	projectDir := filepath.Join(root, "projects")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatal(err)
	}
	manager := database.NewProjectDBManager(global, projectDir)
	t.Cleanup(func() { _ = manager.CloseAll() })
	center := NewDeviceCenterService(global)
	projects := NewProjectService(global, manager, center, projectDir)
	project, err := projects.CreateProject(&model.ProjectRegistry{Name: "topology-import-audit"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := manager.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	e := &topologyImportAuditEnv{global: global, db: db, projectID: project.ID, manager: manager, center: center, projects: projects}
	e.devices = NewDeviceService(manager, center)
	e.links = NewLinkService(manager, center)
	e.topology = NewTopologyPlanService(manager, center)
	e.topology.SetBackupService(NewBackupService(global, manager, filepath.Join(root, "backups")))
	e.excel = NewExcelImportService(manager, center)
	// The schema-only catalog must register the capability referenced by AuditModel.
	e.exec(t, global, `INSERT INTO interface_type_dict(code,name,connector,default_rate,supported_rates_json,port_role,default_prefix,allowed_parts_json)
		VALUES('ETH_RJ45_1G','Audit RJ45 1G','RJ45','1G',?,'service','p','[]')`, `["1G"]`)
	e.exec(t, global, "INSERT INTO device_templates(id, category, model, port_groups_json) VALUES('test-model','Switch','AuditModel', ?)", auditImportPortGroups(t, "p", 2))
	if _, err := e.center.GetTemplate("test-model"); err != nil {
		t.Fatalf("audit fixture must be a valid registered template: %v", err)
	}
	return e
}

func auditImportPortGroups(t *testing.T, prefix string, count int) string {
	t.Helper()
	b, err := json.Marshal([]model.PortGroupDef{{InterfaceSpecCode: "ETH_RJ45_1G", Connector: "RJ45", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: prefix, StartIndex: 1, Count: count, PortRole: "service"}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (e *topologyImportAuditEnv) exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func (e *topologyImportAuditEnv) addDevice(t *testing.T, id string) {
	t.Helper()
	e.exec(t, e.db, "INSERT INTO project_devices(id,hostname,category,model,region,room,cabinet) VALUES(?,?,'Switch','AuditModel','R','room',?)", id, id, id)
	e.exec(t, e.db, "INSERT INTO device_interfaces(id,device_id,port_name,connector,port_rate,supported_rates_json) VALUES(?,?, 'p1','RJ45','1G',?)", "p"+id, id, `["1G"]`)
}

func (e *topologyImportAuditEnv) addLink(t *testing.T, id, src, dst, remark string) {
	t.Helper()
	e.exec(t, e.db, "INSERT INTO project_links(id,src_device_id,src_interface_id,dst_device_id,dst_interface_id,part_category,fiber_type,remark,created_at) VALUES(?,?,?,?,?,'rj45_cable','Cat6',?,'original-time')", id, src, "p"+src, dst, "p"+dst, remark)
	e.exec(t, e.db, "UPDATE device_interfaces SET occupied_link_id=? WHERE id IN (?,?)", id, "p"+src, "p"+dst)
}

func auditImportWorkbook(t *testing.T, sheet string, headers []string, rows ...[]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		t.Fatal(err)
	}
	header := make([]any, len(headers))
	for i, h := range headers {
		header[i] = h
	}
	if err := f.SetSheetRow(sheet, "A1", &header); err != nil {
		t.Fatal(err)
	}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := f.SetSheetRow(sheet, cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func auditTopologyWorkbook(t *testing.T, category, fiber, remark string) []byte {
	return auditImportWorkbook(t, "物理连线规划表", []string{"源设备名称", "源接口", "目的设备名称", "目的接口", "部件类别", "光纤/线缆类型", "备注"}, []any{"a", "p1", "b", "p1", category, fiber, remark})
}

func auditDeviceWorkbook(t *testing.T, rows ...[]any) []byte {
	return auditImportWorkbook(t, "设备清单", []string{"设备名称", "设备型号", "区域", "机房", "机柜", "起始U位", "占用U高"}, rows...)
}

func auditImportCount(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTopologyImportAuditMediaErrorsBlockAndRollback(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	e.addDevice(t, "a")
	e.addDevice(t, "b")
	e.addLink(t, "original", "a", "b", "keep")
	data := auditTopologyWorkbook(t, "DAC高速铜缆", "100G DAC", "[人工确认] 随意填写")
	opts := model.TopologyRestoreOptions{ReplaceExistingLinks: true}
	preview, err := e.topology.PreviewTopologyFromExcel(e.projectID, data, opts)
	if err != nil {
		t.Fatal(err)
	}
	if preview.CanRestore || len(preview.RowIssues) == 0 || preview.RowIssues[0].IssueType != "media_incompatible" {
		t.Fatalf("media error was not blocking: %+v", preview)
	}
	result, err := e.topology.RestoreTopologyFromExcel(e.projectID, data, opts)
	if err == nil || result == nil || result.Preview.CanRestore {
		t.Fatalf("restore accepted invalid media: %+v %v", result, err)
	}
	var remark, occupied string
	if err := e.db.QueryRow("SELECT remark FROM project_links WHERE id='original'").Scan(&remark); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow("SELECT occupied_link_id FROM device_interfaces WHERE id='pa'").Scan(&occupied); err != nil {
		t.Fatal(err)
	}
	if remark != "keep" || occupied != "original" {
		t.Fatalf("failed restore changed existing state: %q %q", remark, occupied)
	}
}

func TestTopologyImportAuditReplacePreservesIDsAndConfirmations(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	for _, id := range []string{"a", "b", "c", "d"} {
		e.addDevice(t, id)
	}
	e.addLink(t, "stable", "a", "b", "old user note | [人工确认] historical issue；another issue")
	e.addLink(t, "omitted", "c", "d", "remove")
	data := auditTopologyWorkbook(t, "内置电口+网线", "Cat6", "new user note")
	opts := model.TopologyRestoreOptions{ReplaceExistingLinks: true}
	var lastRemark string
	for i := 0; i < 2; i++ {
		result, err := e.topology.RestoreTopologyFromExcel(e.projectID, data, opts)
		if err != nil {
			t.Fatal(err)
		}
		if result.CreatedLinks != 0 || result.UpdatedLinks != 1 {
			t.Fatalf("replacement counts: %+v", result)
		}
		var id, remark, created string
		if err := e.db.QueryRow("SELECT id,remark,created_at FROM project_links").Scan(&id, &remark, &created); err != nil {
			t.Fatal(err)
		}
		if id != "stable" || created != "original-time" || !strings.Contains(remark, "new user note") || !strings.Contains(remark, "[人工确认] historical issue") || !strings.Contains(remark, "another issue") {
			t.Fatalf("identity/confirmation lost: %q %q %q", id, remark, created)
		}
		if i > 0 && remark != lastRemark {
			t.Fatalf("non-idempotent remark: %q -> %q", lastRemark, remark)
		}
		lastRemark = remark
	}
	if n := auditImportCount(t, e.db, "project_links"); n != 1 {
		t.Fatalf("omitted link retained: %d", n)
	}
	var occupied sql.NullString
	if err := e.db.QueryRow("SELECT occupied_link_id FROM device_interfaces WHERE id='pc'").Scan(&occupied); err != nil {
		t.Fatal(err)
	}
	if occupied.Valid {
		t.Fatalf("omitted endpoint remains occupied: %v", occupied)
	}
	// Reimporting an exported multi-error confirmation must not duplicate tokens.
	if got := preserveTopologyRemark(lastRemark, lastRemark); got != lastRemark {
		t.Fatalf("remark duplicated: %q", got)
	}
}

func TestTopologyImportAuditRevalidatesAfterPreview(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	for _, id := range []string{"a", "b", "c"} {
		e.addDevice(t, id)
	}
	data := auditTopologyWorkbook(t, "内置电口+网线", "Cat6", "")
	preview, err := e.topology.PreviewTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{})
	if err != nil || !preview.CanRestore {
		t.Fatalf("initial preview: %+v %v", preview, err)
	}
	e.addLink(t, "concurrent", "a", "c", "")
	result, err := e.topology.RestoreTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{})
	if err == nil || result == nil || result.Preview.CanRestore {
		t.Fatalf("stale preview accepted: %+v %v", result, err)
	}
	if n := auditImportCount(t, e.db, "project_links"); n != 1 {
		t.Fatalf("stale restore mutated links: %d", n)
	}
}

func TestTopologyImportAuditInvalidSupportedRatesRejectsPreviewAndRestore(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	for _, id := range []string{"a", "b", "c"} {
		e.addDevice(t, id)
	}
	e.addLink(t, "kept", "a", "c", "original remark")
	e.exec(t, e.db, "UPDATE device_interfaces SET supported_rates_json='[invalid JSON' WHERE id='pa'")
	data := auditTopologyWorkbook(t, "内置电口+网线", "Cat6", "")

	for _, run := range []struct {
		name string
		call func() error
	}{
		{name: "preview", call: func() error {
			_, err := e.topology.PreviewTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{ReplaceExistingLinks: true})
			return err
		}},
		{name: "restore", call: func() error {
			_, err := e.topology.RestoreTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{ReplaceExistingLinks: true})
			return err
		}},
	} {
		t.Run(run.name, func(t *testing.T) {
			err := run.call()
			if err == nil {
				t.Fatal("corrupt supported rates were silently accepted")
			}
			for _, want := range []string{"设备 [a]", "id=a", "接口 [p1]", "id=pa", "supported_rates_json"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q lacks context %q", err, want)
				}
			}
			if n := auditImportCount(t, e.db, "project_links"); n != 1 {
				t.Fatalf("failed topology operation changed existing link count: %d", n)
			}
			var id, remark, occupied string
			if err := e.db.QueryRow("SELECT id, remark FROM project_links WHERE id='kept'").Scan(&id, &remark); err != nil {
				t.Fatal(err)
			}
			if err := e.db.QueryRow("SELECT occupied_link_id FROM device_interfaces WHERE id='pa'").Scan(&occupied); err != nil {
				t.Fatal(err)
			}
			if id != "kept" || remark != "original remark" || occupied != "kept" {
				t.Fatalf("failed topology operation mutated prior state: id=%q remark=%q occupied=%q", id, remark, occupied)
			}
		})
	}
}

func TestTopologyImportAuditReplaceWriteFailureRollsBack(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	for _, id := range []string{"a", "b", "c", "d"} {
		e.addDevice(t, id)
	}
	e.addLink(t, "stable", "a", "b", "original")
	e.addLink(t, "omitted", "c", "d", "")
	e.exec(t, e.db, "CREATE TRIGGER reject_topology_update BEFORE UPDATE ON project_links BEGIN SELECT RAISE(ABORT,'injected topology write failure'); END")
	_, err := e.topology.RestoreTopologyFromExcel(e.projectID, auditTopologyWorkbook(t, "内置电口+网线", "Cat6", "new"), model.TopologyRestoreOptions{ReplaceExistingLinks: true})
	if err == nil || !strings.Contains(err.Error(), "injected topology") {
		t.Fatalf("expected write failure: %v", err)
	}
	if n := auditImportCount(t, e.db, "project_links"); n != 2 {
		t.Fatalf("failed replacement deleted links: %d", n)
	}
	var occupied, remark string
	if err := e.db.QueryRow("SELECT occupied_link_id FROM device_interfaces WHERE id='pc'").Scan(&occupied); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow("SELECT remark FROM project_links WHERE id='stable'").Scan(&remark); err != nil {
		t.Fatal(err)
	}
	if occupied != "omitted" || remark != "original" {
		t.Fatalf("rollback incomplete: %q %q", occupied, remark)
	}
}

func TestTopologyImportAuditExcelPreviewAndCommitUseSameUValidation(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	for _, tc := range []struct{ name, room, cabinet string }{{"missing-room", "", "cab"}, {"missing-cabinet", "room", ""}} {
		t.Run(tc.name, func(t *testing.T) {
			data := auditDeviceWorkbook(t, []any{tc.name, "AuditModel", "R", tc.room, tc.cabinet, "10", "1"})
			preview, err := e.excel.PreviewDevicesExcel(e.projectID, data)
			if err != nil {
				t.Fatal(err)
			}
			if preview.CanImport || preview.ErrorCount != 1 || preview.UConflictCount != 0 {
				t.Fatalf("preflight bypassed missing location or counted it as a conflict: %+v", preview)
			}
			report, err := e.excel.ImportDevicesExcel(e.projectID, data)
			if err != nil {
				t.Fatal(err)
			}
			if report.CreatedCount != 0 || report.UConflictCount != 0 || !reflect.DeepEqual(preview.RowErrors, report.RowErrors) {
				t.Fatalf("preview/commit mismatch: %+v %+v", preview, report)
			}
		})
	}
	if n := auditImportCount(t, e.db, "project_devices"); n != 0 {
		t.Fatalf("invalid rows persisted: %d", n)
	}
	data := auditDeviceWorkbook(t, []any{"new", "AuditModel", "R", "room", "new-cab", "10", "1"}, []any{"NEW", "", "R", "room", "other-cab", "11", "1"})
	preview, err := e.excel.PreviewDevicesExcel(e.projectID, data)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.CanImport || preview.CreateCount != 1 || preview.UpdateCount != 1 {
		t.Fatalf("upsert preview differs from import: %+v", preview)
	}
	if n := auditImportCount(t, e.db, "project_devices"); n != 0 {
		t.Fatalf("preview persisted devices: %d", n)
	}
	if n := auditImportCount(t, e.db, "project_cabinets"); n != 0 {
		t.Fatalf("preview persisted cabinets: %d", n)
	}
	report, err := e.excel.ImportDevicesExcel(e.projectID, data)
	if err != nil || report.CreatedCount != 1 || report.UpdatedCount != 1 || len(report.RowErrors) != 0 {
		t.Fatalf("upsert import: %+v %v", report, err)
	}
}

func TestTopologyImportAuditExcelConflictCountExcludesHistory(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	for _, id := range []string{"a", "b"} {
		e.addDevice(t, id)
	}
	e.exec(t, e.db, "UPDATE project_devices SET cabinet='old-conflict',u_start=1")
	data := auditDeviceWorkbook(t, []any{"fresh", "AuditModel", "R", "room", "clean-cab", "5", "1"})
	preview, err := e.excel.PreviewDevicesExcel(e.projectID, data)
	if err != nil || !preview.CanImport || preview.UConflictCount != 0 {
		t.Fatalf("historic conflict poisoned preview: %+v %v", preview, err)
	}
	report, err := e.excel.ImportDevicesExcel(e.projectID, data)
	if err != nil || report.UConflictCount != 0 || report.CreatedCount != 1 {
		t.Fatalf("historic conflict poisoned report: %+v %v", report, err)
	}
}

func TestTopologyImportAuditExcelRowWriteFailureIsAtomic(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	e.exec(t, e.db, "CREATE TRIGGER reject_excel_port BEFORE INSERT ON device_interfaces BEGIN SELECT RAISE(ABORT,'injected port failure'); END")
	data := auditDeviceWorkbook(t, []any{"failed", "AuditModel", "R", "room", "new-cab", "5", "1"})
	preview, err := e.excel.PreviewDevicesExcel(e.projectID, data)
	if err != nil || preview.CanImport || preview.ErrorCount != 1 {
		t.Fatalf("failed preview: %+v %v", preview, err)
	}
	report, err := e.excel.ImportDevicesExcel(e.projectID, data)
	if err != nil || report.CreatedCount != 0 || report.AutoPlacedCount != 0 || len(report.RowErrors) != 1 {
		t.Fatalf("failed import: %+v %v", report, err)
	}
	if !reflect.DeepEqual(preview.RowErrors, report.RowErrors) {
		t.Fatalf("write errors differ: %v %v", preview.RowErrors, report.RowErrors)
	}
	for _, table := range []string{"project_devices", "device_interfaces", "project_cabinets"} {
		if n := auditImportCount(t, e.db, table); n != 0 {
			t.Fatalf("failed row left %s: %d", table, n)
		}
	}
}

func TestTopologyImportAuditExcelSubmitRechecksRackAfterPreview(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	data := auditDeviceWorkbook(t, []any{"fresh", "AuditModel", "R", "room", "rack", "5", "1"})
	preview, err := e.excel.PreviewDevicesExcel(e.projectID, data)
	if err != nil || !preview.CanImport {
		t.Fatalf("initial preview: %+v %v", preview, err)
	}
	e.addDevice(t, "concurrent")
	e.exec(t, e.db, "UPDATE project_devices SET cabinet='rack',u_start=5 WHERE id='concurrent'")
	report, err := e.excel.ImportDevicesExcel(e.projectID, data)
	if err != nil || report.CreatedCount != 0 || report.UConflictCount != 1 {
		t.Fatalf("stale Excel preview accepted: %+v %v", report, err)
	}
}

func TestTopologyImportAuditOversizeReportsFileSize(t *testing.T) {
	data := bytes.Repeat([]byte{0}, maxExcelFileBytes+1)
	if err := validateExcelFileSize(data[:maxExcelFileBytes]); err != nil {
		t.Fatal(err)
	}
	s := &ExcelImportService{}
	for _, call := range []func() error{
		func() error { _, err := s.ImportDevicesExcel("", data); return err },
		func() error { _, err := s.PreviewDevicesExcel("", data); return err },
		func() error {
			_, err := buildAndValidateTopologyPlan(nil, data, model.TopologyRestoreOptions{}, nil, nil, nil, nil)
			return err
		},
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "32MB") || !strings.Contains(err.Error(), "过大") {
			t.Fatalf("oversize reported as parse error: %v", err)
		}
	}
}

func TestTopologyImportAuditStarterMissingInterfaceFailsAndCleansProject(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	for _, id := range []string{"builtin_fw_8ge_4x", "builtin_sw_48ge_4x", "builtin_sw_24ge_4x", "builtin_srv_2u_port1_9"} {
		e.exec(t, e.global, "INSERT INTO device_templates(id,category,model,port_groups_json) VALUES(?,'Switch',?,?)", id, id, auditImportPortGroups(t, "wrong-port", 2))
		if _, err := e.center.GetTemplate(id); err != nil {
			t.Fatalf("starter fixture must be a valid template before testing missing interfaces: %v", err)
		}
	}
	before := auditImportCount(t, e.global, "projects_registry")
	starter := NewStarterTemplateService(e.projects, e.devices, e.links, e.center)
	project, err := starter.CreateProjectFromStarter("smb_stack", &model.ProjectRegistry{Name: "must-not-survive"})
	if err == nil || project != nil || !strings.Contains(err.Error(), "接口不存在") {
		t.Fatalf("starter silently skipped link: %+v %v", project, err)
	}
	if after := auditImportCount(t, e.global, "projects_registry"); after != before {
		t.Fatalf("failed starter left registered project: before=%d after=%d", before, after)
	}
}
