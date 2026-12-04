package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

func TestM1_DeleteDeviceDetailedAndDryRunIP(t *testing.T) {
	_, dc, projSvc, devSvc, _, _, _, backupSvc := setupPhase4Env(t)
	devSvc.SetBackupService(backupSvc)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "M1-DeleteAndIP"})
	if err != nil {
		t.Fatal(err)
	}
	tpls, err := dc.ListTemplates("", "", "")
	if err != nil || len(tpls) == 0 {
		t.Fatalf("expected seeded templates, err=%v", err)
	}
	var fixedTpl model.DeviceTemplate
	for _, tp := range tpls {
		if tp.FormFactor == "fixed" {
			fixedTpl = tp
			break
		}
	}

	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-A", TemplateID: fixedTpl.ID, MgmtIP: "10.30.0.1", Status: "new",
	})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-B", TemplateID: fixedTpl.ID, Status: "new",
	})
	if err != nil {
		t.Fatal(err)
	}
	d3, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-C", TemplateID: fixedTpl.ID, Status: "retired",
	})
	if err != nil {
		t.Fatal(err)
	}

	// DryRun allocation should not mutate DB and must populate Items with assign + skip reasons
	dryRes, err := devSvc.AllocateMgmtIPs(proj.ID, model.AllocateMgmtIPRequest{
		CIDR:   "10.30.0.0/24",
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("AllocateMgmtIPs DryRun failed: %v", err)
	}
	if !dryRes.DryRun || dryRes.AssignedCount != 1 || dryRes.SkippedCount != 2 {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}
	if len(dryRes.Assignments) != 1 || dryRes.Assignments[0].DeviceID != d2.ID || dryRes.Assignments[0].MgmtIP != "10.30.0.2" {
		t.Fatalf("unexpected dry-run assignments: %+v", dryRes.Assignments)
	}
	if len(dryRes.Items) != 3 {
		t.Fatalf("expected 3 preview items (1 assign + 2 skip), got %d: %+v", len(dryRes.Items), dryRes.Items)
	}
	d2Check, _ := devSvc.GetDevice(proj.ID, d2.ID)
	if d2Check.MgmtIP != "" {
		t.Fatalf("dry-run mutated d2 mgmt_ip to %q", d2Check.MgmtIP)
	}

	// Real commit allocation assigns 10.30.0.2 to SW-B
	realRes, err := devSvc.AllocateMgmtIPs(proj.ID, model.AllocateMgmtIPRequest{
		CIDR: "10.30.0.0/24",
	})
	if err != nil {
		t.Fatalf("AllocateMgmtIPs commit failed: %v", err)
	}
	if realRes.DryRun || realRes.AssignedCount != 1 {
		t.Fatalf("unexpected commit result: %+v", realRes)
	}
	d2After, _ := devSvc.GetDevice(proj.ID, d2.ID)
	if d2After.MgmtIP != "10.30.0.2" {
		t.Fatalf("expected d2 mgmt_ip 10.30.0.2, got %q", d2After.MgmtIP)
	}
	_ = d1
	_ = d3

	// DeleteDeviceDetailed returns recycle_id for L2-Single immediate undo
	delRes, err := devSvc.DeleteDeviceDetailed(proj.ID, d2.ID)
	if err != nil {
		t.Fatalf("DeleteDeviceDetailed failed: %v", err)
	}
	if !delRes.Deleted || delRes.RecycleID == "" || delRes.Hostname != "SW-B" {
		t.Fatalf("unexpected DeleteDeviceDetailed result: %+v", delRes)
	}
	if _, err := backupSvc.RestoreRecycleBinItem(proj.ID, delRes.RecycleID); err != nil {
		t.Fatalf("RestoreRecycleBinItem by single recycle_id failed: %v", err)
	}
	d2Restored, err := devSvc.GetDevice(proj.ID, d2.ID)
	if err != nil || d2Restored.Hostname != "SW-B" {
		t.Fatalf("expected SW-B restored, err=%v", err)
	}
}

func TestM1_PreviewBatchCreateAndBatchUpdateExtensions(t *testing.T) {
	_, dc, projSvc, devSvc, rackSvc, _, _, _ := setupPhase4Env(t)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "M1-PreviewAndUpdate"})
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

	u2 := 2
	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "ACC-01", TemplateID: fixedTpl.ID, Region: "默认区域", Room: "RM1", Cabinet: "A01", UStart: &u2, UHeight: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Customize A01 rack height to 24U so U24+2U checks exceed custom height
	racks, _ := rackSvc.ListRacks(proj.ID)
	if len(racks) != 1 {
		t.Fatalf("expected 1 materialized rack, got %d", len(racks))
	}
	if err := rackSvc.UpdateCabinet(proj.ID, racks[0].ID, 24, 0, "small rack"); err != nil {
		t.Fatal(err)
	}

	u3 := 3
	u5 := 5
	u8 := 8
	u24 := 24
	prev, err := devSvc.PreviewBatchCreateDevices(proj.ID, model.BatchCreateDevicesRequest{
		TemplateID: fixedTpl.ID,
		Status:     "new",
		Items: []model.BatchCreateDeviceItem{
			{Hostname: "ACC-01", Room: "RM1", Cabinet: "A01", UStart: &u8, UHeight: 1},                    // dup existing hostname
			{Hostname: "ACC-02", Room: "RM1", Cabinet: "A01", UStart: &u3, UHeight: 1, MgmtIP: "bad-ip"}, // U overlap with ACC-01(U2-U3) + bad IP
			{Hostname: "ACC-03", Room: "RM1", Cabinet: "A01", UStart: &u24, UHeight: 2},                  // exceeds 24U
			{Hostname: "ACC-04", Room: "RM1", Cabinet: "A01", UStart: &u5, UHeight: 2},                   // ok
			{Hostname: "ACC-05", Room: "RM1", Cabinet: "A01", UStart: &u5, UHeight: 1},                   // intra-batch U conflict with ACC-04(U5-U6)
		},
	})
	if err != nil {
		t.Fatalf("PreviewBatchCreateDevices failed: %v", err)
	}
	if prev.CanCreate || prev.ConflictCount != 4 || prev.Rows[3].Conflict {
		t.Fatalf("unexpected preview conflicts: can=%v count=%d rows=%+v", prev.CanCreate, prev.ConflictCount, prev.Rows)
	}
	if prev.Rows[2].CabinetTotalU != 24 || !strings.Contains(prev.Rows[2].Issue, "24U") {
		t.Fatalf("expected custom 24U check on row 3, got %+v", prev.Rows[2])
	}

	// Test BatchUpdateDevices incremental fields (ClearUStartOnMove, UHeight, PowerW, WeightKg, CanvasColor, ClearRack)
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "ACC-99", TemplateID: fixedTpl.ID, Region: "默认区域", Room: "RM2", Cabinet: "B01", UStart: &u2, UHeight: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	targetRoom := "RM1"
	targetCab := "A01"
	newUH := 3
	newPW := 450.5
	newWt := 12.2
	newColor := "#1D4ED8"
	if _, err := devSvc.BatchUpdateDevices(proj.ID, model.BatchUpdateDevicesRequest{
		DeviceIDs:         []string{d2.ID},
		Room:              &targetRoom,
		Cabinet:           &targetCab,
		ClearUStartOnMove: true, // U2 collides with ACC-01(U2-U3) -> clears UStart cleanly instead of failing
		UHeight:           &newUH,
		PowerW:            &newPW,
		WeightKg:          &newWt,
		CanvasColor:       &newColor,
	}); err != nil {
		t.Fatalf("BatchUpdateDevices ClearUStartOnMove failed: %v", err)
	}
	d2Got, _ := devSvc.GetDevice(proj.ID, d2.ID)
	if d2Got.UStart != nil || d2Got.UHeight != 3 || d2Got.PowerW != 450.5 || d2Got.WeightKg != 12.2 || d2Got.CanvasColor != "#1d4ed8" {
		t.Fatalf("unexpected d2 after batch update: %+v", d2Got)
	}

	if _, err := devSvc.BatchUpdateDevices(proj.ID, model.BatchUpdateDevicesRequest{
		DeviceIDs: []string{d1.ID},
		ClearRack: true,
	}); err != nil {
		t.Fatalf("BatchUpdateDevices ClearRack failed: %v", err)
	}
	d1Got, _ := devSvc.GetDevice(proj.ID, d1.ID)
	if d1Got.Cabinet != "" || d1Got.UStart != nil {
		t.Fatalf("expected ClearRack to clear cabinet & u_start, got cab=%q u=%v", d1Got.Cabinet, d1Got.UStart)
	}
}

func TestM1_BatchCloneBatchChassisAndFilteredExport(t *testing.T) {
	_, dc, projSvc, devSvc, rackSvc, linkSvc, _, _ := setupPhase4Env(t)
	lldSvc := NewLLDExportService(projSvc, devSvc, linkSvc, rackSvc, dc)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "M1-CloneChassisExport"})
	if err != nil {
		t.Fatal(err)
	}
	tpls, _ := dc.ListTemplates("", "", "")
	var chassisTpl, fixedTpl model.DeviceTemplate
	for _, tp := range tpls {
		if tp.FormFactor == "chassis" && chassisTpl.ID == "" {
			chassisTpl = tp
		}
		if tp.FormFactor == "fixed" && fixedTpl.ID == "" {
			fixedTpl = tp
		}
	}
	cards, err := dc.ListLinecards()
	if err != nil || len(cards) == 0 {
		t.Fatalf("expected seeded linecards, err=%v", err)
	}

	c1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "CORE-01", TemplateID: chassisTpl.ID, SerialNo: "SN-1", MgmtIP: "10.0.0.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "CORE-02", TemplateID: chassisTpl.ID, SerialNo: "SN-2", MgmtIP: "10.0.0.2",
	})
	if err != nil {
		t.Fatal(err)
	}
	f1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "LEAF-01", TemplateID: fixedTpl.ID, Room: "RM-EXPORT",
	})
	if err != nil {
		t.Fatal(err)
	}

	// BatchConfigureChassisCards updates both chassis in one tx
	cardRes, err := devSvc.BatchConfigureChassisCards(proj.ID, model.BatchChassisCardsRequest{
		DeviceIDs: []string{c1.ID, c2.ID},
		Slots:     []model.SlotCardConfigInput{{SlotNo: "1", CardTemplateID: cards[0].ID}},
	})
	if err != nil {
		t.Fatalf("BatchConfigureChassisCards failed: %v", err)
	}
	if cardRes.UpdatedCount != 2 || len(cardRes.Devices) != 2 || !cardRes.Devices[0].ChassisReady {
		t.Fatalf("unexpected batch chassis result: %+v", cardRes)
	}

	// BatchCloneDevices clones 2 copies of CORE-01 preserving cards & clearing SN/IP/UStart
	cloneRes, err := devSvc.BatchCloneDevices(proj.ID, model.BatchCloneDevicesRequest{
		DeviceIDs:      []string{c1.ID},
		CountPerDevice: 2,
		PlaceOnCanvas:  true,
	})
	if err != nil {
		t.Fatalf("BatchCloneDevices failed: %v", err)
	}
	if cloneRes.ClonedCount != 2 || len(cloneRes.Devices) != 2 {
		t.Fatalf("expected 2 cloned devices, got %+v", cloneRes)
	}
	for _, cd := range cloneRes.Devices {
		if cd.SerialNo != "" || cd.MgmtIP != "" || cd.UStart != nil || !cd.ChassisReady || cd.TotalPorts == 0 {
			t.Fatalf("cloned chassis state invalid: %+v", cd)
		}
	}

	// Filtered table export respects Room & Category filters
	xlsxBytes, _, err := lldSvc.ExportTableXLSXFiltered(proj.ID, "devices", TableExportFilter{
		Room: "RM-EXPORT",
	})
	if err != nil {
		t.Fatalf("ExportTableXLSXFiltered failed: %v", err)
	}
	xf, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer xf.Close()
	rows, err := xf.GetRows("设备位置台账")
	if err != nil {
		t.Fatal(err)
	}
	foundLeaf := false
	foundCore := false
	for _, row := range rows {
		joined := strings.Join(row, "|")
		if strings.Contains(joined, f1.Hostname) {
			foundLeaf = true
		}
		if strings.Contains(joined, "CORE-01") {
			foundCore = true
		}
	}
	if !foundLeaf || foundCore {
		t.Fatalf("filtered export mismatch: foundLeaf=%v foundCore=%v rows=%v", foundLeaf, foundCore, rows)
	}
}
