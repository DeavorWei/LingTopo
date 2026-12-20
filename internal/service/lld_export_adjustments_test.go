package service

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

func assertWorkbookNoWrapAndNoCustomRowHeight(t *testing.T, label string, xlsxBytes []byte) {
	t.Helper()
	wb, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatalf("%s: open workbook failed: %v", label, err)
	}
	defer wb.Close()

	checkedStyles := make(map[int]bool)
	for _, sheet := range wb.GetSheetList() {
		rows, err := wb.GetRows(sheet)
		if err != nil {
			t.Fatalf("%s [%s]: GetRows failed: %v", label, sheet, err)
		}
		for rIdx, row := range rows {
			for cIdx := range row {
				cell, _ := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
				sid, err := wb.GetCellStyle(sheet, cell)
				if err != nil || sid == 0 || checkedStyles[sid] {
					continue
				}
				checkedStyles[sid] = true
				st, err := wb.GetStyle(sid)
				if err != nil || st == nil || st.Alignment == nil {
					continue
				}
				if st.Alignment.WrapText {
					t.Fatalf("%s [%s] cell %s (style %d) unexpectedly has WrapText=true", label, sheet, cell, sid)
				}
			}
		}
	}

	zr, err := zip.NewReader(bytes.NewReader(xlsxBytes), int64(len(xlsxBytes)))
	if err != nil {
		t.Fatalf("%s: open zip failed: %v", label, err)
	}
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "xl/worksheets/sheet") || !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("%s: open %s failed: %v", label, f.Name, err)
		}
		body, _ := io.ReadAll(rc)
		_ = rc.Close()
		if bytes.Contains(body, []byte(`customHeight="1"`)) || bytes.Contains(body, []byte(`customHeight="true"`)) {
			t.Fatalf("%s [%s]: found hardcoded customHeight row attribute", label, f.Name)
		}
	}
}

func TestLLDExportAdjustments_AllExportersAndSubTablesAndRack(t *testing.T) {
	e := newIOTagsFixture(t)
	racksSvc := NewRackService(e.manager)
	planSvc := NewTopologyPlanService(e.manager, e.center)
	diffSvc := NewDesignDiffService(e.manager, e.projects, e.backups)

	u10 := 10
	u20 := 20
	u30 := 30
	longHost := "DC-Core-Aggregation-Switch-VeryLongName-01"
	devA1 := e.createRackDev(t, longHost, "核心区", "RM-A", "A01", &u10, 2, model.RackSlotFull)
	devA2 := e.createRackDev(t, "RM-A-SW-02", "核心区", "RM-A", "A01", &u20, 1, model.RackSlotLeft)
	devA3 := e.createRackDev(t, "RM-A-SW-03", "核心区", "RM-A", "A01", &u20, 1, model.RackSlotRight)
	devB1 := e.createRackDev(t, "RM-B-SW-01", "汇聚区", "RM-B", "B01", &u30, 1, model.RackSlotFull)

	e.createTestOpticLink(t, devA1.ID, devA2.ID, "10G-SR", "10G-SR", "OM3-LC", ptrFloat64(3))
	e.createTestOpticLink(t, devA1.ID, devA3.ID, "10G-SR", "10G-SR", "OM3-LC", ptrFloat64(5))
	e.createTestOpticLink(t, devA1.ID, devB1.ID, "10G-LR", "10G-LR", "OS2-LC", nil)

	_ = racksSvc

	// 1. Full LLD Workbook
	lldBytes, _, err := e.lld.GenerateLLDWorkbook(e.project.ID, LLDExportOptions{
		IncludeHealthSheet:      true,
		IncludePortAllocSheet:   true,
		IncludeCableLabelsSheet: true,
	})
	if err != nil {
		t.Fatalf("GenerateLLDWorkbook failed: %v", err)
	}
	assertWorkbookNoWrapAndNoCustomRowHeight(t, "LLDWorkbook", lldBytes)

	wb, err := excelize.OpenReader(bytes.NewReader(lldBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer wb.Close()

	// Verify auto-fit widened Sheet 2 hostname column for longHost while keeping Col A compact
	s2HostW, _ := wb.GetColWidth("2.设备清单与位置规划表", "H")
	if s2HostW < float64(len(longHost)) {
		t.Fatalf("Sheet 2 hostname column not auto-fitted: width=%v len=%d", s2HostW, len(longHost))
	}
	s2SeqW, _ := wb.GetColWidth("2.设备清单与位置规划表", "A")
	if s2SeqW > 14 {
		t.Fatalf("Sheet 2 seq column unexpectedly bloated: width=%v", s2SeqW)
	}

	// Verify Item 2: Sheet 4 has 4-1, 4-2 (4 cols), and 4-3
	assertSheet4Tables(t, wb, "4.光模块数量统计表")

	// Verify Item 3: Sheet 5 has 5-1, 5-2 (cross-room grouped under "跨机房" last), 5-3, 5-4
	assertSheet5Tables(t, wb, "5.线缆与跨机房布线统计表")

	// Verify Item 4 & Item 5: Sheet 6 rack elevation
	s6 := "6.机柜立面排布图"
	// Spacer column D (col 4) should stay at 3
	spacerW, _ := wb.GetColWidth(s6, "D")
	if spacerW != 3 {
		t.Fatalf("Sheet 6 spacer column D width=%v, want 3", spacerW)
	}

	merges, _ := wb.GetMergeCells(s6)
	mergeByStart := make(map[string]excelize.MergeCell)
	for _, m := range merges {
		mergeByStart[m.GetStartAxis()] = m
	}

	// Find header row for cabinet A01
	s6Rows, _ := wb.GetRows(s6)
	headerRow := 0
	for rIdx, row := range s6Rows {
		for _, val := range row {
			if strings.Contains(val, "机柜 A01 (42U)") {
				headerRow = rIdx + 1
				break
			}
		}
		if headerRow > 0 {
			break
		}
	}
	if headerRow == 0 {
		t.Fatalf("Sheet 6 missing cabinet A01 header")
	}
	topURow := headerRow + 1
	// Empty U42 row should be merged across B:C with no border and no fill
	emptyRow := topURow
	emptyStart := "B" + itoa(emptyRow)
	emptyEnd := "C" + itoa(emptyRow)
	if mc, ok := mergeByStart[emptyStart]; !ok || mc.GetEndAxis() != emptyEnd {
		t.Fatalf("Sheet 6 empty U42 row not merged %s:%s, got %+v", emptyStart, emptyEnd, mc)
	}
	emptySID, _ := wb.GetCellStyle(s6, emptyStart)
	emptySt, _ := wb.GetStyle(emptySID)
	if emptySt != nil && len(emptySt.Border) > 0 {
		t.Fatalf("Sheet 6 empty U42 style unexpectedly has borders: %+v", emptySt.Border)
	}
	if emptySt != nil && (emptySt.Fill.Pattern != 0 || len(emptySt.Fill.Color) > 0) {
		t.Fatalf("Sheet 6 empty U42 style unexpectedly has fill: %+v", emptySt.Fill)
	}
	emptyEndSID, _ := wb.GetCellStyle(s6, emptyEnd)
	emptyEndSt, _ := wb.GetStyle(emptyEndSID)
	if emptyEndSt != nil && (emptyEndSt.Fill.Pattern != 0 || len(emptyEndSt.Fill.Color) > 0) {
		t.Fatalf("Sheet 6 empty U42 right edge unexpectedly has fill: %+v", emptyEndSt.Fill)
	}
	if emptyEndSt == nil || len(emptyEndSt.Border) != 1 || emptyEndSt.Border[0].Type != "right" || emptyEndSt.Border[0].Style != 2 || !isOuterBorderColor(emptyEndSt.Border[0].Color) {
		t.Fatalf("Sheet 6 empty U42 right edge must have only outer right border: %+v", emptyEndSt)
	}
	assertTableOuterBorder(t, wb, s6, 1, headerRow, 3, topURow+42)

	// Verify outer borders on Sheet 1, Sheet 2 and Sheet 3
	assertTableOuterBorder(t, wb, "1.项目总览与拓扑图", 2, 2, 7, 2)
	assertTableOuterBorder(t, wb, "1.项目总览与拓扑图", 2, 4, 7, 5)
	assertTableOuterBorder(t, wb, "1.项目总览与拓扑图", 2, 7, 7, 10)
	assertTableOuterBorder(t, wb, "1.项目总览与拓扑图", 2, 12, 7, 15)
	assertTableOuterBorder(t, wb, "2.设备清单与位置规划表", 1, 1, 19, 5)
	assertTableOuterBorder(t, wb, "3.物理端口连线表", 1, 1, 27, 4)
	assertTableOuterBorder(t, wb, "4.光模块数量统计表", 1, 1, 7, 5)
	assertTableOuterBorder(t, wb, "5.线缆与跨机房布线统计表", 1, 1, 6, 6)
	assertTableOuterBorder(t, wb, "7.设备与板卡采购汇总表", 1, 1, 12, 5)
	assertTableOuterBorder(t, wb, "10.跳线标签打印表", 1, 1, 11, 8)

	// Full-width 2U device at U10-U11: label must be ONLY hostname and keep borders
	devA1Top := topURow + (42 - 11)
	devA1Bot := topURow + (42 - 10)
	a1Cell := "B" + itoa(devA1Top)
	a1Val, _ := wb.GetCellValue(s6, a1Cell)
	if a1Val != longHost {
		t.Fatalf("Sheet 6 2U device cell = %q, want %q", a1Val, longHost)
	}
	if mc, ok := mergeByStart[a1Cell]; !ok || mc.GetEndAxis() != "C"+itoa(devA1Bot) {
		t.Fatalf("Sheet 6 2U device merge mismatch: got %+v", mc)
	}
	a1SID, _ := wb.GetCellStyle(s6, a1Cell)
	a1St, _ := wb.GetStyle(a1SID)
	if a1St == nil || len(a1St.Border) == 0 {
		t.Fatalf("Sheet 6 device block must keep borders")
	}

	// Half-width left+right pair at U20: separate cells, hostname only, keep borders
	u20Row := topURow + (42 - 20)
	leftVal, _ := wb.GetCellValue(s6, "B"+itoa(u20Row))
	rightVal, _ := wb.GetCellValue(s6, "C"+itoa(u20Row))
	if leftVal != "RM-A-SW-02" || rightVal != "RM-A-SW-03" {
		t.Fatalf("Sheet 6 half-width U20 got left=%q right=%q", leftVal, rightVal)
	}
	if _, merged := mergeByStart["B"+itoa(u20Row)]; merged {
		t.Fatalf("Sheet 6 half-width U20 must not merge left and right")
	}
	lSID, _ := wb.GetCellStyle(s6, "B"+itoa(u20Row))
	lSt, _ := wb.GetStyle(lSID)
	if lSt == nil || len(lSt.Border) == 0 {
		t.Fatalf("Sheet 6 half-width device block must keep borders")
	}

	// Standalone table exports
	for _, tab := range []string{"devices", "links", "optics", "cables", "ports", "oob", "procurement"} {
		data, _, err := e.lld.ExportTableXLSX(e.project.ID, tab)
		if err != nil {
			t.Fatalf("ExportTableXLSX(%s) failed: %v", tab, err)
		}
		assertWorkbookNoWrapAndNoCustomRowHeight(t, "ExportTable:"+tab, data)
		if tab == "optics" {
			twb, _ := excelize.OpenReader(bytes.NewReader(data))
			assertSheet4Tables(t, twb, "光模块BOM")
			_ = twb.Close()
		}
		if tab == "cables" {
			twb, _ := excelize.OpenReader(bytes.NewReader(data))
			assertSheet5Tables(t, twb, "线缆与跨机房统计")
			_ = twb.Close()
		}
	}

	// Standalone Port Allocation & Cable Labels
	paBytes, _, err := e.lld.ExportPortAllocationXLSX(e.project.ID)
	if err != nil {
		t.Fatalf("ExportPortAllocationXLSX failed: %v", err)
	}
	assertWorkbookNoWrapAndNoCustomRowHeight(t, "ExportPortAllocationXLSX", paBytes)

	clBytes, _, err := e.lld.ExportCableLabelsXLSX(e.project.ID)
	if err != nil {
		t.Fatalf("ExportCableLabelsXLSX failed: %v", err)
	}
	assertWorkbookNoWrapAndNoCustomRowHeight(t, "ExportCableLabelsXLSX", clBytes)

	// Device import template
	tplBytes, err := e.excel.GenerateDeviceImportTemplate()
	if err != nil {
		t.Fatalf("GenerateDeviceImportTemplate failed: %v", err)
	}
	assertWorkbookNoWrapAndNoCustomRowHeight(t, "DeviceImportTemplate", tplBytes)

	// Topology plan template
	topoTplBytes, err := planSvc.GenerateLinkPlanTemplate(e.project.ID)
	if err != nil {
		t.Fatalf("GenerateLinkPlanTemplate failed: %v", err)
	}
	assertWorkbookNoWrapAndNoCustomRowHeight(t, "LinkPlanTemplate", topoTplBytes)

	// Diff export
	snap, err := e.backups.CreateBackup(e.project.ID, "base")
	if err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}
	diffBytes, _, err := diffSvc.ExportDesignDiffXLSX(e.project.ID, snap.ID, "current")
	if err != nil {
		t.Fatalf("ExportDesignDiffXLSX failed: %v", err)
	}
	assertWorkbookNoWrapAndNoCustomRowHeight(t, "DiffXLSX", diffBytes)
}

func assertSheet4Tables(t *testing.T, wb *excelize.File, sheet string) {
	t.Helper()
	rows, err := wb.GetRows(sheet)
	if err != nil {
		t.Fatalf("GetRows(%s) failed: %v", sheet, err)
	}
	has41, has42, has43 := false, false, false
	idx42 := -1
	for i, r := range rows {
		if len(r) == 0 {
			continue
		}
		if strings.Contains(r[0], "表 4-1：") {
			has41 = true
		}
		if strings.Contains(r[0], "表 4-2：按机房光模块种类数量统计表") {
			has42 = true
			idx42 = i
		}
		if strings.Contains(r[0], "表 4-3：按机房与设备维度领用明细表") {
			has43 = true
		}
	}
	if !has41 || !has42 || !has43 {
		t.Fatalf("%s missing expected sub-tables: 4-1=%v 4-2=%v 4-3=%v", sheet, has41, has42, has43)
	}
	hdr := rows[idx42+1]
	wantHdr := []string{"序号", "所属机房", "光模块型号", "需求数量(个)"}
	if len(hdr) != 4 || hdr[0] != wantHdr[0] || hdr[1] != wantHdr[1] || hdr[2] != wantHdr[2] || hdr[3] != wantHdr[3] {
		t.Fatalf("%s 表 4-2 header = %v, want %v", sheet, hdr, wantHdr)
	}
	// Expect RM-A 10G-LR=1, RM-A 10G-SR=4, RM-B 10G-LR=1, total=6
	found := make(map[string]string)
	total := ""
	for i := idx42 + 2; i < len(rows); i++ {
		r := rows[i]
		if len(r) == 0 || r[0] == "" {
			break
		}
		if r[0] == "光模块/光电模块总计" {
			total = r[3]
			break
		}
		found[r[1]+"::"+r[2]] = r[3]
	}
	if found["RM-A::10G-SR"] != "4" || found["RM-A::10G-LR"] != "1" || found["RM-B::10G-LR"] != "1" || total != "6" {
		t.Fatalf("%s 表 4-2 wrong counts: %v total=%s", sheet, found, total)
	}
}

func assertSheet5Tables(t *testing.T, wb *excelize.File, sheet string) {
	t.Helper()
	rows, err := wb.GetRows(sheet)
	if err != nil {
		t.Fatalf("GetRows(%s) failed: %v", sheet, err)
	}
	has51, has52, has53, has54 := false, false, false, false
	idx52 := -1
	for i, r := range rows {
		if len(r) == 0 {
			continue
		}
		if strings.Contains(r[0], "表 5-1：") {
			has51 = true
		}
		if strings.Contains(r[0], "表 5-2：按机房线缆类型与数量统计表") {
			has52 = true
			idx52 = i
		}
		if strings.Contains(r[0], "表 5-3：跨区域 / 跨机房主干布线路由统计表") {
			has53 = true
		}
		if strings.Contains(r[0], "表 5-4：同机房跨机柜布线统计表") {
			has54 = true
		}
	}
	if !has51 || !has52 || !has53 || !has54 {
		t.Fatalf("%s missing expected sub-tables: 5-1=%v 5-2=%v 5-3=%v 5-4=%v", sheet, has51, has52, has53, has54)
	}
	var dataRows [][]string
	totalCount, totalMeters := "", ""
	for i := idx52 + 2; i < len(rows); i++ {
		r := rows[i]
		if len(r) == 0 || r[0] == "" {
			break
		}
		if r[0] == "线缆总计" {
			totalCount = r[3]
			totalMeters = r[4]
			break
		}
		dataRows = append(dataRows, r)
	}
	if len(dataRows) != 2 {
		t.Fatalf("%s 表 5-2 expected 2 room rows, got %v", sheet, dataRows)
	}
	// Normal room RM-A first, 跨机房 last
	if dataRows[0][1] != "RM-A" || dataRows[0][2] != "OM3-LC" || dataRows[0][3] != "2" || dataRows[0][4] != "8" {
		t.Fatalf("%s 表 5-2 row 0 mismatch: %v", sheet, dataRows[0])
	}
	if dataRows[1][1] != "跨机房" || dataRows[1][2] != "OS2-LC" || dataRows[1][3] != "1" || dataRows[1][4] != "-" {
		t.Fatalf("%s 表 5-2 row 1 mismatch: %v", sheet, dataRows[1])
	}
	if totalCount != "3" || totalMeters != "8" {
		t.Fatalf("%s 表 5-2 total mismatch: count=%s meters=%s", sheet, totalCount, totalMeters)
	}
}

func (e *ioTagsFixture) createRackDev(t *testing.T, hostname, region, room, cab string, uStart *int, uHeight int, slot string) model.ProjectDevice {
	t.Helper()
	dev, err := e.devices.CreateDevice(e.project.ID, CreateDeviceRequest{
		Hostname:   hostname,
		TemplateID: "builtin_sw_24ge_4x",
		Region:     region,
		Room:       room,
		Cabinet:    cab,
		UStart:     uStart,
		UHeight:    uHeight,
		RackSlot:   slot,
	})
	if err != nil {
		t.Fatalf("createRackDev(%s) failed: %v", hostname, err)
	}
	return *dev
}

func (e *ioTagsFixture) createTestOpticLink(t *testing.T, srcDevID, dstDevID, srcOptic, dstOptic, fiber string, length *float64) {
	t.Helper()
	srcIfs, err := e.devices.ListDeviceInterfaces(e.project.ID, srcDevID)
	if err != nil {
		t.Fatal(err)
	}
	dstIfs, err := e.devices.ListDeviceInterfaces(e.project.ID, dstDevID)
	if err != nil {
		t.Fatal(err)
	}
	var srcPort, dstPort string
	for _, p := range srcIfs {
		if p.OccupiedLinkID == nil && strings.Contains(p.PortName, "10GE") {
			srcPort = p.ID
			break
		}
	}
	for _, p := range dstIfs {
		if p.OccupiedLinkID == nil && strings.Contains(p.PortName, "10GE") {
			dstPort = p.ID
			break
		}
	}
	if srcPort == "" || dstPort == "" {
		t.Fatalf("no free 10GE port found for %s -> %s", srcDevID, dstDevID)
	}
	_, err = e.links.CreateLinks(e.project.ID, []CreateLinkInput{{
		SrcDeviceID:    srcDevID,
		SrcInterfaceID: srcPort,
		DstDeviceID:    dstDevID,
		DstInterfaceID: dstPort,
		PartCategory:   "optic_fiber",
		SrcOpticType:   srcOptic,
		DstOpticType:   dstOptic,
		FiberType:      fiber,
		CableLength:    length,
		ForceOverride:  true,
	}})
	if err != nil {
		t.Fatalf("createTestOpticLink failed: %v", err)
	}
}

func ptrFloat64(v float64) *float64 { return &v }

func itoa(v int) string {
	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = digits[v%10]
		v /= 10
	}
	return string(buf[i:])
}

func isOuterBorderColor(color string) bool {
	c := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(color), "#"))
	return c == "334155" || c == "FF334155"
}

func assertCellHasOuterSide(t *testing.T, wb *excelize.File, sheet string, col, row int, side string) {
	t.Helper()
	cell, _ := excelize.CoordinatesToCellName(col, row)
	sid, err := wb.GetCellStyle(sheet, cell)
	if err != nil {
		t.Fatalf("%s %s: GetCellStyle failed: %v", sheet, cell, err)
	}
	st, err := wb.GetStyle(sid)
	if err != nil || st == nil {
		t.Fatalf("%s %s: GetStyle(%d) failed: %v", sheet, cell, sid, err)
	}
	for _, b := range st.Border {
		if b.Type == side && b.Style == 2 && isOuterBorderColor(b.Color) {
			return
		}
	}
	t.Fatalf("%s %s: missing outer %s border (style=2, color=#334155), got %+v", sheet, cell, side, st.Border)
}

func assertTableOuterBorder(t *testing.T, wb *excelize.File, sheet string, startCol, startRow, endCol, endRow int) {
	t.Helper()
	for c := startCol; c <= endCol; c++ {
		assertCellHasOuterSide(t, wb, sheet, c, startRow, "top")
		assertCellHasOuterSide(t, wb, sheet, c, endRow, "bottom")
	}
	for r := startRow; r <= endRow; r++ {
		assertCellHasOuterSide(t, wb, sheet, startCol, r, "left")
		assertCellHasOuterSide(t, wb, sheet, endCol, r, "right")
	}
}
