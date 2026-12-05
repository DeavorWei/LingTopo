package service

import (
	"database/sql"
	"math"
	"os"
	"path/filepath"
	"testing"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func newCanvasCorruptionFixture(t *testing.T) (*CanvasService, *database.ProjectDBManager, string) {
	t.Helper()
	root := t.TempDir()
	projectsDir := filepath.Join(root, "projects")
	if err := os.MkdirAll(projectsDir, 0755); err != nil {
		t.Fatal(err)
	}
	gdb, err := sql.Open("sqlite", filepath.Join(root, "global.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gdb.Close() })
	if _, err := gdb.Exec(`CREATE TABLE projects_registry (id TEXT PRIMARY KEY, db_filename TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	const projectID = "canvas-corruption-test"
	const dbFilename = "canvas-corruption-test.ltopo"
	if _, err := gdb.Exec(`INSERT INTO projects_registry (id, db_filename) VALUES (?, ?)`, projectID, dbFilename); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(projectsDir, dbFilename))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	projMgr := database.NewProjectDBManager(gdb, projectsDir)
	t.Cleanup(func() { projMgr.CloseAll() })
	if _, err := projMgr.GetProjectDB(projectID); err != nil {
		t.Fatal(err)
	}
	return NewCanvasService(projMgr), projMgr, projectID
}

func TestCanvasCorruptMetadataRefusesLayoutCapture(t *testing.T) {
	canvasSvc, projMgr, projectID := newCanvasCorruptionFixture(t)
	pdb, err := projMgr.GetProjectDB(projectID)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		key   string
		value string
	}{
		{key: "canvas_viewport", value: "{\"tx\":1,\"ty\":2,\"zoom\":"},
		{key: "canvas_prefs", value: "{\"grid\":"},
	} {
		if _, err := pdb.Exec(`INSERT INTO project_meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, tc.key, tc.value); err != nil {
			t.Fatal(err)
		}
		if _, err := canvasSvc.SaveCanvasLayout(projectID, &model.SaveCanvasLayoutRequest{Name: "must-not-save"}); err == nil {
			t.Fatalf("SaveCanvasLayout accepted corrupt %s metadata", tc.key)
		}
		var count int
		if err := pdb.QueryRow(`SELECT COUNT(*) FROM canvas_layouts`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("corrupt %s metadata created %d layouts", tc.key, count)
		}
		if _, err := pdb.Exec(`DELETE FROM project_meta WHERE key = ?`, tc.key); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCanvasCorruptLayoutRefusesApplyWithoutMutatingCanvas(t *testing.T) {
	canvasSvc, projMgr, projectID := newCanvasCorruptionFixture(t)
	pdb, err := projMgr.GetProjectDB(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := canvasSvc.CreateAnnotation(projectID, &model.CanvasAnnotation{Kind: "text", Title: "keep me"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.Exec(`
		INSERT INTO canvas_layouts (id, name, description, device_count, payload_json, created_at, updated_at)
		VALUES ('bad-layout', 'bad', '', 0, '{}', 'now', 'now')
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := canvasSvc.ApplyCanvasLayout(projectID, "bad-layout"); err == nil {
		t.Fatal("ApplyCanvasLayout accepted incomplete payload JSON")
	}
	var count int
	if err := pdb.QueryRow(`SELECT COUNT(*) FROM canvas_annotations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("failed layout apply changed annotations: got %d, want 1", count)
	}
}

func TestCanvasRejectsStructurallyInvalidSnapshotsWithoutMutating(t *testing.T) {
	canvas, mgr, projectID := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(projectID)
	if err != nil {
		t.Fatal(err)
	}
	ann, err := canvas.CreateAnnotation(projectID, &model.CanvasAnnotation{Kind: "text", Title: "keep-original"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, payload string }{
		{"mixed_case_positions", `{"positions":[],"annotations":[],"Positions":[{"device_id":"d","on_canvas":true,"canvas_x":0,"canvas_y":0}]}`},
		{"mixed_case_annotations", `{"positions":[],"annotations":[],"Annotations":[{"id":"a","kind":"text","x":0,"y":0,"width":10,"height":10}]}`},
		{"mixed_case_positions_first", `{"Positions":[],"positions":[],"annotations":[]}`},
		{"mixed_case_viewport", `{"positions":[],"annotations":[],"Viewport":{"tx":0,"ty":0,"zoom":1}}`},
		{"mixed_case_prefs", `{"positions":[],"annotations":[],"Prefs":{"grid":true}}`},
		{"null_position", `{"positions":[null],"annotations":[]}`},
		{"empty_position", `{"positions":[{}],"annotations":[]}`},
		{"null_coordinate", `{"positions":[{"device_id":"d","on_canvas":true,"canvas_x":null,"canvas_y":0}],"annotations":[]}`},
		{"duplicate_position", `{"positions":[{"device_id":"d","on_canvas":true,"canvas_x":0,"canvas_y":0},{"device_id":"d","on_canvas":true,"canvas_x":1,"canvas_y":1}],"annotations":[]}`},
		{"null_annotation", `{"positions":[],"annotations":[null]}`},
		{"empty_annotation", `{"positions":[],"annotations":[{}]}`},
		{"bad_annotation_kind", `{"positions":[],"annotations":[{"id":"a","kind":"bogus","x":0,"y":0,"width":10,"height":10}]}`},
		{"duplicate_annotation", `{"positions":[],"annotations":[{"id":"a","kind":"text","title":"first","x":0,"y":0,"width":10,"height":10},{"id":"a","kind":"text","title":"second","x":0,"y":0,"width":10,"height":10}]}`},
		{"viewport_null", `{"positions":[],"annotations":[],"viewport":null}`},
		{"viewport_incomplete", `{"positions":[],"annotations":[],"viewport":{"zoom":1}}`},
		{"prefs_null", `{"positions":[],"annotations":[],"prefs":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Exec("INSERT OR REPLACE INTO canvas_layouts(id,name,payload_json) VALUES('broken','broken',?)", tc.payload); err != nil {
				t.Fatal(err)
			}
			if _, err := canvas.ApplyCanvasLayout(projectID, "broken"); err == nil {
				t.Fatal("invalid snapshot was accepted")
			}
			var title string
			if err := db.QueryRow("SELECT title FROM canvas_annotations WHERE id=?", ann.ID).Scan(&title); err != nil || title != "keep-original" {
				t.Fatalf("invalid snapshot changed original annotations: %q %v", title, err)
			}
		})
	}
}

func TestCanvasLayoutWritesRollBackWhenActiveMetadataFails(t *testing.T) {
	canvas, mgr, projectID := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(projectID)
	if err != nil {
		t.Fatal(err)
	}
	original, err := canvas.SaveCanvasLayout(projectID, &model.SaveCanvasLayoutRequest{Name: "original"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TRIGGER reject_active_insert BEFORE INSERT ON project_meta WHEN NEW.key='active_canvas_layout_id' BEGIN SELECT RAISE(ABORT,'forced metadata failure'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := canvas.SaveCanvasLayout(projectID, &model.SaveCanvasLayoutRequest{Name: "new"}); err == nil {
		t.Fatal("new layout hid metadata failure")
	}
	if _, err := canvas.SaveCanvasLayout(projectID, &model.SaveCanvasLayoutRequest{Name: "changed", OverwriteID: original.ID}); err == nil {
		t.Fatal("overwrite hid metadata failure")
	}
	var count int
	var name string
	if err := db.QueryRow("SELECT COUNT(*) FROM canvas_layouts").Scan(&count); err != nil || count != 1 {
		t.Fatalf("failed save left partial rows: %d %v", count, err)
	}
	if err := db.QueryRow("SELECT name FROM canvas_layouts WHERE id=?", original.ID).Scan(&name); err != nil || name != "original" {
		t.Fatalf("failed overwrite changed row: %q %v", name, err)
	}
	if _, err := db.Exec("CREATE TRIGGER reject_active_delete BEFORE DELETE ON project_meta WHEN OLD.key='active_canvas_layout_id' BEGIN SELECT RAISE(ABORT,'forced metadata failure'); END"); err != nil {
		t.Fatal(err)
	}
	if err := canvas.DeleteCanvasLayout(projectID, original.ID); err == nil {
		t.Fatal("delete hid metadata failure")
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM canvas_layouts WHERE id=?", original.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("failed delete removed layout: %d %v", count, err)
	}
}

func TestCanvasViewportRequiresCompleteFiniteCoordinates(t *testing.T) {
	canvas, mgr, projectID := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO project_meta(key,value) VALUES('canvas_viewport', ?)", `{"zoom":1}`); err != nil {
		t.Fatal(err)
	}
	if _, err := canvas.GetCanvasState(projectID); err == nil {
		t.Fatal("incomplete viewport silently became zero coordinates")
	}
	if err := canvas.SaveCanvasViewport(projectID, model.CanvasViewport{TX: math.NaN(), Zoom: 1}); err == nil {
		t.Fatal("nonfinite viewport was accepted")
	}
}

func TestCanvasMetadataReadSQLFailurePropagates(t *testing.T) {
	canvasSvc, projMgr, projectID := newCanvasCorruptionFixture(t)
	pdb, err := projMgr.GetProjectDB(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.Exec(`DROP TABLE project_meta`); err != nil {
		t.Fatal(err)
	}
	if _, err := canvasSvc.GetCanvasState(projectID); err == nil {
		t.Fatal("GetCanvasState hid the project_meta query error")
	}
	if _, _, err := canvasSvc.ListCanvasLayouts(projectID); err == nil {
		t.Fatal("ListCanvasLayouts hid the active layout query error")
	}
}
