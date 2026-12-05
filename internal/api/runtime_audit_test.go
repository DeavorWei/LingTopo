package api_test

import (
	"fmt"
	"net/http"
	"testing"

	"lingtopo/internal/model"
)

func TestRuntimeAuditProjectResourceOwnership(t *testing.T) {
	env := setupTestServer(t, 10<<20)
	defer env.cleanup()
	var a, b model.ProjectRegistry
	for _, p := range []*model.ProjectRegistry{&a, &b} {
		if code := env.doJSON("POST", "/api/v1/projects", map[string]any{"name": "ownership"}, p); code != 200 {
			t.Fatalf("create project: %d", code)
		}
	}
	var device model.ProjectDevice
	if code := env.doJSON("POST", fmt.Sprintf("/api/v1/projects/%s/devices", a.ID), map[string]any{"hostname": "owned-device", "template_id": "builtin_sw_24ge_4x"}, &device); code != 200 {
		t.Fatalf("create device: %d", code)
	}
	var interfaces []model.DeviceInterface
	if code := env.doJSON("GET", fmt.Sprintf("/api/v1/projects/%s/devices/%s/interfaces", a.ID, device.ID), nil, &interfaces); code != 200 || len(interfaces) == 0 {
		t.Fatalf("list owner interfaces: %d %+v", code, interfaces)
	}
	if code := env.doJSON("PATCH", fmt.Sprintf("/api/v1/projects/%s/interfaces/%s", b.ID, interfaces[0].ID), map[string]any{"port_rate": interfaces[0].PortRate}, nil); code != 400 {
		t.Fatalf("cross-project interface target status=%d", code)
	}
	var rack model.ProjectCabinet
	if code := env.doJSON("POST", fmt.Sprintf("/api/v1/projects/%s/racks", a.ID), map[string]any{"region": "A", "room": "room", "cabinet": "rack", "total_u": 42}, &rack); code != 200 {
		t.Fatalf("create rack: %d", code)
	}
	var ann model.CanvasAnnotation
	if code := env.doJSON("POST", fmt.Sprintf("/api/v1/projects/%s/canvas/annotations", a.ID), map[string]any{"kind": "text", "title": "owned", "content": "owned"}, &ann); code != 200 {
		t.Fatalf("create annotation: %d", code)
	}
	var layout model.CanvasLayoutSummary
	if code := env.doJSON("POST", fmt.Sprintf("/api/v1/projects/%s/canvas/layouts", a.ID), map[string]any{"name": "owned"}, &layout); code != 200 {
		t.Fatalf("create layout: %d", code)
	}
	for _, tt := range []struct {
		method, path string
		body         any
	}{
		{"GET", fmt.Sprintf("/devices/%s/interfaces", device.ID), nil},
		{"DELETE", fmt.Sprintf("/devices/%s", device.ID), nil},
		{"PATCH", fmt.Sprintf("/racks/%s/capacities", rack.ID), map[string]any{"max_power_w": 123}},
		{"DELETE", fmt.Sprintf("/canvas/annotations/%s", ann.ID), nil},
		{"POST", fmt.Sprintf("/canvas/layouts/%s/apply", layout.ID), nil},
	} {
		if code := env.doJSON(tt.method, fmt.Sprintf("/api/v1/projects/%s%s", b.ID, tt.path), tt.body, nil); code != http.StatusNotFound {
			t.Errorf("cross-project %s %s status=%d want404", tt.method, tt.path, code)
		}
	}
	if code := env.doJSON("GET", "/api/v1/projects/missing/devices", nil, nil); code != 404 {
		t.Fatalf("missing project status=%d", code)
	}
	var devices []model.ProjectDevice
	if code := env.doJSON("GET", fmt.Sprintf("/api/v1/projects/%s/devices", a.ID), nil, &devices); code != 200 || len(devices) != 1 {
		t.Fatalf("foreign request mutated owner devices=%+v status=%d", devices, code)
	}
	var canvas model.CanvasState
	if code := env.doJSON("GET", fmt.Sprintf("/api/v1/projects/%s/canvas/state", a.ID), nil, &canvas); code != 200 || len(canvas.Annotations) != 1 || canvas.Annotations[0].ID != ann.ID {
		t.Fatalf("foreign delete mutated owner annotations=%+v status=%d", canvas.Annotations, code)
	}
}

func TestRuntimeAuditSnapshotRejectsCorruptCanvas(t *testing.T) {
	env := setupTestServer(t, 10<<20)
	defer env.cleanup()
	var project model.ProjectRegistry
	if code := env.doJSON("POST", "/api/v1/projects", map[string]any{"name": "snapshot-corrupt-canvas"}, &project); code != 200 {
		t.Fatal(code)
	}
	pdb, err := env.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := fmt.Sprintf("/api/v1/projects/%s/snapshot", project.ID)
	for _, key := range []string{"canvas_viewport", "canvas_prefs"} {
		t.Run(key, func(t *testing.T) {
			const corrupt = "{broken-json"
			if _, err := pdb.Exec("INSERT OR REPLACE INTO project_meta(key, value) VALUES(?, ?)", key, corrupt); err != nil {
				t.Fatal(err)
			}
			if code := env.doJSON("GET", endpoint, nil, nil); code != http.StatusInternalServerError {
				t.Fatalf("corrupt canvas snapshot status=%d want=500", code)
			}
			var unchanged string
			if err := pdb.QueryRow("SELECT value FROM project_meta WHERE key = ?", key).Scan(&unchanged); err != nil || unchanged != corrupt {
				t.Fatalf("failed snapshot rewrote corrupt evidence: value=%q err=%v", unchanged, err)
			}
			if _, err := pdb.Exec("DELETE FROM project_meta WHERE key = ?", key); err != nil {
				t.Fatal(err)
			}
		})
	}
	if code := env.doJSON("GET", endpoint, nil, nil); code != http.StatusOK {
		t.Fatalf("valid canvas snapshot status=%d", code)
	}
	if _, err := pdb.Exec("DROP TABLE canvas_annotations"); err != nil {
		t.Fatal(err)
	}
	if code := env.doJSON("GET", endpoint, nil, nil); code != http.StatusInternalServerError {
		t.Fatalf("SQL failure in canvas snapshot status=%d want=500", code)
	}
}

func TestRuntimeAuditBatchCountsAndMissingIDAreAtomic(t *testing.T) {
	env := setupTestServer(t, 10<<20)
	defer env.cleanup()
	var p model.ProjectRegistry
	if code := env.doJSON("POST", "/api/v1/projects", map[string]any{"name": "batch-count"}, &p); code != 200 {
		t.Fatal(code)
	}
	base := fmt.Sprintf("/api/v1/projects/%s", p.ID)
	var d model.ProjectDevice
	if code := env.doJSON("POST", base+"/devices", map[string]any{"hostname": "batch-device", "template_id": "builtin_sw_24ge_4x"}, &d); code != 200 {
		t.Fatal(code)
	}
	var result struct{ Updated int }
	if code := env.doJSON("PATCH", base+"/devices/colors", map[string]any{"device_ids": []string{d.ID, d.ID}, "canvas_color": "#112233"}, &result); code != 200 || result.Updated != 1 {
		t.Fatalf("colors status=%d result=%+v", code, result)
	}
	positions := []map[string]any{{"id": d.ID, "on_canvas": true, "canvas_x": 1, "canvas_y": 2}, {"id": d.ID, "on_canvas": true, "canvas_x": 3, "canvas_y": 4}}
	if code := env.doJSON("PATCH", base+"/devices/positions", map[string]any{"positions": positions}, &result); code != 200 || result.Updated != 1 {
		t.Fatalf("positions status=%d result=%+v", code, result)
	}
	if code := env.doJSON("PATCH", base+"/devices/colors", map[string]any{"device_ids": []string{d.ID, "missing"}, "canvas_color": "#ffffff"}, nil); code != 400 {
		t.Fatalf("missing color target status=%d", code)
	}
	if code := env.doJSON("PATCH", base+"/devices/positions", map[string]any{"positions": []map[string]any{{"id": d.ID, "canvas_x": 999}, {"id": "missing", "canvas_x": 999}}}, nil); code != 400 {
		t.Fatalf("missing position target status=%d", code)
	}
	var devices []model.ProjectDevice
	if code := env.doJSON("GET", base+"/devices", nil, &devices); code != 200 || len(devices) != 1 {
		t.Fatalf("list devices=%+v status=%d", devices, code)
	}
	if got := devices[0]; got.CanvasColor != "#112233" || got.CanvasX != 3 || got.CanvasY != 4 || !got.OnCanvas {
		t.Fatalf("count/atomic batch semantics broken: %+v", got)
	}
}
