package service

import (
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

// HealthService implements A1 pre-delivery design health checks across devices, racks, links, and media consistency.
type HealthService struct {
	projMgr    *database.ProjectDBManager
	devCenter  *DeviceCenterService
	projSvc    *ProjectService
	devSvc     *DeviceService
	linkSvc    *LinkService
	rackSvc    *RackService
	networkSvc *NetworkService
}

func (s *HealthService) SetNetworkService(n *NetworkService) {
	s.networkSvc = n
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
	// Materialize missing cabinets before devices calculate their live U conflicts.
	racks, err := s.rackSvc.ListRacks(projectID)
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
	var opticMap map[string]model.OpticModuleDict
	var fiberMap map[string]model.FiberTypeDict
	if s.devCenter != nil {
		var dictErr error
		opticMap, fiberMap, dictErr = s.devCenter.GetMediaDicts()
		if dictErr != nil {
			return nil, fmt.Errorf("加载光模块与光纤字典失败，无法完成一致性自检: %w", dictErr)
		}
	}

	summary := EvaluateHealthCheck(settings, devices, links, racks, opticMap, fiberMap)
	if s.networkSvc != nil {
		snap, nerr := s.networkSvc.GetProjectNetworkSnapshot(projectID)
		if nerr != nil {
			return nil, fmt.Errorf("读取网络快照失败: %w", nerr)
		}
		if snap != nil && snap.HasL2L3Data {
			var vlanIDs []string
			for _, v := range snap.VLANs {
				if v.DeviceCount > 1 {
					vlanIDs = append(vlanIDs, v.ID)
				}
			}
			traceMap, err := s.networkSvc.TraceVLANsBatch(projectID, vlanIDs)
			if err != nil {
				return nil, fmt.Errorf("VLAN 批量追踪失败: %w", err)
			}
			traces := make([]*model.VLANTraceResult, 0, len(vlanIDs))
			for _, vlanID := range vlanIDs {
				traces = append(traces, traceMap[vlanID])
			}
			EvaluateNetworkHealth(summary, settings, devices, links, snap, traces)
			summary.Passed = summary.ErrorCount == 0
		}
	}
	return summary, nil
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

	// Track complete R-09 causes by issue identity. A substring is not evidence
	// that a separate cause has already been recorded.
	r09Causes := make(map[int]map[string]struct{})
	addIssue := func(issue model.HealthCheckIssue) {
		if disabled[issue.RuleID] {
			return
		}
		if issue.RuleID == "R-09" {
			for i := range summary.Issues {
				previous := &summary.Issues[i]
				if previous.RuleID == issue.RuleID && previous.ObjectID == issue.ObjectID && previous.ObjectName == issue.ObjectName && previous.ObjectType == issue.ObjectType && previous.Severity == issue.Severity {
					if _, exists := r09Causes[i][issue.Message]; !exists {
						r09Causes[i][issue.Message] = struct{}{}
						previous.Message += "；" + issue.Message
					}
					return
				}
			}
		}
		switch issue.Severity {
		case "error":
			summary.ErrorCount++
		case "warning":
			summary.WarningCount++
		default:
			summary.InfoCount++
		}
		if issue.RuleID == "R-09" {
			r09Causes[len(summary.Issues)] = map[string]struct{}{issue.Message: {}}
		}
		summary.Issues = append(summary.Issues, issue)
	}

	// Build room/region registry sets from project settings (R-04)
	regSet := make(map[string]bool)
	roomSet := make(map[string]bool)
	roomRegions := make(map[string]map[string]bool)
	if settings != nil {
		for _, r := range settings.Regions {
			if strings.TrimSpace(r) != "" {
				regSet[strings.TrimSpace(r)] = true
			}
		}
		for _, rm := range settings.Rooms {
			if strings.TrimSpace(rm.Name) != "" {
				name := strings.TrimSpace(rm.Name)
				roomSet[name] = true
				if roomRegions[name] == nil {
					roomRegions[name] = make(map[string]bool)
				}
				region := strings.TrimSpace(rm.Region)
				roomRegions[name][region] = true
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
		if l.SrcDeviceID == l.DstDeviceID {
			continue
		}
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
		if len(roomSet) > 0 && strings.TrimSpace(d.Room) != "" && !roomRegions[strings.TrimSpace(d.Room)][NormalizeRegion(d.Region)] && !roomRegions[strings.TrimSpace(d.Room)][""] {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-04", RuleName: "机房未在项目设置登记", Severity: "warning",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 所在区域/机房 [%s/%s] 未在项目设置中登记，可能存在拼写或区域归属差异", d.Hostname, NormalizeRegion(d.Region), d.Room),
				FixAction: "project_settings", FixLabel: "项目设置",
			})
		}
		if len(regSet) > 0 && strings.TrimSpace(d.Region) != "" && d.Region != "默认区域" && !regSet[strings.TrimSpace(d.Region)] {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-04", RuleName: "区域未在项目设置登记", Severity: "warning",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 所属区域 [%s] 未在项目设置中登记", d.Hostname, d.Region),
				FixAction: "project_settings", FixLabel: "项目设置",
			})
		}

		// R-15: Isolated device or single service uplink (skip passive rack accessories)
		if d.Category != "Accessory" {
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
		}

		// R-17: Device ready but not placed on topology canvas (skip passive rack accessories)
		if d.Category != "Accessory" && !d.OnCanvas && d.ChassisReady {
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
		if d.Category != "Accessory" && d.TotalPorts > 0 && d.UsedPorts >= d.TotalPorts {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-19", RuleName: "端口耗尽", Severity: "info",
				ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
				Message:   fmt.Sprintf("设备 [%s] 全部 %d 个端口已占满", d.Hostname, d.TotalPorts),
				FixAction: "manual", FixLabel: "人工确认",
			})
		}

		// R-20 (C8): Missing out-of-band management link
		if d.Category != "Accessory" && d.Status != "retired" && mgmtLinkCount[d.ID] == 0 {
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
				FixAction: "filter_missing_length", FixLabel: "查看缺线长",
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
		mediaContext := LinkMediaContext{
			SrcInterfaceSpecCode: l.SrcInterfaceSpecCode,
			DstInterfaceSpecCode: l.DstInterfaceSpecCode,
			SrcPortRole:          l.SrcPortRole,
			DstPortRole:          l.DstPortRole,
			SrcHostname:          l.SrcHostname,
			SrcPortName:          l.SrcPortName,
			SrcConnector:         l.SrcConnector,
			SrcPortRate:          l.SrcPortRate,
			SrcSupportedRates:    l.SrcSupportedRates,
			DstHostname:          l.DstHostname,
			DstPortName:          l.DstPortName,
			DstConnector:         l.DstConnector,
			DstPortRate:          l.DstPortRate,
			DstSupportedRates:    l.DstSupportedRates,
			PartCategory:         l.PartCategory,
			SrcOpticType:         l.SrcOpticType,
			DstOpticType:         l.DstOpticType,
			FiberType:            l.FiberType,
			SpaceType:            l.SpaceType,
		}
		valRes := ValidateLinkMedia(mediaContext, opticMap, fiberMap)
		confirmed, confirmationErr := MatchesLinkMediaConfirmation(l.MediaConfirmation, l, mediaContext, valRes, opticMap, fiberMap)
		if confirmationErr != nil {
			confirmed = false
			addIssue(model.HealthCheckIssue{
				RuleID: "R-08", RuleName: "人工确认证据无法核验", Severity: "error",
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   fmt.Sprintf("连线 [%s] 人工确认证据核验失败：%v", linkLabel, confirmationErr),
				FixAction: "edit_link", FixLabel: "重新确认介质",
			})
		}
		for _, errMsg := range valRes.Errors {
			ruleID := "R-08"
			ruleName := "模块、光纤、连接器不一致"
			if strings.Contains(errMsg, "互通") || strings.Contains(errMsg, "BiDi") || strings.Contains(errMsg, "速率") {
				ruleID = "R-09"
				ruleName = "两端模块或速率不匹配"
			}
			sev := "error"
			msg := fmt.Sprintf("连线 [%s]：%s", linkLabel, errMsg)
			// Only server-stored evidence for the complete current endpoint, dictionary,
			// and validation snapshot can downgrade errors. Remarks are explanatory text.
			if confirmed {
				sev = "info"
				msg = fmt.Sprintf("连线 [%s]：[已人工确认] %s", linkLabel, errMsg)
			}
			addIssue(model.HealthCheckIssue{
				RuleID: ruleID, RuleName: ruleName, Severity: sev,
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   msg,
				FixAction: "edit_link", FixLabel: "编辑连线",
			})
		}

		srcRate, dstRate := strings.TrimSpace(l.SrcPortRate), strings.TrimSpace(l.DstPortRate)
		if !strings.EqualFold(srcRate, dstRate) && srcRate != "" && dstRate != "" {
			severity, prefix := "error", ""
			if confirmed {
				severity, prefix = "info", "[已人工确认] "
			}
			addIssue(model.HealthCheckIssue{
				RuleID: "R-09", RuleName: "两端模块或速率不匹配", Severity: severity,
				ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
				Message:   prefix + fmt.Sprintf("连线 [%s] 两端当前速率不一致 (%s ↔ %s)", linkLabel, srcRate, dstRate),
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

		// R-21 (B4): Non-standard or over-limit DAC/AOC/Stack finished cable lengths
		if l.CableLength != nil && (l.PartCategory == "dac" || l.PartCategory == "aoc" || l.PartCategory == "stack_cable") {
			var stdMap map[string][]float64
			if settings != nil {
				stdMap = settings.StandardCableLengths
			}
			roundedVal, isStd, exceedsMax := NormalizeStandardCableLength(l.PartCategory, *l.CableLength, stdMap)
			if exceedsMax {
				addIssue(model.HealthCheckIssue{
					RuleID: "R-21", RuleName: "成品线缆超出常规最大长度", Severity: "warning",
					ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
					Message:   fmt.Sprintf("连线 [%s] 使用 %s 成品线缆，规划长度 %.1fm 超出常规成品规格上限，建议改用光模块+光纤", linkLabel, l.PartCategory, *l.CableLength),
					FixAction: "edit_link", FixLabel: "调整介质",
				})
			} else if !isStd {
				addIssue(model.HealthCheckIssue{
					RuleID: "R-21", RuleName: "成品线缆非标长度提示", Severity: "info",
					ObjectType: "link", ObjectID: l.ID, ObjectName: linkLabel,
					Message:   fmt.Sprintf("连线 [%s] 使用 %s 成品线缆，规划长度 %.1fm 非标准采购规格，建议向上选用 %gm 成品线缆", linkLabel, l.PartCategory, *l.CableLength, roundedVal),
					FixAction: "edit_link", FixLabel: "调整长度",
				})
			}
		}
	}

	// B5: M-LAG / Stack / Eth-Trunk aggregation integrity rules (R-11 ~ R-14)
	evaluateHAClusterAndLAGHealth(devices, links, addIssue)

	// B6: Management IP duplicate & subnet consistency check (R-16)
	evaluateMgmtIPHealth(settings, devices, addIssue)

	// Cabinet overloads are delivery-blocking and participate in Passed.
	for _, rack := range racks {
		name := fmt.Sprintf("%s/%s/%s", NormalizeRegion(rack.Region), rack.Room, rack.Cabinet)
		if rack.MaxPowerW > 0 && rack.TotalPowerW > rack.MaxPowerW {
			addIssue(model.HealthCheckIssue{RuleID: "R-22", RuleName: "机柜功耗超限", Severity: "error", ObjectType: "cabinet", ObjectID: rack.ID, ObjectName: name, Message: fmt.Sprintf("机柜 [%s] 总功耗 %gW 超出额定 %gW", name, rack.TotalPowerW, rack.MaxPowerW), FixAction: "open_racks", FixLabel: "机柜立面图"})
		}
		if rack.MaxWeightKg > 0 && rack.TotalWeightKg > rack.MaxWeightKg {
			addIssue(model.HealthCheckIssue{RuleID: "R-23", RuleName: "机柜承重超限", Severity: "error", ObjectType: "cabinet", ObjectID: rack.ID, ObjectName: name, Message: fmt.Sprintf("机柜 [%s] 总重量 %gkg 超出额定 %gkg", name, rack.TotalWeightKg, rack.MaxWeightKg), FixAction: "open_racks", FixLabel: "机柜立面图"})
		}
	}

	summary.Passed = summary.ErrorCount == 0
	return summary
}

func evaluateHAClusterAndLAGHealth(
	devices []model.ProjectDevice,
	links []model.ProjectLink,
	addIssue func(model.HealthCheckIssue),
) {
	devName := make(map[string]string, len(devices))
	for _, d := range devices {
		devName[d.ID] = d.Hostname
	}

	type pairStats struct {
		a, b       string
		peerLinks  int
		dadLinks   int
		stackLinks int
	}
	pairs := make(map[string]*pairStats)
	haParent := make(map[string]string)
	stackParent := make(map[string]string)
	stackDegree := make(map[string]int)
	var component func(map[string]string, string) string
	component = func(parent map[string]string, id string) string {
		if parent[id] == "" {
			parent[id] = id
		}
		if parent[id] != id {
			parent[id] = component(parent, parent[id])
		}
		return parent[id]
	}
	join := func(parent map[string]string, a, b string) {
		parent[component(parent, a)] = component(parent, b)
	}

	getPair := func(id1, id2 string) *pairStats {
		a, b := canonicalPair(id1, id2)
		k := a + "::" + b
		st, ok := pairs[k]
		if !ok {
			st = &pairStats{a: a, b: b}
			pairs[k] = st
		}
		return st
	}

	type lagKey struct {
		devID string
		group string
	}
	type lagMember struct {
		peerID   string
		peerName string
		portRate string
		linkID   string
	}
	lagMembers := make(map[lagKey][]lagMember)

	for _, l := range links {
		if l.SrcDeviceID != "" && l.DstDeviceID != "" && l.SrcDeviceID != l.DstDeviceID {
			ps := getPair(l.SrcDeviceID, l.DstDeviceID)
			switch l.LinkUsage {
			case "peer-link":
				ps.peerLinks++
				join(haParent, ps.a, ps.b)
			case "dad":
				ps.dadLinks++
			case "stack-link":
				ps.stackLinks++
				join(haParent, ps.a, ps.b)
				join(stackParent, ps.a, ps.b)
				stackDegree[ps.a]++
				stackDegree[ps.b]++
			}
		}

		grp := strings.TrimSpace(l.LinkGroup)
		if grp != "" && l.SrcDeviceID != "" && l.DstDeviceID != "" {
			kSrc := lagKey{devID: l.SrcDeviceID, group: strings.ToLower(grp)}
			lagMembers[kSrc] = append(lagMembers[kSrc], lagMember{
				peerID: l.DstDeviceID, peerName: l.DstHostname, portRate: l.SrcPortRate, linkID: l.ID,
			})
			if l.DstDeviceID != l.SrcDeviceID {
				kDst := lagKey{devID: l.DstDeviceID, group: strings.ToLower(grp)}
				lagMembers[kDst] = append(lagMembers[kDst], lagMember{
					peerID: l.SrcDeviceID, peerName: l.SrcHostname, portRate: l.DstPortRate, linkID: l.ID,
				})
			}
		}
	}

	var pairKeys []string
	for k := range pairs {
		pairKeys = append(pairKeys, k)
	}
	sort.Strings(pairKeys)
	stackRedundant := make(map[string]bool)
	for id := range stackParent {
		stackRedundant[component(stackParent, id)] = true
	}
	for id, degree := range stackDegree {
		if degree < 2 {
			stackRedundant[component(stackParent, id)] = false
		}
	}

	for _, k := range pairKeys {
		ps := pairs[k]
		pairLabel := fmt.Sprintf("%s ↔ %s", emptyFallback(devName[ps.a], ps.a), emptyFallback(devName[ps.b], ps.b))
		// R-11: M-LAG peer-link without DAD
		if ps.peerLinks > 0 && ps.dadLinks == 0 {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-11", RuleName: "M-LAG缺少双主检测(DAD)", Severity: "warning",
				ObjectType: "device", ObjectID: ps.a, ObjectName: pairLabel,
				Message:   fmt.Sprintf("设备对 [%s] 已规划 %d 条 peer-link，但缺少双主检测 (dad) 心跳链路", pairLabel, ps.peerLinks),
				FixAction: "manual", FixLabel: "人工确认",
			})
		}
		// R-12: DAD without peer-link
		if ps.dadLinks > 0 && ps.peerLinks == 0 {
			addIssue(model.HealthCheckIssue{
				RuleID: "R-12", RuleName: "DAD孤立缺少peer-link", Severity: "warning",
				ObjectType: "device", ObjectID: ps.a, ObjectName: pairLabel,
				Message:   fmt.Sprintf("设备对 [%s] 已规划双主检测 (dad) 链路，但未找到对应的 peer-link 主控链路", pairLabel),
				FixAction: "manual", FixLabel: "人工确认",
			})
		}
		// R-13: A stack component is redundant only when every node has degree >= 2.
		if ps.stackLinks > 0 && !stackRedundant[component(stackParent, ps.a)] {
			message := fmt.Sprintf("设备对 [%s] 已规划 %d 条 stack-link，但所在堆叠连通分量存在堆叠度不足 2 的节点，建议补齐冗余堆叠链路", pairLabel, ps.stackLinks)
			if ps.stackLinks == 1 {
				message = fmt.Sprintf("设备对 [%s] 仅规划了 1 条 stack-link，建议至少配置 2 条交叉堆叠链路以保证可靠性", pairLabel)
			}
			addIssue(model.HealthCheckIssue{
				RuleID: "R-13", RuleName: "堆叠链路单链路无冗余", Severity: "warning",
				ObjectType: "device", ObjectID: ps.a, ObjectName: pairLabel,
				Message:   message,
				FixAction: "manual", FixLabel: "人工确认",
			})
		}
	}

	// R-14: Eth-Trunk / logical group rate and peer consistency
	var lagKeys []lagKey
	for k := range lagMembers {
		lagKeys = append(lagKeys, k)
	}
	sort.Slice(lagKeys, func(i, j int) bool {
		if lagKeys[i].devID != lagKeys[j].devID {
			return lagKeys[i].devID < lagKeys[j].devID
		}
		return lagKeys[i].group < lagKeys[j].group
	})

	for _, lk := range lagKeys {
		members := lagMembers[lk]
		if len(members) < 2 {
			continue
		}
		rateSet := make(map[string]bool)
		peerIDs := make([]string, 0, 2)
		peerSet := make(map[string]bool)
		for _, m := range members {
			if strings.TrimSpace(m.portRate) != "" {
				rateSet[strings.ToUpper(strings.TrimSpace(m.portRate))] = true
			}
			if !peerSet[m.peerID] {
				peerSet[m.peerID] = true
				peerIDs = append(peerIDs, m.peerID)
			}
		}
		host := emptyFallback(devName[lk.devID], lk.devID)
		objLabel := fmt.Sprintf("%s [%s]", host, lk.group)

		if len(rateSet) > 1 {
			var rates []string
			for r := range rateSet {
				rates = append(rates, r)
			}
			sort.Strings(rates)
			addIssue(model.HealthCheckIssue{
				RuleID: "R-14", RuleName: "聚合组成员速率不一致", Severity: "warning",
				ObjectType: "device", ObjectID: lk.devID, ObjectName: objLabel,
				Message:   fmt.Sprintf("设备 [%s] 逻辑聚合组 [%s] 包含不同速率的成员端口 (%s)，实际运行可能受限于最小速率或无法加入聚合", host, lk.group, strings.Join(rates, " / ")),
				FixAction: "edit_link", FixLabel: "核查速率",
			})
		}

		// Multiple peers are valid when all belong to one HA/stack component.
		peerAnomaly := false
		for _, peerID := range peerIDs[1:] {
			if component(haParent, peerID) != component(haParent, peerIDs[0]) {
				peerAnomaly = true
			}
		}
		if peerAnomaly {
			var pNames []string
			for _, pid := range peerIDs {
				pNames = append(pNames, emptyFallback(devName[pid], pid))
			}
			addIssue(model.HealthCheckIssue{
				RuleID: "R-14", RuleName: "聚合组对端设备不一致", Severity: "warning",
				ObjectType: "device", ObjectID: lk.devID, ObjectName: objLabel,
				Message:   fmt.Sprintf("设备 [%s] 聚合组 [%s] 成员连接了多个对端设备 (%s) 且对端未配置 peer-link/stack-link，可能存在聚合号错填", host, lk.group, strings.Join(pNames, "、")),
				FixAction: "edit_link", FixLabel: "核查聚合组",
			})
		}
	}
}

// parseManualConfirmedNotes extracts the error texts recorded after each "[人工确认]" marker in a
// link remark. Force-saved links store the exact validation error(s) after the marker (see
// CreateLinks/UpdateLink), so manual confirmation can be bound to those specific errors.
func parseManualConfirmedNotes(remark string) []string {
	const marker = "[人工确认]"
	var notes []string
	rest := remark
	for {
		idx := strings.Index(rest, marker)
		if idx < 0 {
			break
		}
		rest = rest[idx+len(marker):]
		end := len(rest)
		if p := strings.Index(rest, " | "); p >= 0 {
			end = p
		}
		if q := strings.Index(rest, marker); q >= 0 && q < end {
			end = q
		}
		seg := strings.TrimSpace(rest[:end])
		if seg != "" {
			notes = append(notes, seg)
		}
		if end >= len(rest) {
			break
		}
		rest = rest[end:]
	}
	return notes
}

// appendManualConfirmation preserves existing user notes; a bare legacy marker stays unbound.
func appendManualConfirmation(remark string, errors []string) string {
	if len(errors) == 0 || strings.Contains(remark, "[人工确认]") {
		return remark
	}
	if remark != "" {
		remark += " | "
	}
	return remark + "[人工确认] " + strings.Join(errors, "；")
}

// matchManualConfirm compares complete recorded error tokens, never short legacy substrings.
func matchManualConfirm(notes []string, errMsg string) bool {
	for _, n := range notes {
		for _, token := range strings.Split(n, "；") {
			if strings.TrimSpace(token) == strings.TrimSpace(errMsg) && strings.TrimSpace(errMsg) != "" {
				return true
			}
		}
	}
	return false
}

func evaluateMgmtIPHealth(
	settings *model.ProjectSettings,
	devices []model.ProjectDevice,
	addIssue func(model.HealthCheckIssue),
) {
	ipOwners := make(map[string][]model.ProjectDevice)
	var subnetPfx netip.Prefix
	hasSubnet := false
	if settings != nil && strings.TrimSpace(settings.MgmtSubnetCIDR) != "" {
		if pfx, err := netip.ParsePrefix(strings.TrimSpace(settings.MgmtSubnetCIDR)); err == nil {
			subnetPfx = pfx.Masked()
			hasSubnet = true
		}
	}

	for _, d := range devices {
		if d.Status == "retired" {
			continue
		}
		rawIP := strings.TrimSpace(d.MgmtIP)
		if rawIP == "" {
			continue
		}
		ipOnly := stripCIDRSuffix(rawIP)
		addr, err := netip.ParseAddr(ipOnly)
		if err != nil {
			continue
		}
		addr = addr.Unmap()
		ipOnly = addr.String()
		ipOwners[ipOnly] = append(ipOwners[ipOnly], d)

		if hasSubnet {
			if !subnetPfx.Contains(addr) {
				addIssue(model.HealthCheckIssue{
					RuleID: "R-16", RuleName: "管理IP不在预设网段内", Severity: "info",
					ObjectType: "device", ObjectID: d.ID, ObjectName: d.Hostname,
					Message:   fmt.Sprintf("设备 [%s] 管理 IP (%s) 不在项目预设管理网段 %s 范围内", d.Hostname, d.MgmtIP, subnetPfx.String()),
					FixAction: "edit_device", FixLabel: "核查管理IP",
				})
			}
		}
	}

	var dupIPs []string
	for ip, owners := range ipOwners {
		if len(owners) > 1 {
			dupIPs = append(dupIPs, ip)
		}
	}
	sort.Strings(dupIPs)
	for _, ip := range dupIPs {
		owners := ipOwners[ip]
		var hosts []string
		for _, o := range owners {
			hosts = append(hosts, o.Hostname)
		}
		addIssue(model.HealthCheckIssue{
			RuleID: "R-16", RuleName: "管理 IP 冲突重复", Severity: "warning",
			ObjectType: "device", ObjectID: owners[0].ID, ObjectName: owners[0].Hostname,
			Message:   fmt.Sprintf("管理 IP [%s] 被多台设备重复使用 (%s)", ip, strings.Join(hosts, "、")),
			FixAction: "edit_device", FixLabel: "修改管理IP",
		})
	}
}
