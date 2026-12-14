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

func projectTagMigrationDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tags.ltopo")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := MigrateProjectDB(db, path); err != nil {
		t.Fatal(err)
	}
	return db, path
}

func TestProjectV7MigrationBackupAndIdempotency(t *testing.T) {
	db, path := projectTagMigrationDB(t)
	if _, err := db.Exec("ALTER TABLE project_devices DROP COLUMN tags_json; PRAGMA user_version=6; INSERT INTO project_devices(id,hostname,category,model) VALUES('d','Legacy','Switch','Model')"); err != nil {
		t.Fatal(err)
	}
	if err := MigrateProjectDB(db, path); err != nil {
		t.Fatal(err)
	}
	var raw, host string
	if err := db.QueryRow("SELECT tags_json,hostname FROM project_devices WHERE id='d'").Scan(&raw, &host); err != nil || raw != "[]" || host != "Legacy" {
		t.Fatalf("migration changed legacy row: %q %q %v", raw, host, err)
	}
	version, err := readUserVersion(db)
	if err != nil || version != config.ProjectSchemaVersion {
		t.Fatalf("version=%d %v", version, err)
	}
	backups, err := filepath.Glob(filepath.Join(filepath.Dir(path), "_migrations", fmt.Sprintf("*v6_to_v%d*", config.ProjectSchemaVersion)))
	if err != nil || len(backups) != 1 {
		t.Fatalf("migration backups=%v %v", backups, err)
	}
	backup, err := sql.Open("sqlite", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	oldVersion, err := readUserVersion(backup)
	if err != nil || oldVersion != 6 {
		t.Fatalf("backup version=%d %v", oldVersion, err)
	}
	var oldHost string
	if err := backup.QueryRow("SELECT hostname FROM project_devices WHERE id='d'").Scan(&oldHost); err != nil || oldHost != "Legacy" {
		t.Fatalf("backup content=%q %v", oldHost, err)
	}
	if err := MigrateProjectDB(db, path); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(filepath.Dir(path), "_migrations"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("idempotency made another backup: %v %v", entries, err)
	}
	// Repair an incomplete v7 schema too, without duplicating the column.
	if _, err := db.Exec("ALTER TABLE project_devices DROP COLUMN tags_json"); err != nil {
		t.Fatal(err)
	}
	if err := MigrateProjectDB(db, path); err != nil {
		t.Fatal(err)
	}
}

func TestProjectV7TagsInvariantStrictnessAndRollback(t *testing.T) {
	many := make([]string, 21)
	for i := range many {
		many[i] = fmt.Sprintf("\"tag%d\"", i)
	}
	for _, raw := range []string{"null", "{}", "[null]", "[\"ok\",1]", "[\"line\\nbreak\"]", "[" + strings.Join(many, ",") + "]"} {
		t.Run(raw, func(t *testing.T) {
			db, path := projectTagMigrationDB(t)
			if _, err := db.Exec(`INSERT INTO project_devices(id,hostname,category,model,tags_json) VALUES('a',' Keep ','Switch','M','[" LAN ","lan"]'),('b','Bad','Switch','M',?); PRAGMA user_version=6`, raw); err != nil {
				t.Fatal(err)
			}
			if err := MigrateProjectDB(db, path); err == nil {
				t.Fatalf("accepted corrupt tags %q", raw)
			}
			version, err := readUserVersion(db)
			if err != nil || version != 6 {
				t.Fatalf("failed migration changed version=%d %v", version, err)
			}
			var tags, host string
			if err := db.QueryRow("SELECT tags_json,hostname FROM project_devices WHERE id='a'").Scan(&tags, &host); err != nil || tags != `[" LAN ","lan"]` || host != " Keep " {
				t.Fatalf("partial invariant writes: %q %q %v", tags, host, err)
			}
		})
	}
	db, path := projectTagMigrationDB(t)
	if _, err := db.Exec(`INSERT INTO project_devices(id,hostname,category,model,tags_json) VALUES('a','A','Switch','M',''),('b','B','Switch','M','[" LAN ","lan","中文"]')`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateProjectDB(db, path); err != nil {
		t.Fatal(err)
	}
	var a, b string
	if err := db.QueryRow("SELECT tags_json FROM project_devices WHERE id='a'").Scan(&a); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT tags_json FROM project_devices WHERE id='b'").Scan(&b); err != nil {
		t.Fatal(err)
	}
	if a != "[]" || b != "[\"LAN\",\"中文\"]" {
		t.Fatalf("canonical tags %q %q", a, b)
	}
}
