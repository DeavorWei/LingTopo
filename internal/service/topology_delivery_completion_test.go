package service

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func TestTopologyDeliveryReplaceRequiresUsableBackup(t *testing.T) {
	for _, fault := range []string{"unconfigured", "creation-failure"} {
		t.Run(fault, func(t *testing.T) {
			e := newTopologyImportAuditEnv(t)
			for _, id := range []string{"a", "b", "c"} {
				e.addDevice(t, id)
			}
			e.addLink(t, "original", "a", "c", "keep original")
			if fault == "unconfigured" {
				e.topology.SetBackupService(nil)
			} else {
				blocked := filepath.Join(t.TempDir(), "blocked-backups")
				if err := os.WriteFile(blocked, []byte("not a directory"), 0600); err != nil {
					t.Fatal(err)
				}
				e.topology.SetBackupService(NewBackupService(e.global, e.manager, blocked))
			}
			result, err := e.topology.RestoreTopologyFromExcel(e.projectID, auditTopologyWorkbook(t, "内置电口+网线", "Cat6", "replacement"), model.TopologyRestoreOptions{ReplaceExistingLinks: true})
			if err == nil || result != nil || !strings.Contains(err.Error(), "备份") {
				t.Fatalf("unsafe replacement continued: %+v err=%v", result, err)
			}
			var remark, occupied string
			if err := e.db.QueryRow("SELECT remark FROM project_links WHERE id='original'").Scan(&remark); err != nil {
				t.Fatal(err)
			}
			if err := e.db.QueryRow("SELECT occupied_link_id FROM device_interfaces WHERE id='pc'").Scan(&occupied); err != nil {
				t.Fatal(err)
			}
			if remark != "keep original" || occupied != "original" || auditImportCount(t, e.db, "project_links") != 1 {
				t.Fatalf("backup failure touched topology: remark=%q occupied=%q", remark, occupied)
			}
			var canvas int
			if err := e.db.QueryRow("SELECT COUNT(*) FROM project_devices WHERE on_canvas=1").Scan(&canvas); err != nil || canvas != 0 {
				t.Fatalf("backup failure touched canvas: count=%d err=%v", canvas, err)
			}
		})
	}
}

func TestTopologyDeliveryUsableBackupWithPruneWarningAllowsReplace(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	for _, id := range []string{"a", "b", "c"} {
		e.addDevice(t, id)
	}
	e.addLink(t, "original", "a", "c", "recoverable")
	dir := t.TempDir()
	backups := NewBackupService(e.global, e.manager, dir)
	cause := errors.New("injected backup retention failure")
	backups.prune = func(string, int, ...string) error { return cause }
	e.topology.SetBackupService(backups)
	result, err := e.topology.RestoreTopologyFromExcel(e.projectID, auditTopologyWorkbook(t, "内置电口+网线", "Cat6", "replacement"), model.TopologyRestoreOptions{ReplaceExistingLinks: true})
	if err != nil || result == nil || result.CreatedLinks != 1 || len(result.MaintenanceWarnings) != 1 || !strings.Contains(result.MaintenanceWarnings[0], cause.Error()) {
		t.Fatalf("complete backup warning incorrectly blocked restore or disappeared: %+v err=%v", result, err)
	}
	items, err := backups.ListBackups(e.projectID)
	if err != nil || len(items) != 1 || items[0].SizeBytes == 0 {
		t.Fatalf("replacement lacks recoverable snapshot: %+v err=%v", items, err)
	}
	snapshot, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(dir, e.projectID, items[0].Filename))+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	var oldRemark string
	if err := snapshot.QueryRow("SELECT remark FROM project_links WHERE id='original'").Scan(&oldRemark); err != nil || oldRemark != "recoverable" {
		t.Fatalf("safety snapshot did not preserve old links: %q err=%v", oldRemark, err)
	}
	var originalCount int
	if err := e.db.QueryRow("SELECT COUNT(*) FROM project_links WHERE id='original'").Scan(&originalCount); err != nil || originalCount != 0 {
		t.Fatalf("replacement did not finish: old=%d err=%v", originalCount, err)
	}
}

func topologyDeliveryForcedLink(t *testing.T, e *topologyImportAuditEnv) *model.LinkMediaConfirmation {
	t.Helper()
	e.addDevice(t, "a")
	e.addDevice(t, "b")
	e.addLink(t, "stable", "a", "b", "human explanation")
	if _, err := e.links.UpdateLink(e.projectID, "stable", CreateLinkInput{PartCategory: "dac", FiberType: "DAC", Remark: "human explanation", ForceOverride: true}); err != nil {
		t.Fatal(err)
	}
	evidence, err := LoadLinkMediaConfirmation(e.db, "stable")
	if err != nil || evidence == nil {
		t.Fatalf("explicit force did not persist evidence: %+v err=%v", evidence, err)
	}
	return evidence
}

func TestTopologyDeliveryEvidenceRechecksCapabilitiesAndEndpointOrder(t *testing.T) {
	mutations := map[string]string{
		"role":            "UPDATE device_interfaces SET port_role='uplink' WHERE id='pa'",
		"spec":            "UPDATE device_interfaces SET interface_spec_code='new-spec' WHERE id='pa'",
		"supported-rates": `UPDATE device_interfaces SET supported_rates_json='["1G","10G"]' WHERE id='pa'`,
		"hostname":        "UPDATE project_devices SET hostname='renamed' WHERE id='a'",
		"space":           "UPDATE project_devices SET room='other-room' WHERE id='a'",
		"endpoint-order":  "",
	}
	for name, mutation := range mutations {
		t.Run(name, func(t *testing.T) {
			e := newTopologyImportAuditEnv(t)
			before := topologyDeliveryForcedLink(t, e)
			if mutation != "" {
				e.exec(t, e.db, mutation)
			}
			src, dst := "a", "b"
			if name == "hostname" {
				src = "renamed"
			}
			if name == "endpoint-order" {
				src, dst = dst, src
			}
			data := auditImportWorkbook(t, "物理连线规划表", []string{"源设备名称", "源接口", "目的设备名称", "目的接口", "部件类别", "光纤/线缆类型"}, []any{src, "p1", dst, "p1", "DAC高速铜缆", "DAC"})
			opts := model.TopologyRestoreOptions{ReplaceExistingLinks: true}
			preview, err := e.topology.PreviewTopologyFromExcel(e.projectID, data, opts)
			if err != nil || preview.CanRestore || len(preview.RowIssues) == 0 {
				t.Fatalf("changed capability/order inherited authorization: %+v err=%v", preview, err)
			}
			if result, err := e.topology.RestoreTopologyFromExcel(e.projectID, data, opts); err == nil || result == nil || result.Preview.CanRestore {
				t.Fatalf("restore accepted stale evidence: %+v err=%v", result, err)
			}
			after, err := LoadLinkMediaConfirmation(e.db, "stable")
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("blocked restore changed stored evidence: %+v err=%v", after, err)
			}
		})
	}
}

func TestTopologyDeliveryFinalWrittenCapabilitiesAreRevalidated(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	before := topologyDeliveryForcedLink(t, e)
	var originalRole string
	if err := e.db.QueryRow("SELECT port_role FROM device_interfaces WHERE id='pa'").Scan(&originalRole); err != nil {
		t.Fatal(err)
	}
	e.exec(t, e.db, "CREATE TRIGGER change_endpoint_after_link AFTER UPDATE ON project_links BEGIN UPDATE device_interfaces SET port_role='changed-during-write' WHERE id='pa'; END")
	data := auditTopologyWorkbook(t, "DAC高速铜缆", "DAC", "must roll back")
	result, err := e.topology.RestoreTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{ReplaceExistingLinks: true})
	if err == nil || result != nil || !strings.Contains(err.Error(), "最终连线配置未获人工确认") {
		t.Fatalf("preview evidence authorized changed final capabilities: %+v err=%v", result, err)
	}
	var role, remark string
	if err := e.db.QueryRow("SELECT port_role FROM device_interfaces WHERE id='pa'").Scan(&role); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow("SELECT remark FROM project_links WHERE id='stable'").Scan(&remark); err != nil {
		t.Fatal(err)
	}
	after, err := LoadLinkMediaConfirmation(e.db, "stable")
	if err != nil || role != originalRole || strings.Contains(remark, "must roll back") || !reflect.DeepEqual(before, after) {
		t.Fatalf("final validation failure did not roll back: role=%q remark=%q evidence=%+v err=%v", role, remark, after, err)
	}
}

func TestTopologyDeliveryEvidenceReadFailureBlocksRestore(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	topologyDeliveryForcedLink(t, e)
	e.exec(t, e.db, "UPDATE link_media_confirmations SET payload_json='{' WHERE link_id='stable'")
	data := auditTopologyWorkbook(t, "DAC高速铜缆", "DAC", "")
	if preview, err := e.topology.PreviewTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{}); err == nil || preview != nil || !strings.Contains(err.Error(), "证据损坏") {
		t.Fatalf("bad evidence became successful preview: %+v err=%v", preview, err)
	}
	if result, err := e.topology.RestoreTopologyFromExcel(e.projectID, data, model.TopologyRestoreOptions{}); err == nil || result != nil || !strings.Contains(err.Error(), "证据损坏") {
		t.Fatalf("bad evidence became successful restore: %+v err=%v", result, err)
	}
}

func TestTopologyDeliveryEvidenceStoreFailureRollsBackRestore(t *testing.T) {
	for _, clean := range []bool{false, true} {
		t.Run(map[bool]string{false: "retain", true: "clear"}[clean], func(t *testing.T) {
			e := newTopologyImportAuditEnv(t)
			before := topologyDeliveryForcedLink(t, e)
			category, fiber := "DAC高速铜缆", "DAC"
			if clean {
				category, fiber = "内置电口+网线", "Cat6"
				e.exec(t, e.db, "CREATE TRIGGER reject_confirmation_delete BEFORE DELETE ON link_media_confirmations BEGIN SELECT RAISE(ABORT,'injected evidence store failure'); END")
			} else {
				e.exec(t, e.db, "CREATE TRIGGER reject_confirmation_update BEFORE UPDATE ON link_media_confirmations BEGIN SELECT RAISE(ABORT,'injected evidence store failure'); END")
			}
			result, err := e.topology.RestoreTopologyFromExcel(e.projectID, auditTopologyWorkbook(t, category, fiber, "must roll back"), model.TopologyRestoreOptions{ReplaceExistingLinks: true})
			if err == nil || result != nil || !strings.Contains(err.Error(), "injected evidence store failure") {
				t.Fatalf("evidence persistence error was swallowed: %+v err=%v", result, err)
			}
			var part, remark, occupied string
			if err := e.db.QueryRow("SELECT part_category,remark FROM project_links WHERE id='stable'").Scan(&part, &remark); err != nil {
				t.Fatal(err)
			}
			if err := e.db.QueryRow("SELECT occupied_link_id FROM device_interfaces WHERE id='pa'").Scan(&occupied); err != nil {
				t.Fatal(err)
			}
			after, err := LoadLinkMediaConfirmation(e.db, "stable")
			if err != nil || part != "dac" || strings.Contains(remark, "must roll back") || occupied != "stable" || !reflect.DeepEqual(before, after) {
				t.Fatalf("evidence failure left partial topology: part=%q remark=%q occupied=%q evidence=%+v err=%v", part, remark, occupied, after, err)
			}
		})
	}
}
