package database

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/glebarez/go-sqlite"
)

func TestProjectV9BackfillsCanvasLayoutOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-order.ltopo")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		CREATE TABLE canvas_layouts (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			description TEXT NOT NULL DEFAULT '',
			device_count INTEGER NOT NULL DEFAULT 0,
			payload_json TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT ''
		);
		INSERT INTO canvas_layouts (id, name, created_at, updated_at) VALUES
			('a', 'A', '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
			('b', 'B', '2026-01-02 00:00:00', '2026-01-02 00:00:00'),
			('c', 'C', '2026-01-03 00:00:00', '2026-01-03 00:00:00');
		PRAGMA user_version = 8;
	`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateProjectDB(db, path); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT id FROM canvas_layouts ORDER BY sort_order ASC`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var order []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		order = append(order, id)
	}
	if len(order) != 3 || order[0] != "c" || order[1] != "b" || order[2] != "a" {
		t.Fatalf("legacy order was not preserved (updated desc expected), got %v", order)
	}
	if err := MigrateProjectDB(db, path); err != nil {
		t.Fatalf("idempotent re-migration failed: %v", err)
	}
}
