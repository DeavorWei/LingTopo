package service

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// TopologyPlanService provides link-matrix template generation, preflight validation
// (enforcing that all referenced devices are already entered in the project), atomic
// link restoration, and room/hierarchy-aware canvas auto-layout.
type TopologyPlanService struct {
	projMgr   *database.ProjectDBManager
	devCenter *DeviceCenterService
	backupSvc *BackupService
}

func NewTopologyPlanService(projMgr *database.ProjectDBManager, devCenter *DeviceCenterService) *TopologyPlanService {
	return &TopologyPlanService{
		projMgr:   projMgr,
		devCenter: devCenter,
	}
}

// SetBackupService attaches BackupService for automatic snapshot before ReplaceExistingLinks restore.
func (s *TopologyPlanService) SetBackupService(b *BackupService) {
	s.backupSvc = b
}

type dbQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

type planDeviceRecord struct {
	ID           string
	Hostname     string
	Category     string
	FormFactor   string
	Model        string
	Role         string
	Tier         string
	Region       string
	Room         string
	Cabinet      string
	ChassisReady bool
	OnCanvas     bool
	CanvasX      float64
	CanvasY      float64
}

type planInterfaceRecord struct {
	ID                string
	DeviceID          string
	InterfaceSpecCode string
	PortName          string
	PortIndex         int
	Connector         string
	PortRate          string
	SupportedRates    []string
	PortRole          string
	OccupiedLinkID    string
}

type planExistingLinkRecord struct {
	ID             string
	SrcDeviceID    string
	SrcInterfaceID string
	DstDeviceID    string
	DstInterfaceID string
	PartCategory   string
	SrcOpticType   string
	DstOpticType   string
	FiberType      string
	Remark         string
}

// GenerateLinkPlanTemplate creates a two-sheet .xlsx template for restoring topology from a link table.
// Sheet 1 has an empty data area (with device dropdowns referencing Sheet 2) so re-uploading never fails on dummy rows.
func (s *TopologyPlanService) GenerateLinkPlanTemplate(projectID string) ([]byte, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	devs, ifsByDev, _, err := loadProjectPlanSnapshot(pdb)
	if err != nil {
		return nil, err
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	mainSheet := "物理连线规划表"
	refSheet := "本项目已录入设备与填写示例"
	f.SetSheetName("Sheet1", mainSheet)
	_, _ = f.NewSheet(refSheet)

	thinBorders := []excelize.Border{
		{Type: "left", Color: "#CBD5E1", Style: 1},
		{Type: "right", Color: "#CBD5E1", Style: 1},
		{Type: "top", Color: "#CBD5E1", Style: 1},
		{Type: "bottom", Color: "#CBD5E1", Style: 1},
	}
	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 10.5, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#1E40AF"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders,
	})
	tealHeaderStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 10.5, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#0F766E"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders,
	})
	secStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#0F172A", Size: 11, Family: "Microsoft YaHei"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E2E8F0"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border:    thinBorders,
	})
	cellStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "#1E293B", Size: 10, Family: "Microsoft YaHei"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border:    thinBorders,
	})
	centerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "#1E293B", Size: 10, Family: "Microsoft YaHei"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders,
	})

	headers := []string{
		"序号", "源设备名称", "源接口", "目的设备名称", "目的接口",
		"链路用途", "逻辑组/聚合号", "部件类别", "源模块型号", "目的模块型号",
		"光纤/线缆类型", "线缆长度(m)", "备注",
	}
	widths := []float64{8, 22, 16, 22, 16, 16, 16, 16, 22, 22, 24, 13, 24}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := col + "1"
		_ = f.SetCellValue(mainSheet, cell, h)
		_ = f.SetCellStyle(mainSheet, cell, cell, headerStyle)
		_ = f.SetColWidth(mainSheet, col, col, widths[i])
	}
	_ = f.SetPanes(mainSheet, &excelize.Panes{
		Freeze:      true,
		XSplit:      0,
		YSplit:      1,
		TopLeftCell: "A2",
		ActivePane:  "bottomLeft",
	})

	// Sheet 2: Examples (top) + Live Project Devices Reference (bottom)
	refWidths := []float64{24, 16, 28, 26, 14, 11, 11, 44}
	for i, w := range refWidths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(refSheet, col, col, w)
	}

	_ = f.MergeCell(refSheet, "A1", "H1")
	_ = f.SetCellValue(refSheet, "A1", "一、 填写示例（请在「物理连线规划表」中填写，源/目的设备必须已在当前项目中录入）")
	_ = f.SetCellStyle(refSheet, "A1", "H1", secStyle)

	exHeaders := []string{"源设备名称", "源接口", "目的设备名称", "目的接口", "链路用途", "逻辑组/聚合号", "光纤/线缆类型", "线缆长度(m)（可留空）"}
	for i, h := range exHeaders {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s2", col)
		_ = f.SetCellValue(refSheet, cell, h)
		_ = f.SetCellStyle(refSheet, cell, cell, tealHeaderStyle)
	}
	examples := [][]any{
		{"DC-Core-SW01", "100GE1/0/1", "DC-Core-SW02", "100GE1/0/1", "peer-link", "M-LAG-PeerLink", "MPO-MPO OM4多模光纤(8/12芯)", 5},
		{"DC-Core-SW01", "10GE1/0/1", "Access-SW01", "10GE1/0/1", "normal", "Eth-Trunk1", "LC-LC OS2单模双芯光纤", ""},
		{"Access-SW01", "10GE1/0/2", "App-Server-01", "port1", "normal", "Bond0", "SFP+高速电缆(DAC)", 3},
	}
	for idx, row := range examples {
		r := 3 + idx
		for cIdx, val := range row {
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", col, r)
			_ = f.SetCellValue(refSheet, cell, val)
			_ = f.SetCellStyle(refSheet, cell, cell, cellStyle)
		}
	}

	_ = f.MergeCell(refSheet, "A7", "H7")
	_ = f.SetCellValue(refSheet, "A7", fmt.Sprintf("二、 本项目已录入设备清单与可用接口参考（共 %d 台设备）", len(devs)))
	_ = f.SetCellStyle(refSheet, "A7", "H7", secStyle)

	devHeaders := []string{"设备名称 (可用于下拉)", "设备角色", "设备型号", "区域 / 机房 / 机柜", "板卡状态", "总端口数", "空闲端口数", "可用接口范围参考"}
	for i, h := range devHeaders {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s8", col)
		_ = f.SetCellValue(refSheet, cell, h)
		_ = f.SetCellStyle(refSheet, cell, cell, headerStyle)
	}

	sort.Slice(devs, func(i, j int) bool {
		if devs[i].Room != devs[j].Room {
			return devs[i].Room < devs[j].Room
		}
		return devs[i].Hostname < devs[j].Hostname
	})

	const devStartRow = 9
	for idx, d := range devs {
		r := devStartRow + idx
		ifList := ifsByDev[d.ID]
		freeCount := 0
		for _, it := range ifList {
			if it.OccupiedLinkID == "" {
				freeCount++
			}
		}
		loc := strings.Trim(strings.Join([]string{d.Region, d.Room, d.Cabinet}, " / "), " /")
		if loc == "" {
			loc = "-"
		}
		readyLabel := "已就绪"
		if d.FormFactor == "chassis" && !d.ChassisReady {
			readyLabel = "待配板卡"
		}
		vals := []any{
			d.Hostname, emptyFallback(d.Role, "-"), d.Model, loc, readyLabel,
			len(ifList), freeCount, summarizeDevicePorts(ifList),
		}
		for cIdx, v := range vals {
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", col, r)
			_ = f.SetCellValue(refSheet, cell, v)
			if cIdx == 4 || cIdx == 5 || cIdx == 6 {
				_ = f.SetCellStyle(refSheet, cell, cell, centerStyle)
			} else {
				_ = f.SetCellStyle(refSheet, cell, cell, cellStyle)
			}
		}
	}

	if len(devs) > 0 {
		devEndRow := devStartRow + len(devs) - 1
		refRange := fmt.Sprintf("'%s'!$A$%d:$A$%d", refSheet, devStartRow, devEndRow)
		for _, sq := range []string{"B2:B1000", "D2:D1000"} {
			dv := excelize.NewDataValidation(true)
			dv.Sqref = sq
			dv.SetSqrefDropList(refRange)
			_ = f.AddDataValidation(mainSheet, dv)
		}
	}

	dvUsage := excelize.NewDataValidation(true)
	dvUsage.Sqref = "F2:F1000"
	_ = dvUsage.SetDropList([]string{"normal", "peer-link", "dad", "stack-link", "mgmt", "console"})
	_ = f.AddDataValidation(mainSheet, dvUsage)

	dvCat := excelize.NewDataValidation(true)
	dvCat.Sqref = "H2:H1000"
	_ = dvCat.SetDropList([]string{"光模块+光纤", "光电模块+网线", "DAC高速铜缆", "AOC有源光缆", "专用堆叠电缆", "内置电口+网线", "Console线缆"})
	_ = f.AddDataValidation(mainSheet, dvCat)
	autoFitWorkbook(f)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// PreviewTopologyFromExcel parses an uploaded link-matrix Excel and runs comprehensive preflight validation
// without modifying the project database.
func (s *TopologyPlanService) PreviewTopologyFromExcel(
	projectID string,
	fileBytes []byte,
	opts model.TopologyRestoreOptions,
) (*model.TopologyPlanPreviewResponse, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	specMap, err := s.devCenter.GetInterfaceTypeMap()
	if err != nil {
		return nil, err
	}
	opticMap, fiberMap, dictErr := s.devCenter.GetMediaDicts()
	if dictErr != nil {
		return nil, fmt.Errorf("读取光模块/光纤字典失败，已中止拓扑预检: %w", dictErr)
	}
	portAliases, aliasErr := s.devCenter.ListPortAliases()
	if aliasErr != nil {
		return nil, fmt.Errorf("读取端口别名规则失败，已中止拓扑预检: %w", aliasErr)
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	return buildAndValidateTopologyPlan(tx, fileBytes, opts, specMap, opticMap, fiberMap, portAliases)
}

// RestoreTopologyFromExcel atomically validates the link table against project devices/interfaces,
// writes links, adjusts multi-rate interfaces when needed, places involved devices on the canvas,
// and computes room/hierarchy-aware coordinates. Any validation error rolls back cleanly.
func (s *TopologyPlanService) RestoreTopologyFromExcel(
	projectID string,
	fileBytes []byte,
	opts model.TopologyRestoreOptions,
) (*model.TopologyRestoreResult, error) {
	if strings.TrimSpace(opts.LayoutMode) == "" {
		opts.LayoutMode = "smart_hierarchy"
	}

	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	specMap, err := s.devCenter.GetInterfaceTypeMap()
	if err != nil {
		return nil, err
	}
	opticMap, fiberMap, dictErr := s.devCenter.GetMediaDicts()
	if dictErr != nil {
		return nil, fmt.Errorf("读取光模块/光纤字典失败，已中止拓扑还原: %w", dictErr)
	}
	portAliases, aliasErr := s.devCenter.ListPortAliases()
	if aliasErr != nil {
		return nil, fmt.Errorf("读取端口别名规则失败，已中止拓扑还原: %w", aliasErr)
	}

	var maintenanceWarnings []string
	if opts.ReplaceExistingLinks {
		preflight, err := buildAndValidateTopologyPlan(pdb, fileBytes, opts, specMap, opticMap, fiberMap, portAliases)
		if err != nil {
			return nil, err
		}
		if !preflight.CanRestore {
			return &model.TopologyRestoreResult{Preview: *preflight, SummaryMessage: preflight.SummaryMessage}, fmt.Errorf("%s", preflight.SummaryMessage)
		}
		if s.backupSvc == nil {
			return nil, fmt.Errorf("替换拓扑前未配置保护备份服务，已中止还原")
		}
		backup, backupErr := s.backupSvc.CreateBackup(projectID, "before_topology_replace")
		var pruneWarning *BackupPruneWarning
		if backupErr != nil && !(backup != nil && errors.As(backupErr, &pruneWarning)) {
			return nil, fmt.Errorf("替换拓扑前创建保护备份失败，已中止还原: %w", backupErr)
		}
		if backup == nil || strings.TrimSpace(backup.ID) == "" || backup.SizeBytes <= 0 {
			return nil, fmt.Errorf("替换拓扑前未取得可用保护备份，已中止还原")
		}
		if backupErr != nil {
			maintenanceWarnings = append(maintenanceWarnings, backupErr.Error())
			logger.Warn("topo_plan", "Pre-replace backup retention warning proj=%s: %v", projectID, backupErr)
		}
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	plan, err := buildAndValidateTopologyPlan(tx, fileBytes, opts, specMap, opticMap, fiberMap, portAliases)
	if err != nil {
		return nil, err
	}
	if !plan.CanRestore {
		res := &model.TopologyRestoreResult{
			Preview:        *plan,
			SummaryMessage: plan.SummaryMessage,
		}
		return res, fmt.Errorf("%s", plan.SummaryMessage)
	}

	now := time.Now().Format("2006-01-02 15:04:05")

	if opts.ReplaceExistingLinks {
		if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = NULL WHERE occupied_link_id IS NOT NULL`); err != nil {
			return nil, err
		}
		// Retain matching physical pairs so repeated replacements preserve link IDs,
		// creation timestamps and explanation text. Remove only omitted pairs.
		keepIDs := make([]any, 0, len(plan.Items))
		placeholders := make([]string, 0, len(plan.Items))
		for _, item := range plan.Items {
			if item.ExistingLinkID != "" {
				keepIDs = append(keepIDs, item.ExistingLinkID)
				placeholders = append(placeholders, "?")
			}
		}
		deleteSQL := `DELETE FROM project_links`
		if len(keepIDs) > 0 {
			deleteSQL += ` WHERE id NOT IN (` + strings.Join(placeholders, ",") + `)`
		}
		if _, err := tx.Exec(deleteSQL, keepIDs...); err != nil {
			return nil, err
		}
	}

	// Adjust multi-rate interfaces when negotiated
	rateAdjusted := make(map[string]bool)
	for _, it := range plan.Items {
		if it.TargetSrcRate != "" {
			if _, err := tx.Exec(`UPDATE device_interfaces SET port_rate = ? WHERE id = ?`, it.TargetSrcRate, it.SrcInterfaceID); err != nil {
				return nil, err
			}
			rateAdjusted[it.SrcInterfaceID] = true
		}
		if it.TargetDstRate != "" {
			if _, err := tx.Exec(`UPDATE device_interfaces SET port_rate = ? WHERE id = ?`, it.TargetDstRate, it.DstInterfaceID); err != nil {
				return nil, err
			}
			rateAdjusted[it.DstInterfaceID] = true
		}
	}

	createdLinks := 0
	updatedLinks := 0
	involvedDevSet := make(map[string]bool)

	for _, it := range plan.Items {
		involvedDevSet[it.SrcDeviceID] = true
		involvedDevSet[it.DstDeviceID] = true

		if it.Action == "update" && it.ExistingLinkID != "" {
			_, err := tx.Exec(`
				UPDATE project_links SET
					src_device_id=?, src_interface_id=?, dst_device_id=?, dst_interface_id=?,
					part_category=?, src_optic_type=?, dst_optic_type=?, fiber_type=?, cable_length=?,
					link_group=?, link_usage=?, space_type=?, is_cross_room=?, is_cross_cabinet=?,
					remark=?, updated_at=?
				WHERE id=?
			`, it.SrcDeviceID, it.SrcInterfaceID, it.DstDeviceID, it.DstInterfaceID,
				it.PartCategory, it.SrcOpticType, it.DstOpticType, it.FiberType, it.CableLength,
				it.LinkGroup, it.LinkUsage, it.SpaceType, it.IsCrossRoom, it.IsCrossCabinet,
				it.Remark, now, it.ExistingLinkID)
			if err != nil {
				return nil, fmt.Errorf("更新第 %d 行连线失败: %w", it.RowNo, err)
			}
			if err := reconcileTopologyConfirmationTx(tx, it, it.ExistingLinkID, opticMap, fiberMap); err != nil {
				return nil, fmt.Errorf("复核第 %d 行连线确认证据失败: %w", it.RowNo, err)
			}
			if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = ? WHERE id IN (?, ?)`,
				it.ExistingLinkID, it.SrcInterfaceID, it.DstInterfaceID); err != nil {
				return nil, err
			}
			updatedLinks++
			continue
		}

		linkID := "lnk_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		_, err := tx.Exec(`
			INSERT INTO project_links (
				id, src_device_id, src_interface_id, dst_device_id, dst_interface_id,
				part_category, src_optic_type, dst_optic_type, fiber_type, cable_length,
				link_group, link_usage, space_type, is_cross_room, is_cross_cabinet,
				remark, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, linkID, it.SrcDeviceID, it.SrcInterfaceID, it.DstDeviceID, it.DstInterfaceID,
			it.PartCategory, it.SrcOpticType, it.DstOpticType, it.FiberType, it.CableLength,
			it.LinkGroup, it.LinkUsage, it.SpaceType, it.IsCrossRoom, it.IsCrossCabinet,
			it.Remark, now, now)
		if err != nil {
			return nil, fmt.Errorf("写入第 %d 行连线失败: %w", it.RowNo, err)
		}
		if err := reconcileTopologyConfirmationTx(tx, it, linkID, opticMap, fiberMap); err != nil {
			return nil, fmt.Errorf("复核第 %d 行连线确认证据失败: %w", it.RowNo, err)
		}
		if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = ? WHERE id IN (?, ?)`,
			linkID, it.SrcInterfaceID, it.DstInterfaceID); err != nil {
			return nil, err
		}
		createdLinks++
	}

	// Compute layout inside the same transaction so all queries see uncommitted links & devices cleanly
	placedCount, layoutCount, err := applyRestoredCanvasLayoutTx(tx, involvedDevSet, opts.LayoutMode, now)
	if err != nil {
		return nil, fmt.Errorf("生成拓扑画布排版失败: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("拓扑还原成功：新增连线 %d 条，更新 %d 条，%d 台新设备入图（共排布 %d 台设备）",
		createdLinks, updatedLinks, placedCount, layoutCount)
	logger.Info("topology_plan", "Restored topology proj=%s created=%d updated=%d placed=%d layout=%d mode=%s replace=%v",
		projectID, createdLinks, updatedLinks, placedCount, layoutCount, opts.LayoutMode, opts.ReplaceExistingLinks)

	return &model.TopologyRestoreResult{
		Preview:             *plan,
		CreatedLinks:        createdLinks,
		UpdatedLinks:        updatedLinks,
		PlacedDevices:       placedCount,
		LayoutDevices:       layoutCount,
		RateAdjustedPorts:   len(rateAdjusted),
		SummaryMessage:      summary,
		MaintenanceWarnings: maintenanceWarnings,
	}, nil
}

// loadTopologyLinkMediaContext reads the final live endpoint values. Restore calls
// this after negotiated rates are written, within its existing transaction.
func loadTopologyLinkMediaContext(q dbQuerier, link model.ProjectLink) (LinkMediaContext, error) {
	type endpoint struct {
		hostname, spec, port, connector, rate, role string
		rates                                       []string
	}
	load := func(deviceID, interfaceID string) (endpoint, error) {
		var e endpoint
		var ratesJSON string
		err := q.QueryRow(`SELECT d.hostname, i.interface_spec_code, i.port_name, i.connector,
			i.port_rate, i.port_role, i.supported_rates_json
			FROM device_interfaces i JOIN project_devices d ON d.id=i.device_id
			WHERE i.id=? AND d.id=?`, interfaceID, deviceID).Scan(
			&e.hostname, &e.spec, &e.port, &e.connector, &e.rate, &e.role, &ratesJSON)
		if err != nil {
			return e, fmt.Errorf("读取连线端口 [%s] 能力失败: %w", interfaceID, err)
		}
		e.rates, err = model.DecodeSupportedRatesJSON(ratesJSON)
		if err != nil {
			return e, fmt.Errorf("端口 [%s] supported_rates_json 损坏: %w", interfaceID, err)
		}
		if err := model.ValidateStoredPortRates(e.rate, e.rates); err != nil {
			return e, fmt.Errorf("端口 [%s] 速率能力无效: %w", interfaceID, err)
		}
		return e, nil
	}
	src, err := load(link.SrcDeviceID, link.SrcInterfaceID)
	if err != nil {
		return LinkMediaContext{}, err
	}
	dst, err := load(link.DstDeviceID, link.DstInterfaceID)
	if err != nil {
		return LinkMediaContext{}, err
	}
	return LinkMediaContext{
		SrcInterfaceSpecCode: src.spec, DstInterfaceSpecCode: dst.spec,
		SrcHostname: src.hostname, SrcPortName: src.port, SrcConnector: src.connector,
		SrcPortRate: src.rate, SrcSupportedRates: src.rates, SrcPortRole: src.role,
		DstHostname: dst.hostname, DstPortName: dst.port, DstConnector: dst.connector,
		DstPortRate: dst.rate, DstSupportedRates: dst.rates, DstPortRole: dst.role,
		PartCategory: link.PartCategory, SrcOpticType: link.SrcOpticType,
		DstOpticType: link.DstOpticType, FiberType: link.FiberType, SpaceType: link.SpaceType,
	}, nil
}

// A valid restore can retain exact evidence or clear evidence after a clean
// validation. It never creates a new confirmation on behalf of an import.
func reconcileTopologyConfirmationTx(tx *sql.Tx, item model.LinkPlanPreviewItem, linkID string, opticMap map[string]model.OpticModuleDict, fiberMap map[string]model.FiberTypeDict) error {
	link := model.ProjectLink{
		ID: linkID, SrcDeviceID: item.SrcDeviceID, SrcInterfaceID: item.SrcInterfaceID,
		DstDeviceID: item.DstDeviceID, DstInterfaceID: item.DstInterfaceID,
		PartCategory: item.PartCategory, SrcOpticType: item.SrcOpticType,
		DstOpticType: item.DstOpticType, FiberType: item.FiberType, SpaceType: item.SpaceType,
	}
	ctx, err := loadTopologyLinkMediaContext(tx, link)
	if err != nil {
		return err
	}
	result := ValidateLinkMedia(ctx, opticMap, fiberMap)
	if len(result.Errors) == 0 {
		return StoreLinkMediaConfirmationTx(tx, linkID, nil)
	}
	evidence, err := LoadLinkMediaConfirmation(tx, linkID)
	if err != nil {
		return err
	}
	matches, err := MatchesLinkMediaConfirmation(evidence, link, ctx, result, opticMap, fiberMap)
	if err != nil {
		return err
	}
	if !matches {
		return fmt.Errorf("最终连线配置未获人工确认: %s", strings.Join(result.Errors, "；"))
	}
	return StoreLinkMediaConfirmationTx(tx, linkID, evidence)
}

func buildAndValidateTopologyPlan(
	q dbQuerier,
	fileBytes []byte,
	opts model.TopologyRestoreOptions,
	specMap map[string]model.InterfaceTypeDict,
	opticMap map[string]model.OpticModuleDict,
	fiberMap map[string]model.FiberTypeDict,
	portAliases []model.PortAliasDict,
) (*model.TopologyPlanPreviewResponse, error) {
	if err := validateExcelFileSize(fileBytes); err != nil {
		return nil, err
	}
	f, err := excelize.OpenReader(bytes.NewReader(fileBytes))
	if err != nil {
		return nil, fmt.Errorf("解析 Excel 文件失败: %w", err)
	}
	defer func() { _ = f.Close() }()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("Excel 文件不包含任何工作表")
	}

	sheetName, rows, headerRowIdx, colMap, isDeviceSheetMistake := locateLinkTableSheet(f, sheets)
	resp := &model.TopologyPlanPreviewResponse{
		SheetName:      sheetName,
		MissingDevices: []model.MissingDeviceIssue{},
		UnreadyChassis: []model.UnreadyChassisIssue{},
		RowIssues:      []model.LinkPlanRowIssue{},
		Warnings:       []string{},
		Items:          []model.LinkPlanPreviewItem{},
	}

	if headerRowIdx < 0 {
		if isDeviceSheetMistake {
			resp.SummaryMessage = "检测到您上传的是【设备清单表】而非【物理连线表】。请先通过顶部「Excel 导入」导入设备清单，再在此处上传包含「源设备名称、源接口、目的设备名称、目的接口」的连线表还原拓扑。"
		} else {
			resp.SummaryMessage = "未在 Excel 中识别到包含「源设备名称、源接口、目的设备名称、目的接口」的表头行，请下载标准连线表模板或导出 LLD Sheet 3 后再上传。"
		}
		return resp, nil
	}

	devs, ifsByDev, existingLinks, err := loadProjectPlanSnapshot(q)
	if err != nil {
		return nil, err
	}
	aliasRules := preparePortAliasRules(portAliases)
	portIndexes := make(map[string]*planPortIndex, len(ifsByDev))
	for deviceID, ports := range ifsByDev {
		portIndexes[deviceID] = newPlanPortIndex(ports, aliasRules)
	}
	scope, err := LoadProjectCatalogScope(q, nil)
	if err != nil {
		return nil, err
	}

	devByHostLower := make(map[string]*planDeviceRecord, len(devs))
	for i := range devs {
		devByHostLower[strings.ToLower(strings.TrimSpace(devs[i].Hostname))] = &devs[i]
	}

	ifByID := make(map[string]*planInterfaceRecord)
	for _, list := range ifsByDev {
		for _, it := range list {
			ifByID[it.ID] = it
		}
	}

	existingByPair := make(map[string]*planExistingLinkRecord)
	occupiedByLink := make(map[string]*planExistingLinkRecord)
	for i := range existingLinks {
		l := &existingLinks[i]
		existingByPair[canonicalPairKey(l.SrcInterfaceID, l.DstInterfaceID)] = l
		occupiedByLink[l.SrcInterfaceID] = l
		occupiedByLink[l.DstInterfaceID] = l
	}

	// Track aggregated issues
	missingMap := make(map[string]*model.MissingDeviceIssue)
	var missingOrder []string
	missingPortsMap := make(map[string]map[string]bool)

	unreadyMap := make(map[string]*model.UnreadyChassisIssue)
	var unreadyOrder []string

	recordMissing := func(rawHost, rawPort string, rowNo int) {
		key := strings.ToLower(strings.TrimSpace(rawHost))
		item, ok := missingMap[key]
		if !ok {
			item = &model.MissingDeviceIssue{
				Hostname:    strings.TrimSpace(rawHost),
				RowNumbers:  []int{},
				SamplePorts: []string{},
			}
			missingMap[key] = item
			missingOrder = append(missingOrder, key)
			missingPortsMap[key] = make(map[string]bool)
		}
		item.OccurrenceCount++
		appendUniqueInt(&item.RowNumbers, rowNo)
		cleanPort := strings.TrimSpace(rawPort)
		if cleanPort != "" && !missingPortsMap[key][cleanPort] && len(item.SamplePorts) < 8 {
			missingPortsMap[key][cleanPort] = true
			item.SamplePorts = append(item.SamplePorts, cleanPort)
		}
	}

	recordUnready := func(dev *planDeviceRecord, rowNo int) {
		key := dev.ID
		item, ok := unreadyMap[key]
		if !ok {
			item = &model.UnreadyChassisIssue{
				DeviceID:   dev.ID,
				Hostname:   dev.Hostname,
				Model:      dev.Model,
				RowNumbers: []int{},
			}
			unreadyMap[key] = item
			unreadyOrder = append(unreadyOrder, key)
		}
		appendUniqueInt(&item.RowNumbers, rowNo)
	}

	getCell := func(row []string, aliases ...string) string {
		for _, a := range aliases {
			if idx, ok := colMap[normalizeHeaderKey(a)]; ok && idx < len(row) {
				if val := strings.TrimSpace(row[idx]); val != "" {
					return val
				}
			}
		}
		return ""
	}

	seenPortRow := make(map[string]int) // interfaceID -> first Excel rowNo
	involvedDevIDs := make(map[string]bool)
	newCanvasDevIDs := make(map[string]bool)
	warnSet := make(map[string]bool)
	addWarn := func(msg string) {
		if msg != "" && !warnSet[msg] {
			warnSet[msg] = true
			resp.Warnings = append(resp.Warnings, msg)
		}
	}

	for rIdx := headerRowIdx + 1; rIdx < len(rows); rIdx++ {
		excelRowNo := rIdx + 1
		row := rows[rIdx]

		srcHostRaw := getCell(row, "源设备名称", "源设备", "本端设备名称", "本端设备", "源端设备", "A端设备名称", "A端设备")
		srcPortRaw := getCell(row, "源接口", "源端口", "源端接口", "源端端口", "本端接口", "本端端口", "A端接口", "A端端口")
		dstHostRaw := getCell(row, "目的设备名称", "目的设备", "对端设备名称", "对端设备", "目端设备", "B端设备名称", "B端设备")
		dstPortRaw := getCell(row, "目的接口", "目的端口", "对端接口", "对端端口", "目端接口", "目端端口", "B端接口", "B端端口")

		usageRaw := getCell(row, "链路用途", "用途")
		groupRaw := getCell(row, "逻辑组/聚合号", "逻辑组", "聚合号", "Eth-Trunk")
		partCatRaw := getCell(row, "部件类别", "部件方案")
		srcOpticRaw := getCell(row, "源模块型号", "源模块", "本端模块型号")
		dstOpticRaw := getCell(row, "目的模块型号", "目模块型号", "目的模块", "目模块", "对端模块型号")
		fiberRaw := getCell(row, "光纤/线缆类型", "线缆类型", "光纤类型")
		lengthRaw := getCell(row, "线缆长度(m)", "线缆长度", "长度(m)", "长度")
		remarkRaw := cleanExportedRemark(getCell(row, "备注", "说明"))

		if srcHostRaw == "" && srcPortRaw == "" && dstHostRaw == "" && dstPortRaw == "" {
			continue
		}
		resp.TotalRowsParsed++

		if srcHostRaw == "" || srcPortRaw == "" || dstHostRaw == "" || dstPortRaw == "" {
			resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
				RowNo:        excelRowNo,
				IssueType:    "invalid_row",
				EndpointDesc: fmt.Sprintf("%s:%s ↔ %s:%s", emptyFallback(srcHostRaw, "?"), emptyFallback(srcPortRaw, "?"), emptyFallback(dstHostRaw, "?"), emptyFallback(dstPortRaw, "?")),
				Message:      "源设备名称、源接口、目的设备名称、目的接口均为必填项，请补充完整",
			})
			continue
		}

		srcDev := devByHostLower[strings.ToLower(srcHostRaw)]
		dstDev := devByHostLower[strings.ToLower(dstHostRaw)]
		if srcDev == nil {
			recordMissing(srcHostRaw, srcPortRaw, excelRowNo)
		}
		if dstDev == nil {
			recordMissing(dstHostRaw, dstPortRaw, excelRowNo)
		}
		if srcDev == nil || dstDev == nil {
			continue
		}

		srcUnready := srcDev.FormFactor == "chassis" && !srcDev.ChassisReady
		dstUnready := dstDev.FormFactor == "chassis" && !dstDev.ChassisReady
		if srcUnready {
			recordUnready(srcDev, excelRowNo)
		}
		if dstUnready {
			recordUnready(dstDev, excelRowNo)
		}
		if srcUnready || dstUnready {
			continue
		}

		srcIf, srcPortErr := portIndexes[srcDev.ID].match(srcDev, srcPortRaw, aliasRules)
		if srcPortErr != nil {
			resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
				RowNo:        excelRowNo,
				IssueType:    "port_not_found",
				EndpointDesc: fmt.Sprintf("%s : %s", srcDev.Hostname, srcPortRaw),
				Message:      srcPortErr.Error(),
			})
		}
		dstIf, dstPortErr := portIndexes[dstDev.ID].match(dstDev, dstPortRaw, aliasRules)
		if dstPortErr != nil {
			resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
				RowNo:        excelRowNo,
				IssueType:    "port_not_found",
				EndpointDesc: fmt.Sprintf("%s : %s", dstDev.Hostname, dstPortRaw),
				Message:      dstPortErr.Error(),
			})
		}
		if srcPortErr != nil || dstPortErr != nil {
			continue
		}

		if srcIf.ID == dstIf.ID {
			resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
				RowNo:        excelRowNo,
				IssueType:    "invalid_row",
				EndpointDesc: fmt.Sprintf("%s : %s", srcDev.Hostname, srcIf.PortName),
				Message:      "源端口与目的端口不能为同一设备的同一个物理接口",
			})
			continue
		}

		// Duplicate port check inside the uploaded Excel sheet
		dupInSheet := false
		if prevRow, ok := seenPortRow[srcIf.ID]; ok {
			resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
				RowNo:        excelRowNo,
				IssueType:    "duplicate_port_in_sheet",
				EndpointDesc: fmt.Sprintf("%s : %s", srcDev.Hostname, srcIf.PortName),
				Message:      fmt.Sprintf("源接口 [%s : %s] 与第 %d 行重复占用，同一物理端口不能连接多条连线", srcDev.Hostname, srcIf.PortName, prevRow),
			})
			dupInSheet = true
		}
		if prevRow, ok := seenPortRow[dstIf.ID]; ok {
			resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
				RowNo:        excelRowNo,
				IssueType:    "duplicate_port_in_sheet",
				EndpointDesc: fmt.Sprintf("%s : %s", dstDev.Hostname, dstIf.PortName),
				Message:      fmt.Sprintf("目的接口 [%s : %s] 与第 %d 行重复占用，同一物理端口不能连接多条连线", dstDev.Hostname, dstIf.PortName, prevRow),
			})
			dupInSheet = true
		}
		if dupInSheet {
			continue
		}
		seenPortRow[srcIf.ID] = excelRowNo
		seenPortRow[dstIf.ID] = excelRowNo

		// Check existing project links occupation unless ReplaceExistingLinks is true
		action := "create"
		existingLinkID := ""
		pairKey := canonicalPairKey(srcIf.ID, dstIf.ID)
		existingPair := existingByPair[pairKey]
		if existingPair != nil {
			action = "update"
			existingLinkID = existingPair.ID
		} else {
			if !opts.ReplaceExistingLinks {
				occErr := false
				if ex, busy := occupiedByLink[srcIf.ID]; busy {
					peerDesc := formatExistingLinkPeer(ex, srcIf.ID, devs, ifByID)
					resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
						RowNo:        excelRowNo,
						IssueType:    "port_occupied_in_project",
						EndpointDesc: fmt.Sprintf("%s : %s", srcDev.Hostname, srcIf.PortName),
						Message:      fmt.Sprintf("源接口 [%s : %s] 已被项目既有连线占用 (%s)；如需覆盖请勾选「清空现有连线后重建」", srcDev.Hostname, srcIf.PortName, peerDesc),
					})
					occErr = true
				}
				if ex, busy := occupiedByLink[dstIf.ID]; busy {
					peerDesc := formatExistingLinkPeer(ex, dstIf.ID, devs, ifByID)
					resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
						RowNo:        excelRowNo,
						IssueType:    "port_occupied_in_project",
						EndpointDesc: fmt.Sprintf("%s : %s", dstDev.Hostname, dstIf.PortName),
						Message:      fmt.Sprintf("目的接口 [%s : %s] 已被项目既有连线占用 (%s)；如需覆盖请勾选「清空现有连线后重建」", dstDev.Hostname, dstIf.PortName, peerDesc),
					})
					occErr = true
				}
				if occErr {
					continue
				}
			}
		}

		cableLen, lenErr := parseOptionalCableLength(lengthRaw)
		if lenErr != nil {
			resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
				RowNo:        excelRowNo,
				IssueType:    "invalid_row",
				EndpointDesc: fmt.Sprintf("%s:%s ↔ %s:%s", srcDev.Hostname, srcIf.PortName, dstDev.Hostname, dstIf.PortName),
				Message:      lenErr.Error(),
			})
			continue
		}

		// Rate negotiation across multi-rate ports (e.g., 40G/100G QSFP28 or 1G/10G SFP+)
		effSrcRate, effDstRate, targetSrcRate, targetDstRate, rateWarn, rateErr := NegotiatePortRates(
			srcDev.Hostname, srcIf.PortName, srcIf.PortRate, srcIf.SupportedRates,
			dstDev.Hostname, dstIf.PortName, dstIf.PortRate, dstIf.SupportedRates,
		)
		if rateErr != "" {
			resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
				RowNo:        excelRowNo,
				IssueType:    "invalid_row",
				EndpointDesc: fmt.Sprintf("%s:%s ↔ %s:%s", srcDev.Hostname, srcIf.PortName, dstDev.Hostname, dstIf.PortName),
				Message:      rateErr,
			})
			continue
		}
		if rateWarn != "" {
			addWarn(rateWarn)
		}

		spaceType, isCrossRoom, isCrossCab := ComputeSpaceClassification(
			srcDev.Region, srcDev.Room, srcDev.Cabinet,
			dstDev.Region, dstDev.Room, dstDev.Cabinet,
		)
		linkUsage := inferLinkUsage(usageRaw, groupRaw, srcIf, dstIf)
		partCat, srcOptic, dstOptic, fiberType := resolveLinkParts(
			partCatRaw, srcOpticRaw, dstOpticRaw, fiberRaw,
			linkUsage, spaceType, srcIf, dstIf, effSrcRate, specMap, opticMap, fiberMap,
		)

		mediaCtx := LinkMediaContext{
			SrcInterfaceSpecCode: srcIf.InterfaceSpecCode,
			DstInterfaceSpecCode: dstIf.InterfaceSpecCode,
			SrcHostname:          srcDev.Hostname,
			SrcPortName:          srcIf.PortName,
			SrcConnector:         srcIf.Connector,
			SrcPortRate:          effSrcRate,
			SrcSupportedRates:    srcIf.SupportedRates,
			SrcPortRole:          srcIf.PortRole,
			DstHostname:          dstDev.Hostname,
			DstPortName:          dstIf.PortName,
			DstConnector:         dstIf.Connector,
			DstPortRate:          effDstRate,
			DstSupportedRates:    dstIf.SupportedRates,
			DstPortRole:          dstIf.PortRole,
			PartCategory:         partCat,
			SrcOpticType:         srcOptic,
			DstOpticType:         dstOptic,
			FiberType:            fiberType,
			SpaceType:            spaceType,
		}
		valRes := ValidateLinkMedia(mediaCtx, opticMap, fiberMap)
		// Topology imports cannot mint authorization. Only complete structured
		// evidence matching the final endpoints, capabilities and issue set can pass.
		confirmed := false
		sameMedia := false
		if existingPair != nil {
			remarkRaw = preserveTopologyRemark(remarkRaw, existingPair.Remark)
			evidence, err := LoadLinkMediaConfirmation(q, existingPair.ID)
			if err != nil {
				return nil, fmt.Errorf("读取第 %d 行连线确认证据失败: %w", excelRowNo, err)
			}
			confirmed, err = MatchesLinkMediaConfirmation(evidence, model.ProjectLink{
				SrcDeviceID: srcDev.ID, SrcInterfaceID: srcIf.ID,
				DstDeviceID: dstDev.ID, DstInterfaceID: dstIf.ID,
			}, mediaCtx, valRes, opticMap, fiberMap)
			if err != nil {
				return nil, err
			}
			oldSrcOptic, oldDstOptic := existingPair.SrcOpticType, existingPair.DstOpticType
			if existingPair.SrcInterfaceID != srcIf.ID {
				oldSrcOptic, oldDstOptic = oldDstOptic, oldSrcOptic
			}
			sameMedia = existingPair.PartCategory == partCat && oldSrcOptic == srcOptic && oldDstOptic == dstOptic && existingPair.FiberType == fiberType
			if !confirmed && (!sameMedia || len(valRes.Errors) > 0) {
				remarkRaw = strings.ReplaceAll(remarkRaw, "[人工确认]", "[原人工确认]")
			}
		} else {
			remarkRaw = preserveTopologyRemark(remarkRaw, "")
		}
		mediaBlocked := false
		if existingPair == nil || !sameMedia {
			if scopeErr := scope.ValidateLinkMediaAllowed(partCat, srcOptic, dstOptic, fiberType, opticMap, fiberMap); scopeErr != nil {
				resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
					RowNo: excelRowNo, IssueType: "project_scope_violation",
					EndpointDesc: fmt.Sprintf("%s:%s ↔ %s:%s", srcDev.Hostname, srcIf.PortName, dstDev.Hostname, dstIf.PortName),
					Message:      scopeErr.Error(),
				})
				mediaBlocked = true
			}
		}
		for _, eMsg := range valRes.Errors {
			if confirmed {
				addWarn(fmt.Sprintf("第 %d 行 [已人工确认]: %s", excelRowNo, eMsg))
				continue
			}
			resp.RowIssues = append(resp.RowIssues, model.LinkPlanRowIssue{
				RowNo: excelRowNo, IssueType: "media_incompatible",
				EndpointDesc: fmt.Sprintf("%s:%s ↔ %s:%s", srcDev.Hostname, srcIf.PortName, dstDev.Hostname, dstIf.PortName),
				Message:      eMsg,
			})
			mediaBlocked = true
		}
		if mediaBlocked {
			continue
		}
		for _, wMsg := range valRes.Warnings {
			addWarn(fmt.Sprintf("第 %d 行 [%s <-> %s]: %s", excelRowNo, srcDev.Hostname, dstDev.Hostname, wMsg))
		}

		involvedDevIDs[srcDev.ID] = true
		involvedDevIDs[dstDev.ID] = true
		if !srcDev.OnCanvas {
			newCanvasDevIDs[srcDev.ID] = true
		}
		if !dstDev.OnCanvas {
			newCanvasDevIDs[dstDev.ID] = true
		}

		if action == "create" {
			resp.CreateCount++
		} else {
			resp.UpdateCount++
		}

		resp.Items = append(resp.Items, model.LinkPlanPreviewItem{
			RowNo:          excelRowNo,
			Action:         action,
			ExistingLinkID: existingLinkID,
			SrcDeviceID:    srcDev.ID,
			SrcHostname:    srcDev.Hostname,
			SrcInterfaceID: srcIf.ID,
			SrcPortName:    srcIf.PortName,
			SrcPortRate:    effSrcRate,
			TargetSrcRate:  targetSrcRate,
			DstDeviceID:    dstDev.ID,
			DstHostname:    dstDev.Hostname,
			DstInterfaceID: dstIf.ID,
			DstPortName:    dstIf.PortName,
			DstPortRate:    effDstRate,
			TargetDstRate:  targetDstRate,
			PartCategory:   partCat,
			SrcOpticType:   srcOptic,
			DstOpticType:   dstOptic,
			FiberType:      fiberType,
			CableLength:    cableLen,
			LinkGroup:      strings.TrimSpace(groupRaw),
			LinkUsage:      linkUsage,
			SpaceType:      spaceType,
			IsCrossRoom:    isCrossRoom,
			IsCrossCabinet: isCrossCab,
			Remark:         remarkRaw,
		})
	}

	for _, k := range missingOrder {
		resp.MissingDevices = append(resp.MissingDevices, *missingMap[k])
	}
	for _, k := range unreadyOrder {
		resp.UnreadyChassis = append(resp.UnreadyChassis, *unreadyMap[k])
	}

	resp.ValidLinkCount = len(resp.Items)
	resp.InvolvedDeviceCount = len(involvedDevIDs)
	resp.NewCanvasDeviceCount = len(newCanvasDevIDs)

	hasBlockers := len(resp.MissingDevices) > 0 || len(resp.UnreadyChassis) > 0 || len(resp.RowIssues) > 0
	if resp.TotalRowsParsed == 0 {
		resp.CanRestore = false
		resp.SummaryMessage = fmt.Sprintf("工作表 [%s] 中未检测到有效的连线数据行，请填写连线后再上传。", sheetName)
		return resp, nil
	}
	if hasBlockers {
		resp.CanRestore = false
		resp.SummaryMessage = buildFriendlyBlockerSummary(resp)
		return resp, nil
	}

	resp.CanRestore = true
	resp.SummaryMessage = fmt.Sprintf(
		"预检通过：共解析 %d 条物理连线（新增 %d 条，更新 %d 条），涉及 %d 台已录入设备（含 %d 台待入画布设备），可一键还原拓扑。",
		resp.ValidLinkCount, resp.CreateCount, resp.UpdateCount, resp.InvolvedDeviceCount, resp.NewCanvasDeviceCount,
	)
	return resp, nil
}

func buildFriendlyBlockerSummary(resp *model.TopologyPlanPreviewResponse) string {
	var parts []string
	if len(resp.MissingDevices) > 0 {
		names := make([]string, 0, minInt(5, len(resp.MissingDevices)))
		for i := 0; i < len(resp.MissingDevices) && i < 5; i++ {
			names = append(names, resp.MissingDevices[i].Hostname)
		}
		suffix := ""
		if len(resp.MissingDevices) > 5 {
			suffix = fmt.Sprintf(" 等 %d 台", len(resp.MissingDevices))
		}
		parts = append(parts, fmt.Sprintf("存在 %d 台未录入系统的设备（%s%s），请先在当前项目中录入全部设备",
			len(resp.MissingDevices), strings.Join(names, "、"), suffix))
	}
	if len(resp.UnreadyChassis) > 0 {
		names := make([]string, 0, minInt(4, len(resp.UnreadyChassis)))
		for i := 0; i < len(resp.UnreadyChassis) && i < 4; i++ {
			names = append(names, resp.UnreadyChassis[i].Hostname)
		}
		parts = append(parts, fmt.Sprintf("%d 台框式设备尚未配置业务板卡（%s）",
			len(resp.UnreadyChassis), strings.Join(names, "、")))
	}
	if len(resp.RowIssues) > 0 {
		parts = append(parts, fmt.Sprintf("%d 处端口或行数据异常", len(resp.RowIssues)))
	}
	return "无法还原拓扑：" + strings.Join(parts, "；") + "。"
}

func loadProjectPlanSnapshot(q dbQuerier) (
	devs []planDeviceRecord,
	ifsByDev map[string][]*planInterfaceRecord,
	links []planExistingLinkRecord,
	err error,
) {
	dRows, err := q.Query(`
		SELECT id, hostname, category, form_factor, model, role, tier, region, room, cabinet,
		       chassis_ready, on_canvas, canvas_x, canvas_y
		FROM project_devices
		ORDER BY region ASC, room ASC, hostname ASC
	`)
	if err != nil {
		return nil, nil, nil, err
	}
	deviceHostnameByID := make(map[string]string)
	for dRows.Next() {
		var d planDeviceRecord
		var cr, oc int
		if err := dRows.Scan(
			&d.ID, &d.Hostname, &d.Category, &d.FormFactor, &d.Model, &d.Role, &d.Tier,
			&d.Region, &d.Room, &d.Cabinet, &cr, &oc, &d.CanvasX, &d.CanvasY,
		); err != nil {
			dRows.Close()
			return nil, nil, nil, err
		}
		d.ChassisReady = cr == 1
		d.OnCanvas = oc == 1
		deviceHostnameByID[d.ID] = d.Hostname
		devs = append(devs, d)
	}
	if err := dRows.Err(); err != nil {
		dRows.Close()
		return nil, nil, nil, err
	}
	if err := dRows.Close(); err != nil {
		return nil, nil, nil, err
	}

	ifsByDev = make(map[string][]*planInterfaceRecord)
	iRows, err := q.Query(`
		SELECT id, device_id, interface_spec_code, port_name, port_index,
		       connector, port_rate, supported_rates_json, port_role, COALESCE(occupied_link_id, '')
		FROM device_interfaces
		ORDER BY CASE WHEN slot_no = '' THEN 0 ELSE CAST(slot_no AS INTEGER) END ASC,
		         slot_no ASC, port_index ASC, port_name ASC
	`)
	if err != nil {
		return nil, nil, nil, err
	}
	for iRows.Next() {
		var it planInterfaceRecord
		var ratesJSON string
		if err := iRows.Scan(
			&it.ID, &it.DeviceID, &it.InterfaceSpecCode, &it.PortName, &it.PortIndex,
			&it.Connector, &it.PortRate, &ratesJSON, &it.PortRole, &it.OccupiedLinkID,
		); err != nil {
			iRows.Close()
			return nil, nil, nil, err
		}
		it.SupportedRates, err = model.DecodeSupportedRatesJSON(ratesJSON)
		if err != nil {
			iRows.Close()
			return nil, nil, nil, fmt.Errorf("设备 [%s] (id=%s) 接口 [%s] (id=%s) supported_rates_json 损坏: %w",
				deviceHostnameByID[it.DeviceID], it.DeviceID, it.PortName, it.ID, err)
		}
		if err := model.ValidateStoredPortRates(it.PortRate, it.SupportedRates); err != nil {
			iRows.Close()
			return nil, nil, nil, fmt.Errorf("设备 [%s] (id=%s) 接口 [%s] (id=%s) 速率能力无效: %w",
				deviceHostnameByID[it.DeviceID], it.DeviceID, it.PortName, it.ID, err)
		}
		ifsByDev[it.DeviceID] = append(ifsByDev[it.DeviceID], &it)
	}
	if err := iRows.Err(); err != nil {
		iRows.Close()
		return nil, nil, nil, err
	}
	if err := iRows.Close(); err != nil {
		return nil, nil, nil, err
	}

	lRows, err := q.Query(`
		SELECT id, src_device_id, src_interface_id, dst_device_id, dst_interface_id,
		       part_category, src_optic_type, dst_optic_type, fiber_type, remark
		FROM project_links
	`)
	if err != nil {
		return nil, nil, nil, err
	}
	for lRows.Next() {
		var l planExistingLinkRecord
		if err := lRows.Scan(&l.ID, &l.SrcDeviceID, &l.SrcInterfaceID, &l.DstDeviceID, &l.DstInterfaceID,
			&l.PartCategory, &l.SrcOpticType, &l.DstOpticType, &l.FiberType, &l.Remark); err != nil {
			lRows.Close()
			return nil, nil, nil, err
		}
		links = append(links, l)
	}
	if err := lRows.Err(); err != nil {
		lRows.Close()
		return nil, nil, nil, err
	}
	if err := lRows.Close(); err != nil {
		return nil, nil, nil, err
	}
	return devs, ifsByDev, links, nil
}

func locateLinkTableSheet(f *excelize.File, sheets []string) (
	sheetName string,
	rows [][]string,
	headerRowIdx int,
	colMap map[string]int,
	isDeviceSheetMistake bool,
) {
	// Rank sheets: link-matrix named sheets first, then remaining sheets
	var ordered []string
	for _, s := range sheets {
		if strings.Contains(s, "连线") || strings.Contains(s, "跳线") || strings.Contains(s, "互联") {
			ordered = append(ordered, s)
		}
	}
	for _, s := range sheets {
		found := false
		for _, o := range ordered {
			if o == s {
				found = true
				break
			}
		}
		if !found {
			ordered = append(ordered, s)
		}
	}

	for _, s := range ordered {
		r, err := f.GetRows(s)
		if err != nil || len(r) == 0 {
			continue
		}
		hIdx, cm := detectLinkHeaderRow(r)
		if hIdx >= 0 {
			return s, r, hIdx, cm, false
		}
		// Check if user accidentally uploaded a Device Inventory Excel sheet
		for i := 0; i < len(r) && i < 6; i++ {
			hasDevName, hasDevModel := false, false
			for _, cell := range r[i] {
				k := normalizeHeaderKey(cell)
				if k == "设备名称" {
					hasDevName = true
				}
				if k == "设备型号" {
					hasDevModel = true
				}
			}
			if hasDevName && hasDevModel {
				isDeviceSheetMistake = true
			}
		}
	}
	return ordered[0], nil, -1, nil, isDeviceSheetMistake
}

func detectLinkHeaderRow(rows [][]string) (int, map[string]int) {
	srcHostAliases := []string{"源设备名称", "源设备", "本端设备名称", "本端设备", "源端设备", "a端设备名称", "a端设备"}
	srcPortAliases := []string{"源接口", "源端口", "源端接口", "源端端口", "本端接口", "本端端口", "a端接口", "a端端口"}
	dstHostAliases := []string{"目的设备名称", "目的设备", "对端设备名称", "对端设备", "目端设备", "b端设备名称", "b端设备"}
	dstPortAliases := []string{"目的接口", "目的端口", "对端接口", "对端端口", "目端接口", "目端端口", "b端接口", "b端端口"}

	hasAny := func(m map[string]int, aliases []string) bool {
		for _, a := range aliases {
			if _, ok := m[normalizeHeaderKey(a)]; ok {
				return true
			}
		}
		return false
	}

	for rIdx := 0; rIdx < len(rows) && rIdx < 10; rIdx++ {
		cm := make(map[string]int)
		for cIdx, cell := range rows[rIdx] {
			k := normalizeHeaderKey(cell)
			if k != "" {
				cm[k] = cIdx
			}
		}
		if hasAny(cm, srcHostAliases) && hasAny(cm, srcPortAliases) && hasAny(cm, dstHostAliases) && hasAny(cm, dstPortAliases) {
			return rIdx, cm
		}
	}
	return -1, nil
}

func normalizeHeaderKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "\u3000", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	return s
}

func matchDeviceInterface(dev *planDeviceRecord, ports []*planInterfaceRecord, rawPort string) (*planInterfaceRecord, error) {
	return matchDeviceInterfaceWithAliases(dev, ports, rawPort, nil)
}

func matchDeviceInterfaceWithAliases(dev *planDeviceRecord, ports []*planInterfaceRecord, rawPort string, aliases []model.PortAliasDict) (*planInterfaceRecord, error) {
	rules := preparePortAliasRules(aliases)
	return newPlanPortIndex(ports, rules).match(dev, rawPort, rules)
}

type planPortIndex struct {
	ports          []*planInterfaceRecord
	exact, compact map[string]*planInterfaceRecord
	alias          map[string][]*planInterfaceRecord
}

func newPlanPortIndex(ports []*planInterfaceRecord, rules []model.PortAliasDict) *planPortIndex {
	idx := &planPortIndex{ports: ports, exact: make(map[string]*planInterfaceRecord), compact: make(map[string]*planInterfaceRecord), alias: make(map[string][]*planInterfaceRecord)}
	for _, p := range ports {
		exact := strings.ToLower(strings.TrimSpace(p.PortName))
		compact := strings.ReplaceAll(exact, " ", "")
		if idx.exact[exact] == nil {
			idx.exact[exact] = p
		}
		if idx.compact[compact] == nil {
			idx.compact[compact] = p
		}
		alias := canonicalizePortAliasPrepared(compact, rules)
		idx.alias[alias] = append(idx.alias[alias], p)
	}
	return idx
}

func (idx *planPortIndex) match(dev *planDeviceRecord, rawPort string, rules []model.PortAliasDict) (*planInterfaceRecord, error) {
	if idx == nil || len(idx.ports) == 0 {
		return nil, fmt.Errorf("设备 [%s] 没有任何物理接口", dev.Hostname)
	}
	wantExact := strings.ToLower(strings.TrimSpace(rawPort))
	wantCompact := strings.ReplaceAll(wantExact, " ", "")

	// 1. Exact case-insensitive match
	if p := idx.exact[wantExact]; p != nil {
		return p, nil
	}
	// 2. Space-insensitive match
	if p := idx.compact[wantCompact]; p != nil {
		return p, nil
	}
	// 3. Symmetric multi-vendor CLI full-name / short alias expansion match (e.g. XGigabitEthernet1/0/1 <-> 10GE1/0/1)
	aliasCompact := canonicalizePortAliasPrepared(wantCompact, rules)
	if aliasCompact != "" {
		matched := idx.alias[aliasCompact]
		if len(matched) == 1 {
			return matched[0], nil
		}
	}

	return nil, fmt.Errorf("设备 [%s] (%s) 不存在接口 [%s]（可用接口参考: %s）",
		dev.Hostname, dev.Model, strings.TrimSpace(rawPort), summarizeDevicePorts(idx.ports))
}

func canonicalizePortAlias(lowerCompact string) string {
	return canonicalizePortAliasWithRules(lowerCompact, nil)
}

func canonicalizePortAliasWithRules(lowerCompact string, aliases []model.PortAliasDict) string {
	return canonicalizePortAliasPrepared(lowerCompact, preparePortAliasRules(aliases))
}

func preparePortAliasRules(aliases []model.PortAliasDict) []model.PortAliasDict {
	// Always ensure longer prefixes match before shorter prefixes.
	// Custom aliases take precedence, but the built-in multi-vendor fallback rules are ALWAYS
	// appended afterwards so a partial custom alias config never disables them entirely.
	rules := make([]model.PortAliasDict, 0, len(aliases)+32)
	rules = append(rules, aliases...)
	fallback := []struct{ full, short string }{
		{"eighthundredgigabitethernet", "800ge"},
		{"eighthundredgige", "800ge"},
		{"fourhundredgigabitethernet", "400ge"},
		{"fourhundredgige", "400ge"},
		{"twohundredgigabitethernet", "200ge"},
		{"twohundredgige", "200ge"},
		{"hundredgigabitethernet", "100ge"},
		{"hundredgige", "100ge"},
		{"fortygigabitethernet", "40ge"},
		{"fortygige", "40ge"},
		{"twenty-fivegigabitethernet", "25ge"},
		{"twentyfivegigabitethernet", "25ge"},
		{"twenty-fivegige", "25ge"},
		{"twentyfivegige", "25ge"},
		{"ten-gigabitethernet", "10ge"},
		{"tengigabitethernet", "10ge"},
		{"xgigabitethernet", "10ge"},
		{"gigabitethernet", "ge"},
		{"te", "10ge"},
		{"gi", "ge"},
		{"tw", "25ge"},
		{"fo", "40ge"},
		{"hu", "100ge"},
		{"meth0/0/0", "eth"},
		{"eth-mgmt", "eth"},
	}
	for _, fb := range fallback {
		rules = append(rules, model.PortAliasDict{Alias: fb.full, Canonical: fb.short})
	}
	sort.SliceStable(rules, func(i, j int) bool {
		return len(strings.TrimSpace(rules[i].Alias)) > len(strings.TrimSpace(rules[j].Alias))
	})
	return rules
}

func canonicalizePortAliasPrepared(lowerCompact string, rules []model.PortAliasDict) string {
	for _, rp := range rules {
		full := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(rp.Alias), " ", ""))
		short := strings.ToLower(strings.TrimSpace(rp.Canonical))
		if full == "" || short == "" {
			continue
		}
		if strings.HasPrefix(lowerCompact, full) {
			rest := strings.TrimPrefix(lowerCompact, full)
			// Guard short 2-3 char CLI prefixes (e.g. te, gi, xge, fo, hu, tw): next char must be digit or empty
			if len(full) <= 3 && rest != "" && (rest[0] < '0' || rest[0] > '9') {
				continue
			}
			// Special handling for MEth0/0/0 style management interfaces normalizing to eth
			if short == "eth" && (strings.HasPrefix(rest, "0/") || rest == "") {
				return "eth"
			}
			return short + rest
		}
	}
	if lowerCompact == "meth0/0/0" || lowerCompact == "eth-mgmt" || lowerCompact == "m-gigabitethernet0/0/0" {
		return "eth"
	}
	return lowerCompact
}

var trailingDigitsRe = regexp.MustCompile(`^(.*?)(\d+)$`)

func summarizeDevicePorts(ports []*planInterfaceRecord) string {
	if len(ports) == 0 {
		return "无"
	}
	type rangeGroup struct {
		prefix string
		hasNum bool
		start  int
		end    int
		exact  string
	}
	var groups []rangeGroup
	for _, p := range ports {
		m := trailingDigitsRe.FindStringSubmatch(p.PortName)
		if len(m) == 3 {
			num, err := strconv.Atoi(m[2])
			if err == nil {
				pfx := m[1]
				if len(groups) > 0 {
					last := &groups[len(groups)-1]
					if last.hasNum && last.prefix == pfx && num == last.end+1 {
						last.end = num
						continue
					}
				}
				groups = append(groups, rangeGroup{prefix: pfx, hasNum: true, start: num, end: num})
				continue
			}
		}
		groups = append(groups, rangeGroup{exact: p.PortName})
	}

	var tokens []string
	for _, g := range groups {
		if !g.hasNum {
			tokens = append(tokens, g.exact)
		} else if g.start == g.end {
			tokens = append(tokens, fmt.Sprintf("%s%d", g.prefix, g.start))
		} else {
			tokens = append(tokens, fmt.Sprintf("%s%d~%d", g.prefix, g.start, g.end))
		}
		if len(tokens) >= 6 {
			break
		}
	}
	if len(groups) > 6 {
		tokens = append(tokens, "...")
	}
	return strings.Join(tokens, ", ")
}

func parseOptionalCableLength(raw string) (*float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "待定" || s == "待确认" || s == "待确认长度" || s == "未填" {
		return nil, nil
	}
	clean := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(s, "米"), "M"), "m"))
	v, err := strconv.ParseFloat(clean, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return nil, fmt.Errorf("线缆长度 [%s] 无效，请填写大于 0 的数值或留空", raw)
	}
	return &v, nil
}

func rateRank(rate string) int {
	switch strings.ToUpper(strings.TrimSpace(rate)) {
	case "800G":
		return 800
	case "400G":
		return 400
	case "200G":
		return 200
	case "160G":
		return 160
	case "100G":
		return 100
	case "50G":
		return 50
	case "40G":
		return 40
	case "25G":
		return 25
	case "12G":
		return 12
	case "10G":
		return 10
	case "5G":
		return 5
	case "2.5G":
		return 3
	case "1G":
		return 1
	default:
		return 0
	}
}

func inferLinkUsage(rawUsage, rawGroup string, srcIf, dstIf *planInterfaceRecord) string {
	u := strings.ToLower(strings.TrimSpace(rawUsage))
	switch {
	case strings.Contains(u, "peer"):
		return "peer-link"
	case strings.Contains(u, "dad") || strings.Contains(u, "双主"):
		return "dad"
	case strings.Contains(u, "stack") || strings.Contains(u, "堆叠"):
		return "stack-link"
	case strings.Contains(u, "mgmt") || strings.Contains(u, "带外") || strings.Contains(u, "管理"):
		return "mgmt"
	case strings.Contains(u, "console") || strings.Contains(u, "串口"):
		return "console"
	case strings.Contains(u, "normal") || strings.Contains(u, "常规"):
		return "normal"
	}

	if srcIf.PortRole == "console" || dstIf.PortRole == "console" {
		return "console"
	}
	if srcIf.PortRole == "stack" || dstIf.PortRole == "stack" {
		return "stack-link"
	}
	if srcIf.PortRole == "mgmt" && dstIf.PortRole == "mgmt" {
		return "mgmt"
	}
	grp := strings.ToLower(strings.TrimSpace(rawGroup))
	if strings.Contains(grp, "peer") {
		return "peer-link"
	}
	if strings.Contains(grp, "stack") {
		return "stack-link"
	}
	return "normal"
}

func parsePartCategoryAlias(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return ""
	case s == "optic_fiber" || strings.Contains(s, "光模块"):
		return "optic_fiber"
	case s == "copper_module" || strings.Contains(s, "光电模块"):
		return "copper_module"
	case s == "dac" || strings.Contains(s, "高速铜缆") || strings.Contains(s, "高速电缆") || strings.Contains(s, "dac"):
		return "dac"
	case s == "aoc" || strings.Contains(s, "有源光") || strings.Contains(s, "aoc"):
		return "aoc"
	case s == "stack_cable" || strings.Contains(s, "堆叠"):
		return "stack_cable"
	case s == "rj45_cable" || strings.Contains(s, "内置电口") || s == "电口":
		return "rj45_cable"
	case s == "console_cable" || strings.Contains(s, "console"):
		return "console_cable"
	default:
		return ""
	}
}

func resolveLinkParts(
	partCatRaw, srcOpticRaw, dstOpticRaw, fiberRaw string,
	linkUsage, spaceType string,
	srcIf, dstIf *planInterfaceRecord,
	effRate string,
	specMap map[string]model.InterfaceTypeDict,
	opticMap map[string]model.OpticModuleDict,
	fiberMap map[string]model.FiberTypeDict,
) (string, string, string, string) {
	cat := parsePartCategoryAlias(partCatRaw)
	srcOpt := cleanDash(srcOpticRaw)
	dstOpt := cleanDash(dstOpticRaw)
	fiber := cleanDash(fiberRaw)

	// Infer part category from fiber or optics if explicit category absent
	if cat == "" {
		fUp := strings.ToUpper(fiber)
		switch {
		case linkUsage == "console" || srcIf.PortRole == "console" || dstIf.PortRole == "console":
			cat = "console_cable"
		case strings.Contains(fUp, "DAC") || strings.Contains(fiber, "高速铜缆") || strings.Contains(fiber, "高速电缆"):
			cat = "dac"
		case strings.Contains(fUp, "AOC") || strings.Contains(fiber, "有源光"):
			cat = "aoc"
		case strings.Contains(fiber, "堆叠"):
			cat = "stack_cable"
		case strings.Contains(srcOpt, "光电") || strings.Contains(dstOpt, "光电"):
			cat = "copper_module"
		case srcOpt != "" || dstOpt != "":
			cat = "optic_fiber"
		case strings.Contains(fiber, "网线") || strings.Contains(fUp, "CAT5") || strings.Contains(fUp, "CAT6"):
			if srcIf.Connector == "RJ45" && dstIf.Connector == "RJ45" {
				cat = "rj45_cable"
			} else if isOpticalConnector(srcIf.Connector) || isOpticalConnector(dstIf.Connector) {
				cat = "copper_module"
			} else {
				cat = "rj45_cable"
			}
		case srcIf.Connector == "RJ45" && dstIf.Connector == "RJ45":
			cat = "rj45_cable"
		case (srcIf.Connector == "RJ45" && isOpticalConnector(dstIf.Connector)) ||
			(dstIf.Connector == "RJ45" && isOpticalConnector(srcIf.Connector)):
			cat = "copper_module"
		case linkUsage == "stack-link" && spaceType != "cross_room":
			cat = "stack_cable"
		default:
			cat = "optic_fiber"
		}
	}

	isCrossRoom := spaceType == "cross_room"
	pickSpec := func(ifRec *planInterfaceRecord) model.InterfaceTypeDict {
		if sp, ok := specMap[ifRec.InterfaceSpecCode]; ok {
			return sp
		}
		return model.InterfaceTypeDict{}
	}
	srcSpec := pickSpec(srcIf)
	dstSpec := pickSpec(dstIf)

	recSrcOpt, recDstOpt, recFiber := RecommendLinkMediaPair(
		cat, effRate, srcIf.Connector, dstIf.Connector, isCrossRoom, srcSpec, dstSpec, opticMap, fiberMap,
	)

	if cat == "optic_fiber" {
		if srcOpt == "" && dstOpt == "" {
			srcOpt = recSrcOpt
			dstOpt = recDstOpt
		} else {
			if srcOpt == "" {
				srcOpt = dstOpt
			}
			if dstOpt == "" {
				dstOpt = srcOpt
			}
		}
	} else if cat == "copper_module" {
		if srcOpt == "" && isOpticalConnector(srcIf.Connector) {
			srcOpt = recSrcOpt
		}
		if dstOpt == "" && isOpticalConnector(dstIf.Connector) {
			dstOpt = recDstOpt
		}
	}

	if fiber == "" {
		// If user specified an optic model explicitly, match a compatible fiber from fiberMap first
		if cat == "optic_fiber" && srcOpt != "" {
			if om, ok := lookupOpticDict(opticMap, srcOpt); ok {
				keys := make([]string, 0, len(fiberMap))
				for key := range fiberMap {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				for _, key := range keys {
					ft := fiberMap[key]
					var tmp MediaValidationResult
					checkOpticFiberCompatibility("", om, ft, &tmp)
					if len(tmp.Errors) == 0 {
						fiber = ft.Name
						break
					}
				}
			}
		}
		if fiber == "" {
			fiber = recFiber
		}
	}

	return normalizeLinkParts(cat, srcOpt, dstOpt, fiber)
}

func isOpticalConnector(conn string) bool {
	c := strings.ToUpper(strings.TrimSpace(conn))
	return c != "" && c != "RJ45"
}

func fallbackOpticByRate(rate string, isCrossRoom bool) string {
	r := strings.ToUpper(strings.TrimSpace(rate))
	switch r {
	case "400G":
		if isCrossRoom {
			return "400G-QSFP-DD-LR4 (LC单模10km)"
		}
		return "400G-QSFP-DD-SR8 (MPO多模)"
	case "100G":
		if isCrossRoom {
			return "100G-QSFP28-LR4 (LC单模10km)"
		}
		return "100G-QSFP28-SR4 (MPO多模)"
	case "40G":
		if isCrossRoom {
			return "40G-QSFP+-LR4 (LC单模10km)"
		}
		return "40G-QSFP+-SR4 (MPO多模)"
	case "25G":
		if isCrossRoom {
			return "25G-SFP28-LR (单模10km)"
		}
		return "25G-SFP28-SR (多模)"
	case "1G":
		if isCrossRoom {
			return "GE-eSFP-LX-SM1310 (单模10km)"
		}
		return "GE-eSFP-SX-MM850 (多模)"
	default:
		if isCrossRoom {
			return "10G-SFP+-LR (单模10km)"
		}
		return "10G-SFP+-SR (多模)"
	}
}

func fallbackCableByCategory(cat, rate, connector string, isCrossRoom bool) string {
	switch cat {
	case "console_cable":
		return "Console通信线缆"
	case "rj45_cable", "copper_module":
		if strings.ToUpper(rate) == "10G" {
			return "Cat6A屏蔽网线"
		}
		return "Cat6非屏蔽网线"
	case "dac":
		if strings.Contains(strings.ToUpper(connector), "QSFP") {
			return "QSFP28高速电缆(DAC)"
		}
		return "SFP+高速电缆(DAC)"
	case "aoc":
		if strings.Contains(strings.ToUpper(connector), "QSFP") {
			return "QSFP28 AOC有源光线缆"
		}
		return "SFP+ AOC有源光线缆"
	case "stack_cable":
		if strings.Contains(strings.ToUpper(connector), "QSFP") {
			return "QSFP28专用堆叠电缆"
		}
		return "SFP+专用堆叠电缆"
	default:
		if isCrossRoom {
			return "LC-LC OS2单模双芯光纤"
		}
		if strings.ToUpper(rate) == "40G" || strings.ToUpper(rate) == "100G" || strings.ToUpper(rate) == "400G" {
			return "MPO-MPO OM4多模光纤(8/12芯)"
		}
		return "LC-LC OM3多模双芯光纤"
	}
}

func cleanDash(s string) string {
	t := strings.TrimSpace(s)
	if t == "-" {
		return ""
	}
	return t
}

func preserveTopologyRemark(imported, existing string) string {
	if strings.TrimSpace(imported) == "" {
		return existing
	}
	imported = sanitizeTopologyConfirmations(imported, parseManualConfirmedNotes(existing))
	for _, notes := range parseManualConfirmedNotes(existing) {
		for _, note := range strings.Split(notes, "；") {
			note = strings.TrimSpace(note)
			if note != "" && !matchManualConfirm(parseManualConfirmedNotes(imported), note) {
				imported = strings.TrimSpace(imported) + " | [人工确认] " + note
			}
		}
	}
	return imported
}

// Uploaded notes retain their text. Existing markers are preserved only as human
// explanation; authorization is exclusively checked against structured evidence.
func sanitizeTopologyConfirmations(imported string, trusted []string) string {
	const marker = "[人工确认]"
	var out strings.Builder
	for {
		idx := strings.Index(imported, marker)
		if idx < 0 {
			out.WriteString(imported)
			return out.String()
		}
		out.WriteString(imported[:idx])
		imported = imported[idx+len(marker):]
		end := len(imported)
		if idx := strings.Index(imported, " | "); idx >= 0 {
			end = idx
		}
		if idx := strings.Index(imported, marker); idx >= 0 && idx < end {
			end = idx
		}
		approved := true
		for _, note := range strings.Split(strings.TrimSpace(imported[:end]), "；") {
			if !matchManualConfirm(trusted, note) {
				approved = false
				break
			}
		}
		if approved {
			out.WriteString(marker)
		} else {
			out.WriteString("[导入确认说明]")
		}
		out.WriteString(imported[:end])
		imported = imported[end:]
	}
}

func cleanExportedRemark(s string) string {
	t := strings.TrimSpace(s)
	if idx := strings.Index(t, " | [提示]"); idx >= 0 {
		t = strings.TrimSpace(t[:idx])
	}
	if strings.HasPrefix(t, "[提示]") {
		return ""
	}
	return t
}

func canonicalPairKey(a, b string) string {
	if a > b {
		return b + "||" + a
	}
	return a + "||" + b
}

func formatExistingLinkPeer(ex *planExistingLinkRecord, selfIfID string, devs []planDeviceRecord, ifByID map[string]*planInterfaceRecord) string {
	devNameMap := make(map[string]string, len(devs))
	for _, d := range devs {
		devNameMap[d.ID] = d.Hostname
	}
	peerDevID, peerIfID := ex.DstDeviceID, ex.DstInterfaceID
	if ex.DstInterfaceID == selfIfID {
		peerDevID, peerIfID = ex.SrcDeviceID, ex.SrcInterfaceID
	}
	peerHost := devNameMap[peerDevID]
	peerPort := ""
	if p, ok := ifByID[peerIfID]; ok {
		peerPort = p.PortName
	}
	return fmt.Sprintf("已连至 %s:%s", peerHost, peerPort)
}

func appendUniqueInt(slice *[]int, val int) {
	for _, x := range *slice {
		if x == val {
			return
		}
	}
	*slice = append(*slice, val)
}

// applyRestoredCanvasLayoutTx places all involved devices onto the canvas and computes clean
// room-grouped hierarchical coordinates so nodes and room frames never overlap.
func applyRestoredCanvasLayoutTx(
	tx *sql.Tx,
	involvedDevIDs map[string]bool,
	layoutMode string,
	now string,
) (placedCount int, layoutCount int, err error) {
	devs, _, links, err := loadProjectPlanSnapshot(tx)
	if err != nil {
		return 0, 0, err
	}

	targetOnCanvas := make(map[string]bool)
	for _, d := range devs {
		if d.OnCanvas || involvedDevIDs[d.ID] {
			targetOnCanvas[d.ID] = true
			if !d.OnCanvas && involvedDevIDs[d.ID] {
				placedCount++
			}
		}
	}

	if len(targetOnCanvas) == 0 {
		return 0, 0, nil
	}

	coords := make(map[string][2]float64)

	if layoutMode == "preserve_existing" {
		// Keep existing canvas coordinates; place newly added devices cleanly per room or to the right
		maxX := 80.0
		roomExisting := make(map[string][]planDeviceRecord)
		var newDevs []planDeviceRecord
		for _, d := range devs {
			if !targetOnCanvas[d.ID] {
				continue
			}
			rk := roomGroupKey(d.Region, d.Room)
			if d.OnCanvas && (d.CanvasX != 0 || d.CanvasY != 0) {
				coords[d.ID] = [2]float64{d.CanvasX, d.CanvasY}
				roomExisting[rk] = append(roomExisting[rk], d)
				if d.CanvasX+190 > maxX {
					maxX = d.CanvasX + 190
				}
			} else {
				newDevs = append(newDevs, d)
			}
		}
		sort.Slice(newDevs, func(i, j int) bool {
			return newDevs[i].Hostname < newDevs[j].Hostname
		})
		roomNewIdx := make(map[string]int)
		globalNewIdx := 0
		for _, d := range newDevs {
			rk := roomGroupKey(d.Region, d.Room)
			existing := roomExisting[rk]
			idx := roomNewIdx[rk]
			roomNewIdx[rk] = idx + 1
			if len(existing) > 0 {
				minExX := existing[0].CanvasX
				maxExY := existing[0].CanvasY
				for _, ex := range existing {
					if ex.CanvasX < minExX {
						minExX = ex.CanvasX
					}
					if ex.CanvasY > maxExY {
						maxExY = ex.CanvasY
					}
				}
				col := idx % 3
				row := idx / 3
				coords[d.ID] = [2]float64{minExX + float64(col)*240, maxExY + 145 + float64(row)*140}
			} else {
				col := globalNewIdx % 3
				row := globalNewIdx / 3
				coords[d.ID] = [2]float64{maxX + 140 + float64(col)*240, 100 + float64(row)*140}
				globalNewIdx++
			}
		}
	} else {
		// smart_hierarchy: Group by (region, room) -> 5-tier network hierarchy + HA pair adjacency + barycenter ordering
		type roomBucket struct {
			key   string
			devs  []planDeviceRecord
			width float64
			rows  [][]planDeviceRecord
		}

		// Build adjacency & special HA pair (peer-link / dad / stack-link) sets
		adj := make(map[string]map[string]bool)
		haPartner := make(map[string]map[string]bool)
		for _, l := range links {
			if !targetOnCanvas[l.SrcDeviceID] || !targetOnCanvas[l.DstDeviceID] {
				continue
			}
			if adj[l.SrcDeviceID] == nil {
				adj[l.SrcDeviceID] = make(map[string]bool)
			}
			if adj[l.DstDeviceID] == nil {
				adj[l.DstDeviceID] = make(map[string]bool)
			}
			adj[l.SrcDeviceID][l.DstDeviceID] = true
			adj[l.DstDeviceID][l.SrcDeviceID] = true
		}

		// Query link_usage for HA pair affinity
		uRows, uErr := tx.Query(`SELECT src_device_id, dst_device_id, link_usage FROM project_links`)
		if uErr != nil {
			return 0, 0, uErr
		}
		if uErr == nil {
			for uRows.Next() {
				var sID, dID, usage string
				if err := uRows.Scan(&sID, &dID, &usage); err != nil {
					uRows.Close()
					return 0, 0, err
				} else {
					if usage == "peer-link" || usage == "dad" || usage == "stack-link" {
						if haPartner[sID] == nil {
							haPartner[sID] = make(map[string]bool)
						}
						if haPartner[dID] == nil {
							haPartner[dID] = make(map[string]bool)
						}
						haPartner[sID][dID] = true
						haPartner[dID][sID] = true
					}
				}
			}
			if err := uRows.Err(); err != nil {
				uRows.Close()
				return 0, 0, err
			}
			if err := uRows.Close(); err != nil {
				return 0, 0, err
			}
		}

		bucketMap := make(map[string]*roomBucket)
		var bucketKeys []string
		for _, d := range devs {
			if !targetOnCanvas[d.ID] {
				continue
			}
			rk := roomGroupKey(d.Region, d.Room)
			b, ok := bucketMap[rk]
			if !ok {
				b = &roomBucket{key: rk}
				bucketMap[rk] = b
				bucketKeys = append(bucketKeys, rk)
			}
			b.devs = append(b.devs, d)
		}
		sort.Strings(bucketKeys)

		const (
			nodeW        = 190.0
			colStep      = 250.0
			rowStep      = 155.0
			maxPerSubRow = 5
			roomGapX     = 140.0
			roomGapY     = 140.0
			maxRoomCols  = 3
		)

		buckets := make([]*roomBucket, 0, len(bucketKeys))
		for _, rk := range bucketKeys {
			b := bucketMap[rk]
			tiers := [5][]planDeviceRecord{}
			for _, d := range b.devs {
				t := classifyDeviceTier(d, len(adj[d.ID]))
				tiers[t] = append(tiers[t], d)
			}

			// Flatten non-empty tiers, clustering HA pairs and sorting by barycenter of already-placed upper-tier neighbors
			placedOrderX := make(map[string]float64)
			for tIdx := 0; tIdx < 5; tIdx++ {
				tierDevs := tiers[tIdx]
				if len(tierDevs) == 0 {
					continue
				}
				ordered := orderTierDevicesWithHAAndBarycenter(tierDevs, adj, haPartner, placedOrderX)
				for start := 0; start < len(ordered); start += maxPerSubRow {
					end := minInt(start+maxPerSubRow, len(ordered))
					chunk := ordered[start:end]
					b.rows = append(b.rows, chunk)
					for idx, dv := range chunk {
						placedOrderX[dv.ID] = float64(idx)
					}
				}
			}

			maxColsInRoom := 1
			for _, rw := range b.rows {
				if len(rw) > maxColsInRoom {
					maxColsInRoom = len(rw)
				}
			}
			b.width = float64(maxColsInRoom-1)*colStep + nodeW
			buckets = append(buckets, b)
		}

		// Arrange room buckets in a grid (up to 3 rooms per row)
		curX := 90.0
		curY := 90.0
		rowMaxHeight := 0.0
		colInGrid := 0

		for _, b := range buckets {
			if colInGrid >= maxRoomCols {
				curX = 90.0
				curY += rowMaxHeight + roomGapY
				rowMaxHeight = 0.0
				colInGrid = 0
			}

			for rIdx, rw := range b.rows {
				rwWidth := float64(len(rw)-1)*colStep + nodeW
				offsetX := (b.width - rwWidth) / 2.0
				for cIdx, dv := range rw {
					x := math.Round(curX + offsetX + float64(cIdx)*colStep)
					y := math.Round(curY + float64(rIdx)*rowStep)
					coords[dv.ID] = [2]float64{x, y}
				}
			}

			bHeight := float64(maxInt(1, len(b.rows))-1)*rowStep + 74.0
			if bHeight > rowMaxHeight {
				rowMaxHeight = bHeight
			}
			curX += b.width + roomGapX
			colInGrid++
		}
	}

	stmt, err := tx.Prepare(`UPDATE project_devices SET on_canvas = 1, canvas_x = ?, canvas_y = ?, updated_at = ? WHERE id = ?`)
	if err != nil {
		return 0, 0, err
	}
	defer stmt.Close()

	for devID, pt := range coords {
		if _, err := stmt.Exec(pt[0], pt[1], now, devID); err != nil {
			return 0, 0, err
		}
		layoutCount++
	}
	return placedCount, layoutCount, nil
}

func roomGroupKey(region, room string) string {
	reg := strings.TrimSpace(region)
	rm := strings.TrimSpace(room)
	if reg == "默认区域" {
		reg = ""
	}
	if rm == "" {
		return "zzz_unassigned"
	}
	if reg != "" {
		return reg + "::" + rm
	}
	return rm
}

var deviceEdgeTokenRe = regexp.MustCompile(`(^|[^a-z0-9])(fw|rt)([0-9]*)([^a-z0-9]|$)`)

func classifyDeviceTier(d planDeviceRecord, degree int) int {
	explicitTier := strings.ToLower(strings.TrimSpace(d.Tier))
	if explicitTier != "" {
		switch {
		case strings.Contains(explicitTier, "出口"), strings.Contains(explicitTier, "边界"),
			strings.Contains(explicitTier, "防火墙"), strings.Contains(explicitTier, "路由"),
			explicitTier == "fw", explicitTier == "rt", explicitTier == "border":
			return 0
		case strings.Contains(explicitTier, "核心"), strings.Contains(explicitTier, "core"), strings.Contains(explicitTier, "spine"):
			return 1
		case strings.Contains(explicitTier, "汇聚"), strings.Contains(explicitTier, "agg"), strings.Contains(explicitTier, "dist"):
			return 2
		case strings.Contains(explicitTier, "接入"), strings.Contains(explicitTier, "access"),
			strings.Contains(explicitTier, "leaf"), strings.Contains(explicitTier, "tor"):
			return 3
		case strings.Contains(explicitTier, "服务器"), strings.Contains(explicitTier, "存储"),
			strings.Contains(explicitTier, "server"), strings.Contains(explicitTier, "storage"):
			return 4
		}
	}

	role := strings.ToLower(strings.TrimSpace(d.Role))
	host := strings.ToLower(strings.TrimSpace(d.Hostname))
	cat := strings.ToLower(strings.TrimSpace(d.Category))
	text := role + " " + host

	if cat == "router" || cat == "firewall" || strings.Contains(text, "出口") || strings.Contains(text, "边界") ||
		deviceEdgeTokenRe.MatchString(text) {
		return 0
	}
	if d.FormFactor == "chassis" || strings.Contains(text, "核心") || strings.Contains(text, "core") || strings.Contains(text, "spine") {
		return 1
	}
	if strings.Contains(text, "汇聚") || strings.Contains(text, "agg") || strings.Contains(text, "dist") {
		return 2
	}
	if cat == "server" || cat == "storage" || strings.Contains(text, "服务器") || strings.Contains(text, "srv") || strings.Contains(text, "存储") {
		return 4
	}
	if strings.Contains(text, "接入") || strings.Contains(text, "access") || strings.Contains(text, "leaf") || strings.Contains(text, "tor") {
		return 3
	}
	// Default switch without explicit role: high-degree switches float to aggregation tier (2), others to access tier (3)
	if degree >= 4 {
		return 2
	}
	return 3
}

func orderTierDevicesWithHAAndBarycenter(
	tierDevs []planDeviceRecord,
	adj map[string]map[string]bool,
	haPartner map[string]map[string]bool,
	placedX map[string]float64,
) []planDeviceRecord {
	sort.Slice(tierDevs, func(i, j int) bool {
		return tierDevs[i].Hostname < tierDevs[j].Hostname
	})

	barycenter := func(devID string) (float64, bool) {
		sum := 0.0
		cnt := 0
		for nb := range adj[devID] {
			if px, ok := placedX[nb]; ok {
				sum += px
				cnt++
			}
		}
		if cnt == 0 {
			return 0, false
		}
		return sum / float64(cnt), true
	}

	inTier := make(map[string]planDeviceRecord, len(tierDevs))
	for _, d := range tierDevs {
		inTier[d.ID] = d
	}

	type cluster struct {
		items []planDeviceRecord
		score float64
		hasSc bool
		key   string
	}
	used := make(map[string]bool)
	var clusters []cluster

	for _, d := range tierDevs {
		if used[d.ID] {
			continue
		}
		used[d.ID] = true
		items := []planDeviceRecord{d}
		// Pull in direct HA partner in the same tier so peer-link / dad / stack-link stay side-by-side
		for partnerID := range haPartner[d.ID] {
			if pd, ok := inTier[partnerID]; ok && !used[pd.ID] {
				used[pd.ID] = true
				items = append(items, pd)
			}
		}
		sort.Slice(items, func(i, j int) bool {
			return items[i].Hostname < items[j].Hostname
		})

		sumSc := 0.0
		cntSc := 0
		for _, it := range items {
			if sc, ok := barycenter(it.ID); ok {
				sumSc += sc
				cntSc++
			}
		}
		cl := cluster{
			items: items,
			key:   items[0].Hostname,
		}
		if cntSc > 0 {
			cl.score = sumSc / float64(cntSc)
			cl.hasSc = true
		}
		clusters = append(clusters, cl)
	}

	sort.Slice(clusters, func(i, j int) bool {
		if clusters[i].hasSc != clusters[j].hasSc {
			return clusters[i].hasSc
		}
		if clusters[i].hasSc && clusters[i].score != clusters[j].score {
			return clusters[i].score < clusters[j].score
		}
		return clusters[i].key < clusters[j].key
	})

	var out []planDeviceRecord
	for _, cl := range clusters {
		out = append(out, cl.items...)
	}
	return out
}
