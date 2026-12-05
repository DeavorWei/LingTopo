package service

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"lingtopo/internal/model"
)

// Visual snapshots are optional so historical recycle items remain restorable.
// DeletedDeviceIDs is finalized by the delete transaction for the entire batch.
// It describes the cleanup operation, independently of later device restoration order.
type recycleDeviceVisualRefs struct {
	DeletedDeviceIDs []string                  `json:"deleted_device_ids,omitempty"`
	Annotations      []recycleVisualAnnotation `json:"annotations,omitempty"`
	Layouts          []recycleVisualLayout     `json:"layouts,omitempty"`
}

type recycleVisualAnnotation struct {
	Before model.CanvasAnnotation `json:"before"`
	After  model.CanvasAnnotation `json:"after"`
}

type recycleVisualLayout struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Before      json.RawMessage `json:"before"`
}

func readVisualAnnotationTx(tx *sql.Tx, id string) (model.CanvasAnnotation, error) {
	var a model.CanvasAnnotation
	err := tx.QueryRow(`SELECT id,kind,title,content,x,y,width,height,bg_color,border_color,text_color,
		linked_device_id,link_label,z_index,created_at,updated_at FROM canvas_annotations WHERE id=?`, id).Scan(
		&a.ID, &a.Kind, &a.Title, &a.Content, &a.X, &a.Y, &a.Width, &a.Height, &a.BgColor, &a.BorderColor,
		&a.TextColor, &a.LinkedDeviceID, &a.LinkLabel, &a.ZIndex, &a.CreatedAt, &a.UpdatedAt)
	return a, err
}

func visualString(object map[string]json.RawMessage, key string) (string, error) {
	var value string
	if raw := object[key]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", err
		}
	}
	return value, nil
}

func visualObject(raw []byte) (map[string]json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, err
	}
	if object == nil {
		return nil, fmt.Errorf("视觉布局应为 JSON 对象")
	}
	return object, nil
}

func visualObjects(raw json.RawMessage) ([]json.RawMessage, error) {
	var objects []json.RawMessage
	if len(raw) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(raw, &objects); err != nil {
		return nil, err
	}
	for _, item := range objects {
		if _, err := visualObject(item); err != nil {
			return nil, err
		}
	}
	return objects, nil
}

// Compare decoded JSON with exact number tokens while ignoring object-key order.
func visualJSONEqual(a, b []byte) bool {
	decode := func(raw []byte) (any, error) {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value any
		err := decoder.Decode(&value)
		return value, err
	}
	left, leftErr := decode(a)
	right, rightErr := decode(b)
	return leftErr == nil && rightErr == nil && reflect.DeepEqual(left, right)
}

func captureRecycleVisualRefsTx(tx *sql.Tx, deviceID string) (*recycleDeviceVisualRefs, error) {
	refs := &recycleDeviceVisualRefs{DeletedDeviceIDs: []string{deviceID}}
	rows, err := tx.Query(`SELECT id FROM canvas_annotations WHERE linked_device_id=?`, deviceID)
	if err != nil {
		return nil, err
	}
	var annotationIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		annotationIDs = append(annotationIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, id := range annotationIDs {
		before, err := readVisualAnnotationTx(tx, id)
		if err != nil {
			return nil, err
		}
		after := before
		after.LinkedDeviceID, after.LinkLabel = "", ""
		refs.Annotations = append(refs.Annotations, recycleVisualAnnotation{Before: before, After: after})
	}
	rows, err = tx.Query(`SELECT id,name,description,payload_json FROM canvas_layouts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var layout recycleVisualLayout
		var raw string
		if err := rows.Scan(&layout.ID, &layout.Name, &layout.Description, &raw); err != nil {
			return nil, err
		}
		layout.Before = json.RawMessage(raw)
		payload, err := visualObject(layout.Before)
		if err != nil {
			return nil, fmt.Errorf("布局 [%s] 快照无效: %w", layout.ID, err)
		}
		positions, err := visualObjects(payload["positions"])
		if err != nil {
			return nil, err
		}
		annotations, err := visualObjects(payload["annotations"])
		if err != nil {
			return nil, err
		}
		affected := false
		for _, raw := range positions {
			position, err := visualObject(raw)
			if err != nil {
				return nil, err
			}
			id, err := visualString(position, "device_id")
			if err != nil {
				return nil, err
			}
			if id == deviceID {
				affected = true
			}
		}
		for _, raw := range annotations {
			annotation, err := visualObject(raw)
			if err != nil {
				return nil, err
			}
			id, err := visualString(annotation, "linked_device_id")
			if err != nil {
				return nil, err
			}
			if id == deviceID {
				affected = true
			}
		}
		if affected {
			refs.Layouts = append(refs.Layouts, layout)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(refs.Annotations) == 0 && len(refs.Layouts) == 0 {
		return nil, nil
	}
	return refs, nil
}

// Finalize only snapshots made by this delete operation, preserving other recycle items.
func finalizeRecycleVisualRefsTx(tx *sql.Tx, deviceIDs, recycleIDs []string) error {
	for _, recycleID := range recycleIDs {
		if recycleID == "" {
			continue
		}
		var raw string
		if err := tx.QueryRow(`SELECT payload_json FROM recycle_bin_items WHERE id=?`, recycleID).Scan(&raw); err != nil {
			return err
		}
		payload, err := visualObject([]byte(raw))
		if err != nil {
			return err
		}
		var refs *recycleDeviceVisualRefs
		if len(payload["visual_refs"]) == 0 {
			continue
		}
		if err := json.Unmarshal(payload["visual_refs"], &refs); err != nil {
			return err
		}
		if refs == nil {
			continue
		}
		refs.DeletedDeviceIDs = append([]string(nil), deviceIDs...)
		for index := range refs.Annotations {
			after, err := readVisualAnnotationTx(tx, refs.Annotations[index].Before.ID)
			if err != nil {
				return err
			}
			refs.Annotations[index].After = after
		}
		payload["visual_refs"], err = json.Marshal(refs)
		if err != nil {
			return err
		}
		updated, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE recycle_bin_items SET payload_json=? WHERE id=?`, string(updated), recycleID); err != nil {
			return err
		}
	}
	return nil
}

func clearSavedVisualReference(raw json.RawMessage) (json.RawMessage, error) {
	object, err := visualObject(raw)
	if err != nil {
		return nil, err
	}
	object["linked_device_id"], object["link_label"] = json.RawMessage(`""`), json.RawMessage(`""`)
	return json.Marshal(object)
}

// Normalize only the fields cleanup may change. Any other edit remains observable.
func normalizeDeletedVisualLayout(raw json.RawMessage, deleted map[string]bool) (json.RawMessage, error) {
	payload, err := visualObject(raw)
	if err != nil {
		return nil, err
	}
	positions, err := visualObjects(payload["positions"])
	if err != nil {
		return nil, err
	}
	remaining := make([]json.RawMessage, 0, len(positions))
	for _, raw := range positions {
		position, err := visualObject(raw)
		if err != nil {
			return nil, err
		}
		id, err := visualString(position, "device_id")
		if err != nil {
			return nil, err
		}
		if !deleted[id] {
			remaining = append(remaining, raw)
		}
	}
	if len(remaining) != len(positions) {
		payload["positions"], err = json.Marshal(remaining)
		if err != nil {
			return nil, err
		}
	}
	annotations, err := visualObjects(payload["annotations"])
	if err != nil {
		return nil, err
	}
	for index, raw := range annotations {
		annotation, err := visualObject(raw)
		if err != nil {
			return nil, err
		}
		id, err := visualString(annotation, "linked_device_id")
		if err != nil {
			return nil, err
		}
		if deleted[id] {
			annotations[index], err = clearSavedVisualReference(raw)
			if err != nil {
				return nil, err
			}
		}
	}
	if len(payload["annotations"]) > 0 {
		payload["annotations"], err = json.Marshal(annotations)
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(payload)
}

// A batch may be restored whole or one device at a time. Accept only each original
// grouped position or its absence, and each original grouped annotation or its exact
// cleanup value; reject edits even when they concern a device in the deleted group.
func compatibleVisualLayout(before, current json.RawMessage, deleted map[string]bool) (bool, error) {
	original, err := visualObject(before)
	if err != nil {
		return false, err
	}
	actual, err := visualObject(current)
	if err != nil {
		return false, err
	}
	oldPositions, err := visualObjects(original["positions"])
	if err != nil {
		return false, err
	}
	positions, err := visualObjects(actual["positions"])
	if err != nil {
		return false, err
	}
	// The current array must be the original sequence with only deleted-group
	// entries removed; user reordering or duplicate entries are edits too.
	positionIndex := 0
	for _, old := range oldPositions {
		if positionIndex < len(positions) && visualJSONEqual(old, positions[positionIndex]) {
			positionIndex++
			continue
		}
		object, err := visualObject(old)
		if err != nil {
			return false, err
		}
		id, err := visualString(object, "device_id")
		if err != nil {
			return false, err
		}
		if !deleted[id] {
			return false, nil
		}
	}
	if positionIndex != len(positions) {
		return false, nil
	}
	oldAnnotations, err := visualObjects(original["annotations"])
	if err != nil {
		return false, err
	}
	annotations, err := visualObjects(actual["annotations"])
	if err != nil {
		return false, err
	}
	for _, old := range oldAnnotations {
		object, err := visualObject(old)
		if err != nil {
			return false, err
		}
		linkedID, err := visualString(object, "linked_device_id")
		if err != nil {
			return false, err
		}
		if !deleted[linkedID] {
			continue
		}
		id, err := visualString(object, "id")
		if err != nil {
			return false, err
		}
		cleaned, err := clearSavedVisualReference(old)
		if err != nil {
			return false, err
		}
		for _, currentAnnotation := range annotations {
			entry, err := visualObject(currentAnnotation)
			if err != nil {
				return false, err
			}
			currentID, err := visualString(entry, "id")
			if err != nil {
				return false, err
			}
			if currentID == id && !visualJSONEqual(old, currentAnnotation) && !visualJSONEqual(cleaned, currentAnnotation) {
				return false, nil
			}
		}
	}
	normalBefore, err := normalizeDeletedVisualLayout(before, deleted)
	if err != nil {
		return false, err
	}
	normalCurrent, err := normalizeDeletedVisualLayout(current, deleted)
	if err != nil {
		return false, err
	}
	return visualJSONEqual(normalBefore, normalCurrent), nil
}

func restoreVisualLayoutDevice(before, current json.RawMessage, deleted map[string]bool, deviceID string) (json.RawMessage, int, error) {
	original, err := visualObject(before)
	if err != nil {
		return nil, 0, err
	}
	payload, err := visualObject(current)
	if err != nil {
		return nil, 0, err
	}
	oldPositions, err := visualObjects(original["positions"])
	if err != nil {
		return nil, 0, err
	}
	positions, err := visualObjects(payload["positions"])
	if err != nil {
		return nil, 0, err
	}
	present := make(map[string]bool)
	for _, raw := range positions {
		position, err := visualObject(raw)
		if err != nil {
			return nil, 0, err
		}
		id, err := visualString(position, "device_id")
		if err != nil {
			return nil, 0, err
		}
		present[id] = true
	}
	restored := make([]json.RawMessage, 0, len(oldPositions))
	count := 0
	for _, raw := range oldPositions {
		position, err := visualObject(raw)
		if err != nil {
			return nil, 0, err
		}
		id, err := visualString(position, "device_id")
		if err != nil {
			return nil, 0, err
		}
		if deleted[id] && id != deviceID && !present[id] {
			continue
		}
		restored = append(restored, raw)
		var onCanvas bool
		if len(position["on_canvas"]) > 0 {
			if err := json.Unmarshal(position["on_canvas"], &onCanvas); err != nil {
				return nil, 0, err
			}
		}
		if onCanvas {
			count++
		}
	}
	if len(original["positions"]) > 0 {
		payload["positions"], err = json.Marshal(restored)
		if err != nil {
			return nil, 0, err
		}
	}
	oldAnnotations, err := visualObjects(original["annotations"])
	if err != nil {
		return nil, 0, err
	}
	annotations, err := visualObjects(payload["annotations"])
	if err != nil {
		return nil, 0, err
	}
	for _, old := range oldAnnotations {
		object, err := visualObject(old)
		if err != nil {
			return nil, 0, err
		}
		linkedID, err := visualString(object, "linked_device_id")
		if err != nil {
			return nil, 0, err
		}
		if linkedID != deviceID {
			continue
		}
		id, err := visualString(object, "id")
		if err != nil {
			return nil, 0, err
		}
		for index, raw := range annotations {
			annotation, err := visualObject(raw)
			if err != nil {
				return nil, 0, err
			}
			currentID, err := visualString(annotation, "id")
			if err != nil {
				return nil, 0, err
			}
			if currentID == id {
				annotations[index] = old
			}
		}
	}
	if len(payload["annotations"]) > 0 {
		payload["annotations"], err = json.Marshal(annotations)
		if err != nil {
			return nil, 0, err
		}
	}
	raw, err := json.Marshal(payload)
	return raw, count, err
}

func restoreRecycleVisualRefsTx(tx *sql.Tx, deviceID string, refs *recycleDeviceVisualRefs) error {
	if refs == nil {
		return nil
	}
	deleted := make(map[string]bool, len(refs.DeletedDeviceIDs)+1)
	deleted[deviceID] = true
	for _, id := range refs.DeletedDeviceIDs {
		deleted[id] = true
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	for _, saved := range refs.Annotations {
		current, err := readVisualAnnotationTx(tx, saved.Before.ID)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(current, saved.After) {
			continue
		}
		if _, err := tx.Exec(`UPDATE canvas_annotations SET linked_device_id=?,link_label=?,updated_at=? WHERE id=?`,
			saved.Before.LinkedDeviceID, saved.Before.LinkLabel, now, saved.Before.ID); err != nil {
			return err
		}
	}
	for _, saved := range refs.Layouts {
		var name, description string
		var currentRaw string
		err := tx.QueryRow(`SELECT name,description,payload_json FROM canvas_layouts WHERE id=?`, saved.ID).Scan(&name, &description, &currentRaw)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		current := json.RawMessage(currentRaw)
		compatible, err := compatibleVisualLayout(saved.Before, current, deleted)
		if err != nil {
			return fmt.Errorf("恢复布局 [%s] 视觉引用失败: %w", saved.ID, err)
		}
		if !compatible || name != saved.Name || description != saved.Description {
			continue
		}
		restored, count, err := restoreVisualLayoutDevice(saved.Before, current, deleted, deviceID)
		if err != nil {
			return err
		}
		if visualJSONEqual(current, restored) {
			continue
		}
		if _, err := tx.Exec(`UPDATE canvas_layouts SET payload_json=?,device_count=?,updated_at=? WHERE id=?`, string(restored), count, now, saved.ID); err != nil {
			return err
		}
	}
	return nil
}
