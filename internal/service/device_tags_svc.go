package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"lingtopo/internal/model"
)

// NormalizeDeviceTags is the public service compatibility wrapper for IO callers.
func NormalizeDeviceTags(raw []string) ([]string, error) { return model.NormalizeDeviceTags(raw) }

func encodeDeviceTags(tags []string) (string, error) {
	normalized, err := model.NormalizeDeviceTags(tags)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(normalized)
	return string(raw), err
}

func batchCreateTags(defaults, row []string) ([]string, error) {
	if row != nil {
		return model.NormalizeDeviceTags(row)
	}
	return model.NormalizeDeviceTags(defaults)
}

func applyDeviceTagOperation(current, requested []string, op string) ([]string, error) {
	switch op {
	case "":
		return current, nil
	case "replace":
		return model.NormalizeDeviceTags(requested)
	case "append":
		combined := append(append([]string{}, current...), requested...)
		return model.NormalizeDeviceTags(combined)
	case "remove":
		remove := make(map[string]bool, len(requested))
		for _, tag := range requested {
			remove[model.DeviceTagKey(tag)] = true
		}
		out := []string{}
		for _, tag := range current {
			if !remove[model.DeviceTagKey(tag)] {
				out = append(out, tag)
			}
		}
		return out, nil
	default:
		return nil, fmt.Errorf("tag_op 必须为 append、remove 或 replace")
	}
}

func normalizeDeviceTagColors(raw map[string]string) (map[string]string, error) {
	if raw == nil {
		return nil, nil
	}
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make(map[string]string, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, key := range keys {
		tags, err := model.NormalizeDeviceTags([]string{key})
		if err != nil {
			return nil, err
		}
		if len(tags) != 1 {
			return nil, fmt.Errorf("标签颜色的标签名不能为空")
		}
		color, err := normalizeOptionalHexColor(raw[key])
		if err != nil {
			return nil, err
		}
		if color == "" {
			return nil, fmt.Errorf("标签颜色必须为 #RGB 或 #RRGGBB")
		}
		normalizedKey := model.DeviceTagKey(tags[0])
		if !seen[normalizedKey] {
			out[tags[0]], seen[normalizedKey] = color, true
		}
	}
	return out, nil
}

func decodeDeviceTagColors(raw string) (map[string]string, error) {
	var colors map[string]string
	if err := decodeProjectSettingsJSON("settings_tag_colors_json", raw, &colors, '{'); err != nil {
		return nil, err
	}
	return normalizeDeviceTagColors(colors)
}

// projectInterfaceTagsSQL returns only JSON membership predicates. Keys use the
// same Unicode lowercasing as JS and never substring/LIKE matching. Untagged is
// an OR branch for any/all; exclude always retains untagged devices.
func projectInterfaceTagsSQL(filter model.ProjectInterfacesFilter) (string, []any, error) {
	raw := filter.Tags
	if raw == nil && strings.TrimSpace(filter.Tag) != "" {
		raw = strings.Split(filter.Tag, ",")
	}
	tags, err := model.NormalizeDeviceTagFilter(raw)
	if err != nil {
		return "", nil, err
	}
	mode := strings.TrimSpace(filter.TagMode)
	if mode == "" {
		mode = "any"
	}
	if mode != "any" && mode != "all" && mode != "exclude" {
		return "", nil, fmt.Errorf("tag_mode 必须为 any、all 或 exclude")
	}
	if len(tags) == 0 {
		return "", nil, nil
	}
	clauses := []string{}
	args := []any{}
	untagged := false
	for _, tag := range tags {
		if model.DeviceTagKey(tag) == "__untagged__" {
			untagged = true
			continue
		}
		clauses = append(clauses, "EXISTS (SELECT 1 FROM json_each(d.tags_json) AS tag WHERE tag.type = 'text' AND lingtopo_device_tag_key(tag.value) = ?)")
		args = append(args, model.DeviceTagKey(tag))
	}
	if len(clauses) == 0 && untagged {
		return "json_array_length(d.tags_json) = 0", nil, nil
	}
	if mode == "exclude" {
		if len(clauses) == 0 {
			return "", nil, nil
		}
		return "NOT (" + strings.Join(clauses, " OR ") + ")", args, nil
	}
	join := " OR "
	if mode == "all" {
		join = " AND "
	}
	predicate := strings.Join(clauses, join)
	if predicate != "" {
		predicate = "(" + predicate + ")"
	}
	if untagged {
		if predicate != "" {
			predicate += " OR "
		}
		predicate += "json_array_length(d.tags_json) = 0"
	}
	return "(" + predicate + ")", args, nil
}

// RenameProjectTag atomically renames/merges a project tag in devices, current
// canvas preferences, every saved layout and custom colors. The count includes
// only devices whose normalized labels changed. Any invalid persisted JSON or
// failed write rolls back all affected data; unrelated JSON fields are retained.
func (s *DeviceService) RenameProjectTag(projectID, oldTag, newTag string) (int, error) {
	old, err := model.NormalizeDeviceTags([]string{oldTag})
	if err != nil {
		return 0, err
	}
	next, err := model.NormalizeDeviceTags([]string{newTag})
	if err != nil {
		return 0, err
	}
	if len(old) != 1 || len(next) != 1 {
		return 0, fmt.Errorf("新旧标签名不能为空")
	}
	return s.mutateProjectTag(projectID, old[0], next[0], false)
}

// RemoveProjectTag removes only the label and its color/filter references, never
// the devices. It shares the same transaction and count contract as rename.
func (s *DeviceService) RemoveProjectTag(projectID, tag string) (int, error) {
	tags, err := model.NormalizeDeviceTags([]string{tag})
	if err != nil {
		return 0, err
	}
	if len(tags) != 1 {
		return 0, fmt.Errorf("标签名不能为空")
	}
	return s.mutateProjectTag(projectID, tags[0], "", true)
}

func mutateDeviceTagList(tags []string, oldKey, newTag string, remove bool) ([]string, error) {
	return mutateTagList(tags, oldKey, newTag, remove, model.NormalizeDeviceTags)
}

func mutateTagList(tags []string, oldKey, newTag string, remove bool, normalize func([]string) ([]string, error)) ([]string, error) {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if model.DeviceTagKey(tag) != oldKey {
			out = append(out, tag)
		} else if !remove {
			out = append(out, newTag)
		}
	}
	return normalize(out)
}

type deviceTagJSONRow struct{ id, raw string }

func readDeviceTagJSONRows(tx *sql.Tx, query string) ([]deviceTagJSONRow, error) {
	rows, err := tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []deviceTagJSONRow{}
	for rows.Next() {
		var row deviceTagJSONRow
		if err := rows.Scan(&row.id, &row.raw); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// Rewrite only an existing path, retaining unknown fields and precise numeric
// JSON tokens through RawMessage. Missing prefs/filter/tags is a valid no-op.
func rewriteCanvasTagReferences(raw json.RawMessage, path []string, oldKey, newTag string, remove bool) (json.RawMessage, bool, error) {
	if len(path) == 0 {
		tags, err := model.DecodeDeviceTagFilterJSON(string(raw))
		if err != nil {
			return nil, false, err
		}
		next, err := mutateTagList(tags, oldKey, newTag, remove, model.NormalizeDeviceTagFilter)
		if err != nil {
			return nil, false, err
		}
		before, _ := json.Marshal(tags)
		after, err := json.Marshal(next)
		return after, string(before) != string(after), err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed[0] != '{' {
		return nil, false, fmt.Errorf("画布标签引用的 %s 上层必须为 JSON 对象", path[0])
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, false, err
	}
	child, ok := object[path[0]]
	if !ok {
		return raw, false, nil
	}
	next, changed, err := rewriteCanvasTagReferences(child, path[1:], oldKey, newTag, remove)
	if err != nil || !changed {
		return raw, false, err
	}
	object[path[0]] = next
	encoded, err := json.Marshal(object)
	return encoded, true, err
}

func (s *DeviceService) mutateProjectTag(projectID, oldTag, newTag string, remove bool) (int, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return 0, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	oldKey := model.DeviceTagKey(oldTag)
	now := time.Now().Format("2006-01-02 15:04:05")
	devices, err := readDeviceTagJSONRows(tx, "SELECT id, tags_json FROM project_devices ORDER BY id")
	if err != nil {
		return 0, err
	}
	changedCount := 0
	for _, device := range devices {
		tags, err := model.DecodeDeviceTagsJSON(device.raw)
		if err != nil {
			return 0, fmt.Errorf("设备 [%s] 标签无效: %w", device.id, err)
		}
		next, err := mutateDeviceTagList(tags, oldKey, newTag, remove)
		if err != nil {
			return 0, err
		}
		before, _ := json.Marshal(tags)
		after, _ := json.Marshal(next)
		if string(before) == string(after) {
			continue
		}
		if _, err := tx.Exec("UPDATE project_devices SET tags_json=?, updated_at=? WHERE id=?", string(after), now, device.id); err != nil {
			return 0, err
		}
		changedCount++
	}
	prefs, err := readDeviceTagJSONRows(tx, "SELECT key, value FROM project_meta WHERE key='canvas_prefs'")
	if err != nil {
		return 0, err
	}
	for _, pref := range prefs {
		next, changed, err := rewriteCanvasTagReferences(json.RawMessage(pref.raw), []string{"filter", "tags"}, oldKey, newTag, remove)
		if err != nil {
			return 0, fmt.Errorf("当前画布偏好标签引用无效: %w", err)
		}
		if changed {
			if _, err := tx.Exec("UPDATE project_meta SET value=? WHERE key=?", string(next), pref.id); err != nil {
				return 0, err
			}
		}
	}
	layouts, err := readDeviceTagJSONRows(tx, "SELECT id, payload_json FROM canvas_layouts ORDER BY id")
	if err != nil {
		return 0, err
	}
	for _, layout := range layouts {
		next, changed, err := rewriteCanvasTagReferences(json.RawMessage(layout.raw), []string{"prefs", "filter", "tags"}, oldKey, newTag, remove)
		if err != nil {
			return 0, fmt.Errorf("布局 [%s] 标签引用无效: %w", layout.id, err)
		}
		if changed {
			if _, err := tx.Exec("UPDATE canvas_layouts SET payload_json=?, updated_at=? WHERE id=?", string(next), now, layout.id); err != nil {
				return 0, err
			}
		}
	}
	colorsRows, err := readDeviceTagJSONRows(tx, "SELECT key, value FROM project_meta WHERE key='settings_tag_colors_json'")
	if err != nil {
		return 0, err
	}
	for _, row := range colorsRows {
		colors, err := decodeDeviceTagColors(row.raw)
		if err != nil {
			return 0, err
		}
		oldColor, targetColor := "", ""
		for name, color := range colors {
			key := model.DeviceTagKey(name)
			if key == oldKey {
				oldColor = color
				delete(colors, name)
			} else if !remove && key == model.DeviceTagKey(newTag) {
				targetColor = color
				delete(colors, name)
			}
		}
		if !remove && (oldColor != "" || targetColor != "") {
			if targetColor != "" {
				colors[newTag] = targetColor
			} else {
				colors[newTag] = oldColor
			}
		}
		encoded, err := json.Marshal(colors)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec("UPDATE project_meta SET value=? WHERE key=?", string(encoded), row.id); err != nil {
			return 0, err
		}
	}
	ruleRows, err := readDeviceTagJSONRows(tx, "SELECT key, value FROM project_meta WHERE key='settings_link_color_rules_json'")
	if err != nil {
		return 0, err
	}
	for _, row := range ruleRows {
		var cfg model.LinkColorRulesConfig
		if err := json.Unmarshal([]byte(row.raw), &cfg); err != nil {
			return 0, fmt.Errorf("读取设备标签染色条件失败: %w", err)
		}
		nextCfg, changed, err := model.RewriteDeviceTagConditionsForTag(cfg, oldTag, newTag, remove)
		if err != nil {
			return 0, fmt.Errorf("更新设备标签染色条件失败: %w", err)
		}
		if changed {
			encoded, err := json.Marshal(nextCfg)
			if err != nil {
				return 0, err
			}
			if _, err := tx.Exec("UPDATE project_meta SET value=? WHERE key=?", string(encoded), row.id); err != nil {
				return 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return changedCount, nil
}
