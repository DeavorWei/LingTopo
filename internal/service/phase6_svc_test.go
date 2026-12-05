package service

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func TestPhase6_F5_IsLoopbackHost(t *testing.T) {
	cases := []struct {
		host string
		want bool
	}{
		{"", false}, // an empty bind address listens on all interfaces
		{"localhost", true},
		{"LOCALHOST", true},
		{"127.0.0.1", true},
		{"127.0.1.1", true},
		{"::1", true},
		{"[::1]", true},
		{"0.0.0.0", false},
		{"::", false},
		{"192.168.1.10", false},
		{"10.0.0.5", false},
	}
	for _, tc := range cases {
		if got := config.IsLoopbackHost(tc.host); got != tc.want {
			t.Errorf("IsLoopbackHost(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

func TestPhase6_F2_SnapshotDiffAndExcelExport(t *testing.T) {
	cfg, err := config.InitDataDirs(filepath.Join(t.TempDir(), "lingTopoData"), "127.0.0.1", 0, true, 10)
	if err != nil {
		t.Fatal(err)
	}
	gdb, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		t.Fatal(err)
	}
	defer gdb.Close()

	projMgr := database.NewProjectDBManager(gdb, cfg.ProjectsDir)
	defer projMgr.CloseAll()

	dc := NewDeviceCenterService(gdb)
	backupSvc := NewBackupService(gdb, projMgr, cfg.BackupsDir)
	projSvc := NewProjectService(gdb, projMgr, dc, cfg.ProjectsDir)
	projSvc.SetBackupService(backupSvc)
	devSvc := NewDeviceService(projMgr, dc)
	linkSvc := NewLinkService(projMgr, dc)
	diffSvc := NewDesignDiffService(projMgr, projSvc, backupSvc)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "Phase6_Diff_Test"})
	if err != nil {
		t.Fatal(err)
	}

	u10 := 10
	u12 := 12
	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-CORE-01", TemplateID: "builtin_sw_24ge_4x", Region: "R1", Room: "RM1", Cabinet: "A01", UStart: &u10, MgmtIP: "10.0.0.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-ACC-01", TemplateID: "builtin_sw_24ge_4x", Region: "R1", Room: "RM1", Cabinet: "A01", UStart: &u12, MgmtIP: "10.0.0.2",
	})
	if err != nil {
		t.Fatal(err)
	}
	d3, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-OLD-01", TemplateID: "builtin_sw_24ge_4x", Region: "R1", Room: "RM1", Cabinet: "A02", MgmtIP: "10.0.0.3",
	})
	if err != nil {
		t.Fatal(err)
	}

	if1, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	if2, _ := devSvc.ListDeviceInterfaces(proj.ID, d2.ID)
	len5 := 5.0
	links, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: d1.ID, SrcInterfaceID: if1[0].ID,
		DstDeviceID: d2.ID, DstInterfaceID: if2[0].ID,
		PartCategory: "rj45_cable", FiberType: "Cat6非屏蔽网线", CableLength: &len5, LinkUsage: "normal",
	}})
	if err != nil || len(links) != 1 {
		t.Fatalf("CreateLinks failed: %v", err)
	}

	// Capture v1.0 baseline snapshot
	snapV1, err := backupSvc.CreateBackup(proj.ID, "v1.0-baseline")
	if err != nil {
		t.Fatal(err)
	}

	// Mutate live project:
	// - Add d4
	// - Remove d3
	// - Modify d1 MgmtIP & Remark
	// - Modify link cable length 5m -> 10m
	// - Add new link between d1[1] <-> d4[0]
	u14 := 14
	d4, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-NEW-02", TemplateID: "builtin_sw_24ge_4x", Region: "R1", Room: "RM1", Cabinet: "A01", UStart: &u14, MgmtIP: "10.0.0.4",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := devSvc.DeleteDevice(proj.ID, d3.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := devSvc.UpdateDevice(proj.ID, d1.ID, UpdateDeviceRequest{
		Hostname: d1.Hostname, Role: d1.Role, Tier: d1.Tier, Status: d1.Status,
		Region: d1.Region, Room: d1.Room, Cabinet: d1.Cabinet, UStart: d1.UStart, UHeight: d1.UHeight,
		MgmtIP: "10.0.0.101", Remark: "核心变更IP",
	}); err != nil {
		t.Fatal(err)
	}

	len10 := 10.0
	if _, err := linkSvc.UpdateLink(proj.ID, links[0].ID, CreateLinkInput{
		SrcDeviceID: links[0].SrcDeviceID, SrcInterfaceID: links[0].SrcInterfaceID,
		DstDeviceID: links[0].DstDeviceID, DstInterfaceID: links[0].DstInterfaceID,
		PartCategory: links[0].PartCategory,
		FiberType:    "Cat6A屏蔽网线",
		CableLength:  &len10,
		LinkUsage:    links[0].LinkUsage,
	}); err != nil {
		t.Fatal(err)
	}
	if4, _ := devSvc.ListDeviceInterfaces(proj.ID, d4.ID)
	len3 := 3.0
	if _, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: d1.ID, SrcInterfaceID: if1[1].ID,
		DstDeviceID: d4.ID, DstInterfaceID: if4[0].ID,
		PartCategory: "rj45_cable", FiberType: "Cat6A屏蔽网线", CableLength: &len3, LinkUsage: "normal",
	}}); err != nil {
		t.Fatal(err)
	}

	rep, err := diffSvc.CompareSnapshots(proj.ID, snapV1.ID, "current")
	if err != nil {
		t.Fatal(err)
	}
	if rep.AddedDevices != 1 || rep.RemovedDevices != 1 || rep.ModifiedDevices != 1 {
		t.Fatalf("unexpected device diff counts: added=%d removed=%d modified=%d diffs=%+v",
			rep.AddedDevices, rep.RemovedDevices, rep.ModifiedDevices, rep.DeviceDiffs)
	}
	if rep.AddedLinks != 1 || rep.RemovedLinks != 0 || rep.ModifiedLinks != 1 {
		t.Fatalf("unexpected link diff counts: added=%d removed=%d modified=%d diffs=%+v",
			rep.AddedLinks, rep.RemovedLinks, rep.ModifiedLinks, rep.LinkDiffs)
	}

	xlsxBytes, dlName, err := diffSvc.ExportDesignDiffXLSX(proj.ID, snapV1.ID, "current")
	if err != nil || !strings.HasSuffix(dlName, ".xlsx") {
		t.Fatalf("ExportDesignDiffXLSX failed: err=%v dlName=%s", err, dlName)
	}
	wb, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer wb.Close()
	if len(wb.GetSheetList()) != 3 {
		t.Fatalf("expected 3 sheets in Design Diff XLSX, got %v", wb.GetSheetList())
	}
}
