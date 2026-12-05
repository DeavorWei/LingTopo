package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/config"
)

func newCheckpointFixture(t *testing.T) (*ProjectDBManager, *sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "project #一.ltopo")
	global, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	global.SetMaxOpenConns(1)
	if _, err := global.Exec(`CREATE TABLE projects_registry (id TEXT PRIMARY KEY, db_filename TEXT NOT NULL);
		INSERT INTO projects_registry VALUES ('project', 'project #一.ltopo');`); err != nil {
		t.Fatal(err)
	}
	writer, err := OpenAndMigrateProjectFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(`PRAGMA wal_autocheckpoint=0; CREATE TABLE checkpoint_probe (value TEXT);`); err != nil {
		t.Fatal(err)
	}
	manager := NewProjectDBManager(global, dir)
	t.Cleanup(func() {
		_ = manager.CloseAll()
		_ = writer.Close()
		_ = global.Close()
	})
	return manager, writer, path
}

func TestCheckpointUncachedProjectFlushesByPath(t *testing.T) {
	manager, writer, path := newCheckpointFixture(t)
	if _, err := writer.Exec(`INSERT INTO checkpoint_probe VALUES ('unflushed')`); err != nil {
		t.Fatal(err)
	}
	if len(manager.GetOpenProjectIDs()) != 0 {
		t.Fatal("fixture must not cache the external writer")
	}
	if err := manager.CheckpointProject("project"); err != nil {
		t.Fatal(err)
	}
	// Copy only the main file; reading the source with SQLite would also read
	// its WAL and could conceal a no-op checkpoint.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(t.TempDir(), "main-only.ltopo")
	if err := os.WriteFile(copyPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	copyDB, err := OpenExistingSQLite(copyPath, true)
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var value string
	if err := copyDB.QueryRow(`SELECT value FROM checkpoint_probe`).Scan(&value); err != nil || value != "unflushed" {
		t.Fatalf("uncached WAL was not flushed into main file: value=%q err=%v", value, err)
	}
}

func TestCheckpointBusyAbortsCloseAndSwap(t *testing.T) {
	manager, _, path := newCheckpointFixture(t)
	db, err := manager.GetProjectDB("project")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA busy_timeout=1`); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenExistingSQLite(path, true)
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
	if err := tx.QueryRow(`SELECT COUNT(*) FROM checkpoint_probe`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO checkpoint_probe VALUES ('after-reader')`); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []struct {
		name string
		run  func() error
	}{
		{"checkpoint", func() error { return manager.CheckpointProject("project") }},
		{"close", func() error { return manager.CloseProject("project") }},
		{"swap", func() error {
			return manager.SwapProjectFile("project", func() error {
				t.Error("busy checkpoint must abort before swapping files")
				return nil
			})
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			if err := operation.run(); err == nil || !strings.Contains(err.Error(), "busy=1") {
				t.Fatalf("expected SQLite busy result to be an error, got %v", err)
			}
			if got := len(manager.GetOpenProjectIDs()); got != 1 {
				t.Fatalf("failed checkpoint evicted the live handle: %d", got)
			}
		})
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := manager.CloseProject("project"); err != nil {
		t.Fatalf("close after releasing reader failed: %v", err)
	}
}

func TestCloseAllReportsBusyCheckpointInsteadOfClaimingSuccess(t *testing.T) {
	manager, _, path := newCheckpointFixture(t)
	db, err := manager.GetProjectDB("project")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA busy_timeout=1`); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenExistingSQLite(path, true)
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
	if err := tx.QueryRow(`SELECT COUNT(*) FROM checkpoint_probe`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO checkpoint_probe VALUES ('busy close-all')`); err != nil {
		t.Fatal(err)
	}
	if err := manager.CloseAll(); err == nil || !strings.Contains(err.Error(), "busy=1") {
		t.Fatalf("shutdown silently ignored the busy checkpoint result: %v", err)
	}
	if err := db.Ping(); err == nil {
		t.Fatalf("shutdown did not close connection after reporting its error: %v", err)
	}
}

func TestExistingSQLiteNeverCreatesMissingFiles(t *testing.T) {
	manager, writer, path := newCheckpointFixture(t)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, readOnly := range []bool{true, false} {
		if db, err := OpenExistingSQLite(path, readOnly); err == nil {
			db.Close()
			t.Fatalf("missing source was opened with readOnly=%v", readOnly)
		}
	}
	if _, err := manager.GetProjectDB("project"); err == nil {
		t.Fatal("missing registered database was silently re-created")
	}
	if err := manager.CheckpointProject("project"); err == nil {
		t.Fatal("missing uncached project checkpoint returned success")
	}
	if err := SnapshotSQLiteFile(path, filepath.Join(t.TempDir(), "copy.ltopo")); err == nil {
		t.Fatal("snapshot of a missing source returned success")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("opening missing project created a file: %v", err)
	}
}

func TestMigrationSnapshotFailurePreventsVersionAdvance(t *testing.T) {
	_, db, path := newCheckpointFixture(t)
	oldVersion := config.ProjectSchemaVersion - 1
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version=%d`, oldVersion)); err != nil {
		t.Fatal(err)
	}
	blockedDir := filepath.Join(filepath.Dir(path), "_migrations")
	if err := os.WriteFile(blockedDir, []byte("block migration directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := MigrateProjectDB(db, path); err == nil || !strings.Contains(err.Error(), "迁移前备份") {
		t.Fatalf("expected migration snapshot error, got %v", err)
	}
	if got, err := readUserVersion(db); err != nil || got != oldVersion {
		t.Fatalf("failed backup advanced schema version: got=%d err=%v", got, err)
	}
	if err := backupBeforeMigration(db, filepath.Join(t.TempDir(), "missing.db"), 1, 2); err == nil {
		t.Fatal("source stat errors were silently ignored")
	}
}

func TestMigrationBusyCheckpointPreventsSnapshotAndUpgrade(t *testing.T) {
	_, db, path := newCheckpointFixture(t)
	if _, err := db.Exec(`PRAGMA user_version=5; PRAGMA busy_timeout=1`); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenExistingSQLite(path, true)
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
	if err := tx.QueryRow(`SELECT COUNT(*) FROM checkpoint_probe`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO checkpoint_probe VALUES ('busy migration')`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateProjectDB(db, path); err == nil || !strings.Contains(err.Error(), "busy=1") {
		t.Fatalf("expected busy migration checkpoint rejection, got %v", err)
	}
	if got, err := readUserVersion(db); err != nil || got != 5 {
		t.Fatalf("failed checkpoint advanced schema version: got=%d err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "_migrations")); !os.IsNotExist(err) {
		t.Fatalf("migration started copying after checkpoint failed: %v", err)
	}
}

func TestGlobalMigrationPreflightErrorsPreserveVersion(t *testing.T) {
	for _, failure := range []string{"snapshot", "checkpoint"} {
		t.Run(failure, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "global.db")
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer db.Close()
			if _, err := db.Exec(fmt.Sprintf(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=1; PRAGMA wal_autocheckpoint=0;
				CREATE TABLE projects_registry (id TEXT PRIMARY KEY, db_filename TEXT);
				PRAGMA user_version=%d;`, config.GlobalSchemaVersion-1)); err != nil {
				t.Fatal(err)
			}
			if failure == "snapshot" {
				if err := os.WriteFile(filepath.Join(filepath.Dir(path), "_migrations"), []byte("blocked"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				reader, err := OpenExistingSQLite(path, true)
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
				if err := tx.QueryRow(`SELECT COUNT(*) FROM projects_registry`).Scan(&count); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`INSERT INTO projects_registry VALUES ('p','p.ltopo')`); err != nil {
					t.Fatal(err)
				}
			}
			if err := MigrateGlobalDB(db, path); err == nil {
				t.Fatal("global migration ignored its failed safety preflight")
			}
			if got, err := readUserVersion(db); err != nil || got != config.GlobalSchemaVersion-1 {
				t.Fatalf("failed safety preflight advanced global schema: version=%d err=%v", got, err)
			}
			if exists, err := tableExists(db, "global_meta"); err != nil || exists {
				t.Fatalf("failed safety preflight started schema migration: exists=%v err=%v", exists, err)
			}
		})
	}
}

func TestSQLiteSnapshotReadsCommittedWALAndPreservesDestinationOnFailure(t *testing.T) {
	_, db, path := newCheckpointFixture(t)
	if _, err := db.Exec(`INSERT INTO checkpoint_probe VALUES ('committed')`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO checkpoint_probe VALUES ('uncommitted')`); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "snapshot.ltopo")
	if err := SnapshotSQLiteFile(path, destination); err != nil {
		t.Fatal(err)
	}
	copyDB, err := OpenExistingSQLite(destination, true)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := copyDB.QueryRow(`SELECT COUNT(*) FROM checkpoint_probe`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("snapshot included uncommitted data or lost WAL: count=%d err=%v", count, err)
	}
	copyDB.Close()
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := SnapshotSQLite(db, destination); err == nil {
		t.Fatal("snapshot of closed connection returned success")
	}
	copyDB, err = OpenExistingSQLite(destination, true)
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	if err := copyDB.QueryRow(`SELECT COUNT(*) FROM checkpoint_probe`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("failed snapshot clobbered destination: count=%d err=%v", count, err)
	}
}
