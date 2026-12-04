package service

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

func TestM3_CabinetCRUDAndCascadeTripletNoGhost(t *testing.T) {
	_, dc, projSvc, devSvc, rackSvc, linkSvc, _, _ := setupPhase4Env(t)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "M3-RackCascade"})
	if err != nil {
		t.Fatal(err)
	}
	tpls, _ := dc.ListTemplates("", "", "")
	var fixedTpl model.DeviceTemplate
	for _, tp := range tpls {
		if tp.FormFactor == "fixed" && tp.TotalPorts >= 2 {
			fixedTpl = tp
			break
		}
	}
	if fixedTpl.ID == "" {
		t.Fatalf("no fixed template found")
	}

	// 1. Create an empty cabinet explicitly
	cab, err := rackSvc.CreateCabinet(proj.ID, model.CreateCabinetRequest{
		Region:  "", // normalizes to "默认区域"
		Room:    "RoomA",
		Cabinet: "A01",
		TotalU:  42,
		Remark:  "core rack",
	})
	if err != nil {
		t.Fatalf("CreateCabinet failed: %v", err)
	}
	if cab.Region != "默认区域" || cab.Room != "RoomA" || cab.Cabinet != "A01" || cab.TotalU != 42 {
		t.Fatalf("unexpected created cabinet: %+v", cab)
	}

	// Duplicate triplet must be rejected
	if _, err := rackSvc.CreateCabinet(proj.ID, model.CreateCabinetRequest{
		Region:  "默认区域",
		Room:    "RoomA",
		Cabinet: "A01",
	}); err == nil {
		t.Fatalf("expected duplicate cabinet triplet error")
	}

	// 2. Place two devices in the cabinet: one with empty region, one with "默认区域"
	u10, u14 := 10, 14
	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-EMPTY-REG", TemplateID: fixedTpl.ID,
		Region: "", Room: "RoomA", Cabinet: "A01", UStart: &u10, Status: "new",
	})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-DEF-REG", TemplateID: fixedTpl.ID,
		Region: "默认区域", Room: "RoomA", Cabinet: "A01", UStart: &u14, Status: "new",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Peer device in RoomB/B09 for link space recalculation
	u20 := 20
	dPeer, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-PEER", TemplateID: fixedTpl.ID,
		Region: "华东区", Room: "DC-East", Cabinet: "B09", UStart: &u20, Status: "new",
	})
	if err != nil {
		t.Fatal(err)
	}

	ifs1, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	ifsP, _ := devSvc.ListDeviceInterfaces(proj.ID, dPeer.ID)
	links, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID:    d1.ID,
		SrcInterfaceID: ifs1[0].ID,
		DstDeviceID:    dPeer.ID,
		DstInterfaceID: ifsP[0].ID,
		LinkUsage:      "normal",
		ForceOverride:  true,
	}})
	if err != nil || len(links) != 1 {
		t.Fatalf("CreateLinks failed: %v", err)
	}
	if links[0].SpaceType != "cross_room" {
		t.Fatalf("expected initial cross_room link, got %s", links[0].SpaceType)
	}

	// 3. Migrate cabinet triplet to match dPeer's room ("华东区" / "DC-East" / "B02") -> link must recalculate to cross_cabinet!
	if _, err := rackSvc.UpdateCabinetDetailed(proj.ID, cab.ID, model.UpdateCabinetRequest{
		Region:  "华东区",
		Room:    "DC-East",
		Cabinet: "B02",
		TotalU:  45,
		Remark:  "relocated",
	}); err != nil {
		t.Fatalf("UpdateCabinetDetailed failed: %v", err)
	}

	d1After, _ := devSvc.GetDevice(proj.ID, d1.ID)
	d2After, _ := devSvc.GetDevice(proj.ID, d2.ID)
	if d1After.Region != "华东区" || d1After.Room != "DC-East" || d1After.Cabinet != "B02" {
		t.Fatalf("d1 (empty region) did not cascade cleanly: %+v", d1After)
	}
	if d2After.Region != "华东区" || d2After.Room != "DC-East" || d2After.Cabinet != "B02" {
		t.Fatalf("d2 did not cascade cleanly: %+v", d2After)
	}

	linksAfter, _ := linkSvc.ListLinks(proj.ID)
	if linksAfter[0].SpaceType != "cross_cabinet" {
		t.Fatalf("expected link space recalculated to cross_cabinet after move, got %s", linksAfter[0].SpaceType)
	}

	// ListRacks must contain exactly 2 cabinets (B02 + B09), zero ghost RoomA/A01 cabinet
	racks, err := rackSvc.ListRacks(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(racks) != 2 {
		t.Fatalf("expected 2 racks (no ghost rack), got %d: %+v", len(racks), racks)
	}

	// 4. Delete non-empty cabinet must reject unless evictDevices=true
	if _, err := rackSvc.DeleteCabinet(proj.ID, cab.ID, false); err == nil {
		t.Fatalf("expected non-empty cabinet delete without evict to fail")
	}
	delRes, err := rackSvc.DeleteCabinet(proj.ID, cab.ID, true)
	if err != nil {
		t.Fatalf("DeleteCabinet(evict=true) failed: %v", err)
	}
	if !delRes.Deleted || delRes.EvictedDevices != 2 {
		t.Fatalf("unexpected DeleteCabinet result: %+v", delRes)
	}

	d1Evicted, _ := devSvc.GetDevice(proj.ID, d1.ID)
	if d1Evicted.Cabinet != "" || d1Evicted.UStart != nil {
		t.Fatalf("expected evicted device cabinet cleared & u_start nil, got cab=%q u=%v", d1Evicted.Cabinet, d1Evicted.UStart)
	}

	racksAfterDel, _ := rackSvc.ListRacks(proj.ID)
	if len(racksAfterDel) != 1 || racksAfterDel[0].Cabinet != "B09" {
		t.Fatalf("deleted cabinet resurrected or wrong racks remaining: %+v", racksAfterDel)
	}
}

func TestM3_ProjectSettingsRegionRenameHandlesEmptyRegion(t *testing.T) {
	_, dc, projSvc, devSvc, rackSvc, _, _, _ := setupPhase4Env(t)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "M3-RegionRename"})
	if err != nil {
		t.Fatal(err)
	}
	tpls, _ := dc.ListTemplates("", "", "")
	var fixedTpl model.DeviceTemplate
	for _, tp := range tpls {
		if tp.FormFactor == "fixed" {
			fixedTpl = tp
			break
		}
	}

	u1 := 1
	d, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-EMPTY", TemplateID: fixedTpl.ID,
		Region: "", Room: "R1", Cabinet: "C01", UStart: &u1, Status: "new",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Ensure cabinet materialized first (under "默认区域")
	racks, _ := rackSvc.ListRacks(proj.ID)
	if len(racks) != 1 || racks[0].Region != "默认区域" {
		t.Fatalf("expected 1 rack under 默认区域, got %+v", racks)
	}

	if _, err := projSvc.UpdateProjectSettings(proj.ID, model.UpdateProjectSettingsRequest{
		Regions:       []string{"华南区"},
		RegionRenames: map[string]string{"默认区域": "华南区"},
		SetupCompleted: true,
	}); err != nil {
		t.Fatalf("UpdateProjectSettings rename failed: %v", err)
	}

	dAfter, _ := devSvc.GetDevice(proj.ID, d.ID)
	if dAfter.Region != "华南区" {
		t.Fatalf("expected empty region device cascaded to 华南区, got %q", dAfter.Region)
	}
	racksAfter, _ := rackSvc.ListRacks(proj.ID)
	if len(racksAfter) != 1 || racksAfter[0].Region != "华南区" {
		t.Fatalf("expected exactly 1 rack under 华南区 (no ghost), got %+v", racksAfter)
	}
}

func TestM3_BOMProcurementParityWithSheet7(t *testing.T) {
	_, dc, projSvc, devSvc, _, linkSvc, _, _ := setupPhase4Env(t)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "M3-BOMParity"})
	if err != nil {
		t.Fatal(err)
	}
	tpls, _ := dc.ListTemplates("", "", "")
	var fixedTpl, chassisTpl model.DeviceTemplate
	for _, tp := range tpls {
		if tp.FormFactor == "fixed" && tp.Category == "Switch" && fixedTpl.ID == "" {
			fixedTpl = tp
		}
		if tp.FormFactor == "chassis" && chassisTpl.ID == "" {
			chassisTpl = tp
		}
	}
	if fixedTpl.ID == "" || chassisTpl.ID == "" {
		t.Fatalf("missing switch/chassis templates")
	}

	accTpl, err := dc.CreateTemplate(&model.DeviceTemplate{
		Vendor: "Custom", Category: "Accessory", FormFactor: "fixed",
		Model: "PDU-1U-Test", UHeight: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "SW-NEW", TemplateID: fixedTpl.ID, Room: "R1", Status: "new"}); err != nil {
		t.Fatal(err)
	}
	if _, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "SW-REUSED", TemplateID: fixedTpl.ID, Room: "R2", Status: "reused"}); err != nil {
		t.Fatal(err)
	}
	if _, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "PDU-01", TemplateID: accTpl.ID, Room: "R1", Status: "new"}); err != nil {
		t.Fatal(err)
	}
	chDev, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "CORE-01", TemplateID: chassisTpl.ID, Room: "R1", Status: "new"})
	if err != nil {
		t.Fatal(err)
	}
	cards, _ := dc.ListLinecards()
	if len(cards) > 0 && len(chDev.LPUSlots) > 0 {
		if _, err := devSvc.ConfigureChassisCards(proj.ID, chDev.ID, []model.SlotCardConfigInput{{
			SlotNo: chDev.LPUSlots[0], CardTemplateID: cards[0].ID,
		}}); err != nil {
			t.Fatal(err)
		}
	}

	devs, err := devSvc.ListDevices(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	bom, err := linkSvc.GetBOMSummary(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	PopulateBOMProcurement(bom, devs)

	if bom.TotalDevicesCount != 3 || len(bom.AccessoryPurchase) != 1 || bom.AccessoryPurchase[0].TotalCount != 1 {
		t.Fatalf("unexpected procurement totals: tot=%d acc=%+v devs=%+v", bom.TotalDevicesCount, bom.AccessoryPurchase, bom.DevicePurchase)
	}
	if len(cards) > 0 && len(chDev.LPUSlots) > 0 && bom.TotalLinecardsCount != 1 {
		t.Fatalf("expected 1 linecard in BOM procurement, got %d", bom.TotalLinecardsCount)
	}

	expSvc := NewLLDExportService(projSvc, devSvc, linkSvc, nil, nil)
	xlsxBytes, _, err := expSvc.ExportTableXLSXFiltered(proj.ID, "procurement", TableExportFilter{})
	if err != nil {
		t.Fatalf("ExportTableXLSXFiltered procurement failed: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := f.GetRows("设备与板卡采购汇总")
	if err != nil {
		t.Fatal(err)
	}
	foundTotal := false
	for _, r := range rows {
		if len(r) >= 7 && r[0] == "设备总计" && r[6] == "3" {
			foundTotal = true
			break
		}
	}
	if !foundTotal {
		t.Fatalf("expected Sheet 7 export to contain 设备总计 = 3 matching online BOM; rows=%+v", rows)
	}
}
