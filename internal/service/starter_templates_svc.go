package service

import (
	"errors"
	"fmt"
	"strings"

	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// StarterTemplateService provides ready-to-use engineering starter topology templates (C7).
type StarterTemplateService struct {
	projSvc   *ProjectService
	devSvc    *DeviceService
	linkSvc   *LinkService
	devCenter *DeviceCenterService
}

func NewStarterTemplateService(projSvc *ProjectService, devSvc *DeviceService, linkSvc *LinkService, devCenter *DeviceCenterService) *StarterTemplateService {
	return &StarterTemplateService{
		projSvc:   projSvc,
		devSvc:    devSvc,
		linkSvc:   linkSvc,
		devCenter: devCenter,
	}
}

// ListStarterTemplates returns the catalog of curated C7 starter topologies.
func (s *StarterTemplateService) ListStarterTemplates() []model.StarterTemplateInfo {
	return []model.StarterTemplateInfo{
		{
			ID:          "campus_mlag",
			Name:        "三层园区核心-汇聚-接入（含双机堆叠/防火墙）",
			Tags:        []string{"园区网", "M-LAG双活", "三层架构"},
			Description: "包含双核心框式交换机、双出口防火墙、两台汇聚交换机及两台接入交换机，预设合理机柜 U 位、万兆/100G 光链路上联、Peer-Link/DAD 及管理网规划，开箱即用。",
			DeviceCount: 8,
			LinkCount:   9,
		},
		{
			ID:          "dc_spine_leaf",
			Name:        "数据中心 Spine-Leaf 无阻塞双上联架构",
			Tags:        []string{"数据中心", "Spine-Leaf", "100G"},
			Description: "2 台 Spine 脊交换机 + 4 台 Leaf 叶交换机 + 2 台业务服务器，全互联 100G QSFP28 光链路，服务器经千兆 RJ45 电模块与 Cat6 铜缆接入，适合数据中心快速起步。",
			DeviceCount: 8,
			LinkCount:   10,
		},
		{
			ID:          "smb_stack",
			Name:        "分支机构/中小型办公网关+汇聚+接入拓扑",
			Tags:        []string{"中小型园区", "快速起步"},
			Description: "包含 1 台出口防火墙、1 台汇聚交换机、2 台 24 口千兆接入交换机及 1 台业务服务器，结构紧凑清晰。",
			DeviceCount: 5,
			LinkCount:   4,
		},
	}
}

type starterDeviceSpec struct {
	hostname string
	tplID    string
	tier     string
	role     string
	mgmtIP   string
	cabinet  string
	uStart   int
	posX     float64
	posY     float64
	cards    []SlotCardConfigInput
}

// Shared infrastructure demonstrates overlapping subnet tags, while storage and
// office access devices remain easy to isolate in the starter topology.
func starterDeviceTags(starterID, hostname string) []string {
	switch starterID {
	case "dc_spine_leaf":
		if strings.HasPrefix(hostname, "SPINE-") {
			return []string{"生产网", "存储网", "管理网"}
		}
		if hostname == "LEAF-03" || hostname == "LEAF-04" {
			return []string{"存储网", "管理网"}
		}
		return []string{"生产网", "管理网"}
	case "campus_mlag":
		if strings.HasPrefix(hostname, "CORE-") || strings.HasPrefix(hostname, "EGW-") {
			return []string{"办公网", "生产网", "管理网"}
		}
		return []string{"办公网", "管理网"}
	default:
		return []string{"办公网", "管理网"}
	}
}

type starterLinkSpec struct {
	srcHost  string
	srcPort  string
	dstHost  string
	dstPort  string
	srcOptic string
	dstOptic string
	fiber    string
	partCat  string
	usage    string
	group    string
	lengthM  float64
}

// CreateProjectFromStarter initializes a new project populated with devices, U slots, and physical links from a C7 starter template.
func (s *StarterTemplateService) CreateProjectFromStarter(starterID string, req *model.ProjectRegistry) (result *model.ProjectRegistry, resultErr error) {
	if req == nil {
		req = &model.ProjectRegistry{}
	}
	starterID = strings.TrimSpace(starterID)
	var chosen *model.StarterTemplateInfo
	for _, st := range s.ListStarterTemplates() {
		if st.ID == starterID {
			copySt := st
			chosen = &copySt
			break
		}
	}
	if chosen == nil {
		return nil, fmt.Errorf("未找到指定的示例工程模板: %s", starterID)
	}

	if strings.TrimSpace(req.Name) == "" {
		req.Name = chosen.Name
	}
	if strings.TrimSpace(req.Description) == "" {
		req.Description = chosen.Description
	}
	proj, err := s.projSvc.CreateProject(req)
	if err != nil {
		return nil, err
	}
	rollbackOnErr := true
	defer func() {
		if rollbackOnErr && proj != nil {
			if cleanupErr := s.projSvc.deleteProject(proj.ID, false); cleanupErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("清理未完成示例工程 %s 失败，请保留工程并重试清理: %w", proj.ID, cleanupErr))
			}
		}
	}()

	region := "核心办公区"
	room := "1F-中心机房"
	mgmtCIDR := "10.250.0.0/24"
	var devSpecs []starterDeviceSpec
	var linkSpecs []starterLinkSpec

	coreCards := []SlotCardConfigInput{
		{SlotNo: "1", CardTemplateID: "builtin_card_48x_sfp_plus"},
		{SlotNo: "2", CardTemplateID: "builtin_card_36c_qsfp28"},
	}

	switch starterID {
	case "campus_mlag":
		devSpecs = []starterDeviceSpec{
			{hostname: "EGW-FW-01", tplID: "builtin_fw_8ge_4x", tier: "出口层", role: "主出口防火墙", mgmtIP: "10.250.0.11", cabinet: "A01", uStart: 38, posX: 280, posY: 60},
			{hostname: "EGW-FW-02", tplID: "builtin_fw_8ge_4x", tier: "出口层", role: "备出口防火墙", mgmtIP: "10.250.0.12", cabinet: "A02", uStart: 38, posX: 600, posY: 60},
			{hostname: "CORE-SW-01", tplID: "builtin_chassis_4slot", tier: "核心层", role: "核心交换机01", mgmtIP: "10.250.0.21", cabinet: "A01", uStart: 20, posX: 280, posY: 230, cards: coreCards},
			{hostname: "CORE-SW-02", tplID: "builtin_chassis_4slot", tier: "核心层", role: "核心交换机02", mgmtIP: "10.250.0.22", cabinet: "A02", uStart: 20, posX: 600, posY: 230, cards: coreCards},
			{hostname: "AGG-SW-01", tplID: "builtin_sw_48ge_4x", tier: "汇聚层", role: "办公汇聚01", mgmtIP: "10.250.0.31", cabinet: "A01", uStart: 14, posX: 220, posY: 420},
			{hostname: "AGG-SW-02", tplID: "builtin_sw_48ge_4x", tier: "汇聚层", role: "办公汇聚02", mgmtIP: "10.250.0.32", cabinet: "A02", uStart: 14, posX: 660, posY: 420},
			{hostname: "ACC-SW-01", tplID: "builtin_sw_24ge_4x", tier: "接入层", role: "2F办公接入", mgmtIP: "10.250.0.41", cabinet: "A01", uStart: 10, posX: 220, posY: 590},
			{hostname: "ACC-SW-02", tplID: "builtin_sw_24ge_4x", tier: "接入层", role: "3F办公接入", mgmtIP: "10.250.0.42", cabinet: "A02", uStart: 10, posX: 660, posY: 590},
		}
		linkSpecs = []starterLinkSpec{
			{srcHost: "EGW-FW-01", srcPort: "10GE1/0/1", dstHost: "CORE-SW-01", dstPort: "10GE1/0/1", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "normal", group: "Po-EGW-1", lengthM: 5},
			{srcHost: "EGW-FW-02", srcPort: "10GE1/0/1", dstHost: "CORE-SW-02", dstPort: "10GE1/0/1", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "normal", group: "Po-EGW-2", lengthM: 5},
			{srcHost: "CORE-SW-01", srcPort: "100GE2/0/1", dstHost: "CORE-SW-02", dstPort: "100GE2/0/1", srcOptic: "100G-QSFP28-SR4 (MPO多模)", dstOptic: "100G-QSFP28-SR4 (MPO多模)", fiber: "MPO-MPO OM4多模光纤(8/12芯)", partCat: "optic_fiber", usage: "peer-link", group: "M-LAG-Peer", lengthM: 5},
			{srcHost: "CORE-SW-01", srcPort: "10GE1/0/2", dstHost: "CORE-SW-02", dstPort: "10GE1/0/2", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "dad", group: "M-LAG-DAD", lengthM: 5},
			{srcHost: "CORE-SW-01", srcPort: "10GE1/0/3", dstHost: "AGG-SW-01", dstPort: "10GE1/0/1", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "normal", group: "Po-AGG-1", lengthM: 3},
			{srcHost: "CORE-SW-02", srcPort: "10GE1/0/3", dstHost: "AGG-SW-02", dstPort: "10GE1/0/1", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "normal", group: "Po-AGG-2", lengthM: 3},
			{srcHost: "CORE-SW-01", srcPort: "10GE1/0/4", dstHost: "AGG-SW-02", dstPort: "10GE1/0/2", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "normal", group: "Po-AGG-2", lengthM: 5},
			{srcHost: "AGG-SW-01", srcPort: "10GE1/0/3", dstHost: "ACC-SW-01", dstPort: "10GE1/0/1", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "normal", group: "Po-ACC-1", lengthM: 3},
			{srcHost: "AGG-SW-02", srcPort: "10GE1/0/3", dstHost: "ACC-SW-02", dstPort: "10GE1/0/1", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "normal", group: "Po-ACC-2", lengthM: 3},
		}
	case "dc_spine_leaf":
		region = "云资源池区"
		room = "DC-A机房"
		mgmtCIDR = "10.251.0.0/24"
		devSpecs = []starterDeviceSpec{
			{hostname: "SPINE-01", tplID: "builtin_sw_24x_6c", tier: "核心层", role: "脊交换机01", mgmtIP: "10.251.0.11", cabinet: "B01", uStart: 40, posX: 280, posY: 90},
			{hostname: "SPINE-02", tplID: "builtin_sw_24x_6c", tier: "核心层", role: "脊交换机02", mgmtIP: "10.251.0.12", cabinet: "B02", uStart: 40, posX: 600, posY: 90},
			{hostname: "LEAF-01", tplID: "builtin_sw_24x_6c", tier: "接入层", role: "业务叶01", mgmtIP: "10.251.0.21", cabinet: "B01", uStart: 36, posX: 160, posY: 310},
			{hostname: "LEAF-02", tplID: "builtin_sw_24x_6c", tier: "接入层", role: "业务叶02", mgmtIP: "10.251.0.22", cabinet: "B01", uStart: 34, posX: 360, posY: 310},
			{hostname: "LEAF-03", tplID: "builtin_sw_24x_6c", tier: "接入层", role: "存储叶01", mgmtIP: "10.251.0.23", cabinet: "B02", uStart: 36, posX: 560, posY: 310},
			{hostname: "LEAF-04", tplID: "builtin_sw_24x_6c", tier: "接入层", role: "存储叶02", mgmtIP: "10.251.0.24", cabinet: "B02", uStart: 34, posX: 760, posY: 310},
			{hostname: "SRV-APP-01", tplID: "builtin_srv_2u_port1_9", tier: "接入层", role: "计算节点01", mgmtIP: "10.251.0.31", cabinet: "B01", uStart: 20, posX: 260, posY: 510},
			{hostname: "SRV-APP-02", tplID: "builtin_srv_2u_port1_9", tier: "接入层", role: "计算节点02", mgmtIP: "10.251.0.32", cabinet: "B02", uStart: 20, posX: 660, posY: 510},
		}
		linkSpecs = []starterLinkSpec{
			{srcHost: "SPINE-01", srcPort: "100GE1/0/1", dstHost: "LEAF-01", dstPort: "100GE1/0/1", srcOptic: "100G-QSFP28-SR4 (MPO多模)", dstOptic: "100G-QSFP28-SR4 (MPO多模)", fiber: "MPO-MPO OM4多模光纤(8/12芯)", partCat: "optic_fiber", usage: "normal", lengthM: 3},
			{srcHost: "SPINE-01", srcPort: "100GE1/0/2", dstHost: "LEAF-02", dstPort: "100GE1/0/1", srcOptic: "100G-QSFP28-SR4 (MPO多模)", dstOptic: "100G-QSFP28-SR4 (MPO多模)", fiber: "MPO-MPO OM4多模光纤(8/12芯)", partCat: "optic_fiber", usage: "normal", lengthM: 3},
			{srcHost: "SPINE-01", srcPort: "100GE1/0/3", dstHost: "LEAF-03", dstPort: "100GE1/0/1", srcOptic: "100G-QSFP28-SR4 (MPO多模)", dstOptic: "100G-QSFP28-SR4 (MPO多模)", fiber: "MPO-MPO OM4多模光纤(8/12芯)", partCat: "optic_fiber", usage: "normal", lengthM: 5},
			{srcHost: "SPINE-01", srcPort: "100GE1/0/4", dstHost: "LEAF-04", dstPort: "100GE1/0/1", srcOptic: "100G-QSFP28-SR4 (MPO多模)", dstOptic: "100G-QSFP28-SR4 (MPO多模)", fiber: "MPO-MPO OM4多模光纤(8/12芯)", partCat: "optic_fiber", usage: "normal", lengthM: 5},
			{srcHost: "SPINE-02", srcPort: "100GE1/0/1", dstHost: "LEAF-01", dstPort: "100GE1/0/2", srcOptic: "100G-QSFP28-SR4 (MPO多模)", dstOptic: "100G-QSFP28-SR4 (MPO多模)", fiber: "MPO-MPO OM4多模光纤(8/12芯)", partCat: "optic_fiber", usage: "normal", lengthM: 5},
			{srcHost: "SPINE-02", srcPort: "100GE1/0/2", dstHost: "LEAF-02", dstPort: "100GE1/0/2", srcOptic: "100G-QSFP28-SR4 (MPO多模)", dstOptic: "100G-QSFP28-SR4 (MPO多模)", fiber: "MPO-MPO OM4多模光纤(8/12芯)", partCat: "optic_fiber", usage: "normal", lengthM: 5},
			{srcHost: "SPINE-02", srcPort: "100GE1/0/3", dstHost: "LEAF-03", dstPort: "100GE1/0/2", srcOptic: "100G-QSFP28-SR4 (MPO多模)", dstOptic: "100G-QSFP28-SR4 (MPO多模)", fiber: "MPO-MPO OM4多模光纤(8/12芯)", partCat: "optic_fiber", usage: "normal", lengthM: 3},
			{srcHost: "SPINE-02", srcPort: "100GE1/0/4", dstHost: "LEAF-04", dstPort: "100GE1/0/2", srcOptic: "100G-QSFP28-SR4 (MPO多模)", dstOptic: "100G-QSFP28-SR4 (MPO多模)", fiber: "MPO-MPO OM4多模光纤(8/12芯)", partCat: "optic_fiber", usage: "normal", lengthM: 3},
			{srcHost: "LEAF-01", srcPort: "10GE1/0/1", dstHost: "SRV-APP-01", dstPort: "port1", srcOptic: "GE-SFP-Copper-RJ45 (千兆光电模块)", fiber: "Cat6非屏蔽网线", partCat: "copper_module", usage: "normal", lengthM: 3},
			{srcHost: "LEAF-03", srcPort: "10GE1/0/1", dstHost: "SRV-APP-02", dstPort: "port1", srcOptic: "GE-SFP-Copper-RJ45 (千兆光电模块)", fiber: "Cat6非屏蔽网线", partCat: "copper_module", usage: "normal", lengthM: 3},
		}
	case "smb_stack":
		devSpecs = []starterDeviceSpec{
			{hostname: "BR-FW-01", tplID: "builtin_fw_8ge_4x", tier: "出口层", role: "边界防火墙", mgmtIP: "10.250.0.10", cabinet: "C01", uStart: 38, posX: 420, posY: 80},
			{hostname: "BR-CORE-01", tplID: "builtin_sw_48ge_4x", tier: "核心层", role: "汇聚核心", mgmtIP: "10.250.0.20", cabinet: "C01", uStart: 35, posX: 420, posY: 250},
			{hostname: "BR-ACC-01", tplID: "builtin_sw_24ge_4x", tier: "接入层", role: "办公接入01", mgmtIP: "10.250.0.31", cabinet: "C01", uStart: 31, posX: 250, posY: 440},
			{hostname: "BR-ACC-02", tplID: "builtin_sw_24ge_4x", tier: "接入层", role: "办公接入02", mgmtIP: "10.250.0.32", cabinet: "C01", uStart: 29, posX: 590, posY: 440},
			{hostname: "BR-SRV-01", tplID: "builtin_srv_2u_port1_9", tier: "接入层", role: "文件认证服务器", mgmtIP: "10.250.0.50", cabinet: "C01", uStart: 20, posX: 420, posY: 440},
		}
		linkSpecs = []starterLinkSpec{
			{srcHost: "BR-FW-01", srcPort: "10GE1/0/1", dstHost: "BR-CORE-01", dstPort: "10GE1/0/1", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "normal", lengthM: 2},
			{srcHost: "BR-CORE-01", srcPort: "10GE1/0/2", dstHost: "BR-ACC-01", dstPort: "10GE1/0/1", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "normal", lengthM: 2},
			{srcHost: "BR-CORE-01", srcPort: "10GE1/0/3", dstHost: "BR-ACC-02", dstPort: "10GE1/0/1", srcOptic: "10G-SFP+-SR (多模)", dstOptic: "10G-SFP+-SR (多模)", fiber: "LC-LC OM3多模双芯光纤", partCat: "optic_fiber", usage: "normal", lengthM: 2},
			{srcHost: "BR-CORE-01", srcPort: "GE1/0/1", dstHost: "BR-SRV-01", dstPort: "port1", fiber: "Cat6非屏蔽网线", partCat: "rj45_cable", usage: "normal", lengthM: 3},
		}
	}

	if _, sErr := s.projSvc.UpdateProjectSettings(proj.ID, model.UpdateProjectSettingsRequest{
		Regions:              []string{region},
		Rooms:                []model.ProjectRoomItem{{Region: region, Name: room}},
		DefaultRegion:        region,
		DefaultRoom:          room,
		DefaultRackU:         42,
		SetupCompleted:       true,
		MgmtSubnetCIDR:       mgmtCIDR,
		AutoRoundCableLength: true,
	}); sErr != nil {
		return nil, fmt.Errorf("初始化示例工程配置失败: %w", sErr)
	}

	createdDevs := make(map[string]*model.ProjectDevice)
	devIfaces := make(map[string][]model.DeviceInterface)
	for _, ds := range devSpecs {
		u := ds.uStart
		dev, dErr := s.devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
			Hostname:   ds.hostname,
			TemplateID: ds.tplID,
			Tier:       ds.tier,
			Tags:       starterDeviceTags(starterID, ds.hostname),
			Role:       ds.role,
			MgmtIP:     ds.mgmtIP,
			Region:     region,
			Room:       room,
			Cabinet:    ds.cabinet,
			UStart:     &u,
			OnCanvas:   true,
			CanvasX:    ds.posX,
			CanvasY:    ds.posY,
		})
		if dErr != nil {
			return nil, fmt.Errorf("初始化示例设备 %s 失败: %w", ds.hostname, dErr)
		}
		if len(ds.cards) > 0 {
			updatedDev, cErr := s.devSvc.ConfigureChassisCards(proj.ID, dev.ID, ds.cards)
			if cErr != nil {
				return nil, fmt.Errorf("配置示例设备 %s 板卡失败: %w", ds.hostname, cErr)
			}
			dev = updatedDev
		}
		createdDevs[ds.hostname] = dev
		ifaces, ifaceErr := s.devSvc.ListDeviceInterfaces(proj.ID, dev.ID)
		if ifaceErr != nil {
			return nil, fmt.Errorf("读取示例设备 %s 接口失败: %w", ds.hostname, ifaceErr)
		}
		devIfaces[ds.hostname] = ifaces
	}

	findIface := func(hostname, candidateName string) *model.DeviceInterface {
		ifaces := devIfaces[hostname]
		for i := range ifaces {
			if strings.EqualFold(ifaces[i].PortName, candidateName) {
				return &ifaces[i]
			}
		}
		return nil
	}

	var linkInputs []CreateLinkInput
	for _, ls := range linkSpecs {
		srcDev := createdDevs[ls.srcHost]
		dstDev := createdDevs[ls.dstHost]
		if srcDev == nil || dstDev == nil {
			return nil, fmt.Errorf("初始化示例连线失败：设备不存在 %s -> %s", ls.srcHost, ls.dstHost)
		}
		srcIface := findIface(ls.srcHost, ls.srcPort)
		dstIface := findIface(ls.dstHost, ls.dstPort)
		if srcIface == nil || dstIface == nil {
			return nil, fmt.Errorf("初始化示例连线失败：接口不存在 %s:%s -> %s:%s，请检查设备模板端口名称", ls.srcHost, ls.srcPort, ls.dstHost, ls.dstPort)
		}
		lenVal := ls.lengthM
		linkInputs = append(linkInputs, CreateLinkInput{
			SrcDeviceID:    srcDev.ID,
			SrcInterfaceID: srcIface.ID,
			DstDeviceID:    dstDev.ID,
			DstInterfaceID: dstIface.ID,
			PartCategory:   ls.partCat,
			SrcOpticType:   ls.srcOptic,
			DstOpticType:   ls.dstOptic,
			FiberType:      ls.fiber,
			CableLength:    &lenVal,
			LinkUsage:      ls.usage,
			LinkGroup:      ls.group,
		})
	}
	if len(linkInputs) > 0 {
		if _, lErr := s.linkSvc.CreateLinks(proj.ID, linkInputs); lErr != nil {
			return nil, fmt.Errorf("初始化示例连线失败: %w", lErr)
		}
	}

	rollbackOnErr = false
	logger.Info("starter_tpl", "Created project from starter=%s id=%s devices=%d links=%d", starterID, proj.ID, len(createdDevs), len(linkInputs))
	return s.projSvc.GetProject(proj.ID, false)
}
