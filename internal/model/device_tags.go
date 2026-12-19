package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

const (
	MaxDeviceTags     = 20
	MaxDeviceTagRunes = 32
)

// DeviceTagKey matches ECMAScript String.toLowerCase, including contextual and
// expanding Unicode mappings. Do not use SQLite LOWER or locale-specific casing.
func DeviceTagKey(tag string) string {
	return cases.Lower(language.Und).String(tag)
}

// NormalizeDeviceTags trims ECMAScript whitespace (including BOM), drops empty
// labels, and deduplicates without changing the first spelling or order. Raw
// control characters are rejected even at the edges. The result is never nil.
func NormalizeDeviceTags(raw []string) ([]string, error) {
	return normalizeDeviceTagList(raw, MaxDeviceTags, false)
}

func normalizeDeviceTagList(raw []string, maxTags int, allowUntagged bool) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, value := range raw {
		if !utf8.ValidString(value) {
			return nil, fmt.Errorf("设备标签不是有效 UTF-8 文本")
		}
		for _, r := range value {
			if unicode.IsControl(r) {
				return nil, fmt.Errorf("设备标签不能包含控制字符、换行或制表符")
			}
		}
		tag := strings.TrimFunc(value, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > MaxDeviceTagRunes {
			return nil, fmt.Errorf("单个设备标签不能超过 %d 个字符", MaxDeviceTagRunes)
		}
		key := DeviceTagKey(tag)
		if key == "__untagged__" {
			if !allowUntagged {
				return nil, fmt.Errorf("__untagged__ 是未打标签筛选的保留标识，不能用作设备标签")
			}
			tag = key
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tag)
		if maxTags > 0 && len(out) > maxTags {
			return nil, fmt.Errorf("每台设备最多允许 %d 个标签", MaxDeviceTags)
		}
	}
	return out, nil
}

// DecodeDeviceTagsJSON strictly accepts a JSON string array, then normalizes it.
// A legacy empty database cell represents []; JSON null and null members are
// corruption, never an instruction to discard tags.
func DecodeDeviceTagsJSON(raw string) ([]string, error) {
	return decodeDeviceTagsJSON(raw, NormalizeDeviceTags)
}

// NormalizeDeviceTagFilter has the same per-label rules as device tags, but a
// project filter may select more than one device's twenty-label capacity.
func NormalizeDeviceTagFilter(raw []string) ([]string, error) {
	return normalizeDeviceTagList(raw, 0, true)
}

// DecodeDeviceTagFilterJSON strictly decodes filter references without applying
// the per-device maximum number of tags.
func DecodeDeviceTagFilterJSON(raw string) ([]string, error) {
	return decodeDeviceTagsJSON(raw, NormalizeDeviceTagFilter)
}

func decodeDeviceTagsJSON(raw string, normalize func([]string) ([]string, error)) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}, nil
	}
	if raw[0] != '[' {
		return nil, fmt.Errorf("设备 tags_json 必须是 JSON 字符串数组")
	}
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("解析设备 tags_json 失败: %w", err)
	}
	tags := make([]string, 0, len(items))
	for _, item := range items {
		item = json.RawMessage(strings.TrimSpace(string(item)))
		if len(item) == 0 || item[0] != '"' {
			return nil, fmt.Errorf("设备 tags_json 只能包含字符串")
		}
		var tag string
		if err := json.Unmarshal(item, &tag); err != nil {
			return nil, fmt.Errorf("解析设备标签失败: %w", err)
		}
		tags = append(tags, tag)
	}
	return normalize(tags)
}

// RejectDeviceTagFieldAliases enforces the canonical new tag field names even
// though encoding/json would otherwise accept case-insensitive aliases.
func RejectDeviceTagFieldAliases(fields map[string]json.RawMessage) error {
	for name := range fields {
		for _, canonical := range []string{"tags", "tag_op", "tag_colors"} {
			if name != canonical && strings.EqualFold(name, canonical) {
				return fmt.Errorf("标签字段必须使用 %s", canonical)
			}
		}
	}
	return nil
}

// Decode request tags before typed unmarshalling: encoding/json otherwise accepts
// null array members as empty strings. Missing tags stays nil for patch semantics.
func decodeRequestDeviceTags(data []byte) ([]string, bool, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, false, err
	}
	if err := RejectDeviceTagFieldAliases(fields); err != nil {
		return nil, false, err
	}
	raw, ok := fields["tags"]
	if !ok {
		return nil, false, nil
	}
	tags, err := DecodeDeviceTagsJSON(string(raw))
	return tags, true, err
}

func (r *BatchCreateDeviceItem) UnmarshalJSON(data []byte) error {
	type plain BatchCreateDeviceItem
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	tags, present, err := decodeRequestDeviceTags(data)
	if err != nil {
		return err
	}
	*r = BatchCreateDeviceItem(value)
	if present {
		r.Tags = tags
	}
	return nil
}

func (r *BatchCreateDevicesRequest) UnmarshalJSON(data []byte) error {
	type plain BatchCreateDevicesRequest
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	tags, present, err := decodeRequestDeviceTags(data)
	if err != nil {
		return err
	}
	*r = BatchCreateDevicesRequest(value)
	if present {
		r.Tags = tags
	}
	return nil
}

func (r *BatchUpdateDevicesRequest) UnmarshalJSON(data []byte) error {
	type plain BatchUpdateDevicesRequest
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	tags, present, err := decodeRequestDeviceTags(data)
	if err != nil {
		return err
	}
	*r = BatchUpdateDevicesRequest(value)
	if present {
		r.Tags = tags
	}
	return nil
}

func (r *UpdateProjectSettingsRequest) UnmarshalJSON(data []byte) error {
	type plain UpdateProjectSettingsRequest
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if err := RejectDeviceTagFieldAliases(fields); err != nil {
		return err
	}
	if raw, ok := fields["tag_colors"]; ok {
		var colors map[string]json.RawMessage
		if len(raw) == 0 || raw[0] != '{' {
			return fmt.Errorf("tag_colors 必须为颜色对象")
		}
		if err := json.Unmarshal(raw, &colors); err != nil {
			return err
		}
		for _, color := range colors {
			if len(color) == 0 || color[0] != '"' {
				return fmt.Errorf("tag_colors 色值必须为字符串")
			}
		}
	}
	for _, fieldName := range []string{"allowed_template_ids", "allowed_optic_models"} {
		for k, raw := range fields {
			if !strings.EqualFold(k, fieldName) {
				continue
			}
			trimmed := strings.TrimSpace(string(raw))
			if len(trimmed) == 0 || trimmed[0] != '[' {
				return fmt.Errorf("%s 必须为数组", fieldName)
			}
			var arr []json.RawMessage
			if err := json.Unmarshal([]byte(trimmed), &arr); err != nil {
				return fmt.Errorf("%s 必须为字符串数组", fieldName)
			}
			for _, elem := range arr {
				et := strings.TrimSpace(string(elem))
				if len(et) == 0 || et[0] != '"' {
					return fmt.Errorf("%s 必须为字符串数组", fieldName)
				}
			}
		}
	}
	*r = UpdateProjectSettingsRequest(value)
	r.present = fields
	return nil
}

// HasField preserves historical full-replacement semantics for Go struct callers
// while JSON clients can safely send a single setting (for example tag_colors).
func (r UpdateProjectSettingsRequest) HasField(name string) bool {
	if r.present == nil {
		return true
	}
	for field := range r.present {
		if strings.EqualFold(field, name) {
			return true
		}
	}
	return false
}

// MarshalJSON keeps tags:[] stable even for callers constructing a zero value.
func (row BatchCreatePreviewRow) MarshalJSON() ([]byte, error) {
	type plain BatchCreatePreviewRow
	tags := row.Tags
	if tags == nil {
		tags = []string{}
	}
	return json.Marshal(struct {
		plain
		Tags []string `json:"tags"`
	}{plain: plain(row), Tags: tags})
}

func (row ExcelImportPreviewRow) MarshalJSON() ([]byte, error) {
	type plain ExcelImportPreviewRow
	tags := row.Tags
	if tags == nil {
		tags = []string{}
	}
	return json.Marshal(struct {
		plain
		Tags []string `json:"tags"`
	}{plain: plain(row), Tags: tags})
}

func (d ProjectDevice) MarshalJSON() ([]byte, error) {
	type plain ProjectDevice
	tags := d.Tags
	if tags == nil {
		tags = []string{}
	}
	return json.Marshal(struct {
		plain
		Tags []string `json:"tags"`
	}{plain: plain(d), Tags: tags})
}
