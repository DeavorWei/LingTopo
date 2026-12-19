package model

import (
	"encoding/json"
	"fmt"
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

func validLinkColorRulesConfig() LinkColorRulesConfig {
	return LinkColorRulesConfig{
		SchemaVersion: 1,
		Legend:        LinkColorLegendConfig{OnlyMatched: true},
		Rules: []LinkColorRule{
			{
				ID: "mgmt", Name: " 管理网链路 ", Enabled: true, Color: "#16A34A", LegendLabel: " MGMT ",
				Conditions: []LinkColorCondition{{Type: "link_usage", Values: []string{"mgmt", "mgmt"}}},
			},
			{
				ID: "bidi", Name: "单模单芯", Enabled: true, Color: "#2563eb", LegendLabel: "SM1",
				Conditions: []LinkColorCondition{
					{Type: "link_tag", Mode: "any", Tags: []string{"核心", "核心"}},
					{Type: "cross_room", Value: "yes"},
					{Type: "bandwidth", Values: []string{"10G"}},
					{Type: "link_type", Values: []string{"sm_fiber", "single_core"}},
					{Type: "device_tag", Tags: []string{"MGMT-A"}, TagMode: "any", Endpoint: "both"},
					{Type: "device", DeviceIDs: []string{"d1", "d2"}, Endpoint: "any"},
				},
			},
		},
	}
}

func TestNormalizeLinkColorRulesConfigValid(t *testing.T) {
	cfg, err := NormalizeLinkColorRulesConfig(validLinkColorRulesConfig())
	if err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if cfg.Rules[0].Color != "#16a34a" || cfg.Rules[0].Name != "管理网链路" || cfg.Rules[0].LegendLabel != "MGMT" {
		t.Fatalf("normalization missing: %+v", cfg.Rules[0])
	}
	if len(cfg.Rules[1].Conditions) != 6 {
		t.Fatalf("expected 6 conditions: %+v", cfg.Rules[1].Conditions)
	}
	if len(cfg.Rules[1].Conditions[0].Tags) != 1 || cfg.Rules[1].Conditions[0].Mode != "any" {
		t.Fatalf("tag condition not normalized: %+v", cfg.Rules[1].Conditions[0])
	}
	if cfg.Rules[1].Conditions[4].Endpoint != "both" || cfg.Rules[1].Conditions[4].TagMode != "any" {
		t.Fatalf("device_tag defaults not normalized: %+v", cfg.Rules[1].Conditions[4])
	}
	if cfg.Rules[1].Conditions[5].Endpoint != "any" {
		t.Fatalf("device condition not normalized: %+v", cfg.Rules[1].Conditions[5])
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
		"bad color":    func(c *LinkColorRulesConfig) { c.Rules[0].Color = "green" },
		"no condition": func(c *LinkColorRulesConfig) { c.Rules[0].Conditions = nil },
		"unknown type": func(c *LinkColorRulesConfig) { c.Rules[0].Conditions[0].Type = "region" },
		"bad usage":    func(c *LinkColorRulesConfig) { c.Rules[0].Conditions[0].Values = []string{"bogus"} },
		"empty values": func(c *LinkColorRulesConfig) { c.Rules[0].Conditions[0].Values = nil },
		"empty tags":   func(c *LinkColorRulesConfig) { c.Rules[1].Conditions[0].Tags = nil },
		"bad tag mode": func(c *LinkColorRulesConfig) { c.Rules[1].Conditions[0].Mode = "some" },
		"bad cross":    func(c *LinkColorRulesConfig) { c.Rules[1].Conditions[1].Value = "maybe" },
		"bad media":    func(c *LinkColorRulesConfig) { c.Rules[1].Conditions[3].Values = []string{"wifi"} },
		"bad endpoint": func(c *LinkColorRulesConfig) { c.Rules[1].Conditions[4].Endpoint = "either" },
		"bad devmode":  func(c *LinkColorRulesConfig) { c.Rules[1].Conditions[4].TagMode = "none" },
		"too many values": func(c *LinkColorRulesConfig) {
			vals := make([]string, 0, 51)
			for i := 0; i < 51; i++ {
				vals = append(vals, fmt.Sprintf("%dG", i+1))
			}
			c.Rules[1].Conditions[2].Values = vals
		},
		"empty devs":  func(c *LinkColorRulesConfig) { c.Rules[1].Conditions[5].DeviceIDs = nil },
		"long legend": func(c *LinkColorRulesConfig) { c.Rules[0].LegendLabel = strings.Repeat("图", 33) },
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
