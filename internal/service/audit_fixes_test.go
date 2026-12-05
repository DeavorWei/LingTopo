package service

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

func TestAuditFixes_RecycleBinPartialRestoreAndAtomicBackupRestore(t *testing.T) {
	cfg, projMgr, _, projSvc, devSvc, _, linkSvc, _, _, _, _, _ := setupPhase5Env(t)
	backupSvc := NewBackupService(projSvc.globalDB, projMgr, cfg.BackupsDir)
	projSvc.SetBackupService(backupSvc)
	projSvc.SetExportsDir(cfg.ExportsDir)

	if strings.Contains(sanitizeBackupReason("foo..bar/baz\\x"), "..") {
		t.Fatalf("expected .. sanitized out of backup reason")
	}

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "RecycleRestoreAudit"})
	if err != nil {
		t.Fatal(err)
	}

	dA, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "SW-A", TemplateID: "builtin_sw_24ge_4x"})
	if err != nil {
		t.Fatal(err)
	}
	dB, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "SW-B", TemplateID: "builtin_sw_24ge_4x"})
	if err != nil {
		t.Fatal(err)
	}
	dC, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "SW-C", TemplateID: "builtin_sw_24ge_4x"})
	if err != nil {
		t.Fatal(err)
	}

	ifA, _ := devSvc.ListDeviceInterfaces(proj.ID, dA.ID)
	ifB, _ := devSvc.ListDeviceInterfaces(proj.ID, dB.ID)
	ifC, _ := devSvc.ListDeviceInterfaces(proj.ID, dC.ID)

	findPort := func(list []model.DeviceInterface, name string) model.DeviceInterface {
		for _, p := range list {
			if p.PortName == name {
				return p
			}
		}
		t.Fatalf("port %s not found", name)
		return model.DeviceInterface{}
	}
	pA := findPort(ifA, "10GE1/0/1")
	pB := findPort(ifB, "10GE1/0/1")
	pC := findPort(ifC, "10GE1/0/1")

	_, err = linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: dA.ID, SrcInterfaceID: pA.ID,
		DstDeviceID: dB.ID, DstInterfaceID: pB.ID,
		PartCategory: "optic_fiber",
		SrcOpticType: "10G-SFP+-SR (多模)",
		DstOpticType: "10G-SFP+-SR (多模)",
		FiberType:    "LC-LC OM3多模双芯光纤",
	}})
	if err != nil {
		t.Fatal(err)
	}

	// Delete SW-A (moves SW-A + link into recycle bin)
	if err := devSvc.DeleteDevice(proj.ID, dA.ID); err != nil {
		t.Fatal(err)
	}

	// Occupy SW-B's port 10GE1/0/1 with SW-C so partial restore hits a port conflict on the link
	conflictRes, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: dC.ID, SrcInterfaceID: pC.ID,
		DstDeviceID: dB.ID, DstInterfaceID: pB.ID,
		PartCategory: "optic_fiber",
		SrcOpticType: "10G-SFP+-SR (多模)",
		DstOpticType: "10G-SFP+-SR (多模)",
		FiberType:    "LC-LC OM3多模双芯光纤",
	}})
	if err != nil {
		t.Fatal(err)
	}

	items, err := backupSvc.ListRecycleBin(proj.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 device item in recycle bin, got %+v err=%v", items, err)
	}
	restored, err := backupSvc.RestoreRecycleBinItem(proj.ID, items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.SkippedLinks) != 1 {
		t.Fatalf("expected 1 skipped link, got %+v", restored)
	}

	// Skipped link must be preserved as an independent 'link' recycle bin entry
	itemsAfter, err := backupSvc.ListRecycleBin(proj.ID)
	if err != nil || len(itemsAfter) != 1 || itemsAfter[0].ItemType != "link" {
		t.Fatalf("expected skipped link preserved as independent 'link' item in recycle bin, got %+v err=%v", itemsAfter, err)
	}

	// Free SW-B's port and perform secondary restore of the preserved link
	if err := linkSvc.DeleteLink(proj.ID, conflictRes[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := backupSvc.RestoreRecycleBinItem(proj.ID, itemsAfter[0].ID); err != nil {
		t.Fatalf("expected secondary restore of preserved link to succeed, got: %v", err)
	}

	// Verify atomic RestoreBackup validation refuses corrupted backup file without clobbering live DB
	corruptPath := filepath.Join(cfg.BackupsDir, proj.ID, "corrupt_fake.ltopo")
	if err := os.MkdirAll(filepath.Dir(corruptPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(corruptPath, []byte("SQLite format 3\x00corrupted-garbage-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := backupSvc.RestoreBackup(proj.ID, "corrupt_fake.ltopo"); err == nil {
		t.Fatalf("expected RestoreBackup to reject corrupted SQLite bytes before touching live project")
	}
	devsStillIntact, err := devSvc.ListDevices(proj.ID)
	if err != nil || len(devsStillIntact) != 3 {
		t.Fatalf("expected live project devices intact after failed restore, got len=%d err=%v", len(devsStillIntact), err)
	}
}

func TestAuditFixes_ExcelUConflictBlocks_And_BatchMoveUCheck(t *testing.T) {
	_, projMgr, dc, projSvc, devSvc, _, _, _, _, _, _, _ := setupPhase5Env(t)
	excelSvc := NewExcelImportService(projMgr, dc)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "UConflictAudit"})
	if err != nil {
		t.Fatal(err)
	}
	u1 := 1
	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "EX-01", TemplateID: "builtin_sw_24ge_4x",
		Region: "R1", Room: "RM1", Cabinet: "A01", UStart: &u1,
	})
	if err != nil {
		t.Fatal(err)
	}
	u1b := 1
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "EX-02", TemplateID: "builtin_sw_24ge_4x",
		Region: "R1", Room: "RM2", Cabinet: "B01", UStart: &u1b,
	})
	if err != nil {
		t.Fatal(err)
	}

	// BatchUpdateDevices moving EX-02 (U1) into RM1/A01 where U1 is already occupied by EX-01 must fail
	rm1 := "RM1"
	cab1 := "A01"
	if _, err := devSvc.BatchUpdateDevices(proj.ID, model.BatchUpdateDevicesRequest{
		DeviceIDs: []string{d2.ID},
		Room:      &rm1,
		Cabinet:   &cab1,
	}); err == nil {
		t.Fatalf("expected BatchUpdateDevices moving EX-02 (U1) into occupied RM1/A01 to fail")
	}

	// Build Excel trying to create DEV-COLLIDE at RM1/A01 U1 -> Preview CanImport=false and Import rejects in tx
	f := excelize.NewFile()
	sheet := "设备"
	f.SetSheetName("Sheet1", sheet)
	for i, h := range []string{"区域", "机房", "机柜", "起始U位", "设备名称", "设备型号"} {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"1", h)
	}
	vals := []any{"R1", "RM1", "A01", "1", "DEV-COLLIDE", d1.Model}
	for i, v := range vals {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"2", v)
	}
	var buf bytes.Buffer
	_ = f.Write(&buf)
	_ = f.Close()

	prev, err := excelSvc.PreviewDevicesExcel(proj.ID, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if prev.UConflictCount == 0 || prev.CanImport {
		t.Fatalf("expected PreviewDevicesExcel UConflictCount>0 and CanImport=false, got %+v", prev)
	}

	rep, err := excelSvc.ImportDevicesExcel(proj.ID, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if rep.CreatedCount != 0 || len(rep.RowErrors) == 0 || !strings.Contains(rep.RowErrors[0], "冲突") {
		t.Fatalf("expected ImportDevicesExcel to reject U conflict row inside transaction, got %+v", rep)
	}
}

func TestAuditFixes_DeliverySheetToggles_BOMPlannedMeters_Aliases_ManualConfirm(t *testing.T) {
	_, projMgr, _, projSvc, devSvc, _, linkSvc, healthSvc, lldSvc, _, expCenter, _ := setupPhase5Env(t)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "MediumFixesAudit"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projSvc.UpdateProjectSettings(proj.ID, model.UpdateProjectSettingsRequest{
		Regions:              []string{"R1"},
		Rooms:                []model.ProjectRoomItem{{Region: "R1", Name: "RM1"}, {Region: "R1", Name: "RM2"}},
		DefaultRackU:         42,
		SetupCompleted:       true,
		AutoRoundCableLength: true,
	}); err != nil {
		t.Fatal(err)
	}
	u1, u5 := 1, 5
	d1, _ := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "C1", TemplateID: "builtin_sw_24ge_4x", Region: "R1", Room: "RM1", Cabinet: "A01", UStart: &u1,
	})
	d2, _ := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "C2", TemplateID: "builtin_sw_24ge_4x", Region: "R1", Room: "RM2", Cabinet: "B01", UStart: &u5,
	})
	ifs1, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	ifs2, _ := devSvc.ListDeviceInterfaces(proj.ID, d2.ID)

	// Bidirectional alias check via matchDeviceInterfaceWithAliases:
	// (a) Full name input against canonical short port on device
	devRec := &planDeviceRecord{ID: d1.ID, Hostname: d1.Hostname}
	shortPortList := []*planInterfaceRecord{{ID: "if1", DeviceID: d1.ID, PortName: "10GE1/0/1"}}
	m1, err := matchDeviceInterfaceWithAliases(devRec, shortPortList, "XGigabitEthernet1/0/1", nil)
	if err != nil || m1 == nil || m1.PortName != "10GE1/0/1" {
		t.Fatalf("expected full->short alias match XGigabitEthernet1/0/1 -> 10GE1/0/1, got m=%+v err=%v", m1, err)
	}
	// (b) Canonical short input against full name port on device
	fullPortList := []*planInterfaceRecord{{ID: "if2", DeviceID: d1.ID, PortName: "XGigabitEthernet1/0/1"}}
	m2, err := matchDeviceInterfaceWithAliases(devRec, fullPortList, "10GE1/0/1", nil)
	if err != nil || m2 == nil || m2.PortName != "XGigabitEthernet1/0/1" {
		t.Fatalf("expected short->full alias match 10GE1/0/1 -> XGigabitEthernet1/0/1, got m=%+v err=%v", m2, err)
	}

	var p1, p2 model.DeviceInterface
	for _, p := range ifs1 {
		if p.PortName == "10GE1/0/1" {
			p1 = p
		}
	}
	for _, p := range ifs2 {
		if p.PortName == "10GE1/0/1" {
			p2 = p
		}
	}
	lenPlanned := 12.0
	created, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: d1.ID, SrcInterfaceID: p1.ID,
		DstDeviceID: d2.ID, DstInterfaceID: p2.ID,
		PartCategory:  "optic_fiber",
		SrcOpticType:  "10G-SFP+-LR (单模)",
		DstOpticType:  "10G-SFP+-SR (多模)",
		FiberType:     "LC-LC OM3多模双芯光纤",
		CableLength:   &lenPlanned,
		ForceOverride: true,
	}})
	if err != nil || len(created) != 1 {
		t.Fatalf("expected forced mismatched SM/MM link to be created, got %+v err=%v", created, err)
	}
	pdb, err := projMgr.GetProjectDB(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	confirmation, err := LoadLinkMediaConfirmation(pdb, created[0].ID)
	if err != nil || confirmation == nil {
		t.Fatalf("expected a structured media confirmation for the forced mismatch, got confirmation=%+v err=%v", confirmation, err)
	}

	// Health check downgrades the SPECIFIC confirmed errors to info instead of error
	hc, err := healthSvc.RunHealthCheck(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if hc.ErrorCount != 0 {
		t.Fatalf("expected [人工确认] cross-room multimode to downgrade R-08 to info (ErrorCount=0), got %+v", hc.Issues)
	}
	downgraded := false
	for _, iss := range hc.Issues {
		if iss.RuleID == "R-08" && iss.Severity == "info" && strings.Contains(iss.Message, "[已人工确认]") {
			downgraded = true
		}
	}
	if !downgraded {
		t.Fatalf("expected an R-08 issue downgraded to info with [已人工确认] marker, got %+v", hc.Issues)
	}

	// A bare remark without structured evidence must NOT downgrade the concrete error.
	if _, err := pdb.Exec("UPDATE project_links SET remark=? WHERE id=?", "备注里随手写了 [人工确认]", created[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.Exec("DELETE FROM link_media_confirmations WHERE link_id=?", created[0].ID); err != nil {
		t.Fatal(err)
	}
	hc2, err := healthSvc.RunHealthCheck(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundUnconfirmedR08 := false
	for _, iss := range hc2.Issues {
		if iss.RuleID == "R-08" && iss.Severity == "info" {
			t.Fatalf("unbound hand-written [人工确认] must not downgrade R-08 to info, got %+v", iss)
		}
		if iss.RuleID == "R-08" && iss.Severity == "error" {
			foundUnconfirmedR08 = true
		}
	}
	if !foundUnconfirmedR08 {
		t.Fatalf("expected R-08 severity=error after replacing remark with unbound [人工确认], got %+v", hc2.Issues)
	}

	// Re-establish the exact current confirmation explicitly; a request note alone cannot upgrade the stored bare marker.
	if _, err := linkSvc.UpdateLink(proj.ID, created[0].ID, CreateLinkInput{
		PartCategory:  created[0].PartCategory,
		SrcOpticType:  created[0].SrcOpticType,
		DstOpticType:  created[0].DstOpticType,
		FiberType:     created[0].FiberType,
		CableLength:   &lenPlanned,
		Remark:        created[0].Remark,
		ForceOverride: true,
	}); err != nil {
		t.Fatalf("expected explicit force to establish the current stored confirmation, got: %v", err)
	}

	// Update non-media field (cable_length) without ForceOverride must succeed after explicit confirmation.
	newLen := 18.0
	if _, err := linkSvc.UpdateLink(proj.ID, created[0].ID, CreateLinkInput{
		SrcDeviceID:    d1.ID,
		SrcInterfaceID: p1.ID,
		DstDeviceID:    d2.ID,
		DstInterfaceID: p2.ID,
		PartCategory:   created[0].PartCategory,
		SrcOpticType:   created[0].SrcOpticType,
		DstOpticType:   created[0].DstOpticType,
		FiberType:      created[0].FiberType,
		CableLength:    &newLen,
		LinkUsage:      "normal",
		Remark:         created[0].Remark,
		ForceOverride:  false,
	}); err != nil {
		t.Fatalf("expected non-media edit on [人工确认] link without ForceOverride to succeed, got: %v", err)
	}

	// Sheet 5-1 cumulative meters should match PlannedMeters (18), not rounded TotalMeters (20)
	bom, err := linkSvc.GetBOMSummary(proj.ID)
	if err != nil || len(bom.CablePurchase) == 0 || bom.CablePurchase[0].PlannedMeters != 18 || bom.CablePurchase[0].TotalMeters != 20 {
		t.Fatalf("expected PlannedMeters=18 and TotalMeters=20, got %+v err=%v", bom.CablePurchase, err)
	}
	fBOM := excelize.NewFile()
	defer fBOM.Close()
	stBOM := buildLLDStyles(fBOM)
	lldSvc.buildSheet5CablesBOM(fBOM, "Sheet1", stBOM, bom, 0)
	cumVal, _ := fBOM.GetCellValue("Sheet1", "F3")
	if cumVal != "18" {
		t.Fatalf("expected Sheet 5-1 cumulative meters col F3 = '18' (PlannedMeters), got %q", cumVal)
	}

	// Delivery ZIP toggles false -> Excel inside ZIP has only 7 sheets
	fVal := false
	zipBytes, _, err := expCenter.BuildDeliveryPackage(proj.ID, model.DeliveryPackageOptions{
		IncludePDF:              false,
		IncludeHealthSheet:      &fVal,
		IncludePortAllocSheet:   &fVal,
		IncludeCableLabelsSheet: &fVal,
	})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatal(err)
	}
	var xlsxBytes []byte
	xlsxCount := 0
	for _, zf := range zr.File {
		if strings.HasSuffix(zf.Name, ".xlsx") {
			xlsxCount++
			rc, _ := zf.Open()
			var b bytes.Buffer
			_, _ = b.ReadFrom(rc)
			_ = rc.Close()
			xlsxBytes = b.Bytes()
		}
	}
	if xlsxCount != 1 || len(xlsxBytes) == 0 {
		t.Fatalf("expected exactly 1 LLD xlsx inside delivery ZIP when IncludeCableLabelsSheet=false, got xlsxCount=%d", xlsxCount)
	}
	wbZip, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer wbZip.Close()
	if len(wbZip.GetSheetList()) != 7 {
		t.Fatalf("expected 7 sheets when all optional sheet flags are false, got %v", wbZip.GetSheetList())
	}
}

func TestAuditFixes_StarterTrim_AnnotationPatch_SVGSanitize_DiffSerial_FilteredTable(t *testing.T) {
	cfg, projMgr, _, projSvc, devSvc, _, linkSvc, _, lldSvc, _, _, starterSvc := setupPhase5Env(t)
	canvasSvc := NewCanvasService(projMgr)
	backupSvc := NewBackupService(projSvc.globalDB, projMgr, cfg.BackupsDir)
	projSvc.SetBackupService(backupSvc)
	diffSvc := NewDesignDiffService(projMgr, projSvc, backupSvc)

	// Starter template ID with spaces still populates full starter devices & links
	proj, err := starterSvc.CreateProjectFromStarter(" smb_stack ", &model.ProjectRegistry{Name: "TrimStarter"})
	if err != nil {
		t.Fatal(err)
	}
	devs, _ := devSvc.ListDevices(proj.ID)
	links, _ := linkSvc.ListLinks(proj.ID)
	if len(devs) != 5 || len(links) != 4 {
		t.Fatalf("expected trimmed starter ID to populate 5 devs & 4 links, got %d/%d", len(devs), len(links))
	}

	// Annotation partial update preserves omitted X/Y
	ann, err := canvasSvc.CreateAnnotation(proj.ID, &model.CanvasAnnotation{
		Kind: "text", Title: "OrigTitle", Content: "Body", X: 250, Y: 400,
	})
	if err != nil {
		t.Fatal(err)
	}
	newTitle := "RenamedTitle"
	updatedAnn, err := canvasSvc.UpdateAnnotation(proj.ID, ann.ID, &model.CanvasAnnotationPatch{Title: &newTitle})
	if err != nil || updatedAnn.Title != newTitle || updatedAnn.X != 250 || updatedAnn.Y != 400 {
		t.Fatalf("expected partial annotation patch to preserve X=250/Y=400, got %+v err=%v", updatedAnn, err)
	}

	// sanitizeSVGMarkup strips XSS payloads but PRESERVES foreignObject blocks
	// (draw.io/Inkscape text labels live inside them) with their dangerous inner content removed.
	dirtySVG := `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><script>alert(2)</script><foreignObject><div>x</div></foreignObject><a xlink:href="javascript:alert(3)"><rect width="10" height="10"/></a><a xlink:href="&#106;avascript:alert(4)"><rect width="10" height="10"/></a><style>.e{fill:url("file:///etc/passwd")}</style><style>.f{fill:url(javascript:alert(5))}</style></svg>`
	cleanSVG := sanitizeSVGMarkup(dirtySVG)
	for _, bad := range []string{"<script", "onload=", "javascript:", "file:", "alert("} {
		if strings.Contains(strings.ToLower(cleanSVG), strings.ToLower(bad)) {
			t.Fatalf("expected sanitizeSVGMarkup to strip %q, got %s", bad, cleanSVG)
		}
	}
	if !strings.Contains(cleanSVG, "<foreignObject") || !strings.Contains(cleanSVG, "<div>x</div>") {
		t.Fatalf("expected foreignObject content to be preserved after sanitization, got %s", cleanSVG)
	}

	// DesignDiff tracks SerialNo changes
	b1, err := backupSvc.CreateBackup(proj.ID, "before_sn")
	if err != nil {
		t.Fatal(err)
	}
	target := devs[0]
	if _, err := devSvc.UpdateDevice(proj.ID, target.ID, UpdateDeviceRequest{
		Hostname: target.Hostname, SerialNo: "SN-CHANGED-999",
		Region: target.Region, Room: target.Room, Cabinet: target.Cabinet, UStart: target.UStart,
	}); err != nil {
		t.Fatal(err)
	}
	diffRep, err := diffSvc.CompareSnapshots(proj.ID, b1.Filename, "current")
	if err != nil || diffRep.ModifiedDevices == 0 {
		t.Fatalf("expected CompareSnapshots to detect SerialNo modification, got %+v err=%v", diffRep, err)
	}
	foundSN := false
	for _, dd := range diffRep.DeviceDiffs {
		for _, ch := range dd.Changes {
			if ch.Field == "serial_no" && ch.After == "SN-CHANGED-999" {
				foundSN = true
			}
		}
	}
	if !foundSN {
		t.Fatalf("expected serial_no field diff in %+v", diffRep.DeviceDiffs)
	}

	// Filtered table export returns only matching filtered rows
	filteredBytes, _, err := lldSvc.ExportTableXLSXFiltered(proj.ID, "devices", TableExportFilter{Keyword: "BR-FW-01"})
	if err != nil {
		t.Fatal(err)
	}
	fwWB, err := excelize.OpenReader(bytes.NewReader(filteredBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer fwWB.Close()
	rows, _ := fwWB.GetRows("设备位置台账")
	if len(rows) != 2 {
		t.Fatalf("expected 1 filtered device row + header = 2 rows, got %d (%v)", len(rows), rows)
	}
}

// TestAuditFixes_HARulesR12R13_PositiveCases covers HA rule positive cases that previously had
// no e2e assertions at all: R-12 (DAD without peer-link) and R-13 (single stack-link).
func TestAuditFixes_HARulesR12R13_PositiveCases(t *testing.T) {
	_, _, _, projSvc, devSvc, _, linkSvc, healthSvc, _, _, _, _ := setupPhase5Env(t)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "HARulesAudit"})
	if err != nil {
		t.Fatal(err)
	}
	u1, u2, u3, u4 := 1, 2, 3, 4
	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "STK-01", TemplateID: "builtin_sw_24ge_4x", Region: "R1", Room: "RM1", Cabinet: "A01", UStart: &u1})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "STK-02", TemplateID: "builtin_sw_24ge_4x", Region: "R1", Room: "RM1", Cabinet: "A01", UStart: &u2})
	if err != nil {
		t.Fatal(err)
	}
	d3, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "DAD-01", TemplateID: "builtin_sw_24ge_4x", Region: "R1", Room: "RM1", Cabinet: "A02", UStart: &u3})
	if err != nil {
		t.Fatal(err)
	}
	d4, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "DAD-02", TemplateID: "builtin_sw_24ge_4x", Region: "R1", Room: "RM1", Cabinet: "A02", UStart: &u4})
	if err != nil {
		t.Fatal(err)
	}
	if1, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	if2, _ := devSvc.ListDeviceInterfaces(proj.ID, d2.ID)
	if3, _ := devSvc.ListDeviceInterfaces(proj.ID, d3.ID)
	if4, _ := devSvc.ListDeviceInterfaces(proj.ID, d4.ID)
	findPort := func(list []model.DeviceInterface, name string) string {
		for _, p := range list {
			if p.PortName == name {
				return p.ID
			}
		}
		t.Fatalf("port %s not found", name)
		return ""
	}

	// Single stack-link between STK-01/STK-02 -> R-13 (no redundancy)
	if _, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: d1.ID, SrcInterfaceID: findPort(if1, "10GE1/0/1"),
		DstDeviceID: d2.ID, DstInterfaceID: findPort(if2, "10GE1/0/1"),
		PartCategory: "stack_cable", LinkUsage: "stack-link", ForceOverride: true,
	}}); err != nil {
		t.Fatal(err)
	}
	// Isolated DAD link without peer-link -> R-12
	if _, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: d3.ID, SrcInterfaceID: findPort(if3, "ETH"),
		DstDeviceID: d4.ID, DstInterfaceID: findPort(if4, "ETH"),
		PartCategory: "rj45_cable", LinkUsage: "dad",
	}}); err != nil {
		t.Fatal(err)
	}

	hc, err := healthSvc.RunHealthCheck(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sawR12, sawR13 bool
	for _, iss := range hc.Issues {
		switch iss.RuleID {
		case "R-12":
			sawR12 = true
			if iss.Severity != "warning" || !strings.Contains(iss.Message, "DAD-01") || !strings.Contains(iss.Message, "peer-link") {
				t.Fatalf("unexpected R-12 issue content: %+v", iss)
			}
		case "R-13":
			sawR13 = true
			if iss.Severity != "warning" || !strings.Contains(iss.Message, "STK-01") || !strings.Contains(iss.Message, "stack-link") {
				t.Fatalf("unexpected R-13 issue content: %+v", iss)
			}
		}
	}
	if !sawR12 || !sawR13 {
		t.Fatalf("expected both R-12 and R-13 positive-case issues, got R12=%v R13=%v issues=%+v", sawR12, sawR13, hc.Issues)
	}
}

// TestAuditFixes_A9OverviewPNGScaleFillsWidth pins A9 acceptance: small topology captures
// (<600px wide) must be up-scaled enough to fill Sheet 1's 960px overview area.
func TestAuditFixes_A9OverviewPNGScaleFillsWidth(t *testing.T) {
	small := makeSamplePNGDataURL(400, 200)
	scale := computeOverviewPNGScale(decodeDataURLPNG(small))
	if scale < 960.0/400.0 {
		t.Fatalf("expected 400px-wide capture to scale up to fill 960px (>=2.4), got %v", scale)
	}
	tiny := makeSamplePNGDataURL(1024, 4096)
	if s := computeOverviewPNGScale(decodeDataURLPNG(tiny)); s > 620.0/1024.0+0.001 {
		t.Fatalf("expected tall capture to stay height-bound, got %v", s)
	}
}
