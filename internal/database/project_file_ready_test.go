package database

import (
	"database/sql"
	"strings"
	"testing"
)

func TestEnsureProjectFileReadyJournalCompatibility(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	m := NewProjectDBManager(db, ".")
	if err := m.ensureProjectFileReady("project"); err != nil {
		t.Fatalf("missing journal table should allow access: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE project_file_operations (project_id TEXT, live_path TEXT, evidence_dir TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := m.ensureProjectFileReady("project"); err != nil {
		t.Fatalf("empty journal should allow access: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO project_file_operations VALUES ('project', 'live.ltopo', 'evidence')`); err != nil {
		t.Fatal(err)
	}
	if err := m.ensureProjectFileReady("project"); err == nil || !strings.Contains(err.Error(), "尚待恢复") {
		t.Fatalf("pending operation must block access: %v", err)
	}
	if err := m.ensureProjectFileReady("other-project"); err != nil {
		t.Fatalf("another project's journal must not block access: %v", err)
	}
	if _, err := db.Exec(`ALTER TABLE project_file_operations RENAME COLUMN evidence_dir TO invalid_column`); err != nil {
		t.Fatal(err)
	}
	if err := m.ensureProjectFileReady("project"); err == nil || !strings.Contains(err.Error(), "检查工程文件待恢复日志失败") {
		t.Fatalf("other query errors must fail closed: %v", err)
	}
}
