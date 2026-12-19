package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

// Capture persisted tables as well as total_changes, so a read cannot quietly
// switch active views, rewrite JSON, or touch physical link/BOM inputs.
func canvasDetailDatabaseState(t *testing.T, db *sql.DB) map[string][][]any {
	t.Helper()
	state := make(map[string][][]any)
	for _, table := range []string{"project_meta", "project_devices", "canvas_annotations", "canvas_layouts", "project_links", "device_interfaces"} {
		rows, err := db.Query("SELECT * FROM " + table + " ORDER BY rowid")
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			_ = rows.Close()
			t.Fatal(err)
		}
		for rows.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err := rows.Scan(pointers...); err != nil {
				_ = rows.Close()
				t.Fatal(err)
			}
			state[table] = append(state[table], values)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			t.Fatal(err)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return state
}

func canvasDetailChanges(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var changes int64
	if err := db.QueryRow("SELECT total_changes()").Scan(&changes); err != nil {
		t.Fatal(err)
	}
	return changes
}

func TestCanvasLayoutDetailReadsSnapshotWithoutMutatingLiveCanvas(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	canvasFilterExec(t, db, `INSERT INTO project_devices (id,hostname,category,model,on_canvas,canvas_x,canvas_y,canvas_color,tags_json) VALUES
		('a','Core-A-01','switch','m',1,120,180,'#dbeafe','["A网"]'),
		('b','Core-B-01','switch','m',1,420,180,'','["B网"]'),
		('pool','Pool','switch','m',0,10,20,'','[]')`)
	canvasFilterExec(t, db, `INSERT INTO device_interfaces (id,device_id,port_name,connector,port_rate) VALUES
		('a-port','a','port1','LC','10G'),('b-port','b','port1','LC','10G')`)
	canvasFilterExec(t, db, `INSERT INTO project_links (id,src_device_id,src_interface_id,dst_device_id,dst_interface_id,src_optic_type,dst_optic_type,fiber_type)
		VALUES ('physical-link','a','a-port','b','b-port','10G-SR','10G-SR','OM4')`)
	ann, err := s.CreateAnnotation(pid, &model.CanvasAnnotation{Kind: "text", Title: "Saved annotation", X: 50, Y: 60})
	if err != nil {
		t.Fatal(err)
	}
	prefs := json.RawMessage(`{"nodeStyle":"compact","filter":{"enabled":true,"tags":["A网"]},"collapsedFrameKeys":["room::A"],"edgeRouting":{"trunkMinLinkCount":3}}`)
	viewport := &model.CanvasViewport{TX: 10, TY: 20, Zoom: 1.1}
	saved, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "Saved A", Prefs: prefs, Viewport: viewport})
	if err != nil {
		t.Fatal(err)
	}
	canvasFilterExec(t, db, `UPDATE project_devices SET canvas_x=999,canvas_y=888,canvas_color='#fee2e2',on_canvas=0 WHERE id='a'`)
	if err := s.DeleteAnnotation(pid, ann.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCanvasPrefs(pid, json.RawMessage(`{"nodeStyle":"card","filter":{"enabled":true,"tags":["B网"]}}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCanvasViewport(pid, model.CanvasViewport{TX: -100, TY: -200, Zoom: 0.8}); err != nil {
		t.Fatal(err)
	}
	active, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "Active B"})
	if err != nil {
		t.Fatal(err)
	}
	// Detail reads must not depend on decoding an unrelated damaged snapshot.
	canvasFilterExec(t, db, `INSERT INTO canvas_layouts (id,name,description,device_count,payload_json,created_at,updated_at)
		VALUES ('unrelated-bad','Bad','',0,'{}','now','now')`)
	before := canvasDetailDatabaseState(t, db)
	changes := canvasDetailChanges(t, db)
	canvasFilterExec(t, db, "PRAGMA query_only = ON")
	defer func() { _, _ = db.Exec("PRAGMA query_only = OFF") }()
	for attempt := 0; attempt < 2; attempt++ {
		detail, err := s.GetCanvasLayoutDetail(pid, saved.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Summary.ID != saved.ID || detail.Summary.DeviceCount != 2 || detail.Summary.VisibleDeviceCount != 1 || !strings.Contains(detail.Summary.FilterSummary, "A网") {
			t.Fatalf("unexpected saved summary: %+v", detail.Summary)
		}
		if detail.Viewport != nil || len(detail.Annotations) != 1 || detail.Annotations[0].ID != ann.ID {
			t.Fatalf("detail returned unexpected viewport or annotations: %+v", detail)
		}
		var gotPrefs map[string]json.RawMessage
		if err := json.Unmarshal(detail.Prefs, &gotPrefs); err != nil {
			t.Fatalf("unmarshal detail prefs: %v", err)
		}
		if _, has := gotPrefs["nodeStyle"]; has {
			t.Fatalf("detail prefs should strip nodeStyle: %s", detail.Prefs)
		}
		if _, has := gotPrefs["edgeRouting"]; has {
			t.Fatalf("detail prefs should strip edgeRouting: %s", detail.Prefs)
		}
		if string(gotPrefs["filter"]) != `{"enabled":true,"tags":["A网"]}` || string(gotPrefs["collapsedFrameKeys"]) != `["room::A"]` {
			t.Fatalf("detail prefs missing view-scoped keys: %s", detail.Prefs)
		}
		positions := make(map[string]model.CanvasLayoutPosition)
		for _, position := range detail.Positions {
			positions[position.DeviceID] = position
		}
		if len(positions) != 3 || !positions["a"].OnCanvas || positions["a"].CanvasX != 120 || positions["a"].CanvasY != 180 || positions["a"].CanvasColor != "#dbeafe" || positions["pool"].OnCanvas {
			t.Fatalf("saved positions changed: %+v", positions)
		}
	}
	if after := canvasDetailDatabaseState(t, db); !reflect.DeepEqual(before, after) || canvasDetailChanges(t, db) != changes {
		t.Fatal("detail read modified project tables or physical link/BOM inputs")
	}
	var activeID string
	if err := db.QueryRow("SELECT value FROM project_meta WHERE key='active_canvas_layout_id'").Scan(&activeID); err != nil || activeID != active.ID {
		t.Fatalf("detail read switched active view: %q, %v", activeID, err)
	}
}

func TestCanvasLayoutDetailLegacySnapshotsAndMissingOwnership(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, payload, prefs string }{
		{"empty", `{"positions":[],"annotations":[]}`, "null"},
		{"legacy", `{"positions":[{"device_id":"old-device","on_canvas":true,"canvas_x":12,"canvas_y":34}],"annotations":[],"prefs":{"nodeStyle":"compact","customLegacy":{"keep":true}}}`, `{"nodeStyle":"compact","customLegacy":{"keep":true}}`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			canvasFilterExec(t, db, `INSERT INTO canvas_layouts (id,name,description,device_count,payload_json,created_at,updated_at)
				VALUES (?,?,'',1,?,'old-created','old-updated')`, tc.id, tc.id, tc.payload)
			detail, err := s.GetCanvasLayoutDetail(pid, tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Viewport != nil || detail.Positions == nil || detail.Annotations == nil || detail.Summary.VisibleDeviceCount != 1 || detail.Summary.CreatedAt != "old-created" {
				t.Fatalf("legacy defaults or summary changed: %+v", detail)
			}
			raw, err := json.Marshal(detail)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			if len(fields) != 5 || string(fields["viewport"]) != "null" || string(fields["prefs"]) != tc.prefs {
				t.Fatalf("legacy detail response shape: %s", raw)
			}
			if tc.id == "legacy" && (len(detail.Positions) != 1 || detail.Positions[0].DeviceID != "old-device" || detail.Positions[0].CanvasColor != "") {
				t.Fatalf("legacy snapshot positions were pruned or changed: %+v", detail.Positions)
			}
		})
	}
	other, _, otherPID := newCanvasCorruptionFixture(t)
	for _, tc := range []struct {
		svc             *CanvasService
		project, layout string
	}{
		{s, pid, "missing"}, {other, otherPID, "legacy"},
	} {
		if detail, err := tc.svc.GetCanvasLayoutDetail(tc.project, tc.layout); detail != nil || !errors.Is(err, ErrCanvasLayoutNotFound) {
			t.Fatalf("missing or foreign layout returned detail=%+v err=%v", detail, err)
		}
	}
	if detail, err := s.GetCanvasLayoutDetail("missing-project", "legacy"); detail != nil || err == nil || !strings.Contains(err.Error(), "项目不存在") {
		t.Fatalf("missing project returned detail=%+v err=%v", detail, err)
	}
}

func TestCanvasExtendedPrefsBoundsAndLegacyCompatibility(t *testing.T) {
	keys := make([]string, 200)
	for i := range keys {
		keys[i] = strings.Repeat("机", 128)
	}
	maxKeys, _ := json.Marshal(keys)
	tooMany, _ := json.Marshal(append(keys, "extra"))
	tooLong, _ := json.Marshal([]string{strings.Repeat("机", 129)})
	valid := []string{
		`{}`, `{"nodeStyle":"compact","legacy":[1,true,"keep"]}`,
		`{"collapsedFrameKeys":[],"edgeRouting":{}}`,
		`{"edgeRouting":{"trunkMinLinkCount":2}}`, `{"edgeRouting":{"trunkMinLinkCount":50}}`,
		`{"edgeRouting":{"trunkMinLinkCount":2.0,"futureSetting":"kept"}}`,
		`{"edgeRouting":{"trunkMinLinkCount":2e0}}`,
		fmt.Sprintf(`{"collapsedFrameKeys":%s,"filter":{"enabled":false}}`, maxKeys),
	}
	for _, raw := range valid {
		if _, err := decodeCanvasPrefs(json.RawMessage(raw)); err != nil {
			t.Errorf("valid or legacy preferences rejected: %s: %v", raw, err)
		}
	}
	invalid := []string{
		`{"collapsedFrameKeys":null}`, `{"collapsedFrameKeys":"room"}`,
		`{"collapsedFrameKeys":[null]}`, `{"collapsedFrameKeys":[1]}`,
		fmt.Sprintf(`{"collapsedFrameKeys":%s}`, tooMany), fmt.Sprintf(`{"collapsedFrameKeys":%s}`, tooLong),
		`{"CollapsedFrameKeys":[]}`, `{"collapsedFrameKeys":[],"collapsedFrameKeys":[]}`,
		`{"edgeRouting":null}`, `{"edgeRouting":[]}`, `{"EdgeRouting":{}}`,
		`{"edgeRouting":{"trunkMinLinkCount":1}}`, `{"edgeRouting":{"trunkMinLinkCount":51}}`,
		`{"edgeRouting":{"trunkMinLinkCount":2.5}}`, `{"edgeRouting":{"trunkMinLinkCount":"3"}}`,
		`{"edgeRouting":{"trunkMinLinkCount":2.0000000000000001}}`,
		`{"edgeRouting":{"trunkMinLinkCount":50.000000000000001}}`,
		`{"edgeRouting":{"trunkMinLinkCount":1e999999999}}`,
		`{"edgeRouting":{"trunkMinLinkCount":true}}`, `{"edgeRouting":{"trunkMinLinkCount":null}}`,
		`{"edgeRouting":{"TrunkMinLinkCount":3}}`,
		`{"edgeRouting":{"trunkMinLinkCount":3,"trunkMinLinkCount":2}}`,
	}
	for i, raw := range invalid {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			if _, err := decodeCanvasPrefs(json.RawMessage(raw)); err == nil {
				t.Fatalf("invalid preferences accepted: %s", raw)
			}
		})
	}
}

func TestCanvasExtendedPrefsValidationCoversPersistencePaths(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	good := json.RawMessage(`{"nodeStyle":"compact","customLegacy":{"keep":true}}`)
	if err := s.SaveCanvasPrefs(pid, good); err != nil {
		t.Fatal(err)
	}
	saved, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "Keep", Prefs: good})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []json.RawMessage{
		json.RawMessage(`{"collapsedFrameKeys":[null]}`),
		json.RawMessage(`{"edgeRouting":{"trunkMinLinkCount":2.5}}`),
	} {
		before := canvasDetailDatabaseState(t, db)
		if err := s.SaveCanvasPrefs(pid, bad); err == nil {
			t.Fatal("SaveCanvasPrefs accepted invalid extension")
		}
		if _, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "Invalid", Prefs: bad}); err == nil {
			t.Fatal("SaveCanvasLayout accepted invalid extension")
		}
		if _, err := s.UpdateCanvasLayout(pid, saved.ID, &model.UpdateCanvasLayoutRequest{UpdateSnapshot: true, Prefs: bad}); err == nil {
			t.Fatal("UpdateCanvasLayout accepted invalid extension")
		}
		if !reflect.DeepEqual(before, canvasDetailDatabaseState(t, db)) {
			t.Fatal("rejected preference request changed persisted state")
		}
		canvasFilterExec(t, db, `UPDATE project_meta SET value=? WHERE key='canvas_prefs'`, string(bad))
		if _, err := s.GetCanvasState(pid); err == nil {
			t.Fatal("GetCanvasState accepted corrupted persisted preferences")
		}
		if _, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "Bad metadata"}); err == nil {
			t.Fatal("SaveCanvasLayout accepted corrupted persisted preferences")
		}
		canvasFilterExec(t, db, `UPDATE project_meta SET value=? WHERE key='canvas_prefs'`, string(good))
		payload := fmt.Sprintf(`{"positions":[],"annotations":[],"prefs":%s}`, bad)
		canvasFilterExec(t, db, `UPDATE canvas_layouts SET payload_json=? WHERE id=?`, payload, saved.ID)
		before = canvasDetailDatabaseState(t, db)
		if _, err := s.GetCanvasLayoutDetail(pid, saved.ID); err == nil {
			t.Fatal("GetCanvasLayoutDetail accepted corrupted persisted extension")
		}
		if _, _, err := s.ListCanvasLayouts(pid); err == nil {
			t.Fatal("ListCanvasLayouts accepted corrupted persisted extension")
		}
		if _, err := s.ApplyCanvasLayout(pid, saved.ID); err == nil {
			t.Fatal("ApplyCanvasLayout accepted corrupted persisted extension")
		}
		if !reflect.DeepEqual(before, canvasDetailDatabaseState(t, db)) {
			t.Fatal("rejected persisted preference reads or apply changed state")
		}
		canvasFilterExec(t, db, `UPDATE canvas_layouts SET payload_json=? WHERE id=?`, fmt.Sprintf(`{"positions":[],"annotations":[],"prefs":%s}`, good), saved.ID)
	}
}
