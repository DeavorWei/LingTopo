package service

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func TestTopologyImportRecoveryExcelCabinetFailureWithoutUIsAtomic(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	e.addDevice(t, "existing")
	e.exec(t, e.db, "CREATE TRIGGER reject_import_cabinet BEFORE INSERT ON project_cabinets BEGIN SELECT RAISE(ABORT,'injected cabinet failure'); END")
	data := auditDeviceWorkbook(t,
		[]any{"existing", "", "R", "room", "blocked", "", "1"},
		[]any{"fresh", "AuditModel", "R", "room", "blocked", "", "1"})
	preview, err := e.excel.PreviewDevicesExcel(e.projectID, data)
	if err != nil || preview.CanImport || preview.ErrorCount != 2 || preview.CreateCount != 0 || preview.UpdateCount != 0 || preview.UConflictCount != 0 {
		t.Fatalf("cabinet failure preview: %+v err=%v", preview, err)
	}
	report, err := e.excel.ImportDevicesExcel(e.projectID, data)
	if err != nil || report.CreatedCount != 0 || report.UpdatedCount != 0 || report.UConflictCount != 0 || !reflect.DeepEqual(preview.RowErrors, report.RowErrors) {
		t.Fatalf("cabinet failure commit: %+v err=%v", report, err)
	}
	if len(report.RowErrors) != 2 || !strings.Contains(strings.Join(report.RowErrors, ";"), "injected cabinet failure") {
		t.Fatalf("cabinet failure lost diagnostics: %+v", report)
	}
	var cabinet string
	if err := e.db.QueryRow("SELECT cabinet FROM project_devices WHERE id='existing'").Scan(&cabinet); err != nil {
		t.Fatal(err)
	}
	if cabinet != "existing" || auditImportCount(t, e.db, "project_devices") != 1 || auditImportCount(t, e.db, "project_cabinets") != 0 {
		t.Fatalf("failed rows changed devices/cabinets: cabinet=%q", cabinet)
	}
}

func TestTopologyImportRecoveryExcelLinkRecalculationFailureRollsBackRow(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	e.addDevice(t, "a")
	e.addDevice(t, "b")
	e.addLink(t, "link", "a", "b", "original")
	e.exec(t, e.db, "CREATE TRIGGER reject_import_recalculate BEFORE UPDATE ON project_links BEGIN SELECT RAISE(ABORT,'injected recalculate failure'); END")
	data := auditDeviceWorkbook(t, []any{"a", "", "R", "new-room", "new-cab", "", "1"})
	preview, err := e.excel.PreviewDevicesExcel(e.projectID, data)
	if err != nil || preview.CanImport || preview.ErrorCount != 1 || preview.UpdateCount != 0 || preview.CreateCount != 0 {
		t.Fatalf("recalculation failure preview: %+v err=%v", preview, err)
	}
	report, err := e.excel.ImportDevicesExcel(e.projectID, data)
	if err != nil || report.UpdatedCount != 0 || len(report.RowErrors) != 1 || !reflect.DeepEqual(preview.RowErrors, report.RowErrors) || !strings.Contains(report.RowErrors[0], "injected recalculate failure") {
		t.Fatalf("recalculation failure commit: %+v err=%v", report, err)
	}
	var room, cabinet string
	if err := e.db.QueryRow("SELECT room,cabinet FROM project_devices WHERE id='a'").Scan(&room, &cabinet); err != nil {
		t.Fatal(err)
	}
	if room != "room" || cabinet != "a" || auditImportCount(t, e.db, "project_cabinets") != 0 || auditImportCount(t, e.db, "project_links") != 1 {
		t.Fatalf("failed recalculation left partial row: room=%q cabinet=%q", room, cabinet)
	}
}

func TestTopologyImportRecoveryExcelHeaderDoesNotUseTitleRowAliases(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	data := auditImportWorkbook(t, "设备清单", []string{"设备型号"}, []any{"设备名称", "管理IP"}, []any{"AuditModel", "10.0.0.1"})
	preview, err := e.excel.PreviewDevicesExcel(e.projectID, data)
	if err != nil || preview.CanImport || preview.ErrorCount != 1 || preview.CreateCount != 0 || !strings.Contains(strings.Join(preview.RowErrors, ";"), "未填写 [设备型号]") {
		t.Fatalf("title row polluted header mapping: %+v err=%v", preview, err)
	}
	report, err := e.excel.ImportDevicesExcel(e.projectID, data)
	if err != nil || report.CreatedCount != 0 || !reflect.DeepEqual(preview.RowErrors, report.RowErrors) || auditImportCount(t, e.db, "project_devices") != 0 {
		t.Fatalf("title row created a spurious device: %+v err=%v", report, err)
	}
}

func TestTopologyImportRecoveryExcelFailedRowsAreNotPreviewSuccessCounts(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	e.addDevice(t, "existing")
	data := auditDeviceWorkbook(t,
		[]any{"existing", "", "R", "", "", "10", "1"},
		[]any{"fresh", "AuditModel", "R", "", "", "10", "1"},
		[]any{"valid", "AuditModel", "R", "room", "cab", "1", "1"})
	preview, err := e.excel.PreviewDevicesExcel(e.projectID, data)
	if err != nil || preview.CreateCount != 1 || preview.UpdateCount != 0 || preview.ErrorCount != 2 || preview.UConflictCount != 0 {
		t.Fatalf("failed rows inflated preview counts: %+v err=%v", preview, err)
	}
	report, err := e.excel.ImportDevicesExcel(e.projectID, data)
	if err != nil || report.CreatedCount != preview.CreateCount || report.UpdatedCount != preview.UpdateCount || !reflect.DeepEqual(preview.RowErrors, report.RowErrors) {
		t.Fatalf("success counts differ between preview and commit: preview=%+v commit=%+v err=%v", preview, report, err)
	}
}

func TestTopologyImportRecoveryUploadedConfirmationCannotBecomeAuthorization(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "new", true: "existing"}[existing], func(t *testing.T) {
			e := newTopologyImportAuditEnv(t)
			e.addDevice(t, "a")
			e.addDevice(t, "b")
			if existing {
				e.addLink(t, "stable", "a", "b", "original user note")
			}
			const futureError = "内置电口网线方案要求两端均具备 RJ45 接口（当前: SFP+ ↔ RJ45）"
			data := auditTopologyWorkbook(t, "内置电口+网线", "Cat6", "imported user note | [人工确认] "+futureError)
			if _, err := e.topology.RestoreTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{ReplaceExistingLinks: true}); err != nil {
				t.Fatal(err)
			}
			var remark string
			if err := e.db.QueryRow("SELECT remark FROM project_links").Scan(&remark); err != nil {
				t.Fatal(err)
			}
			if matchManualConfirm(parseManualConfirmedNotes(remark), futureError) || !strings.Contains(remark, "imported user note") {
				t.Fatalf("uploaded text minted a persisted authorization: %q", remark)
			}
			e.exec(t, e.db, "UPDATE device_interfaces SET connector='SFP+' WHERE id='pa'")
			preview, err := e.topology.PreviewTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{ReplaceExistingLinks: true})
			if err != nil || preview.CanRestore || len(preview.RowIssues) == 0 {
				t.Fatalf("uploaded confirmation bypassed a later media error: %+v err=%v", preview, err)
			}
		})
	}
}

func TestTopologyImportRecoveryChangedMediaDoesNotInheritAuthorization(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	e.addDevice(t, "a")
	e.addDevice(t, "b")
	const futureError = "内置电口网线方案要求两端均具备 RJ45 接口（当前: SFP+ ↔ RJ45）"
	e.addLink(t, "stable", "a", "b", "existing user note | [人工确认] "+futureError)
	data := auditTopologyWorkbook(t, "内置电口+网线", "Cat6A", "")
	if _, err := e.topology.RestoreTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{ReplaceExistingLinks: true}); err != nil {
		t.Fatal(err)
	}
	var remark string
	if err := e.db.QueryRow("SELECT remark FROM project_links WHERE id='stable'").Scan(&remark); err != nil {
		t.Fatal(err)
	}
	if matchManualConfirm(parseManualConfirmedNotes(remark), futureError) || !strings.Contains(remark, "existing user note") || !strings.Contains(remark, futureError) {
		t.Fatalf("media replacement inherited confirmation or lost human note: %q", remark)
	}
	e.exec(t, e.db, "UPDATE device_interfaces SET connector='SFP+' WHERE id='pa'")
	preview, err := e.topology.PreviewTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{ReplaceExistingLinks: true})
	if err != nil || preview.CanRestore || len(preview.RowIssues) == 0 {
		t.Fatalf("old media confirmation authorized replacement media: %+v err=%v", preview, err)
	}
}

func TestTopologyImportRecoveryStoredConfirmationRemainsValidAndIdempotent(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	e.addDevice(t, "a")
	e.addDevice(t, "b")
	const confirmedError = "RJ45 电口不支持插接 DAC/AOC/专用堆叠线缆"
	const originalRemark = "human note | [人工确认] " + confirmedError
	e.addLink(t, "stable", "a", "b", originalRemark)
	if _, err := e.links.UpdateLink(e.projectID, "stable", CreateLinkInput{
		PartCategory: "dac", FiberType: "DAC", Remark: originalRemark, ForceOverride: true,
	}); err != nil {
		t.Fatal(err)
	}
	originalEvidence, err := LoadLinkMediaConfirmation(e.db, "stable")
	if err != nil || originalEvidence == nil {
		t.Fatalf("explicit confirmation did not persist evidence: %+v err=%v", originalEvidence, err)
	}
	var lastRemark string
	for i := 0; i < 2; i++ {
		data := auditTopologyWorkbook(t, "DAC高速铜缆", "DAC", "updated human note")
		result, err := e.topology.RestoreTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{ReplaceExistingLinks: true})
		if err != nil || result.UpdatedLinks != 1 || result.CreatedLinks != 0 {
			t.Fatalf("stored exact confirmation rejected: result=%+v err=%v", result, err)
		}
		var remark, created string
		if err := e.db.QueryRow("SELECT remark,created_at FROM project_links WHERE id='stable'").Scan(&remark, &created); err != nil {
			t.Fatal(err)
		}
		if !matchManualConfirm(parseManualConfirmedNotes(remark), confirmedError) || created != "original-time" || (i > 0 && remark != lastRemark) {
			t.Fatalf("confirmation/identity not stable: remark=%q created=%q previous=%q", remark, created, lastRemark)
		}
		evidence, err := LoadLinkMediaConfirmation(e.db, "stable")
		if err != nil || !reflect.DeepEqual(evidence, originalEvidence) {
			t.Fatalf("restore lost exact persisted evidence: %+v err=%v", evidence, err)
		}
		lastRemark = remark
	}
}

// A driver-level iteration failure must never become a successful partial snapshot.
var errTopologySnapshotIteration = errors.New("injected topology snapshot iteration failure")

type topologySnapshotFailureConnector struct{ table string }

func (c topologySnapshotFailureConnector) Connect(context.Context) (driver.Conn, error) {
	return topologySnapshotFailureConn{c.table}, nil
}
func (c topologySnapshotFailureConnector) Driver() driver.Driver {
	return topologySnapshotFailureDriver{c.table}
}

type topologySnapshotFailureDriver struct{ table string }

func (d topologySnapshotFailureDriver) Open(string) (driver.Conn, error) {
	return topologySnapshotFailureConn{d.table}, nil
}

type topologySnapshotFailureConn struct{ table string }

func (c topologySnapshotFailureConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("not supported")
}
func (c topologySnapshotFailureConn) Close() error { return nil }
func (c topologySnapshotFailureConn) Begin() (driver.Tx, error) {
	return nil, errors.New("not supported")
}
func (c topologySnapshotFailureConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	return &topologySnapshotFailureRows{fail: strings.Contains(query, "FROM "+c.table)}, nil
}

type topologySnapshotFailureRows struct{ fail bool }

func (*topologySnapshotFailureRows) Columns() []string { return []string{"unused"} }
func (*topologySnapshotFailureRows) Close() error      { return nil }
func (r *topologySnapshotFailureRows) Next([]driver.Value) error {
	if r.fail {
		r.fail = false
		return errTopologySnapshotIteration
	}
	return io.EOF
}

func TestTopologyImportRecoveryExcelCatalogReadErrorPreservesContext(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	e.exec(t, e.global, "UPDATE device_templates SET port_groups_json=? WHERE id='test-model'", `[{"count":2}]`)
	data := auditDeviceWorkbook(t, []any{"fresh", "AuditModel", "R", "room", "rack", "5", "1"})
	preview, err := e.excel.PreviewDevicesExcel(e.projectID, data)
	if err != nil || preview.CanImport || preview.CreateCount != 0 || preview.ErrorCount != 1 || len(preview.RowErrors) != 1 {
		t.Fatalf("corrupt catalog preview: %+v err=%v", preview, err)
	}
	if !strings.Contains(preview.RowErrors[0], "test-model") || !strings.Contains(preview.RowErrors[0], "端口组数据损坏") || strings.Contains(preview.RowErrors[0], "未在全局设备中心找到") {
		t.Fatalf("catalog read error misreported as missing model: %v", preview.RowErrors)
	}
	report, err := e.excel.ImportDevicesExcel(e.projectID, data)
	if err != nil || report.CreatedCount != 0 || !reflect.DeepEqual(preview.RowErrors, report.RowErrors) || auditImportCount(t, e.db, "project_devices") != 0 {
		t.Fatalf("corrupt catalog commit differs from preview: %+v err=%v", report, err)
	}
}

func TestTopologyImportRecoverySnapshotIterationErrorsPropagate(t *testing.T) {
	for _, table := range []string{"project_devices", "device_interfaces", "project_links"} {
		t.Run(table, func(t *testing.T) {
			db := sql.OpenDB(topologySnapshotFailureConnector{table})
			defer db.Close()
			if _, _, _, err := loadProjectPlanSnapshot(db); !errors.Is(err, errTopologySnapshotIteration) {
				t.Fatalf("snapshot swallowed %s iteration failure: %v", table, err)
			}
		})
	}
}
