package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func canvasFilterExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func requireCanvasFilterSummary(t *testing.T, summary model.CanvasLayoutSummary, total, visible int, description string) {
	t.Helper()
	if summary.DeviceCount != total || summary.VisibleDeviceCount != visible || !strings.Contains(summary.FilterSummary, description) {
		t.Fatalf("unexpected summary %+v; want total=%d visible=%d description containing %q", summary, total, visible, description)
	}
}

func TestCanvasFilterUntaggedSentinelLayoutSummaries(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	canvasFilterExec(t, db, `INSERT INTO project_devices (id,hostname,category,model,on_canvas,tags_json) VALUES
		('lan','lan','switch','m',1,'["LAN"]'),
		('wan','wan','switch','m',1,'["WAN"]'),
		('untagged','untagged','switch','m',1,'[]'),
		('pool','pool','switch','m',0,'[]')`)
	type view struct {
		id, mode string
		union    bool
		prefs    json.RawMessage
	}
	var views []view
	for _, mode := range []string{"any", "all", "exclude"} {
		for _, union := range []bool{false, true} {
			tags := []string{"__UNTAGGED__"}
			visible := 1
			if union {
				tags = append(tags, "LAN")
				visible = 2
			}
			prefs, err := json.Marshal(map[string]any{"filter": map[string]any{
				"enabled": true, "tagMode": mode, "tags": tags, "includeUntagged": union,
			}})
			if err != nil {
				t.Fatal(err)
			}
			summary, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: fmt.Sprintf("%s-%v", mode, union), Prefs: prefs})
			if err != nil {
				t.Fatal(err)
			}
			requireCanvasFilterSummary(t, *summary, 3, visible, "未打标签")
			views = append(views, view{id: summary.ID, mode: mode, union: union, prefs: prefs})
		}
	}
	canvasFilterExec(t, db, `INSERT INTO project_devices (id,hostname,category,model,on_canvas,tags_json) VALUES
		('untagged-new','untagged-new','switch','m',1,'[]'),
		('lan-new','lan-new','switch','m',1,'["LAN"]')`)
	layouts, _, err := s.ListCanvasLayouts(pid)
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]model.CanvasLayoutSummary, len(layouts))
	for _, summary := range layouts {
		byID[summary.ID] = summary
	}
	for _, view := range views {
		visible := 2
		if view.union {
			visible = 4
			if view.mode == "exclude" {
				visible = 3
			}
		}
		requireCanvasFilterSummary(t, byID[view.id], 3, visible, "未打标签")
		state, err := s.ApplyCanvasLayout(pid, view.id)
		if err != nil {
			t.Fatal(err)
		}
		requireCanvasFilterSummary(t, state.Layout, 3, visible, "未打标签")
		if string(state.Prefs) != string(view.prefs) {
			t.Fatalf("filter normalization must not overwrite stored preferences: got %s want %s", state.Prefs, view.prefs)
		}
	}
}

func TestCanvasFilterLayoutSummariesAndIndependentRestore(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	canvasFilterExec(t, db, `INSERT INTO project_devices (id,hostname,category,model,on_canvas,canvas_x,canvas_y,canvas_color,tags_json,region) VALUES
		('lan-a','a','switch','m',1,10,20,'#112233','["LAN"]','east'),
		('lan-b','b','switch','m',1,30,40,'#223344','["LAN"]','east'),
		('wan','w','router','m',1,50,60,'#334455','["WAN"]','east'),
		('pool','p','switch','m',0,70,80,'#445566','["LAN"]','east')`)
	ann, err := s.CreateAnnotation(pid, &model.CanvasAnnotation{Kind: "text", Title: "LAN note", X: 1, Y: 2, LinkedDeviceID: "lan-a"})
	if err != nil {
		t.Fatal(err)
	}
	globalPrefs := json.RawMessage(`{"canvasTheme":"dark_tech","gridMode":"mesh","nodeStyle":"card","labelFields":{"hostname":true,"mgmt_ip":true},"showGrid":true}`)
	if err := s.SaveCanvasPrefs(pid, globalPrefs); err != nil {
		t.Fatal(err)
	}
	liveVP := model.CanvasViewport{TX: 77, TY: 88, Zoom: 1.75}
	if err := s.SaveCanvasViewport(pid, liveVP); err != nil {
		t.Fatal(err)
	}

	prefsLAN := json.RawMessage(`{"showGrid":true,"nodeStyle":"compact","filter":{"enabled":true,"tags":["LAN"],"regions":["east"]}}`)
	prefsWAN := json.RawMessage(`{"showGrid":false,"canvasTheme":"eye_care","filter":{"enabled":true,"tags":["WAN"]}}`)
	vpLAN := model.CanvasViewport{TX: 11, TY: 12, Zoom: 1.2}
	vpWAN := model.CanvasViewport{TX: 21, TY: 22, Zoom: 2.2}
	lan, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "LAN view", Prefs: prefsLAN, Viewport: &vpLAN})
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, *lan, 3, 2, "LAN")

	canvasFilterExec(t, db, "UPDATE project_devices SET canvas_x=canvas_x+100, canvas_y=canvas_y+200, canvas_color='#abcdef'")
	wanTitle := "WAN note"
	if _, err := s.UpdateAnnotation(pid, ann.ID, &model.CanvasAnnotationPatch{Title: &wanTitle}); err != nil {
		t.Fatal(err)
	}
	wan, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "WAN view", Prefs: prefsWAN, Viewport: &vpWAN})
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, *wan, 3, 1, "WAN")

	// These devices do not exist in either snapshot. Matching new members must
	// be counted dynamically, while devices still in the pool stay there.
	canvasFilterExec(t, db, `INSERT INTO project_devices (id,hostname,category,model,on_canvas,canvas_x,canvas_y,canvas_color,tags_json,region) VALUES
		('lan-new','new','switch','m',1,901,902,'#123456','["LAN"]','east'),
		('pool-new','pool-new','switch','m',0,903,904,'#654321','["LAN"]','east')`)
	// Old captured membership wins over live membership; labels and dimensions
	// deliberately remain live, so changing a label changes both summaries.
	canvasFilterExec(t, db, "UPDATE project_devices SET on_canvas=CASE WHEN id='pool' THEN 1 ELSE 0 END WHERE id IN ('lan-a','wan','pool')")
	canvasFilterExec(t, db, `UPDATE project_devices SET tags_json='["WAN"]' WHERE id='lan-b'`)
	list, _, err := s.ListCanvasLayouts(pid)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]model.CanvasLayoutSummary{}
	for _, item := range list {
		byID[item.ID] = item
	}
	requireCanvasFilterSummary(t, byID[lan.ID], 3, 2, "LAN")
	requireCanvasFilterSummary(t, byID[wan.ID], 3, 2, "WAN")

	for _, tc := range []struct {
		layout       *model.CanvasLayoutSummary
		filter       map[string]any
		title, color string
		x, y         float64
	}{
		{lan, map[string]any{"enabled": true, "tags": []any{"LAN"}, "regions": []any{"east"}}, "LAN note", "#112233", 10, 20},
		{wan, map[string]any{"enabled": true, "tags": []any{"WAN"}}, "WAN note", "#abcdef", 110, 220},
	} {
		result, err := s.ApplyCanvasLayout(pid, tc.layout.ID)
		if err != nil {
			t.Fatal(err)
		}
		if result.Viewport != nil {
			t.Fatalf("expected apply result viewport nil, got %+v", result.Viewport)
		}
		requireCanvasFilterSummary(t, result.Layout, 3, 2, tc.layout.Name[:3])
		state, err := s.GetCanvasState(pid)
		if err != nil {
			t.Fatal(err)
		}
		if state.ActiveLayoutID != tc.layout.ID || !reflect.DeepEqual(state.Viewport, &liveVP) || len(state.Annotations) != 1 || state.Annotations[0].Title != tc.title {
			t.Fatalf("view did not restore independently while keeping live viewport: %+v", state)
		}
		var gotPrefs, wantPrefs map[string]any
		if err := json.Unmarshal(state.Prefs, &gotPrefs); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(globalPrefs, &wantPrefs); err != nil {
			t.Fatal(err)
		}
		wantPrefs["filter"] = tc.filter
		if !reflect.DeepEqual(gotPrefs, wantPrefs) {
			t.Fatalf("prefs=%s, want %+v", state.Prefs, wantPrefs)
		}
		var onCanvas int
		var x, y float64
		var color string
		if err := db.QueryRow("SELECT on_canvas,canvas_x,canvas_y,canvas_color FROM project_devices WHERE id='lan-a'").Scan(&onCanvas, &x, &y, &color); err != nil {
			t.Fatal(err)
		}
		if onCanvas != 1 || x != tc.x || y != tc.y || color != tc.color {
			t.Fatalf("captured placement=%d,%v,%v,%s", onCanvas, x, y, color)
		}
		for _, id := range []string{"lan-new", "pool-new"} {
			if err := db.QueryRow("SELECT on_canvas,canvas_x,canvas_y,canvas_color FROM project_devices WHERE id=?", id).Scan(&onCanvas, &x, &y, &color); err != nil {
				t.Fatal(err)
			}
			if id == "lan-new" && (onCanvas != 1 || x != 901 || y != 902 || color != "#123456") {
				t.Fatalf("new matching device overwritten or returned to pool: %d,%v,%v,%s", onCanvas, x, y, color)
			}
			if id == "pool-new" && (onCanvas != 0 || x != 903 || y != 904 || color != "#654321") {
				t.Fatalf("new pool device overwritten: %d,%v,%v,%s", onCanvas, x, y, color)
			}
		}
		var tags string
		if err := db.QueryRow("SELECT tags_json FROM project_devices WHERE id='lan-b'").Scan(&tags); err != nil {
			t.Fatal(err)
		}
		if tags != `["WAN"]` {
			t.Fatalf("apply overwrote live labels: %s", tags)
		}
	}

	name := "LAN renamed"
	updated, err := s.UpdateCanvasLayout(pid, lan.ID, &model.UpdateCanvasLayoutRequest{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, *updated, 3, 2, "LAN")
	updated, err = s.UpdateCanvasLayout(pid, lan.ID, &model.UpdateCanvasLayoutRequest{UpdateSnapshot: true, Prefs: prefsLAN})
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, *updated, 4, 2, "LAN")
	overwritten, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{OverwriteID: lan.ID, Prefs: prefsLAN})
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, *overwritten, 4, 2, "LAN")

	// Legacy saved view containing old viewport and global style/display settings:
	// applying it must keep current live global settings and viewport intact.
	legacyPayload := `{"positions":[{"device_id":"lan-a","on_canvas":true,"canvas_x":55,"canvas_y":66,"canvas_color":"#eeeeee"}],"annotations":[],"viewport":{"tx":-300,"ty":-400,"zoom":0.4},"prefs":{"canvasTheme":"pure_white","gridMode":"none","nodeStyle":"compact","labelFields":{"hostname":false},"edgeRouting":{"routerMode":"direct"},"filter":{"enabled":true,"tags":["LAN"]},"collapsedFrameKeys":["room::east"]}}`
	canvasFilterExec(t, db, `INSERT INTO canvas_layouts (id,name,description,device_count,payload_json,created_at,updated_at) VALUES ('legacy-global','Legacy global','',1,?,'old','old')`, legacyPayload)
	legacyRes, err := s.ApplyCanvasLayout(pid, "legacy-global")
	if err != nil {
		t.Fatal(err)
	}
	if legacyRes.Viewport != nil {
		t.Fatalf("expected legacy apply viewport nil, got %+v", legacyRes.Viewport)
	}
	afterLegacy, err := s.GetCanvasState(pid)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterLegacy.Viewport, &liveVP) {
		t.Fatalf("legacy apply overwrote live viewport: got %+v want %+v", afterLegacy.Viewport, liveVP)
	}
	var gotLegacyPrefs, wantLegacyPrefs map[string]any
	if err := json.Unmarshal(afterLegacy.Prefs, &gotLegacyPrefs); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(globalPrefs, &wantLegacyPrefs); err != nil {
		t.Fatal(err)
	}
	wantLegacyPrefs["filter"] = map[string]any{"enabled": true, "tags": []any{"LAN"}}
	wantLegacyPrefs["collapsedFrameKeys"] = []any{"room::east"}
	if !reflect.DeepEqual(gotLegacyPrefs, wantLegacyPrefs) {
		t.Fatalf("legacy apply overwrote global prefs: got %s want %+v", afterLegacy.Prefs, wantLegacyPrefs)
	}
}

func TestCanvasFilterDisabledSummaryStillHonorsManualHidden(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	canvasFilterExec(t, db, `INSERT INTO project_devices (id,hostname,category,model,on_canvas,tags_json) VALUES
		('hidden','hidden','switch','m',1,'["LAN"]'),
		('shown','shown','switch','m',1,'["WAN"]'),
		('pool','pool','switch','m',0,'["LAN"]')`)
	tags := []string{}
	for i := 0; i < 25; i++ {
		tags = append(tags, fmt.Sprint("subnet-", i))
	}
	prefs, err := json.Marshal(map[string]any{"filter": map[string]any{
		"enabled": false, "tags": tags,
		"pinnedHiddenIds":  []string{"hidden"},
		"pinnedVisibleIds": []string{"hidden", "pool"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	layout, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "disabled", Prefs: prefs})
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, *layout, 2, 1, "手动隐藏: 1")
	if !strings.Contains(layout.FilterSummary, "筛选未启用") {
		t.Fatalf("disabled filter summary=%q", layout.FilterSummary)
	}
	canvasFilterExec(t, db, "INSERT INTO project_devices (id,hostname,category,model,on_canvas) VALUES ('new','new','switch','m',1)")
	list, _, err := s.ListCanvasLayouts(pid)
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, list[0], 2, 2, "手动隐藏: 1")
	result, err := s.ApplyCanvasLayout(pid, layout.ID)
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, result.Layout, 2, 2, "手动隐藏: 1")
}

func TestCanvasFilterLegacySummaryRemainsHistoricalCount(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	canvasFilterExec(t, db, "INSERT INTO project_devices (id,hostname,category,model,on_canvas) VALUES ('old','old','switch','m',1)")
	layout, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "legacy", Prefs: json.RawMessage(`{"showGrid":true}`)})
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, *layout, 1, 1, "")
	canvasFilterExec(t, db, "INSERT INTO project_devices (id,hostname,category,model,on_canvas,canvas_x) VALUES ('new','new','switch','m',1,77)")
	list, _, err := s.ListCanvasLayouts(pid)
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, list[0], 1, 1, "")
	result, err := s.ApplyCanvasLayout(pid, layout.ID)
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, result.Layout, 1, 1, "")
	if result.Layout.FilterSummary != "" {
		t.Fatalf("legacy filter summary=%q", result.Layout.FilterSummary)
	}
	updated, err := s.UpdateCanvasLayout(pid, layout.ID, &model.UpdateCanvasLayoutRequest{})
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, *updated, 1, 1, "")
	overwritten, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{OverwriteID: layout.ID})
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasFilterSummary(t, *overwritten, 2, 2, "")
}

// Compare every persisted column in the canvas tables, including preferences,
// viewport, active view, annotations, and captured payloads after failure.
func canvasFilterDBFingerprint(t *testing.T, db *sql.DB) string {
	t.Helper()
	tables := []struct{ table, order string }{{"project_devices", "id"}, {"canvas_layouts", "id"}, {"project_meta", "key"}, {"canvas_annotations", "id"}}
	all := [][]any{}
	for _, item := range tables {
		rows, err := db.Query("SELECT * FROM " + item.table + " ORDER BY " + item.order)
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
			all = append(all, append([]any{item.table}, values...))
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			t.Fatal(err)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCanvasFilterSummaryFailuresRollbackWrites(t *testing.T) {
	for _, failure := range []string{"corrupt device tags", "missing summary column"} {
		for _, operation := range []string{"create", "overwrite", "metadata update", "snapshot update", "apply"} {
			t.Run(failure+"/"+operation, func(t *testing.T) {
				s, mgr, pid := newCanvasCorruptionFixture(t)
				db, err := mgr.GetProjectDB(pid)
				if err != nil {
					t.Fatal(err)
				}
				canvasFilterExec(t, db, `INSERT INTO project_devices (id,hostname,category,model,on_canvas,canvas_x,tags_json) VALUES ('d','d','switch','m',1,10,'["LAN"]')`)
				ann, err := s.CreateAnnotation(pid, &model.CanvasAnnotation{Title: "saved"})
				if err != nil {
					t.Fatal(err)
				}
				prefs := json.RawMessage(`{"filter":{"enabled":true,"tags":["LAN"]}}`)
				vp := model.CanvasViewport{TX: 1, TY: 2, Zoom: 1.5}
				layout, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "saved", Prefs: prefs, Viewport: &vp})
				if err != nil {
					t.Fatal(err)
				}
				canvasFilterExec(t, db, "UPDATE project_devices SET canvas_x=99,canvas_color='#abcdef'")
				currentTitle := "current"
				if _, err := s.UpdateAnnotation(pid, ann.ID, &model.CanvasAnnotationPatch{Title: &currentTitle}); err != nil {
					t.Fatal(err)
				}
				if err := s.SaveCanvasViewport(pid, model.CanvasViewport{TX: 99, TY: 88, Zoom: 2}); err != nil {
					t.Fatal(err)
				}
				if err := s.SaveCanvasPrefs(pid, json.RawMessage(`{"showGrid":false}`)); err != nil {
					t.Fatal(err)
				}
				canvasFilterExec(t, db, "UPDATE project_meta SET value='current-active' WHERE key='active_canvas_layout_id'")
				if failure == "corrupt device tags" {
					canvasFilterExec(t, db, `UPDATE project_devices SET tags_json='["LAN",null]'`)
				} else {
					canvasFilterExec(t, db, "ALTER TABLE project_devices RENAME COLUMN tags_json TO damaged_tags_json")
				}
				before := canvasFilterDBFingerprint(t, db)
				name := "must roll back"
				switch operation {
				case "create":
					_, err = s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: name, Prefs: prefs})
				case "overwrite":
					_, err = s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{OverwriteID: layout.ID, Prefs: prefs})
				case "metadata update":
					_, err = s.UpdateCanvasLayout(pid, layout.ID, &model.UpdateCanvasLayoutRequest{Name: &name})
				case "snapshot update":
					_, err = s.UpdateCanvasLayout(pid, layout.ID, &model.UpdateCanvasLayoutRequest{Name: &name, UpdateSnapshot: true, Prefs: prefs})
				case "apply":
					_, err = s.ApplyCanvasLayout(pid, layout.ID)
				}
				if err == nil {
					t.Fatal("summary read failure did not fail operation")
				}
				if got := canvasFilterDBFingerprint(t, db); got != before {
					t.Fatalf("failed %s partially committed canvas state", operation)
				}
				if _, _, err := s.ListCanvasLayouts(pid); err == nil {
					t.Fatal("list swallowed summary read failure")
				}
				if _, err := s.GetCanvasState(pid); err == nil {
					t.Fatal("state swallowed summary read failure")
				}
			})
		}
	}
}

func TestCanvasFilterBadPrefsFailRequestsAndStoredReads(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	layout, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "valid"})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"filter":null}`, `{"filter":{"enabled":"true"}}`, `{"filter":{"tags":[null]}}`, `{"Filter":{"enabled":true}}`, `{"filter":{"Enabled":true}}`} {
		t.Run(bad, func(t *testing.T) {
			before := canvasFilterDBFingerprint(t, db)
			if err := s.SaveCanvasPrefs(pid, json.RawMessage(bad)); err == nil {
				t.Fatal("SaveCanvasPrefs accepted malformed filter")
			}
			if _, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "bad", Prefs: json.RawMessage(bad)}); err == nil {
				t.Fatal("save accepted malformed filter")
			}
			if _, err := s.UpdateCanvasLayout(pid, layout.ID, &model.UpdateCanvasLayoutRequest{UpdateSnapshot: true, Prefs: json.RawMessage(bad)}); err == nil {
				t.Fatal("snapshot update accepted malformed filter")
			}
			if got := canvasFilterDBFingerprint(t, db); got != before {
				t.Fatal("rejected preferences changed persisted state")
			}
			var payload string
			if err := db.QueryRow("SELECT payload_json FROM canvas_layouts WHERE id=?", layout.ID).Scan(&payload); err != nil {
				t.Fatal(err)
			}
			broken := fmt.Sprintf(`{"positions":[],"annotations":[],"prefs":%s}`, bad)
			canvasFilterExec(t, db, "UPDATE canvas_layouts SET payload_json=? WHERE id=?", broken, layout.ID)
			corrupted := canvasFilterDBFingerprint(t, db)
			if _, _, err := s.ListCanvasLayouts(pid); err == nil {
				t.Fatal("list accepted malformed stored filter")
			}
			if _, err := s.GetCanvasState(pid); err == nil {
				t.Fatal("state accepted malformed stored filter")
			}
			if _, err := s.ApplyCanvasLayout(pid, layout.ID); err == nil {
				t.Fatal("apply accepted malformed stored filter")
			}
			if _, err := s.UpdateCanvasLayout(pid, layout.ID, &model.UpdateCanvasLayoutRequest{}); err == nil {
				t.Fatal("metadata update accepted malformed stored filter")
			}
			if got := canvasFilterDBFingerprint(t, db); got != corrupted {
				t.Fatal("stored corruption caused a partial write")
			}
			canvasFilterExec(t, db, "UPDATE canvas_layouts SET payload_json=? WHERE id=?", payload, layout.ID)
			canvasFilterExec(t, db, "INSERT INTO project_meta (key,value) VALUES ('canvas_prefs',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", bad)
			if _, err := s.GetCanvasState(pid); err == nil {
				t.Fatal("state accepted malformed current filter")
			}
			if _, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "bad-current"}); err == nil {
				t.Fatal("capture accepted malformed current filter")
			}
			canvasFilterExec(t, db, "DELETE FROM project_meta WHERE key='canvas_prefs'")
		})
	}
}

type canvasFilterCountingReader struct {
	canvasReader
	deviceQueries int
}

func (r *canvasFilterCountingReader) Query(query string, args ...any) (*sql.Rows, error) {
	if strings.Contains(query, "FROM project_devices") {
		r.deviceQueries++
	}
	return r.canvasReader.Query(query, args...)
}

func TestCanvasFilterLayoutsShareDeviceRead(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	canvasFilterExec(t, db, `INSERT INTO project_devices (id,hostname,category,model,on_canvas,tags_json) VALUES ('d','d','switch','m',1,'["LAN"]')`)
	for i := 0; i < 4; i++ {
		prefs := json.RawMessage(`{"filter":{"enabled":true,"tags":["LAN"]}}`)
		if i == 3 {
			prefs = json.RawMessage(`{"showGrid":true}`)
		}
		if _, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: fmt.Sprint("view-", i), Prefs: prefs}); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	reader := &canvasFilterCountingReader{canvasReader: tx}
	list, err := s.listCanvasLayoutsDB(reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 4 || reader.deviceQueries != 1 {
		t.Fatalf("layouts=%d device queries=%d, want 4/1", len(list), reader.deviceQueries)
	}
	for _, item := range list {
		requireCanvasFilterSummary(t, item, 1, 1, "")
	}
}

func TestCanvasFilterLinkTagPrefsPersistAndSummarize(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	canvasFilterExec(t, db, `INSERT INTO project_devices (id,hostname,category,model,on_canvas,tags_json) VALUES
		('a','a','switch','m',1,'["LAN"]'), ('b','b','switch','m',1,'[]')`)
	prefs := json.RawMessage(`{"nodeStyle":"card","filter":{"enabled":true,"linkTags":[" 核心 ","__UNTAGGED__"],"linkTagMode":"exclude"}}`)
	if err := s.SaveCanvasPrefs(pid, prefs); err != nil {
		t.Fatalf("SaveCanvasPrefs rejected link tag filter fields: %v", err)
	}
	state, err := s.GetCanvasState(pid)
	if err != nil || !strings.Contains(string(state.Prefs), `"linkTags":[" 核心 ","__UNTAGGED__"]`) {
		t.Fatalf("saved link tag filter preferences did not round-trip: %s %v", state.Prefs, err)
	}
	summary, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "链路筛选视图", Prefs: prefs})
	if err != nil {
		t.Fatal(err)
	}
	// A link tag filter must not change the device visibility summary.
	requireCanvasFilterSummary(t, *summary, 2, 2, "排除链路标签: 核心、未打标签")
	for _, bad := range []string{`{"filter":{"linkTagMode":"none"}}`, `{"filter":{"linkTags":[" "]}}`} {
		if err := s.SaveCanvasPrefs(pid, json.RawMessage(bad)); err == nil {
			t.Fatalf("malformed link tag filter was accepted: %s", bad)
		}
	}
}
