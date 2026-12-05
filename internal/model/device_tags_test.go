package model

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestDeviceTagsNormalizeUnicodeAndLimits(t *testing.T) {
	raw := []string{" LAN ", "lan", "", "\uFEFFΟΔΟΣ\u00A0", "οδος", "İ", "i̇", "中文", "😀"}
	got, err := NormalizeDeviceTags(raw)
	want := []string{"LAN", "ΟΔΟΣ", "İ", "中文", "😀"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, %v; want %#v", got, err, want)
	}
	for value, key := range map[string]string{"İ": "i̇", "ΟΔΟΣ": "οδος", "Σ": "σ", "Straße": "straße"} {
		if got := DeviceTagKey(value); got != key {
			t.Fatalf("JS lowercase mismatch %q: %q != %q", value, got, key)
		}
	}
	if got, err := NormalizeDeviceTags(nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("nil result: %#v %v", got, err)
	}
	if _, err := NormalizeDeviceTags([]string{strings.Repeat("😀", 32)}); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{strings.Repeat("😀", 33), "a\nb", "\tLAN", "LAN\r", "a\x7fb", "a\u0085b"} {
		if _, err := NormalizeDeviceTags([]string{invalid}); err == nil {
			t.Fatalf("accepted invalid label %q", invalid)
		}
	}
	many := []string{}
	for i := 0; i < 21; i++ {
		many = append(many, fmt.Sprintf("tag-%d", i))
	}
	if _, err := NormalizeDeviceTags(many); err == nil {
		t.Fatal("accepted 21 device tags")
	}
	if got, err := NormalizeDeviceTagFilter(many); err != nil || len(got) != 21 {
		t.Fatalf("filter capacity: %v %v", got, err)
	}
	duplicates := append(append([]string{}, many[:20]...), " TAG-0 ")
	if got, err := NormalizeDeviceTags(duplicates); err != nil || len(got) != 20 {
		t.Fatalf("limit before dedup: %v %v", got, err)
	}
}

func TestDeviceTagsStrictJSONAndNonNullResponse(t *testing.T) {
	for _, raw := range []string{"", " ", "[]", `[" LAN ","lan"]`} {
		got, err := DecodeDeviceTagsJSON(raw)
		if err != nil || got == nil {
			t.Fatalf("valid tags %q: %#v %v", raw, got, err)
		}
	}
	for _, raw := range []string{"null", "{}", "1", "\"LAN\"", "[null]", "[\"LAN\",1]", "[\"LAN\",{}]", "[\"LAN\"] false", "[\"a\\nb\"]"} {
		if _, err := DecodeDeviceTagsJSON(raw); err == nil {
			t.Fatalf("accepted corrupt tags %q", raw)
		}
	}
	for _, response := range []any{ProjectDevice{}, BatchCreatePreviewRow{}, ExcelImportPreviewRow{}} {
		raw, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal(err)
		}
		if string(object["tags"]) != "[]" || strings.Count(string(raw), "\"tags\"") != 1 {
			t.Fatalf("unstable tags response %T %s", response, raw)
		}
	}
}

func TestDeviceTagsReservedUntagged(t *testing.T) {
	for _, tag := range []string{"__untagged__", " __UNTAGGED__ "} {
		if _, err := NormalizeDeviceTags([]string{tag}); err == nil || !strings.Contains(err.Error(), "保留标识") {
			t.Fatalf("reserved device tag accepted: %q %v", tag, err)
		}
		got, err := NormalizeDeviceTagFilter([]string{tag, "__untagged__"})
		if err != nil || !reflect.DeepEqual(got, []string{"__untagged__"}) {
			t.Fatalf("sentinel filter not canonical: %q %v", got, err)
		}
	}
}

func TestDeviceTagsRequestFieldSemantics(t *testing.T) {
	for _, raw := range []string{
		"{\"tags\":null}", "{\"tags\":[null]}", "{\"tags\":[\"LAN\",null]}",
		"{\"Tags\":[null]}", "{\"TAGS\":[]}", "{\"Tag_Op\":\"replace\"}",
	} {
		for _, out := range []any{&BatchCreateDeviceItem{}, &BatchCreateDevicesRequest{}, &BatchUpdateDevicesRequest{}} {
			if err := json.Unmarshal([]byte(raw), out); err == nil {
				t.Fatalf("accepted %s into %T", raw, out)
			}
		}
	}
	var item BatchCreateDeviceItem
	if err := json.Unmarshal([]byte("{}"), &item); err != nil || item.Tags != nil {
		t.Fatalf("omitted row tags lost: %+v %v", item, err)
	}
	if err := json.Unmarshal([]byte("{\"tags\":[]}"), &item); err != nil || item.Tags == nil {
		t.Fatalf("empty row tags lost: %+v %v", item, err)
	}
	var settings UpdateProjectSettingsRequest
	if err := json.Unmarshal([]byte(`{"REGIONS":["North"]}`), &settings); err != nil || !settings.HasField("regions") || settings.HasField("rooms") {
		t.Fatalf("legacy field presence mismatch: %+v %v", settings, err)
	}
	for _, raw := range []string{"{\"tag_colors\":null}", "{\"tag_colors\":{\"LAN\":null}}", "{\"Tag_Colors\":{}}"} {
		if err := json.Unmarshal([]byte(raw), &UpdateProjectSettingsRequest{}); err == nil {
			t.Fatalf("accepted invalid colors %s", raw)
		}
	}
}
