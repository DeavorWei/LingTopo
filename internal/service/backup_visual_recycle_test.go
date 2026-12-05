package service

import (
	"database/sql"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func addRecycleVisualFixture(t *testing.T, f *backupSafetyFixture) map[string]any {
	t.Helper()
	mustSafetyExec(t, f.db, `UPDATE project_devices SET on_canvas=1,canvas_x=12,canvas_y=34 WHERE id='a';
		UPDATE project_devices SET on_canvas=1,canvas_x=56,canvas_y=78 WHERE id='b';
		INSERT INTO canvas_annotations(id,kind,title,linked_device_id,link_label)
		VALUES ('ann-a','text','A note','a','wire-a'),('ann-b','text','B note','b','wire-b');`)
	raw := `{"positions":[{"device_id":"a","on_canvas":true,"canvas_x":102,"canvas_y":103,"future_position":{"keep":"a"}},
		{"device_id":"b","on_canvas":true,"canvas_x":202,"canvas_y":203,"future_position":{"keep":"b"}}],
		"annotations":[{"id":"ann-a","kind":"text","title":"A saved note","linked_device_id":"a","link_label":"saved-wire-a","future_annotation":17},
		{"id":"ann-b","kind":"text","title":"B saved note","linked_device_id":"b","link_label":"saved-wire-b","future_annotation":18}],
		"viewport":{"tx":51,"ty":52,"zoom":1.3},"future_layout":{"keep":true}}`
	mustSafetyExec(t, f.db, `INSERT INTO canvas_layouts(id,name,device_count,payload_json) VALUES ('layout','Saved visual',2,?)`, raw)
	var expected map[string]any
	if err := json.Unmarshal([]byte(raw), &expected); err != nil {
		t.Fatal(err)
	}
	return expected
}

func readRecycleVisualLayout(t *testing.T, db *sql.DB) (map[string]any, int) {
	t.Helper()
	var raw string
	var count int
	if err := db.QueryRow(`SELECT payload_json,device_count FROM canvas_layouts WHERE id='layout'`).Scan(&raw, &count); err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	return payload, count
}

func visualItemsByID(t *testing.T, value any, key string) map[string]any {
	t.Helper()
	result := make(map[string]any)
	items, ok := value.([]any)
	if !ok {
		t.Fatalf("visual collection is not an array: %T", value)
	}
	for _, item := range items {
		row, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("visual item is not an object: %T", item)
		}
		id, ok := row[key].(string)
		if !ok {
			t.Fatalf("visual item has no %s: %v", key, row)
		}
		result[id] = row
	}
	return result
}

func assertRecycleVisualRestored(t *testing.T, f *backupSafetyFixture, expected map[string]any) {
	t.Helper()
	actual, count := readRecycleVisualLayout(t, f.db)
	for _, key := range []string{"positions", "annotations"} {
		idKey := "id"
		if key == "positions" {
			idKey = "device_id"
		}
		if !reflect.DeepEqual(visualItemsByID(t, expected[key], idKey), visualItemsByID(t, actual[key], idKey)) {
			t.Fatalf("restored %s lost original coordinates/references/extensions: expected=%v actual=%v", key, expected[key], actual[key])
		}
	}
	if count != 2 {
		t.Fatalf("restored saved layout count=%d, want 2", count)
	}
	if !reflect.DeepEqual(actual["future_layout"], expected["future_layout"]) || !reflect.DeepEqual(actual["viewport"], expected["viewport"]) {
		t.Fatalf("restore changed unrelated layout data: %v", actual)
	}
	for _, id := range []string{"a", "b"} {
		var linked, label string
		if err := f.db.QueryRow(`SELECT linked_device_id,link_label FROM canvas_annotations WHERE id=?`, "ann-"+id).Scan(&linked, &label); err != nil {
			t.Fatal(err)
		}
		if linked != id || label != "wire-"+id {
			t.Fatalf("live annotation %s not restored: linked=%q label=%q", id, linked, label)
		}
	}
}

func deleteRecycleVisualDevices(t *testing.T, f *backupSafetyFixture, batch bool) (string, string) {
	t.Helper()
	devices := NewDeviceService(f.manager, nil)
	if batch {
		result, err := devices.BatchDeleteDevices(f.project.ID, []string{"a", "b"})
		if err != nil {
			t.Fatal(err)
		}
		return "", result.BatchID
	}
	result, err := devices.DeleteDeviceDetailed(f.project.ID, "a")
	if err != nil {
		t.Fatal(err)
	}
	return result.RecycleID, ""
}

func restoreRecycleVisualDevices(f *backupSafetyFixture, itemID, batchID string) error {
	if batchID != "" {
		_, err := f.backups.RestoreRecycleBatch(f.project.ID, batchID)
		return err
	}
	_, err := f.backups.RestoreRecycleBinItem(f.project.ID, itemID)
	return err
}

func TestBackupVisualRecycleRestoresSingleAndBatchReferences(t *testing.T) {
	for _, mode := range []string{"single", "batch", "batch_as_items"} {
		t.Run(mode, func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			expected := addRecycleVisualFixture(t, f)
			itemID, batchID := deleteRecycleVisualDevices(t, f, mode != "single")
			var raw string
			if err := f.db.QueryRow(`SELECT payload_json FROM recycle_bin_items WHERE item_type='device' LIMIT 1`).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			var payload map[string]json.RawMessage
			if err := json.Unmarshal([]byte(raw), &payload); err != nil {
				t.Fatal(err)
			}
			if len(payload["visual_refs"]) == 0 {
				t.Fatal("soft delete omitted recoverable visual references from its snapshot")
			}
			if mode == "batch_as_items" {
				rows, err := f.db.Query(`SELECT id FROM recycle_bin_items WHERE item_type='device' ORDER BY entity_id DESC`)
				if err != nil {
					t.Fatal(err)
				}
				var ids []string
				for rows.Next() {
					var id string
					if err := rows.Scan(&id); err != nil {
						t.Fatal(err)
					}
					ids = append(ids, id)
				}
				if err := rows.Err(); err != nil {
					t.Fatal(err)
				}
				rows.Close()
				for _, id := range ids {
					if err := restoreRecycleVisualDevices(f, id, ""); err != nil {
						t.Fatal(err)
					}
				}
			} else if err := restoreRecycleVisualDevices(f, itemID, batchID); err != nil {
				t.Fatal(err)
			}
			assertRecycleVisualRestored(t, f, expected)
		})
	}
}

func TestBackupVisualRecyclePreservesUserEditsAfterDeletion(t *testing.T) {
	for _, batch := range []bool{false, true} {
		t.Run(map[bool]string{false: "single", true: "batch"}[batch], func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			addRecycleVisualFixture(t, f)
			itemID, batchID := deleteRecycleVisualDevices(t, f, batch)
			mustSafetyExec(t, f.db, `UPDATE canvas_annotations SET title='user edited',link_label='user detached' WHERE id='ann-a';`)
			changed, count := readRecycleVisualLayout(t, f.db)
			changed["viewport"] = map[string]any{"tx": float64(990), "ty": float64(991), "zoom": float64(2)}
			changed["future_layout"] = map[string]any{"user": "new design"}
			raw, err := json.Marshal(changed)
			if err != nil {
				t.Fatal(err)
			}
			mustSafetyExec(t, f.db, `UPDATE canvas_layouts SET payload_json=?,updated_at='user-edited' WHERE id='layout'`, string(raw))
			if err := restoreRecycleVisualDevices(f, itemID, batchID); err != nil {
				t.Fatal(err)
			}
			actual, actualCount := readRecycleVisualLayout(t, f.db)
			if !reflect.DeepEqual(actual, changed) || actualCount != count {
				t.Fatalf("restore overwrote layout changed after deletion: expected=%v actual=%v", changed, actual)
			}
			var title, linked, label string
			if err := f.db.QueryRow(`SELECT title,linked_device_id,link_label FROM canvas_annotations WHERE id='ann-a'`).Scan(&title, &linked, &label); err != nil {
				t.Fatal(err)
			}
			if title != "user edited" || linked != "" || label != "user detached" {
				t.Fatalf("restore overwrote user's annotation: %q %q %q", title, linked, label)
			}
		})
	}
}

func TestBackupVisualRecycleCaptureFailuresAbortDeletion(t *testing.T) {
	for _, failure := range []string{"annotation_query", "layout_json"} {
		t.Run(failure, func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			addRecycleVisualFixture(t, f)
			if failure == "annotation_query" {
				mustSafetyExec(t, f.db, `ALTER TABLE canvas_annotations RENAME TO annotations_unavailable`)
			} else {
				mustSafetyExec(t, f.db, `UPDATE canvas_layouts SET payload_json='{broken' WHERE id='layout'`)
			}
			devices := NewDeviceService(f.manager, nil)
			if _, err := devices.DeleteDeviceDetailed(f.project.ID, "a"); err == nil {
				t.Fatal("visual snapshot failure allowed deletion")
			}
			if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_devices WHERE id='a'`); got != 1 {
				t.Fatal("snapshot failure removed the device")
			}
			if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_links`); got != 1 {
				t.Fatal("snapshot failure removed the link")
			}
			if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM recycle_bin_items`); got != 0 {
				t.Fatal("snapshot failure committed an incomplete recycle row")
			}
		})
	}
}

func TestBackupVisualRecycleRestoreFailuresRollbackAndRemainRetryable(t *testing.T) {
	for _, batch := range []bool{false, true} {
		for _, failure := range []string{"annotation_update", "layout_update", "layout_json"} {
			t.Run(map[bool]string{false: "single/", true: "batch/"}[batch]+failure, func(t *testing.T) {
				f := newBackupSafetyFixture(t)
				expected := addRecycleVisualFixture(t, f)
				itemID, batchID := deleteRecycleVisualDevices(t, f, batch)
				before := safetyRecyclePayloads(t, f.db)
				var deletedPayload string
				if err := f.db.QueryRow(`SELECT payload_json FROM canvas_layouts WHERE id='layout'`).Scan(&deletedPayload); err != nil {
					t.Fatal(err)
				}
				switch failure {
				case "annotation_update":
					mustSafetyExec(t, f.db, `CREATE TRIGGER fail_visual BEFORE UPDATE ON canvas_annotations WHEN NEW.linked_device_id!='' BEGIN SELECT RAISE(ABORT,'injected visual annotation failure'); END;`)
				case "layout_update":
					mustSafetyExec(t, f.db, `CREATE TRIGGER fail_visual BEFORE UPDATE ON canvas_layouts BEGIN SELECT RAISE(ABORT,'injected visual layout failure'); END;`)
				case "layout_json":
					mustSafetyExec(t, f.db, `UPDATE canvas_layouts SET payload_json='{broken' WHERE id='layout'`)
				}
				for attempt := 0; attempt < 2; attempt++ {
					err := restoreRecycleVisualDevices(f, itemID, batchID)
					if err == nil {
						t.Fatal("visual restore failure was silently committed")
					}
					if failure != "layout_json" && !strings.Contains(err.Error(), "injected") {
						t.Fatalf("visual SQL failure lost its error: %v", err)
					}
					if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_devices WHERE id='a'`); got != 0 {
						t.Fatal("visual failure committed partial device restoration")
					}
					if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_links`); got != 0 {
						t.Fatal("visual failure committed partial link restoration")
					}
					if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM canvas_annotations WHERE id='ann-a' AND (linked_device_id!='' OR link_label!='')`); got != 0 {
						t.Fatal("visual failure committed partial annotation restoration")
					}
					if !reflect.DeepEqual(before, safetyRecyclePayloads(t, f.db)) {
						t.Fatal("visual failure consumed or rewrote recovery snapshots")
					}
				}
				if failure == "layout_json" {
					mustSafetyExec(t, f.db, `UPDATE canvas_layouts SET payload_json=? WHERE id='layout'`, deletedPayload)
				} else {
					mustSafetyExec(t, f.db, `DROP TRIGGER fail_visual`)
				}
				if err := restoreRecycleVisualDevices(f, itemID, batchID); err != nil {
					t.Fatalf("could not retry visual restore after repair: %v", err)
				}
				assertRecycleVisualRestored(t, f, expected)
			})
		}
	}
}

func TestBackupVisualRecycleDoesNotRecreateVisualObjectsDeletedAfterDevice(t *testing.T) {
	for _, batch := range []bool{false, true} {
		t.Run(map[bool]string{false: "single", true: "batch"}[batch], func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			addRecycleVisualFixture(t, f)
			itemID, batchID := deleteRecycleVisualDevices(t, f, batch)
			mustSafetyExec(t, f.db, `DELETE FROM canvas_annotations WHERE id='ann-a'; DELETE FROM canvas_layouts WHERE id='layout'`)
			if err := restoreRecycleVisualDevices(f, itemID, batchID); err != nil {
				t.Fatal(err)
			}
			if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM canvas_annotations WHERE id='ann-a'`); got != 0 {
				t.Fatal("device restoration recreated a user-deleted annotation")
			}
			if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM canvas_layouts WHERE id='layout'`); got != 0 {
				t.Fatal("device restoration recreated a user-deleted saved layout")
			}
		})
	}
}

func TestBackupVisualRecycleInvalidVisualSnapshotRollsBack(t *testing.T) {
	f := newBackupSafetyFixture(t)
	addRecycleVisualFixture(t, f)
	itemID, _ := deleteRecycleVisualDevices(t, f, false)
	var raw string
	if err := f.db.QueryRow(`SELECT payload_json FROM recycle_bin_items WHERE id=?`, itemID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	payload["visual_refs"] = json.RawMessage(`"invalid visual references"`)
	invalid, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	mustSafetyExec(t, f.db, `UPDATE recycle_bin_items SET payload_json=? WHERE id=?`, string(invalid), itemID)
	before := safetyRecyclePayloads(t, f.db)
	if err := restoreRecycleVisualDevices(f, itemID, ""); err == nil {
		t.Fatal("invalid visual snapshot was silently ignored")
	}
	if safetyCount(t, f.db, `SELECT COUNT(*) FROM project_devices WHERE id='a'`) != 0 {
		t.Fatal("invalid visual snapshot committed core device restoration")
	}
	if !reflect.DeepEqual(before, safetyRecyclePayloads(t, f.db)) {
		t.Fatal("invalid visual snapshot was consumed")
	}
}

func TestBackupVisualRecycleLegacySnapshotsRemainCompatible(t *testing.T) {
	f := newBackupSafetyFixture(t)
	addRecycleVisualFixture(t, f)
	itemID, _ := deleteRecycleVisualDevices(t, f, false)
	var raw string
	if err := f.db.QueryRow(`SELECT payload_json FROM recycle_bin_items WHERE id=?`, itemID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	delete(payload, "visual_refs")
	legacy, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	mustSafetyExec(t, f.db, `UPDATE recycle_bin_items SET payload_json=? WHERE id=?`, string(legacy), itemID)
	if err := restoreRecycleVisualDevices(f, itemID, ""); err != nil {
		t.Fatalf("legacy snapshot rejected after visual recovery extension: %v", err)
	}
	if got := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_devices WHERE id='a'`); got != 1 {
		t.Fatal("legacy snapshot did not restore device")
	}
	actual, count := readRecycleVisualLayout(t, f.db)
	if len(visualItemsByID(t, actual["positions"], "device_id")) != 1 || count != 1 {
		t.Fatalf("legacy recovery invented unavailable saved coordinates: %v count=%d", actual, count)
	}
}
