package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

type deviceTagTestEnv struct {
	devices        *DeviceService
	projects       *ProjectService
	dc             *DeviceCenterService
	db             *sql.DB
	id, templateID string
}

func newDeviceTagTestEnv(t *testing.T) deviceTagTestEnv {
	t.Helper()
	_, dc, projects, devices, _, _, _, _ := setupPhase4Env(t)
	project, err := projects.CreateProject(&model.ProjectRegistry{Name: t.Name()})
	if err != nil {
		t.Fatal(err)
	}
	db, err := devices.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	template := deviceDomainTemplate(t, dc, "Tag-Test-Template", deviceDomainPort("ETH_RJ45_10G", "p1", "10G", "10G"))
	return deviceTagTestEnv{devices, projects, dc, db, project.ID, template.ID}
}

func (e deviceTagTestEnv) create(t *testing.T, host string, tags []string) *model.ProjectDevice {
	t.Helper()
	d, err := e.devices.CreateDevice(e.id, CreateDeviceRequest{Hostname: host, TemplateID: e.templateID, Tags: tags})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func assertDeviceTags(t *testing.T, got, want []string) {
	t.Helper()
	if got == nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("tags=%#v want %#v", got, want)
	}
}

func TestDeviceTagsCoreCRUDCloneTemplateAndBatch(t *testing.T) {
	e := newDeviceTagTestEnv(t)
	assertDeviceTags(t, e.create(t, "Empty", nil).Tags, []string{})
	d := e.create(t, "Original", []string{" LAN ", "lan", "管理网"})
	assertDeviceTags(t, d.Tags, []string{"LAN", "管理网"})
	patched, err := e.devices.UpdateDevice(e.id, d.ID, deviceDomainPatch(t, `{"remark":"keep tags"}`))
	if err != nil {
		t.Fatal(err)
	}
	assertDeviceTags(t, patched.Device.Tags, d.Tags)
	clone, err := e.devices.CloneDevice(e.id, d.ID, 20, 20)
	if err != nil {
		t.Fatal(err)
	}
	assertDeviceTags(t, clone.Tags, d.Tags)
	clones, err := e.devices.BatchCloneDevices(e.id, model.BatchCloneDevicesRequest{DeviceIDs: []string{d.ID}, CountPerDevice: 2})
	if err != nil || clones.ClonedCount != 2 {
		t.Fatalf("batch clone=%+v %v", clones, err)
	}
	for _, clone := range clones.Devices {
		assertDeviceTags(t, clone.Tags, d.Tags)
	}
	newTpl := deviceDomainTemplate(t, e.dc, "Tag-Test-Target", deviceDomainPort("ETH_RJ45_10G", "p2", "10G", "10G"))
	changed, err := e.devices.ChangeDeviceTemplate(e.id, d.ID, model.ChangeDeviceTemplateRequest{NewTemplateID: newTpl.ID})
	if err != nil {
		t.Fatal(err)
	}
	assertDeviceTags(t, changed.Device.Tags, d.Tags)
	patched, err = e.devices.UpdateDevice(e.id, d.ID, deviceDomainPatch(t, `{"tags":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	assertDeviceTags(t, patched.Device.Tags, []string{})

	req := model.BatchCreateDevicesRequest{TemplateID: e.templateID, Tags: []string{"Default"}, Items: []model.BatchCreateDeviceItem{
		{Hostname: "Inherit"}, {Hostname: "Clear", Tags: []string{}}, {Hostname: "Override", Tags: []string{" Row ", "row"}},
	}}
	preview, err := e.devices.PreviewBatchCreateDevices(e.id, req)
	if err != nil || !preview.CanCreate {
		t.Fatalf("preview=%+v %v", preview, err)
	}
	assertDeviceTags(t, preview.Rows[0].Tags, []string{"Default"})
	assertDeviceTags(t, preview.Rows[1].Tags, []string{})
	created, err := e.devices.BatchCreateDevices(e.id, req)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]model.ProjectDevice{}
	for _, device := range created.Devices {
		byName[device.Hostname] = device
	}
	assertDeviceTags(t, byName["Inherit"].Tags, []string{"Default"})
	assertDeviceTags(t, byName["Clear"].Tags, []string{})
	assertDeviceTags(t, byName["Override"].Tags, []string{"Row"})
	ids := []string{byName["Inherit"].ID, byName["Clear"].ID}
	for _, op := range []struct {
		op         string
		tags, want []string
	}{
		{"append", []string{"default", "Appended"}, []string{"Default", "Appended"}},
		{"remove", []string{"DEFAULT"}, []string{"Appended"}},
		{"replace", nil, []string{"Appended"}},
		{"replace", []string{}, []string{}},
	} {
		if _, err := e.devices.BatchUpdateDevices(e.id, model.BatchUpdateDevicesRequest{DeviceIDs: ids, TagOp: op.op, Tags: op.tags}); err != nil {
			t.Fatal(err)
		}
		got, err := e.devices.GetDevice(e.id, ids[0])
		if err != nil {
			t.Fatal(err)
		}
		assertDeviceTags(t, got.Tags, op.want)
	}
	// Every device must roll back when a later row exceeds its twenty-tag cap.
	full := make([]string, 20)
	for i := range full {
		full[i] = fmt.Sprintf("f-%d", i)
	}
	limited := e.create(t, "Full", full)
	if _, err := e.devices.BatchUpdateDevices(e.id, model.BatchUpdateDevicesRequest{DeviceIDs: []string{d.ID, limited.ID}, TagOp: "append", Tags: []string{"overflow"}}); err == nil {
		t.Fatal("overflow accepted")
	}
	got, err := e.devices.GetDevice(e.id, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertDeviceTags(t, got.Tags, []string{})
	before, _ := e.devices.ListDevices(e.id)
	bad := model.BatchCreateDevicesRequest{TemplateID: e.templateID, Items: []model.BatchCreateDeviceItem{{Hostname: "WouldCreate"}, {Hostname: "Invalid", Tags: []string{"bad\n"}}}}
	if _, err := e.devices.BatchCreateDevices(e.id, bad); err == nil {
		t.Fatal("invalid batch row accepted")
	}
	after, _ := e.devices.ListDevices(e.id)
	if len(after) != len(before) {
		t.Fatal("invalid batch partially committed")
	}
}

func TestDeviceTagsCoreReservedUntagged(t *testing.T) {
	e := newDeviceTagTestEnv(t)
	for _, tag := range []string{"__untagged__", "__UNTAGGED__"} {
		if _, err := e.devices.CreateDevice(e.id, CreateDeviceRequest{Hostname: "Reserved", TemplateID: e.templateID, Tags: []string{tag}}); err == nil {
			t.Fatalf("reserved create accepted: %q", tag)
		}
		if _, err := e.devices.RenameProjectTag(e.id, "LAN", tag); err == nil {
			t.Fatalf("reserved rename accepted: %q", tag)
		}
	}
}

func TestDeviceTagsCoreRejectsNullAndCaseAliases(t *testing.T) {
	for _, raw := range []string{`{"tags":null}`, `{"tags":[null]}`, `{"Tags":[null]}`, `{"TAGS":[]}`} {
		for _, out := range []any{&CreateDeviceRequest{}, &UpdateDeviceRequest{}} {
			if err := json.Unmarshal([]byte(raw), out); err == nil {
				t.Fatalf("accepted %s into %T", raw, out)
			}
		}
	}
}

func TestDeviceTagsCoreInterfaceExactUnicodeFilters(t *testing.T) {
	e := newDeviceTagTestEnv(t)
	for host, tags := range map[string][]string{
		"lan": {"LAN", "A%_"}, "wlan": {"WLAN"}, "both": {"LAN", "Prod"}, "empty": {}, "unicode": {"İ", "ΟΔΟΣ"},
	} {
		e.create(t, host, tags)
	}
	tests := []struct {
		name   string
		filter model.ProjectInterfacesFilter
		want   []string
	}{
		{"any", model.ProjectInterfacesFilter{Tags: []string{"lan"}}, []string{"both", "lan"}},
		{"all", model.ProjectInterfacesFilter{Tags: []string{"lan", "prod"}, TagMode: "all"}, []string{"both"}},
		{"exclude", model.ProjectInterfacesFilter{Tags: []string{"LAN"}, TagMode: "exclude"}, []string{"empty", "unicode", "wlan"}},
		{"exact", model.ProjectInterfacesFilter{Tags: []string{"A%_"}}, []string{"lan"}},
		{"notSubstring", model.ProjectInterfacesFilter{Tags: []string{"AN"}}, []string{}},
		{"unicode", model.ProjectInterfacesFilter{Tags: []string{"i\u0307", "οδος"}, TagMode: "all"}, []string{"unicode"}},
		{"untagged", model.ProjectInterfacesFilter{Tags: []string{"__untagged__"}}, []string{"empty"}},
		{"untaggedExclude", model.ProjectInterfacesFilter{Tags: []string{"__untagged__"}, TagMode: "exclude"}, []string{"empty"}},
		{"untaggedUppercase", model.ProjectInterfacesFilter{Tags: []string{"__UNTAGGED__"}, TagMode: "all"}, []string{"empty"}},
		{"untaggedUppercaseExclude", model.ProjectInterfacesFilter{Tags: []string{"__UNTAGGED__"}, TagMode: "exclude"}, []string{"empty"}},
		{"allOrUntagged", model.ProjectInterfacesFilter{Tags: []string{"lan", "prod", "__untagged__"}, TagMode: "all"}, []string{"both", "empty"}},
		{"csv", model.ProjectInterfacesFilter{Tag: "lan,prod"}, []string{"both", "lan"}},
		{"explicitEmpty", model.ProjectInterfacesFilter{Tag: "missing", Tags: []string{}}, []string{"both", "empty", "lan", "unicode", "wlan"}},
	}
	many := []string{"LAN"}
	for i := 0; i < 24; i++ {
		many = append(many, fmt.Sprintf("missing-%d", i))
	}
	tests = append(tests, struct {
		name   string
		filter model.ProjectInterfacesFilter
		want   []string
	}{"moreThan20", model.ProjectInterfacesFilter{Tags: many}, []string{"both", "lan"}})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page, err := e.devices.ListProjectInterfaces(e.id, tt.filter)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, item := range page.Items {
				got = append(got, item.Hostname)
			}
			sort.Strings(got)
			if !reflect.DeepEqual(got, tt.want) || page.Total != len(tt.want) || page.FreeCount != len(tt.want) {
				t.Fatalf("got %v total=%d free=%d want %v", got, page.Total, page.FreeCount, tt.want)
			}
		})
	}
	page, err := e.devices.ListProjectInterfaces(e.id, model.ProjectInterfacesFilter{Tags: []string{"LAN"}, PageSize: 1, Page: 2})
	if err != nil || page.Total != 2 || len(page.Items) != 1 {
		t.Fatalf("pagination: %+v %v", page, err)
	}
	if _, err := e.devices.ListProjectInterfaces(e.id, model.ProjectInterfacesFilter{TagMode: "unknown"}); err == nil {
		t.Fatal("invalid tag mode accepted")
	}
}

func TestTagColorsCorePartialSettingsPreserveAndValidate(t *testing.T) {
	e := newDeviceTagTestEnv(t)
	_, err := e.projects.UpdateProjectSettings(e.id, model.UpdateProjectSettingsRequest{Regions: []string{"Region"}, Rooms: []model.ProjectRoomItem{{Name: "Room", Region: "Region"}}, DefaultRegion: "Region", DefaultRoom: "Room", DefaultRackU: 24, SetupCompleted: true, HostnameRegex: "^SW", MgmtSubnetCIDR: "10.0.0.0/24", AutoRoundCableLength: true})
	if err != nil {
		t.Fatal(err)
	}
	patch := func(raw string) (*model.ProjectSettings, error) {
		var req model.UpdateProjectSettingsRequest
		if err := json.Unmarshal([]byte(raw), &req); err != nil {
			return nil, err
		}
		return e.projects.UpdateProjectSettings(e.id, req)
	}
	settings, err := patch(`{"tag_colors":{" LAN ":"#ABC","管理网":"#123456"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if settings.TagColors["LAN"] != "#abc" || settings.DefaultRackU != 24 || settings.DefaultRoom != "Room" || len(settings.Regions) != 1 || settings.HostnameRegex != "^SW" || !settings.AutoRoundCableLength || !settings.SetupCompleted {
		t.Fatalf("color patch erased settings: %+v", settings)
	}
	settings, err = patch(`{"hostname_regex":"^EDGE"}`)
	if err != nil || settings.TagColors["LAN"] != "#abc" {
		t.Fatalf("omitted colors lost: %+v %v", settings, err)
	}
	for _, raw := range []string{`{"tag_colors":{"LAN":"blue"}}`, `{"tag_colors":{"LAN":""}}`, `{"tag_colors":{"LAN":null}}`, `{"tag_colors":null}`, `{"Tag_Colors":{}}`} {
		if _, err := patch(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	settings, err = patch(`{"tag_colors":{}}`)
	if err != nil || len(settings.TagColors) != 0 {
		t.Fatalf("clear colors: %+v %v", settings, err)
	}
	settings, err = patch(`{"default_region":"Region","default_room":"Room"}`)
	if err != nil || settings.DefaultRegion != "Region" || settings.DefaultRoom != "Room" {
		t.Fatalf("defaults patch lost retained registry: %+v %v", settings, err)
	}
	if _, err := e.db.Exec("UPDATE project_meta SET value='null' WHERE key='settings_tag_colors_json'"); err != nil {
		t.Fatal(err)
	}
	settings, err = patch(`{"tag_colors":{"LAN":"#abc"}}`)
	if err != nil || settings.TagColors["LAN"] != "#abc" {
		t.Fatalf("explicit colors repair failed: %+v %v", settings, err)
	}
	if _, err := e.db.Exec("INSERT INTO project_meta(key,value) VALUES('settings_title_block_json',' ') ON CONFLICT(key) DO UPDATE SET value=excluded.value"); err != nil {
		t.Fatal(err)
	}
	settings, err = patch(`{"title_block":{"company":"Fixed"}}`)
	if err != nil || settings.TitleBlock.Company != "Fixed" || settings.TagColors["LAN"] != "#abc" {
		t.Fatalf("explicit title repair failed: %+v %v", settings, err)
	}
}

func TestProjectTagCoreRenameRemoveAtomicReferences(t *testing.T) {
	e := newDeviceTagTestEnv(t)
	d := e.create(t, "A", []string{"Old", "NEW", "Keep"})
	e.create(t, "B", []string{"oLD"})
	e.create(t, "C", nil)
	many := []string{"OLD", "new"}
	for i := 0; i < 23; i++ {
		many = append(many, fmt.Sprintf("filter-%d", i))
	}
	prefs := map[string]any{"filter": map[string]any{"tags": many, "tagMode": "all", "future": map[string]any{"nested": true}}, "opaque": json.RawMessage(`{"large":9007199254740993,"n":null}`)}
	prefsJSON, _ := json.Marshal(prefs)
	layoutJSON := []byte(`{"prefs":` + string(prefsJSON) + `,"positions":[{"device_id":"keep"}],"unknown":{"x":1}}`)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO project_meta(key,value) VALUES('canvas_prefs',?)", []any{string(prefsJSON)}},
		{"INSERT INTO canvas_layouts(id,name,payload_json) VALUES('layout','View',?)", []any{string(layoutJSON)}},
		{"INSERT INTO project_meta(key,value) VALUES('settings_tag_colors_json',?)", []any{`{"old":"#f00","New":"#0f0","Keep":"#00f"}`}},
	} {
		if _, err := e.db.Exec(q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	count, err := e.devices.RenameProjectTag(e.id, "old", "New")
	if err != nil || count != 2 {
		t.Fatalf("rename count=%d %v", count, err)
	}
	got, err := e.devices.GetDevice(e.id, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertDeviceTags(t, got.Tags, []string{"New", "Keep"})
	var current, layout, colors string
	if err := e.db.QueryRow("SELECT value FROM project_meta WHERE key='canvas_prefs'").Scan(&current); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow("SELECT payload_json FROM canvas_layouts WHERE id='layout'").Scan(&layout); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow("SELECT value FROM project_meta WHERE key='settings_tag_colors_json'").Scan(&colors); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(current, `"OLD"`) || !strings.Contains(current, "9007199254740993") || !strings.Contains(layout, `"positions":[{"device_id":"keep"}]`) || !strings.Contains(colors, `"New":"#0f0"`) {
		t.Fatalf("references not preserved/merged: %s %s %s", current, layout, colors)
	}
	count, err = e.devices.RemoveProjectTag(e.id, "NEW")
	if err != nil || count != 2 {
		t.Fatalf("remove count=%d %v", count, err)
	}
	got, err = e.devices.GetDevice(e.id, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertDeviceTags(t, got.Tags, []string{"Keep"})
	if err := e.db.QueryRow("SELECT value FROM project_meta WHERE key='canvas_prefs'").Scan(&current); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(current, `"New"`) {
		t.Fatalf("dead filter reference retained: %s", current)
	}

	// A later layout write failure must roll back device, prefs, colors and layout.
	if _, err := e.db.Exec(`CREATE TRIGGER fail_tag_layout BEFORE UPDATE ON canvas_layouts BEGIN SELECT RAISE(ABORT,'forced layout failure'); END`); err != nil {
		t.Fatal(err)
	}
	// Reference Keep from both preference stores so the trigger is reached.
	if _, err := e.db.Exec(`UPDATE project_meta SET value='{"filter":{"tags":["Keep"]}}' WHERE key='canvas_prefs'; UPDATE canvas_layouts SET payload_json=payload_json WHERE id='absent'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`DROP TRIGGER fail_tag_layout; UPDATE canvas_layouts SET payload_json='{"prefs":{"filter":{"tags":["Keep"]}}}' WHERE id='layout'; CREATE TRIGGER fail_tag_layout BEFORE UPDATE ON canvas_layouts BEGIN SELECT RAISE(ABORT,'forced layout failure'); END`); err != nil {
		t.Fatal(err)
	}
	beforePrefs := `{"filter":{"tags":["Keep"]}}`
	if count, err := e.devices.RenameProjectTag(e.id, "Keep", "After"); err == nil || count != 0 {
		t.Fatalf("forced write failure committed count=%d err=%v", count, err)
	}
	got, err = e.devices.GetDevice(e.id, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertDeviceTags(t, got.Tags, []string{"Keep"})
	if err := e.db.QueryRow("SELECT value FROM project_meta WHERE key='canvas_prefs'").Scan(&current); err != nil || current != beforePrefs {
		t.Fatalf("prefs partial commit %s %v", current, err)
	}
	if _, err := e.db.Exec(`DROP TRIGGER fail_tag_layout; UPDATE canvas_layouts SET payload_json='{"prefs":{"filter":{"tags":[null]}}}' WHERE id='layout'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.devices.RemoveProjectTag(e.id, "Keep"); err == nil {
		t.Fatal("corrupt filter accepted")
	}
	got, err = e.devices.GetDevice(e.id, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertDeviceTags(t, got.Tags, []string{"Keep"})
}
