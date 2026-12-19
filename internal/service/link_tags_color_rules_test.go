package service

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func setupLinkTagsProject(t *testing.T) (string, *LinkService, *ProjectService, *DeviceService, *BackupService, *model.ProjectDevice, *model.ProjectDevice) {
	t.Helper()
	_, dc, projSvc, devSvc, _, linkSvc, _, backupSvc := setupPhase4Env(t)
	devSvc.SetBackupService(backupSvc)
	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "LinkTagsProject"})
	if err != nil {
		t.Fatal(err)
	}
	tpls, err := dc.ListTemplates("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var chosen model.DeviceTemplate
	for _, tp := range tpls {
		if tp.FormFactor == "fixed" && tp.TotalPorts >= 2 {
			chosen = tp
			break
		}
	}
	if chosen.ID == "" {
		t.Fatal("no fixed template with >=2 ports")
	}
	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "LT-01", TemplateID: chosen.ID, Room: "R1", Status: "new", Tags: []string{"shared"}})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "LT-02", TemplateID: chosen.ID, Room: "R1", Status: "new"})
	if err != nil {
		t.Fatal(err)
	}
	return proj.ID, linkSvc, projSvc, devSvc, backupSvc, d1, d2
}

func TestLinkTagsRoundTripPresenceBatchAndRecycle(t *testing.T) {
	pid, linkSvc, _, devSvc, backupSvc, d1, d2 := setupLinkTagsProject(t)
	ifs1, err := devSvc.ListDeviceInterfaces(pid, d1.ID)
	if err != nil || len(ifs1) == 0 {
		t.Fatalf("d1 interfaces: %v", err)
	}
	ifs2, err := devSvc.ListDeviceInterfaces(pid, d2.ID)
	if err != nil || len(ifs2) == 0 {
		t.Fatalf("d2 interfaces: %v", err)
	}
	created, err := linkSvc.CreateLinks(pid, []CreateLinkInput{{
		SrcDeviceID: d1.ID, SrcInterfaceID: ifs1[0].ID,
		DstDeviceID: d2.ID, DstInterfaceID: ifs2[0].ID,
		LinkUsage: "normal", ForceOverride: true,
		Tags: []string{" Core ", "shared", "WAN", "wan"},
	}})
	if err != nil || len(created) != 1 {
		t.Fatalf("CreateLinks failed: %v", err)
	}
	linkID := created[0].ID
	if strings.Join(created[0].Tags, ",") != "Core,shared,WAN" {
		t.Fatalf("created tags = %#v", created[0].Tags)
	}

	list, err := linkSvc.ListLinks(pid)
	if err != nil || len(list) != 1 || strings.Join(list[0].Tags, ",") != "Core,shared,WAN" {
		t.Fatalf("list tags = %#v err=%v", list, err)
	}

	// An update payload that omits tags must retain them (presence semantics).
	var omitted CreateLinkInput
	if err := json.Unmarshal([]byte(`{"link_usage":"mgmt"}`), &omitted); err != nil {
		t.Fatal(err)
	}
	updated, err := linkSvc.UpdateLink(pid, linkID, omitted)
	if err != nil {
		t.Fatalf("UpdateLink omitting tags failed: %v", err)
	}
	if strings.Join(updated.Tags, ",") != "Core,shared,WAN" || updated.LinkUsage != "mgmt" {
		t.Fatalf("omitted tags update lost tags: %+v", updated)
	}

	// Explicit tags replace the complete list.
	var explicit CreateLinkInput
	if err := json.Unmarshal([]byte(`{"link_usage":"normal","tags":["New","new","More"]}`), &explicit); err != nil {
		t.Fatal(err)
	}
	updated, err = linkSvc.UpdateLink(pid, linkID, explicit)
	if err != nil || strings.Join(updated.Tags, ",") != "New,More" {
		t.Fatalf("explicit tags update failed: %#v err=%v", updated, err)
	}

	// Device tag rename must not touch link tags (independent namespaces).
	var reset CreateLinkInput
	if err := json.Unmarshal([]byte(`{"link_usage":"normal","tags":["Core","shared","WAN"]}`), &reset); err != nil {
		t.Fatal(err)
	}
	if _, err := linkSvc.UpdateLink(pid, linkID, reset); err != nil {
		t.Fatal(err)
	}
	if _, err := devSvc.RenameProjectTag(pid, "shared", "renamed-device-tag"); err != nil {
		t.Fatalf("rename device tag: %v", err)
	}
	list, _ = linkSvc.ListLinks(pid)
	if strings.Join(list[0].Tags, ",") != "Core,shared,WAN" {
		t.Fatalf("device tag rename leaked into link tags: %#v", list[0].Tags)
	}

	// Batch append, remove and replace all go through preview + token.
	batch := func(op string, tags []string) []string {
		t.Helper()
		filter := model.BatchLengthFilter{Dimension: "link_ids", LinkIDs: []string{linkID}}
		matched, token, err := linkSvc.PreviewBatchLengthWithToken(pid, filter)
		if err != nil || len(matched) != 1 {
			t.Fatalf("preview: matched=%d err=%v", len(matched), err)
		}
		req := model.BatchLinkUpdateRequest{BatchLengthFilter: filter, UpdateTags: true, TagOp: op, Tags: tags}
		req.PreviewToken = token
		count, _, err := linkSvc.ApplyBatchLinkUpdate(pid, req)
		if err != nil || count != 1 {
			t.Fatalf("batch %s: count=%d err=%v", op, count, err)
		}
		rows, err := linkSvc.ListLinks(pid)
		if err != nil || len(rows) != 1 {
			t.Fatalf("list after batch: %v", err)
		}
		return rows[0].Tags
	}
	if got := batch("append", []string{"Batch", "core"}); strings.Join(got, ",") != "Core,shared,WAN,Batch" {
		t.Fatalf("append tags = %#v", got)
	}
	if got := batch("remove", []string{"SHARED"}); strings.Join(got, ",") != "Core,WAN,Batch" {
		t.Fatalf("remove tags = %#v", got)
	}
	if got := batch("replace", []string{"Final"}); strings.Join(got, ",") != "Final" {
		t.Fatalf("replace tags = %#v", got)
	}

	// Recycle-bin delete + restore must carry the link tags.
	del, err := linkSvc.DeleteLinkDetailed(pid, linkID)
	if err != nil || del.RecycleID == "" {
		t.Fatalf("delete link: %v", err)
	}
	if _, err := backupSvc.RestoreRecycleBinItem(pid, del.RecycleID); err != nil {
		t.Fatalf("restore link: %v", err)
	}
	restored, err := linkSvc.ListLinks(pid)
	if err != nil || len(restored) != 1 || strings.Join(restored[0].Tags, ",") != "Final" {
		t.Fatalf("restored link tags lost: %#v err=%v", restored, err)
	}
}

func TestLinkColorRulesSettingsRoundTripValidationAndPreservation(t *testing.T) {
	_, _, projSvc, _, _, _, _, _ := setupPhase4Env(t)
	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "LinkColorRulesProject"})
	if err != nil {
		t.Fatal(err)
	}
	initial, err := projSvc.GetProjectSettings(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if initial.LinkColorRules.SchemaVersion != 1 || len(initial.LinkColorRules.Rules) != 0 || !initial.LinkColorRules.Legend.OnlyMatched {
		t.Fatalf("unexpected default link color rules: %+v", initial.LinkColorRules)
	}

	var pre model.UpdateProjectSettingsRequest
	if err := json.Unmarshal([]byte(`{"hostname_regex":"^SW-"}`), &pre); err != nil {
		t.Fatal(err)
	}
	if _, err := projSvc.UpdateProjectSettings(proj.ID, pre); err != nil {
		t.Fatalf("preset hostname regex: %v", err)
	}

	// Tag-only rules: one link_tag condition per rule, mode any (OR) or all (AND).
	payload := `{"link_color_rules":{"schema_version":1,"rules":[{"id":"core","name":"核心链路","enabled":true,"color":"#16A34A","legend_label":"CORE","conditions":[{"type":"link_tag","mode":"any","tags":["Core"," WAN ","core"]}]},{"id":"all","name":"全标签命中","enabled":true,"color":"#2563EB","legend_label":"ALL","conditions":[{"type":"link_tag","mode":"all","tags":["A","B","a"]}]}],"legend":{"only_matched":false}}}`
	var req model.UpdateProjectSettingsRequest
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		t.Fatal(err)
	}
	updated, err := projSvc.UpdateProjectSettings(proj.ID, req)
	if err != nil {
		t.Fatalf("save link color rules: %v", err)
	}
	if len(updated.LinkColorRules.Rules) != 2 || updated.LinkColorRules.Rules[0].Color != "#16a34a" || updated.LinkColorRules.Legend.OnlyMatched {
		t.Fatalf("saved rules mismatch: %+v", updated.LinkColorRules)
	}
	if got := updated.LinkColorRules.Rules[0].Conditions[0]; got.Mode != "any" || strings.Join(got.Tags, ",") != "Core,WAN" {
		t.Fatalf("any-mode rule not normalized: %+v", got)
	}
	if got := updated.LinkColorRules.Rules[1].Conditions[0]; got.Mode != "all" || strings.Join(got.Tags, ",") != "A,B" {
		t.Fatalf("all-mode rule not normalized: %+v", got)
	}
	if updated.HostnameRegex != "^SW-" {
		t.Fatalf("saving rules clobbered unrelated settings: hostname_regex=%q", updated.HostnameRegex)
	}
	readback, err := projSvc.GetProjectSettings(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(readback.LinkColorRules, updated.LinkColorRules) {
		t.Fatalf("rules did not persist: %+v vs %+v", readback.LinkColorRules, updated.LinkColorRules)
	}

	// Saving removed condition types or invalid tag-only rules must be rejected strictly.
	badConditions := map[string]string{
		"removed link_usage":    `{"type":"link_usage","values":["mgmt"]}`,
		"removed device_tag":    `{"type":"device_tag","tags":["MGMT-A"],"tag_mode":"any","endpoint":"any"}`,
		"removed cross_room":    `{"type":"cross_room","value":"yes"}`,
		"multiple conditions":   `{"type":"link_tag","mode":"any","tags":["A"]},{"type":"link_tag","mode":"all","tags":["B"]}`,
		"mode none":             `{"type":"link_tag","mode":"none","tags":["A"]}`,
		"reserved sentinel tag": `{"type":"link_tag","mode":"any","tags":["__untagged__"]}`,
	}
	for name, condition := range badConditions {
		badPayload := fmt.Sprintf(`{"link_color_rules":{"schema_version":1,"legend":{"only_matched":true},"rules":[{"id":"bad","name":"坏规则","enabled":true,"color":"#112233","legend_label":"BAD","conditions":[%s]}]}}`, condition)
		var bad model.UpdateProjectSettingsRequest
		if err := json.Unmarshal([]byte(badPayload), &bad); err != nil {
			t.Fatalf("%s: build request: %v", name, err)
		}
		_, err := projSvc.UpdateProjectSettings(proj.ID, bad)
		if err == nil {
			t.Fatalf("%s: expected legacy/invalid link color rule to be rejected on save", name)
		}
		if !strings.Contains(err.Error(), "染色规则无效") {
			t.Fatalf("%s: expected Chinese validation error, got %v", name, err)
		}
	}
	var badColor model.UpdateProjectSettingsRequest
	if err := json.Unmarshal([]byte(strings.Replace(payload, "#16A34A", "green", 1)), &badColor); err != nil {
		t.Fatal(err)
	}
	if _, err := projSvc.UpdateProjectSettings(proj.ID, badColor); err == nil {
		t.Fatal("expected invalid color to be rejected")
	}
	afterBad, err := projSvc.GetProjectSettings(proj.ID)
	if err != nil || len(afterBad.LinkColorRules.Rules) != 2 || afterBad.LinkColorRules.Rules[0].Color != "#16a34a" {
		t.Fatalf("invalid save damaged existing rules: %+v err=%v", afterBad.LinkColorRules, err)
	}
}

func TestLegacyLinkColorRulesSanitizedOnRead(t *testing.T) {
	_, _, projSvc, _, _, _, _, _ := setupPhase4Env(t)
	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "LegacyLinkColorProject"})
	if err != nil {
		t.Fatal(err)
	}
	pdb, err := projSvc.projMgr.GetProjectDB(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Mirrors persisted legacy rules that use removed condition types.
	legacyRaw := `{"schema_version":1,"legend":{"only_matched":false},"rules":[{"id":"mgmt","name":"管理网链路","enabled":true,"color":"#16A34A","legend_label":"MGMT","conditions":[{"type":"link_usage","values":["mgmt"]}]},{"id":"devtag","name":"设备标签","enabled":true,"color":"#2563EB","legend_label":"MGMT-A","conditions":[{"type":"device_tag","tags":["MGMT-A"],"tag_mode":"any","endpoint":"any"}]},{"id":"keep","name":"链路标签","enabled":true,"color":"#0EA5E9","legend_label":"LINK","conditions":[{"type":"link_tag","mode":"all","tags":[" Core ","WAN","core"]}]}]}`
	if _, err := pdb.Exec("INSERT OR REPLACE INTO project_meta(key, value) VALUES('settings_link_color_rules_json', ?)", legacyRaw); err != nil {
		t.Fatal(err)
	}
	settings, err := projSvc.GetProjectSettings(proj.ID)
	if err != nil {
		t.Fatalf("legacy stored rules must not fail project settings read: %v", err)
	}
	cfg := settings.LinkColorRules
	if cfg.SchemaVersion != 1 || cfg.Legend.OnlyMatched {
		t.Fatalf("legacy config header mismatch: %+v", cfg)
	}
	if len(cfg.Rules) != 1 || cfg.Rules[0].ID != "keep" || cfg.Rules[0].Color != "#0ea5e9" {
		t.Fatalf("expected only the valid link_tag rule to survive: %+v", cfg.Rules)
	}
	if got := cfg.Rules[0].Conditions; len(got) != 1 || got[0].Mode != "all" || strings.Join(got[0].Tags, ",") != "Core,WAN" {
		t.Fatalf("legacy link_tag rule not normalized: %+v", cfg.Rules[0].Conditions)
	}

	// The strict save path still rejects the same legacy shape.
	var legacyReq model.UpdateProjectSettingsRequest
	if err := json.Unmarshal([]byte(`{"link_color_rules":`+legacyRaw+`}`), &legacyReq); err != nil {
		t.Fatal(err)
	}
	if _, err := projSvc.UpdateProjectSettings(proj.ID, legacyReq); err == nil {
		t.Fatal("legacy condition types must remain rejected on save")
	}
}

func TestDeviceTagRenameAndRemoveLeaveLinkColorRulesUntouched(t *testing.T) {
	pid, _, projSvc, devSvc, _, _, _ := setupLinkTagsProject(t)
	payload := `{"link_color_rules":{"schema_version":1,"legend":{"only_matched":true},"rules":[
		{"id":"linktag","name":"链路标签规则","enabled":true,"color":"#2563eb","legend_label":"LINK","conditions":[{"type":"link_tag","mode":"all","tags":["shared","Core"]}]}
	]}}`
	var req model.UpdateProjectSettingsRequest
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		t.Fatal(err)
	}
	if _, err := projSvc.UpdateProjectSettings(pid, req); err != nil {
		t.Fatal(err)
	}
	pdb, err := projSvc.projMgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	readRaw := func() string {
		t.Helper()
		var raw string
		if err := pdb.QueryRow("SELECT value FROM project_meta WHERE key='settings_link_color_rules_json'").Scan(&raw); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	rawBefore := readRaw()
	before, err := projSvc.GetProjectSettings(pid)
	if err != nil {
		t.Fatal(err)
	}
	assertUntouched := func(stage string) {
		t.Helper()
		if rawAfter := readRaw(); rawAfter != rawBefore {
			t.Fatalf("%s rewrote settings_link_color_rules_json: before=%s after=%s", stage, rawBefore, rawAfter)
		}
		settings, err := projSvc.GetProjectSettings(pid)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(settings.LinkColorRules, before.LinkColorRules) {
			t.Fatalf("%s changed link color rules: %+v vs %+v", stage, settings.LinkColorRules, before.LinkColorRules)
		}
		rules := settings.LinkColorRules.Rules
		if len(rules) != 1 || rules[0].ID != "linktag" {
			t.Fatalf("%s: unexpected rules: %+v", stage, rules)
		}
		if got := rules[0].Conditions[0]; got.Mode != "all" || strings.Join(got.Tags, ",") != "shared,Core" {
			t.Fatalf("%s: link_tag condition was changed: %+v", stage, got)
		}
	}

	if _, err := devSvc.RenameProjectTag(pid, "shared", "renamed"); err != nil {
		t.Fatalf("rename project tag: %v", err)
	}
	assertUntouched("device tag rename")

	if _, err := devSvc.RemoveProjectTag(pid, "renamed"); err != nil {
		t.Fatalf("remove project tag: %v", err)
	}
	assertUntouched("device tag remove")
}
