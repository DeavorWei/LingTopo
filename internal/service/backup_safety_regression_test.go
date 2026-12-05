package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

type backupSafetyFixture struct {
	cfg      *config.AppConfig
	global   *sql.DB
	manager  *database.ProjectDBManager
	projects *ProjectService
	backups  *BackupService
	project  *model.ProjectRegistry
	db       *sql.DB
}

// Use real SQLite project files and a minimal registry, independently of catalog
// seed data and device/link creation validation owned by other modules.
func newBackupSafetyFixture(t *testing.T) *backupSafetyFixture {
	t.Helper()
	cfg, err := config.InitDataDirs(filepath.Join(t.TempDir(), "data"), "127.0.0.1", 0, true, 10)
	if err != nil {
		t.Fatal(err)
	}
	global, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	global.SetMaxOpenConns(1)
	if _, err := global.Exec(`PRAGMA foreign_keys=ON;
		CREATE TABLE projects_registry (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, db_filename TEXT NOT NULL UNIQUE,
		project_code TEXT NOT NULL DEFAULT '', customer TEXT NOT NULL DEFAULT '',
		author TEXT NOT NULL DEFAULT '', version TEXT NOT NULL DEFAULT 'v1.0',
		description TEXT NOT NULL DEFAULT '', last_opened_at TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL DEFAULT '');
        CREATE TABLE global_meta (key TEXT PRIMARY KEY,value TEXT NOT NULL);
        CREATE TABLE optic_module_dict(model TEXT PRIMARY KEY,rate TEXT NOT NULL,connector TEXT NOT NULL,fiber_mode TEXT NOT NULL,fiber_cores INTEGER NOT NULL,optical_interface TEXT NOT NULL,nominal_distance TEXT NOT NULL,interop_group TEXT NOT NULL,pair_group TEXT NOT NULL,is_builtin INTEGER NOT NULL,remark TEXT NOT NULL);
        CREATE TABLE fiber_type_dict(name TEXT PRIMARY KEY,fiber_mode TEXT NOT NULL,fiber_cores INTEGER NOT NULL,optical_interface TEXT NOT NULL,is_builtin INTEGER NOT NULL,remark TEXT NOT NULL);
        `); err != nil {
		t.Fatal(err)
	}
	manager := database.NewProjectDBManager(global, cfg.ProjectsDir)
	t.Cleanup(func() { _ = manager.CloseAll(); _ = global.Close() })
	projects := NewProjectService(global, manager, nil, cfg.ProjectsDir)
	backups := NewBackupService(global, manager, cfg.BackupsDir)
	projects.SetBackupService(backups)
	project, err := projects.CreateProject(&model.ProjectRegistry{Name: "original"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := manager.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	mustSafetyExec(t, db, `INSERT INTO project_devices (id, hostname, category, model)
		VALUES ('a', 'A', 'Switch', 'test'), ('b', 'B', 'Switch', 'test');
		INSERT INTO device_interfaces (id, device_id, port_name, connector, port_rate)
		VALUES ('a1','a','1','RJ45','1G'), ('a2','a','2','RJ45','1G'),
		       ('b1','b','1','RJ45','1G'), ('b2','b','2','RJ45','1G');
		INSERT INTO project_links (id, src_device_id, src_interface_id, dst_device_id, dst_interface_id,part_category)
		VALUES ('link','a','a1','b','b1','rj45_cable');
		UPDATE device_interfaces SET occupied_link_id='link' WHERE id IN ('a1','b1');`)
	return &backupSafetyFixture{cfg, global, manager, projects, backups, project, db}
}

func mustSafetyExec(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	if _, err := db.Exec(statement, args...); err != nil {
		t.Fatal(err)
	}
}

func safetyCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var count int
	if err := db.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func safetyRecyclePayloads(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT id, payload_json FROM recycle_bin_items`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	items := make(map[string]string)
	for rows.Next() {
		var id, payload string
		if err := rows.Scan(&id, &payload); err != nil {
			t.Fatal(err)
		}
		items[id] = payload
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return items
}

func (f *backupSafetyFixture) deleteDeviceSnapshot(t *testing.T, batch string, duplicateLink bool) string {
	t.Helper()
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if duplicateLink {
		if err := SnapshotLinkToRecycleBinWithBatchTx(tx, "link", batch); err != nil {
			t.Fatal(err)
		}
	}
	if err := SnapshotDeviceToRecycleBinWithBatchTx(tx, "a", batch); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id=NULL WHERE occupied_link_id='link';
		DELETE FROM project_links WHERE id='link'; DELETE FROM project_devices WHERE id='a';`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var itemID string
	if err := f.db.QueryRow(`SELECT id FROM recycle_bin_items WHERE item_type='device'`).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	return itemID
}

func TestBackupSafetyRecycleSQLFailuresRollbackWholeRestore(t *testing.T) {
	for _, batch := range []bool{false, true} {
		for _, failure := range []string{"query", "insert", "occupied_update", "recycle_cleanup"} {
			t.Run(fmt.Sprintf("batch=%v/%s", batch, failure), func(t *testing.T) {
				f := newBackupSafetyFixture(t)
				batchID := ""
				if batch {
					batchID = "batch"
				}
				itemID := f.deleteDeviceSnapshot(t, batchID, failure == "recycle_cleanup")
				before := safetyRecyclePayloads(t, f.db)
				linkTable := "project_links"
				switch failure {
				case "query":
					mustSafetyExec(t, f.db, `ALTER TABLE project_links RENAME TO links_unavailable`)
					linkTable = "links_unavailable"
				case "insert":
					mustSafetyExec(t, f.db, `CREATE TRIGGER injected_failure BEFORE INSERT ON project_links
						BEGIN SELECT RAISE(ABORT, 'injected insert failure'); END;`)
				case "occupied_update":
					mustSafetyExec(t, f.db, `CREATE TRIGGER injected_failure BEFORE UPDATE OF occupied_link_id ON device_interfaces
						WHEN NEW.occupied_link_id IS NOT NULL BEGIN SELECT RAISE(ABORT, 'injected occupied update failure'); END;`)
				case "recycle_cleanup":
					mustSafetyExec(t, f.db, `CREATE TRIGGER injected_failure BEFORE DELETE ON recycle_bin_items
						WHEN OLD.item_type='link' BEGIN SELECT RAISE(ABORT, 'injected recycle cleanup failure'); END;`)
				}
				for retry := 0; retry < 2; retry++ {
					var err error
					if batch {
						_, err = f.backups.RestoreRecycleBatch(f.project.ID, batchID)
					} else {
						_, err = f.backups.RestoreRecycleBinItem(f.project.ID, itemID)
					}
					if err == nil {
						t.Fatal("SQL failure was committed as a skipped port conflict")
					}
					if failure != "query" && !strings.Contains(err.Error(), "injected") {
						t.Fatalf("lost SQL error: %v", err)
					}
					if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_devices WHERE id='a'`); got != 0 {
						t.Fatalf("device insert survived rollback: %d", got)
					}
					if got := safetyCount(t, f.db, "SELECT COUNT(*) FROM "+linkTable); got != 0 {
						t.Fatalf("link insert survived rollback: %d", got)
					}
					if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM device_interfaces WHERE occupied_link_id IS NOT NULL`); got != 0 {
						t.Fatalf("port occupancy survived rollback: %d", got)
					}
					if after := safetyRecyclePayloads(t, f.db); !reflect.DeepEqual(before, after) {
						t.Fatalf("retry changed recycle IDs or payloads: before=%v after=%v", before, after)
					}
				}
				if failure == "query" {
					mustSafetyExec(t, f.db, `ALTER TABLE links_unavailable RENAME TO project_links`)
				} else {
					mustSafetyExec(t, f.db, `DROP TRIGGER injected_failure`)
				}
				var result *model.RestoreRecycleResult
				var err error
				if batch {
					result, err = f.backups.RestoreRecycleBatch(f.project.ID, batchID)
				} else {
					result, err = f.backups.RestoreRecycleBinItem(f.project.ID, itemID)
				}
				if err != nil || result.RestoredDevices != 1 || result.RestoredLinks != 1 {
					t.Fatalf("original snapshot could not be retried after fixing SQL failure: result=%+v err=%v", result, err)
				}
			})
		}
	}
}

func TestBackupSafetyPortConflictRetentionAndIdempotentLinks(t *testing.T) {
	f := newBackupSafetyFixture(t)
	itemID := f.deleteDeviceSnapshot(t, "", true)
	mustSafetyExec(t, f.db, `INSERT INTO project_devices (id, hostname, category, model) VALUES ('c','C','Switch','test');
		INSERT INTO device_interfaces (id, device_id, port_name, connector, port_rate) VALUES ('c1','c','1','RJ45','1G');
		INSERT INTO project_links (id, src_device_id, src_interface_id, dst_device_id, dst_interface_id) VALUES ('other','c','c1','b','b1');
		UPDATE device_interfaces SET occupied_link_id='other' WHERE id IN ('c1','b1');`)
	result, err := f.backups.RestoreRecycleBinItem(f.project.ID, itemID)
	if err != nil || result.RestoredDevices != 1 || result.RestoredLinks != 0 || len(result.SkippedLinks) != 1 {
		t.Fatalf("expected recoverable partial restore: result=%+v err=%v", result, err)
	}
	if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM recycle_bin_items WHERE entity_id='link'`); got != 1 {
		t.Fatalf("conflict duplicated independent snapshots: %d", got)
	}
	var linkItem string
	if err := f.db.QueryRow(`SELECT id FROM recycle_bin_items WHERE entity_id='link'`).Scan(&linkItem); err != nil {
		t.Fatal(err)
	}
	before := safetyRecyclePayloads(t, f.db)
	for i := 0; i < 2; i++ {
		if _, err := f.backups.RestoreRecycleBinItem(f.project.ID, linkItem); err == nil {
			t.Fatal("occupied port restoration unexpectedly succeeded")
		}
		if !reflect.DeepEqual(before, safetyRecyclePayloads(t, f.db)) {
			t.Fatal("retry amplified or changed the conflict snapshot")
		}
	}
	mustSafetyExec(t, f.db, `DELETE FROM project_links WHERE id='other'; UPDATE device_interfaces SET occupied_link_id=NULL WHERE occupied_link_id='other';`)
	if result, err := f.backups.RestoreRecycleBinItem(f.project.ID, linkItem); err != nil || result.RestoredLinks != 1 {
		t.Fatalf("conflict was not recoverable after port became free: %+v %v", result, err)
	}
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := SnapshotLinkToRecycleBinTx(tx, "link"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(`SELECT id FROM recycle_bin_items WHERE entity_id='link'`).Scan(&linkItem); err != nil {
		t.Fatal(err)
	}
	result, err = f.backups.RestoreRecycleBinItem(f.project.ID, linkItem)
	if err != nil || result.RestoredLinks != 0 {
		t.Fatalf("duplicate existing link should be consumed idempotently: %+v %v", result, err)
	}
	if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_links`); got != 1 {
		t.Fatalf("duplicate recovery created new link IDs: %d", got)
	}
	if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM recycle_bin_items`); got != 0 {
		t.Fatalf("duplicate recovery left stale recycle items: %d", got)
	}
}

func TestBackupSafetyRestoreRejectsConflictingIDsAndStaleOccupancy(t *testing.T) {
	for _, conflict := range []string{"same_id", "opposite_endpoint", "recycled_id_on_other_link"} {
		t.Run(conflict, func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			tx, err := f.db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			if err := SnapshotLinkToRecycleBinTx(tx, "link"); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(`DELETE FROM project_links; UPDATE device_interfaces SET occupied_link_id=NULL;`); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			switch conflict {
			case "same_id":
				mustSafetyExec(t, f.db, `INSERT INTO project_links (id,src_device_id,src_interface_id,dst_device_id,dst_interface_id)
					VALUES ('link','a','a2','b','b2')`)
			case "opposite_endpoint":
				// a1 is used as destination with an intentionally stale NULL marker.
				mustSafetyExec(t, f.db, `INSERT INTO project_links (id,src_device_id,src_interface_id,dst_device_id,dst_interface_id)
					VALUES ('other','b','b2','a','a1')`)
			case "recycled_id_on_other_link":
				mustSafetyExec(t, f.db, `INSERT INTO project_links (id,src_device_id,src_interface_id,dst_device_id,dst_interface_id)
					VALUES ('other','b','b2','a','a1'); UPDATE device_interfaces SET occupied_link_id='link' WHERE id='a1'`)
			}
			var itemID string
			if err := f.db.QueryRow(`SELECT id FROM recycle_bin_items WHERE entity_id='link'`).Scan(&itemID); err != nil {
				t.Fatal(err)
			}
			before := safetyRecyclePayloads(t, f.db)
			if _, err := f.backups.RestoreRecycleBinItem(f.project.ID, itemID); err == nil {
				t.Fatal("conflicting IDs or stale occupancy allowed duplicate port use")
			}
			if !reflect.DeepEqual(before, safetyRecyclePayloads(t, f.db)) {
				t.Fatal("conflict consumed the original recovery snapshot")
			}
			if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_links`); got != 1 {
				t.Fatalf("conflict generated an extra link ID: %d", got)
			}
		})
	}
}

func TestBackupSafetyBatchConflictingSnapshotsRollbackInsteadOfBlindDeduplication(t *testing.T) {
	f := newBackupSafetyFixture(t)
	f.deleteDeviceSnapshot(t, "batch", true)
	var id, payload string
	if err := f.db.QueryRow(`SELECT id,payload_json FROM recycle_bin_items WHERE item_type='link'`).Scan(&id, &payload); err != nil {
		t.Fatal(err)
	}
	var conflicting recycleLinkSnapshot
	if err := json.Unmarshal([]byte(payload), &conflicting); err != nil {
		t.Fatal(err)
	}
	conflicting.SrcInterfaceID, conflicting.DstInterfaceID = "a2", "b2"
	changed, err := json.Marshal(conflicting)
	if err != nil {
		t.Fatal(err)
	}
	mustSafetyExec(t, f.db, `UPDATE recycle_bin_items SET payload_json=? WHERE id=?`, string(changed), id)
	before := safetyRecyclePayloads(t, f.db)
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := f.backups.RestoreRecycleBatch(f.project.ID, "batch"); err == nil || !strings.Contains(err.Error(), "端点不同") {
			t.Fatalf("ambiguous duplicate snapshots were silently deduplicated: %v", err)
		}
		if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_devices WHERE id='a'`); got != 0 {
			t.Fatalf("ambiguous batch committed a partial device restore: %d", got)
		}
		if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_links`); got != 0 {
			t.Fatalf("ambiguous batch committed an arbitrary link snapshot: %d", got)
		}
		if !reflect.DeepEqual(before, safetyRecyclePayloads(t, f.db)) {
			t.Fatal("ambiguous batch discarded a recovery snapshot")
		}
	}
}

func TestBackupSafetyDeviceRestoreKeepsConflictingHistoricalLinkSnapshots(t *testing.T) {
	for _, occupied := range []bool{false, true} {
		t.Run(fmt.Sprintf("occupied=%v", occupied), func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			deviceItem := f.deleteDeviceSnapshot(t, "", true)
			var id, payload string
			if err := f.db.QueryRow(`SELECT id,payload_json FROM recycle_bin_items WHERE item_type='link'`).Scan(&id, &payload); err != nil {
				t.Fatal(err)
			}
			var historical recycleLinkSnapshot
			if err := json.Unmarshal([]byte(payload), &historical); err != nil {
				t.Fatal(err)
			}
			historical.SrcInterfaceID, historical.DstInterfaceID = "a2", "b2"
			changed, err := json.Marshal(historical)
			if err != nil {
				t.Fatal(err)
			}
			mustSafetyExec(t, f.db, `UPDATE recycle_bin_items SET payload_json=? WHERE id=?`, string(changed), id)
			if occupied {
				mustSafetyExec(t, f.db, `UPDATE device_interfaces SET occupied_link_id='other' WHERE id='b1'`)
			}
			before := safetyRecyclePayloads(t, f.db)
			if _, err := f.backups.RestoreRecycleBinItem(f.project.ID, deviceItem); err == nil || !strings.Contains(err.Error(), "端点不同") {
				t.Fatalf("conflicting historical snapshot was silently replaced or deleted: %v", err)
			}
			if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_devices WHERE id='a'`); got != 0 {
				t.Fatal("conflicting historical snapshot committed a partial device restore")
			}
			if !reflect.DeepEqual(before, safetyRecyclePayloads(t, f.db)) {
				t.Fatal("conflicting historical snapshot was lost")
			}
		})
	}
}

func TestBackupSafetyRestoreRegistryFailuresPreserveLiveState(t *testing.T) {
	for _, failure := range []string{"update", "commit"} {
		t.Run(failure, func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			backup, err := f.backups.CreateBackup(f.project.ID, "original")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.projects.UpdateProject(f.project.ID, &model.ProjectRegistry{Name: "live name"}); err != nil {
				t.Fatal(err)
			}
			mustSafetyExec(t, f.db, `INSERT INTO project_devices (id, hostname, category, model) VALUES ('c','C','Switch','live');`)
			if failure == "update" {
				mustSafetyExec(t, f.global, `CREATE TRIGGER registry_failure BEFORE UPDATE ON projects_registry
					BEGIN SELECT RAISE(ABORT, 'injected registry update failure'); END;`)
			} else {
				mustSafetyExec(t, f.global, `CREATE TABLE guard_parent (id INTEGER PRIMARY KEY);
					CREATE TABLE guard_child (id INTEGER REFERENCES guard_parent(id) DEFERRABLE INITIALLY DEFERRED);
					CREATE TRIGGER registry_failure AFTER UPDATE ON projects_registry
					BEGIN INSERT INTO guard_child VALUES (99); END;`)
			}
			for attempt := 0; attempt < 2; attempt++ {
				if err := f.backups.RestoreBackup(f.project.ID, backup.ID); err == nil {
					t.Fatal("registry failure returned successful restore")
				}
				db, err := f.manager.GetProjectDB(f.project.ID)
				if err != nil {
					t.Fatal(err)
				}
				if got := safetyCount(t, db, `SELECT COUNT(*) FROM project_devices`); got != 3 {
					t.Fatalf("failed restore overwrote live device data: %d", got)
				}
				meta, err := readProjectMetaChecked(db)
				if err != nil || meta.Name != "live name" {
					t.Fatalf("failed restore overwrote live metadata: %+v %v", meta, err)
				}
				var name string
				if err := f.global.QueryRow(`SELECT name FROM projects_registry WHERE id=?`, f.project.ID).Scan(&name); err != nil || name != meta.Name {
					t.Fatalf("registry/file metadata diverged: %q %+v %v", name, meta, err)
				}
				if failure == "commit" && safetyCount(t, f.global, `SELECT COUNT(*) FROM guard_child`) != 0 {
					t.Fatal("failed COMMIT left a SQLite transaction active")
				}
			}
			mustSafetyExec(t, f.global, `DROP TRIGGER registry_failure`)
			if err := f.backups.RestoreBackup(f.project.ID, backup.ID); err != nil {
				t.Fatalf("restore retry failed after repairing registry: %v", err)
			}
			db, err := f.manager.GetProjectDB(f.project.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := safetyCount(t, db, `SELECT COUNT(*) FROM project_devices`); got != 2 {
				t.Fatalf("successful restore did not replace live data: %d", got)
			}
		})
	}
}

func TestBackupSafetyDeleteKeepsHistoryAndAbortsOnArchiveOrSQLFailure(t *testing.T) {
	f := newBackupSafetyFixture(t)
	backup, err := f.backups.CreateBackup(f.project.ID, "keep")
	if err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(f.cfg.BackupsDir, f.project.ID, backup.ID)
	archiveDir := filepath.Join(f.cfg.BackupsDir, "_deleted_projects")
	if err := os.WriteFile(archiveDir, []byte("blocked archive directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.projects.DeleteProject(f.project.ID); err == nil {
		t.Fatal("archive failure allowed deletion")
	}
	if got := safetyCount(t, f.global, `SELECT COUNT(*) FROM projects_registry`); got != 1 {
		t.Fatal("archive failure removed registry row")
	}
	if err := os.Remove(archiveDir); err != nil {
		t.Fatal(err)
	}
	mustSafetyExec(t, f.global, `CREATE TRIGGER delete_failure BEFORE DELETE ON projects_registry BEGIN SELECT RAISE(ABORT, 'injected delete failure'); END;`)
	if err := f.projects.DeleteProject(f.project.ID); err == nil {
		t.Fatal("registry SQL failure allowed deletion")
	}
	db, err := f.manager.GetProjectDB(f.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := safetyCount(t, db, `SELECT COUNT(*) FROM project_devices`); got != 2 {
		t.Fatalf("failed delete changed project data: %d", got)
	}
	mustSafetyExec(t, f.global, `DROP TRIGGER delete_failure`)
	if err := f.projects.DeleteProject(f.project.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backupPath); err != nil {
		t.Fatalf("project deletion erased retained backup history: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.cfg.ProjectsDir, f.project.DBFilename)); !os.IsNotExist(err) {
		t.Fatalf("deleted project's live file remains: %v", err)
	}
	if got := safetyCount(t, f.global, `SELECT COUNT(*) FROM projects_registry`); got != 0 {
		t.Fatalf("successful deletion retained registry: %d", got)
	}
	entries, err := os.ReadDir(archiveDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("final recovery archive missing: %v", err)
	}
}

func TestBackupSafetyBusyCheckpointAbortsBackupCloneExportAndDiff(t *testing.T) {
	f := newBackupSafetyFixture(t)
	mustSafetyExec(t, f.db, `PRAGMA busy_timeout=1`)
	livePath := filepath.Join(f.cfg.ProjectsDir, f.project.DBFilename)
	reader, err := database.OpenExistingSQLite(livePath, true)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	tx, err := reader.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_devices`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	mustSafetyExec(t, f.db, `INSERT INTO project_devices (id, hostname, category, model) VALUES ('c','C','Switch','before export');`)
	if _, err := f.backups.CreateBackup(f.project.ID, "busy"); err == nil {
		t.Fatal("backup ignored busy checkpoint")
	}
	if _, err := f.projects.CloneProject(f.project.ID, "clone"); err == nil {
		t.Fatal("clone ignored busy checkpoint")
	}
	if path, _, err := f.projects.ExportProjectFile(f.project.ID); err == nil || path != "" {
		t.Fatalf("export ignored checkpoint or returned a live path: path=%q err=%v", path, err)
	}
	diff := NewDesignDiffService(f.manager, f.projects, f.backups)
	if _, err := diff.CompareSnapshots(f.project.ID, "current", "current"); err == nil {
		t.Fatal("diff ignored busy checkpoint")
	}
	if got := safetyCount(t, f.global, `SELECT COUNT(*) FROM projects_registry`); got != 1 {
		t.Fatalf("failed clone registered a project: %d", got)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	path, _, err := f.projects.ExportProjectFile(f.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	if filepath.Clean(path) == filepath.Clean(livePath) {
		t.Fatal("export returned mutable live file")
	}
	mustSafetyExec(t, f.db, `UPDATE project_devices SET model='after export' WHERE id='c'`)
	devices, _, err := loadSnapshotState(path)
	if err != nil || devices["C"].Model != "before export" {
		t.Fatalf("export changed with live project: %v %v", devices, err)
	}
	clone, err := f.projects.CloneProject(f.project.ID, "clone")
	if err != nil || clone.DeviceCount != 3 {
		t.Fatalf("clone lost latest committed data: %+v %v", clone, err)
	}
	report, err := diff.CompareSnapshots(f.project.ID, "", "CURRENT")
	if err != nil || report.ModifiedDevices != 0 || report.ModifiedLinks != 0 {
		t.Fatalf("same current snapshot differs from itself: %+v %v", report, err)
	}
}

func TestBackupSafetyCloneMetadataFailureAndMissingDiffNeverCreateProjects(t *testing.T) {
	f := newBackupSafetyFixture(t)
	mustSafetyExec(t, f.db, `CREATE TRIGGER fail_clone_metadata BEFORE INSERT ON project_meta WHEN NEW.key='name'
		BEGIN SELECT RAISE(ABORT, 'injected clone metadata failure'); END;`)
	if _, err := f.projects.CloneProject(f.project.ID, "clone"); err == nil || !strings.Contains(err.Error(), "injected") {
		t.Fatalf("clone swallowed metadata failure: %v", err)
	}
	if got := safetyCount(t, f.global, `SELECT COUNT(*) FROM projects_registry`); got != 1 {
		t.Fatal("failed clone was registered")
	}
	files, err := filepath.Glob(filepath.Join(f.cfg.ProjectsDir, "*.ltopo"))
	if err != nil || len(files) != 1 {
		t.Fatalf("failed clone left orphan project files: %v %v", files, err)
	}
	missing := filepath.Join(t.TempDir(), "missing.ltopo")
	if _, _, err := loadSnapshotState(missing); err == nil {
		t.Fatal("missing diff source was accepted")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("diff created an empty missing source: %v", err)
	}
}
