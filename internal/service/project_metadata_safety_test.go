package service

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func assertProjectMetadataName(t *testing.T, f *backupSafetyFixture, want string) {
	t.Helper()
	var registryName string
	if err := f.global.QueryRow("SELECT name FROM projects_registry WHERE id=?", f.project.ID).Scan(&registryName); err != nil {
		t.Fatal(err)
	}
	meta, err := readProjectMetaChecked(f.db)
	if err != nil || registryName != want || meta.Name != want {
		t.Fatalf("registry and project diverged: registry=%q metadata=%q want=%q err=%v", registryName, meta.Name, want, err)
	}
}

func TestProjectMetadataUpdateFailuresRollbackBothDatabases(t *testing.T) {
	for _, failure := range []string{"metadata", "registry", "commit"} {
		t.Run(failure, func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			var triggerDB = f.global
			switch failure {
			case "metadata":
				triggerDB = f.db
				mustSafetyExec(t, f.db, `CREATE TRIGGER metadata_failure BEFORE INSERT ON project_meta WHEN NEW.key='name'
					BEGIN SELECT RAISE(ABORT, 'injected metadata failure'); END;`)
			case "registry":
				mustSafetyExec(t, f.global, `CREATE TRIGGER metadata_failure BEFORE UPDATE ON projects_registry
					BEGIN SELECT RAISE(ABORT, 'injected registry failure'); END;`)
			case "commit":
				mustSafetyExec(t, f.global, `CREATE TABLE metadata_parent(id INTEGER PRIMARY KEY);
					CREATE TABLE metadata_child(id INTEGER REFERENCES metadata_parent(id) DEFERRABLE INITIALLY DEFERRED);
					CREATE TRIGGER metadata_failure AFTER UPDATE ON projects_registry BEGIN INSERT INTO metadata_child VALUES(99); END;`)
			}
			for attempt := 0; attempt < 2; attempt++ {
				if _, err := f.projects.UpdateProject(f.project.ID, &model.ProjectRegistry{Name: "changed"}); err == nil {
					t.Fatal("failed metadata update returned success")
				}
				assertProjectMetadataName(t, f, "original")
			}
			mustSafetyExec(t, triggerDB, "DROP TRIGGER metadata_failure")
			if _, err := f.projects.UpdateProject(f.project.ID, &model.ProjectRegistry{Name: "changed"}); err != nil {
				t.Fatalf("metadata retry failed: %v", err)
			}
			assertProjectMetadataName(t, f, "changed")
		})
	}
}

func TestProjectMetadataUpdateMissingFileDoesNotChangeRegistry(t *testing.T) {
	f := newBackupSafetyFixture(t)
	if err := f.manager.CloseProject(f.project.ID); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.cfg.ProjectsDir, f.project.DBFilename)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := f.projects.UpdateProject(f.project.ID, &model.ProjectRegistry{Name: "changed"}); err == nil {
		t.Fatal("missing project file returned successful metadata update")
	}
	var name string
	if err := f.global.QueryRow("SELECT name FROM projects_registry WHERE id=?", f.project.ID).Scan(&name); err != nil || name != "original" {
		t.Fatalf("missing file changed registry: %q %v", name, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("metadata update created a missing project file: %v", err)
	}
}

func TestProjectImportMetadataFailureLeavesSourceAndRegistryIntact(t *testing.T) {
	f := newBackupSafetyFixture(t)
	mustSafetyExec(t, f.db, `CREATE TRIGGER import_metadata_failure BEFORE INSERT ON project_meta WHEN NEW.key='name'
		BEGIN SELECT RAISE(ABORT, 'injected imported metadata failure'); END;`)
	source := filepath.Join(t.TempDir(), "source.ltopo")
	if err := f.manager.SnapshotProject(f.project.ID, source); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := f.projects.ImportProjectFile(source, "changed", false); err == nil || !strings.Contains(err.Error(), "injected") {
			t.Fatalf("import swallowed project metadata failure: %v", err)
		}
		if got := safetyCount(t, f.global, "SELECT COUNT(*) FROM projects_registry"); got != 1 {
			t.Fatalf("failed import registered project: %d", got)
		}
		entries, err := os.ReadDir(f.cfg.ProjectsDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), f.project.DBFilename) {
				t.Fatalf("failed import left an orphan: %s", entry.Name())
			}
		}
	}
	db, err := database.OpenExistingSQLite(source, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	meta, err := readProjectMetaChecked(db)
	if err != nil || meta.Name != "original" {
		t.Fatalf("import changed source: %+v %v", meta, err)
	}
}

func newProjectCatalogImport(t *testing.T) (*ProjectService, *model.ProjectRegistry, *sql.DB) {
	t.Helper()
	center, global := auditDeviceCenter(t)
	dir := t.TempDir()
	manager := database.NewProjectDBManager(global, dir)
	t.Cleanup(func() { _ = manager.CloseAll() })
	svc := NewProjectService(global, manager, center, dir)
	project, err := svc.CreateProject(&model.ProjectRegistry{Name: "catalog-import-source"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := manager.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	return svc, project, db
}

func projectCatalogSource(t *testing.T, svc *ProjectService, project *model.ProjectRegistry, db *sql.DB, snapshots ...string) string {
	t.Helper()
	for i, snapshot := range snapshots {
		id := string(rune('a' + i))
		mustSafetyExec(t, db, "INSERT INTO project_devices(id,hostname,category,model,template_snapshot_json) VALUES(?,?,'Accessory','test',?)", id, id, snapshot)
	}
	source := filepath.Join(t.TempDir(), "source.ltopo")
	if err := svc.projMgr.SnapshotProject(project.ID, source); err != nil {
		t.Fatal(err)
	}
	return source
}

func assertNoFailedProjectImport(t *testing.T, svc *ProjectService, project *model.ProjectRegistry) {
	t.Helper()
	if count := safetyCount(t, svc.globalDB, "SELECT COUNT(*) FROM projects_registry"); count != 1 {
		t.Fatalf("failed import registered project: %d", count)
	}
	entries, err := os.ReadDir(svc.projectsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), project.DBFilename) {
			t.Fatalf("failed import left orphan: %s", entry.Name())
		}
	}
}

func TestProjectCreateRegistryFailureCleansDatabase(t *testing.T) {
	svc, project, _ := newProjectCatalogImport(t)
	mustSafetyExec(t, svc.globalDB, `CREATE TRIGGER create_registry_failure BEFORE INSERT ON projects_registry BEGIN SELECT RAISE(ABORT, 'injected registry failure'); END;`)
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := svc.CreateProject(&model.ProjectRegistry{Name: "must-not-remain"}); err == nil {
			t.Fatal("registry failure returned successful project creation")
		}
		assertNoFailedProjectImport(t, svc, project)
	}
	mustSafetyExec(t, svc.globalDB, "DROP TRIGGER create_registry_failure")
	if _, err := svc.CreateProject(&model.ProjectRegistry{Name: "retry"}); err != nil {
		t.Fatalf("create retry: %v", err)
	}
}

func TestProjectImportCatalogCorruptionIsExplicit(t *testing.T) {
	for _, snapshot := range []string{"{broken", "null", "{\"category\":\"Accessory\",\"u_height\":1}"} {
		t.Run(snapshot, func(t *testing.T) {
			svc, project, db := newProjectCatalogImport(t)
			source := projectCatalogSource(t, svc, project, db, snapshot)
			if _, err := svc.ImportProjectFile(source, "imported", true); err == nil {
				t.Fatal("corrupt embedded template silently imported")
			}
			assertNoFailedProjectImport(t, svc, project)
		})
	}
}

func TestProjectImportCatalogAndRegistryCommitTogether(t *testing.T) {
	for _, failure := range []string{"template", "registry", "commit"} {
		t.Run(failure, func(t *testing.T) {
			svc, project, db := newProjectCatalogImport(t)
			var snapshots []string
			for _, name := range []string{"Import-Atomic-A", "Import-Atomic-B"} {
				raw, err := json.Marshal(&model.DeviceTemplate{Model: name, Category: "Accessory", UHeight: 1})
				if err != nil {
					t.Fatal(err)
				}
				snapshots = append(snapshots, string(raw))
			}
			source := projectCatalogSource(t, svc, project, db, snapshots...)
			switch failure {
			case "template":
				mustSafetyExec(t, svc.globalDB, `CREATE TRIGGER import_catalog_failure BEFORE INSERT ON device_templates WHEN NEW.model='Import-Atomic-B' BEGIN SELECT RAISE(ABORT, 'injected template failure'); END;`)
			case "registry":
				mustSafetyExec(t, svc.globalDB, `CREATE TRIGGER import_catalog_failure BEFORE INSERT ON projects_registry BEGIN SELECT RAISE(ABORT, 'injected registry failure'); END;`)
			case "commit":
				mustSafetyExec(t, svc.globalDB, `CREATE TABLE catalog_parent(id INTEGER PRIMARY KEY); CREATE TABLE catalog_child(id INTEGER REFERENCES catalog_parent(id) DEFERRABLE INITIALLY DEFERRED); CREATE TRIGGER import_catalog_failure AFTER INSERT ON projects_registry BEGIN INSERT INTO catalog_child VALUES(99); END;`)
			}
			for attempt := 0; attempt < 2; attempt++ {
				if _, err := svc.ImportProjectFile(source, "imported", true); err == nil {
					t.Fatal("catalog/registry failure returned success")
				}
				assertNoFailedProjectImport(t, svc, project)
				if count := safetyCount(t, svc.globalDB, "SELECT COUNT(*) FROM device_templates WHERE model LIKE 'Import-Atomic-%'"); count != 0 {
					t.Fatalf("failed import left partial templates: %d", count)
				}
			}
			mustSafetyExec(t, svc.globalDB, "DROP TRIGGER import_catalog_failure")
			result, err := svc.ImportProjectFile(source, "imported", true)
			if err != nil || result.SyncedCustomTemplates != 2 {
				t.Fatalf("retry: %+v %v", result, err)
			}
			result, err = svc.ImportProjectFile(source, "imported-again", true)
			if err != nil || result.SyncedCustomTemplates != 0 {
				t.Fatalf("idempotent sync: %+v %v", result, err)
			}
		})
	}
}
