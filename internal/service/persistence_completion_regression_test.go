package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func TestPersistenceCompletionSnapshotsUseLiveSpace(t *testing.T) {
	for _, kind := range []string{"link", "device"} {
		t.Run(kind, func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			mustSafetyExec(t, f.db, "UPDATE project_devices SET region='R',room='room1',cabinet='cab1'; UPDATE project_devices SET room='room2',cabinet='cab2' WHERE id='b'; UPDATE project_links SET space_type='intra_cabinet',is_cross_room='否',is_cross_cabinet='否'")
			tx, err := f.db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			if kind == "link" {
				err = SnapshotLinkToRecycleBinTx(tx, "link")
			} else {
				err = SnapshotDeviceToRecycleBinTx(tx, "a")
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = tx.Commit(); err != nil {
				t.Fatal(err)
			}
			var itemID, payload string
			if err := f.db.QueryRow("SELECT id,payload_json FROM recycle_bin_items WHERE item_type=?", kind).Scan(&itemID, &payload); err != nil {
				t.Fatal(err)
			}
			var lk recycleLinkSnapshot
			if kind == "link" {
				err = json.Unmarshal([]byte(payload), &lk)
			} else {
				var dev recycleDeviceSnapshot
				err = json.Unmarshal([]byte(payload), &dev)
				if len(dev.Links) != 1 {
					t.Fatalf("links=%+v", dev.Links)
				}
				lk = dev.Links[0]
			}
			if err != nil {
				t.Fatal(err)
			}
			if lk.SpaceType != "cross_room" || lk.IsCrossRoom != "是" || lk.IsCrossCabinet != "否" {
				t.Fatalf("cached placement leaked into snapshot: %+v", lk)
			}
			mustSafetyExec(t, f.db, "UPDATE device_interfaces SET occupied_link_id=NULL; DELETE FROM project_links; UPDATE project_devices SET room='room1',cabinet='cab1' WHERE id='b'")
			if kind == "device" {
				mustSafetyExec(t, f.db, "DELETE FROM project_devices WHERE id='a'")
			}
			result, err := f.backups.RestoreRecycleBinItem(f.project.ID, itemID)
			if err != nil || result.RestoredLinks != 1 {
				t.Fatalf("restore failed: %+v %v", result, err)
			}
			var space, room, cab string
			if err := f.db.QueryRow("SELECT space_type,is_cross_room,is_cross_cabinet FROM project_links WHERE id='link'").Scan(&space, &room, &cab); err != nil {
				t.Fatal(err)
			}
			if space != "intra_cabinet" || room != "否" || cab != "否" {
				t.Fatalf("restoration reused snapshot placement: %s/%s/%s", space, room, cab)
			}
		})
	}
}

func persistenceConfirmedLink(t *testing.T, f *backupSafetyFixture) *model.LinkMediaConfirmation {
	t.Helper()
	mustSafetyExec(t, f.global, "INSERT INTO optic_module_dict VALUES('X','1G','SFP','SM',2,'LC','10km','g','',0,'original'); INSERT INTO fiber_type_dict VALUES('F','SM',2,'LC',0,'original')")
	mustSafetyExec(t, f.db, `UPDATE project_links SET part_category='optic_fiber',src_optic_type='X',dst_optic_type='X',fiber_type='F',remark='legacy remark remains'; UPDATE device_interfaces SET supported_rates_json='["1G"]'`)
	links, err := NewLinkService(f.manager, nil).ListLinks(f.project.ID)
	if err != nil || len(links) != 1 {
		t.Fatalf("links=%+v err=%v", links, err)
	}
	optics, fibers, err := NewDeviceCenterService(f.global).GetMediaDicts()
	if err != nil {
		t.Fatal(err)
	}
	ctx := LinkMediaContextFromProjectLink(links[0])
	result := ValidateLinkMedia(ctx, optics, fibers)
	if len(result.Errors) == 0 {
		t.Fatal("fixture must require explicit media confirmation")
	}
	confirmation, err := NewLinkMediaConfirmation(links[0], ctx, result, optics, fibers)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := StoreLinkMediaConfirmationTx(tx, "link", confirmation); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return confirmation
}

func persistenceDeleteLinkSnapshot(t *testing.T, f *backupSafetyFixture, batch string) (string, recycleLinkSnapshot) {
	t.Helper()
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := SnapshotLinkToRecycleBinWithBatchTx(tx, "link", batch); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("UPDATE device_interfaces SET occupied_link_id=NULL WHERE occupied_link_id='link'; DELETE FROM project_links WHERE id='link'"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var id, payload string
	if err := f.db.QueryRow("SELECT id,payload_json FROM recycle_bin_items WHERE entity_id='link'").Scan(&id, &payload); err != nil {
		t.Fatal(err)
	}
	var lk recycleLinkSnapshot
	if err := json.Unmarshal([]byte(payload), &lk); err != nil {
		t.Fatal(err)
	}
	return id, lk
}

func TestPersistenceCompletionRecycleConfirmationUsesCompleteFingerprint(t *testing.T) {
	cases := []string{"unchanged", "remark_only", "role", "spec_code", "connector", "supported_rates", "current_rate", "placement", "optic_dictionary_same_messages", "fiber_dictionary_same_messages", "direction", "dictionary_sql", "corrupt_capability"}
	for _, batch := range []bool{false, true} {
		for _, change := range cases {
			t.Run(fmt.Sprintf("batch=%v/%s", batch, change), func(t *testing.T) {
				f := newBackupSafetyFixture(t)
				confirmation := persistenceConfirmedLink(t, f)
				batchID := ""
				if batch {
					batchID = "batch"
				}
				id, snap := persistenceDeleteLinkSnapshot(t, f, batchID)
				if !reflect.DeepEqual(snap.MediaConfirmation, confirmation) {
					t.Fatalf("snapshot lost structured evidence: %+v", snap.MediaConfirmation)
				}
				saveSnapshot := func() {
					raw, err := json.Marshal(snap)
					if err != nil {
						t.Fatal(err)
					}
					mustSafetyExec(t, f.db, "UPDATE recycle_bin_items SET payload_json=? WHERE id=?", string(raw), id)
				}
				switch change {
				case "remark_only":
					snap.MediaConfirmation = nil
					snap.Remark = "[manual-confirmed] 人工确认介质异常"
					saveSnapshot()
				case "role":
					mustSafetyExec(t, f.db, "UPDATE device_interfaces SET port_role='console' WHERE id='a1'")
				case "spec_code":
					mustSafetyExec(t, f.db, "UPDATE device_interfaces SET interface_spec_code='different-spec' WHERE id='a1'")
				case "connector":
					mustSafetyExec(t, f.db, "UPDATE device_interfaces SET connector='SFP' WHERE id='a1'")
				case "supported_rates":
					mustSafetyExec(t, f.db, `UPDATE device_interfaces SET supported_rates_json='["1G","10G"]' WHERE id='a1'`)
				case "current_rate":
					mustSafetyExec(t, f.db, `UPDATE device_interfaces SET port_rate='100M',supported_rates_json='["100M","1G"]' WHERE id='a1'`)
				case "placement":
					mustSafetyExec(t, f.db, "UPDATE project_devices SET region='different-region' WHERE id='a'")
				case "optic_dictionary_same_messages":
					mustSafetyExec(t, f.global, "UPDATE optic_module_dict SET remark='edited without changing validation messages' WHERE model='X'")
				case "fiber_dictionary_same_messages":
					mustSafetyExec(t, f.global, "UPDATE fiber_type_dict SET remark='edited without changing validation messages' WHERE name='F'")
				case "direction":
					snap.SrcDeviceID, snap.DstDeviceID = snap.DstDeviceID, snap.SrcDeviceID
					snap.SrcInterfaceID, snap.DstInterfaceID = snap.DstInterfaceID, snap.SrcInterfaceID
					saveSnapshot()
				case "dictionary_sql":
					mustSafetyExec(t, f.global, "DROP TABLE optic_module_dict")
				case "corrupt_capability":
					mustSafetyExec(t, f.db, "UPDATE device_interfaces SET supported_rates_json='invalid JSON' WHERE id='a1'")
				}
				before := safetyRecyclePayloads(t, f.db)
				var result *model.RestoreRecycleResult
				var err error
				if batch {
					result, err = f.backups.RestoreRecycleBatch(f.project.ID, batchID)
				} else {
					result, err = f.backups.RestoreRecycleBinItem(f.project.ID, id)
				}
				if change == "unchanged" {
					if err != nil || result == nil || result.RestoredLinks != 1 {
						t.Fatalf("matching evidence could not restore: %+v %v", result, err)
					}
					saved, err := LoadLinkMediaConfirmation(f.db, "link")
					if err != nil || !reflect.DeepEqual(saved, confirmation) {
						t.Fatalf("restored evidence lost: %+v %v", saved, err)
					}
					var remark string
					if err := f.db.QueryRow("SELECT remark FROM project_links WHERE id='link'").Scan(&remark); err != nil || remark != "legacy remark remains" {
						t.Fatalf("historical remark changed: %q %v", remark, err)
					}
				} else {
					// A link-only batch with no restorable links reports failure and
					// retains its original batch/evidence, just like a single item.
					if err == nil {
						t.Fatalf("stale or absent evidence accepted: result=%+v", result)
					}
					if safetyCount(t, f.db, "SELECT COUNT(*) FROM project_links") != 0 || safetyCount(t, f.db, "SELECT COUNT(*) FROM device_interfaces WHERE occupied_link_id IS NOT NULL") != 0 {
						t.Fatal("rejected media mutated link/occupancy")
					}
					if !reflect.DeepEqual(before, safetyRecyclePayloads(t, f.db)) {
						t.Fatal("rejected restore discarded or rewrote recovery evidence")
					}
				}
			})
		}
	}
}

func TestPersistenceCompletionDeviceRecyclePreservesEvidence(t *testing.T) {
	for _, batch := range []bool{false, true} {
		for _, changed := range []bool{false, true} {
			t.Run(fmt.Sprintf("batch=%v/changed=%v", batch, changed), func(t *testing.T) {
				f := newBackupSafetyFixture(t)
				confirmation := persistenceConfirmedLink(t, f)
				batchID := ""
				if batch {
					batchID = "batch"
				}
				id := f.deleteDeviceSnapshot(t, batchID, false)
				var payload string
				if err := f.db.QueryRow("SELECT payload_json FROM recycle_bin_items WHERE id=?", id).Scan(&payload); err != nil {
					t.Fatal(err)
				}
				var snap recycleDeviceSnapshot
				if err := json.Unmarshal([]byte(payload), &snap); err != nil {
					t.Fatal(err)
				}
				if len(snap.Links) != 1 || !reflect.DeepEqual(snap.Links[0].MediaConfirmation, confirmation) {
					t.Fatalf("device snapshot lost evidence: %+v", snap.Links)
				}
				if changed {
					mustSafetyExec(t, f.db, "UPDATE device_interfaces SET port_role='console' WHERE id='b1'")
				}
				var result *model.RestoreRecycleResult
				var err error
				if batch {
					result, err = f.backups.RestoreRecycleBatch(f.project.ID, batchID)
				} else {
					result, err = f.backups.RestoreRecycleBinItem(f.project.ID, id)
				}
				if err != nil || result == nil || result.RestoredDevices != 1 {
					t.Fatalf("device recovery failed: %+v %v", result, err)
				}
				if changed {
					if result.RestoredLinks != 0 || len(result.SkippedLinks) != 1 {
						t.Fatalf("stale capability accepted: %+v", result)
					}
					if err := f.db.QueryRow("SELECT payload_json FROM recycle_bin_items WHERE item_type='link'").Scan(&payload); err != nil {
						t.Fatal(err)
					}
					var retained recycleLinkSnapshot
					if err := json.Unmarshal([]byte(payload), &retained); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(retained.MediaConfirmation, confirmation) {
						t.Fatal("partial device restore lost recovery evidence")
					}
				} else {
					saved, err := LoadLinkMediaConfirmation(f.db, "link")
					if err != nil || result.RestoredLinks != 1 || !reflect.DeepEqual(saved, confirmation) {
						t.Fatalf("matching device evidence not restored: %+v %+v %v", result, saved, err)
					}
				}
			})
		}
	}
}

func TestPersistenceCompletionConflictingRecycleEvidenceIsRetained(t *testing.T) {
	for _, batch := range []bool{false, true} {
		t.Run(fmt.Sprintf("batch=%v", batch), func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			persistenceConfirmedLink(t, f)
			batchID := ""
			if batch {
				batchID = "batch"
			}
			deviceID := f.deleteDeviceSnapshot(t, batchID, true)
			var id, payload string
			if err := f.db.QueryRow("SELECT id,payload_json FROM recycle_bin_items WHERE item_type='link'").Scan(&id, &payload); err != nil {
				t.Fatal(err)
			}
			var conflicting recycleLinkSnapshot
			if err := json.Unmarshal([]byte(payload), &conflicting); err != nil {
				t.Fatal(err)
			}
			conflicting.MediaConfirmation.Fingerprint = strings.Repeat("a", 64)
			changed, err := json.Marshal(conflicting)
			if err != nil {
				t.Fatal(err)
			}
			mustSafetyExec(t, f.db, "UPDATE recycle_bin_items SET payload_json=? WHERE id=?", string(changed), id)
			before := safetyRecyclePayloads(t, f.db)
			if batch {
				_, err = f.backups.RestoreRecycleBatch(f.project.ID, batchID)
			} else {
				_, err = f.backups.RestoreRecycleBinItem(f.project.ID, deviceID)
			}
			if err == nil || !strings.Contains(err.Error(), "证据不同") {
				t.Fatalf("conflicting evidence silently deduplicated: %v", err)
			}
			if !reflect.DeepEqual(before, safetyRecyclePayloads(t, f.db)) || safetyCount(t, f.db, "SELECT COUNT(*) FROM project_devices WHERE id='a'") != 0 {
				t.Fatal("conflicting recovery evidence or device committed")
			}
		})
	}
}

func TestPersistenceCompletionGlobalTitleBlockFaultsBlockCreate(t *testing.T) {
	for _, raw := range []string{"", "null", "[]", "{broken", "{} {}", `{"company":42}`, "query_failure"} {
		t.Run(raw, func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			if raw == "query_failure" {
				mustSafetyExec(t, f.global, "DROP TABLE global_meta")
			} else {
				mustSafetyExec(t, f.global, "INSERT INTO global_meta VALUES('default_title_block_json',?)", raw)
			}
			cfg, err := f.projects.GetGlobalTitleBlock()
			if err == nil || cfg != nil {
				t.Fatalf("corrupt/query-failed title block defaulted: %+v %v", cfg, err)
			}
			before := safetyCount(t, f.global, "SELECT COUNT(*) FROM projects_registry")
			created, err := f.projects.CreateProject(&model.ProjectRegistry{Name: "must-not-register"})
			if err == nil || created != nil {
				t.Fatalf("creation accepted unusable default: %+v %v", created, err)
			}
			if safetyCount(t, f.global, "SELECT COUNT(*) FROM projects_registry") != before {
				t.Fatal("failed create registered partial project")
			}
			files, err := filepath.Glob(filepath.Join(f.cfg.ProjectsDir, "*.ltopo"))
			if err != nil || len(files) != 1 {
				t.Fatalf("failed create leaked project file: %v %v", files, err)
			}
		})
	}
	f := newBackupSafetyFixture(t)
	cfg, err := f.projects.GetGlobalTitleBlock()
	if err != nil || cfg == nil || *cfg != (model.TitleBlockConfig{}) {
		t.Fatalf("absent default should be empty: %+v %v", cfg, err)
	}
}

func TestPersistenceCompletionBackupPruneWarningContainsUsableSnapshot(t *testing.T) {
	f := newBackupSafetyFixture(t)
	sentinel := errors.New("injected retention cleanup failure")
	f.backups.prune = func(string, int, ...string) error { return sentinel }
	item, err := f.backups.CreateBackup(f.project.ID, "typed_warning")
	var warning *BackupPruneWarning
	if item == nil || !errors.As(err, &warning) || warning.Backup != item || !errors.Is(err, sentinel) {
		t.Fatalf("lost usable item or warning identity: %+v %v", item, err)
	}
	db, err := database.OpenExistingSQLite(filepath.Join(f.cfg.BackupsDir, f.project.ID, item.Filename), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if safetyCount(t, db, "SELECT COUNT(*) FROM project_devices") != 2 {
		t.Fatal("warning snapshot unusable")
	}
}

type persistenceEntryInfoError struct {
	os.DirEntry
	err error
}

func (e persistenceEntryInfoError) Info() (os.FileInfo, error) { return nil, e.err }

func TestPersistenceCompletionBackupPruneIOFailuresAndRetry(t *testing.T) {
	dir := t.TempDir()
	sentinel := errors.New("injected filesystem failure")
	removed := 0
	failRemove := func(string) error { removed++; return nil }
	if err := pruneProjectBackupsWithFS(dir, 1, func(string) ([]os.DirEntry, error) { return nil, sentinel }, failRemove); !errors.Is(err, sentinel) || removed != 0 {
		t.Fatalf("ReadDir failure lost or pruned unknown data: %v removed=%d", err, removed)
	}
	for _, name := range []string{"a.ltopo", "b.ltopo", "protected.ltopo"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	badEntries := append([]os.DirEntry(nil), entries...)
	badEntries[0] = persistenceEntryInfoError{badEntries[0], sentinel}
	if err := pruneProjectBackupsWithFS(dir, 1, func(string) ([]os.DirEntry, error) { return badEntries, nil }, failRemove); !errors.Is(err, sentinel) || removed != 0 {
		t.Fatalf("Info failure lost or pruned unknown data: %v removed=%d", err, removed)
	}
	// The protected usable snapshot must survive even with an artificially oldest mtime.
	if err := os.Chtimes(filepath.Join(dir, "protected.ltopo"), time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	err = pruneProjectBackupsWithFS(dir, 1, os.ReadDir, func(path string) error {
		removed++
		if filepath.Base(path) == "a.ltopo" {
			return sentinel
		}
		return os.Remove(path)
	}, "protected.ltopo")
	if !errors.Is(err, sentinel) || removed != 2 {
		t.Fatalf("Remove errors not collected while continuing: %v removed=%d", err, removed)
	}
	if _, err := os.Stat(filepath.Join(dir, "protected.ltopo")); err != nil {
		t.Fatalf("usable protected snapshot lost: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.ltopo")); err != nil {
		t.Fatalf("failed removal cannot be retried: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.ltopo")); !os.IsNotExist(err) {
		t.Fatalf("other removals were abandoned: %v", err)
	}
	if err := pruneProjectBackups(dir, 1, "protected.ltopo"); err != nil {
		t.Fatal(err)
	}
	entries, err = os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "protected.ltopo" {
		t.Fatalf("retry did not restore retention: %v %v", entries, err)
	}
}

func TestPersistenceCompletionStarterCleanupPreservesBothErrors(t *testing.T) {
	e := newTopologyImportAuditEnv(t)
	e.exec(t, e.global, "INSERT OR IGNORE INTO interface_type_dict(code,name,connector,default_rate,supported_rates_json,port_role,default_prefix,allowed_parts_json) VALUES('ETH_RJ45_1G','fixture gigabit','RJ45','1G',?,'service','p',?)", `["1G"]`, `[{"part_category":"rj45_cable","label":"fixture copper","rate":"1G","optic_models":[],"cable_types":["Cat6"]}]`)
	before := auditImportCount(t, e.global, "projects_registry")
	for _, id := range []string{"builtin_fw_8ge_4x", "builtin_sw_48ge_4x", "builtin_sw_24ge_4x", "builtin_srv_2u_port1_9"} {
		e.exec(t, e.global, "INSERT INTO device_templates(id,category,model,port_groups_json) VALUES(?,'Switch',?,?)", id, id, auditImportPortGroups(t, "wrong-port", 2))
	}
	e.exec(t, e.global, "CREATE TRIGGER block_starter_cleanup BEFORE DELETE ON projects_registry BEGIN SELECT RAISE(ABORT,'injected cleanup failure'); END")
	starter := NewStarterTemplateService(e.projects, e.devices, e.links, e.center)
	project, err := starter.CreateProjectFromStarter("smb_stack", &model.ProjectRegistry{Name: "retain evidence"})
	if project != nil || err == nil || !strings.Contains(err.Error(), "接口不存在") || !strings.Contains(err.Error(), "injected cleanup failure") || !strings.Contains(err.Error(), "清理未完成示例工程") {
		t.Fatalf("lost creation or cleanup error: %+v %v", project, err)
	}
	if auditImportCount(t, e.global, "projects_registry") != before+1 {
		t.Fatal("failed cleanup must retain project registry evidence")
	}
}
