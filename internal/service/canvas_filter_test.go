package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestCanvasFilterVisibilitySemantics(t *testing.T) {
	devices := map[string]canvasFilterDevice{
		"lan":      {ID: "lan", Tags: []string{"LAN"}},
		"both":     {ID: "both", Tags: []string{"LAN", "CORE"}},
		"wan":      {ID: "wan", Tags: []string{"WAN"}},
		"untagged": {ID: "untagged"},
		"unicode":  {ID: "unicode", Tags: []string{"İΟΣ"}},
	}
	for _, tc := range []struct {
		name, filter, device string
		onCanvas, want       bool
	}{
		{"any matches case", `{"enabled":true,"tags":["lan"]}`, "lan", true, true},
		{"any rejects other", `{"enabled":true,"tags":["LAN"]}`, "wan", true, false},
		{"all matches both", `{"enabled":true,"tagMode":"all","tags":["LAN","CORE"]}`, "both", true, true},
		{"all needs every tag", `{"enabled":true,"tagMode":"all","tags":["LAN","CORE"]}`, "lan", true, false},
		{"exclude rejects tagged", `{"enabled":true,"tagMode":"exclude","tags":["LAN"]}`, "both", true, false},
		{"exclude allows other", `{"enabled":true,"tagMode":"exclude","tags":["LAN"]}`, "wan", true, true},
		{"exclude allows untagged", `{"enabled":true,"tagMode":"exclude","tags":["LAN"]}`, "untagged", true, true},
		{"any rejects untagged", `{"enabled":true,"tags":["LAN"]}`, "untagged", true, false},
		{"all rejects untagged", `{"enabled":true,"tagMode":"all","tags":["LAN"]}`, "untagged", true, false},
		{"untagged union", `{"enabled":true,"tags":["LAN"],"includeUntagged":true}`, "untagged", true, true},
		{"any only untagged", `{"enabled":true,"tags":[],"includeUntagged":true}`, "lan", true, false},
		{"all only untagged", `{"enabled":true,"tagMode":"all","tags":[],"includeUntagged":true}`, "lan", true, false},
		{"exclude only untagged", `{"enabled":true,"tagMode":"exclude","tags":[],"includeUntagged":true}`, "lan", true, false},
		{"only untagged passes", `{"enabled":true,"tagMode":"exclude","tags":[],"includeUntagged":true}`, "untagged", true, true},
		{"empty all is unrestricted", `{"enabled":true,"tagMode":"all","tags":[]}`, "lan", true, true},
		{"hidden beats visible", `{"enabled":true,"pinnedHiddenIds":["lan"],"pinnedVisibleIds":["lan"]}`, "lan", true, false},
		{"hidden beats disabled", `{"enabled":false,"pinnedHiddenIds":["lan"]}`, "lan", true, false},
		{"disabled bypasses rules", `{"enabled":false,"tags":["WAN"],"regions":["other"]}`, "lan", true, true},
		{"visible beats rules", `{"enabled":true,"tags":["WAN"],"pinnedVisibleIds":["lan"]}`, "lan", true, true},
		{"visible cannot enter pool", `{"enabled":true,"pinnedVisibleIds":["lan"]}`, "lan", false, false},
		{"disabled cannot enter pool", `{"enabled":false}`, "lan", false, false},
		{"unicode case mapping", `{"enabled":true,"tags":["i̇ος"]}`, "unicode", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filter, err := decodeCanvasFilterPrefs(json.RawMessage(`{"filter":` + tc.filter + `}`))
			if err != nil {
				t.Fatal(err)
			}
			if got := filter.visible(devices[tc.device], tc.onCanvas); got != tc.want {
				t.Fatalf("visible=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestCanvasFilterDimensionsAndKeyword(t *testing.T) {
	filter, err := decodeCanvasFilterPrefs(json.RawMessage(`{"filter":{"enabled":true,"tags":["LAN"],"regions":["east"],"rooms":["r1"],"tiers":["core"],"categories":["switch"],"formFactors":["fixed"],"statuses":["new"],"roles":["gateway"],"keyword":"  NODE  "}}`))
	if err != nil {
		t.Fatal(err)
	}
	base := canvasFilterDevice{ID: "a", Tags: []string{"LAN"}, Region: "east", Room: "r1", Tier: "core", Category: "switch", FormFactor: "fixed", Status: "new", Role: "gateway", Hostname: "node-a"}
	if !filter.visible(base, true) {
		t.Fatal("matching AND dimensions were hidden")
	}
	for _, dimension := range []string{"region", "room", "tier", "category", "formFactor", "status", "role", "keyword"} {
		t.Run(dimension, func(t *testing.T) {
			dev := base
			switch dimension {
			case "region":
				dev.Region = "EAST"
			case "room":
				dev.Room = "r2"
			case "tier":
				dev.Tier = "access"
			case "category":
				dev.Category = "router"
			case "formFactor":
				dev.FormFactor = "chassis"
			case "status":
				dev.Status = "retired"
			case "role":
				dev.Role = "edge"
			case "keyword":
				dev.Hostname = "other"
			}
			if filter.visible(dev, true) {
				t.Fatal("mismatching AND dimension remained visible")
			}
		})
	}
	for _, field := range []string{"hostname", "mgmt_ip", "model", "cabinet"} {
		t.Run("keyword "+field, func(t *testing.T) {
			dev := base
			dev.Hostname = "other"
			switch field {
			case "hostname":
				dev.Hostname = "NODE-a"
			case "mgmt_ip":
				dev.MgmtIP = "NODE-address"
			case "model":
				dev.Model = "NODE-model"
			case "cabinet":
				dev.Cabinet = "NODE-rack"
			}
			if !filter.visible(dev, true) {
				t.Fatal("keyword must match any searchable field")
			}
		})
	}
}

func TestCanvasFilterTagsNormalizeWithoutDeviceCountLimit(t *testing.T) {
	tags := []string{" LAN ", "lan"}
	for i := 0; i < 25; i++ {
		tags = append(tags, fmt.Sprintf(" subnet-%02d ", i))
	}
	raw, err := json.Marshal(map[string]any{"filter": map[string]any{"enabled": true, "tags": tags}})
	if err != nil {
		t.Fatal(err)
	}
	filter, err := decodeCanvasFilterPrefs(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(filter.Tags) != 26 || filter.Tags[0] != "LAN" || filter.Tags[25] != "subnet-24" {
		t.Fatalf("filter tags were limited or not normalized: %+v", filter.Tags)
	}
	if !filter.visible(canvasFilterDevice{Tags: []string{"subnet-24"}}, true) {
		t.Fatal("a tag beyond the device twenty-label limit was not matched")
	}
	for _, tag := range []string{"bad\nlabel", strings.Repeat("x", 33)} {
		raw, err := json.Marshal(map[string]any{"filter": map[string]any{"tags": []string{tag}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decodeCanvasFilterPrefs(raw); err == nil {
			t.Fatalf("invalid per-label value %q was accepted", tag)
		}
	}
}

func TestCanvasFilterUntaggedSentinelMatchesSharedEngine(t *testing.T) {
	devices := []canvasFilterDevice{
		{ID: "lan", Tags: []string{"LAN"}},
		{ID: "both", Tags: []string{"LAN", "CORE"}},
		{ID: "wan", Tags: []string{"WAN"}},
		{ID: "untagged"},
	}
	for _, mode := range []string{"any", "all", "exclude"} {
		for _, includeUntagged := range []bool{false, true} {
			for _, withTag := range []bool{false, true} {
				name := fmt.Sprintf("%s/include=%v/withTag=%v", mode, includeUntagged, withTag)
				t.Run(name, func(t *testing.T) {
					tags := []string{" __UNTAGGED__ "}
					want := "untagged"
					if withTag {
						tags = append(tags, "lan")
						want = "lan,both,untagged"
						if mode == "exclude" {
							want = "wan,untagged"
						}
					}
					raw, err := json.Marshal(map[string]any{"filter": map[string]any{
						"enabled": true, "tagMode": mode, "tags": tags, "includeUntagged": includeUntagged,
					}})
					if err != nil {
						t.Fatal(err)
					}
					filter, err := decodeCanvasFilterPrefs(raw)
					if err != nil {
						t.Fatal(err)
					}
					var visible []string
					for _, dev := range devices {
						if filter.visible(dev, true) {
							visible = append(visible, dev.ID)
						}
					}
					if strings.Join(visible, ",") != want {
						t.Fatalf("visible=%v, want %s", visible, want)
					}
					if withTag && filter.summary() != map[string]string{"any": "标签: lan；包含未打标签", "all": "标签(全部): lan；包含未打标签", "exclude": "排除标签: lan；包含未打标签"}[mode] {
						t.Fatalf("summary confused untagged inclusion with tag exclusions: %s", filter.summary())
					}
					if !filter.IncludeUntagged || strings.Contains(filter.summary(), "__untagged__") || !strings.Contains(filter.summary(), "未打标签") {
						t.Fatalf("sentinel must become an untagged condition: %+v, summary=%s", filter, filter.summary())
					}
				})
			}
		}
	}
}

func TestCanvasFilterStringNormalizationMatchesSharedEngine(t *testing.T) {
	filter, err := decodeCanvasFilterPrefs(json.RawMessage(
		`{"filter":{"enabled":true,"tags":["\ufeffLAN\ufeff"],"regions":["\ufeffeast ","east",""],"rooms":[" r1 "],"tiers":[" core "],"categories":[" switch "],"formFactors":[" fixed ","fixed"],"statuses":[" new "],"roles":[" gateway "],"keyword":"\ufeff NODE \ufeff","pinnedVisibleIds":[" other ","other"],"pinnedHiddenIds":[" hidden ","hidden"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	dev := canvasFilterDevice{ID: "node", Tags: []string{"LAN"}, Region: "east", Room: "r1", Tier: "core", Category: "switch", FormFactor: "fixed", Status: "new", Role: "gateway", Hostname: "node-a"}
	if !filter.visible(dev, true) || filter.Keyword != "NODE" || len(filter.Regions) != 1 || len(filter.FormFactors) != 1 || len(filter.PinnedVisibleIDs) != 1 || len(filter.PinnedHiddenIDs) != 1 {
		t.Fatalf("valid filter strings were not normalized like the frontend: %+v", filter)
	}
	if !strings.Contains(filter.summary(), "手动显示: 1") || !strings.Contains(filter.summary(), "手动隐藏: 1") {
		t.Fatalf("summary counted duplicate pins: %s", filter.summary())
	}
	filter, err = decodeCanvasFilterPrefs(json.RawMessage(`{"filter":{"enabled":true,"keyword":"\u0085NODE\u0085"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if filter.Keyword != "\u0085NODE\u0085" || filter.visible(dev, true) {
		t.Fatalf("NEL must not be trimmed by ECMAScript keyword matching: %q", filter.Keyword)
	}
}

func TestCanvasFilterPrefsStrictValidation(t *testing.T) {
	for _, raw := range []string{"", "{}", `{"showGrid":true,"unknownLegacySetting":{"enabled":null}}`} {
		filter, err := decodeCanvasFilterPrefs(json.RawMessage(raw))
		if err != nil || filter != nil {
			t.Fatalf("legacy prefs %q: filter=%+v, err=%v", raw, filter, err)
		}
	}
	filter, err := decodeCanvasFilterPrefs(json.RawMessage(`{"filter":{}}`))
	if err != nil || filter == nil || filter.Enabled || filter.TagMode != "any" {
		t.Fatalf("partial filter defaults: %+v, %v", filter, err)
	}
	bad := []string{
		"null", "[]", "{", `{"Filter":{}}`, `{"filter":{},"filter":{}}`,
		`{"filter":null}`, `{"filter":[]}`, `{"filter":true}`,
		`{"filter":{"Enabled":true}}`, `{"filter":{"unknown":true}}`,
		`{"filter":{"enabled":true,"enabled":false}}`,
		`{"filter":{"enabled":"true"}}`, `{"filter":{"enabled":null}}`,
		`{"filter":{"includeUntagged":1}}`, `{"filter":{"includeUntagged":null}}`,
		`{"filter":{"tagMode":"ALL"}}`, `{"filter":{"tagMode":null}}`,
		`{"filter":{"linkTagMode":"ALL"}}`, `{"filter":{"linkTagMode":null}}`,
		`{"filter":{"linkTags":[" "]}}`,
		`{"filter":{"keyword":[]}}`, `{"filter":{"keyword":null}}`,
		`{"filter":{"formFactors":["rack"]}}`, `{"filter":{"statuses":["active"]}}`,
		`{"filter":{"tags":[" "]}}`, `{"filter":{"pinnedVisibleIds":[""]}}`,
	}
	for _, field := range []string{"tags", "linkTags", "regions", "rooms", "tiers", "categories", "formFactors", "statuses", "roles", "pinnedVisibleIds", "pinnedHiddenIds"} {
		for _, value := range []string{"null", "{}", `"LAN"`, `["LAN",null]`, `["LAN",1]`} {
			bad = append(bad, fmt.Sprintf(`{"filter":{"%s":%s}}`, field, value))
		}
	}
	for _, raw := range bad {
		t.Run(raw, func(t *testing.T) {
			if _, err := decodeCanvasFilterPrefs(json.RawMessage(raw)); err == nil {
				t.Fatal("malformed filter was silently accepted")
			}
		})
	}
}

func TestCanvasFilterLinkTagPrefsDecodeAndSummary(t *testing.T) {
	filter, err := decodeCanvasFilterPrefs(json.RawMessage(
		`{"filter":{"enabled":true,"linkTags":[" 核心 ","core","核心","__UNTAGGED__"],"linkTagMode":"exclude"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if filter.LinkTagMode != "exclude" || strings.Join(filter.LinkTags, ",") != "核心,core,__untagged__" {
		t.Fatalf("link tag filter was not decoded and normalized: %+v", filter)
	}
	if summary := filter.summary(); !strings.Contains(summary, "排除链路标签: 核心、core、未打标签") {
		t.Fatalf("link tag filter summary=%q", summary)
	}
	// Link tag filters never hide devices; the device summary keeps its existing semantics.
	if !filter.visible(canvasFilterDevice{ID: "lan", Tags: []string{"LAN"}}, true) {
		t.Fatal("a link tag filter must not hide devices")
	}
	filter, err = decodeCanvasFilterPrefs(json.RawMessage(`{"filter":{"enabled":true}}`))
	if err != nil || filter.LinkTagMode != "any" || len(filter.LinkTags) != 0 {
		t.Fatalf("missing link tag fields must keep defaults: %+v %v", filter, err)
	}
	for _, tt := range []struct{ mode, want string }{
		{"any", "链路标签: 核心"}, {"all", "链路标签(全部): 核心"},
	} {
		filter, err = decodeCanvasFilterPrefs(json.RawMessage(`{"filter":{"enabled":true,"linkTags":["核心"],"linkTagMode":"` + tt.mode + `"}}`))
		if err != nil || !strings.Contains(filter.summary(), tt.want) {
			t.Fatalf("mode %s summary=%v err=%v", tt.mode, filter, err)
		}
	}
}
