package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/filter"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// LLDExportService generates the comprehensive Excel LLD deliverable (Sheets 1-6 + Sheet 7 Procurement + optional Sheet 8 Health Check).
type LLDExportService struct {
	projSvc    *ProjectService
	devSvc     *DeviceService
	linkSvc    *LinkService
	rackSvc    *RackService
	devCenter  *DeviceCenterService
	networkSvc *NetworkService
}

func (s *LLDExportService) SetNetworkService(n *NetworkService) {
	s.networkSvc = n
}

func NewLLDExportService(projSvc *ProjectService, devSvc *DeviceService, linkSvc *LinkService, rackSvc *RackService, devCenter *DeviceCenterService) *LLDExportService {
	return &LLDExportService{
		projSvc:   projSvc,
		devSvc:    devSvc,
		linkSvc:   linkSvc,
		rackSvc:   rackSvc,
		devCenter: devCenter,
	}
}

// LLDExportOptions carries optional topology image data and A1/A2/A5/A12 export parameters.
type LLDExportOptions struct {
	TopologyPNGDataURL      string  `json:"topology_png_data_url"`
	IncludeHealthSheet      bool    `json:"include_health_sheet"`
	IncludePortAllocSheet   bool    `json:"include_port_alloc_sheet"`
	IncludeCableLabelsSheet bool    `json:"include_cable_labels_sheet"`
	IncludeNetworkSheets    *bool   `json:"include_network_sheets,omitempty"`
	OpticSpareRatio         float64 `json:"optic_spare_ratio"`
	CableSpareRatio         float64 `json:"cable_spare_ratio"`
}

type outerBorderKey struct {
	baseID int
	mask   uint8
}

const (
	outerMaskTop    uint8 = 1 << 0
	outerMaskBottom uint8 = 1 << 1
	outerMaskLeft   uint8 = 1 << 2
	outerMaskRight  uint8 = 1 << 3
	outerBorderHex        = "#334155"
)

type lldStyleBundle struct {
	titleBanner   int
	sectionHeader int
	thNavy        int
	thTeal        int
	thSlate       int
	thGreen       int
	tdNormal      int
	tdCenter      int
	tdWarnAmber   int
	tdAlertRed    int
	tdPassGreen   int
	tdTotalRow    int
	metaLabel     int
	metaValue     int
	rackHeader    int
	rackFooter    int
	rackURuler    int
	rackEmptyU    int
	rackChassis   int
	rackSwitch    int
	rackFirewall  int
	rackRouter    int
	rackServer    int
	rackConflict  int
	outerCache    map[outerBorderKey]int
}

func (st lldStyleBundle) applyOuterBorder(f *excelize.File, sheet string, startCol, startRow, endCol, endRow int) {
	if startCol > endCol || startRow > endRow || startCol < 1 || startRow < 1 {
		return
	}
	applyCell := func(c, r int, mask uint8) {
		if mask == 0 {
			return
		}
		cell, err := excelize.CoordinatesToCellName(c, r)
		if err != nil {
			return
		}
		baseID, _ := f.GetCellStyle(sheet, cell)
		key := outerBorderKey{baseID: baseID, mask: mask}
		newID, ok := st.outerCache[key]
		if !ok {
			var cloned excelize.Style
			if baseID != 0 {
				if baseSt, err := f.GetStyle(baseID); err == nil && baseSt != nil {
					cloned = *baseSt
				}
			}
			if cloned.Fill.Pattern == 0 && len(cloned.Fill.Color) == 0 {
				cloned.Fill = excelize.Fill{}
			}
			borders := make(map[string]excelize.Border, 4)
			for _, b := range cloned.Border {
				if b.Style > 0 {
					borders[b.Type] = b
				}
			}
			if mask&outerMaskLeft != 0 {
				borders["left"] = excelize.Border{Type: "left", Color: outerBorderHex, Style: 2}
			}
			if mask&outerMaskRight != 0 {
				borders["right"] = excelize.Border{Type: "right", Color: outerBorderHex, Style: 2}
			}
			if mask&outerMaskTop != 0 {
				borders["top"] = excelize.Border{Type: "top", Color: outerBorderHex, Style: 2}
			}
			if mask&outerMaskBottom != 0 {
				borders["bottom"] = excelize.Border{Type: "bottom", Color: outerBorderHex, Style: 2}
			}
			rebuilt := make([]excelize.Border, 0, len(borders))
			for _, side := range []string{"left", "right", "top", "bottom"} {
				if b, exists := borders[side]; exists {
					rebuilt = append(rebuilt, b)
				}
			}
			cloned.Border = rebuilt
			if id, err := f.NewStyle(&cloned); err == nil {
				newID = id
				if st.outerCache != nil {
					st.outerCache[key] = id
				}
			} else {
				return
			}
		}
		_ = f.SetCellStyle(sheet, cell, cell, newID)
	}

	for c := startCol; c <= endCol; c++ {
		var topMask uint8 = outerMaskTop
		if startRow == endRow {
			topMask |= outerMaskBottom
		}
		if c == startCol {
			topMask |= outerMaskLeft
		}
		if c == endCol {
			topMask |= outerMaskRight
		}
		applyCell(c, startRow, topMask)

		if endRow > startRow {
			var botMask uint8 = outerMaskBottom
			if c == startCol {
				botMask |= outerMaskLeft
			}
			if c == endCol {
				botMask |= outerMaskRight
			}
			applyCell(c, endRow, botMask)
		}
	}
	for r := startRow + 1; r < endRow; r++ {
		var leftMask uint8 = outerMaskLeft
		if startCol == endCol {
			leftMask |= outerMaskRight
		}
		applyCell(startCol, r, leftMask)
		if endCol > startCol {
			applyCell(endCol, r, outerMaskRight)
		}
	}
}

// GenerateLLDWorkbook builds the multi-Sheet .xlsx LLD document in memory using single-pass loaded project data.
func (s *LLDExportService) GenerateLLDWorkbook(projectID string, opts LLDExportOptions) ([]byte, string, error) {
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}
	settings, err := s.projSvc.GetProjectSettings(projectID)
	if err != nil {
		return nil, "", err
	}
	devices, err := s.devSvc.ListDevices(projectID)
	if err != nil {
		return nil, "", err
	}
	links, err := s.linkSvc.ListLinks(projectID)
	if err != nil {
		return nil, "", err
	}
	racks, err := s.rackSvc.ListRacks(projectID)
	if err != nil {
		return nil, "", err
	}
	// G2: Reuse already-loaded links & entities without re-querying DB
	bom := BuildBOMSummaryFromLinksWithSettings(links, settings)
	var opticMap map[string]model.OpticModuleDict
	var fiberMap map[string]model.FiberTypeDict
	if s.devCenter != nil {
		var dictErr error
		opticMap, fiberMap, dictErr = s.devCenter.GetMediaDicts()
		if dictErr != nil {
			return nil, "", fmt.Errorf("读取光模块/光纤字典失败，无法生成自检与台账: %w", dictErr)
		}
	}
	health := EvaluateHealthCheck(settings, devices, links, racks, opticMap, fiberMap)
	var snap *model.ProjectNetworkSnapshot
	if s.networkSvc != nil {
		snap, err = s.networkSvc.GetProjectNetworkSnapshot(projectID)
		if err != nil {
			return nil, "", err
		}
		if snap != nil && snap.HasL2L3Data {
			var vlanIDs []string
			for _, vlan := range snap.VLANs {
				if vlan.DeviceCount > 1 {
					vlanIDs = append(vlanIDs, vlan.ID)
				}
			}
			traceMap, traceErr := s.networkSvc.TraceVLANsBatch(projectID, vlanIDs)
			if traceErr != nil {
				return nil, "", fmt.Errorf("VLAN 批量追踪失败: %w", traceErr)
			}
			traces := make([]*model.VLANTraceResult, 0, len(traceMap))
			for _, id := range vlanIDs {
				if trace := traceMap[id]; trace != nil {
					traces = append(traces, trace)
				}
			}
			EvaluateNetworkHealth(health, settings, devices, links, snap, traces)
			health.Passed = health.ErrorCount == 0
		}
	}
	if _, err := decodeDataURLPNGChecked(opts.TopologyPNGDataURL); err != nil {
		return nil, "", err
	}

	opticRatio := clampSpareRatio(opts.OpticSpareRatio)
	cableRatio := clampSpareRatio(opts.CableSpareRatio)

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	styles := buildLLDStyles(f)

	s1 := "1.项目总览与拓扑图"
	s2 := "2.设备清单与位置规划表"
	s3 := "3.物理端口连线表"
	s4 := "4.光模块数量统计表"
	s5 := "5.线缆与跨机房布线统计表"
	s6 := "6.机柜立面排布图"
	s7 := "7.设备与板卡采购汇总表"

	f.SetSheetName("Sheet1", s1)
	for _, name := range []string{s2, s3, s4, s5, s6, s7} {
		_, _ = f.NewSheet(name)
	}

	s.buildSheet1Overview(f, s1, styles, proj, devices, links, bom, racks, health, opts.TopologyPNGDataURL)
	s.buildSheet2Devices(f, s2, styles, devices)
	s.buildSheet3CableMatrix(f, s3, styles, links)
	s.buildSheet4OpticsBOM(f, s4, styles, bom, opticRatio)
	s.buildSheet5CablesBOM(f, s5, styles, bom, cableRatio)
	s.buildSheet6RackElevation(f, s6, styles, racks)
	s.buildSheet7Procurement(f, s7, styles, devices)

	if opts.IncludeHealthSheet {
		s8 := "8.设计自检报告"
		_, _ = f.NewSheet(s8)
		s.buildSheet8HealthReport(f, s8, styles, health)
	}
	if opts.IncludePortAllocSheet {
		s9 := "9.全量端口分配表"
		_, _ = f.NewSheet(s9)
		if err := s.buildSheet9PortAllocation(f, s9, styles, projectID, devices, links); err != nil {
			return nil, "", err
		}
	}
	if opts.IncludeCableLabelsSheet {
		s10 := "10.跳线标签打印表"
		_, _ = f.NewSheet(s10)
		s.buildSheet10CableLabels(f, s10, styles, links)
	}
	if snap != nil {
		shouldInclude := snap.HasL2L3Data
		if opts.IncludeNetworkSheets != nil {
			shouldInclude = *opts.IncludeNetworkSheets
		}
		if shouldInclude {
			s11 := "11.VRF与VLAN规划表"
			_, _ = f.NewSheet(s11)
			s.buildSheet11VRFAndVLAN(f, s11, styles, snap)
			s12 := "12.IP网段与地址规划表"
			_, _ = f.NewSheet(s12)
			s.buildSheet12IPAM(f, s12, styles, snap)
			s13 := "13.设备逻辑接口与二三层端口表"
			_, _ = f.NewSheet(s13)
			s.buildSheet13LogicalInterfaces(f, s13, styles, snap)
		}
	}

	f.SetActiveSheet(0)
	autoFitWorkbook(f)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, "", fmt.Errorf("生成 Excel 流失败: %w", err)
	}

	safeName := sanitizeFilename(proj.Name)
	if safeName == "" {
		safeName = projectID
	}
	filename := fmt.Sprintf("%s_网络物理拓扑与LLD台账_%s.xlsx", safeName, time.Now().Format("20060102_1504"))
	logger.Info("lld_export", "Generated LLD Excel proj=%s devices=%d links=%d racks=%d health_err=%d size=%dB",
		projectID, len(devices), len(links), len(racks), health.ErrorCount, buf.Len())
	return buf.Bytes(), filename, nil
}

func (s *LLDExportService) buildSheet1Overview(
	f *excelize.File,
	sheet string,
	st lldStyleBundle,
	proj *model.ProjectRegistry,
	devices []model.ProjectDevice,
	links []model.ProjectLink,
	bom *model.BOMSummaryResponse,
	racks []model.ProjectCabinet,
	health *model.HealthCheckSummary,
	pngDataURL string,
) {
	widths := []float64{4, 18, 28, 18, 28, 18, 24}
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, w)
	}

	_ = f.MergeCell(sheet, "B2", "G2")
	_ = f.SetCellValue(sheet, "B2", neutralizeExcelFormula(fmt.Sprintf("%s —— 网络物理拓扑与详细设计台账 (LLD)", proj.Name)))
	_ = f.SetCellStyle(sheet, "B2", "G2", st.titleBanner)

	// Project metadata table
	metaRows := [][]string{
		{"项目名称", proj.Name, "项目编号", emptyFallback(proj.ProjectCode, "-"), "文档版本", emptyFallback(proj.Version, "v1.0")},
		{"建设单位/客户", emptyFallback(proj.Customer, "-"), "设计人", emptyFallback(proj.Author, "-"), "生成时间", time.Now().Format("2006-01-02 15:04:05")},
	}
	for idx, r := range metaRows {
		rowNo := 4 + idx
		for pair := 0; pair < 3; pair++ {
			lblCol, _ := excelize.ColumnNumberToName(2 + pair*2)
			valCol, _ := excelize.ColumnNumberToName(3 + pair*2)
			_ = f.SetCellValue(sheet, fmt.Sprintf("%s%d", lblCol, rowNo), r[pair*2])
			_ = f.SetCellStyle(sheet, fmt.Sprintf("%s%d", lblCol, rowNo), fmt.Sprintf("%s%d", lblCol, rowNo), st.metaLabel)
			_ = f.SetCellValue(sheet, fmt.Sprintf("%s%d", valCol, rowNo), neutralizeExcelFormula(r[pair*2+1]))
			_ = f.SetCellStyle(sheet, fmt.Sprintf("%s%d", valCol, rowNo), fmt.Sprintf("%s%d", valCol, rowNo), st.metaValue)
		}
	}

	// Count rooms and U-conflicts
	roomSet := make(map[string]bool)
	uConflictDevs := 0
	for _, d := range devices {
		if strings.TrimSpace(d.Room) != "" {
			roomSet[strings.TrimSpace(d.Room)] = true
		}
		if d.UConflict {
			uConflictDevs++
		}
	}

	_ = f.MergeCell(sheet, "B7", "G7")
	_ = f.SetCellValue(sheet, "B7", "一、 工程规模与健康核查指标概览")
	_ = f.SetCellStyle(sheet, "B7", "G7", st.sectionHeader)

	kpiHeaders := []string{"规划机房数", "规划机柜数", "设备总台数", "物理连线总数", "光/光电模块总数", "待填长度 / U位冲突"}
	kpiVals := []any{
		len(roomSet),
		len(racks),
		len(devices),
		len(links),
		bom.TotalOpticsCount,
		fmt.Sprintf("待填长 %d 条 / U冲突 %d 台", bom.MissingLengthCount, uConflictDevs),
	}
	for i := 0; i < 6; i++ {
		col, _ := excelize.ColumnNumberToName(2 + i)
		_ = f.SetCellValue(sheet, col+"8", kpiHeaders[i])
		_ = f.SetCellStyle(sheet, col+"8", col+"8", st.thNavy)
		_ = f.SetCellValue(sheet, col+"9", kpiVals[i])
		valStyle := st.tdCenter
		if i == 5 && (bom.MissingLengthCount > 0 || uConflictDevs > 0) {
			valStyle = st.tdWarnAmber
		}
		_ = f.SetCellStyle(sheet, col+"9", col+"9", valStyle)
	}

	_ = f.SetCellValue(sheet, "B10", "设计自检结论")
	_ = f.SetCellStyle(sheet, "B10", "B10", st.metaLabel)
	_ = f.MergeCell(sheet, "C10", "G10")
	healthText := fmt.Sprintf("自检通过（错误 0 / 警告 %d / 提示 %d）", health.WarningCount, health.InfoCount)
	healthStyle := st.tdPassGreen
	if health.ErrorCount > 0 {
		healthText = fmt.Sprintf("自检未通过：错误 %d / 警告 %d / 提示 %d（请查看自检报告或修复后再交付）", health.ErrorCount, health.WarningCount, health.InfoCount)
		healthStyle = st.tdAlertRed
	} else if health.WarningCount > 0 {
		healthText = fmt.Sprintf("自检通过（错误 0 / 警告 %d / 提示 %d）", health.WarningCount, health.InfoCount)
		healthStyle = st.tdWarnAmber
	}
	_ = f.SetCellValue(sheet, "C10", healthText)
	_ = f.SetCellStyle(sheet, "C10", "G10", healthStyle)

	_ = f.MergeCell(sheet, "B12", "G12")
	_ = f.SetCellValue(sheet, "B12", "二、 网络物理拓扑架构图")
	_ = f.SetCellStyle(sheet, "B12", "G12", st.sectionHeader)

	imgBytes := decodeDataURLPNG(pngDataURL)
	if len(imgBytes) > 0 {
		scale := computeOverviewPNGScale(imgBytes)
		if err := f.AddPictureFromBytes(sheet, "B13", &excelize.Picture{
			Extension: ".png",
			File:      imgBytes,
			Format: &excelize.GraphicOptions{
				ScaleX:          scale,
				ScaleY:          scale,
				LockAspectRatio: true,
			},
		}); err != nil {
			logger.Warn("lld_export", "Failed to embed topology PNG sheet=%s: %v", sheet, err)
		}
	} else {
		_ = f.MergeCell(sheet, "B13", "G15")
		_ = f.SetCellValue(sheet, "B13", "（提示：在拓扑工作台界面点击【导出 LLD】会自动将高清拓扑画布截图嵌入此处）")
		_ = f.SetCellStyle(sheet, "B13", "G15", st.tdCenter)
		st.applyOuterBorder(f, sheet, 2, 12, 7, 15)
	}
	st.applyOuterBorder(f, sheet, 2, 2, 7, 2)
	st.applyOuterBorder(f, sheet, 2, 4, 7, 5)
	st.applyOuterBorder(f, sheet, 2, 7, 7, 10)
	if len(imgBytes) > 0 {
		st.applyOuterBorder(f, sheet, 2, 12, 7, 12)
	}
}

func (s *LLDExportService) buildSheet2Devices(f *excelize.File, sheet string, st lldStyleBundle, devices []model.ProjectDevice) {
	headers := []string{
		"序号", "区域", "机房", "机柜", "起始U位", "占用U高", "U位区间",
		"设备名称", "设备角色", "厂商", "设备形态", "设备型号", "框式已配板卡摘要", "管理IP", "设备状态", "序列号", "网络层级", "标签", "备注",
	}
	widths := []float64{7, 16, 18, 12, 10, 10, 13, 24, 16, 12, 12, 32, 34, 16, 12, 22, 12, 22, 26}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"1", h)
		_ = f.SetCellStyle(sheet, col+"1", col+"1", st.thNavy)
		_ = f.SetColWidth(sheet, col, col, widths[i])
	}

	for idx, d := range devices {
		r := idx + 2
		ffLabel := "盒式固定口"
		if d.FormFactor == "chassis" {
			ffLabel = "框式插卡"
		}
		var uStartVal any = ""
		if d.UStart != nil {
			uStartVal = *d.UStart
		}
		remark := d.Remark
		if d.UConflict && d.UConflictDetail != "" {
			if remark != "" {
				remark += " | "
			}
			remark += "[U位冲突] " + d.UConflictDetail
		}

		vals := []any{
			idx + 1, d.Region, d.Room, d.Cabinet, uStartVal, d.UHeight, d.URangeText,
			d.Hostname, d.Role, d.Vendor, ffLabel, d.Model, d.CardsSummary, d.MgmtIP, deviceStatusLabel(d.Status), d.SerialNo, d.Tier, formatExcelDeviceTags(d.Tags), remark,
		}
		rowStyle := st.tdNormal
		if d.UConflict {
			rowStyle = st.tdAlertRed
		}
		for cIdx, v := range vals {
			v = neutralizeExcelValue(v)
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", col, r)
			_ = f.SetCellValue(sheet, cell, v)
			if !d.UConflict && (cIdx == 0 || cIdx == 4 || cIdx == 5 || cIdx == 6 || cIdx == 10 || cIdx == 14 || cIdx == 16) {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
			} else {
				_ = f.SetCellStyle(sheet, cell, cell, rowStyle)
			}
		}
	}

	lastCol, _ := excelize.ColumnNumberToName(len(headers))
	_ = f.AutoFilter(sheet, fmt.Sprintf("A1:%s%d", lastCol, maxInt(2, len(devices)+1)), nil)
	st.applyOuterBorder(f, sheet, 1, 1, len(headers), maxInt(1, len(devices)+1))
	freezeTopRow(f, sheet)
}

func (s *LLDExportService) buildSheet3CableMatrix(f *excelize.File, sheet string, st lldStyleBundle, links []model.ProjectLink) {
	headers := []string{
		"序号",
		"源区域", "源机房", "源机柜", "源U位", "源设备名称", "源接口", "源连接器/速率", "源模块型号",
		"目的区域", "目的机房", "目的机柜", "目的U位", "目的设备名称", "目的接口", "目的连接器/速率", "目的模块型号",
		"逻辑组/聚合号", "链路用途", "部件类别", "光纤/线缆类型", "线缆长度(m)",
		"空间分类", "是否跨机柜", "是否跨机房", "备注", "线缆编号",
	}
	widths := []float64{
		7,
		14, 16, 10, 11, 22, 16, 15, 24,
		14, 16, 10, 11, 22, 16, 15, 24,
		16, 20, 14, 26, 14,
		14, 12, 12, 26, 16,
	}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"1", h)
		_ = f.SetColWidth(sheet, col, col, widths[i])
		var hStyle int
		switch {
		case i <= 8:
			hStyle = st.thNavy
		case i <= 16:
			hStyle = st.thTeal
		case i <= 21:
			hStyle = st.thSlate
		default:
			hStyle = st.thGreen
		}
		_ = f.SetCellStyle(sheet, col+"1", col+"1", hStyle)
	}

	for idx, l := range links {
		r := idx + 2
		var lenVal any = ""
		if l.CableLength != nil {
			lenVal = *l.CableLength
		}
		remark := l.Remark
		if l.MediaWarning != "" {
			if remark != "" {
				remark += " | "
			}
			remark += "[提示] " + l.MediaWarning
		}
		vals := []any{
			idx + 1,
			l.SrcRegion, l.SrcRoom, l.SrcCabinet, l.SrcUText, l.SrcHostname, l.SrcPortName, l.SrcConnector + "/" + l.SrcPortRate, emptyFallback(l.SrcOpticType, "-"),
			l.DstRegion, l.DstRoom, l.DstCabinet, l.DstUText, l.DstHostname, l.DstPortName, l.DstConnector + "/" + l.DstPortRate, emptyFallback(l.DstOpticType, "-"),
			l.LinkGroup, UsageDisplayLabel(l.LinkUsage), partCategoryLabel(l.PartCategory), l.FiberType, lenVal,
			SpaceTypeLabel(l.SpaceType), l.IsCrossCabinet, l.IsCrossRoom, remark, FormatCableTag(idx + 1),
		}
		for cIdx, v := range vals {
			v = neutralizeExcelValue(v)
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", col, r)
			_ = f.SetCellValue(sheet, cell, v)
			switch {
			case cIdx == 21 && l.CableLength == nil:
				_ = f.SetCellStyle(sheet, cell, cell, st.tdWarnAmber)
			case cIdx == 0 || cIdx == 4 || cIdx == 12 || cIdx == 21 || cIdx == 22 || cIdx == 23 || cIdx == 24 || cIdx == 26:
				_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
			default:
				_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
			}
		}
	}

	lastCol, _ := excelize.ColumnNumberToName(len(headers))
	_ = f.AutoFilter(sheet, fmt.Sprintf("A1:%s%d", lastCol, maxInt(2, len(links)+1)), nil)
	st.applyOuterBorder(f, sheet, 1, 1, len(headers), maxInt(1, len(links)+1))
	freezeTopRow(f, sheet)
}

func (s *LLDExportService) buildSheet4OpticsBOM(f *excelize.File, sheet string, st lldStyleBundle, bom *model.BOMSummaryResponse, spareRatio float64) {
	withSpare := spareRatio > 0
	widths := []float64{8, 32, 16, 14, 16, 16, 36}
	if withSpare {
		widths = []float64{8, 32, 16, 14, 16, 16, 14, 14, 36}
	}
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, w)
	}

	endColNum := 7
	endCol := "G"
	if withSpare {
		endColNum = 9
		endCol = "I"
	}
	row := 1
	_ = f.MergeCell(sheet, "A1", endCol+"1")
	_ = f.SetCellValue(sheet, "A1", "表 4-1：光模块与光电模块采购汇总表 (Optics BOM，已自动剔除内置电口与一体式 DAC/AOC/堆叠线缆)")
	_ = f.SetCellStyle(sheet, "A1", endCol+"1", st.sectionHeader)

	row = 2
	h1 := []string{"序号", "光模块/光电模块型号规格", "模块类别", "适用速率", "连接器封装", "总需求数量(个)", "涉及机房分布"}
	if withSpare {
		h1 = []string{"序号", "光模块/光电模块型号规格", "模块类别", "适用速率", "连接器封装", "需求数量(个)", fmt.Sprintf("备品(%.0f%%)", spareRatio*100), "采购总数(个)", "涉及机房分布"}
	}
	for i, h := range h1 {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, fmt.Sprintf("%s%d", col, row), h)
		_ = f.SetCellStyle(sheet, fmt.Sprintf("%s%d", col, row), fmt.Sprintf("%s%d", col, row), st.thNavy)
	}

	row = 3
	totalSpare := 0
	totalPurchase := 0
	for idx, it := range bom.OpticsTotals {
		var vals []any
		if withSpare {
			sp := calcSpareCount(it.TotalCount, spareRatio)
			pur := it.TotalCount + sp
			totalSpare += sp
			totalPurchase += pur
			vals = []any{idx + 1, it.OpticType, it.ModuleClass, it.Rate, it.Connector, it.TotalCount, sp, pur, it.RoomsSummary}
		} else {
			vals = []any{idx + 1, it.OpticType, it.ModuleClass, it.Rate, it.Connector, it.TotalCount, it.RoomsSummary}
		}
		for cIdx, v := range vals {
			v = neutralizeExcelValue(v)
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", col, row)
			_ = f.SetCellValue(sheet, cell, v)
			isCenter := cIdx == 0 || cIdx == 2 || cIdx == 3 || cIdx == 4 || cIdx == 5 || (withSpare && (cIdx == 6 || cIdx == 7))
			if isCenter {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
			} else {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
			}
		}
		row++
	}
	// Total row
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("E%d", row))
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "光模块/光电模块总计")
	_ = f.SetCellValue(sheet, fmt.Sprintf("F%d", row), bom.TotalOpticsCount)
	if withSpare {
		_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", row), totalSpare)
		_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", row), totalPurchase)
	}
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("%s%d", endCol, row), st.tdTotalRow)
	st.applyOuterBorder(f, sheet, 1, 1, endColNum, row)
	row += 2

	// Sub-table 4-2: Optics summary by room (4 columns)
	startRow42 := row
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("D%d", row))
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "表 4-2：按机房光模块种类数量统计表")
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("D%d", row), st.sectionHeader)
	row++

	hRoom := []string{"序号", "所属机房", "光模块型号", "需求数量(个)"}
	for i, h := range hRoom {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s%d", col, row)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thGreen)
	}
	row++
	if len(bom.OpticsByRoom) == 0 {
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("D%d", row))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "当前工程暂无光模块/光电模块统计记录")
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("D%d", row), st.tdCenter)
		row++
	} else {
		totalRoomOptics := 0
		for idx, it := range bom.OpticsByRoom {
			totalRoomOptics += it.Count
			vals := []any{idx + 1, it.Room, it.OpticType, it.Count}
			for cIdx, v := range vals {
				v = neutralizeExcelValue(v)
				col, _ := excelize.ColumnNumberToName(cIdx + 1)
				cell := fmt.Sprintf("%s%d", col, row)
				_ = f.SetCellValue(sheet, cell, v)
				if cIdx == 0 || cIdx == 3 {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
				} else {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
				}
			}
			row++
		}
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("C%d", row))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "光模块/光电模块总计")
		_ = f.SetCellValue(sheet, fmt.Sprintf("D%d", row), totalRoomOptics)
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("D%d", row), st.tdTotalRow)
		row++
	}
	st.applyOuterBorder(f, sheet, 1, startRow42, 4, row-1)
	row++

	// Sub-table 4-3
	startRow43 := row
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("F%d", row))
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "表 4-3：按机房与设备维度领用明细表")
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("F%d", row), st.sectionHeader)
	row++

	h2 := []string{"序号", "所属机房", "设备名称", "设备型号", "模块型号/规格", "数量(个)"}
	for i, h := range h2 {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s%d", col, row)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thTeal)
	}
	row++
	for idx, d := range bom.OpticsByDevice {
		vals := []any{idx + 1, d.Room, d.Hostname, d.Model, d.OpticType, d.Count}
		for cIdx, v := range vals {
			v = neutralizeExcelValue(v)
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", col, row)
			_ = f.SetCellValue(sheet, cell, v)
			if cIdx == 0 || cIdx == 5 {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
			} else {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
			}
		}
		row++
	}
	st.applyOuterBorder(f, sheet, 1, startRow43, 6, row-1)
}

func (s *LLDExportService) buildSheet5CablesBOM(f *excelize.File, sheet string, st lldStyleBundle, bom *model.BOMSummaryResponse, spareRatio float64) {
	withSpare := spareRatio > 0
	widths := []float64{8, 28, 28, 28, 18, 16, 18, 28}
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, w)
	}

	endColNum := 6
	endCol := "F"
	if withSpare {
		endColNum = 8
		endCol = "H"
	}
	row := 1
	// Sub-table 5-1: Cable Purchase Totals
	_ = f.MergeCell(sheet, "A1", endCol+"1")
	_ = f.SetCellValue(sheet, "A1", "表 5-1：线缆采购汇总总表 (按 线缆类型 + 自定义长度规格 + 互斥空间场景 汇总)")
	_ = f.SetCellStyle(sheet, "A1", endCol+"1", st.sectionHeader)
	row = 2

	h1 := []string{"序号", "光纤/网线/成品线缆类型", "线缆长度规格", "适用空间场景", "需求根数(条)", "累计米数(m)"}
	if withSpare {
		h1 = []string{"序号", "光纤/网线/成品线缆类型", "线缆长度规格", "适用空间场景", "需求根数(条)", fmt.Sprintf("备品(%.0f%%)", spareRatio*100), "采购总数(条)", "累计米数(m)"}
	}
	for i, h := range h1 {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s%d", col, row)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thNavy)
	}
	row++
	var sumMeters float64
	totalSpare := 0
	totalPurchase := 0
	for idx, cp := range bom.CablePurchase {
		rowMeters := cp.PlannedMeters
		if rowMeters == 0 && cp.TotalMeters > 0 {
			rowMeters = cp.TotalMeters
		}
		sumMeters = roundMeters(sumMeters + rowMeters)
		var metersCell any = "-"
		if cp.LengthVal != nil {
			metersCell = rowMeters
		}
		lenCell := cp.LengthLabel
		if cp.Rounded {
			lenCell = fmt.Sprintf("%s (归整)", cp.LengthLabel)
		}
		var vals []any
		if withSpare {
			sp := calcSpareCount(cp.Count, spareRatio)
			pur := cp.Count + sp
			totalSpare += sp
			totalPurchase += pur
			vals = []any{idx + 1, cp.FiberType, lenCell, cp.SpaceLabel, cp.Count, sp, pur, metersCell}
		} else {
			vals = []any{idx + 1, cp.FiberType, lenCell, cp.SpaceLabel, cp.Count, metersCell}
		}
		for cIdx, v := range vals {
			v = neutralizeExcelValue(v)
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", col, row)
			_ = f.SetCellValue(sheet, cell, v)
			if cIdx == 2 && cp.LengthVal == nil {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdWarnAmber)
			} else if cIdx == 0 || cIdx >= 2 {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
			} else {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
			}
		}
		row++
	}
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("D%d", row))
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "线缆总计")
	_ = f.SetCellValue(sheet, fmt.Sprintf("E%d", row), bom.TotalCablesCount)
	if withSpare {
		_ = f.SetCellValue(sheet, fmt.Sprintf("F%d", row), totalSpare)
		_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", row), totalPurchase)
		_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", row), sumMeters)
	} else {
		_ = f.SetCellValue(sheet, fmt.Sprintf("F%d", row), sumMeters)
	}
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("%s%d", endCol, row), st.tdTotalRow)
	st.applyOuterBorder(f, sheet, 1, 1, endColNum, row)
	row += 2

	// Sub-table 5-2: Cable Summary by Room (cross-room grouped under "跨机房")
	startRow52 := row
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("E%d", row))
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "表 5-2：按机房线缆类型与数量统计表 (跨机房链路单独归为“跨机房”分组)")
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("E%d", row), st.sectionHeader)
	row++

	hRoom := []string{"序号", "所属机房", "光纤/网线/成品线缆类型", "需求根数(条)", "累计米数(m)"}
	for i, h := range hRoom {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s%d", col, row)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thSlate)
	}
	row++
	if len(bom.CableByRoom) == 0 {
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("E%d", row))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "当前工程暂无线缆连线记录")
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("E%d", row), st.tdCenter)
		row++
	} else {
		roomCableCount := 0
		var roomCableMeters float64
		anyHasLength := false
		for idx, rc := range bom.CableByRoom {
			roomCableCount += rc.Count
			var metersCell any = "-"
			if rc.HasLength {
				metersCell = rc.TotalMeters
				roomCableMeters = roundMeters(roomCableMeters + rc.TotalMeters)
				anyHasLength = true
			}
			vals := []any{idx + 1, rc.Room, rc.FiberType, rc.Count, metersCell}
			for cIdx, v := range vals {
				v = neutralizeExcelValue(v)
				col, _ := excelize.ColumnNumberToName(cIdx + 1)
				cell := fmt.Sprintf("%s%d", col, row)
				_ = f.SetCellValue(sheet, cell, v)
				if cIdx == 0 || cIdx == 3 || cIdx == 4 {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
				} else {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
				}
			}
			row++
		}
		var totalMetersCell any = "-"
		if anyHasLength {
			totalMetersCell = roomCableMeters
		}
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("C%d", row))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "线缆总计")
		_ = f.SetCellValue(sheet, fmt.Sprintf("D%d", row), roomCableCount)
		_ = f.SetCellValue(sheet, fmt.Sprintf("E%d", row), totalMetersCell)
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("E%d", row), st.tdTotalRow)
		row++
	}
	st.applyOuterBorder(f, sheet, 1, startRow52, 5, row-1)
	row++

	// Sub-table 5-3: Cross-Room Trunk Routes
	startRow53 := row
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("H%d", row))
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "表 5-3：跨区域 / 跨机房主干布线路由统计表 (无向路径聚合)")
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("H%d", row), st.sectionHeader)
	row++

	h2 := []string{"序号", "本端区域-机房", "对端区域-机房", "光纤/线缆类型", "线缆长度规格", "主干需求条数(根)", "累计米数(m)", "涉及链路用途"}
	for i, h := range h2 {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s%d", col, row)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thGreen)
	}
	row++
	if len(bom.CrossRoomRoutes) == 0 {
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("H%d", row))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "当前工程暂无跨机房连线")
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("H%d", row), st.tdCenter)
		row++
	} else {
		for idx, cr := range bom.CrossRoomRoutes {
			vals := []any{idx + 1, cr.EndpointA, cr.EndpointB, cr.FiberType, cr.LengthLabel, cr.Count, cr.TotalMeters, cr.UsageSummary}
			for cIdx, v := range vals {
				v = neutralizeExcelValue(v)
				col, _ := excelize.ColumnNumberToName(cIdx + 1)
				cell := fmt.Sprintf("%s%d", col, row)
				_ = f.SetCellValue(sheet, cell, v)
				if cIdx == 4 && cr.LengthLabel == "待确认长度" {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdWarnAmber)
				} else if cIdx == 0 || cIdx == 4 || cIdx == 5 || cIdx == 6 {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
				} else {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
				}
			}
			row++
		}
	}
	st.applyOuterBorder(f, sheet, 1, startRow53, 8, row-1)
	row++

	// Sub-table 5-4: Intra-Room Cross-Cabinet Routes
	startRow54 := row
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row))
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "表 5-4：同机房跨机柜布线统计表 (互斥口径，不含跨机房链路)")
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row), st.sectionHeader)
	row++

	h3 := []string{"序号", "所属机房", "机柜间路径 (A <-> B)", "光纤/线缆类型", "线缆长度规格", "需求条数(根)", "累计米数(m)"}
	for i, h := range h3 {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s%d", col, row)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thTeal)
	}
	row++
	if len(bom.CrossCabinetRoutes) == 0 {
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "当前工程暂无同机房跨机柜连线")
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row), st.tdCenter)
		row++
	} else {
		for idx, cc := range bom.CrossCabinetRoutes {
			vals := []any{idx + 1, cc.Room, cc.CabinetPair, cc.FiberType, cc.LengthLabel, cc.Count, cc.TotalMeters}
			for cIdx, v := range vals {
				v = neutralizeExcelValue(v)
				col, _ := excelize.ColumnNumberToName(cIdx + 1)
				cell := fmt.Sprintf("%s%d", col, row)
				_ = f.SetCellValue(sheet, cell, v)
				if cIdx == 4 && cc.LengthLabel == "待确认长度" {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdWarnAmber)
				} else if cIdx == 0 || cIdx == 4 || cIdx == 5 || cIdx == 6 {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
				} else {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
				}
			}
			row++
		}
	}
	st.applyOuterBorder(f, sheet, 1, startRow54, 7, row-1)
}

// buildSheet6RackElevation renders visual 42U->1U rack elevation diagrams grouped by Room!
func (s *LLDExportService) buildSheet6RackElevation(f *excelize.File, sheet string, st lldStyleBundle, racks []model.ProjectCabinet) {
	if len(racks) == 0 {
		_ = f.SetColWidth(sheet, "A", "F", 20)
		_ = f.MergeCell(sheet, "A2", "F3")
		_ = f.SetCellValue(sheet, "A2", "当前工程暂无已填写机房与机柜编号的设备，填写机房、机柜与起始U位后将在此自动绘制机柜立面排布图。")
		_ = f.SetCellStyle(sheet, "A2", "F3", st.tdCenter)
		st.applyOuterBorder(f, sheet, 1, 2, 6, 3)
		return
	}

	// Group racks by Room key while preserving order
	type roomGroup struct {
		title string
		cabs  []model.ProjectCabinet
	}
	var groups []roomGroup
	groupIdx := make(map[string]int)
	for _, r := range racks {
		title := formatRegionRoom(r.Region, r.Room)
		idx, ok := groupIdx[title]
		if !ok {
			idx = len(groups)
			groupIdx[title] = idx
			groups = append(groups, roomGroup{title: title})
		}
		groups[idx].cabs = append(groups[idx].cabs, r)
	}

	const cabsPerRow = 5
	curRow := 1

	for _, grp := range groups {
		// Room banner
		bannerEndColNum := minInt(len(grp.cabs), cabsPerRow)*4 - 1
		bannerEndCol, _ := excelize.ColumnNumberToName(bannerEndColNum)
		if bannerEndCol == "" {
			bannerEndCol = "E"
			bannerEndColNum = 5
		}
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", curRow), fmt.Sprintf("%s%d", bannerEndCol, curRow))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", curRow), fmt.Sprintf("机房立面排布区：%s（共 %d 台机柜）", grp.title, len(grp.cabs)))
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", curRow), fmt.Sprintf("%s%d", bannerEndCol, curRow), st.sectionHeader)
		st.applyOuterBorder(f, sheet, 1, curRow, bannerEndColNum, curRow)
		curRow += 2

		for chunkStart := 0; chunkStart < len(grp.cabs); chunkStart += cabsPerRow {
			chunkEnd := minInt(chunkStart+cabsPerRow, len(grp.cabs))
			chunk := grp.cabs[chunkStart:chunkEnd]

			maxU := 42
			for _, c := range chunk {
				if c.TotalU > maxU {
					maxU = c.TotalU
				}
			}

			headerRow := curRow
			topURow := curRow + 1
			footerRow := topURow + maxU
			conflictRow := footerRow + 1

			hasAnyConflictInChunk := false

			for cPos, cab := range chunk {
				uColNum := cPos*4 + 1
				leftColNum := cPos*4 + 2
				rightColNum := cPos*4 + 3
				spacerColNum := cPos*4 + 4

				uCol, _ := excelize.ColumnNumberToName(uColNum)
				leftCol, _ := excelize.ColumnNumberToName(leftColNum)
				rightCol, _ := excelize.ColumnNumberToName(rightColNum)
				spacerCol, _ := excelize.ColumnNumberToName(spacerColNum)

				_ = f.SetColWidth(sheet, uCol, uCol, 6.5)
				_ = f.SetColWidth(sheet, leftCol, rightCol, 20)
				_ = f.SetColWidth(sheet, spacerCol, spacerCol, 3)

				// Rack Title Header
				_ = f.MergeCell(sheet, fmt.Sprintf("%s%d", uCol, headerRow), fmt.Sprintf("%s%d", rightCol, headerRow))
				_ = f.SetCellValue(sheet, fmt.Sprintf("%s%d", uCol, headerRow), fmt.Sprintf("机柜 %s (%dU)", cab.Cabinet, cab.TotalU))
				_ = f.SetCellStyle(sheet, fmt.Sprintf("%s%d", uCol, headerRow), fmt.Sprintf("%s%d", rightCol, headerRow), st.rackHeader)

				// Pre-fill U ruler & empty half/full slots from maxU down to 1U
				for u := maxU; u >= 1; u-- {
					r := topURow + (maxU - u)
					uCell := fmt.Sprintf("%s%d", uCol, r)
					lCell := fmt.Sprintf("%s%d", leftCol, r)
					rCell := fmt.Sprintf("%s%d", rightCol, r)
					if u <= cab.TotalU {
						_ = f.SetCellValue(sheet, uCell, fmt.Sprintf("%dU", u))
						_ = f.SetCellStyle(sheet, uCell, uCell, st.rackURuler)
						_ = f.SetCellStyle(sheet, lCell, rCell, st.rackEmptyU)
					} else {
						_ = f.SetCellValue(sheet, uCell, "-")
						_ = f.SetCellStyle(sheet, uCell, rCell, st.tdCenter)
					}
				}

				// Track already-rendered half-width U slots independently so left+right can coexist and overlaps do not corrupt Excel merges
				renderedLeft := make(map[int]bool)
				renderedRight := make(map[int]bool)
				for _, dv := range cab.Devices {
					if dv.UStart < 1 || dv.UStart > cab.TotalU {
						continue
					}
					uEnd := minInt(dv.UEnd, cab.TotalU)
					slot := model.NormalizeRackSlot(dv.RackSlot)
					needLeft := slot == model.RackSlotFull || slot == model.RackSlotLeft
					needRight := slot == model.RackSlotFull || slot == model.RackSlotRight

					canMerge := true
					for u := dv.UStart; u <= uEnd; u++ {
						if (needLeft && renderedLeft[u]) || (needRight && renderedRight[u]) {
							canMerge = false
							break
						}
					}
					if !canMerge {
						for u := dv.UStart; u <= uEnd; u++ {
							r := topURow + (maxU - u)
							if needLeft {
								renderedLeft[u] = true
								c := fmt.Sprintf("%s%d", leftCol, r)
								_ = f.SetCellValue(sheet, c, fmt.Sprintf("[U位冲突] %s", dv.Hostname))
								_ = f.SetCellStyle(sheet, c, c, st.rackConflict)
							}
							if needRight {
								renderedRight[u] = true
								c := fmt.Sprintf("%s%d", rightCol, r)
								_ = f.SetCellValue(sheet, c, fmt.Sprintf("[U位冲突] %s", dv.Hostname))
								_ = f.SetCellStyle(sheet, c, c, st.rackConflict)
							}
						}
						continue
					}
					for u := dv.UStart; u <= uEnd; u++ {
						if needLeft {
							renderedLeft[u] = true
						}
						if needRight {
							renderedRight[u] = true
						}
					}

					rTop := topURow + (maxU - uEnd)
					rBot := topURow + (maxU - dv.UStart)
					startCol := leftCol
					endCol := rightCol
					if slot == model.RackSlotLeft {
						endCol = leftCol
					} else if slot == model.RackSlotRight {
						startCol = rightCol
					}
					topCell := fmt.Sprintf("%s%d", startCol, rTop)
					botCell := fmt.Sprintf("%s%d", endCol, rBot)
					if topCell != botCell {
						_ = f.MergeCell(sheet, topCell, botCell)
					}
					_ = f.SetCellValue(sheet, topCell, neutralizeExcelFormula(dv.Hostname))
					_ = f.SetCellStyle(sheet, topCell, botCell, pickRackDeviceStyle(st, dv))
				}

				// Merge completely empty U rows across leftCol:rightCol so the middle divider line disappears
				for u := cab.TotalU; u >= 1; u-- {
					if !renderedLeft[u] && !renderedRight[u] {
						r := topURow + (maxU - u)
						lCell := fmt.Sprintf("%s%d", leftCol, r)
						rCell := fmt.Sprintf("%s%d", rightCol, r)
						_ = f.MergeCell(sheet, lCell, rCell)
						_ = f.SetCellStyle(sheet, lCell, rCell, st.rackEmptyU)
					}
				}

				// Rack Footer Summary (with E3 power & weight totals)
				_ = f.MergeCell(sheet, fmt.Sprintf("%s%d", uCol, footerRow), fmt.Sprintf("%s%d", rightCol, footerRow))
				freeU := maxInt(0, cab.TotalU-cab.UsedU)
				capWarn := ""
				if cab.MaxPowerW > 0 && cab.TotalPowerW > cab.MaxPowerW {
					capWarn += " [功耗超限]"
				}
				if cab.MaxWeightKg > 0 && cab.TotalWeightKg > cab.MaxWeightKg {
					capWarn += " [承重超限]"
				}
				_ = f.SetCellValue(sheet, fmt.Sprintf("%s%d", uCol, footerRow),
					fmt.Sprintf("已用 %dU / 空闲 %dU | %d台 | %.0fW / %.1fkg%s", cab.UsedU, freeU, cab.DeviceCount, cab.TotalPowerW, cab.TotalWeightKg, capWarn))
				_ = f.SetCellStyle(sheet, fmt.Sprintf("%s%d", uCol, footerRow), fmt.Sprintf("%s%d", rightCol, footerRow), st.rackFooter)
				st.applyOuterBorder(f, sheet, uColNum, headerRow, rightColNum, footerRow)

				if cab.HasConflict && len(cab.Conflicts) > 0 {
					hasAnyConflictInChunk = true
					_ = f.MergeCell(sheet, fmt.Sprintf("%s%d", uCol, conflictRow), fmt.Sprintf("%s%d", rightCol, conflictRow))
					_ = f.SetCellValue(sheet, fmt.Sprintf("%s%d", uCol, conflictRow), "告警: "+strings.Join(cab.Conflicts, " | "))
					_ = f.SetCellStyle(sheet, fmt.Sprintf("%s%d", uCol, conflictRow), fmt.Sprintf("%s%d", rightCol, conflictRow), st.tdAlertRed)
					st.applyOuterBorder(f, sheet, uColNum, conflictRow, rightColNum, conflictRow)
				}
			}

			if hasAnyConflictInChunk {
				curRow = conflictRow + 3
			} else {
				curRow = footerRow + 3
			}
		}
	}
}

func pickRackDeviceStyle(st lldStyleBundle, dv model.RackDeviceSlot) int {
	if dv.HasConflict {
		return st.rackConflict
	}
	if dv.FormFactor == "chassis" || strings.Contains(dv.Role, "核心") {
		return st.rackChassis
	}
	switch dv.Category {
	case "Firewall":
		return st.rackFirewall
	case "Router":
		return st.rackRouter
	case "Server":
		return st.rackServer
	default:
		return st.rackSwitch
	}
}

func buildLLDStyles(f *excelize.File) lldStyleBundle {
	thinBorders := []excelize.Border{
		{Type: "left", Color: "#CBD5E1", Style: 1},
		{Type: "right", Color: "#CBD5E1", Style: 1},
		{Type: "top", Color: "#CBD5E1", Style: 1},
		{Type: "bottom", Color: "#CBD5E1", Style: 1},
	}
	rackSlotBorders := []excelize.Border{
		{Type: "left", Color: "#334155", Style: 2},
		{Type: "right", Color: "#334155", Style: 2},
		{Type: "top", Color: "#475569", Style: 1},
		{Type: "bottom", Color: "#475569", Style: 1},
	}

	mkHeader := func(bgHex string) int {
		id, _ := f.NewStyle(&excelize.Style{
			Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 10, Family: "Microsoft YaHei"},
			Fill:      excelize.Fill{Type: "pattern", Color: []string{bgHex}, Pattern: 1},
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
			Border:    thinBorders,
		})
		return id
	}
	mkRackSlot := func(bgHex, fgHex string) int {
		id, _ := f.NewStyle(&excelize.Style{
			Font:      &excelize.Font{Bold: true, Color: fgHex, Size: 9, Family: "Microsoft YaHei"},
			Fill:      excelize.Fill{Type: "pattern", Color: []string{bgHex}, Pattern: 1},
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
			Border:    rackSlotBorders,
		})
		return id
	}

	banner, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 15, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#0F172A"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	secHdr, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#0F172A", Size: 11, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E2E8F0"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border:    thinBorders,
	})
	tdNorm, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "#1E293B", Size: 10, Family: "Microsoft YaHei"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border:    thinBorders,
	})
	tdCtr, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "#1E293B", Size: 10, Family: "Microsoft YaHei"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders,
	})
	tdWarn, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#92400E", Size: 10, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#FEF3C7"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders,
	})
	tdRed, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#991B1B", Size: 10, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#FEE2E2"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border:    thinBorders,
	})
	tdPass, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#166534", Size: 10, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#DCFCE7"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders,
	})
	tdTot, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#0F172A", Size: 10, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F1F5F9"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders,
	})
	metaLbl, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#334155", Size: 10, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F8FAFC"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders,
	})
	rackHdr, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 11, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#1E293B"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    rackSlotBorders,
	})
	rackFtr, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#334155", Size: 9, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E2E8F0"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    rackSlotBorders,
	})
	rackRuler, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#475569", Size: 8.5, Family: "Consolas"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F1F5F9"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#334155", Style: 2},
			{Type: "right", Color: "#94A3B8", Style: 1},
			{Type: "top", Color: "#CBD5E1", Style: 1},
			{Type: "bottom", Color: "#CBD5E1", Style: 1},
		},
	})
	rackEmpty, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "#94A3B8", Size: 8, Family: "Microsoft YaHei"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})

	return lldStyleBundle{
		titleBanner:   banner,
		sectionHeader: secHdr,
		thNavy:        mkHeader("#1E3A8A"),
		thTeal:        mkHeader("#0F766E"),
		thSlate:       mkHeader("#334155"),
		thGreen:       mkHeader("#15803D"),
		tdNormal:      tdNorm,
		tdCenter:      tdCtr,
		tdWarnAmber:   tdWarn,
		tdAlertRed:    tdRed,
		tdPassGreen:   tdPass,
		tdTotalRow:    tdTot,
		metaLabel:     metaLbl,
		metaValue:     tdNorm,
		rackHeader:    rackHdr,
		rackFooter:    rackFtr,
		rackURuler:    rackRuler,
		rackEmptyU:    rackEmpty,
		rackChassis:   mkRackSlot("#1E3A8A", "#FFFFFF"),
		rackSwitch:    mkRackSlot("#DBEAFE", "#1E3A8A"),
		rackFirewall:  mkRackSlot("#FFEDD5", "#9A3412"),
		rackRouter:    mkRackSlot("#CCFBF1", "#115E59"),
		rackServer:    mkRackSlot("#F1F5F9", "#334155"),
		rackConflict:  mkRackSlot("#FEE2E2", "#991B1B"),
		outerCache:    make(map[outerBorderKey]int),
	}
}

func freezeTopRow(f *excelize.File, sheet string) {
	_ = f.SetPanes(sheet, &excelize.Panes{
		Freeze:      true,
		XSplit:      0,
		YSplit:      1,
		TopLeftCell: "A2",
		ActivePane:  "bottomLeft",
	})
}

func decodeDataURLPNG(dataURL string) []byte {
	b, _ := decodeDataURLPNGChecked(dataURL)
	return b
}

func decodeDataURLPNGChecked(dataURL string) ([]byte, error) {
	s := strings.TrimSpace(dataURL)
	if s == "" {
		return nil, nil
	}
	if idx := strings.Index(s, ","); idx >= 0 {
		s = s[idx+1:]
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("PNG Base64 解码失败: %w", err)
	}
	if err := validatePNGImage(b); err != nil {
		return nil, err
	}
	return b, nil
}

func validatePNGImage(b []byte) error {
	if !bytes.HasPrefix(b, pngMagicHeader) {
		return fmt.Errorf("不是有效的 PNG 图像数据")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "png" {
		return fmt.Errorf("PNG 图像结构无效")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 16384 || cfg.Height > 16384 || int64(cfg.Width)*int64(cfg.Height) > 64_000_000 {
		return fmt.Errorf("PNG 图像尺寸超限（最大宽高 16384，总像素 64000000）")
	}
	// Decode only after the allocation bounds check; valid IHDR dimensions
	// alone do not establish that the pixel stream is complete and intact.
	if _, err := png.Decode(bytes.NewReader(b)); err != nil {
		return fmt.Errorf("PNG 图像数据损坏或不完整: %w", err)
	}
	return nil
}

var excelNegativeNumber = regexp.MustCompile(`^-(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func neutralizeExcelFormula(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '@', '\t', '\r':
		return "'" + s
	case '-':
		if s != "-" && !excelNegativeNumber.MatchString(s) {
			return "'" + s
		}
	}
	return s
}

func neutralizeExcelValue(value any) any {
	if text, ok := value.(string); ok {
		return neutralizeExcelFormula(text)
	}
	return value
}

// computeOverviewPNGScale computes a proportional graphic scale so both small (e.g. 20-node)
// and large (e.g. 200-node) topology captures fit cleanly within Sheet 1's overview columns.
func computeOverviewPNGScale(imgBytes []byte) float64 {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(imgBytes))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0.65
	}
	const targetWidthPx = 960.0
	const maxHeightPx = 620.0
	scaleW := targetWidthPx / float64(cfg.Width)
	scaleH := maxHeightPx / float64(cfg.Height)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	// No artificial up-scale cap: small captures (<600px wide) must still fill the 960px
	// overview area (A9 acceptance); only a tiny floor protects against invisible dots.
	if scale < 0.15 {
		scale = 0.15
	}
	return math.Round(scale*1000) / 1000
}

func partCategoryLabel(cat string) string {
	switch cat {
	case "optic_fiber":
		return "光模块+光纤"
	case "copper_module":
		return "光电模块+网线"
	case "dac":
		return "DAC高速铜缆"
	case "aoc":
		return "AOC有源光缆"
	case "stack_cable":
		return "专用堆叠电缆"
	case "rj45_cable":
		return "内置电口+网线"
	case "console_cable":
		return "Console线缆"
	default:
		return cat
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampSpareRatio(r float64) float64 {
	if math.IsNaN(r) || math.IsInf(r, 0) || r <= 0 {
		return 0
	}
	if r > 1 && r <= 100 {
		return r / 100.0
	}
	if r > 1 {
		return 1
	}
	return r
}

func calcSpareCount(count int, ratio float64) int {
	if count <= 0 || ratio <= 0 {
		return 0
	}
	return int(math.Ceil(float64(count) * ratio))
}

func deviceStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "reused":
		return "利旧"
	case "relocated":
		return "搬迁"
	case "retired":
		return "替换退网"
	default:
		return "新增"
	}
}

// buildSheet7Procurement generates Sheet 7: Equipment & Chassis Linecard Procurement Summary (A2 + A3 status split).
func (s *LLDExportService) buildSheet7Procurement(f *excelize.File, sheet string, st lldStyleBundle, devices []model.ProjectDevice) {
	widths := []float64{8, 14, 14, 14, 10, 32, 12, 12, 12, 12, 12, 34}
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, w)
	}

	_ = f.MergeCell(sheet, "A1", "L1")
	_ = f.SetCellValue(sheet, "A1", "表 7-1：设备按型号采购汇总表（新增/利旧/搬迁计入规划总量，退网另列；利旧设备不计入新购数量）")
	_ = f.SetCellStyle(sheet, "A1", "L1", st.sectionHeader)

	h1 := []string{"序号", "厂商", "设备类别", "设备形态", "单台U高", "设备型号", "规划总量(台)", "新购数量", "利旧数量", "搬迁数量", "替换退网", "涉及机房分布"}
	for i, h := range h1 {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"2", h)
		_ = f.SetCellStyle(sheet, col+"2", col+"2", st.thNavy)
	}

	devList, accList, cardList, _, _ := BuildProcurementSummary(devices)

	row := 3
	totAll, totNew, totReused, totReloc, totRet := 0, 0, 0, 0, 0
	for idx, item := range devList {
		ffLabel := "盒式"
		if item.FormFactor == "chassis" {
			ffLabel = "框式机框"
		}
		totAll += item.TotalCount
		totNew += item.NewCount
		totReused += item.ReusedCount
		totReloc += item.RelocatedCount
		totRet += item.RetiredCount

		vals := []any{
			idx + 1, item.Vendor, item.Category, ffLabel, item.UHeight, item.Model,
			item.TotalCount, item.NewCount, item.ReusedCount, item.RelocatedCount, item.RetiredCount, item.RoomsSummary,
		}
		for cIdx, v := range vals {
			v = neutralizeExcelValue(v)
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", col, row)
			_ = f.SetCellValue(sheet, cell, v)
			if cIdx == 5 || cIdx == 11 {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
			} else {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
			}
		}
		row++
	}

	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("F%d", row))
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "设备总计")
	_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", row), totAll)
	_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", row), totNew)
	_ = f.SetCellValue(sheet, fmt.Sprintf("I%d", row), totReused)
	_ = f.SetCellValue(sheet, fmt.Sprintf("J%d", row), totReloc)
	_ = f.SetCellValue(sheet, fmt.Sprintf("K%d", row), totRet)
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("L%d", row), st.tdTotalRow)
	st.applyOuterBorder(f, sheet, 1, 1, 12, row)
	row += 2

	// Table 7-2: Chassis Linecards Summary
	startRow72 := row
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row))
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "表 7-2：框式交换机业务板卡采购汇总表")
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row), st.sectionHeader)
	row++

	h2 := []string{"序号", "板卡型号", "规划总量(块)", "新购设备板卡", "利旧/搬迁设备板卡", "所在设备及槽位分布", "替换退网板卡"}
	for i, h := range h2 {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s%d", col, row)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, st.thTeal)
	}
	row++

	if len(cardList) == 0 {
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "当前工程暂无框式业务板卡配置记录")
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row), st.tdCenter)
		row++
	} else {
		totCards, totNewCards, totOldCards, totRetiredCards := 0, 0, 0, 0
		for idx, item := range cardList {
			totCards += item.TotalCount
			totNewCards += item.NewCount
			totOldCards += item.OldCount
			totRetiredCards += item.RetiredCount
			vals := []any{idx + 1, item.CardModel, item.TotalCount, item.NewCount, item.OldCount, item.PlacementsSummary, item.RetiredCount}
			for cIdx, v := range vals {
				v = neutralizeExcelValue(v)
				col, _ := excelize.ColumnNumberToName(cIdx + 1)
				cell := fmt.Sprintf("%s%d", col, row)
				_ = f.SetCellValue(sheet, cell, v)
				if cIdx == 1 || cIdx == 5 {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
				} else {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
				}
			}
			row++
		}
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("B%d", row))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "业务板卡总计")
		_ = f.SetCellValue(sheet, fmt.Sprintf("C%d", row), totCards)
		_ = f.SetCellValue(sheet, fmt.Sprintf("D%d", row), totNewCards)
		_ = f.SetCellValue(sheet, fmt.Sprintf("E%d", row), totOldCards)
		_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", row), totRetiredCards)
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row), st.tdTotalRow)
		row++
	}
	st.applyOuterBorder(f, sheet, 1, startRow72, 7, row-1)

	// Table 7-3: Rack Accessories Summary (E2)
	if len(accList) > 0 {
		row++
		startRow73 := row
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("L%d", row))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "表 7-3：机柜附件与配套无源部件采购清单（理线架 / ODF / 配线架 / PDU / 盲板等）")
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("L%d", row), st.sectionHeader)
		row++

		h3 := []string{"序号", "厂商", "附件类别", "形态", "单台U高", "规格型号", "规划总量(件)", "新购数量", "利旧数量", "搬迁数量", "替换退网", "涉及机房分布"}
		for i, h := range h3 {
			col, _ := excelize.ColumnNumberToName(i + 1)
			cell := fmt.Sprintf("%s%d", col, row)
			_ = f.SetCellValue(sheet, cell, h)
			_ = f.SetCellStyle(sheet, cell, cell, st.thSlate)
		}
		row++

		accTot, accNew, accOld, accReloc, accRet := 0, 0, 0, 0, 0
		for idx, item := range accList {
			accTot += item.TotalCount
			accNew += item.NewCount
			accOld += item.ReusedCount
			accReloc += item.RelocatedCount
			accRet += item.RetiredCount
			vals := []any{idx + 1, item.Vendor, "机柜附件", "无源/配套", item.UHeight, item.Model, item.TotalCount, item.NewCount, item.ReusedCount, item.RelocatedCount, item.RetiredCount, item.RoomsSummary}
			for cIdx, v := range vals {
				v = neutralizeExcelValue(v)
				col, _ := excelize.ColumnNumberToName(cIdx + 1)
				cell := fmt.Sprintf("%s%d", col, row)
				_ = f.SetCellValue(sheet, cell, v)
				if cIdx == 5 || cIdx == 11 {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
				} else {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
				}
			}
			row++
		}
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("F%d", row))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", row), "附件总计")
		_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", row), accTot)
		_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", row), accNew)
		_ = f.SetCellValue(sheet, fmt.Sprintf("I%d", row), accOld)
		_ = f.SetCellValue(sheet, fmt.Sprintf("J%d", row), accReloc)
		_ = f.SetCellValue(sheet, fmt.Sprintf("K%d", row), accRet)
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("L%d", row), st.tdTotalRow)
		st.applyOuterBorder(f, sheet, 1, startRow73, 12, row)
	}
}

// buildSheet8HealthReport generates Sheet 8: Pre-Delivery Design Health Check Report (A1).
func (s *LLDExportService) buildSheet8HealthReport(f *excelize.File, sheet string, st lldStyleBundle, health *model.HealthCheckSummary) {
	widths := []float64{8, 10, 10, 22, 30, 54, 16}
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, w)
	}

	_ = f.MergeCell(sheet, "A1", "G1")
	statusTxt := "设计自检通过"
	if !health.Passed {
		statusTxt = "设计自检未通过（存在错误）"
	}
	_ = f.SetCellValue(sheet, "A1", fmt.Sprintf("交付前设计自检报告 —— %s（错误 %d / 警告 %d / 提示 %d）",
		statusTxt, health.ErrorCount, health.WarningCount, health.InfoCount))
	_ = f.SetCellStyle(sheet, "A1", "G1", st.sectionHeader)

	headers := []string{"序号", "规则编号", "级别", "规则名称", "关联对象", "问题描述", "建议修复方式"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"2", h)
		_ = f.SetCellStyle(sheet, col+"2", col+"2", st.thNavy)
	}

	if len(health.Issues) == 0 {
		_ = f.MergeCell(sheet, "A3", "G4")
		_ = f.SetCellValue(sheet, "A3", "自检通过：当前启用规则未发现任何异常项。")
		_ = f.SetCellStyle(sheet, "A3", "G4", st.tdPassGreen)
		st.applyOuterBorder(f, sheet, 1, 1, 7, 4)
		return
	}

	for idx, iss := range health.Issues {
		r := idx + 3
		sevLabel := "提示"
		sevStyle := st.tdCenter
		switch iss.Severity {
		case "error":
			sevLabel = "错误"
			sevStyle = st.tdAlertRed
		case "warning":
			sevLabel = "警告"
			sevStyle = st.tdWarnAmber
		}
		vals := []any{idx + 1, iss.RuleID, sevLabel, iss.RuleName, iss.ObjectName, iss.Message, iss.FixLabel}
		for cIdx, v := range vals {
			v = neutralizeExcelValue(v)
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", col, r)
			_ = f.SetCellValue(sheet, cell, v)
			if cIdx == 2 {
				_ = f.SetCellStyle(sheet, cell, cell, sevStyle)
			} else if cIdx == 0 || cIdx == 1 || cIdx == 6 {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
			} else {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
			}
		}
	}
	st.applyOuterBorder(f, sheet, 1, 1, 7, len(health.Issues)+2)
	freezeTopRow(f, sheet)
}

// TableExportFilter carries table search and multi-dimensional filter conditions for ExportTableXLSXFiltered.
type TableExportFilter struct {
	KeywordMode       string
	KeywordField      string
	Keyword           string
	UsageFilter       string
	OOBOnlyMissing    bool
	OOBOnlyMissingIP  bool
	Tags              []string
	TagMode           string
	LinkTagScope      string
	DeviceID          string
	Role              string
	PortRate          string
	Connector         string
	PortRole          string
	Occupied          string
	Region            string
	Room              string
	Cabinet           string
	Category          string
	FormFactor        string
	Tier              string
	Status            string
	OnCanvas          string
	KPIPreset         string
	SpaceType         string
	FiberType         string
	OnlyMissingLength bool
	OnlyMediaWarning  bool
	ColFilters        map[string][]string
	SortBy            string
	SortOrder         string
}

// The export predicate mirrors matchesDeviceTags in the table UI. Tags are whole
// values, normalized once; only keyword search performs substring matching.
type lldDeviceTagFilter struct {
	wanted   []string
	mode     string
	untagged bool
}

func newLLDDeviceTagFilter(raw []string, mode string) (lldDeviceTagFilter, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "any"
	}
	out := lldDeviceTagFilter{mode: mode}
	if mode != "any" && mode != "all" && mode != "exclude" {
		return out, fmt.Errorf("标签匹配模式仅支持 any、all 或 exclude")
	}
	tags, err := model.NormalizeDeviceTagFilter(raw)
	if err != nil {
		return out, err
	}
	for _, tag := range tags {
		key := model.DeviceTagKey(tag)
		if key == "__untagged__" {
			out.untagged = true
		} else {
			out.wanted = append(out.wanted, key)
		}
	}
	return out, nil
}

func (flt lldDeviceTagFilter) active() bool { return flt.untagged || len(flt.wanted) > 0 }

func (flt lldDeviceTagFilter) matches(tags []string) bool {
	if !flt.active() {
		return true
	}
	if len(flt.wanted) == 0 {
		return len(tags) == 0
	}
	if len(tags) == 0 {
		return flt.mode == "exclude" || flt.untagged
	}
	keys := make(map[string]bool, len(tags))
	for _, tag := range tags {
		keys[model.DeviceTagKey(tag)] = true
	}
	hits := 0
	for _, tag := range flt.wanted {
		if keys[tag] {
			hits++
		}
	}
	switch flt.mode {
	case "all":
		return hits == len(flt.wanted)
	case "exclude":
		return hits == 0
	default:
		return hits > 0
	}
}

func lldContainsKeyword(keyword string, fields ...string) bool {
	for _, value := range fields {
		if strings.Contains(model.DeviceTagKey(value), keyword) {
			return true
		}
	}
	return false
}

// ExportTableXLSX exports a single BottomTablesDrawer tab ("devices" | "links" | "optics" | "cables" | "oob") as a formatted .xlsx file (C5).
func (s *LLDExportService) ExportTableXLSX(projectID, tab string) ([]byte, string, error) {
	return s.ExportTableXLSXFiltered(projectID, tab, TableExportFilter{})
}

// ExportTableXLSXFiltered exports a single BottomTablesDrawer tab with active UI search/filter constraints applied.
func (s *LLDExportService) ExportTableXLSXFiltered(projectID, tab string, flt TableExportFilter) ([]byte, string, error) {
	return s.ExportTableXLSXFilteredContext(context.Background(), projectID, tab, flt)
}

// ExportTableXLSXFilteredContext validates the raw keyword before reading candidates.
func (s *LLDExportService) ExportTableXLSXFilteredContext(ctx context.Context, projectID, tab string, flt TableExportFilter) ([]byte, string, error) {
	matcher, err := filter.CompileKeyword(filter.KeywordMode(flt.KeywordMode), flt.Keyword)
	if err != nil {
		return nil, "", err
	}
	tab = strings.ToLower(strings.TrimSpace(tab))
	keywordScope := tab
	if keywordScope != "links" && keywordScope != "ports" && keywordScope != "oob" {
		keywordScope = "devices"
	}
	keywordField, err := filter.NormalizeKeywordField(keywordScope, flt.KeywordField)
	if err != nil {
		return nil, "", err
	}
	flt.KeywordField = string(keywordField)
	if len(flt.ColFilters) > 0 {
		validCols, colErr := filter.ValidateColumnFilters(keywordScope, flt.ColFilters)
		if colErr != nil {
			return nil, "", colErr
		}
		flt.ColFilters = validCols
	}
	if flt.SortBy != "" || flt.SortOrder != "" {
		sortBy, sortOrder, sortErr := filter.NormalizeTableSort(keywordScope, flt.SortBy, flt.SortOrder)
		if sortErr != nil {
			return nil, "", sortErr
		}
		flt.SortBy = sortBy
		flt.SortOrder = sortOrder
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	regex := flt.KeywordMode == string(filter.KeywordModeRegex)
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	st := buildLLDStyles(f)

	kw := ""
	if !regex {
		kw = model.DeviceTagKey(strings.TrimSpace(flt.Keyword))
	}
	hasKeyword := kw != "" || (regex && flt.Keyword != "")
	tab = strings.ToLower(strings.TrimSpace(tab))
	var tagFilter lldDeviceTagFilter
	if tab == "devices" || tab == "links" || tab == "oob" || tab == "ports" || tab == "" {
		tagFilter, err = newLLDDeviceTagFilter(flt.Tags, flt.TagMode)
		if err != nil {
			return nil, "", err
		}
	}
	usageFlt := strings.ToLower(strings.TrimSpace(flt.UsageFilter))

	var sheetName, tabLabel string
	switch strings.ToLower(strings.TrimSpace(tab)) {
	case "links":
		sheetName = "物理端口连线表"
		tabLabel = "物理端口连线表"
		f.SetSheetName("Sheet1", sheetName)
		links, lErr := s.linkSvc.ListLinksContext(ctx, projectID)
		if lErr != nil {
			return nil, "", lErr
		}
		var deviceTagMatches map[string]bool
		if tagFilter.active() {
			devices, dErr := s.devSvc.ListDevicesContext(ctx, projectID)
			if dErr != nil {
				return nil, "", dErr
			}
			deviceTagMatches = make(map[string]bool, len(devices))
			for _, d := range devices {
				if err := ctx.Err(); err != nil {
					return nil, "", err
				}
				deviceTagMatches[d.ID] = tagFilter.matches(d.Tags)
			}
		}
		scope := strings.ToLower(strings.TrimSpace(flt.LinkTagScope))
		if scope == "" {
			scope = "either"
		}
		if scope != "either" && scope != "both" {
			return nil, "", fmt.Errorf("链路标签范围仅支持 either 或 both")
		}
		roomFlt := strings.TrimSpace(flt.Room)
		spaceFlt := strings.ToLower(strings.TrimSpace(flt.SpaceType))
		fiberFlt := strings.TrimSpace(flt.FiberType)
		hasLinkFlt := hasKeyword || (usageFlt != "" && usageFlt != "all") || roomFlt != "" ||
			(spaceFlt != "" && spaceFlt != "all") || fiberFlt != "" ||
			flt.OnlyMissingLength || flt.OnlyMediaWarning || tagFilter.active()
		if hasLinkFlt {
			filtered := make([]model.ProjectLink, 0, len(links))
			for _, l := range links {
				if err := ctx.Err(); err != nil {
					return nil, "", err
				}
				if tagFilter.active() {
					src, dst := deviceTagMatches[l.SrcDeviceID], deviceTagMatches[l.DstDeviceID]
					if (scope == "both" && !(src && dst)) || (scope == "either" && !(src || dst)) {
						continue
					}
				}
				if usageFlt != "" && usageFlt != "all" && strings.ToLower(l.LinkUsage) != usageFlt {
					continue
				}
				if roomFlt != "" && strings.TrimSpace(l.SrcRoom) != roomFlt && strings.TrimSpace(l.DstRoom) != roomFlt {
					continue
				}
				if spaceFlt != "" && spaceFlt != "all" && strings.ToLower(l.SpaceType) != spaceFlt {
					continue
				}
				if fiberFlt != "" && strings.TrimSpace(l.FiberType) != fiberFlt {
					continue
				}
				if flt.OnlyMissingLength && l.CableLength != nil {
					continue
				}
				if flt.OnlyMediaWarning && strings.TrimSpace(l.MediaWarning) == "" {
					continue
				}
				if regex {
					if !matcher.MatchFields(linkKeywordFields(l, keywordField)...) {
						continue
					}
				} else if kw != "" {
					if !lldContainsKeyword(kw, linkKeywordFields(l, keywordField)...) {
						continue
					}
				}
				filtered = append(filtered, l)
			}
			links = filtered
		}
		links = filterLinksByColumns(links, flt.ColFilters)
		sortLinksByColumn(links, flt.SortBy, flt.SortOrder)
		s.buildSheet3CableMatrix(f, sheetName, st, links)
	case "procurement":
		sheetName = "设备与板卡采购汇总"
		tabLabel = "设备板卡与附件采购汇总"
		f.SetSheetName("Sheet1", sheetName)
		devices, dErr := s.devSvc.ListDevicesContext(ctx, projectID)
		if dErr != nil {
			return nil, "", dErr
		}
		s.buildSheet7Procurement(f, sheetName, st, devices)
	case "optics":
		sheetName = "光模块BOM"
		tabLabel = "光模块BOM汇总"
		f.SetSheetName("Sheet1", sheetName)
		bom, bErr := s.linkSvc.GetBOMSummary(projectID)
		if bErr != nil {
			return nil, "", bErr
		}
		s.buildSheet4OpticsBOM(f, sheetName, st, bom, 0)
	case "cables":
		sheetName = "线缆与跨机房统计"
		tabLabel = "线缆与跨机房统计"
		f.SetSheetName("Sheet1", sheetName)
		bom, bErr := s.linkSvc.GetBOMSummary(projectID)
		if bErr != nil {
			return nil, "", bErr
		}
		s.buildSheet5CablesBOM(f, sheetName, st, bom, 0)
	case "ports":
		sheetName, tabLabel = "全量端口分配矩阵", "全量端口分配矩阵"
		f.SetSheetName("Sheet1", sheetName)
		if err := s.buildFilteredPortsSheetContext(ctx, f, sheetName, st, projectID, flt, matcher); err != nil {
			return nil, "", err
		}
	case "oob":
		sheetName = "带外管理覆盖明细"
		tabLabel = "带外管理覆盖明细"
		f.SetSheetName("Sheet1", sheetName)
		devices, dErr := s.devSvc.ListDevicesContext(ctx, projectID)
		if dErr != nil {
			return nil, "", dErr
		}
		links, lErr := s.linkSvc.ListLinksContext(ctx, projectID)
		if lErr != nil {
			return nil, "", lErr
		}
		if flt.OOBOnlyMissing || flt.OOBOnlyMissingIP || hasKeyword || tagFilter.active() {
			oobSet := make(map[string]bool)
			for _, l := range links {
				if err := ctx.Err(); err != nil {
					return nil, "", err
				}
				if l.LinkUsage == "mgmt" || l.LinkUsage == "console" {
					oobSet[l.SrcDeviceID] = true
					oobSet[l.DstDeviceID] = true
				}
			}
			filteredDevs := make([]model.ProjectDevice, 0, len(devices))
			for _, d := range devices {
				if err := ctx.Err(); err != nil {
					return nil, "", err
				}
				if !tagFilter.matches(d.Tags) || (flt.OOBOnlyMissingIP && strings.TrimSpace(d.MgmtIP) != "") {
					continue
				}
				if flt.OOBOnlyMissing && oobSet[d.ID] {
					continue
				}
				if regex {
					if !matcher.MatchFields(oobKeywordFields(d, keywordField)...) {
						continue
					}
				} else if kw != "" {
					if !lldContainsKeyword(kw, oobKeywordFields(d, keywordField)...) {
						continue
					}
				}
				filteredDevs = append(filteredDevs, d)
			}
			devices = filteredDevs
		}
		devices = filterOOBDevicesByColumns(devices, links, flt.ColFilters)
		sortOOBDevicesByColumn(devices, links, flt.SortBy, flt.SortOrder)
		buildOOBCoverageSheet(f, sheetName, st, devices, links)
	default:
		sheetName = "设备位置台账"
		tabLabel = "设备位置台账"
		f.SetSheetName("Sheet1", sheetName)
		devices, dErr := s.devSvc.ListDevicesContext(ctx, projectID)
		if dErr != nil {
			return nil, "", dErr
		}
		// Select values use the ledger UI's exact comparisons. Only stored
		// location text is trimmed there; free-form tier remains case-sensitive.
		regFlt, rmFlt, cabFlt := flt.Region, flt.Room, flt.Cabinet
		catFlt, ffFlt, tierFlt, stFlt := flt.Category, flt.FormFactor, flt.Tier, flt.Status
		ocFlt := strings.ToLower(strings.TrimSpace(flt.OnCanvas))
		kpiFlt := strings.ToLower(strings.TrimSpace(flt.KPIPreset))
		hasDevFlt := hasKeyword || regFlt != "" || rmFlt != "" || cabFlt != "" ||
			catFlt != "" || ffFlt != "" || tierFlt != "" || stFlt != "" || ocFlt != "" || kpiFlt != "" || tagFilter.active()
		if hasDevFlt {
			filteredDevs := make([]model.ProjectDevice, 0, len(devices))
			for _, d := range devices {
				if err := ctx.Err(); err != nil {
					return nil, "", err
				}
				if !tagFilter.matches(d.Tags) {
					continue
				}
				if regFlt != "" && emptyFallback(strings.TrimSpace(d.Region), "默认区域") != regFlt {
					continue
				}
				if rmFlt != "" && strings.TrimSpace(d.Room) != rmFlt {
					continue
				}
				if cabFlt != "" && strings.TrimSpace(d.Cabinet) != cabFlt {
					continue
				}
				if catFlt != "" && d.Category != catFlt {
					continue
				}
				if ffFlt != "" && d.FormFactor != ffFlt {
					continue
				}
				if tierFlt != "" && d.Tier != tierFlt {
					continue
				}
				if stFlt != "" && d.Status != stFlt {
					continue
				}
				if ocFlt == "true" && !d.OnCanvas {
					continue
				}
				if ocFlt == "false" && d.OnCanvas {
					continue
				}
				switch kpiFlt {
				case "new":
					if d.Status != "new" {
						continue
					}
				case "reused_relocated":
					if d.Status != "reused" && d.Status != "relocated" {
						continue
					}
				case "chassis_unready":
					if !(d.FormFactor == "chassis" && !d.ChassisReady) {
						continue
					}
				case "unracked":
					if strings.TrimSpace(d.Cabinet) != "" && d.UStart != nil && *d.UStart > 0 {
						continue
					}
				case "u_conflict":
					if !d.UConflict {
						continue
					}
				case "off_canvas":
					if d.OnCanvas {
						continue
					}
				}
				if regex {
					if !matcher.MatchFields(deviceKeywordFields(d, keywordField)...) {
						continue
					}
				} else if kw != "" {
					fields := deviceKeywordFields(d, keywordField)
					if !lldContainsKeyword(kw, fields...) {
						continue
					}
				}
				filteredDevs = append(filteredDevs, d)
			}
			devices = filteredDevs
		}
		devices = filterDevicesByColumns(devices, flt.ColFilters)
		sortDevicesByColumn(devices, flt.SortBy, flt.SortOrder)
		s.buildSheet2Devices(f, sheetName, st, devices)
	}

	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	autoFitWorkbook(f)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, "", err
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	dlName := fmt.Sprintf("%s_%s_%s.xlsx", sanitizeFilename(proj.Name), tabLabel, time.Now().Format("20060102"))
	return buf.Bytes(), dlName, nil
}

// Regex export consumes one candidate scan; text keeps its existing SQL pagination.
func (s *LLDExportService) buildFilteredPortsSheetContext(ctx context.Context, f *excelize.File, sheet string, st lldStyleBundle, projectID string, flt TableExportFilter, matcher *filter.Matcher) error {
	query := model.ProjectInterfacesFilter{
		Tags: flt.Tags, TagMode: flt.TagMode, Keyword: flt.Keyword, KeywordMode: flt.KeywordMode, KeywordField: flt.KeywordField,
		DeviceID: flt.DeviceID, Room: flt.Room, Role: flt.Role,
		PortRate: flt.PortRate, Connector: flt.Connector, PortRole: flt.PortRole,
		Occupied: flt.Occupied, ColFilters: flt.ColFilters, SortBy: flt.SortBy, SortOrder: flt.SortOrder,
		Page: 1, PageSize: 200,
	}
	devices, err := s.devSvc.ListDevicesContext(ctx, projectID)
	if err != nil {
		return err
	}
	tagsByDevice := make(map[string]string, len(devices))
	for _, d := range devices {
		if err := ctx.Err(); err != nil {
			return err
		}
		tagsByDevice[d.ID] = formatExcelDeviceTags(d.Tags)
	}
	headers := []string{"序号", "设备名称", "设备型号", "标签", "区域", "机房", "机柜", "槽位", "端口名称", "连接器", "端口速率", "支持速率", "端口角色", "占用状态", "对端", "链路用途", "线缆类型", "长度(m)"}
	widths := []float64{8, 22, 30, 22, 16, 18, 12, 10, 20, 14, 14, 22, 16, 14, 36, 20, 28, 14}
	for i, header := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"1", header)
		_ = f.SetCellStyle(sheet, col+"1", col+"1", st.thNavy)
		_ = f.SetColWidth(sheet, col, col, widths[i])
	}
	count := 0
	writeRow := func(p model.ProjectInterfaceRow) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		count++
		occupied := "空闲"
		if p.OccupiedLinkID != nil {
			occupied = "已占用"
		}
		var length any = ""
		if p.CableLength != nil {
			length = *p.CableLength
		}
		values := []any{count, p.Hostname, p.DeviceModel, tagsByDevice[p.DeviceID], p.Region, p.Room, p.Cabinet, p.SlotNo, p.PortName, p.Connector, p.PortRate, strings.Join(p.SupportedRates, ", "), p.PortRole, occupied, p.PeerSummary, UsageDisplayLabel(p.LinkUsage), p.FiberType, length}
		for i, value := range values {
			col, _ := excelize.ColumnNumberToName(i + 1)
			cell := fmt.Sprintf("%s%d", col, count+1)
			if err := f.SetCellValue(sheet, cell, neutralizeExcelValue(value)); err != nil {
				return err
			}
			if err := f.SetCellStyle(sheet, cell, cell, st.tdNormal); err != nil {
				return err
			}
		}
		return nil
	}
	if flt.KeywordMode == string(filter.KeywordModeRegex) {
		if query.SortBy == "" {
			if _, err := s.devSvc.iterateProjectInterfacesRegex(ctx, projectID, query, matcher, writeRow); err != nil {
				return err
			}
		} else {
			matched := make([]model.ProjectInterfaceRow, 0, 200)
			if _, err := s.devSvc.iterateProjectInterfacesRegex(ctx, projectID, query, matcher, func(p model.ProjectInterfaceRow) error {
				matched = append(matched, p)
				return nil
			}); err != nil {
				return err
			}
			sortProjectInterfaceRows(matched, query.SortBy, query.SortOrder)
			for _, p := range matched {
				if err := writeRow(p); err != nil {
					return err
				}
			}
		}
	} else {
		for {
			page, err := s.devSvc.ListProjectInterfacesContext(ctx, projectID, query)
			if err != nil {
				return err
			}
			for _, p := range page.Items {
				if err := writeRow(p); err != nil {
					return err
				}
			}
			if len(page.Items) == 0 || count >= page.Total {
				break
			}
			query.Page++
		}
	}
	lastCol, _ := excelize.ColumnNumberToName(len(headers))
	_ = f.AutoFilter(sheet, fmt.Sprintf("A1:%s%d", lastCol, maxInt(2, count+1)), nil)
	st.applyOuterBorder(f, sheet, 1, 1, len(headers), maxInt(1, count+1))
	freezeTopRow(f, sheet)
	return ctx.Err()
}

func buildOOBCoverageSheet(f *excelize.File, sheet string, st lldStyleBundle, devices []model.ProjectDevice, links []model.ProjectLink) {
	widths := []float64{8, 22, 14, 18, 16, 14, 38}
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, w)
	}
	headers := []string{"序号", "设备名称", "网络层级", "管理 IP", "带外覆盖状态", "管理连线数", "带外接入对端详情"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"1", h)
		_ = f.SetCellStyle(sheet, col+"1", col+"1", st.thNavy)
	}

	oobPeers := make(map[string][]string)
	for _, l := range links {
		if l.LinkUsage != "mgmt" && l.LinkUsage != "console" {
			continue
		}
		tag := "mgmt"
		if l.LinkUsage == "console" {
			tag = "console"
		}
		oobPeers[l.SrcDeviceID] = append(oobPeers[l.SrcDeviceID], fmt.Sprintf("[%s] %s → %s(%s)", tag, l.SrcPortName, l.DstHostname, l.DstPortName))
		oobPeers[l.DstDeviceID] = append(oobPeers[l.DstDeviceID], fmt.Sprintf("[%s] %s → %s(%s)", tag, l.DstPortName, l.SrcHostname, l.SrcPortName))
	}

	for idx, d := range devices {
		r := idx + 2
		peers := oobPeers[d.ID]
		covered := "已覆盖"
		stStyle := st.tdPassGreen
		if len(peers) == 0 {
			covered = "未接入带外"
			stStyle = st.tdWarnAmber
		}
		vals := []any{idx + 1, d.Hostname, d.Tier, d.MgmtIP, covered, len(peers), strings.Join(peers, "; ")}
		for cIdx, v := range vals {
			v = neutralizeExcelValue(v)
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", col, r)
			_ = f.SetCellValue(sheet, cell, v)
			if cIdx == 4 {
				_ = f.SetCellStyle(sheet, cell, cell, stStyle)
			} else if cIdx == 0 || cIdx == 2 || cIdx == 5 {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
			} else {
				_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
			}
		}
	}
	st.applyOuterBorder(f, sheet, 1, 1, len(headers), maxInt(1, len(devices)+1))
	freezeTopRow(f, sheet)
}

// FormatCableTag generates standardized cable tag IDs (CAB-0001, CAB-0002, ...).
func FormatCableTag(seq int) string {
	if seq <= 0 {
		seq = 1
	}
	return fmt.Sprintf("CAB-%04d", seq)
}

// buildSheet9PortAllocation generates Sheet 9: Full Port Allocation Matrix across all devices & ports (A5).
func (s *LLDExportService) buildSheet9PortAllocation(f *excelize.File, sheet string, st lldStyleBundle, projectID string, devices []model.ProjectDevice, links []model.ProjectLink) error {
	widths := []float64{8, 22, 20, 14, 18, 12, 14, 12, 22, 16, 16, 20, 14, 24}
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, w)
	}

	type portAlloc struct {
		peerDev, peerPort, usage, optic, cableTag, remark string
	}
	allocMap := make(map[string]portAlloc)
	for idx, l := range links {
		tag := FormatCableTag(idx + 1)
		usageLbl := UsageDisplayLabel(l.LinkUsage)
		allocMap[l.SrcInterfaceID] = portAlloc{
			peerDev:  l.DstHostname,
			peerPort: l.DstPortName,
			usage:    usageLbl,
			optic:    l.SrcOpticType,
			cableTag: tag,
			remark:   l.Remark,
		}
		allocMap[l.DstInterfaceID] = portAlloc{
			peerDev:  l.SrcHostname,
			peerPort: l.SrcPortName,
			usage:    usageLbl,
			optic:    l.DstOpticType,
			cableTag: tag,
			remark:   l.Remark,
		}
	}

	devIfaces := make(map[string][]model.DeviceInterface, len(devices))
	totalPorts := 0
	usedPorts := 0
	for _, d := range devices {
		ifaces, err := s.devSvc.ListDeviceInterfaces(projectID, d.ID)
		if err != nil {
			return fmt.Errorf("读取设备 %q (%s) 的全量端口分配失败: %w", d.Hostname, d.ID, err)
		}
		devIfaces[d.ID] = ifaces
		for _, p := range ifaces {
			totalPorts++
			if _, ok := allocMap[p.ID]; ok {
				usedPorts++
			}
		}
	}
	utilPct := 0.0
	if totalPorts > 0 {
		utilPct = float64(usedPorts) * 100 / float64(totalPorts)
	}

	_ = f.MergeCell(sheet, "A1", "N1")
	_ = f.SetCellValue(sheet, "A1", fmt.Sprintf("全量设备端口分配与空闲率明细表 —— 总端口 %d / 已用 %d / 空闲 %d（利用率 %.1f%%）",
		totalPorts, usedPorts, totalPorts-usedPorts, utilPct))
	_ = f.SetCellStyle(sheet, "A1", "N1", st.sectionHeader)

	headers := []string{
		"序号", "设备名称", "设备型号", "机房/机柜", "端口名称", "速率", "连接器类型",
		"占用状态", "对端设备", "对端端口", "链路用途", "本端光模块", "线缆编号", "备注",
	}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"2", h)
		_ = f.SetCellStyle(sheet, col+"2", col+"2", st.thNavy)
	}

	row := 3
	seq := 1
	for _, d := range devices {
		loc := strings.Trim(strings.Join([]string{d.Room, d.Cabinet}, "/"), "/")
		if loc == "" {
			loc = "-"
		}
		for _, p := range devIfaces[d.ID] {
			alloc, busy := allocMap[p.ID]
			stText := "空闲"
			stStyle := st.tdPassGreen
			if busy {
				stText = "已占用"
				stStyle = st.tdWarnAmber
			}
			vals := []any{
				seq, d.Hostname, d.Model, loc, p.PortName, p.PortRate, p.Connector,
				stText, emptyFallback(alloc.peerDev, "-"), emptyFallback(alloc.peerPort, "-"),
				emptyFallback(alloc.usage, "-"), emptyFallback(alloc.optic, "-"),
				emptyFallback(alloc.cableTag, "-"), alloc.remark,
			}
			for cIdx, v := range vals {
				v = neutralizeExcelValue(v)
				col, _ := excelize.ColumnNumberToName(cIdx + 1)
				cell := fmt.Sprintf("%s%d", col, row)
				_ = f.SetCellValue(sheet, cell, v)
				switch {
				case cIdx == 7:
					_ = f.SetCellStyle(sheet, cell, cell, stStyle)
				case cIdx == 0 || cIdx == 5 || cIdx == 6 || cIdx == 12:
					_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
				default:
					_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
				}
			}
			row++
			seq++
		}
	}
	_ = f.AutoFilter(sheet, fmt.Sprintf("A2:N%d", maxInt(3, row-1)), nil)
	st.applyOuterBorder(f, sheet, 1, 1, 14, maxInt(2, row-1))
	return nil
}

// buildSheet10CableLabels generates Sheet 10: Printable A/B end Cable Labels table (A12).
func (s *LLDExportService) buildSheet10CableLabels(f *excelize.File, sheet string, st lldStyleBundle, links []model.ProjectLink) {
	widths := []float64{14, 12, 22, 24, 16, 22, 24, 16, 24, 12, 46}
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, w)
	}

	_ = f.MergeCell(sheet, "A1", "K1")
	_ = f.SetCellValue(sheet, "A1", fmt.Sprintf("工程线缆跳线标签打印表（共 %d 条链路 / %d 张 A-B 双端对贴标签）", len(links), len(links)*2))
	_ = f.SetCellStyle(sheet, "A1", "K1", st.sectionHeader)

	headers := []string{
		"线缆编号", "标签方向", "本端设备", "本端位置(机房/机柜/U位)", "本端端口",
		"对端设备", "对端位置(机房/机柜/U位)", "对端端口", "光纤/线缆规格", "长度(m)", "标签简码(打印直接粘贴)",
	}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"2", h)
		_ = f.SetCellStyle(sheet, col+"2", col+"2", st.thTeal)
	}

	fmtLoc := func(room, cab, ut string) string {
		parts := []string{}
		if strings.TrimSpace(room) != "" {
			parts = append(parts, room)
		}
		if strings.TrimSpace(cab) != "" {
			parts = append(parts, cab)
		}
		if strings.TrimSpace(ut) != "" {
			parts = append(parts, ut)
		}
		if len(parts) == 0 {
			return "-"
		}
		return strings.Join(parts, "/")
	}

	row := 3
	for idx, l := range links {
		tag := FormatCableTag(idx + 1)
		srcLoc := fmtLoc(l.SrcRoom, l.SrcCabinet, l.SrcUText)
		dstLoc := fmtLoc(l.DstRoom, l.DstCabinet, l.DstUText)
		var lenVal any = "-"
		if l.CableLength != nil {
			lenVal = *l.CableLength
		}

		entries := []struct {
			dir      string
			selfDev  string
			selfLoc  string
			selfPort string
			peerDev  string
			peerLoc  string
			peerPort string
		}{
			{"A端(源端)", l.SrcHostname, srcLoc, l.SrcPortName, l.DstHostname, dstLoc, l.DstPortName},
			{"B端(宿端)", l.DstHostname, dstLoc, l.DstPortName, l.SrcHostname, srcLoc, l.SrcPortName},
		}
		for _, e := range entries {
			sticker := fmt.Sprintf("[%s] %s:%s -> %s:%s (%s)", tag, e.selfDev, e.selfPort, e.peerDev, e.peerPort, emptyFallback(l.FiberType, partCategoryLabel(l.PartCategory)))
			vals := []any{
				tag, e.dir, e.selfDev, e.selfLoc, e.selfPort,
				e.peerDev, e.peerLoc, e.peerPort, emptyFallback(l.FiberType, partCategoryLabel(l.PartCategory)), lenVal, sticker,
			}
			for cIdx, v := range vals {
				v = neutralizeExcelValue(v)
				col, _ := excelize.ColumnNumberToName(cIdx + 1)
				cell := fmt.Sprintf("%s%d", col, row)
				_ = f.SetCellValue(sheet, cell, v)
				if cIdx == 0 || cIdx == 1 || cIdx == 9 {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdCenter)
				} else {
					_ = f.SetCellStyle(sheet, cell, cell, st.tdNormal)
				}
			}
			row++
		}
	}
	_ = f.AutoFilter(sheet, fmt.Sprintf("A2:K%d", maxInt(3, row-1)), nil)
	st.applyOuterBorder(f, sheet, 1, 1, 11, maxInt(2, row-1))
}

// ExportPortAllocationXLSX exports Sheet 9 as a standalone .xlsx file (A5).
func (s *LLDExportService) ExportPortAllocationXLSX(projectID string) ([]byte, string, error) {
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}
	devices, err := s.devSvc.ListDevices(projectID)
	if err != nil {
		return nil, "", err
	}
	links, err := s.linkSvc.ListLinks(projectID)
	if err != nil {
		return nil, "", err
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	st := buildLLDStyles(f)
	sheet := "全量端口分配表"
	f.SetSheetName("Sheet1", sheet)
	if err := s.buildSheet9PortAllocation(f, sheet, st, projectID, devices, links); err != nil {
		return nil, "", err
	}
	autoFitWorkbook(f)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, "", err
	}
	dlName := fmt.Sprintf("%s_全量端口分配表_%s.xlsx", sanitizeFilename(proj.Name), time.Now().Format("20060102"))
	return buf.Bytes(), dlName, nil
}

// ExportCableLabelsXLSX exports Sheet 10 as a standalone .xlsx file (A12).
func (s *LLDExportService) ExportCableLabelsXLSX(projectID string) ([]byte, string, error) {
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}
	links, err := s.linkSvc.ListLinks(projectID)
	if err != nil {
		return nil, "", err
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	st := buildLLDStyles(f)
	sheet := "跳线标签打印表"
	f.SetSheetName("Sheet1", sheet)
	s.buildSheet10CableLabels(f, sheet, st, links)
	autoFitWorkbook(f)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, "", err
	}
	dlName := fmt.Sprintf("%s_跳线标签打印表_%s.xlsx", sanitizeFilename(proj.Name), time.Now().Format("20060102"))
	return buf.Bytes(), dlName, nil
}
