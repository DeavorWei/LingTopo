package service

import (
	"bytes"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func TestPhase3EfficiencyFeatures(t *testing.T) {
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
	projSvc := NewProjectService(gdb, projMgr, dc, cfg.ProjectsDir)
	devSvc := NewDeviceService(projMgr, dc)
	rackSvc := NewRackService(projMgr)
	linkSvc := NewLinkService(projMgr, dc)
	excelSvc := NewExcelImportService(projMgr, dc)
	healthSvc := NewHealthService(projMgr, dc, projSvc, devSvc, linkSvc, rackSvc)
	lldSvc := NewLLDExportService(projSvc, devSvc, linkSvc, rackSvc, dc)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "Phase3效率测试"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. C1: BatchCreateDevices (12 access switches with auto-increment U)
	items := make([]model.BatchCreateDeviceItem, 0, 12)
	for i := 1; i <= 12; i++ {
		u := i * 2
		cab := "C01"
		if i > 6 {
			cab = "C02"
			u = (i - 6) * 2
		}
		items = append(items, model.BatchCreateDeviceItem{
			Hostname: fmt.Sprintf("ACC-SW-%02d", i),
			Region:   "接入区",
			Room:     "1F机房",
			Cabinet:  cab,
			UStart:   &u,
			MgmtIP:   fmt.Sprintf("10.10.1.%d", 10+i),
		})
	}
	batchRes, err := devSvc.BatchCreateDevices(proj.ID, model.BatchCreateDevicesRequest{
		TemplateID: "builtin_sw_24ge_4x",
		Role:       "接入交换机",
		Tier:       "接入",
		Status:     "new",
		OnCanvas:   true,
		Items:      items,
	})
	if err != nil || batchRes.CreatedCount != 12 {
		t.Fatalf("BatchCreateDevices failed: count=%v err=%v", batchRes, err)
	}

	// U-conflict inside batch should rollback atomically
	uDup := 2
	if _, err := devSvc.BatchCreateDevices(proj.ID, model.BatchCreateDevicesRequest{
		TemplateID: "builtin_sw_24ge_4x",
		Items: []model.BatchCreateDeviceItem{
			{Hostname: "DUP-1", Region: "接入区", Room: "1F机房", Cabinet: "C01", UStart: &uDup},
		},
	}); err == nil {
		t.Fatalf("expected U conflict error when overlapping C01 U2")
	}

	// 2. C5: BatchUpdateDevices updates location + recalculates link spaces
	newRoom := "2F机房"
	updRes, err := devSvc.BatchUpdateDevices(proj.ID, model.BatchUpdateDevicesRequest{
		DeviceIDs: []string{batchRes.Devices[1].ID},
		Room:      &newRoom,
	})
	if err != nil || updRes.UpdatedCount != 1 {
		t.Fatalf("BatchUpdateDevices failed: %+v err=%v", updRes, err)
	}

	// 3. C3: ApplyBatchLinkUpdate (create link then batch modify usage, group, length, media)
	ifs0, _ := devSvc.ListDeviceInterfaces(proj.ID, batchRes.Devices[0].ID)
	ifs1, _ := devSvc.ListDeviceInterfaces(proj.ID, batchRes.Devices[1].ID)
	links, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: batchRes.Devices[0].ID, SrcInterfaceID: ifs0[24].ID, // 10GE SFP+
		DstDeviceID: batchRes.Devices[1].ID, DstInterfaceID: ifs1[24].ID,
		PartCategory: "optic_fiber",
		SrcOpticType: "10G-SFP+-SR (多模)",
		DstOpticType: "10G-SFP+-SR (多模)",
		FiberType:    "LC-LC OM3多模双芯光纤",
		LinkUsage:    "normal",
	}})
	if err != nil || len(links) != 1 {
		t.Fatalf("CreateLinks failed: %v", err)
	}

	// Invalid media batch replacement should be blocked
	if _, _, err := linkSvc.ApplyBatchLinkUpdate(proj.ID, model.BatchLinkUpdateRequest{
		BatchLengthFilter:  model.BatchLengthFilter{Dimension: "link_ids", LinkIDs: []string{links[0].ID}},
		UpdateMedia:        true,
		TargetPartCategory: "optic_fiber",
		TargetSrcOptic:     "10G-SFP+-LR (单模10km)",
		TargetDstOptic:     "10G-SFP+-LR (单模10km)",
		TargetFiberType:    "LC-LC OM3多模双芯光纤", // mismatch!
	}); err == nil {
		t.Fatalf("expected ApplyBatchLinkUpdate to block SM optic + MM fiber")
	}

	// Valid SM replacement + length + group + usage update
	tLen := 45.0
	affected, _, err := linkSvc.ApplyBatchLinkUpdate(proj.ID, model.BatchLinkUpdateRequest{
		BatchLengthFilter:  model.BatchLengthFilter{Dimension: "link_ids", LinkIDs: []string{links[0].ID}, TargetLength: &tLen},
		UpdateLength:       true,
		UpdateUsage:        true,
		TargetUsage:        "mgmt",
		UpdateGroup:        true,
		TargetGroup:        "Eth-Trunk1",
		UpdateMedia:        true,
		TargetPartCategory: "optic_fiber",
		TargetSrcOptic:     "10G-SFP+-LR (单模10km)",
		TargetDstOptic:     "10G-SFP+-LR (单模10km)",
		TargetFiberType:    "LC-LC OS2单模双芯光纤",
	})
	if err != nil || affected != 1 {
		t.Fatalf("ApplyBatchLinkUpdate valid update failed: affected=%d err=%v", affected, err)
	}

	// 4. C8: Health check R-20 should flag devices lacking mgmt links, but NOT devices 0 & 1 (which have mgmt link)
	hc, err := healthSvc.RunHealthCheck(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	r20Count := 0
	for _, iss := range hc.Issues {
		if iss.RuleID == "R-20" {
			r20Count++
			if iss.ObjectID == batchRes.Devices[0].ID || iss.ObjectID == batchRes.Devices[1].ID {
				t.Fatalf("device with mgmt link should not trigger R-20: %+v", iss)
			}
		}
	}
	if r20Count != 10 {
		t.Fatalf("expected 10 devices without mgmt links to trigger R-20, got %d", r20Count)
	}

	// 5. C5: ExportTableXLSX across all tabs (.xlsx)
	for _, tab := range []string{"devices", "links", "optics", "cables", "oob"} {
		b, fname, err := lldSvc.ExportTableXLSX(proj.ID, tab)
		if err != nil || len(b) == 0 || filepath.Ext(fname) != ".xlsx" {
			t.Fatalf("ExportTableXLSX(%s) failed: len=%d fname=%s err=%v", tab, len(b), fname, err)
		}
		if _, err := excelize.OpenReader(bytes.NewReader(b)); err != nil {
			t.Fatalf("ExportTableXLSX(%s) produced invalid xlsx: %v", tab, err)
		}
	}

	// 6. C10: PreviewDevicesExcel detects create, update, missing model, U conflict without DB write
	validModel := batchRes.Devices[0].Model
	f := excelize.NewFile()
	f.SetSheetName("Sheet1", "设备清单")
	_ = f.SetSheetRow("设备清单", "A1", &[]any{"序号", "区域", "机房", "机柜", "起始U位", "占用U高", "设备名称", "设备角色", "设备型号"})
	_ = f.SetSheetRow("设备清单", "A2", &[]any{1, "接入区", "1F机房", "C01", 2, 1, "ACC-SW-01", "接入交换机", validModel})           // update existing
	_ = f.SetSheetRow("设备清单", "A3", &[]any{2, "接入区", "1F机房", "C01", 2, 1, "NEW-CONFLICT", "接入交换机", validModel})        // create + U conflict with C01 U2
	_ = f.SetSheetRow("设备清单", "A4", &[]any{3, "接入区", "1F机房", "C03", 10, 1, "BAD-MODEL", "接入交换机", "NONEXISTENT-MODEL"}) // missing model
	var buf bytes.Buffer
	_ = f.Write(&buf)
	_ = f.Close()

	prev, err := excelSvc.PreviewDevicesExcel(proj.ID, buf.Bytes())
	if err != nil {
		t.Fatalf("PreviewDevicesExcel failed: %v", err)
	}
	// 预计新增/更新只计通过共享验证的行，U 冲突单独计数且阻断导入。
	if prev.UpdateCount != 1 || prev.CreateCount != 0 || prev.ErrorCount != 1 || prev.UConflictCount != 1 || prev.CanImport {
		t.Fatalf("unexpected PreviewDevicesExcel counts: %+v", prev)
	}
	conflictRows := 0
	for _, row := range prev.Rows {
		if row.UConflict {
			conflictRows++
			if row.Hostname != "NEW-CONFLICT" || row.Action != "error" {
				t.Fatalf("unexpected U conflict row: %+v", row)
			}
		}
	}
	if conflictRows != prev.UConflictCount {
		t.Fatalf("U conflict count does not match row details: %+v", prev)
	}
	devsAfter, _ := devSvc.ListDevices(proj.ID)
	if len(devsAfter) != 12 {
		t.Fatalf("PreviewDevicesExcel mutated DB! expected 12 devices, got %d", len(devsAfter))
	}
	report, err := excelSvc.ImportDevicesExcel(proj.ID, buf.Bytes())
	if err != nil {
		t.Fatalf("ImportDevicesExcel failed: %v", err)
	}
	if report.CreatedCount != prev.CreateCount || report.UpdatedCount != prev.UpdateCount || report.UConflictCount != prev.UConflictCount || len(report.RowErrors) != prev.ErrorCount+prev.UConflictCount {
		t.Fatalf("preview/commit result mismatch: preview=%+v report=%+v", prev, report)
	}
}
