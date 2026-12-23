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

// LinkColorCondition is the only condition link coloring supports: a single
// link_tag condition per rule, combining tags with OR (any) or AND (all).
// Legacy condition types (link_usage, device_tag, ...) are no longer valid;
// encoding/json ignores their extra fields when decoding stored configs.
type LinkColorCondition struct {
	Type string   `json:"type"`
	Mode string   `json:"mode,omitempty"`
	Tags []string `json:"tags,omitempty"`
}

const (
	MaxLinkColorRules          = 200
	MaxLinkColorConditionTags  = 50
	MaxLinkColorConditionRunes = 64
)

const linkColorTagConditionType = "link_tag"

// DefaultLinkColorRulesConfig returns the empty project-level default.
func DefaultLinkColorRulesConfig() LinkColorRulesConfig {
	return LinkColorRulesConfig{
		SchemaVersion: 1,
		Rules:         []LinkColorRule{},
		Legend:        LinkColorLegendConfig{OnlyMatched: true},
	}
}

func linkColorTextHasControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// normalizeLinkConditionTags trims, case-insensitively dedupes and validates the
// link tags of a coloring condition. The shared untagged sentinel is reserved for
// canvas filters and is never a valid coloring tag.
func normalizeLinkConditionTags(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, value := range raw {
		if !utf8.ValidString(value) {
			return nil, fmt.Errorf("标签条件不是有效 UTF-8 文本")
		}
		if linkColorTextHasControl(value) {
			return nil, fmt.Errorf("标签条件不能包含控制字符")
		}
		tag := strings.TrimFunc(value, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > MaxLinkColorConditionRunes {
			return nil, fmt.Errorf("标签条件中的单个标签不能超过 %d 个字符", MaxLinkColorConditionRunes)
		}
		key := DeviceTagKey(tag)
		if key == "__untagged__" {
			return nil, fmt.Errorf("__untagged__ 是未打标签筛选的保留标识，不能用于链路染色规则")
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tag)
	}
	if len(out) > MaxLinkColorConditionTags {
		return nil, fmt.Errorf("标签条件的标签不能超过 %d 个", MaxLinkColorConditionTags)
	}
	return out, nil
}

func normalizeLinkColorCondition(cond LinkColorCondition) (LinkColorCondition, error) {
	cond.Type = strings.TrimSpace(cond.Type)
	if cond.Type != linkColorTagConditionType {
		return cond, fmt.Errorf("不支持的染色条件类型 %q（链路染色仅支持 link_tag 链路标签条件）", cond.Type)
	}
	cond.Mode = strings.TrimSpace(cond.Mode)
	if cond.Mode == "" {
		cond.Mode = "any"
	}
	if cond.Mode != "any" && cond.Mode != "all" {
		return cond, fmt.Errorf("link_tag 条件的模式只能是 any 或 all")
	}
	tags, err := normalizeLinkConditionTags(cond.Tags)
	if err != nil {
		return cond, err
	}
	if len(tags) == 0 {
		return cond, fmt.Errorf("链路标签条件至少需要一个标签")
	}
	cond.Tags = tags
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

// NormalizeLinkColorRulesConfig strictly validates and canonicalizes an incoming
// config: every rule must carry exactly one link_tag condition and no legacy
// condition type is accepted. It is used on save and on sanitized reads.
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
		if !utf8.ValidString(rule.Name) || linkColorTextHasControl(rule.Name) {
			return cfg, fmt.Errorf("染色规则 #%d 的名称必须为有效 UTF-8 文本且不能包含控制字符", idx)
		}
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
		if linkColorTextHasControl(rule.LegendLabel) {
			return cfg, fmt.Errorf("染色规则「%s」的图例名称不能包含控制字符", rule.Name)
		}
		if len(rule.Conditions) == 0 {
			return cfg, fmt.Errorf("染色规则「%s」至少需要一个链路标签条件", rule.Name)
		}
		if len(rule.Conditions) != 1 {
			return cfg, fmt.Errorf("染色规则「%s」只能包含一个链路标签条件", rule.Name)
		}
		normalized, err := normalizeLinkColorCondition(rule.Conditions[0])
		if err != nil {
			return cfg, fmt.Errorf("染色规则「%s」：%w", rule.Name, err)
		}
		rule.Conditions = []LinkColorCondition{normalized}
		out.Rules = append(out.Rules, rule)
	}
	return out, nil
}

// SanitizeLegacyLinkColorRulesConfig keeps only rules that are valid under the
// tag-only schema and never returns an error. A rule is dropped when it used a
// removed condition type (link_usage, device_tag, ...), carried zero or multiple
// conditions, used mode "none", referenced reserved/invalid tags, had an invalid
// id/name/color/legend, or repeated an already-kept id. Valid rules keep their
// original order and canonicalized fields; the config legend is preserved and the
// output always passes NormalizeLinkColorRulesConfig.
func SanitizeLegacyLinkColorRulesConfig(cfg LinkColorRulesConfig) LinkColorRulesConfig {
	out := LinkColorRulesConfig{SchemaVersion: 1, Rules: make([]LinkColorRule, 0, len(cfg.Rules)), Legend: cfg.Legend}
	ids := make(map[string]bool, len(cfg.Rules))
	for _, rule := range cfg.Rules {
		if len(out.Rules) >= MaxLinkColorRules {
			break
		}
		rule.ID = strings.TrimSpace(rule.ID)
		if !isLinkColorRuleID(rule.ID) || ids[rule.ID] {
			continue
		}
		if !utf8.ValidString(rule.Name) || linkColorTextHasControl(rule.Name) {
			continue
		}
		rule.Name = strings.TrimSpace(rule.Name)
		if rule.Name == "" || utf8.RuneCountInString(rule.Name) > 60 {
			continue
		}
		rule.Color = strings.ToLower(strings.TrimSpace(rule.Color))
		if !isLinkColorHex(rule.Color) {
			continue
		}
		rule.LegendLabel = strings.TrimSpace(rule.LegendLabel)
		if utf8.RuneCountInString(rule.LegendLabel) > 32 || linkColorTextHasControl(rule.LegendLabel) {
			continue
		}
		if len(rule.Conditions) != 1 {
			continue
		}
		cond, err := normalizeLinkColorCondition(rule.Conditions[0])
		if err != nil {
			continue
		}
		ids[rule.ID] = true
		rule.Conditions = []LinkColorCondition{cond}
		out.Rules = append(out.Rules, rule)
	}
	return out
}
