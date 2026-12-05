package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func TestProjectTagAPI(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Tags API regression"}, &project); code != http.StatusOK {
		t.Fatalf("create project: %d", code)
	}
	base := fmt.Sprintf("/api/v1/projects/%s", project.ID)
	create := func(host string, tags any) model.ProjectDevice {
		t.Helper()
		body := map[string]any{"hostname": host, "template_id": "builtin_sw_24ge_4x"}
		if tags != nil {
			body["tags"] = tags
		}
		var device model.ProjectDevice
		if code := env.doJSON(http.MethodPost, base+"/devices", body, &device); code != http.StatusOK {
			t.Fatalf("create device: %d", code)
		}
		return device
	}
	lan := create("LAN-DEVICE", []string{" LAN ", "lan", "研发,办公", "厂区/一网"})
	vlan := create("VLAN-DEVICE", []string{"VLAN10"})
	untagged := create("UNTAGGED-DEVICE", nil)
	if !reflect.DeepEqual(lan.Tags, []string{"LAN", "研发,办公", "厂区/一网"}) {
		t.Fatalf("normalized tags = %#v", lan.Tags)
	}
	if untagged.Tags == nil || len(untagged.Tags) != 0 {
		t.Fatalf("missing tags must encode []: %#v", untagged.Tags)
	}
	for _, query := range []string{"tag=LAN", "tags=" + url.QueryEscape(`["研发,办公"]`)} {
		var page model.ProjectInterfacesPage
		if code := env.doJSON(http.MethodGet, base+"/interfaces?"+query, nil, &page); code != http.StatusOK {
			t.Fatalf("tagged interfaces: %d", code)
		}
		if page.Total != lan.TotalPorts || len(page.Items) == 0 {
			t.Fatalf("exact tag count = %d, want %d", page.Total, lan.TotalPorts)
		}
		for _, item := range page.Items {
			if item.DeviceID != lan.ID {
				t.Fatalf("LAN query matched another device: %s", item.DeviceID)
			}
		}
	}
	if code := env.doJSON(http.MethodGet, base+"/interfaces?tags="+url.QueryEscape(`[null]`), nil, nil); code != http.StatusBadRequest {
		t.Fatalf("invalid filter: %d", code)
	}
	var changed struct {
		UpdatedCount int `json:"updated_count"`
	}
	if code := env.doJSON(http.MethodPut, base+"/tags/rename", map[string]any{"old_tag": "lan", "new_tag": "核心"}, &changed); code != http.StatusOK || changed.UpdatedCount != 1 {
		t.Fatalf("rename: %d, %+v", code, changed)
	}
	if code := env.doJSON(http.MethodDelete, base+"/tags/"+url.PathEscape("厂区/一网"), nil, &changed); code != http.StatusOK || changed.UpdatedCount != 1 {
		t.Fatalf("delete slash tag: %d, %+v", code, changed)
	}
	var updated struct {
		Device model.ProjectDevice `json:"device"`
	}
	if code := env.doJSON(http.MethodPut, base+"/devices/"+lan.ID, map[string]any{"hostname": lan.Hostname}, &updated); code != http.StatusOK {
		t.Fatalf("update omitted tags: %d", code)
	}
	if !reflect.DeepEqual(updated.Device.Tags, []string{"核心", "研发,办公"}) {
		t.Fatalf("omitted tags lost: %#v", updated.Device.Tags)
	}
	if code := env.doJSON(http.MethodPut, base+"/devices/"+lan.ID, map[string]any{"hostname": lan.Hostname, "tags": []string{}}, &updated); code != http.StatusOK || len(updated.Device.Tags) != 0 || updated.Device.Tags == nil {
		t.Fatalf("clear tags: %d, %#v", code, updated.Device.Tags)
	}
	if code := env.doJSON(http.MethodPost, base+"/devices", map[string]any{"hostname": "BAD", "template_id": "builtin_sw_24ge_4x", "tags": nil}, nil); code != http.StatusBadRequest {
		t.Fatalf("null tags: %d", code)
	}
	if code := env.doJSON(http.MethodPut, base+"/devices/batch-update", map[string]any{"device_ids": []string{lan.ID, vlan.ID}, "tag_op": "append", "tags": []string{"生产"}}, nil); code != http.StatusOK {
		t.Fatalf("batch-update alias: %d", code)
	}
	var batch model.BatchCreateDevicesResult
	if code := env.doJSON(http.MethodPost, base+"/devices/batch-create", map[string]any{"template_id": "builtin_sw_24ge_4x", "tags": []string{"默认"}, "items": []any{map[string]any{"hostname": "BATCH-TAGS"}, map[string]any{"hostname": "BATCH-EMPTY", "tags": []string{}}}}, &batch); code != http.StatusOK || batch.CreatedCount != 2 {
		t.Fatalf("batch-create alias: %d, %+v", code, batch)
	}
	byHostname := make(map[string][]string)
	for _, device := range batch.Devices {
		byHostname[device.Hostname] = device.Tags
	}
	if len(batch.Devices) != 2 || !reflect.DeepEqual(byHostname["BATCH-TAGS"], []string{"默认"}) || len(byHostname["BATCH-EMPTY"]) != 0 {
		t.Fatalf("batch tag inheritance = %+v", batch.Devices)
	}
}

func TestProjectTagDeleteQueryAPI(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Tag deletion URL regression"}, &project); code != http.StatusOK {
		t.Fatalf("create project: %d", code)
	}
	base := fmt.Sprintf("/api/v1/projects/%s", project.ID)
	create := func(host string, tags []string) model.ProjectDevice {
		t.Helper()
		var device model.ProjectDevice
		if code := env.doJSON(http.MethodPost, base+"/devices", map[string]any{"hostname": host, "template_id": "builtin_sw_24ge_4x", "tags": tags}, &device); code != http.StatusOK {
			t.Fatalf("create device: %d", code)
		}
		return device
	}
	sibling := create("KEEP-DEVICE", []string{"保留"})
	assertTags := func(t *testing.T, deviceID string, want []string) {
		t.Helper()
		var devices []model.ProjectDevice
		if code := env.doJSON(http.MethodGet, base+"/devices", nil, &devices); code != http.StatusOK {
			t.Fatalf("list devices: %d", code)
		}
		found := false
		for _, device := range devices {
			if device.ID == deviceID {
				found = true
				if !reflect.DeepEqual(device.Tags, want) {
					t.Fatalf("device tags = %#v, want %#v", device.Tags, want)
				}
			}
			if device.ID == sibling.ID && !reflect.DeepEqual(device.Tags, sibling.Tags) {
				t.Fatalf("unrelated device tags changed: %#v", device.Tags)
			}
		}
		if !found {
			t.Fatal("tag deletion removed the device")
		}
	}

	t.Run("query", func(t *testing.T) {
		tags := []string{".", "..", "%2E", "%2E%2E", "%2F", "/", "厂区/一网", "研发,办公", "核心🌐", "100%+?&#=研发", "网段;核心", "保留"}
		device := create("QUERY-TAGS", tags)
		for _, suffix := range []string{
			"", "?tag", "?tags=.", "?Tag=.", "?tag[]=.", "?tag=", "?tag=+",
			"?tag=" + url.QueryEscape("\u3000\uFEFF"),
			"?tag=.&tag=..", "?tag=.&tag=.", "?tag=&tag=.", "?tag=.&tag=",
			"?tag=.&%74ag=..", "?tag=.&tag=%", "?tag=.&bad=%", "?tag=.&bad=x;y",
			"?tag=%FF", "?tag=" + url.QueryEscape("LAN\n"), "?tag=" + url.QueryEscape("\tLAN"),
			"?tag=" + url.QueryEscape("LAN\u0085"), "?tag=" + url.QueryEscape("LAN\x00"),
			"?tag=__UNTAGGED__", "?tag=" + url.QueryEscape(strings.Repeat("界", model.MaxDeviceTagRunes+1)),
		} {
			t.Run("reject_"+suffix, func(t *testing.T) {
				if code := env.doJSON(http.MethodDelete, base+"/tags"+suffix, nil, nil); code != http.StatusBadRequest {
					t.Fatalf("invalid tag query %q: %d, want 400", suffix, code)
				}
				assertTags(t, device.ID, tags)
			})
		}
		assertTags(t, device.ID, tags)
		for i, tag := range tags[:len(tags)-1] {
			t.Run(tag, func(t *testing.T) {
				path := base + "/tags?tag=" + url.QueryEscape(tag)
				var changed struct {
					UpdatedCount int `json:"updated_count"`
				}
				if code := env.doJSON(http.MethodDelete, path, nil, &changed); code != http.StatusOK || changed.UpdatedCount != 1 {
					t.Fatalf("delete query tag %q: %d, %+v", tag, code, changed)
				}
				assertTags(t, device.ID, tags[i+1:])
				if code := env.doJSON(http.MethodDelete, path, nil, &changed); code != http.StatusOK || changed.UpdatedCount != 0 {
					t.Fatalf("delete absent query tag %q: %d, %+v", tag, code, changed)
				}
			})
		}
	})

	t.Run("legacy_path", func(t *testing.T) {
		tags := []string{"legacy", "/", "厂区/一网", "研发,办公", "核心🌐", "保留"}
		device := create("LEGACY-TAGS", tags)
		for i, tag := range tags[:len(tags)-1] {
			t.Run(tag, func(t *testing.T) {
				var changed struct {
					UpdatedCount int `json:"updated_count"`
				}
				if code := env.doJSON(http.MethodDelete, base+"/tags/"+url.PathEscape(tag), nil, &changed); code != http.StatusOK || changed.UpdatedCount != 1 {
					t.Fatalf("delete legacy path tag %q: %d, %+v", tag, code, changed)
				}
				assertTags(t, device.ID, tags[i+1:])
			})
		}
	})
}

func TestTagColorsPartialSettingsAPI(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Tag color partial settings"}, &project); code != http.StatusOK {
		t.Fatalf("create project: %d", code)
	}
	base := fmt.Sprintf("/api/v1/projects/%s", project.ID)
	if code := env.doJSON(http.MethodPut, base+"/settings", map[string]any{"regions": []string{"华东"}, "rooms": []model.ProjectRoomItem{{Name: "生产机房", Region: "华东"}}, "default_rack_u": 47}, nil); code != http.StatusOK {
		t.Fatalf("initial settings: %d", code)
	}
	var settings model.ProjectSettings
	if code := env.doJSON(http.MethodPut, base+"/settings", map[string]any{"tag_colors": map[string]string{"生产": "#123ABC"}}, &settings); code != http.StatusOK {
		t.Fatalf("tag color update: %d", code)
	}
	if !reflect.DeepEqual(settings.Regions, []string{"华东"}) || !reflect.DeepEqual(settings.Rooms, []model.ProjectRoomItem{{Name: "生产机房", Region: "华东"}}) || settings.DefaultRackU != 47 {
		t.Fatalf("partial color update overwrote settings: %+v", settings)
	}
	if code := env.doJSON(http.MethodPut, base+"/settings", map[string]any{"tag_colors": map[string]string{"生产": "not-a-color"}}, nil); code != http.StatusBadRequest {
		t.Fatalf("invalid tag color accepted: %d", code)
	}
}
