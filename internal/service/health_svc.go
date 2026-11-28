package service

import (
	"fmt"
	"regexp"
	"strings"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

// HealthService implements A1 pre-delivery design health checks across devices, racks, links, and media consistency.
type HealthService struct {
	projMgr   *database.ProjectDBManager
	devCenter *DeviceCenterService
	projSvc   *ProjectService
	devSvc    *DeviceService
	linkSvc   *LinkService
	rackSvc   *RackService
}

func NewHealthService(
	projMgr *database.ProjectDBManager,
	devCenter *DeviceCenterService,
	projSvc *ProjectService,
	devSvc *DeviceService,
	linkSvc *LinkService,
	rackSvc *RackService,
) *HealthService {
	return &HealthService{
		projMgr:   projMgr,
		devCenter: devCenter,
		projSvc:   projSvc,
		devSvc:    devSvc,
		linkSvc:   linkSvc,
		rackSvc:   rackSvc,
	}
}

// RunHealthCheck loads project data once and evaluates all enabled design health rules.
func (s *HealthService) RunHealthCheck(projectID string) (*model.HealthCheckSummary, error) {
	settings, err := s.projSvc.GetProjectSettings(projectID)
	if err != nil {
		return nil, err
	}
	devices, err := s.devSvc.ListDevices(projectID)
	if err != nil {
		return nil, err
	}
	links, err := s.linkSvc.ListLinks(projectID)
	if err != nil {
		return nil, err
	}
	racks, err := s.rackSvc.ListRacks(projectID)
	if err != nil {
		return nil, err
	}
	var opticMap map[string]model.OpticModuleDict
	var fiberMap map[string]model.FiberTypeDict
	if s.devCenter != nil {
		opticMap, fiberMap, _ = s.devCenter.GetMediaDicts()
	}

	return EvaluateHealthCheck(settings, devices, links, racks, opticMap, fiberMap), nil
}

// EvaluateHealthCheck executes all A1 design rules on pre-loaded project entities (reused by LLD export for zero duplicate queries).
func EvaluateHealthCheck(
	settings *model.ProjectSettings,
	devices []model.ProjectDevice,
	links []model.ProjectLink,
	racks []model.ProjectCabinet,
	opticMap map[string]model.OpticModuleDict,
	fiberMap map[string]model.FiberTypeDict,
) *model.HealthCheckSummary {
	disabled := make(map[string]bool)
	var disabledList []string
	if settings != nil {
		for _, r := range settings.HealthDisabledRules {
			code := strings.ToUpper(strings.TrimSpace(r))
			if code != "" && !disabled[code] {
				disabled[code] = true
				disabledList = append(disabledList, code)
			}
		}
	}
	if disabledList == nil {
		disabledList = []string{}
	}

	summary := &model.HealthCheckSummary{
		DisabledRules: disabledList,
		Issues:        []model.HealthCheckIssue{},
	}

	addIssue := func(issue model.HealthCheckIssue) {
		if disabled[issue.RuleID] {
			return
		}
		switch issue.Severity {
		case "error":
			summary.ErrorCount++
		case "warning":
			summary.WarningCount++
		default:
			summary.InfoCount++
		}
		summary.Issues = append(summary.Issues, issue)
	}

	// Build room/region registry sets from project settings (R-04)
	regSet := make(map[string]bool)
	roomSet := make(map[string]bool)
	if settings != nil {
		for _, r := range settings.Regions {
			if strings.TrimSpace(r) != "" {
				regSet[strings.TrimSpace(r)] = true
			}
		}
		for _, rm := range settings.Rooms {
			if strings.TrimSpace(rm.Name) != "" {
				roomSet[strings.TrimSpace(rm.Name)] = true
			}
		}
	}

	var hostRegex *regexp.Regexp
	if settings != nil && strings.TrimSpace(settings.HostnameRegex) != "" {
		if compiled, err := regexp.Compile(strings.TrimSpace(settings.HostnameRegex)); err == nil {
			hostRegex = compiled
		}
	}

	// Count non-mgmt/console links per device for R-15 & track OOB mgmt links for R-20 (C8)
	serviceLinkCount := make(map[string]int, len(devices))
	totalLinkCount := make(map[string]int, len(devices))
	mgmtLinkCount := make(map[string]int, len(devices))
	for _, l := range links {
		totalLinkCount[l.SrcDeviceID]++
		totalLinkCount[l.DstDeviceID]++
		if l.LinkUsage == "mgmt" {
			mgmtLinkCount[l.SrcDeviceID]++
			mgmtLinkCount[l.DstDeviceID]++
		}
		if l.LinkUsage != "mgmt" && l.LinkUsage != "console" {
			serviceLinkCount[l.SrcDeviceID]++
			serviceLinkCount[l.DstDeviceID]++
		}
	}

	// Track unknown optics once per link/model
	for _, d := range devices {
		// R-01: U slot overlap or out-of-bounds
		if d.UConflict {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-01", RuleName: "U位重叠或越界", Severity: "error",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   emptyFallback(d.UConflictDetail, "机柜 U 位冲突或超出机柜容量"),
				FixAction: "open_racks", FixLabel: "机柜立面图",
			})
		}

		// R-02: Modular chassis without linecards
		if d.FormFactor == "chassis" && !d.ChassisReady {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-02", RuleName: "框式设备未配板卡", Severity: "error",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("框式设备 [%s] 尚未配置业务板卡，无法放入拓扑画布", d.Hostname),
				FixAction: "config_chassis", FixLabel: "配置板卡",
			})
		}

		// R-03: Device not placed in rack
		if strings.TrimSpace(d.Room) == "" || strings.TrimSpace(d.Cabinet) == "" || d.UStart == nil {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-03", RuleName: "设备未落柜", Severity: "warning",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 的机房、机柜或起始 U 位尚未填写完整", d.Hostname),
				FixAction: "edit_device", FixLabel: "补全位置",
			})
		}

		// R-04: Unregistered region/room (only check when project settings already maintains a catalog or device has unmapped location)
		if len(roomSet) > 0 && strings.TrimSpace(d.Room) != "" && !roomSet[strings.TrimSpace(d.Room)] {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-04", RuleName: "机房未在项目设置登记", Severity: "warning",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 所在机房 [%s] 未在项目设置中登记，可能存在拼写差异", d.Hostname, d.Room),
				FixAction: "project_settings", FixLabel: "项目设置",
			})
		} else if len(regSet) > 0 && strings.TrimSpace(d.Region) != "" && d.Region != "默认区域" && !regSet[strings.TrimSpace(d.Region)] {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-04", RuleName: "区域未在项目设置登记", Severity: "warning",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 所属区域 [%s] 未在项目设置中登记", d.Hostname, d.Region),
				FixAction: "project_settings", FixLabel: "项目设置",
			})
		}

		// R-15: Isolated device or single service uplink
		if totalLinkCount[d.ID] == 0 {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-15", RuleName: "孤立设备或单上联", Severity: "info",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 当前没有任何物理连线", d.Hostname),
				FixAction: "manual", FixLabel: "人工确认",
			})
		} else if serviceLinkCount[d.ID] == 1 && d.Category != "Server" && d.Category != "Storage" {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-15", RuleName: "孤立设备或单上联", Severity: "info",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("网络设备 [%s] 仅存在 1 条非管理连线，缺少链路冗余", d.Hostname),
				FixAction: "manual", FixLabel: "人工确认",
			})
		}

		// R-17: Device ready but not placed on topology canvas
		if !d.OnCanvas && d.ChassisReady {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-17", RuleName: "设备未入画布", Severity: "info",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 尚未放入拓扑画布", d.Hostname),
				FixAction: "place_canvas", FixLabel: "放入画布",
			})
		}

		// R-18: Hostname naming convention regex
		if hostRegex != nil && !hostRegex.MatchString(d.Hostname) {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-18", RuleName: "命名不符合规范", Severity: "info",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备名称 [%s] 不符合项目命名正则 (%s)", d.Hostname, settings.HostnameRegex),
				FixAction: "edit_device", FixLabel: "修改名称",
			})
		}

		// R-19: Port exhaustion
		if d.TotalPorts > 0 && d.UsedPorts >= d.TotalPorts {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-19", RuleName: "端口耗尽", Severity: "info",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 全部 %d 个端口已占满", d.Hostname, d.TotalPorts),
				FixAction: "manual", FixLabel: "人工确认",
			})
		}

		// R-20 (C8): Missing out-of-band management link
		if d.Status != "retired" && mgmtLinkCount[d.ID] == 0 {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-20", RuleName: "未接入带外管理", Severity: "info",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 尚未规划带外管理 (mgmt) 物理连线", d.Hostname),
				FixAction: "manual", FixLabel: "人工确认",
			})
		}
	}

	// Check link-level rules
	for _, l := range links {
		linkLabel := fmt.Sprintf("%s(%s) ↔ %s(%s)", l.SrcHostname, l.SrcPortName, l.DstHostname, l.DstPortName)

		// R-05: Missing cable length
		if l.CableLength == nil {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-05", RuleName: "线缆长度未填", Severity: "warning",
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   fmt.Sprintf("连线 [%s] 未填写线缆长度", linkLabel),
				FixAction: "batch_length", FixLabel: "批量改长度",
			})
		}

		// R-06: Unknown space classification
		if l.SpaceType == "unknown" {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-06", RuleName: "空间分类待定", Severity: "warning",
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   fmt.Sprintf("连线 [%s] 因两端设备机房/机柜信息缺失导致空间分类待定", linkLabel),
				FixAction: "edit_device", FixLabel: "补设备位置",
			})
		}

		// R-07: Cross-room short-reach media
		if l.MediaWarning != "" {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-07", RuleName: "跨机房短距介质", Severity: "warning",
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   fmt.Sprintf("连线 [%s]：%s", linkLabel, l.MediaWarning),
				FixAction: "edit_link", FixLabel: "调整介质",
			})
		}

		// R-10: Optical port missing optic model
		if (l.PartCategory == "optic_fiber" || l.PartCategory == "copper_module") &&
			((!strings.EqualFold(l.SrcConnector, "RJ45") && strings.TrimSpace(l.SrcOpticType) == "") ||
				(!strings.EqualFold(l.DstConnector, "RJ45") && strings.TrimSpace(l.DstOpticType) == "")) {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-10", RuleName: "光口链路未填模块型号", Severity: "warning",
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   fmt.Sprintf("连线 [%s] 光口未填写模块型号，该端模块不会计入 BOM 统计", linkLabel),
				FixAction: "edit_link", FixLabel: "补全模块",
			})
		}

		// R-08 & R-09: Media & endpoint compatibility validation
		valRes := ValidateLinkMedia(LinkMediaContext{
			SrcHostname:       l.SrcHostname,
			SrcPortName:       l.SrcPortName,
			SrcConnector:      l.SrcConnector,
			SrcPortRate:       l.SrcPortRate,
			SrcSupportedRates: l.SrcSupportedRates,
			DstHostname:       l.DstHostname,
			DstPortName:       l.DstPortName,
			DstConnector:      l.DstConnector,
			DstPortRate:       l.DstPortRate,
			DstSupportedRates: l.DstSupportedRates,
			PartCategory:      l.PartCategory,
			SrcOpticType:      l.SrcOpticType,
			DstOpticType:      l.DstOpticType,
			FiberType:         l.FiberType,
			SpaceType:         l.SpaceType,
		}, opticMap, fiberMap)

		for _, errMsg := range valRes.Errors {
			ruleID := "R-08"
			ruleName := "模块、光纤、连接器不一致"
			if strings.Contains(errMsg, "互通") || strings.Contains(errMsg, "BiDi") || strings.Contains(errMsg, "速率") {
				ruleID = "R-09"
				ruleName = "两端模块或速率不匹配"
			}
			addIssue(model.HealthCheckIssue{
				RuleID: ruleID, RuleName: ruleName, Severity: "error",
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   fmt.Sprintf("连线 [%s]：%s", linkLabel, errMsg),
				FixAction: "edit_link", FixLabel: "编辑连线",
			})
		}

		if !strings.EqualFold(l.SrcPortRate, l.DstPortRate) && l.SrcPortRate != "" && l.DstPortRate != "" {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-09", RuleName: "两端模块或速率不匹配", Severity: "error",
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   fmt.Sprintf("连线 [%s] 两端当前速率不一致 (%s ↔ %s)", linkLabel, l.SrcPortRate, l.DstPortRate),
				FixAction: "edit_link", FixLabel: "编辑连线",
			})
		}

		if len(valRes.UnknownOptics) > 0 {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-08", RuleName: "模块特性未知未校验", Severity: "info",
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   fmt.Sprintf("连线 [%s] 包含自定义/未知模块型号 (%s)，模块特性未在字典中登记", linkLabel, strings.Join(valRes.UnknownOptics, ", ")),
				FixAction: "manual", FixLabel: "人工确认",
			})
		}
	}

	// Keep unused racks check hook cleanly acknowledged
	_ = racks

	summary.Passed = summary.ErrorCount == 0
	return summary
}
