package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/glebarez/go-sqlite"
	"lingtopo/internal/config"
)

func TestMigrateProjectDB_V1ToV2AndBackupAndIdempotent(t *testing.T) {
	tmp := t.TempDir()
	projDir := filepath.Join(tmp, "projects")
	backupsDir := filepath.Join(tmp, "backups")
	if err := os.MkdirAll(projDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(backupsDir, 0755); err != nil {
		t.Fatal(err)
	}

	ltopoPath := filepath.Join(projDir, "legacy.ltopo")
	// Create a v1 (user_version=0) legacy project database without status/serial_no/tier/recycle_bin_items
	db, err := sql.Open("sqlite", ltopoPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE project_devices (
			id TEXT PRIMARY KEY,
			hostname TEXT NOT NULL UNIQUE,
			template_id TEXT NOT NULL DEFAULT '',
			template_snapshot_json TEXT NOT NULL DEFAULT '{}',
			vendor TEXT NOT NULL DEFAULT '',
			category TEXT NOT NULL,
			form_factor TEXT NOT NULL DEFAULT 'fixed',
			model TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT '',
			region TEXT NOT NULL DEFAULT '',
			room TEXT NOT NULL DEFAULT '',
			cabinet TEXT NOT NULL DEFAULT '',
			u_start INTEGER,
			u_height INTEGER NOT NULL DEFAULT 1,
			mgmt_ip TEXT NOT NULL DEFAULT '',
			chassis_ready INTEGER NOT NULL DEFAULT 1,
			on_canvas INTEGER NOT NULL DEFAULT 0,
			canvas_x REAL NOT NULL DEFAULT 0,
			canvas_y REAL NOT NULL DEFAULT 0,
			remark TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT ''
		);
		INSERT INTO project_devices (id, hostname, category, model) VALUES ('d1', 'Legacy-SW01', 'Switch', 'S6730');
	`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// Open via OpenAndMigrateProjectFile -> should backup, migrate to v2, and preserve data
	migrated, err := OpenAndMigrateProjectFile(ltopoPath)
	if err != nil {
		t.Fatalf("OpenAndMigrateProjectFile failed: %v", err)
	}
	defer migrated.Close()

	ver, err := readUserVersion(migrated)
	if err != nil || ver != config.ProjectSchemaVersion {
		t.Fatalf("expected user_version=%d, got %d (err=%v)", config.ProjectSchemaVersion, ver, err)
	}

	var status, serialNo, tier, canvasColor string
	if err := migrated.QueryRow(`SELECT status, serial_no, tier, canvas_color FROM project_devices WHERE id='d1'`).Scan(&status, &serialNo, &tier, &canvasColor); err != nil {
		t.Fatalf("query migrated columns failed: %v", err)
	}
	if status != "new" {
		t.Fatalf("expected legacy device status defaulted to 'new', got %q", status)
	}

	// Verify recycle_bin_items & canvas_annotations tables exist
	hasRB, err := tableExists(migrated, "recycle_bin_items")
	if err != nil || !hasRB {
		t.Fatalf("expected recycle_bin_items table to exist after migration")
	}
	hasAnn, err := tableExists(migrated, "canvas_annotations")
	if err != nil || !hasAnn {
		t.Fatalf("expected canvas_annotations table to exist after migration")
	}
	hasLayouts, err := tableExists(migrated, "canvas_layouts")
	if err != nil || !hasLayouts {
		t.Fatalf("expected canvas_layouts table to exist after migration")
	}
	var batchIDVal string
	if err := migrated.QueryRow(`SELECT COALESCE(batch_id, '') FROM recycle_bin_items LIMIT 1`).Scan(&batchIDVal); err != nil && err != sql.ErrNoRows {
		t.Fatalf("expected recycle_bin_items.batch_id column after v5 migration, got err=%v", err)
	}
	var idxCnt int
	if err := migrated.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_recycle_bin_batch'`).Scan(&idxCnt); err != nil || idxCnt == 0 {
		t.Fatalf("expected idx_recycle_bin_batch index after v5 migration, got cnt=%d err=%v", idxCnt, err)
	}

	// Verify pre-migration backup was created under backups/_migrations/
	migDir := filepath.Join(backupsDir, "_migrations")
	entries, err := os.ReadDir(migDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected pre-migration backup in %s, got err=%v entries=%d", migDir, err, len(entries))
	}

	// Idempotent re-open should succeed cleanly
	_ = migrated.Close()
	reopened, err := OpenAndMigrateProjectFile(ltopoPath)
	if err != nil {
		t.Fatalf("idempotent re-open failed: %v", err)
	}
	_ = reopened.Close()
}

func TestMigrateDB_RejectsHigherVersion(t *testing.T) {
	tmp := t.TempDir()
	futurePath := filepath.Join(tmp, "future.ltopo")

	db, err := sql.Open("sqlite", futurePath)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`PRAGMA user_version = 999;`)
	_ = db.Close()

	_, err = OpenAndMigrateProjectFile(futurePath)
	if err == nil || !strings.Contains(err.Error(), "高于当前") {
		t.Fatalf("expected friendly higher-version rejection error, got: %v", err)
	}
}

func TestOpenGlobalDB_SeedsMediaDictsAndSetsVersion(t *testing.T) {
	tmp := t.TempDir()
	gdbPath := filepath.Join(tmp, "global.db")
	db, err := OpenGlobalDB(gdbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB failed: %v", err)
	}
	defer db.Close()

	ver, err := readUserVersion(db)
	if err != nil || ver != config.GlobalSchemaVersion {
		t.Fatalf("expected global user_version=%d, got %d", config.GlobalSchemaVersion, ver)
	}

	var opticCount, fiberCount, aliasCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM optic_module_dict`).Scan(&opticCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM fiber_type_dict`).Scan(&fiberCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM port_alias_dict`).Scan(&aliasCount)
	if opticCount < 20 || fiberCount < 15 || aliasCount < 20 {
		t.Fatalf("expected seeded dicts, got optics=%d fibers=%d aliases=%d", opticCount, fiberCount, aliasCount)
	}
}
