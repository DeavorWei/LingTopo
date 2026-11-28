package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// ExcelImportService generates dynamic Excel import templates and performs incremental Upsert of project devices.
type ExcelImportService struct {
	projMgr   *database.ProjectDBManager
	devCenter *DeviceCenterService
}

func NewExcelImportService(projMgr *database.ProjectDBManager, devCenter *DeviceCenterService) *ExcelImportService {
	return &ExcelImportService{
		projMgr:   projMgr,
		devCenter: devCenter,
	}
}

// ExcelImportReport summarizes an incremental Excel device import operation.
type ExcelImportReport struct {
	CreatedCount    int      `json:"created_count"`
	UpdatedCount    int      `json:"updated_count"`
	AutoPlacedCount int      `json:"auto_placed_count"`
	UConflictCount  int      `json:"u_conflict_count"`
	ChassisPending  int      `json:"chassis_pending"`
	MediaWarnings   []string `json:"media_warnings"`
	RowErrors       []string `json:"row_errors"`
}

// GenerateDeviceImportTemplate creates a styled .xlsx template populated with live Device Center models dropdown.
func (s *ExcelImportService) GenerateDeviceImportTemplate() ([]byte, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	mainSheet := "设备清单"
	refSheet := "可用设备型号参考"
	f.SetSheetName("Sheet1", mainSheet)
	_, _ = f.NewSheet(refSheet)

	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 11, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#1E40AF"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "left", Color: "#CBD5E1", Style: 1},
			{Type: "right", Color: "#CBD5E1", Style: 1},
			{Type: "top", Color: "#CBD5E1", Style: 1},
			{Type: "bottom", Color: "#CBD5E1", Style: 1},
		},
	})

	headers := []string{"序号", "区域", "机房", "机柜", "起始U位", "占用U高", "设备名称", "设备角色", "设备型号", "设备状态", "序列号", "网络层级", "管理IP", "备注"}
	widths := []float64{8, 16, 18, 12, 12, 10, 24, 16, 36, 12, 22, 12, 18, 28}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := col + "1"
		_ = f.SetCellValue(mainSheet, cell, h)
		_ = f.SetCellStyle(mainSheet, cell, cell, headerStyle)
		_ = f.SetColWidth(mainSheet, col, col, widths[i])
	}
	_ = f.SetRowHeight(mainSheet, 1, 28)

	// Sample example rows
	samples := [][]any{
		{1, "生产核心区", "3F-A机房", "A01", 40, 1, "DC-Core-SW01", "核心交换机", "S6730-H48X6C-TV2", "新增", "", "核心", "10.0.0.11", "M-LAG主设备"},
		{2, "生产核心区", "3F-A机房", "A02", 40, 1, "DC-Core-SW02", "核心交换机", "S6730-H48X6C-TV2", "新增", "", "核心", "10.0.0.12", "M-LAG备设备"},
		{3, "生产核心区", "3F-A机房", "A01", 20, 2, "App-Server-01", "业务服务器", "2U通用机架服务器 (port1-9)", "利旧", "SN20260001", "服务器", "10.0.1.21", ""},
	}
	for rIdx, row := range samples {
		rowNum := rIdx + 2
		for cIdx, val := range row {
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			_ = f.SetCellValue(mainSheet, fmt.Sprintf("%s%d", col, rowNum), val)
		}
	}

	// Populate reference sheet with all Device Center templates
	templates, err := s.devCenter.ListTemplates("", "", "")
	if err != nil {
		return nil, err
	}
	refHeaders := []string{"设备型号 (复制或下拉选择)", "厂商", "类别", "形态", "默认U高", "固定端口数", "说明"}
	refWidths := []float64{38, 14, 14, 12, 10, 12, 48}
	for i, h := range refHeaders {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := col + "1"
		_ = f.SetCellValue(refSheet, cell, h)
		_ = f.SetCellStyle(refSheet, cell, cell, headerStyle)
		_ = f.SetColWidth(refSheet, col, col, refWidths[i])
	}
	for idx, t := range templates {
		r := idx + 2
		ff := "盒式/固定口"
		if t.FormFactor == "chassis" {
			ff = "框式插卡"
		}
		_ = f.SetCellValue(refSheet, fmt.Sprintf("A%d", r), t.Model)
		_ = f.SetCellValue(refSheet, fmt.Sprintf("B%d", r), t.Vendor)
		_ = f.SetCellValue(refSheet, fmt.Sprintf("C%d", r), t.Category)
		_ = f.SetCellValue(refSheet, fmt.Sprintf("D%d", r), ff)
		_ = f.SetCellValue(refSheet, fmt.Sprintf("E%d", r), t.UHeight)
		_ = f.SetCellValue(refSheet, fmt.Sprintf("F%d", r), t.TotalPorts)
		_ = f.SetCellValue(refSheet, fmt.Sprintf("G%d", r), t.DisplayName)
	}

	if len(templates) > 0 {
		dv := excelize.NewDataValidation(true)
		dv.Sqref = "I2:I500"
		dv.SetSqrefDropList(fmt.Sprintf("'%s'!$A$2:$A$%d", refSheet, len(templates)+1))
		_ = f.AddDataValidation(mainSheet, dv)
	}
	dvStatus := excelize.NewDataValidation(true)
	dvStatus.Sqref = "J2:J500"
	_ = dvStatus.SetDropList([]string{"新增", "利旧", "搬迁", "替换退网"})
	_ = f.AddDataValidation(mainSheet, dvStatus)

	_ = f.SetPanes(mainSheet, &excelize.Panes{
		Freeze:      true,
		XSplit:      0,
		YSplit:      1,
		TopLeftCell: "A2",
		ActivePane:  "bottomLeft",
	})

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var (
	uRangeParseRegex  = regexp.MustCompile(`(?i)^(?:U\s*(\d+)|(\d+)\s*U?)(?:\s*[-~至]\s*(?:U\s*(\d+)|(\d+)\s*U?))?$`)
	uHeightParseRegex = regexp.MustCompile(`(?i)^(\d+)\s*U?$`)
)

// ParseUText parses "1", "1U", "1u", "U40", "U40-U41", "40U-41U", "40-43" (case-insensitive) into uStart and optional inferred height.
func ParseUText(raw string) (uStart *int, inferredHeight int, err error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "待定" {
		return nil, 0, nil
	}
	m := uRangeParseRegex.FindStringSubmatch(s)
	if len(m) == 0 {
		return nil, 0, fmt.Errorf("无法解析 U 位格式 [%s]（示例: 1、1U、1u、U40 或 U40-U41）", raw)
	}
	v1Str := m[1]
	if v1Str == "" {
		v1Str = m[2]
	}
	v1, err := strconv.Atoi(v1Str)
	if err != nil || v1 <= 0 {
		return nil, 0, fmt.Errorf("起始 U 位必须大于 0")
	}
	v2Str := m[3]
	if v2Str == "" {
		v2Str = m[4]
	}
	if v2Str != "" {
		v2, err := strconv.Atoi(v2Str)
		if err != nil || v2 <= 0 {
			return nil, 0, fmt.Errorf("起始 U 位必须大于 0")
		}
		if v2 < v1 {
			v1, v2 = v2, v1
		}
		return &v1, v2 - v1 + 1, nil
	}
	return &v1, 0, nil
}

// ParseUHeightText parses "1", "1U", "1u" (case-insensitive) into an explicit U height.
// Returns 0 without error when blank or placeholder ("-", "待定").
func ParseUHeightText(raw string) (int, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "待定" {
		return 0, nil
	}
	m := uHeightParseRegex.FindStringSubmatch(s)
	if len(m) == 0 {
		return 0, fmt.Errorf("无法解析占用 U 高格式 [%s]（示例: 1、1U、1u）", raw)
	}
	v, err := strconv.Atoi(m[1])
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("占用 U 高必须大于 0")
	}
	return v, nil
}

// ImportDevicesExcel performs incremental Upsert by hostname (compatible with both import template and exported LLD Sheet 2).
func (s *ExcelImportService) ImportDevicesExcel(projectID string, fileBytes []byte) (*ExcelImportReport, error) {
	f, err := excelize.OpenReader(bytes.NewReader(fileBytes))
	if err != nil {
		return nil, fmt.Errorf("解析 Excel 文件失败: %w", err)
	}
	defer func() { _ = f.Close() }()

	sheetName := ""
	for _, name := range f.GetSheetList() {
		if strings.Contains(name, "设备清单") {
			sheetName = name
			break
		}
	}
	if sheetName == "" {
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, fmt.Errorf("Excel 文件不包含任何工作表")
		}
		sheetName = sheets[0]
	}

	rows, err := f.GetRows(sheetName)
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, fmt.Errorf("工作表 [%s] 无有效设备数据行", sheetName)
	}

	// Locate header row (row 1 or first row containing "设备名称")
	headerRowIdx := -1
	colMap := make(map[string]int)
	for rIdx := 0; rIdx < len(rows) && rIdx < 5; rIdx++ {
		for cIdx, cell := range rows[rIdx] {
			clean := strings.TrimSpace(cell)
			if clean == "设备名称" {
				headerRowIdx = rIdx
			}
			colMap[clean] = cIdx
		}
		if headerRowIdx >= 0 {
			break
		}
	}
	if headerRowIdx < 0 {
		return nil, fmt.Errorf("未找到包含 [设备名称] 列的表头行")
	}

	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	report := &ExcelImportReport{
		MediaWarnings: []string{},
		RowErrors:     []string{},
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	autoLayoutIdx := 0
	_ = tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE on_canvas = 1`).Scan(&autoLayoutIdx)

	getCell := func(row []string, names ...string) string {
		for _, n := range names {
			if idx, ok := colMap[n]; ok && idx < len(row) {
				if val := strings.TrimSpace(row[idx]); val != "" {
					return val
				}
			}
		}
		return ""
	}

	for rIdx := headerRowIdx + 1; rIdx < len(rows); rIdx++ {
		excelRowNo := rIdx + 1
		row := rows[rIdx]
		hostname := getCell(row, "设备名称")
		modelName := getCell(row, "设备型号")
		if hostname == "" && modelName == "" {
			continue
		}
		if hostname == "" {
			report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行：设备名称为空，已跳过", excelRowNo))
			continue
		}

		region := getCell(row, "区域")
		room := getCell(row, "机房")
		cabinet := getCell(row, "机柜")
		uRaw := getCell(row, "起始U位", "U位", "U位区间", "U位区间(如U40-U41)")
		uHeightRaw := getCell(row, "占用U高")
		role := getCell(row, "设备角色")
		tier := getCell(row, "网络层级", "层级")
		statusRaw := getCell(row, "设备状态", "状态")
		serialNo := getCell(row, "序列号", "SN", "设备序列号")
		mgmtIPRaw := getCell(row, "管理IP")
		remark := getCell(row, "备注")

		mgmtIP, ipErr := ValidateOptionalMgmtIP(mgmtIPRaw)
		if ipErr != nil {
			report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, ipErr))
			continue
		}

		devStatus := ""
		if statusRaw != "" {
			var stErr error
			devStatus, stErr = NormalizeDeviceStatus(statusRaw)
			if stErr != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, stErr))
				continue
			}
		}

		uStart, inferredH, uErr := ParseUText(uRaw)
		if uErr != nil {
			report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, uErr))
			continue
		}
		explicitH, hErr := ParseUHeightText(uHeightRaw)
		if hErr != nil {
			report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, hErr))
			continue
		}

		// Check if hostname already exists in project -> Upsert (preserve coordinates, chassis cards, and links!)
		var existingID, existingStatus, existingSN, existingTier string
		var existingHeight int
		qErr := tx.QueryRow(`SELECT id, u_height, status, serial_no, tier FROM project_devices WHERE LOWER(hostname) = LOWER(?)`, hostname).
			Scan(&existingID, &existingHeight, &existingStatus, &existingSN, &existingTier)
		if qErr == nil {
			finalH := existingHeight
			if explicitH > 0 {
				finalH = explicitH
			} else if inferredH > 0 {
				finalH = inferredH
			}
			if finalH <= 0 {
				finalH = 1
			}
			if room != "" && cabinet != "" && uStart != nil {
				hasUConflict, conflictMsg, uValErr := EnsureCabinetAndValidateUTx(tx, existingID, region, room, cabinet, uStart, finalH)
				if uValErr != nil {
					report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] U位校验异常: %v", excelRowNo, hostname, uValErr))
					continue
				}
				if hasUConflict {
					report.UConflictCount++
					report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 已拦截：%s", excelRowNo, hostname, conflictMsg))
					continue
				}
			} else if uStart != nil {
				// U slot set but room/cabinet missing: the device cannot be placed and the U
				// conflict check would silently be bypassed -> block the row.
				report.UConflictCount++
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 已拦截：填写了 U 位 [%s] 但机房/机柜为空，无法校验 U 位冲突，请补全机房与机柜后重试", excelRowNo, hostname, uRaw))
				continue
			} else if room != "" && cabinet != "" {
				regNorm := emptyFallback(region, "默认区域")
				cabID := "cab_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
				_, _ = tx.Exec(`
					INSERT OR IGNORE INTO project_cabinets (id, region, room, cabinet, total_u, sort_order, remark)
					VALUES (?, ?, ?, ?, ?, 0, '')
				`, cabID, regNorm, room, cabinet, GetProjectDefaultRackU(tx))
			}
			finalStatus := devStatus
			if finalStatus == "" {
				finalStatus = existingStatus
			}
			if finalStatus == "" {
				finalStatus = "new"
			}
			finalSN := serialNo
			if finalSN == "" {
				finalSN = existingSN
			}
			finalTier := tier
			if finalTier == "" {
				finalTier = existingTier
			}
			_, err = tx.Exec(`
				UPDATE project_devices SET
					hostname=?, role=?, tier=?, status=?, serial_no=?, region=?, room=?, cabinet=?, u_start=?, u_height=?,
					mgmt_ip=?, remark=?, updated_at=?
				WHERE id=?
			`, hostname, role, finalTier, finalStatus, finalSN, region, room, cabinet, uStart, finalH, mgmtIP, remark, now, existingID)
			if err != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 更新失败: %v", excelRowNo, hostname, err))
				continue
			}
			warns, err := RecalculateDeviceLinksSpaceTx(tx, existingID)
			if err == nil && len(warns) > 0 {
				report.MediaWarnings = append(report.MediaWarnings, warns...)
			}
			report.UpdatedCount++
			continue
		}

		// New device -> look up model in global Device Center
		if modelName == "" {
			report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：新增设备未填写 [设备型号]", excelRowNo, hostname))
			continue
		}
		tpl, err := s.devCenter.FindTemplateByModel(modelName)
		if err != nil || tpl == nil {
			report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：设备型号 [%s] 未在全局设备中心找到，请先在设备中心创建该型号", excelRowNo, hostname, modelName))
			continue
		}

		finalH := tpl.UHeight
		if explicitH > 0 {
			finalH = explicitH
		} else if inferredH > 0 {
			finalH = inferredH
		}
		if finalH <= 0 {
			finalH = 1
		}

		devID := "dev_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		if room != "" && cabinet != "" && uStart != nil {
			hasUConflict, conflictMsg, uValErr := EnsureCabinetAndValidateUTx(tx, devID, region, room, cabinet, uStart, finalH)
			if uValErr != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] U位校验异常: %v", excelRowNo, hostname, uValErr))
				continue
			}
			if hasUConflict {
				report.UConflictCount++
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 已拦截：%s", excelRowNo, hostname, conflictMsg))
				continue
			}
		} else if uStart != nil {
			// U slot set but room/cabinet missing: same bypass gap as the update branch.
			report.UConflictCount++
			report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 已拦截：填写了 U 位 [%s] 但机房/机柜为空，无法校验 U 位冲突，请补全机房与机柜后重试", excelRowNo, hostname, uRaw))
			continue
		} else if room != "" && cabinet != "" {
			regNorm := emptyFallback(region, "默认区域")
			cabID := "cab_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
			_, _ = tx.Exec(`
				INSERT OR IGNORE INTO project_cabinets (id, region, room, cabinet, total_u, sort_order, remark)
				VALUES (?, ?, ?, ?, ?, 0, '')
			`, cabID, regNorm, room, cabinet, GetProjectDefaultRackU(tx))
		}

		chassisReady := tpl.FormFactor != "chassis"
		onCanvas := chassisReady
		if !chassisReady {
			report.ChassisPending++
		}

		expanded, err := ExpandPortGroups(tpl.PortGroups, "")
		if err != nil {
			report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 展开端口失败: %v", excelRowNo, hostname, err))
			continue
		}

		cx := float64(120 + (autoLayoutIdx%5)*230)
		cy := float64(120 + (autoLayoutIdx/5)*150)
		if onCanvas {
			autoLayoutIdx++
			report.AutoPlacedCount++
		}

		finalNewStatus := devStatus
		if finalNewStatus == "" {
			finalNewStatus = "new"
		}

		snapBytes, _ := json.Marshal(tpl)
		_, err = tx.Exec(`
			INSERT INTO project_devices (
				id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
				role, tier, status, serial_no, region, room, cabinet, u_start, u_height, power_w, weight_kg, mgmt_ip, chassis_ready, on_canvas,
				canvas_x, canvas_y, remark, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, devID, hostname, tpl.ID, string(snapBytes), tpl.Vendor, tpl.Category, tpl.FormFactor, tpl.Model,
			role, tier, finalNewStatus, serialNo, region, room, cabinet, uStart, finalH, tpl.PowerW, tpl.WeightKg, mgmtIP, boolToInt(chassisReady), boolToInt(onCanvas),
			cx, cy, remark, now, now)
		if err != nil {
			report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 入库失败: %v", excelRowNo, hostname, err))
			continue
		}
		if err := insertExpandedInterfacesTx(tx, devID, expanded); err != nil {
			report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 端口入库失败: %v", excelRowNo, hostname, err))
			continue
		}
		report.CreatedCount++
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	// Add DB-wide residual conflicts on top of the rows already intercepted inside the
	// transaction (intercepted rows are NOT committed, so they are not part of `conflicts`),
	// instead of overwriting the intercepted count reported via RowErrors.
	if conflicts, err := ComputeDeviceUConflicts(pdb); err == nil {
		report.UConflictCount += len(conflicts)
	} else {
		logger.Warn("excel_import", "ComputeDeviceUConflicts after import proj=%s failed: %v", projectID, err)
	}
	logger.Info("excel_import", "Imported Excel proj=%s created=%d updated=%d u_conflicts=%d errors=%d",
		projectID, report.CreatedCount, report.UpdatedCount, report.UConflictCount, len(report.RowErrors))
	return report, nil
}

// PreviewDevicesExcel inspects an uploaded device Excel file without mutating DB and detects creates/updates/missing models/U-conflicts (C10).
func (s *ExcelImportService) PreviewDevicesExcel(projectID string, fileBytes []byte) (*model.ExcelImportPreviewResponse, error) {
	f, err := excelize.OpenReader(bytes.NewReader(fileBytes))
	if err != nil {
		return nil, fmt.Errorf("解析 Excel 文件失败: %w", err)
	}
	defer func() { _ = f.Close() }()

	sheetName := ""
	for _, name := range f.GetSheetList() {
		if strings.Contains(name, "设备清单") {
			sheetName = name
			break
		}
	}
	if sheetName == "" {
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, fmt.Errorf("Excel 文件不包含任何工作表")
		}
		sheetName = sheets[0]
	}

	rows, err := f.GetRows(sheetName)
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, fmt.Errorf("工作表 [%s] 无有效设备数据行", sheetName)
	}

	headerRowIdx := -1
	colMap := make(map[string]int)
	for rIdx := 0; rIdx < len(rows) && rIdx < 5; rIdx++ {
		for cIdx, cell := range rows[rIdx] {
			clean := strings.TrimSpace(cell)
			if clean == "设备名称" {
				headerRowIdx = rIdx
			}
			colMap[clean] = cIdx
		}
		if headerRowIdx >= 0 {
			break
		}
	}
	if headerRowIdx < 0 {
		return nil, fmt.Errorf("未找到包含 [设备名称] 列的表头行")
	}

	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	type occSlot struct {
		id, hostname, region, room, cabinet string
		uStart, uHeight                     int
	}
	existingHosts := make(map[string]struct {
		id, model, formFactor string
		uHeight               int
	})
	var occSlots []occSlot
	dRows, err := pdb.Query(`SELECT id, hostname, model, form_factor, region, room, cabinet, u_start, u_height FROM project_devices`)
	if err != nil {
		return nil, err
	}
	for dRows.Next() {
		var id, host, mod, ff, reg, rm, cab string
		var uStart *int
		var uH int
		if dRows.Scan(&id, &host, &mod, &ff, &reg, &rm, &cab, &uStart, &uH) == nil {
			existingHosts[strings.ToLower(strings.TrimSpace(host))] = struct {
				id, model, formFactor string
				uHeight               int
			}{id: id, model: mod, formFactor: ff, uHeight: uH}
			if uStart != nil && strings.TrimSpace(rm) != "" && strings.TrimSpace(cab) != "" {
				occSlots = append(occSlots, occSlot{
					id: id, hostname: host, region: strings.TrimSpace(reg), room: strings.TrimSpace(rm), cabinet: strings.TrimSpace(cab),
					uStart: *uStart, uHeight: maxInt(1, uH),
				})
			}
		}
	}
	dRows.Close()

	rackCaps := make(map[string]int)
	cRows, _ := pdb.Query(`SELECT region, room, cabinet, total_u FROM project_cabinets`)
	if cRows != nil {
		for cRows.Next() {
			var reg, rm, cab string
			var tu int
			if cRows.Scan(&reg, &rm, &cab, &tu) == nil {
				rackCaps[rackKey(reg, rm, cab)] = tu
			}
		}
		cRows.Close()
	}
	defaultRackU := GetProjectDefaultRackU(pdb)

	resp := &model.ExcelImportPreviewResponse{
		SheetName: sheetName,
		Rows:      []model.ExcelImportPreviewRow{},
		RowErrors: []string{},
	}

	getCell := func(row []string, names ...string) string {
		for _, n := range names {
			if idx, ok := colMap[n]; ok && idx < len(row) {
				if val := strings.TrimSpace(row[idx]); val != "" {
					return val
				}
			}
		}
		return ""
	}

	for rIdx := headerRowIdx + 1; rIdx < len(rows); rIdx++ {
		excelRowNo := rIdx + 1
		row := rows[rIdx]
		hostname := getCell(row, "设备名称")
		modelName := getCell(row, "设备型号")
		if hostname == "" && modelName == "" {
			continue
		}

		region := getCell(row, "区域")
		room := getCell(row, "机房")
		cabinet := getCell(row, "机柜")
		uRaw := getCell(row, "起始U位", "U位", "U位区间", "U位区间(如U40-U41)")
		uHeightRaw := getCell(row, "占用U高")
		statusRaw := getCell(row, "设备状态", "状态")
		mgmtIPRaw := getCell(row, "管理IP")
		locDesc := strings.TrimSpace(fmt.Sprintf("%s %s %s", room, cabinet, uRaw))

		if hostname == "" {
			msg := fmt.Sprintf("第 %d 行：设备名称为空，将跳过", excelRowNo)
			resp.ErrorCount++
			resp.RowErrors = append(resp.RowErrors, msg)
			resp.Rows = append(resp.Rows, model.ExcelImportPreviewRow{
				RowNo: excelRowNo, Action: "error", Model: modelName, Location: locDesc, Message: msg,
			})
			continue
		}

		if statusRaw != "" {
			if _, stErr := NormalizeDeviceStatus(statusRaw); stErr != nil {
				msg := fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, stErr)
				resp.ErrorCount++
				resp.RowErrors = append(resp.RowErrors, msg)
				resp.Rows = append(resp.Rows, model.ExcelImportPreviewRow{
					RowNo: excelRowNo, Action: "error", Hostname: hostname, Model: modelName, Location: locDesc, Status: statusRaw, Message: msg,
				})
				continue
			}
		}

		if _, ipErr := ValidateOptionalMgmtIP(mgmtIPRaw); ipErr != nil {
			msg := fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, ipErr)
			resp.ErrorCount++
			resp.RowErrors = append(resp.RowErrors, msg)
			resp.Rows = append(resp.Rows, model.ExcelImportPreviewRow{
				RowNo: excelRowNo, Action: "error", Hostname: hostname, Model: modelName, Location: locDesc, Status: statusRaw, Message: msg,
			})
			continue
		}

		uStart, inferredH, uErr := ParseUText(uRaw)
		if uErr != nil {
			msg := fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, uErr)
			resp.ErrorCount++
			resp.RowErrors = append(resp.RowErrors, msg)
			resp.Rows = append(resp.Rows, model.ExcelImportPreviewRow{
				RowNo: excelRowNo, Action: "error", Hostname: hostname, Model: modelName, Location: locDesc, Message: msg,
			})
			continue
		}
		explicitH, hErr := ParseUHeightText(uHeightRaw)
		if hErr != nil {
			msg := fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, hErr)
			resp.ErrorCount++
			resp.RowErrors = append(resp.RowErrors, msg)
			resp.Rows = append(resp.Rows, model.ExcelImportPreviewRow{
				RowNo: excelRowNo, Action: "error", Hostname: hostname, Model: modelName, Location: locDesc, Message: msg,
			})
			continue
		}

		ex, isExisting := existingHosts[strings.ToLower(hostname)]
		finalH := 1
		finalModel := modelName
		action := "create"
		note := "将新建设备并自动入画布"

		if isExisting {
			action = "update"
			note = "将增量更新位置与属性"
			if finalModel == "" {
				finalModel = ex.model
			}
			finalH = maxInt(1, ex.uHeight)
			if explicitH > 0 {
				finalH = explicitH
			} else if inferredH > 0 {
				finalH = inferredH
			}
			resp.UpdateCount++
		} else {
			if modelName == "" {
				msg := fmt.Sprintf("第 %d 行 [%s]：新增设备未填写 [设备型号]", excelRowNo, hostname)
				resp.ErrorCount++
				resp.RowErrors = append(resp.RowErrors, msg)
				resp.Rows = append(resp.Rows, model.ExcelImportPreviewRow{
					RowNo: excelRowNo, Action: "error", Hostname: hostname, Location: locDesc, Message: msg,
				})
				continue
			}
			tpl, err := s.devCenter.FindTemplateByModel(modelName)
			if err != nil || tpl == nil {
				msg := fmt.Sprintf("第 %d 行 [%s]：设备型号 [%s] 未在全局设备中心找到", excelRowNo, hostname, modelName)
				resp.ErrorCount++
				resp.RowErrors = append(resp.RowErrors, msg)
				resp.Rows = append(resp.Rows, model.ExcelImportPreviewRow{
					RowNo: excelRowNo, Action: "error", Hostname: hostname, Model: modelName, Location: locDesc, Message: msg,
				})
				continue
			}
			finalH = maxInt(1, tpl.UHeight)
			if explicitH > 0 {
				finalH = explicitH
			} else if inferredH > 0 {
				finalH = inferredH
			}
			if tpl.FormFactor == "chassis" {
				resp.ChassisPending++
				note = "框式设备：导入后需配置板卡"
			}
			resp.CreateCount++
		}

		hasUConflict := false
		if uStart != nil && strings.TrimSpace(room) != "" && strings.TrimSpace(cabinet) != "" {
			rk := rackKey(region, room, cabinet)
			maxU := rackCaps[rk]
			if maxU <= 0 {
				maxU = defaultRackU
			}
			uEnd := *uStart + finalH - 1
			if uEnd > maxU {
				hasUConflict = true
				note = fmt.Sprintf("U位越界 (%s > %dU)", model.FormatURange(uStart, finalH), maxU)
			} else {
				for _, sSlot := range occSlots {
					if isExisting && sSlot.id == ex.id {
						continue
					}
					if rackKey(sSlot.region, sSlot.room, sSlot.cabinet) == rk {
						sEnd := sSlot.uStart + sSlot.uHeight - 1
						if *uStart <= sEnd && uEnd >= sSlot.uStart {
							hasUConflict = true
							note = fmt.Sprintf("与 %s(%s) U位重叠", sSlot.hostname, model.FormatURange(&sSlot.uStart, sSlot.uHeight))
							break
						}
					}
				}
			}
			if hasUConflict {
				resp.UConflictCount++
			}
			occSlots = append(occSlots, occSlot{
				id: ex.id, hostname: hostname, region: region, room: room, cabinet: cabinet,
				uStart: *uStart, uHeight: finalH,
			})
		}

		resp.Rows = append(resp.Rows, model.ExcelImportPreviewRow{
			RowNo:     excelRowNo,
			Action:    action,
			Hostname:  hostname,
			Model:     finalModel,
			Location:  locDesc,
			Status:    emptyFallback(statusRaw, "新增"),
			UConflict: hasUConflict,
			Message:   note,
		})
	}

	resp.CanImport = (resp.CreateCount > 0 || resp.UpdateCount > 0) && resp.UConflictCount == 0
	return resp, nil
}
