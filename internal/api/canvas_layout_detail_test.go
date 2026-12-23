package api_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func canvasDetailHTTPExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func canvasDetailHTTPChanges(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var changes int64
	if err := db.QueryRow("SELECT total_changes()").Scan(&changes); err != nil {
		t.Fatal(err)
	}
	return changes
}

func TestCanvasLayoutDetailHTTPReadOnlyOwnershipAndCorruptSiblingIsolation(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()
	var project, other model.ProjectRegistry
	for _, output := range []*model.ProjectRegistry{&project, &other} {
		if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Detail isolation"}, output); status != http.StatusOK {
			t.Fatalf("create project: %d", status)
		}
	}
	base := fmt.Sprintf("/api/v1/projects/%s", project.ID)
	otherBase := fmt.Sprintf("/api/v1/projects/%s", other.ID)
	var device model.ProjectDevice
	if status := env.doJSON(http.MethodPost, base+"/devices", map[string]any{"hostname": "Core-A-01", "template_id": "builtin_sw_24ge_4x", "tags": []string{"A网"}, "on_canvas": true, "canvas_x": 123, "canvas_y": 456}, &device); status != http.StatusOK {
		t.Fatalf("create device: %d", status)
	}
	var annotation model.CanvasAnnotation
	if status := env.doJSON(http.MethodPost, base+"/canvas/annotations", map[string]any{"kind": "text", "title": "Saved note", "x": 50, "y": 60}, &annotation); status != http.StatusOK {
		t.Fatalf("create annotation: %d", status)
	}
	var saved, active model.CanvasLayoutSummary
	if status := env.doJSON(http.MethodPost, base+"/canvas/layouts", map[string]any{"name": "Saved A", "prefs": map[string]any{"filter": map[string]any{"enabled": true, "tags": []string{"A网"}}, "collapsedFrameKeys": []string{"room::A"}, "edgeRouting": map[string]any{"trunkMinLinkCount": 3}}}, &saved); status != http.StatusOK {
		t.Fatalf("save detail source: %d", status)
	}
	db, err := env.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	canvasDetailHTTPExec(t, db, "UPDATE project_devices SET canvas_x=999,canvas_y=888,on_canvas=0 WHERE id=?", device.ID)
	if status := env.doJSON(http.MethodDelete, base+"/canvas/annotations/"+annotation.ID, nil, nil); status != http.StatusOK {
		t.Fatalf("delete live annotation: %d", status)
	}
	if status := env.doJSON(http.MethodPost, base+"/canvas/layouts", map[string]any{"name": "Active B"}, &active); status != http.StatusOK {
		t.Fatalf("save active view: %d", status)
	}
	canvasDetailHTTPExec(t, db, `INSERT INTO canvas_layouts (id,name,description,device_count,payload_json,created_at,updated_at) VALUES
		('legacy','Old snapshot','',0,'{"positions":[],"annotations":[]}','old','old'),
		('corrupt-sibling','Bad snapshot','',0,'{}','old','old')`)
	changes := canvasDetailHTTPChanges(t, db)
	canvasDetailHTTPExec(t, db, "PRAGMA query_only = ON")
	defer func() { _, _ = db.Exec("PRAGMA query_only = OFF") }()
	for attempt := 0; attempt < 2; attempt++ {
		var detail model.CanvasLayoutDetail
		if status := env.doJSON(http.MethodGet, base+"/canvas/layouts/"+saved.ID, nil, &detail); status != http.StatusOK {
			t.Fatalf("read valid snapshot with corrupt sibling: %d", status)
		}
		if detail.Summary.ID != saved.ID || detail.Summary.VisibleDeviceCount != 1 || !strings.Contains(detail.Summary.FilterSummary, "A网") || len(detail.Positions) != 1 || detail.Positions[0].DeviceID != device.ID || !detail.Positions[0].OnCanvas || detail.Positions[0].CanvasX != 123 || detail.Positions[0].CanvasY != 456 || len(detail.Annotations) != 1 || detail.Annotations[0].ID != annotation.ID {
			t.Fatalf("detail returned wrong snapshot: %+v", detail)
		}
		var prefs map[string]any
		if err := json.Unmarshal(detail.Prefs, &prefs); err != nil || !reflect.DeepEqual(prefs["collapsedFrameKeys"], []any{"room::A"}) {
			t.Fatalf("detail omitted preferences: %s, %v", detail.Prefs, err)
		}
		if _, has := prefs["edgeRouting"]; has {
			t.Fatalf("detail should strip global edgeRouting: %s", detail.Prefs)
		}
		if _, has := prefs["filter"]; !has {
			t.Fatalf("detail omitted filter preferences: %s", detail.Prefs)
		}
	}
	var legacy map[string]json.RawMessage
	if status := env.doJSON(http.MethodGet, base+"/canvas/layouts/legacy", nil, &legacy); status != http.StatusOK || len(legacy) != 4 || string(legacy["prefs"]) != "null" || string(legacy["positions"]) != "[]" || string(legacy["annotations"]) != "[]" {
		t.Fatalf("old snapshot response: %d, %v", status, legacy)
	}
	for _, tc := range []struct {
		path   string
		status int
	}{
		{base + "/canvas/layouts/missing", http.StatusNotFound},
		{otherBase + "/canvas/layouts/" + saved.ID, http.StatusNotFound},
		{"/api/v1/projects/missing-project/canvas/layouts/" + saved.ID, http.StatusNotFound},
		{base + "/canvas/layouts/corrupt-sibling", http.StatusBadRequest},
	} {
		if status := env.doJSON(http.MethodGet, tc.path, nil, nil); status != tc.status {
			t.Errorf("GET %s: got %d want %d", tc.path, status, tc.status)
		}
	}
	// Ownership checks reject foreign and absent resources without parsing
	// unrelated layouts. An owned layout reaches validation and rejects corruption.
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodPut, otherBase + "/canvas/layouts/" + saved.ID, http.StatusNotFound},
		{http.MethodDelete, otherBase + "/canvas/layouts/" + saved.ID, http.StatusNotFound},
		{http.MethodPost, otherBase + "/canvas/layouts/" + saved.ID + "/apply", http.StatusNotFound},
		{http.MethodDelete, otherBase + "/canvas/layouts/missing", http.StatusNotFound},
		{http.MethodPut, base + "/canvas/layouts/" + saved.ID, http.StatusBadRequest},
	} {
		if status := env.doJSON(tc.method, tc.path, map[string]any{"name": "Must stay unchanged"}, nil); status != tc.status {
			t.Errorf("guard for %s %s: %d", tc.method, tc.path, status)
		}
	}
	var activeID string
	if err := db.QueryRow("SELECT value FROM project_meta WHERE key='active_canvas_layout_id'").Scan(&activeID); err != nil || activeID != active.ID {
		t.Fatalf("detail switched active layout: %q %v", activeID, err)
	}
	var onCanvas bool
	var x, y float64
	if err := db.QueryRow("SELECT on_canvas,canvas_x,canvas_y FROM project_devices WHERE id=?", device.ID).Scan(&onCanvas, &x, &y); err != nil || onCanvas || x != 999 || y != 888 {
		t.Fatalf("detail changed live membership/position: %v %v %v %v", onCanvas, x, y, err)
	}
	if after := canvasDetailHTTPChanges(t, db); after != changes {
		t.Fatalf("read-only HTTP request wrote to project: changes %d -> %d", changes, after)
	}
}

func TestCanvasExtendedPrefsHTTPValidationAndLegacyRoundTrip(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Prefs limits"}, &project); status != http.StatusOK {
		t.Fatalf("create project: %d", status)
	}
	base := fmt.Sprintf("/api/v1/projects/%s", project.ID)
	db, err := env.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 200)
	for i := range keys {
		keys[i] = strings.Repeat("x", 128)
	}
	legacy := map[string]any{"nodeStyle": "compact", "unknownLegacy": map[string]any{"keep": true}}
	for _, prefs := range []any{
		legacy,
		map[string]any{"collapsedFrameKeys": keys, "edgeRouting": map[string]any{"trunkMinLinkCount": 2}},
		map[string]any{"collapsedFrameKeys": []string{}, "edgeRouting": map[string]any{"trunkMinLinkCount": 50}},
	} {
		if status := env.doJSON(http.MethodPut, base+"/canvas/prefs", prefs, nil); status != http.StatusOK {
			t.Fatalf("valid boundary/legacy preferences rejected: %d", status)
		}
	}
	var saved model.CanvasLayoutSummary
	if status := env.doJSON(http.MethodPost, base+"/canvas/layouts", map[string]any{"name": "Legacy keep", "prefs": legacy}, &saved); status != http.StatusOK {
		t.Fatalf("save legacy preferences: %d", status)
	}
	var detail model.CanvasLayoutDetail
	if status := env.doJSON(http.MethodGet, base+"/canvas/layouts/"+saved.ID, nil, &detail); status != http.StatusOK {
		t.Fatalf("read legacy preferences: %d", status)
	}
	var got map[string]any
	wantLegacy := map[string]any{"unknownLegacy": map[string]any{"keep": true}}
	if err := json.Unmarshal(detail.Prefs, &got); err != nil || !reflect.DeepEqual(wantLegacy, got) {
		t.Fatalf("legacy preferences changed: %s, %v", detail.Prefs, err)
	}
	for _, prefs := range []any{
		map[string]any{"collapsedFrameKeys": append(keys, "extra")},
		map[string]any{"collapsedFrameKeys": []string{strings.Repeat("x", 129)}},
		map[string]any{"collapsedFrameKeys": []any{nil}},
		map[string]any{"edgeRouting": map[string]any{"trunkMinLinkCount": 1}},
		map[string]any{"edgeRouting": map[string]any{"trunkMinLinkCount": 51}},
		map[string]any{"edgeRouting": map[string]any{"trunkMinLinkCount": 2.5}},
		map[string]any{"edgeRouting": map[string]any{"trunkMinLinkCount": "3"}},
	} {
		changes := canvasDetailHTTPChanges(t, db)
		if status := env.doJSON(http.MethodPut, base+"/canvas/prefs", prefs, nil); status != http.StatusBadRequest {
			t.Errorf("invalid prefs endpoint status: %d", status)
		}
		if status := env.doJSON(http.MethodPost, base+"/canvas/layouts", map[string]any{"name": "Invalid snapshot", "prefs": prefs}, nil); status != http.StatusBadRequest {
			t.Errorf("invalid snapshot capture status: %d", status)
		}
		if status := env.doJSON(http.MethodPut, base+"/canvas/layouts/"+saved.ID, map[string]any{"update_snapshot": true, "prefs": prefs}, nil); status != http.StatusBadRequest {
			t.Errorf("invalid snapshot update status: %d", status)
		}
		if after := canvasDetailHTTPChanges(t, db); after != changes {
			t.Fatalf("rejected HTTP validation changed project: %d -> %d", changes, after)
		}
	}
}
