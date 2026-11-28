package service

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func setupPhase4Env(t *testing.T) (
	*config.AppConfig,
	*DeviceCenterService,
	*ProjectService,
	*DeviceService,
	*RackService,
	*LinkService,
	*HealthService,
	*BackupService,
) {
	t.Helper()
	cfg, err := config.InitDataDirs(filepath.Join(t.TempDir(), "lingTopoData"), "127.0.0.1", 0, true, 10)
	if err != nil {
		t.Fatal(err)
	}
	gdb, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gdb.Close() })

	projMgr := database.NewProjectDBManager(gdb, cfg.ProjectsDir)
	t.Cleanup(func() { projMgr.CloseAll() })

	dc := NewDeviceCenterService(gdb)
	projSvc := NewProjectService(gdb, projMgr, dc, cfg.ProjectsDir)
	devSvc := NewDeviceService(projMgr, dc)
	rackSvc := NewRackService(projMgr)
	linkSvc := NewLinkService(projMgr, dc)
	healthSvc := NewHealthService(projMgr, dc, projSvc, devSvc, linkSvc, rackSvc)
	backupSvc := NewBackupService(gdb, projMgr, cfg.BackupsDir)
	return cfg, dc, projSvc, devSvc, rackSvc, linkSvc, healthSvc, backupSvc
}

func TestPhase4_B7_AliasesAndC4_PackAndSpecParser(t *testing.T) {
	_, dc, _, _, _, _, _, _ := setupPhase4Env(t)

	// B7: Seeded multi-vendor port aliases + custom CRUD + builtin guard
	aliases, err := dc.ListPortAliases()
	if err != nil || len(aliases) < 20 {
		t.Fatalf("expected seeded port aliases >= 20, got %d err=%v", len(aliases), err)
	}
	if err := dc.DeletePortAlias("XGigabitEthernet"); err == nil {
		t.Fatalf("expected builtin alias deletion to be rejected")
	}

	// Verify multi-vendor canonical matching (including short Cisco aliases without breaking 'eth')
	if got := canonicalizePortAliasWithRules("te1/0/1", aliases); got != "10ge1/0/1" {
		t.Fatalf("expected te1/0/1 -> 10ge1/0/1, got %s", got)
	}
	if got := canonicalizePortAliasWithRules("ten-gigabitethernet1/0/2", aliases); got != "10ge1/0/2" {
		t.Fatalf("expected Ten-GigabitEthernet1/0/2 -> 10ge1/0/2, got %s", got)
	}
	if got := canonicalizePortAliasWithRules("tfgigabitethernet1/0/3", aliases); got != "25ge1/0/3" {
		t.Fatalf("expected TFGigabitEthernet1/0/3 -> 25ge1/0/3, got %s", got)
	}
	if got := canonicalizePortAliasWithRules("eth", aliases); got != "eth" {
		t.Fatalf("expected eth to remain eth, got %s", got)
	}

	dev := &planDeviceRecord{ID: "d1", Hostname: "SW1", Model: "M1"}
	ports := []*planInterfaceRecord{
		{ID: "p1", PortName: "10GE1/0/1"},
		{ID: "p2", PortName: "25GE1/0/3"},
		{ID: "p3", PortName: "ETH"},
	}
	if matched, err := matchDeviceInterfaceWithAliases(dev, ports, "Te1/0/1", aliases); err != nil || matched.ID != "p1" {
		t.Fatalf("expected Cisco alias Te1/0/1 to match 10GE1/0/1, got %v err=%v", matched, err)
	}
	if matched, err := matchDeviceInterfaceWithAliases(dev, ports, "TFGigabitEthernet1/0/3", aliases); err != nil || matched.ID != "p2" {
		t.Fatalf("expected Ruijie alias TFGigabitEthernet1/0/3 to match 25GE1/0/3, got %v err=%v", matched, err)
	}

	// Custom alias CRUD
	if _, err := dc.SavePortAlias(&model.PortAliasDict{Alias: "FiftyGigE", Canonical: "50GE", Vendor: "Custom"}); err != nil {
		t.Fatalf("SavePortAlias failed: %v", err)
	}

	// C4: Spec-text quick port group parser
	groups, warns, err := dc.ParseSpecTextToPortGroups("48×10GE SFP+ + 6×40/100GE QSFP28 + 1×ETH + 1×Console")
	if err != nil {
		t.Fatalf("ParseSpecTextToPortGroups failed: %v", err)
	}
	if len(groups) != 4 {
		t.Fatalf("expected 4 parsed port groups, got %d (warns=%v)", len(groups), warns)
	}
	if groups[0].Count != 48 || groups[0].InterfaceSpecCode != "OPTIC_SFP_PLUS_10G" {
		t.Fatalf("unexpected group[0]: %+v", groups[0])
	}
	if groups[1].Count != 6 || groups[1].InterfaceSpecCode != "OPTIC_QSFP28_40_100G" {
		t.Fatalf("unexpected group[1]: %+v", groups[1])
	}

	// Create custom template & export pack -> import into a second clean global.db
	customTpl, err := dc.CreateTemplate(&model.DeviceTemplate{
		Vendor: "Custom", Category: "Switch", FormFactor: "fixed",
		Model: "Custom-Spec-48X6C", UHeight: 1, PortGroups: groups,
	})
	if err != nil || customTpl.TotalPorts != 56 {
		t.Fatalf("CreateTemplate from spec failed: tpl=%+v err=%v", customTpl, err)
	}

	pack, err := dc.ExportDeviceCenterPack(false)
	if err != nil {
		t.Fatalf("ExportDeviceCenterPack failed: %v", err)
	}
	if len(pack.Templates) != 1 || len(pack.PortAliases) != 1 {
		t.Fatalf("expected 1 custom template and 1 custom alias in pack, got tpls=%d aliases=%d", len(pack.Templates), len(pack.PortAliases))
	}

	// Import into fresh global DB
	_, dc2, _, _, _, _, _, _ := setupPhase4Env(t)
	impRes, err := dc2.ImportDeviceCenterPack(pack, false)
	if err != nil {
		t.Fatalf("ImportDeviceCenterPack failed: %v", err)
	}
	if impRes.ImportedTemplates != 1 || impRes.ImportedAliases != 1 {
		t.Fatalf("unexpected import result: %+v", impRes)
	}
	if err := dc.DeletePortAlias("FiftyGigE"); err != nil {
		t.Fatalf("DeletePortAlias failed: %v", err)
	}
}

func TestPhase4_B3_B4_B5_B6_B8_B9_EndToEnd(t *testing.T) {
	_, dc, projSvc, devSvc, rackSvc, linkSvc, healthSvc, backupSvc := setupPhase4Env(t)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "Phase4综合验证工程"})
	if err != nil {
		t.Fatal(err)
	}

	// B6: Invalid mgmt_ip rejected
	u1 := 40
	if _, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "BAD-IP", TemplateID: "builtin_sw_24ge_4x", MgmtIP: "999.1.1.1",
	}); err == nil {
		t.Fatalf("expected invalid IPv4 mgmt_ip to fail")
	}

	// Create 2 core switches (100G QSFP28 dual-rate 40G/100G) and 1 access switch
	core1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "CORE-SW-01", TemplateID: "builtin_huawei_ce6820h_48s6cq",
		Region: "核心区", Room: "A机房", Cabinet: "R01", UStart: &u1, MgmtIP: "10.20.0.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	u2 := 38
	core2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "CORE-SW-02", TemplateID: "builtin_huawei_ce6820h_48s6cq",
		Region: "核心区", Room: "A机房", Cabinet: "R02", UStart: &u2, MgmtIP: "10.20.0.1", // Intentional duplicate IP for R-16!
	})
	if err != nil {
		t.Fatal(err)
	}
	u3 := 30
	acc1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "ACC-SW-01", TemplateID: "builtin_sw_24ge_4x",
		Region: "核心区", Room: "A机房", Cabinet: "R01", UStart: &u3, MgmtIP: "",
	})
	if err != nil {
		t.Fatal(err)
	}

	// B8: Shrink guard on R01 (device at U40, shrink to 36U -> rejected unless force=true)
	racks, err := rackSvc.ListRacks(proj.ID)
	if err != nil || len(racks) != 2 {
		t.Fatalf("expected 2 racks, got %d err=%v", len(racks), err)
	}
	var r01, r02 model.ProjectCabinet
	for _, rk := range racks {
		if rk.Cabinet == "R01" {
			r01 = rk
		} else if rk.Cabinet == "R02" {
			r02 = rk
		}
	}
	if err := rackSvc.UpdateCabinet(proj.ID, r01.ID, 36, 0, ""); err == nil || !strings.Contains(err.Error(), "缩容保护") {
		t.Fatalf("expected shrink protection error for R01 -> 36U, got %v", err)
	}
	// Customize R02 individually to 45U, then update project default rack U 42 -> 47 without apply_rack_u_to_all:
	// R01 (at default 42U) updates to 47U, while R02 (customized 45U) stays at 45U!
	if err := rackSvc.UpdateCabinet(proj.ID, r02.ID, 45, 0, ""); err != nil {
		t.Fatalf("expected R02 -> 45U to succeed, got %v", err)
	}
	if _, err := projSvc.UpdateProjectSettings(proj.ID, model.UpdateProjectSettingsRequest{
		Regions: []string{"核心区"}, Rooms: []model.ProjectRoomItem{{Name: "A机房", Region: "核心区"}},
		DefaultRackU: 47, ApplyRackUToAll: false, SetupCompleted: true,
		MgmtSubnetCIDR: "10.20.0.0/24", AutoRoundCableLength: true,
	}); err != nil {
		t.Fatal(err)
	}
	racksAfter, _ := rackSvc.ListRacks(proj.ID)
	for _, rk := range racksAfter {
		if rk.Cabinet == "R01" && rk.TotalU != 47 {
			t.Fatalf("expected default R01 synced to 47U, got %d", rk.TotalU)
		}
		if rk.Cabinet == "R02" && rk.TotalU != 45 {
			t.Fatalf("expected custom R02 preserved at 45U, got %d", rk.TotalU)
		}
	}

	// Fetch interfaces on core1, core2, acc1
	c1Ifs, _ := devSvc.ListDeviceInterfaces(proj.ID, core1.ID)
	c2Ifs, _ := devSvc.ListDeviceInterfaces(proj.ID, core2.ID)
	a1Ifs, _ := devSvc.ListDeviceInterfaces(proj.ID, acc1.ID)

	findPort := func(list []model.DeviceInterface, name string) model.DeviceInterface {
		for _, p := range list {
			if p.PortName == name {
				return p
			}
		}
		t.Fatalf("port %s not found", name)
		return model.DeviceInterface{}
	}

	// Create 1 peer-link (100GE1/0/1 <-> 100GE1/0/1), NO DAD yet, and 2 M-LAG Eth-Trunk10 links from acc1 -> core1 & core2, plus 1 single stack link? Keep Eth-Trunk rate mismatch too.
	c1Q1 := findPort(c1Ifs, "100GE1/0/1")
	c2Q1 := findPort(c2Ifs, "100GE1/0/1")
	c1X1 := findPort(c1Ifs, "10GE1/0/1")
	c2X1 := findPort(c2Ifs, "10GE1/0/1")
	a1X1 := findPort(a1Ifs, "10GE1/0/1")
	a1X2 := findPort(a1Ifs, "10GE1/0/2")

	lenDAC := 2.2 // non-standard DAC length -> should round to 3m in BOM & emit R-21 info!
	peerLink, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{
		{
			SrcDeviceID: core1.ID, SrcInterfaceID: c1Q1.ID,
			DstDeviceID: core2.ID, DstInterfaceID: c2Q1.ID,
			PartCategory: "dac", FiberType: "QSFP28高速电缆(DAC)", CableLength: &lenDAC,
			LinkUsage: "peer-link", LinkGroup: "Peer-Link",
		},
		{
			SrcDeviceID: acc1.ID, SrcInterfaceID: a1X1.ID,
			DstDeviceID: core1.ID, DstInterfaceID: c1X1.ID,
			PartCategory: "optic_fiber", SrcOpticType: "10G-SFP+-LR (单模10km)", DstOpticType: "10G-SFP+-LR (单模10km)",
			FiberType: "LC-LC OS2单模双芯光纤", CableLength: &lenDAC,
			LinkUsage: "normal", LinkGroup: "Eth-Trunk10",
		},
		{
			SrcDeviceID: acc1.ID, SrcInterfaceID: a1X2.ID,
			DstDeviceID: core2.ID, DstInterfaceID: c2X1.ID,
			PartCategory: "optic_fiber", SrcOpticType: "10G-SFP+-LR (单模10km)", DstOpticType: "10G-SFP+-LR (单模10km)",
			FiberType: "LC-LC OS2单模双芯光纤", CableLength: &lenDAC,
			LinkUsage: "normal", LinkGroup: "Eth-Trunk10",
		},
	})
	if err != nil || len(peerLink) != 3 {
		t.Fatalf("CreateLinks failed: %v", err)
	}

	var actualPeerLinkID string
	for _, l := range peerLink {
		if l.LinkUsage == "peer-link" {
			actualPeerLinkID = l.ID
			break
		}
	}

	// B3: Switching c1Q1 rate from 100G -> 40G MUST fail without confirmLinked=true
	if err := devSvc.SwitchInterfaceRate(proj.ID, c1Q1.ID, "40G"); err == nil {
		t.Fatalf("expected SwitchInterfaceRate without confirmLinked to fail on linked port")
	} else {
		var linkedErr *ErrLinkedPortRateSwitch
		if !errors.As(err, &linkedErr) || linkedErr.AffectedLinkID != actualPeerLinkID {
			t.Fatalf("expected ErrLinkedPortRateSwitch referencing %s, got %v", actualPeerLinkID, err)
		}
	}
	// With confirmLinked=true -> succeeds and emits mismatch warning against 100G dst & QSFP28 DAC
	swRes, err := devSvc.SwitchInterfaceRateWithConfirm(proj.ID, c1Q1.ID, "40G", true)
	if err != nil || !swRes.Updated || len(swRes.Warnings) == 0 {
		t.Fatalf("expected SwitchInterfaceRateWithConfirm to succeed with warnings, got res=%+v err=%v", swRes, err)
	}
	// Switch back to 100G cleanly
	if _, err := devSvc.SwitchInterfaceRateWithConfirm(proj.ID, c1Q1.ID, "100G", true); err != nil {
		t.Fatalf("switch back to 100G failed: %v", err)
	}

	// B4: Verify AutoRoundCableLength rounded 2.2m DAC -> 3m in BOM while keeping PlannedMeters=2.2
	bom, err := linkSvc.GetBOMSummary(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundRoundedDAC := false
	for _, cp := range bom.CablePurchase {
		if cp.FiberType == "QSFP28高速电缆(DAC)" {
			if cp.LengthLabel != "3m" || cp.TotalMeters != 3 || cp.PlannedMeters != 2.2 || !cp.Rounded {
				t.Fatalf("expected 2.2m DAC rounded to 3m (planned=2.2), got %+v", cp)
			}
			foundRoundedDAC = true
		}
	}
	if !foundRoundedDAC {
		t.Fatalf("DAC entry not found in BOM: %+v", bom.CablePurchase)
	}

	// B5 & B6 & B4 Health Check rules: R-11 (no DAD), R-16 (duplicate IP 10.20.0.1), R-21 (non-std DAC 2.2m),
	// AND verify acc1 Eth-Trunk10 across core1 & core2 (which share peer-link!) does NOT false-positive R-14!
	hc, err := healthSvc.RunHealthCheck(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	hasRule := func(id string) bool {
		for _, iss := range hc.Issues {
			if iss.RuleID == id {
				return true
			}
		}
		return false
	}
	if !hasRule("R-11") {
		t.Fatalf("expected R-11 (peer-link without DAD) in health issues: %+v", hc.Issues)
	}
	if !hasRule("R-16") {
		t.Fatalf("expected R-16 (duplicate mgmt_ip 10.20.0.1) in health issues: %+v", hc.Issues)
	}
	if !hasRule("R-21") {
		t.Fatalf("expected R-21 (non-standard 2.2m DAC) in health issues: %+v", hc.Issues)
	}
	for _, iss := range hc.Issues {
		if iss.RuleID == "R-14" {
			t.Fatalf("unexpected R-14 false positive on M-LAG dual-homed Eth-Trunk10: %+v", iss)
		}
	}

	// B6: AllocateMgmtIPs skips core1 & core2 (already have 10.20.0.1) and assigns 10.20.0.2 to acc1!
	allocRes, err := devSvc.AllocateMgmtIPs(proj.ID, model.AllocateMgmtIPRequest{
		CIDR: "10.20.0.0/24",
	})
	if err != nil {
		t.Fatalf("AllocateMgmtIPs failed: %v", err)
	}
	if allocRes.AssignedCount != 1 || allocRes.SkippedCount != 2 || allocRes.Assignments[0].MgmtIP != "10.20.0.2" {
		t.Fatalf("expected 1 assignment (10.20.0.2) and 2 skipped, got %+v", allocRes)
	}

	// B9: Migrate ACC-SW-01 (builtin_sw_24ge_4x -> only 4x 10GE) to a template with only 1x 10GE port ->
	// 10GE1/0/1 maps by exact name, 10GE1/0/2 is unmatched (requires DeleteUnmatchedLinks=true -> snapshots to recycle bin)
	smallTpl, err := dc.CreateTemplate(&model.DeviceTemplate{
		Vendor: "Custom", Category: "Switch", FormFactor: "fixed",
		Model: "Test-Small-24G-1X", UHeight: 1,
		PortGroups: []model.PortGroupDef{
			{InterfaceSpecCode: "ETH_RJ45_1G", Prefix: "GE1/0/", StartIndex: 1, Count: 24},
			{InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Prefix: "10GE1/0/", StartIndex: 1, Count: 1},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := devSvc.PreviewChangeDeviceTemplate(proj.ID, acc1.ID, smallTpl.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.MatchedMappings) != 1 || len(preview.UnmatchedLinks) != 1 || preview.CanMigrateSafely {
		t.Fatalf("unexpected B9 preview: matched=%d unmatched=%d safe=%v",
			len(preview.MatchedMappings), len(preview.UnmatchedLinks), preview.CanMigrateSafely)
	}
	if _, err := devSvc.ChangeDeviceTemplate(proj.ID, acc1.ID, model.ChangeDeviceTemplateRequest{
		NewTemplateID: smallTpl.ID, DeleteUnmatchedLinks: false,
	}); err == nil {
		t.Fatalf("expected ChangeDeviceTemplate to reject when unmatched links exist and DeleteUnmatchedLinks=false")
	}
	chRes, err := devSvc.ChangeDeviceTemplate(proj.ID, acc1.ID, model.ChangeDeviceTemplateRequest{
		NewTemplateID: smallTpl.ID, DeleteUnmatchedLinks: true,
	})
	if err != nil || chRes.MigratedLinks != 1 || chRes.DeletedLinks != 1 || chRes.Device.Model != "Test-Small-24G-1X" {
		t.Fatalf("expected 1 migrated, 1 deleted, model Test-Small-24G-1X; got %+v err=%v", chRes, err)
	}
	// Verify deleted link is preserved in recycle bin
	rbItems, err := backupSvc.ListRecycleBin(proj.ID)
	if err != nil || len(rbItems) != 1 || rbItems[0].ItemType != "link" {
		t.Fatalf("expected 1 link item in recycle bin after template migration, got %+v err=%v", rbItems, err)
	}
}
