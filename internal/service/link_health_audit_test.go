package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func auditLinkEnv(t *testing.T) (*sql.DB, string, *LinkService, *RackService, *HealthService) {
	t.Helper()
	_, _, ps, _, rs, ls, hs, _ := setupPhase4Env(t)
	p, err := ps.CreateProject(&model.ProjectRegistry{Name: "links-health-audit"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := ls.projMgr.GetProjectDB(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if _, err := db.Exec("INSERT INTO project_devices(id,hostname,category,model,region,room,cabinet,u_start) VALUES(?,?, 'Switch','M','R','room',?,1)", id, id, id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO device_interfaces(id,device_id,port_name,connector,port_rate) VALUES(?,?, 'p1','RJ45','1G')", "p"+id, id); err != nil {
			t.Fatal(err)
		}
	}
	return db, p.ID, ls, rs, hs
}

func auditCreateLink(t *testing.T, ls *LinkService, projectID string) model.ProjectLink {
	t.Helper()
	length := 7.0
	links, err := ls.CreateLinks(projectID, []CreateLinkInput{{SrcInterfaceID: "pa", DstInterfaceID: "pb", PartCategory: "rj45_cable", FiberType: "Cat6", CableLength: &length}})
	if err != nil || len(links) != 1 {
		t.Fatalf("create: %v %v", links, err)
	}
	return links[0]
}

func TestAuditUpdateLinkLengthPresence(t *testing.T) {
	_, pid, ls, _, _ := auditLinkEnv(t)
	l := auditCreateLink(t, ls, pid)
	five := 5.0
	for _, tc := range []struct {
		name, body string
		want       *float64
	}{
		{"omitted", `{"part_category":"rj45_cable","fiber_type":"Cat6","remark":"edit"}`, l.CableLength},
		{"provided", `{"part_category":"rj45_cable","fiber_type":"Cat6","cable_length":5}`, &five},
		{"omitted_after_change", `{"part_category":"rj45_cable","fiber_type":"Cat6"}`, &five},
		{"null", `{"part_category":"rj45_cable","fiber_type":"Cat6","cable_length":null}`, nil},
		{"omitted_after_clear", `{"part_category":"rj45_cable","fiber_type":"Cat6"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in CreateLinkInput
			if err := json.Unmarshal([]byte(tc.body), &in); err != nil {
				t.Fatal(err)
			}
			got, err := ls.UpdateLink(pid, l.ID, in)
			if err != nil {
				t.Fatal(err)
			}
			if (got.CableLength == nil) != (tc.want == nil) || got.CableLength != nil && *got.CableLength != *tc.want {
				t.Fatalf("length=%v want=%v", got.CableLength, tc.want)
			}
		})
	}
}

func TestAuditUpdateLinkJSONPatchPreservesOmittedAttributes(t *testing.T) {
	db, pid, ls, _, _ := auditLinkEnv(t)
	if _, err := db.Exec(`UPDATE device_interfaces SET connector='SFP+', port_rate='10G', supported_rates_json='["10G"]'`); err != nil {
		t.Fatal(err)
	}
	initialLength, changedLength := 7.0, 20.0
	links, err := ls.CreateLinks(pid, []CreateLinkInput{{SrcInterfaceID: "pa", DstInterfaceID: "pb", PartCategory: "optic_fiber", SrcOpticType: "10G-SFP+-LR (单模10km)", DstOpticType: "10G-SFP+-LR (单模10km)", FiberType: "LC-LC OS2单模双芯光纤", CableLength: &initialLength, LinkGroup: "LAG-20", LinkUsage: "peer-link", Remark: "planned upstream"}})
	if err != nil || len(links) != 1 {
		t.Fatalf("optical fixture: %v %v", links, err)
	}
	properties := func(link model.ProjectLink) map[string]string {
		return map[string]string{"id": link.ID, "src_device_id": link.SrcDeviceID, "dst_device_id": link.DstDeviceID, "src_interface_id": link.SrcInterfaceID, "dst_interface_id": link.DstInterfaceID, "part_category": link.PartCategory, "src_optic_type": link.SrcOpticType, "dst_optic_type": link.DstOpticType, "fiber_type": link.FiberType, "link_group": link.LinkGroup, "link_usage": link.LinkUsage, "remark": link.Remark}
	}
	current := links[0]
	for _, tc := range []struct {
		name, body string
		changes    map[string]string
		length     *float64
	}{
		{"length_only", `{"cable_length":20}`, nil, &changedLength},
		{"remark_only", `{"remark":"edited note"}`, map[string]string{"remark": "edited note"}, &changedLength},
		{"clear_group_and_remark", `{"link_group":"","remark":""}`, map[string]string{"link_group": "", "remark": ""}, &changedLength},
		{"clear_source_optic_only", `{"src_optic_type":""}`, map[string]string{"src_optic_type": ""}, &changedLength},
		{"clear_fiber_only", `{"fiber_type":""}`, map[string]string{"fiber_type": ""}, &changedLength},
		{"empty_usage_normalizes_only_usage", `{"link_usage":""}`, map[string]string{"link_usage": "normal"}, &changedLength},
		{"null_length_clears_only_length", `{"cable_length":null}`, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expected := properties(current)
			for key, value := range tc.changes {
				expected[key] = value
			}
			var input CreateLinkInput
			if err := json.Unmarshal([]byte(tc.body), &input); err != nil {
				t.Fatal(err)
			}
			updated, err := ls.UpdateLink(pid, current.ID, input)
			if err != nil {
				t.Fatal(err)
			}
			for key, value := range properties(*updated) {
				if value != expected[key] {
					t.Errorf("field %s changed unexpectedly: got=%q want=%q", key, value, expected[key])
				}
			}
			if (updated.CableLength == nil) != (tc.length == nil) || updated.CableLength != nil && *updated.CableLength != *tc.length {
				t.Errorf("cable length got=%v want=%v", updated.CableLength, tc.length)
			}
			current = *updated
		})
	}
	t.Run("length_only_retains_confirmed_media", func(t *testing.T) {
		_, projectID, linkService, _, _ := auditLinkEnv(t)
		confirmed, err := linkService.CreateLinks(projectID, []CreateLinkInput{{SrcInterfaceID: "pa", DstInterfaceID: "pb", PartCategory: "dac", FiberType: "100G DAC", CableLength: &initialLength, LinkGroup: "confirmed-group", LinkUsage: "stack-link", ForceOverride: true}})
		if err != nil || len(confirmed) != 1 {
			t.Fatalf("confirmed fixture: %v %v", confirmed, err)
		}
		var input CreateLinkInput
		if err := json.Unmarshal([]byte(`{"cable_length":20}`), &input); err != nil {
			t.Fatal(err)
		}
		updated, err := linkService.UpdateLink(projectID, confirmed[0].ID, input)
		if err != nil {
			t.Fatal(err)
		}
		for key, value := range properties(*updated) {
			if value != properties(confirmed[0])[key] {
				t.Errorf("confirmed field %s was overwritten: got=%q want=%q", key, value, properties(confirmed[0])[key])
			}
		}
		if updated.CableLength == nil || *updated.CableLength != changedLength {
			t.Fatalf("confirmed length-only update did not apply: %v", updated.CableLength)
		}
	})
}

func TestAuditSpaceClassificationUsesRegionBeforeCabinet(t *testing.T) {
	for _, tc := range []struct{ sr, sroom, sc, dr, droom, dc, want string }{
		{"R1", "room", "", "R2", "room", "", "cross_room"},
		{"R1", "A", "", "R1", "B", "", "cross_room"},
		{"", "room", "A", "R2", "room", "A", "cross_room"},
		{"", "room", "A", "默认区域", "room", "A", "intra_cabinet"},
		{"R1", "room", "", "R1", "room", "A", "unknown"},
	} {
		got, _, _ := ComputeSpaceClassification(tc.sr, tc.sroom, tc.sc, tc.dr, tc.droom, tc.dc)
		if got != tc.want {
			t.Errorf("%+v got=%s", tc, got)
		}
	}
}

func TestAuditIntegratedCableRatesAndEmptyNegotiation(t *testing.T) {
	for _, cat := range []string{"dac", "aoc", "stack_cable"} {
		t.Run(cat, func(t *testing.T) {
			res := ValidateLinkMedia(LinkMediaContext{PartCategory: cat, FiberType: "100G " + cat + " cable", SrcConnector: "QSFP28", DstConnector: "QSFP28", SrcPortRate: "40G", DstPortRate: "40G", SrcSupportedRates: []string{"40G"}, DstSupportedRates: []string{"40G"}}, nil, nil)
			if len(res.Errors) == 0 {
				t.Fatal("100G cable accepted by 40G-only ports")
			}
		})
	}
	_, _, targetSrc, targetDst, warn, errMsg := NegotiatePortRates("a", "p", "", []string{"", " "}, "b", "p", "", []string{""})
	if errMsg != "" || targetSrc != "" || targetDst != "" || warn != "" {
		t.Fatalf("unknown rates must remain unknown: %q %q %q %q", targetSrc, targetDst, warn, errMsg)
	}
	_, _, _, _, _, errMsg = NegotiatePortRates("a", "p", "", nil, "b", "p", "", nil)
	if errMsg != "" {
		t.Fatalf("both unknown rates blocked: %s", errMsg)
	}
}

func TestAuditManualConfirmExactErrors(t *testing.T) {
	errMsg := "源端接口不支持 100G 速率模块 [M]"
	if matchManualConfirm(parseManualConfirmedNotes("[人工确认] 100G"), errMsg) {
		t.Fatal("short old remark confirmed a new mismatch")
	}
	if !matchManualConfirm(parseManualConfirmedNotes("[人工确认] 其他错误；"+errMsg), errMsg) {
		t.Fatal("exact joined error must remain confirmed")
	}
}

func TestAuditRequestCannotUpgradeUnboundStoredConfirmation(t *testing.T) {
	db, pid, ls, _, _ := auditLinkEnv(t)
	originalLength := 7.0
	links, err := ls.CreateLinks(pid, []CreateLinkInput{{SrcInterfaceID: "pa", DstInterfaceID: "pb", PartCategory: "dac", FiberType: "100G DAC", CableLength: &originalLength, ForceOverride: true}})
	if err != nil || len(links) != 1 {
		t.Fatalf("confirmed fixture: %v %v", links, err)
	}
	link := links[0]
	if _, err := db.Exec("DELETE FROM link_media_confirmations WHERE link_id=?", link.ID); err != nil {
		t.Fatal(err)
	}
	targetLength := 11.0
	for _, stored := range []string{"[人工确认]", "[人工确认] 旧错误", "[人工确认] RJ45", strings.Split(link.Remark, "；")[0]} {
		t.Run(stored, func(t *testing.T) {
			if _, err := db.Exec("UPDATE project_links SET remark=?, cable_length=? WHERE id=?", stored, originalLength, link.ID); err != nil {
				t.Fatal(err)
			}
			_, err := ls.UpdateLink(pid, link.ID, CreateLinkInput{PartCategory: link.PartCategory, FiberType: link.FiberType, CableLength: &targetLength, Remark: link.Remark})
			if err == nil {
				t.Fatal("request supplied exact errors upgraded an unbound stored confirmation without force")
			}
			var remark string
			var length float64
			if err := db.QueryRow("SELECT remark, cable_length FROM project_links WHERE id=?", link.ID).Scan(&remark, &length); err != nil || remark != stored || length != originalLength {
				t.Fatalf("rejected confirmation update leaked: remark=%q length=%g err=%v", remark, length, err)
			}
		})
	}
	// Only an explicit force update may establish the complete stored confirmation.
	request := CreateLinkInput{PartCategory: link.PartCategory, FiberType: link.FiberType, CableLength: &originalLength, Remark: link.Remark, ForceOverride: true}
	if _, err := ls.UpdateLink(pid, link.ID, request); err != nil {
		t.Fatalf("explicitly confirm current errors: %v", err)
	}
	request.ForceOverride = false
	request.CableLength = &targetLength
	if _, err := ls.UpdateLink(pid, link.ID, request); err != nil {
		t.Fatalf("non-media edit after explicit stored confirmation: %v", err)
	}
}

func TestAuditUpdateLinkOldConfirmationDoesNotAuthorizeNewError(t *testing.T) {
	db, pid, ls, _, _ := auditLinkEnv(t)
	l := auditCreateLink(t, ls, pid)
	if _, err := db.Exec("UPDATE project_links SET part_category='dac',fiber_type='QSFP28高速电缆(DAC)',remark='[人工确认] 旧错误' WHERE id=?", l.ID); err != nil {
		t.Fatal(err)
	}
	_, err := ls.UpdateLink(pid, l.ID, CreateLinkInput{PartCategory: "dac", FiberType: "QSFP28高速电缆(DAC)", Remark: "[人工确认] 旧错误"})
	if err == nil {
		t.Fatal("unrelated legacy confirmation bypassed current RJ45/DAC error")
	}
}

func TestAuditRackBatchShrinkRollsBack(t *testing.T) {
	db, pid, _, rs, _ := auditLinkEnv(t)
	if _, err := rs.ListRacks(pid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE project_devices SET u_start=40 WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.BatchUpdateTotalU(pid, 24); err == nil {
		t.Fatal("batch shrink overflow was accepted")
	}
	if got, err := GetProjectDefaultRackU(db); err != nil || got != 42 {
		t.Fatalf("default changed after rejection: %d %v", got, err)
	}
	var min int
	if err := db.QueryRow("SELECT MIN(total_u) FROM project_cabinets").Scan(&min); err != nil || min != 42 {
		t.Fatalf("cabinet update leaked: %d %v", min, err)
	}
}

func TestAuditDefaultRackUAndFirstHealthCheck(t *testing.T) {
	db, pid, _, _, hs := auditLinkEnv(t)
	if _, err := db.Exec("INSERT INTO project_meta(key,value) VALUES('settings_default_rack_u','24') ON CONFLICT(key) DO UPDATE SET value='24'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE project_devices SET u_start=30 WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	conflicts, err := ComputeDeviceUConflicts(db)
	if err != nil || conflicts["a"] == "" {
		t.Fatalf("unmaterialized rack ignored configured 24U: %v %v", conflicts, err)
	}
	first, err := hs.RunHealthCheck(pid)
	if err != nil {
		t.Fatal(err)
	}
	second, err := hs.RunHealthCheck(pid)
	if err != nil {
		t.Fatal(err)
	}
	count := func(s *model.HealthCheckSummary) int {
		n := 0
		for _, i := range s.Issues {
			if i.RuleID == "R-01" {
				n++
			}
		}
		return n
	}
	if count(first) == 0 || count(first) != count(second) {
		t.Fatalf("first/second R01 differ: %d/%d", count(first), count(second))
	}
}

func TestAuditRackCapacityAffectsPassed(t *testing.T) {
	racks := []model.ProjectCabinet{{ID: "r", Room: "room", Cabinet: "A", TotalPowerW: 6000, MaxPowerW: 5000, TotalWeightKg: 900, MaxWeightKg: 800}}
	s := EvaluateHealthCheck(nil, nil, nil, racks, nil, nil)
	if s.Passed || s.ErrorCount != 2 {
		t.Fatalf("capacity overload ignored: %+v", s)
	}
}

func TestAuditR04BoundRegionAndIndependentFindings(t *testing.T) {
	settings := &model.ProjectSettings{Regions: []string{"R1", "R2"}, Rooms: []model.ProjectRoomItem{{Name: "room", Region: "R1"}}}
	for _, d := range []model.ProjectDevice{{ID: "d", Hostname: "d", Region: "R2", Room: "room"}, {ID: "d", Hostname: "d", Region: "missing", Room: "missing"}} {
		s := EvaluateHealthCheck(settings, []model.ProjectDevice{d}, nil, nil, nil, nil)
		count := 0
		for _, i := range s.Issues {
			if i.RuleID == "R-04" {
				count++
			}
		}
		want := 1
		if d.Region == "missing" {
			want = 2
		}
		if count != want {
			t.Errorf("device=%+v R04=%d want=%d", d, count, want)
		}
	}
}

func TestAuditR09AggregatesDistinctCauses(t *testing.T) {
	l := model.ProjectLink{ID: "l", PartCategory: "optic_fiber", SrcConnector: "SFP+", DstConnector: "SFP+", SrcPortRate: "10G", DstPortRate: "25G", SrcOpticType: "40G-module", DstOpticType: "100G-module"}
	optics := map[string]model.OpticModuleDict{"40G-module": {Model: "40G-module", Rate: "40G", InteropGroup: "40"}, "100G-module": {Model: "100G-module", Rate: "100G", InteropGroup: "100"}}
	s := EvaluateHealthCheck(nil, nil, []model.ProjectLink{l}, nil, optics, nil)
	count := 0
	for _, i := range s.Issues {
		if i.RuleID == "R-09" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("one link emitted %d duplicate R09 findings: %+v", count, s.Issues)
	}
	l = model.ProjectLink{ID: "blank", PartCategory: "dac"}
	s = EvaluateHealthCheck(nil, nil, []model.ProjectLink{l}, nil, nil, nil)
	found := false
	for _, i := range s.Issues {
		if i.RuleID == "R-09" && i.Severity == "error" {
			found = true
		}
	}
	if found {
		t.Fatal("unknown endpoint rates cannot prove an R09 mismatch")
	}
}

func TestAuditProcurementSeparatesUHeightAndRetiredCards(t *testing.T) {
	devices := []model.ProjectDevice{{Model: "M", UHeight: 1, Status: "new"}, {Model: "M", UHeight: 2, Status: "reused"}, {Model: "retired", Status: "retired", ChassisCards: []model.DeviceChassisCard{{CardModel: "C"}}}}
	devices = append(devices, model.ProjectDevice{Model: "unknown", Status: "invalid", ChassisCards: []model.DeviceChassisCard{{CardModel: "unknown"}}})
	devs, _, cards, totalDevices, totalCards := BuildProcurementSummary(devices)
	if totalDevices != 2 || totalCards != 0 {
		t.Errorf("inactive devices/cards leaked into purchase total: %d/%d", totalDevices, totalCards)
	}
	if len(devs) != 3 {
		t.Errorf("same-model different-U merged: %+v", devs)
	}
	if len(cards) != 1 || cards[0].NewCount != 0 {
		t.Fatalf("retired linecard counted as new purchase: %+v", cards)
	}
}

func TestAuditBatchLengthRollbackAndAffectedCount(t *testing.T) {
	db, pid, ls, _, _ := auditLinkEnv(t)
	l := auditCreateLink(t, ls, pid)
	if _, err := db.Exec("CREATE TRIGGER ignore_audit_length BEFORE UPDATE OF cable_length ON project_links BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	length := 11.0
	n, err := ls.ApplyBatchLength(pid, model.BatchLengthFilter{Dimension: "link_ids", LinkIDs: []string{l.ID}, TargetLength: &length})
	if err == nil || n != 0 {
		t.Fatalf("ignored write reported success count=%d err=%v", n, err)
	}
	var got float64
	if err := db.QueryRow("SELECT cable_length FROM project_links WHERE id=?", l.ID).Scan(&got); err != nil || got != 7 {
		t.Fatalf("length changed: %v %v", got, err)
	}
	if !strings.Contains(err.Error(), "更新") {
		t.Fatalf("unexpected failure: %v", err)
	}
}

func TestAuditRecommendMediaUsesActualRate(t *testing.T) {
	optics, fibers := loadTestMediaDicts(t)
	spec := model.InterfaceTypeDict{DefaultRate: "10G", AllowedParts: []model.AllowedPartOption{{PartCategory: "optic_fiber", Rate: "10G", OpticModels: []string{"10G-SFP+-SR (多模)"}, CableTypes: []string{"LC-LC OM3多模双芯光纤"}}}}
	src, dst, _ := RecommendLinkMediaPair("optic_fiber", "25G", "SFP28", "SFP28", false, spec, spec, optics, fibers)
	for _, name := range []string{src, dst} {
		om, ok := lookupOpticDict(optics, name)
		if !ok || om.Rate != "25G" {
			t.Fatalf("actual 25G port recommended %q (%+v)", name, om)
		}
	}
	fibers = map[string]model.FiberTypeDict{"40G DirectAttach": {Name: "40G DirectAttach", FiberMode: "DAC"}}
	_, _, cable := RecommendLinkMediaPair("dac", "40G", "QSFP28", "QSFP28", false, model.InterfaceTypeDict{}, model.InterfaceTypeDict{}, nil, fibers)
	if cable != "40G DirectAttach" {
		t.Fatalf("actual 40G port recommended incompatible fallback cable %q", cable)
	}
}

func TestAuditUnknownRatesCanCreateLink(t *testing.T) {
	db, pid, ls, _, _ := auditLinkEnv(t)
	if _, err := db.Exec("UPDATE device_interfaces SET port_rate='', supported_rates_json='[]'"); err != nil {
		t.Fatal(err)
	}
	auditCreateLink(t, ls, pid)
}

func TestAuditDedicatedStackRateIsNotConnectorEthernetRate(t *testing.T) {
	res := ValidateLinkMedia(LinkMediaContext{PartCategory: "stack_cable", FiberType: "SFP+专用堆叠电缆", SrcConnector: "SFP+", DstConnector: "SFP+", SrcPortRate: "12G", DstPortRate: "12G", SrcSupportedRates: []string{"12G"}, DstSupportedRates: []string{"12G"}}, nil, nil)
	if len(res.Errors) > 0 {
		t.Fatalf("dedicated 12G stack cable rejected: %v", res.Errors)
	}
}

func TestAuditLiveLocationsOverrideStaleLinkSpace(t *testing.T) {
	db, pid, ls, _, _ := auditLinkEnv(t)
	l := auditCreateLink(t, ls, pid)
	if _, err := db.Exec("UPDATE project_devices SET region='' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE project_links SET space_type='intra_cabinet', is_cross_room='否', is_cross_cabinet='否' WHERE id=?", l.ID); err != nil {
		t.Fatal(err)
	}
	links, err := ls.ListLinks(pid)
	if err != nil || len(links) != 1 || links[0].SpaceType != "cross_room" || links[0].IsCrossRoom != "是" || links[0].IsCrossCabinet != "否" {
		t.Fatalf("stale materialized classification won over live locations: %+v %v", links, err)
	}
	length := 9.0
	n, err := ls.ApplyBatchLength(pid, model.BatchLengthFilter{Dimension: "space_type", SpaceType: "cross_room", TargetLength: &length})
	if err != nil || n != 1 {
		t.Fatalf("batch filter ignored live classification: %d %v", n, err)
	}
}

func TestAuditOnlyDefaultURespectsCustomizedRacks(t *testing.T) {
	db, pid, _, racks, _ := auditLinkEnv(t)
	if _, err := db.Exec("UPDATE project_devices SET u_start=20 WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE project_devices SET u_start=40 WHERE id='b'"); err != nil {
		t.Fatal(err)
	}
	custom, err := racks.CreateCabinet(pid, model.CreateCabinetRequest{Region: "R", Room: "room", Cabinet: "b", TotalU: 48})
	if err != nil {
		t.Fatal(err)
	}
	n, err := racks.BatchUpdateTotalU(pid, 24, true)
	if err != nil || n != 1 {
		t.Fatalf("default selection/guard included custom cabinet or missed materialization: %d %v", n, err)
	}
	var height int
	if err := db.QueryRow("SELECT total_u FROM project_cabinets WHERE id=?", custom.ID).Scan(&height); err != nil || height != 48 {
		t.Fatalf("custom cabinet changed: %d %v", height, err)
	}
}

func TestAuditForceLegacyMarkerRemainsUnbound(t *testing.T) {
	_, pid, ls, _, _ := auditLinkEnv(t)
	l := auditCreateLink(t, ls, pid)
	got, err := ls.UpdateLink(pid, l.ID, CreateLinkInput{PartCategory: "dac", FiberType: "100G DAC", Remark: "[人工确认] 旧错误", ForceOverride: true})
	if err != nil {
		t.Fatal(err)
	}
	notes := parseManualConfirmedNotes(got.Remark)
	res := ValidateLinkMedia(LinkMediaContext{PartCategory: "dac", FiberType: got.FiberType, SrcConnector: got.SrcConnector, DstConnector: got.DstConnector, SrcPortRate: got.SrcPortRate, DstPortRate: got.DstPortRate}, nil, nil)
	if len(res.Errors) == 0 {
		t.Fatal("fixture did not produce media errors")
	}
	for _, msg := range res.Errors {
		if matchManualConfirm(notes, msg) {
			t.Fatalf("legacy marker confirmed unrelated current error %q: %s", msg, got.Remark)
		}
	}
}

func TestAuditBatchMultiAttributeChecksAffectedRows(t *testing.T) {
	db, pid, ls, _, _ := auditLinkEnv(t)
	l := auditCreateLink(t, ls, pid)
	if _, err := db.Exec("CREATE TRIGGER ignore_audit_update BEFORE UPDATE OF cable_length ON project_links BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	length := 9.0
	n, _, err := ls.ApplyBatchLinkUpdate(pid, model.BatchLinkUpdateRequest{BatchLengthFilter: model.BatchLengthFilter{Dimension: "link_ids", LinkIDs: []string{l.ID}, TargetLength: &length}, UpdateLength: true, UpdateUsage: true, TargetUsage: "mgmt"})
	if err == nil || n != 0 {
		t.Fatalf("ignored multi-attribute write reported success: %d %v", n, err)
	}
	var usage string
	if err := db.QueryRow("SELECT link_usage FROM project_links WHERE id=?", l.ID).Scan(&usage); err != nil || usage != "normal" {
		t.Fatalf("partial update escaped transaction: %s %v", usage, err)
	}
}

func TestAuditBatchLengthFailureRollsBackEarlierWrites(t *testing.T) {
	db, pid, ls, _, _ := auditLinkEnv(t)
	first := auditCreateLink(t, ls, pid)
	for _, device := range []string{"a", "b"} {
		if _, err := db.Exec("INSERT INTO device_interfaces(id,device_id,port_name,port_index,connector,port_rate) VALUES(?,?,'p2',2,'RJ45','1G')", "p2"+device, device); err != nil {
			t.Fatal(err)
		}
	}
	old := 8.0
	second, err := ls.CreateLinks(pid, []CreateLinkInput{{SrcInterfaceID: "p2a", DstInterfaceID: "p2b", PartCategory: "rj45_cable", FiberType: "Cat6", CableLength: &old}})
	if err != nil || len(second) != 1 {
		t.Fatalf("second link: %v %v", second, err)
	}
	if _, err := db.Exec("CREATE TRIGGER fail_second_length BEFORE UPDATE OF cable_length ON project_links WHEN OLD.src_interface_id='p2a' BEGIN SELECT RAISE(ABORT,'audit second write failure'); END"); err != nil {
		t.Fatal(err)
	}
	target := 15.0
	n, err := ls.ApplyBatchLength(pid, model.BatchLengthFilter{Dimension: "link_ids", LinkIDs: []string{first.ID, second[0].ID}, TargetLength: &target})
	if err == nil || n != 0 {
		t.Fatalf("failed batch returned success: %d %v", n, err)
	}
	for _, tc := range []struct {
		id   string
		want float64
	}{{first.ID, 7}, {second[0].ID, 8}} {
		var got float64
		if err := db.QueryRow("SELECT cable_length FROM project_links WHERE id=?", tc.id).Scan(&got); err != nil || got != tc.want {
			t.Errorf("rollback link %s: got=%g want=%g err=%v", tc.id, got, tc.want, err)
		}
	}
}

func TestAuditRackPlacementParametersAreNotOccupancyConflicts(t *testing.T) {
	db, _, _, _, _ := auditLinkEnv(t)
	one, zero, negative, two, five, fortyTwo := 1, 0, -1, 2, 5, 42
	for _, tc := range []struct {
		name, room, cabinet     string
		start                   *int
		height                  int
		wantError, wantConflict bool
	}{
		{"start_below_one", "room", "a", &zero, 1, true, false},
		{"negative_start", "room", "a", &negative, 1, true, false},
		{"zero_height", "room", "a", &one, 0, true, false},
		{"negative_height", "room", "a", &one, -1, true, false},
		{"exceeds_capacity", "room", "a", &fortyTwo, 2, true, false},
		{"height_overflows_integer", "room", "a", &two, int(^uint(0) >> 1), true, false},
		{"missing_room", "", "a", &one, 1, true, false},
		{"missing_cabinet", "room", "", &one, 1, true, false},
		{"not_placed", "", "", nil, 1, false, false},
		{"actual_overlap", "room", "a", &one, 1, false, true},
		{"available_slot", "room", "a", &five, 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			conflict, detail, err := EnsureCabinetAndValidateUTx(tx, "b", "R", tc.room, tc.cabinet, tc.start, tc.height)
			if (err != nil) != tc.wantError || conflict != tc.wantConflict {
				t.Fatalf("classification conflict=%v detail=%q err=%v; want parameterError=%v occupancyConflict=%v", conflict, detail, err, tc.wantError, tc.wantConflict)
			}
			var occupancyError *ErrDeviceUConflict
			if tc.wantError && errors.As(err, &occupancyError) {
				t.Fatal("invalid placement must be an ordinary parameter error")
			}
			if tc.wantConflict && detail == "" {
				t.Fatal("overlap must include conflict detail")
			}
		})
	}
}

func TestAuditRackCapacityRuleToggleAndBoundary(t *testing.T) {
	racks := []model.ProjectCabinet{{ID: "r", TotalPowerW: 6000, MaxPowerW: 5000, TotalWeightKg: 900, MaxWeightKg: 800}}
	s := EvaluateHealthCheck(&model.ProjectSettings{HealthDisabledRules: []string{"R-22", "R-23"}}, nil, nil, racks, nil, nil)
	if !s.Passed || s.ErrorCount != 0 {
		t.Fatalf("disabled capacity rules still blocked: %+v", s)
	}
	racks[0].TotalPowerW = racks[0].MaxPowerW
	racks[0].TotalWeightKg = racks[0].MaxWeightKg
	s = EvaluateHealthCheck(nil, nil, nil, racks, nil, nil)
	if !s.Passed || s.ErrorCount != 0 {
		t.Fatalf("exact capacity should fit: %+v", s)
	}
}

func TestAuditManualConfirmationCannotMoveEndpoints(t *testing.T) {
	db, pid, ls, _, _ := auditLinkEnv(t)
	links, err := ls.CreateLinks(pid, []CreateLinkInput{{SrcInterfaceID: "pa", DstInterfaceID: "pb", PartCategory: "dac", FiberType: "custom DAC", ForceOverride: true}})
	if err != nil || len(links) != 1 {
		t.Fatalf("force fixture: %v %v", links, err)
	}
	if _, err := db.Exec("INSERT INTO device_interfaces(id,device_id,port_name,connector,port_rate) VALUES('replacement','a','p2','RJ45','1G')"); err != nil {
		t.Fatal(err)
	}
	_, err = ls.UpdateLink(pid, links[0].ID, CreateLinkInput{SrcInterfaceID: "replacement", PartCategory: "dac", FiberType: "custom DAC", Remark: links[0].Remark})
	if err == nil {
		t.Fatal("manual confirmation for old endpoints silently authorized reassignment")
	}
	var source string
	if err := db.QueryRow("SELECT src_interface_id FROM project_links WHERE id=?", links[0].ID).Scan(&source); err != nil || source != "pa" {
		t.Fatalf("rejected endpoint reassignment leaked: %s %v", source, err)
	}
}
