package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxLinkTags     = 20
	MaxLinkTagRunes = 32
)

// NormalizeLinkTags applies the same hygiene rules as device tags without sharing
// the device tag dictionary. Link tags are an independent namespace.
func NormalizeLinkTags(raw []string) ([]string, error) {
	return normalizeLinkTagList(raw, false, MaxLinkTags)
}

// NormalizeLinkTagFilter validates a saved canvas filter selection. A filter may
// reference more tags than one link can carry and may use the shared untagged
// sentinel; the sentinel is canonicalized to its lowercase value.
func NormalizeLinkTagFilter(raw []string) ([]string, error) {
	return normalizeLinkTagList(raw, true, 0)
}

func normalizeLinkTagList(raw []string, allowUntagged bool, maxTags int) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, value := range raw {
		if !utf8.ValidString(value) {
			return nil, fmt.Errorf("链路标签不是有效 UTF-8 文本")
		}
		for _, r := range value {
			if unicode.IsControl(r) {
				return nil, fmt.Errorf("链路标签不能包含控制字符、换行或制表符")
			}
		}
		tag := strings.TrimFunc(value, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > MaxLinkTagRunes {
			return nil, fmt.Errorf("单个链路标签不能超过 %d 个字符", MaxLinkTagRunes)
		}
		key := DeviceTagKey(tag)
		if key == "__untagged__" {
			if !allowUntagged {
				return nil, fmt.Errorf("__untagged__ 是未打标签筛选的保留标识，不能用作链路标签")
			}
			tag = key
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tag)
		if maxTags > 0 && len(out) > maxTags {
			return nil, fmt.Errorf("每条链路最多允许 %d 个标签", MaxLinkTags)
		}
	}
	return out, nil
}

// DecodeLinkTagsJSON strictly accepts a JSON string array then normalizes it.
// A legacy empty cell means [] and JSON null / null members are corruption.
func DecodeLinkTagsJSON(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{}, nil
	}
	if trimmed[0] != '[' {
		return nil, fmt.Errorf("链路 tags_json 必须是 JSON 字符串数组")
	}
	return decodeLinkTagArray([]byte(trimmed))
}

// DecodeLinkTagsField validates a request field that must be a JSON string array.
func DecodeLinkTagsField(raw json.RawMessage) ([]string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, fmt.Errorf("tags 必须为字符串数组")
	}
	return decodeLinkTagArray([]byte(trimmed))
}

func decodeLinkTagArray(raw []byte) ([]string, error) {
	items := []json.RawMessage{}
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("解析链路标签失败: %w", err)
	}
	tags := make([]string, 0, len(items))
	for _, item := range items {
		it := strings.TrimSpace(string(item))
		if len(it) == 0 || it[0] != '"' {
			return nil, fmt.Errorf("链路标签只能包含字符串")
		}
		var tag string
		if err := json.Unmarshal(item, &tag); err != nil {
			return nil, fmt.Errorf("解析链路标签失败: %w", err)
		}
		tags = append(tags, tag)
	}
	return NormalizeLinkTags(tags)
}

// ApplyLinkTagOperation applies append / remove / replace to one link tag list.
// Tags are compared with the same case-insensitive key used for normalization.
func ApplyLinkTagOperation(current []string, op string, incoming []string) ([]string, error) {
	cleanIncoming, err := NormalizeLinkTags(incoming)
	if err != nil {
		return nil, err
	}
	switch op {
	case "append":
		merged := append(append([]string{}, current...), cleanIncoming...)
		return NormalizeLinkTags(merged)
	case "remove":
		removeKeys := make(map[string]bool, len(cleanIncoming))
		for _, tag := range cleanIncoming {
			removeKeys[DeviceTagKey(tag)] = true
		}
		kept := make([]string, 0, len(current))
		for _, tag := range current {
			if !removeKeys[DeviceTagKey(tag)] {
				kept = append(kept, tag)
			}
		}
		return kept, nil
	case "replace":
		return cleanIncoming, nil
	default:
		return nil, fmt.Errorf("链路标签批量操作仅支持 append、remove 或 replace")
	}
}

// RewriteDeviceTagConditionsForTag follows a device-tag rename/removal in
// device_tag conditions only. Link tags are an independent namespace and are not
// affected. A condition whose tags become empty is dropped; a rule left without
// any condition is dropped too because a condition-less rule is never valid.
func RewriteDeviceTagConditionsForTag(config LinkColorRulesConfig, oldTag, newTag string, remove bool) (LinkColorRulesConfig, bool, error) {
	oldKey := DeviceTagKey(oldTag)
	changed := false
	rules := make([]LinkColorRule, 0, len(config.Rules))
	for _, rule := range config.Rules {
		conds := make([]LinkColorCondition, 0, len(rule.Conditions))
		for _, cond := range rule.Conditions {
			if cond.Type == "device_tag" {
				next := make([]string, 0, len(cond.Tags))
				condChanged := false
				for _, tag := range cond.Tags {
					if DeviceTagKey(tag) == oldKey {
						condChanged = true
						if !remove {
							next = append(next, newTag)
						}
					} else {
						next = append(next, tag)
					}
				}
				if condChanged {
					changed = true
					cond.Tags = next
					if len(next) == 0 {
						continue
					}
				}
			}
			conds = append(conds, cond)
		}
		if len(conds) == 0 && len(rule.Conditions) > 0 {
			changed = true
			continue
		}
		rule.Conditions = conds
		rules = append(rules, rule)
	}
	config.Rules = rules
	if !changed {
		return config, false, nil
	}
	normalized, err := NormalizeLinkColorRulesConfig(config)
	if err != nil {
		return config, false, err
	}
	return normalized, true, nil
}

// LinkColorRulesConfig is the project-level link coloring rule set. Rules are
// evaluated top-down and the first enabled full match wins.
type LinkColorRulesConfig struct {
	SchemaVersion int                   `json:"schema_version"`
	Rules         []LinkColorRule       `json:"rules"`
	Legend        LinkColorLegendConfig `json:"legend"`
}

type LinkColorLegendConfig struct {
	OnlyMatched bool `json:"only_matched"`
}

type LinkColorRule struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Enabled     bool                 `json:"enabled"`
	Color       string               `json:"color"`
	LegendLabel string               `json:"legend_label"`
	Conditions  []LinkColorCondition `json:"conditions"`
}

// LinkColorCondition is a tagged union serialized with a "type" discriminator.
// Different fields are used by each condition type; see NormalizeLinkColorRulesConfig.
type LinkColorCondition struct {
	Type      string   `json:"type"`
	Mode      string   `json:"mode,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Values    []string `json:"values,omitempty"`
	Value     string   `json:"value,omitempty"`
	TagMode   string   `json:"tag_mode,omitempty"`
	Endpoint  string   `json:"endpoint,omitempty"`
	DeviceIDs []string `json:"device_ids,omitempty"`
}

const (
	MaxLinkColorRules           = 200
	MaxLinkColorConditions      = 8
	MaxLinkColorConditionValues = 50
)

var linkColorUsageValues = map[string]bool{
	"normal": true, "peer-link": true, "dad": true, "stack-link": true, "mgmt": true, "console": true,
}

var linkColorMediaValues = map[string]bool{
	"sm_fiber": true, "mm_fiber": true, "single_core": true, "multi_core": true, "copper_cable": true, "unknown": true,
}

var linkColorConditionTypes = map[string]bool{
	"link_tag": true, "link_usage": true, "cross_room": true, "bandwidth": true, "link_type": true, "device_tag": true, "device": true,
}

// DefaultLinkColorRulesConfig returns the empty project-level default.
func DefaultLinkColorRulesConfig() LinkColorRulesConfig {
	return LinkColorRulesConfig{
		SchemaVersion: 1,
		Rules:         []LinkColorRule{},
		Legend:        LinkColorLegendConfig{OnlyMatched: true},
	}
}

func trimAndDedupeLinkConditionValues(values []string) ([]string, error) {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		v := strings.TrimSpace(value)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	if len(out) > MaxLinkColorConditionValues {
		return nil, fmt.Errorf("单个条件的取值不能超过 %d 个", MaxLinkColorConditionValues)
	}
	return out, nil
}

func normalizeLinkConditionTags(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, value := range raw {
		if utf8.RuneCountInString(value) > 64 {
			return nil, fmt.Errorf("标签条件中的单个标签不能超过 64 个字符")
		}
		for _, r := range value {
			if unicode.IsControl(r) {
				return nil, fmt.Errorf("标签条件不能包含控制字符")
			}
		}
		tag := strings.TrimSpace(value)
		if tag == "" {
			continue
		}
		key := DeviceTagKey(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tag)
	}
	if len(out) > MaxLinkColorConditionValues {
		return nil, fmt.Errorf("单个条件的取值不能超过 %d 个", MaxLinkColorConditionValues)
	}
	return out, nil
}

func normalizeLinkColorCondition(cond LinkColorCondition) (LinkColorCondition, error) {
	cond.Type = strings.TrimSpace(cond.Type)
	if !linkColorConditionTypes[cond.Type] {
		return cond, fmt.Errorf("不支持的染色条件类型 %q", cond.Type)
	}
	switch cond.Type {
	case "link_tag":
		cond.Mode = strings.TrimSpace(cond.Mode)
		if cond.Mode == "" {
			cond.Mode = "any"
		}
		if cond.Mode != "any" && cond.Mode != "all" && cond.Mode != "none" {
			return cond, fmt.Errorf("link_tag 条件的模式只能是 any、all 或 none")
		}
		tags, err := normalizeLinkConditionTags(cond.Tags)
		if err != nil {
			return cond, err
		}
		if len(tags) == 0 {
			return cond, fmt.Errorf("链路标签条件至少需要一个标签")
		}
		cond.Tags = tags
	case "link_usage":
		vals, err := trimAndDedupeLinkConditionValues(cond.Values)
		if err != nil {
			return cond, err
		}
		if len(vals) == 0 {
			return cond, fmt.Errorf("链路用途条件至少需要一个取值")
		}
		for _, v := range vals {
			if !linkColorUsageValues[v] {
				return cond, fmt.Errorf("不支持的链路用途 %q", v)
			}
		}
		cond.Values = vals
	case "cross_room":
		cond.Value = strings.TrimSpace(cond.Value)
		if cond.Value != "yes" && cond.Value != "no" && cond.Value != "unknown" {
			return cond, fmt.Errorf("是否跨机房条件只能是 yes、no 或 unknown")
		}
	case "bandwidth":
		vals, err := trimAndDedupeLinkConditionValues(cond.Values)
		if err != nil {
			return cond, err
		}
		if len(vals) == 0 {
			return cond, fmt.Errorf("链路带宽条件至少需要一个取值")
		}
		for _, v := range vals {
			if utf8.RuneCountInString(v) > 32 {
				return cond, fmt.Errorf("链路带宽取值过长")
			}
		}
		cond.Values = vals
	case "link_type":
		vals, err := trimAndDedupeLinkConditionValues(cond.Values)
		if err != nil {
			return cond, err
		}
		if len(vals) == 0 {
			return cond, fmt.Errorf("链路类型条件至少需要一个取值")
		}
		for _, v := range vals {
			if !linkColorMediaValues[v] {
				return cond, fmt.Errorf("不支持的链路类型 %q", v)
			}
		}
		cond.Values = vals
	case "device_tag":
		cond.TagMode = strings.TrimSpace(cond.TagMode)
		if cond.TagMode == "" {
			cond.TagMode = "any"
		}
		if cond.TagMode != "any" && cond.TagMode != "all" {
			return cond, fmt.Errorf("device_tag 条件的 tag_mode 只能是 any 或 all")
		}
		cond.Endpoint = strings.TrimSpace(cond.Endpoint)
		if cond.Endpoint == "" {
			cond.Endpoint = "any"
		}
		if cond.Endpoint != "any" && cond.Endpoint != "both" {
			return cond, fmt.Errorf("device_tag 条件的 endpoint 只能是 any 或 both")
		}
		tags, err := normalizeLinkConditionTags(cond.Tags)
		if err != nil {
			return cond, err
		}
		if len(tags) == 0 {
			return cond, fmt.Errorf("设备标签条件至少需要一个标签")
		}
		cond.Tags = tags
	case "device":
		cond.Endpoint = strings.TrimSpace(cond.Endpoint)
		if cond.Endpoint == "" {
			cond.Endpoint = "any"
		}
		if cond.Endpoint != "any" && cond.Endpoint != "both" {
			return cond, fmt.Errorf("device 条件的 endpoint 只能是 any 或 both")
		}
		ids, err := trimAndDedupeLinkConditionValues(cond.DeviceIDs)
		if err != nil {
			return cond, err
		}
		if len(ids) == 0 {
			return cond, fmt.Errorf("指定设备条件至少需要选择一台设备")
		}
		cond.DeviceIDs = ids
	}
	return cond, nil
}

func isLinkColorHex(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	for _, c := range value[1:] {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func isLinkColorRuleID(value string) bool {
	if len(value) == 0 || len(value) > 64 {
		return false
	}
	for _, c := range value {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// NormalizeLinkColorRulesConfig validates and canonicalizes an incoming config.
func NormalizeLinkColorRulesConfig(cfg LinkColorRulesConfig) (LinkColorRulesConfig, error) {
	if cfg.SchemaVersion != 1 {
		return cfg, fmt.Errorf("link_color_rules.schema_version 必须为 1")
	}
	if len(cfg.Rules) > MaxLinkColorRules {
		return cfg, fmt.Errorf("染色规则不能超过 %d 条", MaxLinkColorRules)
	}
	out := LinkColorRulesConfig{SchemaVersion: 1, Rules: make([]LinkColorRule, 0, len(cfg.Rules)), Legend: cfg.Legend}
	ids := make(map[string]bool, len(cfg.Rules))
	for i := range cfg.Rules {
		rule := cfg.Rules[i]
		idx := i + 1
		rule.ID = strings.TrimSpace(rule.ID)
		if !isLinkColorRuleID(rule.ID) {
			return cfg, fmt.Errorf("染色规则 #%d 的 id 必须为 1-64 位字母、数字、下划线或连字符", idx)
		}
		if ids[rule.ID] {
			return cfg, fmt.Errorf("染色规则 #%d 的 id 重复: %s", idx, rule.ID)
		}
		ids[rule.ID] = true
		rule.Name = strings.TrimSpace(rule.Name)
		if rule.Name == "" || utf8.RuneCountInString(rule.Name) > 60 {
			return cfg, fmt.Errorf("染色规则 #%d 的名称必须为 1-60 个字符", idx)
		}
		rule.Color = strings.ToLower(strings.TrimSpace(rule.Color))
		if !isLinkColorHex(rule.Color) {
			return cfg, fmt.Errorf("染色规则「%s」的颜色必须为 #rrggbb 格式", rule.Name)
		}
		rule.LegendLabel = strings.TrimSpace(rule.LegendLabel)
		if utf8.RuneCountInString(rule.LegendLabel) > 32 {
			return cfg, fmt.Errorf("染色规则「%s」的图例名称不能超过 32 个字符", rule.Name)
		}
		for _, r := range rule.LegendLabel {
			if unicode.IsControl(r) {
				return cfg, fmt.Errorf("染色规则「%s」的图例名称不能包含控制字符", rule.Name)
			}
		}
		if len(rule.Conditions) == 0 {
			return cfg, fmt.Errorf("染色规则「%s」至少需要一个条件", rule.Name)
		}
		if len(rule.Conditions) > MaxLinkColorConditions {
			return cfg, fmt.Errorf("染色规则「%s」的条件不能超过 %d 个", rule.Name, MaxLinkColorConditions)
		}
		conds := make([]LinkColorCondition, 0, len(rule.Conditions))
		for _, cond := range rule.Conditions {
			normalized, err := normalizeLinkColorCondition(cond)
			if err != nil {
				return cfg, fmt.Errorf("染色规则「%s」：%w", rule.Name, err)
			}
			conds = append(conds, normalized)
		}
		rule.Conditions = conds
		out.Rules = append(out.Rules, rule)
	}
	return out, nil
}
