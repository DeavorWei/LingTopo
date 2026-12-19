package database

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"lingtopo/internal/config"
)

func TestProjectV10AddsLinkTagsColumnIdempotently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.ltopo")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := MigrateProjectDB(db, path); err != nil {
		t.Fatal(err)
	}
	if !columnExistsDB(t, db, "project_links", "tags_json") {
		t.Fatal("fresh v10 schema is missing project_links.tags_json")
	}

	// Recreate a v9-like schema: tags column missing, user_version=9.
	if _, err := db.Exec("ALTER TABLE project_links DROP COLUMN tags_json; PRAGMA user_version=9;"); err != nil {
		t.Fatal(err)
	}
	if err := MigrateProjectDB(db, path); err != nil {
		t.Fatalf("v9 -> v10 migration failed: %v", err)
	}
	if !columnExistsDB(t, db, "project_links", "tags_json") {
		t.Fatal("v10 migration did not add project_links.tags_json")
	}
	ver, err := readUserVersion(db)
	if err != nil || ver != config.ProjectSchemaVersion {
		t.Fatalf("version=%d err=%v", ver, err)
	}
	backups, err := filepath.Glob(filepath.Join(filepath.Dir(path), "_migrations", fmt.Sprintf("*v9_to_v%d*", config.ProjectSchemaVersion)))
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected one pre-migration backup: %v %v", backups, err)
	}

	// Idempotent second open must neither add a second column nor create another backup.
	if err := MigrateProjectDB(db, path); err != nil {
		t.Fatal(err)
	}
	backupsAfter, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "_migrations", fmt.Sprintf("*v9_to_v%d*", config.ProjectSchemaVersion)))
	if len(backupsAfter) != 1 {
		t.Fatalf("idempotent migrate created another backup: %v", backupsAfter)
	}
}

func columnExistsDB(t *testing.T, db *sql.DB, table, column string) bool {
	t.Helper()
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		if name == column {
			return true
		}
	}
	return false
}
