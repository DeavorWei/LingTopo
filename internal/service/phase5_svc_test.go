package service

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func setupPhase5Env(t *testing.T) (
	*config.AppConfig,
	*database.ProjectDBManager,
	*DeviceCenterService,
	*ProjectService,
	*DeviceService,
	*RackService,
	*LinkService,
	*HealthService,
	*LLDExportService,
	*PDFExportService,
	*ExportCenterService,
	*StarterTemplateService,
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
	lldSvc := NewLLDExportService(projSvc, devSvc, linkSvc, rackSvc, dc)
	pdfSvc := NewPDFExportService(projSvc, cfg.ExportsDir)
	pdfSvc.SetRackService(rackSvc)
	expCenter := NewExportCenterService(cfg.ExportsDir, projSvc, lldSvc, pdfSvc, devSvc, linkSvc, rackSvc)
	starterSvc := NewStarterTemplateService(projSvc, devSvc, linkSvc, dc)
	return cfg, projMgr, dc, projSvc, devSvc, rackSvc, linkSvc, healthSvc, lldSvc, pdfSvc, expCenter, starterSvc
}

func makeSamplePNGDataURL(w, h int) string {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 37, G: 99, B: 235, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestPhase5_SchemaV4_E1_E2_E3(t *testing.T) {
	_, projMgr, dc, projSvc, devSvc, rackSvc, linkSvc, healthSvc, lldSvc, _, _, _ := setupPhase5Env(t)

	// 1. Verify remaining builtin zero-port Accessory template exists (ODF/PDU/cable manager/blank retired)
	accTpls, err := dc.ListTemplates("Accessory", "", "")
	if err != nil || len(accTpls) != 1 || accTpls[0].ID != "builtin_acc_patch_24" {
		t.Fatalf("expected only builtin_acc_patch_24 Accessory template, got %+v err=%v", accTpls, err)
	}

	// Verify Schema v4 project creation
	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "Phase5_Rack_Test"})
	if err != nil {
		t.Fatal(err)
	}
	pdb, err := projMgr.GetProjectDB(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sVer int
	if err := pdb.QueryRow(`PRAGMA user_version`).Scan(&sVer); err != nil || sVer != config.ProjectSchemaVersion {
		t.Fatalf("expected PRAGMA user_version=%d, got %d err=%v", config.ProjectSchemaVersion, sVer, err)
	}

	// 2. E2: Create a switch and an Accessory in rack A01
	_, _ = projSvc.UpdateProjectSettings(proj.ID, model.UpdateProjectSettingsRequest{
		Regions:        []string{"核心区"},
		Rooms:          []model.ProjectRoomItem{{Region: "核心区", Name: "机房A"}},
		DefaultRegion:  "核心区",
		DefaultRoom:    "机房A",
		DefaultRackU:   42,
		SetupCompleted: true,
	})

	u10 := 10
	u20 := 20
	u22 := 22
	pwSW := 320.0
	wkSW := 8.5
	sw, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-01", TemplateID: "builtin_sw_24ge_4x", Region: "核心区", Room: "机房A", Cabinet: "A01",
		UStart: &u10, UHeight: 2, PowerW: &pwSW, WeightKg: &wkSW, OnCanvas: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sw2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-02", TemplateID: "builtin_sw_24ge_4x", Region: "核心区", Room: "机房A", Cabinet: "A01",
		UStart: &u20, UHeight: 1, OnCanvas: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	acc, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "ODF-01", TemplateID: "builtin_acc_patch_24", Region: "核心区", Room: "机房A", Cabinet: "A01",
		UStart: &u22, OnCanvas: false,
	})
	if err != nil {
		t.Fatalf("expected zero-port Accessory creation to succeed, got %v", err)
	}
	if acc.Category != "Accessory" || acc.TotalPorts != 0 {
		t.Fatalf("unexpected accessory metadata: %+v", acc)
	}

	// Link SW-01 <-> SW-02 so health rules R-15/17 don't complain about switches
	if1, _ := devSvc.ListDeviceInterfaces(proj.ID, sw.ID)
	if2, _ := devSvc.ListDeviceInterfaces(proj.ID, sw2.ID)
	_, err = linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: sw.ID, SrcInterfaceID: if1[0].ID,
		DstDeviceID: sw2.ID, DstInterfaceID: if2[0].ID,
		PartCategory: "rj45_cable", FiberType: "Cat6A屏蔽网线", LinkUsage: "normal",
	}})
	if err != nil {
		t.Fatal(err)
	}

	// HealthCheck must NOT trigger R-15 (unconnected), R-17 (mgmt IP), R-19, R-20 on ODF-01 Accessory
	hc, err := healthSvc.RunHealthCheck(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, iss := range hc.Issues {
		if iss.ObjectID == acc.ID && (iss.RuleID == "R-15" || iss.RuleID == "R-17" || iss.RuleID == "R-19" || iss.RuleID == "R-20") {
			t.Fatalf("expected Accessory to skip rule %s, got issue: %+v", iss.RuleID, iss)
		}
	}

	// 3. E1: Valid rack drag-and-drop move + U conflict rejection + out-of-bounds rejection
	if _, err := devSvc.MoveDeviceRackSlot(proj.ID, acc.ID, model.MoveDeviceRackSlotRequest{
		Region: "核心区", Room: "机房A", Cabinet: "A01", UStart: 20, // overlaps sw2 at U20!
	}); err == nil {
		t.Fatalf("expected U conflict rejection when moving ODF-01 onto U20")
	}
	if _, err := devSvc.MoveDeviceRackSlot(proj.ID, acc.ID, model.MoveDeviceRackSlotRequest{
		Region: "核心区", Room: "机房A", Cabinet: "A01", UStart: 43, // U43 > 42!
	}); err == nil {
		t.Fatalf("expected U out-of-bounds rejection")
	}
	movedRes, err := devSvc.MoveDeviceRackSlot(proj.ID, acc.ID, model.MoveDeviceRackSlotRequest{
		Region: "核心区", Room: "机房A", Cabinet: "A02", UStart: 30,
	})
	if err != nil || movedRes.Device == nil || movedRes.Device.Cabinet != "A02" || movedRes.Device.UStart == nil || *movedRes.Device.UStart != 30 {
		t.Fatalf("expected ODF-01 moved cleanly to A02 U30, got %+v err=%v", movedRes, err)
	}

	// 4. E3: Verify rack power/weight totals and capacity updates
	racks, err := rackSvc.ListRacks(proj.ID)
	if err != nil || len(racks) != 2 {
		t.Fatalf("expected 2 racks, got %d err=%v", len(racks), err)
	}
	var a01 model.ProjectCabinet
	for _, r := range racks {
		if r.Cabinet == "A01" {
			a01 = r
		}
	}
	if a01.TotalPowerW <= 320 || a01.TotalWeightKg <= 8.5 {
		t.Fatalf("expected A01 total power > 320W and weight > 8.5kg, got power=%.1f weight=%.1f", a01.TotalPowerW, a01.TotalWeightKg)
	}
	if err := rackSvc.UpdateCabinetCapacities(proj.ID, a01.ID, 5000, 800); err != nil {
		t.Fatal(err)
	}

	// Verify Sheet 7 separates Accessory into Table 7-3 & Sheet 6 footer displays power/weight
	wbBytes, _, err := lldSvc.GenerateLLDWorkbook(proj.ID, LLDExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wb, err := excelize.OpenReader(bytes.NewReader(wbBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer wb.Close()
	s7Rows, _ := wb.GetRows("7.设备与板卡采购汇总表")
	foundAccTable := false
	for _, r := range s7Rows {
		if len(r) > 0 && strings.Contains(r[0], "表 7-3：机柜附件") {
			foundAccTable = true
		}
	}
	if !foundAccTable {
		t.Fatalf("expected Sheet 7 to contain Table 7-3 for Accessories")
	}
}

func TestPhase5_Exports_A5_A6_A9_A10_A11_A12(t *testing.T) {
	_, _, _, projSvc, _, _, _, _, lldSvc, pdfSvc, expCenter, starterSvc := setupPhase5Env(t)

	// 1. A6 Global TitleBlock inheritance on CreateProject
	_, err := projSvc.SaveGlobalTitleBlock(model.TitleBlockConfig{
		Company:      "LingTopo 系统架构研究院",
		Designer:     "张总工",
		Reviewer:     "李校核",
		Approver:     "王审定",
		DrawingTitle: "网络物理架构详设图",
		DrawingNo:    "LT-2026-09",
	})
	if err != nil {
		t.Fatal(err)
	}

	proj, err := starterSvc.CreateProjectFromStarter("smb_stack", &model.ProjectRegistry{Name: "A5-A12综合交付验证"})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := projSvc.GetProjectSettings(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if settings.TitleBlock.Company != "LingTopo 系统架构研究院" || settings.TitleBlock.Approver != "王审定" {
		t.Fatalf("expected newly created project to inherit global title block, got %+v", settings.TitleBlock)
	}

	// Verify Engineering Frame HTML renders A6 TitleBlock & A9 A1 paper CSS
	htmlOut := buildEngineeringFrameHTML(proj, &settings.TitleBlock, resolvePaperCSSSize("A1"), "默认图", "<svg viewBox='0 0 100 100'></svg>", "")
	if !strings.Contains(htmlOut, "841mm 594mm") || !strings.Contains(htmlOut, "LingTopo 系统架构研究院") || !strings.Contains(htmlOut, "LT-2026-09") {
		t.Fatalf("expected engineering HTML to embed A1 size and A6 title block fields")
	}

	// 2. A9 Adaptive PNG Scaling + A5 Sheet 9 + A12 Sheet 10 & Sheet 3 col AA CAB-0001
	pngURL := makeSamplePNGDataURL(2400, 1200)
	lldBytes, _, err := lldSvc.GenerateLLDWorkbook(proj.ID, LLDExportOptions{
		TopologyPNGDataURL:      pngURL,
		IncludeHealthSheet:      true,
		IncludePortAllocSheet:   true,
		IncludeCableLabelsSheet: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	wb, err := excelize.OpenReader(bytes.NewReader(lldBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer wb.Close()
	gotSheets := wb.GetSheetList()
	wantSheets := []string{
		"1.项目总览与拓扑图",
		"2.设备清单与位置规划表",
		"3.物理端口连线表",
		"4.光模块数量统计表",
		"5.线缆与跨机房布线统计表",
		"6.机柜立面排布图",
		"7.设备与板卡采购汇总表",
		"8.设计自检报告",
		"9.全量端口分配表",
		"10.跳线标签打印表",
	}
	if len(gotSheets) != len(wantSheets) {
		t.Fatalf("expected %d sheets in full LLD workbook, got %v", len(wantSheets), gotSheets)
	}
	for i, w := range wantSheets {
		if gotSheets[i] != w {
			t.Fatalf("sheet[%d] = %q, want %q", i, gotSheets[i], w)
		}
	}

	// Verify A9 adaptive PNG scaling across small (20-node-like) and large (200-node-like) captures
	// Small captures must up-scale enough to FILL the 960px overview area (no artificial 1.6 cap).
	smallPNG := decodeDataURLPNG(makeSamplePNGDataURL(400, 200))
	largePNG := decodeDataURLPNG(makeSamplePNGDataURL(3200, 1600))
	smallScale := computeOverviewPNGScale(smallPNG)
	largeScale := computeOverviewPNGScale(largePNG)
	if smallScale < 960.0/400.0 {
		t.Fatalf("expected 400px-wide small PNG to scale up to fill 960px (>=2.4), got %v", smallScale)
	}
	if largeScale >= 0.5 || largeScale < 0.15 {
		t.Fatalf("expected large PNG scale in [0.15, 0.5), got %v", largeScale)
	}
	s3Rows, _ := wb.GetRows("3.物理端口连线表")
	if len(s3Rows) < 5 || len(s3Rows[1]) < 27 || s3Rows[1][26] != "CAB-0001" {
		t.Fatalf("expected Sheet 3 col AA to hold CAB-0001, got row1=%v", s3Rows[1])
	}

	// Standalone A5 Port Allocation & A12 Cable Labels (smb_stack built-in templates total 138 ports (including independent meth), 8 used by 4 links)
	paBytes, _, err := lldSvc.ExportPortAllocationXLSX(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	paWB, _ := excelize.OpenReader(bytes.NewReader(paBytes))
	paRows, _ := paWB.GetRows("全量端口分配表")
	paHeader, _ := paWB.GetCellValue("全量端口分配表", "A1")
	_ = paWB.Close()
	const wantSMBPorts = 138
	if len(paRows) != wantSMBPorts+2 {
		t.Fatalf("expected %d port allocation rows (+2 headers), got %d", wantSMBPorts+2, len(paRows))
	}
	usedCnt := 0
	idleCnt := 0
	for _, r := range paRows[2:] {
		if len(r) > 7 {
			if r[7] == "已占用" {
				usedCnt++
			} else if r[7] == "空闲" {
				idleCnt++
			}
		}
	}
	if usedCnt != 8 || idleCnt != wantSMBPorts-8 {
		t.Fatalf("unexpected port status counts: used=%d idle=%d (want 8 / %d)", usedCnt, idleCnt, wantSMBPorts-8)
	}
	if !strings.Contains(paHeader, "总端口 138 / 已用 8 / 空闲 130") {
		t.Fatalf("unexpected Sheet 9 A1 summary header: %q", paHeader)
	}

	lblBytes, _, err := lldSvc.ExportCableLabelsXLSX(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	lblWB, _ := excelize.OpenReader(bytes.NewReader(lblBytes))
	lblRows, _ := lblWB.GetRows("跳线标签打印表")
	_ = lblWB.Close()
	// smb_stack has 4 links -> 8 A/B rows + 2 header rows = 10
	if len(lblRows) != 10 {
		t.Fatalf("expected 10 rows in Cable Labels XLSX (4 links * 2 + 2 headers), got %d", len(lblRows))
	}

	// 3. A11 Rack Elevation Vector SVG
	svgBytes, _, err := pdfSvc.ExportRackElevationSVG(proj.ID, "")
	if err != nil || !strings.Contains(string(svgBytes), "<svg") || !strings.Contains(string(svgBytes), "C01") {
		t.Fatalf("expected valid rack elevation SVG containing cabinet C01, err=%v", err)
	}

	// 4. A10 One-click Delivery Package ZIP + Export History persistence
	zipBytes, _, err := expCenter.BuildDeliveryPackage(proj.ID, model.DeliveryPackageOptions{
		TopologyPNGDataURL: pngURL,
		TopologySVGMarkup:  `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		PaperSize:          "A2",
		IncludePDF:         false,
	})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "交付清单_MANIFEST.txt") || !strings.Contains(joined, ".xlsx") || !strings.Contains(joined, ".svg") || !strings.Contains(joined, ".ltopo") {
		t.Fatalf("unexpected ZIP contents: %v", names)
	}

	hist, err := expCenter.ListExportHistory(proj.ID)
	if err != nil || len(hist) != 1 {
		t.Fatalf("expected 1 export history record, got %d err=%v", len(hist), err)
	}
	readBack, _, err := expCenter.ReadExportHistoryFile(proj.ID, hist[0].ID)
	if err != nil || len(readBack) != len(zipBytes) {
		t.Fatalf("expected stored ZIP size %d, got %d err=%v", len(zipBytes), len(readBack), err)
	}
	if err := expCenter.DeleteExportHistoryItem(proj.ID, hist[0].ID); err != nil {
		t.Fatal(err)
	}
	histAfter, _ := expCenter.ListExportHistory(proj.ID)
	if len(histAfter) != 0 {
		t.Fatalf("expected history empty after delete, got %d", len(histAfter))
	}
}

func TestPhase5_C7_AllStarterTemplatesHealthy(t *testing.T) {
	_, _, _, _, _, _, _, healthSvc, _, _, _, starterSvc := setupPhase5Env(t)

	tpls := starterSvc.ListStarterTemplates()
	if len(tpls) != 3 {
		t.Fatalf("expected 3 C7 starter templates, got %d", len(tpls))
	}

	for _, st := range tpls {
		proj, err := starterSvc.CreateProjectFromStarter(st.ID, &model.ProjectRegistry{Name: "Starter_" + st.ID})
		if err != nil {
			t.Fatalf("CreateProjectFromStarter(%s) failed: %v", st.ID, err)
		}
		hc, err := healthSvc.RunHealthCheck(proj.ID)
		if err != nil {
			t.Fatalf("HealthCheck(%s) failed: %v", st.ID, err)
		}
		if hc.ErrorCount != 0 {
			t.Fatalf("starter %s produced %d health errors: %+v", st.ID, hc.ErrorCount, hc.Issues)
		}
	}
}
