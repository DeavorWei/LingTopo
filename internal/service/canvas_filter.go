package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"lingtopo/internal/model"
)

// canvasFilterState mirrors the pure frontend visibility engine. Preferences
// without a filter retain the historical saved device-count summary.
type canvasFilterState struct {
	Enabled          bool
	TagMode          string
	Tags             []string
	IncludeUntagged  bool
	LinkTagMode      string
	LinkTags         []string
	Regions          []string
	Rooms            []string
	Tiers            []string
	Categories       []string
	FormFactors      []string
	Statuses         []string
	Roles            []string
	Keyword          string
	PinnedVisibleIDs []string
	PinnedHiddenIDs  []string
}

// canvasFilterObject keeps object validation case-sensitive and rejects
// duplicate members rather than allowing a later value to hide damaged data.
func canvasFilterObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") || !json.Valid(raw) {
		return nil, fmt.Errorf("需要有效的 JSON 对象")
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	fields := make(map[string]json.RawMessage)
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, fmt.Errorf("JSON 对象字段名无效")
		}
		if _, exists := fields[key]; exists {
			return nil, fmt.Errorf("JSON 对象包含重复字段: %s", key)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		fields[key] = value
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return fields, nil
}

func canvasFilterStrings(raw json.RawMessage) ([]string, error) {
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		return nil, fmt.Errorf("需要字符串数组")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(string(item)) == "null" {
			return nil, fmt.Errorf("字符串数组不能包含 null")
		}
		var value string
		if err := json.Unmarshal(item, &value); err != nil {
			return nil, fmt.Errorf("需要字符串数组: %w", err)
		}
		values = append(values, value)
	}
	return values, nil
}

// Match ECMAScript String.trim: BOM is whitespace, but NEL is not.
func trimCanvasFilterString(value string) string {
	return strings.TrimFunc(value, func(r rune) bool {
		return r == '\uFEFF' || (r != '\u0085' && unicode.IsSpace(r))
	})
}

func normalizeCanvasFilterStrings(values []string) []string {
	normalized := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value = trimCanvasFilterString(value)
		if value != "" && !seen[value] {
			seen[value] = true
			normalized = append(normalized, value)
		}
	}
	return normalized
}

// Missing fields use the frontend defaults, but explicitly malformed fields
// must fail both requests and stored-state reads. Other preference keys remain
// opaque so older display preferences continue to round-trip unchanged.
func decodeCanvasFilterPrefs(raw json.RawMessage) (*canvasFilterState, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	prefs, err := canvasFilterObject(raw)
	if err != nil {
		return nil, fmt.Errorf("画布显示配置 JSON 损坏: %w", err)
	}
	for key := range prefs {
		if key != "filter" && strings.EqualFold(key, "filter") {
			return nil, fmt.Errorf("画布筛选字段名无效: %s", key)
		}
	}
	filterRaw, exists := prefs["filter"]
	if !exists {
		return nil, nil
	}
	fields, err := canvasFilterObject(filterRaw)
	if err != nil {
		return nil, fmt.Errorf("画布 filter 配置无效: %w", err)
	}
	filter := &canvasFilterState{TagMode: "any", LinkTagMode: "any"}
	arrays := map[string]*[]string{
		"tags": &filter.Tags, "regions": &filter.Regions, "rooms": &filter.Rooms,
		"linkTags": &filter.LinkTags,
		"tiers":    &filter.Tiers, "categories": &filter.Categories,
		"formFactors": &filter.FormFactors, "statuses": &filter.Statuses,
		"roles": &filter.Roles, "pinnedVisibleIds": &filter.PinnedVisibleIDs,
		"pinnedHiddenIds": &filter.PinnedHiddenIDs,
	}
	for key, value := range fields {
		if strings.TrimSpace(string(value)) == "null" {
			return nil, fmt.Errorf("画布 filter.%s 不能为 null", key)
		}
		if target, ok := arrays[key]; ok {
			values, err := canvasFilterStrings(value)
			if err != nil {
				return nil, fmt.Errorf("画布 filter.%s 无效: %w", key, err)
			}
			*target = values
			continue
		}
		var err error
		switch key {
		case "enabled":
			err = json.Unmarshal(value, &filter.Enabled)
		case "includeUntagged":
			err = json.Unmarshal(value, &filter.IncludeUntagged)
		case "tagMode":
			err = json.Unmarshal(value, &filter.TagMode)
		case "linkTagMode":
			err = json.Unmarshal(value, &filter.LinkTagMode)
		case "keyword":
			err = json.Unmarshal(value, &filter.Keyword)
		default:
			return nil, fmt.Errorf("画布 filter 字段名无效: %s", key)
		}
		if err != nil {
			return nil, fmt.Errorf("画布 filter.%s 类型无效: %w", key, err)
		}
	}
	for _, values := range [][]string{filter.Tags, filter.LinkTags, filter.PinnedVisibleIDs, filter.PinnedHiddenIDs} {
		for _, value := range values {
			if trimCanvasFilterString(value) == "" {
				return nil, fmt.Errorf("画布筛选标签和设备 ID 不能为空")
			}
		}
	}
	for key, target := range arrays {
		if key != "tags" {
			*target = normalizeCanvasFilterStrings(*target)
		}
	}
	switch filter.TagMode {
	case "any", "all", "exclude":
	default:
		return nil, fmt.Errorf("画布 filter.tagMode 无效: %s", filter.TagMode)
	}
	switch filter.LinkTagMode {
	case "any", "all", "exclude":
	default:
		return nil, fmt.Errorf("画布 filter.linkTagMode 无效: %s", filter.LinkTagMode)
	}
	for _, formFactor := range filter.FormFactors {
		if formFactor != "fixed" && formFactor != "chassis" {
			return nil, fmt.Errorf("画布 filter.formFactors 无效: %s", formFactor)
		}
	}
	for _, status := range filter.Statuses {
		switch status {
		case "new", "reused", "relocated", "retired":
		default:
			return nil, fmt.Errorf("画布 filter.statuses 无效: %s", status)
		}
	}
	filter.Tags, err = model.NormalizeDeviceTagFilter(filter.Tags)
	if err != nil {
		return nil, fmt.Errorf("画布 filter.tags 无效: %w", err)
	}
	// The shared tag picker represents untagged selection with this sentinel.
	// Preserve the original preferences while evaluating it as the dedicated bool.
	tags := make([]string, 0, len(filter.Tags))
	for _, tag := range filter.Tags {
		if model.DeviceTagKey(tag) == "__untagged__" {
			filter.IncludeUntagged = true
		} else {
			tags = append(tags, tag)
		}
	}
	filter.Tags = tags
	filter.LinkTags, err = model.NormalizeLinkTagFilter(filter.LinkTags)
	if err != nil {
		return nil, fmt.Errorf("画布 filter.linkTags 无效: %w", err)
	}
	filter.Keyword = trimCanvasFilterString(filter.Keyword)
	return filter, nil
}

// Only fields required by summary evaluation are loaded; template snapshots,
// interface collections, and chassis-card payloads are intentionally excluded.
type canvasFilterDevice struct {
	ID, Region, Room, Tier, Category, FormFactor, Status, Role string
	Hostname, MgmtIP, Model, Cabinet                           string
	OnCanvas, ChassisReady                                     bool
	Tags                                                       []string
}

func readCanvasFilterDevicesDB(pdb canvasReader) ([]canvasFilterDevice, error) {
	rows, err := pdb.Query(
		`SELECT id, on_canvas, tags_json, region, room, tier, category,
			form_factor, chassis_ready, status, role, hostname, mgmt_ip, model, cabinet
		FROM project_devices`)
	if err != nil {
		return nil, fmt.Errorf("读取拓扑视图摘要设备失败: %w", err)
	}
	defer rows.Close()
	devices := []canvasFilterDevice{}
	for rows.Next() {
		var dev canvasFilterDevice
		var onCanvas, chassisReady int
		var tagsRaw string
		if err := rows.Scan(&dev.ID, &onCanvas, &tagsRaw, &dev.Region, &dev.Room, &dev.Tier, &dev.Category,
			&dev.FormFactor, &chassisReady, &dev.Status, &dev.Role, &dev.Hostname, &dev.MgmtIP, &dev.Model, &dev.Cabinet); err != nil {
			return nil, fmt.Errorf("读取拓扑视图摘要设备失败: %w", err)
		}
		dev.Tags, err = model.DecodeDeviceTagsJSON(tagsRaw)
		if err != nil {
			return nil, fmt.Errorf("设备 %s 标签 JSON 损坏: %w", dev.ID, err)
		}
		dev.OnCanvas, dev.ChassisReady = onCanvas != 0, chassisReady != 0
		devices = append(devices, dev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取拓扑视图摘要设备失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return devices, nil
}

func canvasFilterContains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func (filter *canvasFilterState) visible(dev canvasFilterDevice, onCanvas bool) bool {
	if !onCanvas || canvasFilterContains(filter.PinnedHiddenIDs, dev.ID) {
		return false
	}
	if !filter.Enabled {
		return true
	}
	if canvasFilterContains(filter.PinnedVisibleIDs, dev.ID) {
		return true
	}
	if len(filter.Tags) > 0 || filter.IncludeUntagged {
		if len(dev.Tags) == 0 {
			if !filter.IncludeUntagged && filter.TagMode != "exclude" {
				return false
			}
		} else {
			// An empty selection with includeUntagged must mean only untagged
			// devices, including for the otherwise vacuous all/exclude modes.
			if len(filter.Tags) == 0 {
				return false
			}
			keys := make(map[string]bool, len(dev.Tags))
			for _, tag := range dev.Tags {
				keys[model.DeviceTagKey(tag)] = true
			}
			anyMatch, allMatch := false, true
			for _, tag := range filter.Tags {
				matched := keys[model.DeviceTagKey(tag)]
				anyMatch, allMatch = anyMatch || matched, allMatch && matched
			}
			if (filter.TagMode == "any" && !anyMatch) || (filter.TagMode == "all" && !allMatch) || (filter.TagMode == "exclude" && anyMatch) {
				return false
			}
		}
	}
	for _, dimension := range []struct {
		selected []string
		value    string
	}{
		{filter.Regions, dev.Region}, {filter.Rooms, dev.Room}, {filter.Tiers, dev.Tier},
		{filter.Categories, dev.Category}, {filter.FormFactors, dev.FormFactor},
		{filter.Statuses, dev.Status}, {filter.Roles, dev.Role},
	} {
		if len(dimension.selected) > 0 && !canvasFilterContains(dimension.selected, dimension.value) {
			return false
		}
	}
	if keyword := model.DeviceTagKey(filter.Keyword); keyword != "" {
		for _, value := range []string{dev.Hostname, dev.MgmtIP, dev.Model, dev.Cabinet} {
			if strings.Contains(model.DeviceTagKey(value), keyword) {
				return true
			}
		}
		return false
	}
	return true
}

func (filter *canvasFilterState) summary() string {
	parts := []string{}
	if !filter.Enabled {
		parts = append(parts, "筛选未启用")
	} else {
		if len(filter.Tags) > 0 {
			label := "标签"
			if filter.TagMode == "all" {
				label = "标签(全部)"
			} else if filter.TagMode == "exclude" {
				label = "排除标签"
			}
			parts = append(parts, label+": "+strings.Join(filter.Tags, "、"))
			if filter.IncludeUntagged {
				parts = append(parts, "包含未打标签")
			}
		} else if filter.IncludeUntagged {
			parts = append(parts, "标签: 未打标签")
		}
		if len(filter.LinkTags) > 0 {
			label := "链路标签"
			if filter.LinkTagMode == "all" {
				label = "链路标签(全部)"
			} else if filter.LinkTagMode == "exclude" {
				label = "排除链路标签"
			}
			display := make([]string, len(filter.LinkTags))
			for i, tag := range filter.LinkTags {
				if tag == "__untagged__" {
					display[i] = "未打标签"
				} else {
					display[i] = tag
				}
			}
			parts = append(parts, label+": "+strings.Join(display, "、"))
		}
		for _, dimension := range []struct {
			label  string
			values []string
		}{
			{"区域", filter.Regions}, {"机房", filter.Rooms}, {"层级", filter.Tiers},
			{"分类", filter.Categories}, {"形态", filter.FormFactors}, {"状态", filter.Statuses}, {"角色", filter.Roles},
		} {
			if len(dimension.values) > 0 {
				parts = append(parts, dimension.label+": "+strings.Join(dimension.values, "、"))
			}
		}
		if filter.Keyword != "" {
			parts = append(parts, "关键词: "+filter.Keyword)
		}
		if len(filter.PinnedVisibleIDs) > 0 {
			parts = append(parts, fmt.Sprintf("手动显示: %d", len(filter.PinnedVisibleIDs)))
		}
	}
	if len(filter.PinnedHiddenIDs) > 0 {
		parts = append(parts, fmt.Sprintf("手动隐藏: %d", len(filter.PinnedHiddenIDs)))
	}
	if len(parts) == 0 {
		return "全部设备"
	}
	return strings.Join(parts, "；")
}

func fillCanvasLayoutSummary(summary *model.CanvasLayoutSummary, payload model.CanvasLayoutPayload, filter *canvasFilterState, devices []canvasFilterDevice) {
	summary.VisibleDeviceCount = summary.DeviceCount
	summary.FilterSummary = ""
	if filter == nil {
		return
	}
	membership := make(map[string]bool, len(payload.Positions))
	for _, pos := range payload.Positions {
		membership[pos.DeviceID] = pos.OnCanvas
	}
	summary.VisibleDeviceCount = 0
	summary.FilterSummary = filter.summary()
	for _, dev := range devices {
		onCanvas, captured := membership[dev.ID]
		if !captured {
			// Devices added after the snapshot retain their live membership.
			onCanvas = dev.OnCanvas
		}
		if dev.FormFactor == "chassis" && !dev.ChassisReady {
			onCanvas = false
		}
		if filter.visible(dev, onCanvas) {
			summary.VisibleDeviceCount++
		}
	}
}

func summarizeCanvasLayoutDB(pdb canvasReader, summary *model.CanvasLayoutSummary, payload model.CanvasLayoutPayload) error {
	filter, err := decodeCanvasFilterPrefs(payload.Prefs)
	if err != nil {
		return err
	}
	var devices []canvasFilterDevice
	if filter != nil {
		devices, err = readCanvasFilterDevicesDB(pdb)
		if err != nil {
			return err
		}
	}
	fillCanvasLayoutSummary(summary, payload, filter, devices)
	return nil
}
