package model

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeLinkTags(t *testing.T) {
	tags, err := NormalizeLinkTags([]string{" Core ", "core", "", "WAN", "中文"})
	if err != nil || len(tags) != 3 || tags[0] != "Core" || tags[1] != "WAN" || tags[2] != "中文" {
		t.Fatalf("unexpected normalized link tags: %#v %v", tags, err)
	}
	if _, err := NormalizeLinkTags([]string{"bad\nline"}); err == nil {
		t.Fatal("expected control character rejection")
	}
	if _, err := NormalizeLinkTags([]string{strings.Repeat("字", 33)}); err == nil {
		t.Fatal("expected >32 rune rejection")
	}
	tooMany := make([]string, 0, MaxLinkTags+1)
	for i := 0; i <= MaxLinkTags; i++ {
		tooMany = append(tooMany, "tag-"+string(rune('a'+i)))
	}
	if _, err := NormalizeLinkTags(tooMany); err == nil {
		t.Fatal("expected >20 tag rejection")
	}
	if _, err := NormalizeLinkTags([]string{"__untagged__"}); err == nil {
		t.Fatal("expected reserved sentinel rejection")
	}
}

func TestNormalizeLinkTagFilterAllowsSentinelAndLargeSelections(t *testing.T) {
	got, err := NormalizeLinkTagFilter([]string{" Core ", "core", "__UNTAGGED__", " __untagged__ ", "WAN"})
	if err != nil || len(got) != 3 || got[0] != "Core" || got[1] != "__untagged__" || got[2] != "WAN" {
		t.Fatalf("unexpected normalized link tag filter: %#v %v", got, err)
	}
	many := make([]string, 0, 25)
	for i := 0; i < 25; i++ {
		many = append(many, fmt.Sprintf("filter-%02d", i))
	}
	if got, err := NormalizeLinkTagFilter(many); err != nil || len(got) != 25 {
		t.Fatalf("a filter may reference more labels than one link can carry: %d %v", len(got), err)
	}
	for _, bad := range [][]string{{"bad\nline"}, {strings.Repeat("字", 33)}} {
		if _, err := NormalizeLinkTagFilter(bad); err == nil {
			t.Fatalf("invalid link tag filter value was accepted: %#v", bad)
		}
	}
}

func TestDecodeLinkTagsJSONStrict(t *testing.T) {
	tags, err := DecodeLinkTagsJSON(`["B", "b", " A "]`)
	if err != nil || len(tags) != 2 || tags[0] != "B" || tags[1] != "A" {
		t.Fatalf("unexpected decoded tags: %#v %v", tags, err)
	}
	if tags, err := DecodeLinkTagsJSON(""); err != nil || len(tags) != 0 {
		t.Fatalf("empty legacy cell must decode to []: %#v %v", tags, err)
	}
	for _, bad := range []string{"null", `["ok", null]`, `[1]`, `{"a":1}`, `["ok"] trailing`} {
		if _, err := DecodeLinkTagsJSON(bad); err == nil {
			t.Fatalf("expected strict decode failure for %q", bad)
		}
	}
	var req struct{ Tags []string }
	if raw := json.RawMessage(`["X", "x", "Y"]`); raw != nil {
		tags, err := DecodeLinkTagsField(raw)
		if err != nil || len(tags) != 2 || tags[0] != "X" {
			t.Fatalf("DecodeLinkTagsField failed: %#v %v", tags, err)
		}
		_ = req
	}
	if _, err := DecodeLinkTagsField(json.RawMessage(`null`)); err == nil {
		t.Fatal("expected tags:null to be rejected")
	}
}

func TestApplyLinkTagOperation(t *testing.T) {
	cur := []string{"Core", "WAN"}
	appended, err := ApplyLinkTagOperation(cur, "append", []string{"wan", "New"})
	if err != nil || strings.Join(appended, ",") != "Core,WAN,New" {
		t.Fatalf("append: %v %v", appended, err)
	}
	removed, err := ApplyLinkTagOperation(cur, "remove", []string{"wan"})
	if err != nil || strings.Join(removed, ",") != "Core" {
		t.Fatalf("remove: %v %v", removed, err)
	}
	replaced, err := ApplyLinkTagOperation(cur, "replace", []string{"Only"})
	if err != nil || strings.Join(replaced, ",") != "Only" {
		t.Fatalf("replace: %v %v", replaced, err)
	}
	cleared, err := ApplyLinkTagOperation(cur, "replace", nil)
	if err != nil || len(cleared) != 0 {
		t.Fatalf("clear replace: %v %v", cleared, err)
	}
	if _, err := ApplyLinkTagOperation(cur, "unknown", []string{"x"}); err == nil {
		t.Fatal("expected invalid op error")
	}
	if _, err := ApplyLinkTagOperation(cur, "append", []string{strings.Repeat("x", 33)}); err == nil {
		t.Fatal("expected oversize append validation")
	}
}

func linkColorTags(n int) []string {
	tags := make([]string, 0, n)
	for i := 0; i < n; i++ {
		tags = append(tags, fmt.Sprintf("tag-%02d", i))
	}
	return tags
}

func validLinkColorRulesConfig() LinkColorRulesConfig {
	return LinkColorRulesConfig{
		SchemaVersion: 1,
		Legend:        LinkColorLegendConfig{OnlyMatched: true},
		Rules: []LinkColorRule{
			{
				ID: "core", Name: " 核心链路 ", Enabled: true, Color: "#16A34A", LegendLabel: " CORE ",
				Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "any", Tags: []string{"核心", "核心"}}},
			},
			{
				ID: "all-tags", Name: "全标签命中", Enabled: false, Color: "#2563eb", LegendLabel: "ALL",
				Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "all", Tags: []string{"A", "a", "B"}}},
			},
		},
	}
}

func TestNormalizeLinkColorRulesConfigValid(t *testing.T) {
	cfg, err := NormalizeLinkColorRulesConfig(validLinkColorRulesConfig())
	if err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if cfg.Rules[0].Color != "#16a34a" || cfg.Rules[0].Name != "核心链路" || cfg.Rules[0].LegendLabel != "CORE" {
		t.Fatalf("normalization missing: %+v", cfg.Rules[0])
	}
	if len(cfg.Rules[0].Conditions) != 1 || cfg.Rules[0].Conditions[0].Mode != "any" {
		t.Fatalf("tag condition not normalized: %+v", cfg.Rules[0].Conditions)
	}
	if got := cfg.Rules[0].Conditions[0].Tags; len(got) != 1 || got[0] != "核心" {
		t.Fatalf("tags not deduped: %#v", got)
	}
	if got := cfg.Rules[1].Conditions[0]; got.Mode != "all" || strings.Join(got.Tags, ",") != "A,B" {
		t.Fatalf("all-mode condition not normalized: %+v", got)
	}
	if cfg.Rules[1].Enabled {
		t.Fatalf("enabled=false must be preserved: %+v", cfg.Rules[1])
	}

	// An omitted mode defaults to "any" (OR).
	implicit := validLinkColorRulesConfig()
	implicit.Rules[0].Conditions[0].Mode = ""
	normalized, err := NormalizeLinkColorRulesConfig(implicit)
	if err != nil || normalized.Rules[0].Conditions[0].Mode != "any" {
		t.Fatalf("empty mode should default to any: %+v err=%v", normalized.Rules[0].Conditions, err)
	}

	// Legacy unknown condition fields are ignored by encoding/json, so a stored
	// link_tag rule that still carries removed fields decodes as tag-only.
	var decoded LinkColorRulesConfig
	if err := json.Unmarshal([]byte(`{"schema_version":1,"legend":{"only_matched":true},"rules":[{"id":"r","name":"R","enabled":true,"color":"#112233","legend_label":"","conditions":[{"type":"link_tag","mode":"all","tags":["A"],"values":["legacy"],"endpoint":"both","tag_mode":"any"}]}]}`), &decoded); err != nil {
		t.Fatalf("decode legacy-shaped link_tag rule: %v", err)
	}
	clean, err := NormalizeLinkColorRulesConfig(decoded)
	if err != nil || len(clean.Rules) != 1 || clean.Rules[0].Conditions[0].Mode != "all" || strings.Join(clean.Rules[0].Conditions[0].Tags, ",") != "A" {
		t.Fatalf("legacy extra fields changed the tag condition: %+v err=%v", clean, err)
	}

	def := DefaultLinkColorRulesConfig()
	if !def.Legend.OnlyMatched || def.Rules == nil || len(def.Rules) != 0 || def.SchemaVersion != 1 {
		t.Fatalf("bad default config: %+v", def)
	}
	if _, err := NormalizeLinkColorRulesConfig(def); err != nil {
		t.Fatalf("default config must validate: %v", err)
	}
}

func TestNormalizeLinkColorRulesConfigRejectsInvalid(t *testing.T) {
	cases := map[string]func(*LinkColorRulesConfig){
		"schema":       func(c *LinkColorRulesConfig) { c.SchemaVersion = 2 },
		"duplicate id": func(c *LinkColorRulesConfig) { c.Rules[1].ID = c.Rules[0].ID },
		"empty name":   func(c *LinkColorRulesConfig) { c.Rules[0].Name = "   " },
		"long name":    func(c *LinkColorRulesConfig) { c.Rules[0].Name = strings.Repeat("名", 61) },
		"bad color":    func(c *LinkColorRulesConfig) { c.Rules[0].Color = "green" },
		"no condition": func(c *LinkColorRulesConfig) { c.Rules[0].Conditions = nil },
		"multiple conditions": func(c *LinkColorRulesConfig) {
			c.Rules[0].Conditions = append(c.Rules[0].Conditions, LinkColorCondition{Type: "link_tag", Mode: "any", Tags: []string{"x"}})
		},
		"removed usage type":  func(c *LinkColorRulesConfig) { c.Rules[0].Conditions[0].Type = "link_usage" },
		"removed devtag type": func(c *LinkColorRulesConfig) { c.Rules[0].Conditions[0].Type = "device_tag" },
		"unknown type":        func(c *LinkColorRulesConfig) { c.Rules[0].Conditions[0].Type = "region" },
		"mode none":           func(c *LinkColorRulesConfig) { c.Rules[1].Conditions[0].Mode = "none" },
		"bad mode":            func(c *LinkColorRulesConfig) { c.Rules[1].Conditions[0].Mode = "some" },
		"empty tags":          func(c *LinkColorRulesConfig) { c.Rules[0].Conditions[0].Tags = []string{" ", ""} },
		"reserved sentinel":   func(c *LinkColorRulesConfig) { c.Rules[0].Conditions[0].Tags = []string{"__UNTAGGED__"} },
		"control tag":         func(c *LinkColorRulesConfig) { c.Rules[0].Conditions[0].Tags = []string{"bad\nline"} },
		"long tag":            func(c *LinkColorRulesConfig) { c.Rules[0].Conditions[0].Tags = []string{strings.Repeat("字", 65)} },
		"too many tags": func(c *LinkColorRulesConfig) {
			c.Rules[0].Conditions[0].Tags = linkColorTags(MaxLinkColorConditionTags + 1)
		},
		"long legend":    func(c *LinkColorRulesConfig) { c.Rules[0].LegendLabel = strings.Repeat("图", 33) },
		"control legend": func(c *LinkColorRulesConfig) { c.Rules[0].LegendLabel = "bad\tlabel" },
		"too many rules": func(c *LinkColorRulesConfig) { c.Rules = make([]LinkColorRule, MaxLinkColorRules+1) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := validLinkColorRulesConfig()
			mutate(&cfg)
			if _, err := NormalizeLinkColorRulesConfig(cfg); err == nil {
				t.Fatalf("expected validation error for %s", name)
			}
		})
	}
}

func TestSanitizeLegacyLinkColorRulesConfig(t *testing.T) {
	legacy := LinkColorRulesConfig{
		SchemaVersion: 9,
		Legend:        LinkColorLegendConfig{OnlyMatched: false},
		Rules: []LinkColorRule{
			{ID: "legacy-usage", Name: "用途规则", Enabled: true, Color: "#111111", LegendLabel: "USAGE", Conditions: []LinkColorCondition{{Type: "link_usage"}}},
			{ID: " legacy-tag ", Name: " 保留标签 ", Enabled: true, Color: "#AABBCC", LegendLabel: " 标签 ", Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "all", Tags: []string{" Core ", "other", "core"}}}},
			{ID: "legacy-multi", Name: "多条件", Enabled: true, Color: "#222222", LegendLabel: "MULTI", Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "any", Tags: []string{"x"}}, {Type: "link_tag", Mode: "any", Tags: []string{"y"}}}},
			{ID: "legacy-none", Name: "模式none", Enabled: true, Color: "#333333", LegendLabel: "NONE", Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "none", Tags: []string{"x"}}}},
			{ID: "legacy-tag", Name: "重复ID", Enabled: true, Color: "#444444", LegendLabel: "DUP", Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "any", Tags: []string{"z"}}}},
			{ID: "legacy-devtag", Name: "设备标签", Enabled: true, Color: "#555555", LegendLabel: "DEVTAG", Conditions: []LinkColorCondition{{Type: "device_tag", Mode: "any", Tags: []string{"MGMT"}}}},
			{ID: "legacy-badcolor", Name: "坏颜色", Enabled: true, Color: "green", LegendLabel: "BAD", Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "any", Tags: []string{"x"}}}},
			{ID: "legacy-longlegend", Name: "长图例", Enabled: true, Color: "#666666", LegendLabel: strings.Repeat("图", 33), Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "any", Tags: []string{"x"}}}},
			{ID: "legacy-default-mode", Name: "缺省模式", Enabled: true, Color: "#666666", LegendLabel: "DEF", Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "", Tags: []string{"  A ", "a"}}}},
			{ID: "legacy-sentinel", Name: "保留标识", Enabled: true, Color: "#777777", LegendLabel: "SENT", Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "any", Tags: []string{"__untagged__"}}}},
			{ID: "legacy-empty-tags", Name: "空标签", Enabled: true, Color: "#888888", LegendLabel: "EMPTY", Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "any", Tags: []string{"  "}}}},
			{ID: "legacy-valid-second", Name: "第二条有效", Enabled: false, Color: "#00FF00", LegendLabel: "SECOND", Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "any", Tags: []string{"WAN"}}}},
			{ID: "bad id!", Name: "坏ID", Enabled: true, Color: "#999999", LegendLabel: "BADID", Conditions: []LinkColorCondition{{Type: "link_tag", Mode: "any", Tags: []string{"x"}}}},
		},
	}
	got := SanitizeLegacyLinkColorRulesConfig(legacy)
	if got.SchemaVersion != 1 || got.Legend.OnlyMatched {
		t.Fatalf("sanitized header mismatch: %+v", got)
	}
	wantIDs := []string{"legacy-tag", "legacy-default-mode", "legacy-valid-second"}
	if len(got.Rules) != len(wantIDs) {
		t.Fatalf("sanitized rules = %+v, want ids %v", got.Rules, wantIDs)
	}
	for i, id := range wantIDs {
		if got.Rules[i].ID != id {
			t.Fatalf("rule[%d] id = %q, want %q (order must be preserved)", i, got.Rules[i].ID, id)
		}
	}
	first := got.Rules[0]
	if first.Name != "保留标签" || first.Color != "#aabbcc" || first.LegendLabel != "标签" || first.Conditions[0].Mode != "all" || strings.Join(first.Conditions[0].Tags, ",") != "Core,other" {
		t.Fatalf("valid rule not canonicalized: %+v", first)
	}
	second := got.Rules[1]
	if second.Conditions[0].Mode != "any" || strings.Join(second.Conditions[0].Tags, ",") != "A" {
		t.Fatalf("default mode/tags not canonicalized: %+v", second.Conditions[0])
	}
	if got.Rules[2].Enabled || strings.Join(got.Rules[2].Conditions[0].Tags, ",") != "WAN" {
		t.Fatalf("disabled valid rule not preserved: %+v", got.Rules[2])
	}

	// The sanitized output always passes strict normalization and is idempotent.
	normalized, err := NormalizeLinkColorRulesConfig(got)
	if err != nil {
		t.Fatalf("sanitized config must normalize: %v", err)
	}
	if !reflect.DeepEqual(normalized, got) {
		t.Fatalf("sanitized config differs from normalized: %+v vs %+v", got, normalized)
	}
	if again := SanitizeLegacyLinkColorRulesConfig(got); !reflect.DeepEqual(again, got) {
		t.Fatalf("sanitize must be idempotent: %+v vs %+v", again, got)
	}

	// An all-invalid legacy config degrades to a valid empty rule set, never an error.
	empty := SanitizeLegacyLinkColorRulesConfig(LinkColorRulesConfig{
		SchemaVersion: 0,
		Rules:         []LinkColorRule{{ID: "x", Name: "x", Conditions: []LinkColorCondition{{Type: "device_tag", Tags: []string{"t"}}}}},
	})
	if empty.SchemaVersion != 1 || len(empty.Rules) != 0 {
		t.Fatalf("all-invalid legacy config must sanitize to empty: %+v", empty)
	}
	if _, err := NormalizeLinkColorRulesConfig(empty); err != nil {
		t.Fatalf("empty sanitized config must normalize: %v", err)
	}
}
