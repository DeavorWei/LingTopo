package service

import (
	"path/filepath"
	"testing"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func TestEvaluateHealthCheck_RulesAndDisableToggle(t *testing.T) {
	gdb, err := database.OpenGlobalDB(filepath.Join(t.TempDir(), "global.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer gdb.Close()
	dc := NewDeviceCenterService(gdb)
	opticMap, fiberMap, _ := dc.GetMediaDicts()

	u1 := 1
	settings := &model.ProjectSettings{
		Regions:       []string{"核心区"},
		Rooms:         []model.ProjectRoomItem{{Name: "1F机房", Region: "核心区"}},
		HostnameRegex: `^[A-Z]+-\d+$`,
	}

	devices := []model.ProjectDevice{
		{
			ID: "d1", Hostname: "SW-01", Category: "Switch", FormFactor: "fixed",
			Region: "核心区", Room: "1F机房", Cabinet: "A01", UStart: &u1, UHeight: 1,
			ChassisReady: true, OnCanvas: true, TotalPorts: 2, UsedPorts: 2, UConflict: true, UConflictDetail: "U位重叠",
		},
		{
			ID: "d2", Hostname: "bad_host", Category: "Switch", FormFactor: "chassis",
			Region: "核心区", Room: "未登记机房", Cabinet: "", UStart: nil, UHeight: 8,
			ChassisReady: false, OnCanvas: false, TotalPorts: 2, UsedPorts: 0,
		},
		{
			ID: "d3", Hostname: "SW-03", Category: "Switch", FormFactor: "fixed",
			Region: "核心区", Room: "1F机房", Cabinet: "A02", UStart: &u1, UHeight: 1,
			ChassisReady: true, OnCanvas: false, TotalPorts: 4, UsedPorts: 1,
		},
	}

	links := []model.ProjectLink{
		{
			ID: "l1", SrcDeviceID: "d1", DstDeviceID: "d3",
			SrcHostname: "SW-01", SrcPortName: "100GE1/0/1", SrcConnector: "QSFP28", SrcPortRate: "100G",
			DstHostname: "SW-03", DstPortName: "100GE1/0/1", DstConnector: "QSFP28", DstPortRate: "40G",
			PartCategory: "optic_fiber", SrcOpticType: "100G-QSFP28-SR4 (MPO多模)", DstOpticType: "",
			FiberType: "LC-LC OS2单模双芯光纤", CableLength: nil, LinkUsage: "normal",
			SpaceType: "unknown", MediaWarning: "跨机房短距告警",
		},
	}

	summary := EvaluateHealthCheck(settings, devices, links, nil, opticMap, fiberMap)
	hasRule := func(id string) bool {
		for _, iss := range summary.Issues {
			if iss.RuleID == id {
				return true
			}
		}
		return false
	}

	for _, want := range []string{"R-01", "R-02", "R-03", "R-04", "R-05", "R-06", "R-07", "R-08", "R-09", "R-10", "R-15", "R-17", "R-18", "R-19"} {
		if !hasRule(want) {
			t.Errorf("expected health rule %s to trigger, issues=%+v", want, summary.Issues)
		}
	}
	r05Checked := false
	for _, iss := range summary.Issues {
		if iss.RuleID != "R-05" {
			continue
		}
		r05Checked = true
		if iss.FixAction != "filter_missing_length" || iss.FixLabel != "查看缺线长" {
			t.Fatalf("R-05 must navigate to the missing-length link filter, got %+v", iss)
		}
	}
	if !r05Checked {
		t.Fatal("expected an R-05 issue to verify its fix action")
	}
	if summary.Passed || summary.ErrorCount == 0 {
		t.Fatalf("expected health check not passed when errors exist")
	}

	// Disable R-01 and R-02 and verify they are filtered out
	settings.HealthDisabledRules = []string{"R-01", "R-02"}
	summary2 := EvaluateHealthCheck(settings, devices, links, nil, opticMap, fiberMap)
	for _, iss := range summary2.Issues {
		if iss.RuleID == "R-01" || iss.RuleID == "R-02" {
			t.Fatalf("disabled rule %s should not appear", iss.RuleID)
		}
	}
}
