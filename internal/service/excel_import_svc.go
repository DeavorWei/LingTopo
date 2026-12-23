package service

import (
	"bytes"
	"database/sql"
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

// Iterate rather than GetRows so oversized sheets are rejected before materialization.
func readImportSheetRows(f *excelize.File, sheet string) ([][]string, error) {
	const maxRows = 100000
	iter, err := f.Rows(sheet)
	if err != nil {
		return nil, err
	}
	defer iter.Close()
	var rows [][]string
	for iter.Next() {
		if len(rows) >= maxRows {
			return nil, fmt.Errorf("工作表 [%s] 超过 %d 行上限", sheet, maxRows)
		}
		row, err := iter.Columns()
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	return rows, nil
}

// GenerateDeviceImportTemplate creates a styled .xlsx template populated with live Device Center models dropdown.
func (s *ExcelImportService) GenerateDeviceImportTemplate() ([]byte, error) {
	templates, err := s.devCenter.ListTemplates("", "", "")
	if err != nil {
		return nil, err
	}
	return s.buildDeviceImportTemplate(templates)
}

// GenerateDeviceImportTemplateForProject creates a styled .xlsx template filtered by the project's allowed device models when restricted.
func (s *ExcelImportService) GenerateDeviceImportTemplateForProject(projectID string) ([]byte, error) {
	templates, err := s.devCenter.ListTemplates("", "", "")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(projectID) != "" {
		pdb, err := s.projMgr.GetProjectDB(projectID)
		if err != nil {
			return nil, err
		}
		scope, err := LoadProjectCatalogScopeWithDevCenter(pdb, s.devCenter)
		if err != nil {
			return nil, err
		}
		if scope.TemplateScopeRestricted {
			filtered := make([]model.DeviceTemplate, 0, len(templates))
			for _, t := range templates {
				if scope.ValidateTemplateIDAllowed(t.ID, t.Model) == nil {
					filtered = append(filtered, t)
				}
			}
			templates = filtered
		}
	}
	return s.buildDeviceImportTemplate(templates)
}

func (s *ExcelImportService) buildDeviceImportTemplate(templates []model.DeviceTemplate) ([]byte, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	mainSheet := "设备清单"
	refSheet := "可用设备型号参考"
	f.SetSheetName("Sheet1", mainSheet)
	_, _ = f.NewSheet(refSheet)

	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 11, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#1E40AF"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#CBD5E1", Style: 1},
			{Type: "right", Color: "#CBD5E1", Style: 1},
			{Type: "top", Color: "#CBD5E1", Style: 1},
			{Type: "bottom", Color: "#CBD5E1", Style: 1},
		},
	})

	headers := []string{"序号", "区域", "机房", "机柜", "起始U位", "占用U高", "设备名称", "设备角色", "设备型号", "设备状态", "序列号", "网络层级", "管理IP", "标签", "备注"}
	widths := []float64{8, 16, 18, 12, 12, 10, 24, 16, 36, 12, 22, 12, 18, 22, 28}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := col + "1"
		_ = f.SetCellValue(mainSheet, cell, h)
		_ = f.SetCellStyle(mainSheet, cell, cell, headerStyle)
		_ = f.SetColWidth(mainSheet, col, col, widths[i])
	}

	// Sample example rows
	samples := [][]any{
		{1, "生产核心区", "3F-A机房", "A01", 40, 1, "DC-Core-SW01", "核心交换机", "S6730-H48X6C-TV2", "新增", "", "核心", "10.0.0.11", "生产网,核心", "M-LAG主设备"},
		{2, "生产核心区", "3F-A机房", "A02", 40, 1, "DC-Core-SW02", "核心交换机", "S6730-H48X6C-TV2", "新增", "", "核心", "10.0.0.12", "生产网,管理网", "M-LAG备设备"},
		{3, "生产核心区", "3F-A机房", "A01", 20, 2, "App-Server-01", "业务服务器", "2U通用机架服务器 (port1-9)", "利旧", "SN20260001", "服务器", "10.0.1.21", "生产网,服务器", ""},
	}
	for rIdx, row := range samples {
		rowNum := rIdx + 2
		for cIdx, val := range row {
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			_ = f.SetCellValue(mainSheet, fmt.Sprintf("%s%d", col, rowNum), val)
		}
	}

	// Populate reference sheet with available device templates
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

	autoFitWorkbook(f)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var (
	excelDeviceTagSeparators = regexp.MustCompile(`[,，;；、|\r\n]+`)
	uRangeParseRegex         = regexp.MustCompile(`(?i)^(?:U\s*(\d+)|(\d+)\s*U?)(?:\s*[-~至]\s*(?:U\s*(\d+)|(\d+)\s*U?))?$`)
	uHeightParseRegex        = regexp.MustCompile(`(?i)^(\d+)\s*U?$`)
)

// A missing/blank cell preserves existing tags; only an explicit value replaces them.
func parseExcelDeviceTags(raw string) ([]string, bool, error) {
	switch strings.TrimSpace(raw) {
	case "":
		return []string{}, false, nil
	case "-", "清空":
		return []string{}, true, nil
	}
	if strings.HasPrefix(strings.TrimSpace(raw), "[") {
		tags, err := model.DecodeDeviceTagsJSON(strings.TrimSpace(raw))
		return tags, true, err
	}
	tags, err := model.NormalizeDeviceTags(excelDeviceTagSeparators.Split(raw, -1))
	return tags, true, err
}

// Preserve legal punctuation and explicit-clear words when a workbook is reimported.
func formatExcelDeviceTags(tags []string) string {
	for _, tag := range tags {
		if excelDeviceTagSeparators.MatchString(tag) || strings.HasPrefix(tag, "[") || tag == "-" || tag == "清空" {
			encoded, _ := json.Marshal(tags)
			return string(encoded)
		}
	}
	return strings.Join(tags, ", ")
}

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
	return s.importDevicesExcel(projectID, fileBytes, nil)
}

// Both preview and submission execute the same validations against their own transaction.
// A preview always rolls back; a submission never trusts a prior preview.
func (s *ExcelImportService) importDevicesExcel(projectID string, fileBytes []byte, preview *model.ExcelImportPreviewResponse) (*ExcelImportReport, error) {
	if err := validateExcelFileSize(fileBytes); err != nil {
		return nil, err
	}
	f, err := excelize.OpenReader(bytes.NewReader(fileBytes), excelize.Options{UnzipSizeLimit: 128 << 20, UnzipXMLSizeLimit: 64 << 20})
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
		for _, name := range f.GetSheetList() {
			if strings.Contains(name, "设备部署与机柜台账") || strings.Contains(name, "设备位置台账") {
				sheetName = name
				break
			}
		}
	}
	if sheetName == "" {
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, fmt.Errorf("Excel 文件不包含任何工作表")
		}
		sheetName = sheets[0]
	}

	rows, err := readImportSheetRows(f, sheetName)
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
		colMap = make(map[string]int)
		for cIdx, cell := range rows[rIdx] {
			clean := strings.TrimSpace(cell)
			if clean == "设备名称" {
				headerRowIdx = rIdx
			}
			colMap[strings.ToLower(clean)] = cIdx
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

	scope, err := LoadProjectCatalogScopeWithDevCenter(tx, s.devCenter)
	if err != nil {
		return nil, err
	}

	report := &ExcelImportReport{
		MediaWarnings: []string{},
		RowErrors:     []string{},
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	autoLayoutIdx := 0
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_devices WHERE on_canvas = 1`).Scan(&autoLayoutIdx); err != nil {
		return nil, fmt.Errorf("读取画布设备数量失败: %w", err)
	}

	getCell := func(row []string, names ...string) string {
		for _, n := range names {
			if idx, ok := colMap[strings.ToLower(n)]; ok && idx < len(row) {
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
		if _, err := tx.Exec("SAVEPOINT excel_import_row"); err != nil {
			return nil, err
		}
		errorsBefore := len(report.RowErrors)
		warningsBefore := len(report.MediaWarnings)
		createdBefore, updatedBefore := report.CreatedCount, report.UpdatedCount
		conflictsBefore, pendingBefore, placedBefore := report.UConflictCount, report.ChassisPending, report.AutoPlacedCount
		layoutBefore := autoLayoutIdx
		previewRow := model.ExcelImportPreviewRow{
			RowNo: excelRowNo, Hostname: hostname, Model: modelName,
			Location: strings.TrimSpace(fmt.Sprintf("%s %s %s", getCell(row, "机房"), getCell(row, "机柜"), getCell(row, "起始U位", "U位", "U位区间", "U位区间(如U40-U41)"))),
			Status:   emptyFallback(getCell(row, "设备状态", "状态"), "新增"),
			Tags:     []string{},
		}
		processRow := func() {
			if hostname == "" {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行：设备名称为空，已跳过", excelRowNo))
				return
			}

			region := getCell(row, "区域")
			room := getCell(row, "机房")
			cabinet := getCell(row, "机柜")
			uRaw := getCell(row, "起始U位", "U位", "U位区间", "U位区间(如U40-U41)")
			uHeightRaw := getCell(row, "占用U高")
			rackSlotRaw := getCell(row, "安装槽位", "半宽槽位", "槽位", "rack_slot", "slot")
			rackSlot, slotErr := model.ParseRackSlot(rackSlotRaw)
			if slotErr != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, slotErr))
				return
			}
			role := getCell(row, "设备角色")
			tier := getCell(row, "网络层级", "层级")
			statusRaw := getCell(row, "设备状态", "状态")
			serialNo := getCell(row, "序列号", "SN", "设备序列号")
			mgmtIPRaw := getCell(row, "管理IP")
			remark := getCell(row, "备注")
			var tagsRaw string
			for _, alias := range []string{"标签", "设备标签", "子网标签", "所属子网", "tags", "tag"} {
				if idx, ok := colMap[alias]; ok {
					if idx < len(row) {
						tagsRaw = row[idx]
					}
					break
				}
			}
			tags, tagsSupplied, tagsErr := parseExcelDeviceTags(tagsRaw)
			if tagsErr != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 标签校验失败: %v", excelRowNo, hostname, tagsErr))
				return
			}
			previewRow.Tags = tags

			mgmtIP, ipErr := ValidateOptionalMgmtIP(mgmtIPRaw)
			if ipErr != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, ipErr))
				return
			}

			devStatus := ""
			if statusRaw != "" {
				var stErr error
				devStatus, stErr = NormalizeDeviceStatus(statusRaw)
				if stErr != nil {
					report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, stErr))
					return
				}
			}

			uStart, inferredH, uErr := ParseUText(uRaw)
			if uErr != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, uErr))
				return
			}
			explicitH, hErr := ParseUHeightText(uHeightRaw)
			if hErr != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, hErr))
				return
			}

			// Check if hostname already exists in project -> Upsert (preserve coordinates, chassis cards, and links!)
			var existingID, existingStatus, existingSN, existingTier, existingModel, existingTagsJSON, existingRackSlot string
			var existingHeight int
			qErr := tx.QueryRow(`SELECT id, u_height, rack_slot, status, serial_no, tier, model, tags_json FROM project_devices WHERE LOWER(hostname) = LOWER(?)`, hostname).
				Scan(&existingID, &existingHeight, &existingRackSlot, &existingStatus, &existingSN, &existingTier, &existingModel, &existingTagsJSON)
			if qErr != nil && qErr != sql.ErrNoRows {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 读取已有设备失败: %v", excelRowNo, hostname, qErr))
				return
			}
			if qErr == nil {
				if !tagsSupplied {
					tags, tagsErr = model.DecodeDeviceTagsJSON(existingTagsJSON)
					if tagsErr != nil {
						report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 读取已有标签失败: %v", excelRowNo, hostname, tagsErr))
						return
					}
				}
				previewRow.Tags = tags
				tagsJSON := []byte(existingTagsJSON)
				if tagsSupplied {
					tagsJSON, _ = json.Marshal(tags)
				}
				previewRow.Model = existingModel
				finalH := existingHeight
				if explicitH > 0 {
					finalH = explicitH
				} else if inferredH > 0 {
					finalH = inferredH
				}
				if finalH <= 0 {
					finalH = 1
				}
				finalSlot := model.NormalizeRackSlot(existingRackSlot)
				if strings.TrimSpace(rackSlotRaw) != "" {
					finalSlot = rackSlot
				}
				hasUConflict, conflictMsg, uValErr := EnsureCabinetAndValidateUTx(tx, existingID, region, room, cabinet, uStart, finalH, finalSlot)
				if uValErr != nil {
					report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] U位/机柜校验异常: %v", excelRowNo, hostname, uValErr))
					return
				}
				if hasUConflict {
					report.UConflictCount++
					report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 已拦截：%s", excelRowNo, hostname, conflictMsg))
					return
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
					hostname=?, role=?, tier=?, status=?, serial_no=?, region=?, room=?, cabinet=?, u_start=?, u_height=?, rack_slot=?,
					mgmt_ip=?, tags_json=?, remark=?, updated_at=?
				WHERE id=?
			`, hostname, role, finalTier, finalStatus, finalSN, region, room, cabinet, uStart, finalH, finalSlot, mgmtIP, string(tagsJSON), remark, now, existingID)
				if err != nil {
					report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 更新失败: %v", excelRowNo, hostname, err))
					return
				}
				if err := syncDeviceMgmtIPToIPAMTx(tx, existingID, hostname, mgmtIP, now); err != nil {
					report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 同步管理 IP 失败: %v", excelRowNo, hostname, err))
					return
				}
				warns, err := RecalculateDeviceLinksSpaceTx(tx, existingID)
				if err != nil {
					report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 重算连线位置失败: %v", excelRowNo, hostname, err))
					return
				}
				report.MediaWarnings = append(report.MediaWarnings, warns...)
				report.UpdatedCount++
				return
			}

			// New device -> look up model in global Device Center
			if modelName == "" {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：新增设备未填写 [设备型号]", excelRowNo, hostname))
				return
			}
			tpl, err := s.devCenter.FindTemplateByModel(modelName)
			if err != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 读取设备型号 [%s] 失败: %v", excelRowNo, hostname, modelName, err))
				return
			}
			if tpl == nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：设备型号 [%s] 未在全局设备中心找到，请先在设备中心创建该型号", excelRowNo, hostname, modelName))
				return
			}
			if err := scope.ValidateTemplateIDAllowed(tpl.ID, tpl.Model); err != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s]：%v", excelRowNo, hostname, err))
				return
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
			hasUConflict, conflictMsg, uValErr := EnsureCabinetAndValidateUTx(tx, devID, region, room, cabinet, uStart, finalH, rackSlot)
			if uValErr != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] U位/机柜校验异常: %v", excelRowNo, hostname, uValErr))
				return
			}
			if hasUConflict {
				report.UConflictCount++
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 已拦截：%s", excelRowNo, hostname, conflictMsg))
				return
			}

			chassisReady := tpl.FormFactor != "chassis"
			onCanvas := chassisReady
			if !chassisReady {
				report.ChassisPending++
			}

			expanded, err := ExpandPortGroups(tpl.PortGroups, "")
			if err != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 展开端口失败: %v", excelRowNo, hostname, err))
				return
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
			tagsJSON, _ := json.Marshal(tags)
			_, err = tx.Exec(`
			INSERT INTO project_devices (
				id, hostname, template_id, template_snapshot_json, vendor, category, form_factor, model,
				role, tier, status, serial_no, region, room, cabinet, u_start, u_height, rack_slot, power_w, weight_kg, mgmt_ip, chassis_ready, on_canvas,
				canvas_x, canvas_y, tags_json, remark, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, devID, hostname, tpl.ID, string(snapBytes), tpl.Vendor, tpl.Category, tpl.FormFactor, tpl.Model,
				role, tier, finalNewStatus, serialNo, region, room, cabinet, uStart, finalH, rackSlot, tpl.PowerW, tpl.WeightKg, mgmtIP, boolToInt(chassisReady), boolToInt(onCanvas),
				cx, cy, string(tagsJSON), remark, now, now)
			if err != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 入库失败: %v", excelRowNo, hostname, err))
				return
			}
			if err := syncDeviceMgmtIPToIPAMTx(tx, devID, hostname, mgmtIP, now); err != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 同步管理 IP 失败: %v", excelRowNo, hostname, err))
				return
			}
			if err := insertExpandedInterfacesTx(tx, devID, expanded); err != nil {
				report.RowErrors = append(report.RowErrors, fmt.Sprintf("第 %d 行 [%s] 端口入库失败: %v", excelRowNo, hostname, err))
				return
			}
			report.CreatedCount++
		}
		processRow()
		if len(report.RowErrors) > errorsBefore {
			if _, err := tx.Exec("ROLLBACK TO SAVEPOINT excel_import_row"); err != nil {
				return nil, err
			}
			report.CreatedCount, report.UpdatedCount = createdBefore, updatedBefore
			report.MediaWarnings = report.MediaWarnings[:warningsBefore]
			report.ChassisPending, report.AutoPlacedCount = pendingBefore, placedBefore
			autoLayoutIdx = layoutBefore
			previewRow.Action = "error"
			previewRow.Message = strings.Join(report.RowErrors[errorsBefore:], "；")
			previewRow.UConflict = report.UConflictCount > conflictsBefore
		} else if report.UpdatedCount > updatedBefore {
			previewRow.Action, previewRow.Message = "update", "将增量更新位置与属性"
		} else {
			previewRow.Action, previewRow.Message = "create", "将新建设备并自动入画布"
			if report.ChassisPending > pendingBefore {
				previewRow.Message = "框式设备：导入后需配置板卡"
			}
		}
		if _, err := tx.Exec("RELEASE SAVEPOINT excel_import_row"); err != nil {
			return nil, err
		}
		if preview != nil {
			preview.Rows = append(preview.Rows, previewRow)
			if previewRow.Action == "error" && !previewRow.UConflict {
				preview.ErrorCount++
			}
		}
	}

	if preview != nil {
		preview.SheetName = sheetName
		preview.CreateCount, preview.UpdateCount = report.CreatedCount, report.UpdatedCount
		preview.ChassisPending, preview.UConflictCount = report.ChassisPending, report.UConflictCount
		preview.RowErrors = append(preview.RowErrors, report.RowErrors...)
		preview.CanImport = (report.CreatedCount > 0 || report.UpdatedCount > 0) && preview.ErrorCount == 0 && report.UConflictCount == 0
		return report, nil
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	logger.Info("excel_import", "Imported Excel proj=%s created=%d updated=%d u_conflicts=%d errors=%d",
		projectID, report.CreatedCount, report.UpdatedCount, report.UConflictCount, len(report.RowErrors))
	return report, nil
}

// PreviewDevicesExcel executes the import pipeline in a transaction that is always rolled back.
// Keeping one pipeline prevents preflight and submission from disagreeing about row validation.
func (s *ExcelImportService) PreviewDevicesExcel(projectID string, fileBytes []byte) (*model.ExcelImportPreviewResponse, error) {
	preview := &model.ExcelImportPreviewResponse{
		Rows: []model.ExcelImportPreviewRow{}, RowErrors: []string{},
	}
	if _, err := s.importDevicesExcel(projectID, fileBytes, preview); err != nil {
		return nil, err
	}
	return preview, nil
}

const maxExcelFileBytes = 32 << 20

func validateExcelFileSize(fileBytes []byte) error {
	if len(fileBytes) > maxExcelFileBytes {
		return fmt.Errorf("Excel 文件过大，不能超过 32MB")
	}
	return nil
}
