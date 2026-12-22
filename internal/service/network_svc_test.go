package service

import (
	"bytes"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func setupNetworkTestEnv(t *testing.T) (*database.ProjectDBManager, *ProjectService, *DeviceService, *LinkService, *NetworkService, string) {
	t.Helper()
	dir := t.TempDir()
	gdb, err := database.OpenGlobalDB(filepath.Join(dir, "global.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gdb.Close() })
	projDir := filepath.Join(dir, "projects")
	if err := os.MkdirAll(projDir, 0755); err != nil {
		t.Fatal(err)
	}
	mgr := database.NewProjectDBManager(gdb, projDir)
	t.Cleanup(func() { _ = mgr.CloseAll() })
	dc := NewDeviceCenterService(gdb)
	ps := NewProjectService(gdb, mgr, dc, projDir)
	ds := NewDeviceService(mgr, dc)
	ls := NewLinkService(mgr, dc)
	ns := NewNetworkService(mgr)
	proj, err := ps.CreateProject(&model.ProjectRegistry{Name: "L2L3-Test"})
	if err != nil {
		t.Fatal(err)
	}
	return mgr, ps, ds, ls, ns, proj.ID
}

func TestVLANExprParserAndFormatter(t *testing.T) {
	ids, all, err := ParseVLANListExpr("10, 20, 100-103, 20")
	if err != nil || all || len(ids) != 6 {
		t.Fatalf("unexpected parse result: ids=%v all=%v err=%v", ids, all, err)
	}
	formatted := FormatVLANListExpr(ids)
	if formatted != "10,20,100-103" {
		t.Fatalf("unexpected format: %s", formatted)
	}
	if _, isAll, err := ParseVLANListExpr("all"); err != nil || !isAll {
		t.Fatalf("expected all=true, got %v err=%v", isAll, err)
	}
	if _, _, err := ParseVLANListExpr("0,4095"); err == nil {
		t.Fatalf("expected error for out-of-range VLANs")
	}
}

func TestNetworkIPAMVLSMAndConflictRules(t *testing.T) {
	_, _, _, _, ns, pid := setupNetworkTestEnv(t)

	// Protect default VRF
	if err := ns.DeleteVRF(pid, model.DefaultVRFId); err == nil {
		t.Fatalf("expected default VRF deletion to be blocked")
	}
	vrf, err := ns.CreateVRF(pid, model.ProjectVRF{Name: "VRF_PROD", DisplayName: "生产网"})
	if err != nil {
		t.Fatal(err)
	}

	// Container prefix + VLSM split
	parent, err := ns.CreatePrefix(pid, model.ProjectIPPrefix{
		VRFId: vrf.ID, CIDR: "10.10.0.0/22", NodeType: "container", Name: "生产聚合段",
	})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := ns.PreviewSplitPrefix(pid, parent.ID, model.PrefixSplitRequest{
		Mode: "vlsm",
		Demands: []model.PrefixSplitDemandItem{
			{Name: "办公", NeededHosts: 200, NodeType: "subnet"},
			{Name: "无线", NeededHosts: 100, NodeType: "subnet"},
		},
	})
	if err != nil || len(preview.Items) != 2 {
		t.Fatalf("VLSM preview failed: %+v err=%v", preview, err)
	}
	children, err := ns.CommitSplitPrefix(pid, parent.ID, model.PrefixSplitRequest{
		Mode: "vlsm",
		Demands: []model.PrefixSplitDemandItem{
			{Name: "办公", NeededHosts: 200, NodeType: "subnet"},
			{Name: "无线", NeededHosts: 100, NodeType: "subnet"},
		},
	})
	if err != nil || len(children) != 2 {
		t.Fatalf("VLSM commit failed: %v", err)
	}

	// Overlap check
	if _, err := ns.CreatePrefix(pid, model.ProjectIPPrefix{
		VRFId: vrf.ID, CIDR: children[0].CIDR, NodeType: "subnet", Name: "重叠测试",
	}); err == nil {
		t.Fatalf("expected overlap error")
	}

	// Free gap detector
	p := netip.MustParsePrefix("10.20.0.0/22")
	gaps := ComputeFreeGapsV4(p, []netip.Prefix{netip.MustParsePrefix("10.20.0.0/24")})
	if len(gaps) == 0 {
		t.Fatalf("expected free gaps")
	}

	// IP uniqueness + same-VRF duplicate rejection
	_, err = ns.CreateIPAddress(pid, model.ProjectIPAddress{VRFId: vrf.ID, IPAddr: "10.10.0.10", PrefixLen: 24, Role: "host"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ns.CreateIPAddress(pid, model.ProjectIPAddress{VRFId: vrf.ID, IPAddr: "10.10.0.10", PrefixLen: 24, Role: "host"}); err == nil {
		t.Fatalf("expected duplicate IP conflict error")
	}

	// Cross-VRF same IP allowed
	if _, err := ns.CreateIPAddress(pid, model.ProjectIPAddress{VRFId: model.DefaultVRFId, IPAddr: "10.10.0.10", PrefixLen: 24, Role: "host"}); err != nil {
		t.Fatalf("cross-VRF same IP should be allowed: %v", err)
	}

	// Excel template & round-trip preview/commit
	tplBytes, _, err := ns.GenerateNetworkImportTemplate()
	if err != nil || len(tplBytes) == 0 {
		t.Fatalf("template export failed: %v", err)
	}
	exPrev, err := ns.PreviewNetworkExcelImport(bytes.NewReader(tplBytes))
	if err != nil || !exPrev.CanImport {
		t.Fatalf("template preview failed: %+v err=%v", exPrev, err)
	}
	exRes, err := ns.CommitNetworkExcelImport(pid, bytes.NewReader(tplBytes))
	if err != nil || exRes.CreatedVLANs == 0 || exRes.CreatedPrefixes == 0 {
		t.Fatalf("template commit failed: %+v err=%v", exRes, err)
	}
}

func TestHealthAndLLDSheets11To13(t *testing.T) {
	mgr, ps, ds, ls, ns, pid := setupNetworkTestEnv(t)
	_, err := ns.CreateVLAN(pid, model.ProjectVLAN{VLANID: 100, Name: "VLAN_100", VRFId: model.DefaultVRFId, Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ns.CreatePrefix(pid, model.ProjectIPPrefix{VRFId: model.DefaultVRFId, CIDR: "10.100.0.0/24", NodeType: "subnet", Name: "Sub100", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}

	hs := NewHealthService(mgr, nil, ps, ds, ls, NewRackService(mgr))
	hs.SetNetworkService(ns)
	report, err := hs.RunHealthCheck(pid)
	if err != nil {
		t.Fatal(err)
	}
	foundR31 := false
	for _, iss := range report.Issues {
		if iss.RuleID == "R-31" {
			foundR31 = true
		}
	}
	if !foundR31 {
		t.Fatalf("expected R-31 warning for subnet without gateway, got %+v", report.Issues)
	}

	lld := NewLLDExportService(ps, ds, ls, NewRackService(mgr), nil)
	lld.SetNetworkService(ns)
	data, _, err := lld.GenerateLLDWorkbook(pid, LLDExportOptions{IncludeHealthSheet: true})
	if err != nil || len(data) == 0 {
		t.Fatalf("LLD export with L2/L3 sheets failed: %v", err)
	}
}
