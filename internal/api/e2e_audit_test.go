package api_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/api"
	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
	"lingtopo/internal/service"
)

type testEnv struct {
	t        *testing.T
	dataRoot string
	cfg      *config.AppConfig
	rotLog   *logger.RotateLogger
	projMgr  *database.ProjectDBManager
	server   *httptest.Server
	cleanup  func()
}

func setupTestServer(t *testing.T, logMaxBytes int64) *testEnv {
	t.Helper()
	tmpDir := t.TempDir()
	dataRoot := filepath.Join(tmpDir, "lingTopoData")
	cfg, err := config.InitDataDirs(dataRoot, "127.0.0.1", 0, true, 10)
	if err != nil {
		t.Fatalf("InitDataDirs failed: %v", err)
	}

	rotLog, err := logger.InitGlobal(cfg.LogsDir, logMaxBytes, false)
	if err != nil {
		t.Fatalf("InitGlobal logger failed: %v", err)
	}

	globalDB, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		t.Fatalf("OpenGlobalDB failed: %v", err)
	}

	projMgr := database.NewProjectDBManager(globalDB, cfg.ProjectsDir)
	devCenter := service.NewDeviceCenterService(globalDB)
	backupSvc := service.NewBackupService(globalDB, projMgr, cfg.BackupsDir)
	projSvc := service.NewProjectService(globalDB, projMgr, devCenter, cfg.ProjectsDir)
	projSvc.SetBackupService(backupSvc)
	projSvc.SetExportsDir(cfg.ExportsDir)
	devSvc := service.NewDeviceService(projMgr, devCenter)
	rackSvc := service.NewRackService(projMgr)
	linkSvc := service.NewLinkService(projMgr, devCenter)
	excelImpSvc := service.NewExcelImportService(projMgr, devCenter)
	topoPlanSvc := service.NewTopologyPlanService(projMgr, devCenter)
	topoPlanSvc.SetBackupService(backupSvc)
	healthSvc := service.NewHealthService(projMgr, devCenter, projSvc, devSvc, linkSvc, rackSvc)
	canvasSvc := service.NewCanvasService(projMgr)
	lldExpSvc := service.NewLLDExportService(projSvc, devSvc, linkSvc, rackSvc, devCenter)
	pdfExpSvc := service.NewPDFExportService(projSvc, cfg.ExportsDir)
	pdfExpSvc.SetRackService(rackSvc)
	exportCenterSvc := service.NewExportCenterService(cfg.ExportsDir, projSvc, lldExpSvc, pdfExpSvc, devSvc, linkSvc, rackSvc)
	starterSvc := service.NewStarterTemplateService(projSvc, devSvc, linkSvc, devCenter)
	diffSvc := service.NewDesignDiffService(projMgr, projSvc, backupSvc)
	wsHub := api.NewWSHub()

	router := api.NewRouter(&api.ServerDeps{
		Config:          cfg,
		RotateLog:       rotLog,
		DevCenter:       devCenter,
		ProjectSvc:      projSvc,
		DeviceSvc:       devSvc,
		RackSvc:         rackSvc,
		LinkSvc:         linkSvc,
		ExcelImpSvc:     excelImpSvc,
		TopoPlanSvc:     topoPlanSvc,
		HealthSvc:       healthSvc,
		BackupSvc:       backupSvc,
		CanvasSvc:       canvasSvc,
		LLDExpSvc:       lldExpSvc,
		PDFExpSvc:       pdfExpSvc,
		ExportCenterSvc: exportCenterSvc,
		StarterSvc:      starterSvc,
		DiffSvc:         diffSvc,
		WSHub:           wsHub,
	})

	srv := httptest.NewServer(router)
	return &testEnv{
		t:        t,
		dataRoot: dataRoot,
		cfg:      cfg,
		rotLog:   rotLog,
		projMgr:  projMgr,
		server:   srv,
		cleanup: func() {
			_ = wsHub.Close(context.Background())
			srv.Close()
			projMgr.CloseAll()
			_ = globalDB.Close()
			_ = rotLog.Close()
		},
	}
}

func (e *testEnv) doJSON(method, path string, reqBody any, outData any) int {
	e.t.Helper()
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			e.t.Fatalf("marshal request: %v", err)
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.server.URL+path, bodyReader)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	req.Header.Set("X-LingTopo-Client", "1")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("do request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusOK && outData != nil {
		var env struct {
			Code    int             `json:"code"`
			Message string          `json:"message"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			e.t.Fatalf("unmarshal envelope: %v (raw=%s)", err, string(raw))
		}
		if env.Code != 0 {
			e.t.Fatalf("expected code 0, got %d: %s", env.Code, env.Message)
		}
		if err := json.Unmarshal(env.Data, outData); err != nil {
			e.t.Fatalf("unmarshal data: %v (data=%s)", err, string(env.Data))
		}
	}
	return resp.StatusCode
}

// Test 1: Unified ./lingTopoData layout, Single-Writer POST /api/v1/logs, Size Rotation & On-Startup Rotation
func TestLoggerRotationAndUnifiedDataDir(t *testing.T) {
	// Set small maxBytes (1200 bytes) to trigger runtime size-based rotation deterministically
	env := setupTestServer(t, 1200)
	defer env.cleanup()

	for _, sub := range []string{"logs", "db", "projects", "exports"} {
		p := filepath.Join(env.dataRoot, sub)
		if info, err := os.Stat(p); err != nil || !info.IsDir() {
			t.Fatalf("expected lingTopoData/%s directory to exist", sub)
		}
	}

	// Send frontend logs via HTTP POST /api/v1/logs
	feBatch := []model.FrontendLogItem{
		{Level: "INFO", Module: "canvas_test", Message: "User dragged S6730-H48X6C-TV2 onto canvas", ClientTime: "2026-11-27_13:00:01"},
		{Level: "ERROR", Module: "window_onerror", Message: strings.Repeat("FrontendErrorPayload_", 30), ClientTime: "2026-11-27_13:00:02"},
		{Level: "WARN", Module: "link_modal", Message: strings.Repeat("RateMismatchCheck_", 35), ClientTime: "2026-11-27_13:00:03"},
	}
	status := env.doJSON(http.MethodPost, "/api/v1/logs", feBatch, nil)
	if status != http.StatusOK {
		t.Fatalf("POST /api/v1/logs returned %d", status)
	}

	entries, err := os.ReadDir(env.cfg.LogsDir)
	if err != nil {
		t.Fatalf("readdir logs: %v", err)
	}
	hasActive := false
	archivedCount := 0
	for _, ent := range entries {
		if ent.Name() == "log.log" {
			hasActive = true
		} else if strings.HasPrefix(ent.Name(), "log_") && strings.HasSuffix(ent.Name(), ".log") {
			archivedCount++
		}
	}
	if !hasActive || archivedCount == 0 {
		t.Fatalf("expected active log.log and >=1 size-rotated archive, got active=%v archived=%d", hasActive, archivedCount)
	}

	// Verify On-Startup rotation: close current logger, ensure log.log is non-empty, re-open RotateLogger
	logger.Info("audit", "Writing final line before restart")
	_ = env.rotLog.Close()

	restartedLog, err := logger.NewRotateLogger(env.cfg.LogsDir, 10*1024*1024, false)
	if err != nil {
		t.Fatalf("restart RotateLogger failed: %v", err)
	}
	defer restartedLog.Close()

	entriesAfter, _ := os.ReadDir(env.cfg.LogsDir)
	archivedAfter := 0
	for _, ent := range entriesAfter {
		if strings.HasPrefix(ent.Name(), "log_") && strings.HasSuffix(ent.Name(), ".log") {
			archivedAfter++
		}
	}
	if archivedAfter <= archivedCount {
		t.Fatalf("expected On-Startup rotation to create a new archive: before=%d after=%d", archivedCount, archivedAfter)
	}
}

// Test 2: Full End-to-End Business Rules, Multi-Project Isolation, Cross-Project Custom Device,
// Chassis Card Protection, Mutually Exclusive Space Derivation, Batch Cable Length & 6-Sheet LLD Export
func TestEndToEndMultiProjectTopologyAndLLD(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()

	// 1. Verify builtin templates, including generic servers' nine LAN ports and independent meth.
	var tpls []model.DeviceTemplate
	env.doJSON(http.MethodGet, "/api/v1/device-center/templates", nil, &tpls)
	if len(tpls) < 10 {
		t.Fatalf("expected >=10 builtin templates, got %d", len(tpls))
	}
	for _, id := range []string{"builtin_srv_1u_port1_9", "builtin_srv_2u_port1_9"} {
		var tpl *model.DeviceTemplate
		for i := range tpls {
			if tpls[i].ID == id {
				tpl = &tpls[i]
				break
			}
		}
		if tpl == nil {
			t.Fatalf("builtin server template %s missing", id)
		}
		ports, err := service.ExpandPortGroups(tpl.PortGroups, "")
		if err != nil {
			t.Fatalf("expand %s ports: %v", id, err)
		}
		if tpl.TotalPorts != 10 || len(ports) != 10 {
			t.Fatalf("%s must have nine LAN ports plus independent meth, got total=%d expanded=%d", id, tpl.TotalPorts, len(ports))
		}
		for i, port := range ports {
			name, spec, role := fmt.Sprintf("port%d", i+1), "ETH_RJ45_1G", "service"
			if i == 9 {
				name, spec, role = "meth", "MGMT_ETH_RJ45", "mgmt"
			}
			if port.PortName != name || port.PortIndex != i+1 || port.InterfaceSpecCode != spec || port.PortRole != role || port.Connector != "RJ45" || port.PortRate != "1G" {
				t.Fatalf("%s port %d must be %s (1G RJ45, %s), got %+v", id, i+1, name, role, port)
			}
		}
	}

	// 2. Create two isolated projects: Project A and Project B
	var projA, projB model.ProjectRegistry
	env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{
		"name":         "某银行核心数据中心项目A",
		"project_code": "BANK-DC-001",
		"customer":     "某国有银行",
		"author":       "NetArch",
		"version":      "v1.0",
	}, &projA)
	env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{
		"name":     "园区网改造项目B",
		"customer": "制造集团",
	}, &projB)

	if projA.DBFilename == projB.DBFilename {
		t.Fatalf("projects must have isolated .ltopo filenames")
	}

	// 3. Create a custom switch in Global Device Center while working on Project A -> verify Project B can immediately use it!
	var customTpl model.DeviceTemplate
	env.doJSON(http.MethodPost, "/api/v1/device-center/templates", map[string]any{
		"vendor":       "Huawei",
		"category":     "Switch",
		"form_factor":  "fixed",
		"model":        "S6730-H28X6CZ-V2-Custom",
		"display_name": "28×10GE SFP+ + 6×100GE QSFP28",
		"u_height":     1,
		"port_groups": []map[string]any{
			{"interface_spec_code": "OPTIC_SFP_PLUS_10G", "prefix": "10GE1/0/", "start_index": 1, "count": 28},
			{"interface_spec_code": "OPTIC_QSFP28_40_100G", "prefix": "100GE1/0/", "start_index": 1, "count": 6},
			{"interface_spec_code": "MGMT_ETH_RJ45", "prefix": "ETH", "count": 1, "no_index": true},
		},
	}, &customTpl)
	if customTpl.TotalPorts != 35 {
		t.Fatalf("expected 35 ports on custom switch, got %d", customTpl.TotalPorts)
	}

	// Instantiate custom switch inside Project B!
	u10 := 10
	var devInB model.ProjectDevice
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", projB.ID), map[string]any{
		"hostname":    "Campus-Agg-SW01",
		"template_id": customTpl.ID,
		"region":      "园区A",
		"room":        "1F机房",
		"cabinet":     "C01",
		"u_start":     u10,
	}, &devInB); code != http.StatusOK || devInB.TotalPorts != 35 {
		t.Fatalf("expected Project B to instantiate custom template with 35 ports, got code=%d ports=%d", code, devInB.TotalPorts)
	}

	// Verify Project A still has 0 devices (strict isolation!)
	var devsInA []model.ProjectDevice
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/devices", projA.ID), nil, &devsInA)
	if len(devsInA) != 0 {
		t.Fatalf("Project A should have 0 devices, got %d", len(devsInA))
	}

	// 4. Test Project A full workflow:
	// (a) Add S6730-H48X6C-TV2 Core-SW01 & Core-SW02 in same room (different cabinets A01 & A02)
	u40 := 40
	var core1, core2, srv1, chassis1 model.ProjectDevice
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", projA.ID), map[string]any{
		"hostname":    "DC1-Core-SW01",
		"template_id": "builtin_huawei_s6730_h48x6c_tv2",
		"role":        "核心交换机",
		"region":      "生产核心区",
		"room":        "3F-A机房",
		"cabinet":     "A01",
		"u_start":     u40,
		"on_canvas":   true,
		"canvas_x":    160,
		"canvas_y":    120,
	}, &core1)
	if core1.TotalPorts != 56 {
		t.Fatalf("S6730-H48X6C-TV2 should have 48+6+1+1=56 ports, got %d", core1.TotalPorts)
	}

	// Test U-slot overlap conflict block in same cabinet A01 U40!
	badCode := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", projA.ID), map[string]any{
		"hostname":    "Conflict-SW",
		"template_id": "builtin_sw_24ge_4x",
		"region":      "生产核心区",
		"room":        "3F-A机房",
		"cabinet":     "A01",
		"u_start":     u40,
	}, nil)
	if badCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on overlapping U40 in A01, got %d", badCode)
	}

	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", projA.ID), map[string]any{
		"hostname":    "DC1-Core-SW02",
		"template_id": "builtin_huawei_s6730_h48x6c_tv2",
		"role":        "核心交换机",
		"region":      "生产核心区",
		"room":        "3F-A机房",
		"cabinet":     "A02",
		"u_start":     u40,
		"on_canvas":   true,
		"canvas_x":    460,
		"canvas_y":    120,
	}, &core2)

	// Use an explicit SFP+ server fixture for DAC audits; generic servers have RJ45 LAN ports.
	var dacServerTpl model.DeviceTemplate
	if code := env.doJSON(http.MethodPost, "/api/v1/device-center/templates", map[string]any{
		"vendor":       "Generic",
		"category":     "Server",
		"form_factor":  "fixed",
		"model":        "Audit-DAC-2U-9SFPPlus",
		"display_name": "DAC审计专用2U服务器 (9×10GE SFP+)",
		"u_height":     2,
		"port_groups": []map[string]any{
			{"interface_spec_code": "OPTIC_SFP_PLUS_10G", "prefix": "port", "start_index": 1, "count": 9},
		},
	}, &dacServerTpl); code != http.StatusOK || dacServerTpl.TotalPorts != 9 {
		t.Fatalf("expected custom DAC server with nine SFP+ ports, got code=%d template=%+v", code, dacServerTpl)
	}
	// Add the 2U DAC server in A01 U20 (occupies U20-U21).
	u20 := 20
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", projA.ID), map[string]any{
		"hostname":    "App-Server-01",
		"template_id": dacServerTpl.ID,
		"role":        "业务服务器",
		"region":      "生产核心区",
		"room":        "3F-A机房",
		"cabinet":     "A01",
		"u_start":     u20,
		"on_canvas":   true,
		"canvas_x":    160,
		"canvas_y":    300,
	}, &srv1)
	if srv1.TotalPorts != 9 || srv1.URangeText != "U20-U21" {
		t.Fatalf("expected custom 2U DAC server with 9 ports and U20-U21, got ports=%d u=%s", srv1.TotalPorts, srv1.URangeText)
	}

	// (b) Add Modular Chassis Switch -> must block canvas placement until linecards are configured!
	u1 := 1
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", projA.ID), map[string]any{
		"hostname":    "DR-Chassis-SW01",
		"template_id": "builtin_chassis_4slot",
		"role":        "灾备核心框式",
		"region":      "灾备区",
		"room":        "5F-B机房",
		"cabinet":     "B01",
		"u_start":     u1,
		"on_canvas":   true, // should be forced false because chassis_ready == false!
	}, &chassis1)
	if chassis1.ChassisReady || chassis1.OnCanvas {
		t.Fatalf("unconfigured chassis must have chassis_ready=false and on_canvas=false")
	}

	// Try placing unconfigured chassis on canvas -> must fail with 400!
	if code := env.doJSON(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%s/devices/positions", projA.ID), map[string]any{
		"positions": []map[string]any{{"id": chassis1.ID, "on_canvas": true, "canvas_x": 700, "canvas_y": 200}},
	}, nil); code != http.StatusBadRequest {
		t.Fatalf("expected 400 when placing unconfigured chassis on canvas, got %d", code)
	}

	// Configure Slot 1 & Slot 2 on DR-Chassis-SW01 -> unlocks chassis_ready!
	env.doJSON(http.MethodPut, fmt.Sprintf("/api/v1/projects/%s/devices/%s/chassis-cards", projA.ID, chassis1.ID), map[string]any{
		"slots": []map[string]string{
			{"slot_no": "1", "card_template_id": "builtin_card_48x_sfp_plus"},
			{"slot_no": "2", "card_template_id": "builtin_card_36c_qsfp28"},
		},
	}, &chassis1)
	if !chassis1.ChassisReady || chassis1.TotalPorts != (2+48+36) {
		t.Fatalf("expected chassis ready with 86 ports, got ready=%v ports=%d", chassis1.ChassisReady, chassis1.TotalPorts)
	}

	// Place unlocked chassis onto canvas -> succeeds!
	if code := env.doJSON(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%s/devices/positions", projA.ID), map[string]any{
		"positions": []map[string]any{{"id": chassis1.ID, "on_canvas": true, "canvas_x": 720, "canvas_y": 160}},
	}, nil); code != http.StatusOK {
		t.Fatalf("expected 200 placing configured chassis on canvas, got %d", code)
	}

	// Fetch interfaces for Core1, Core2, Srv1, Chassis1
	var core1Ifs, core2Ifs, srv1Ifs, chasIfs []model.DeviceInterface
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/devices/%s/interfaces", projA.ID, core1.ID), nil, &core1Ifs)
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/devices/%s/interfaces", projA.ID, core2.ID), nil, &core2Ifs)
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/devices/%s/interfaces", projA.ID, srv1.ID), nil, &srv1Ifs)
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/devices/%s/interfaces", projA.ID, chassis1.ID), nil, &chasIfs)

	findPort := func(ifs []model.DeviceInterface, name string) string {
		for _, it := range ifs {
			if it.PortName == name {
				return it.ID
			}
		}
		t.Fatalf("port %s not found", name)
		return ""
	}

	// Verify the DAC fixture has nine 10G SFP+ service ports, port1..port9.
	if len(srv1Ifs) != 9 {
		t.Fatalf("expected nine DAC server interfaces, got %d", len(srv1Ifs))
	}
	for i, port := range srv1Ifs {
		if port.PortName != fmt.Sprintf("port%d", i+1) || port.Connector != "SFP+" || port.PortRate != "10G" || port.PortRole != "service" {
			t.Fatalf("unexpected DAC server interface %d: %+v", i+1, port)
		}
	}

	// Switch S6730 QSFP28 port from default 40G to 100G!
	c1Port100G1 := findPort(core1Ifs, "100GE1/0/1")
	if code := env.doJSON(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%s/interfaces/%s", projA.ID, c1Port100G1),
		map[string]string{"port_rate": "100G"}, nil); code != http.StatusOK {
		t.Fatalf("expected 200 switching S6730 QSFP28 port to 100G")
	}

	// (c) Create links:
	// - 2x peer-link between Core1 & Core2 (same room, cross cabinet A01 <-> A02)
	// - 1x dad heartbeat between Core1 ETH & Core2 ETH
	// - 1x DAC intra-cabinet link between Core1 & App-Server-01 (both in 3F-A机房 A01)
	// - 1x cross-room trunk link between Core1 & DR-Chassis-SW01 Slot 2 (100GE2/0/1)
	var createdLinks []model.ProjectLink
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/links", projA.ID), map[string]any{
		"links": []map[string]any{
			{
				"src_device_id":    core1.ID,
				"src_interface_id": findPort(core1Ifs, "100GE1/0/1"),
				"dst_device_id":    core2.ID,
				"dst_interface_id": findPort(core2Ifs, "100GE1/0/1"),
				"part_category":    "optic_fiber",
				"src_optic_type":   "100G-QSFP28-SR4 (MPO多模)",
				"dst_optic_type":   "100G-QSFP28-SR4 (MPO多模)",
				"fiber_type":       "MPO-MPO OM4多模光纤(8/12芯)",
				"link_group":       "M-LAG-PeerLink",
				"link_usage":       "peer-link",
			},
			{
				"src_device_id":    core1.ID,
				"src_interface_id": findPort(core1Ifs, "100GE1/0/2"),
				"dst_device_id":    core2.ID,
				"dst_interface_id": findPort(core2Ifs, "100GE1/0/2"),
				"part_category":    "optic_fiber",
				"src_optic_type":   "100G-QSFP28-SR4 (MPO多模)",
				"dst_optic_type":   "100G-QSFP28-SR4 (MPO多模)",
				"fiber_type":       "MPO-MPO OM4多模光纤(8/12芯)",
				"link_group":       "M-LAG-PeerLink",
				"link_usage":       "peer-link",
			},
			{
				"src_device_id":    core1.ID,
				"src_interface_id": findPort(core1Ifs, "ETH"),
				"dst_device_id":    core2.ID,
				"dst_interface_id": findPort(core2Ifs, "ETH"),
				"part_category":    "rj45_cable",
				"fiber_type":       "Cat6非屏蔽网线",
				"link_usage":       "dad",
			},
			{
				"src_device_id":    core1.ID,
				"src_interface_id": findPort(core1Ifs, "10GE1/0/1"),
				"dst_device_id":    srv1.ID,
				"dst_interface_id": findPort(srv1Ifs, "port1"),
				"part_category":    "dac",
				"src_optic_type":   "SHOULD_BE_STRIPPED",
				"dst_optic_type":   "SHOULD_BE_STRIPPED",
				"fiber_type":       "SFP+高速电缆(DAC)",
				"link_group":       "Bond0",
				"link_usage":       "normal",
			},
			{
				"src_device_id":    core1.ID,
				"src_interface_id": findPort(core1Ifs, "100GE1/0/3"),
				"dst_device_id":    chassis1.ID,
				"dst_interface_id": findPort(chasIfs, "100GE2/0/1"),
				"part_category":    "optic_fiber",
				"src_optic_type":   "100G-QSFP28-LR4 (LC单模10km)",
				"dst_optic_type":   "100G-QSFP28-LR4 (LC单模10km)",
				"fiber_type":       "LC-LC OS2单模双芯光纤",
				"link_group":       "Eth-Trunk10",
				"link_usage":       "normal",
			},
		},
	}, &createdLinks); code != http.StatusOK || len(createdLinks) != 5 {
		t.Fatalf("expected 5 links created, got code=%d len=%d", code, len(createdLinks))
	}

	// Verify zero-default cable length & mutually exclusive 3-tier space classification!
	for _, l := range createdLinks {
		if l.CableLength != nil {
			t.Fatalf("cable_length MUST be nil by default, got %v", *l.CableLength)
		}
		if l.IsCrossRoom == "是" && l.IsCrossCabinet == "是" {
			t.Fatalf("violated mutual exclusivity: both is_cross_room and is_cross_cabinet are '是'")
		}
	}

	// Verify occupied-slot protection on DR-Chassis-SW01 Slot 2 (100GE2/0/1 is occupied!)
	if code := env.doJSON(http.MethodPut, fmt.Sprintf("/api/v1/projects/%s/devices/%s/chassis-cards", projA.ID, chassis1.ID), map[string]any{
		"slots": []map[string]string{
			{"slot_no": "1", "card_template_id": "builtin_card_48x_sfp_plus"},
			// Attempting to remove Slot 2 which has an active link!
		},
	}, nil); code != http.StatusBadRequest {
		t.Fatalf("expected 400 blocking removal of occupied Slot 2 card, got %d", code)
	}

	// (d) Test Global SSoT Linkage: move App-Server-01 from 3F-A机房 to 5F-B机房 -> DAC link flips from intra_cabinet to cross_room and triggers media warning!
	var updRes service.UpdateDeviceResult
	env.doJSON(http.MethodPut, fmt.Sprintf("/api/v1/projects/%s/devices/%s", projA.ID, srv1.ID), map[string]any{
		"hostname": "App-Server-01",
		"role":     "业务服务器",
		"region":   "灾备区",
		"room":     "5F-B机房",
		"cabinet":  "B02",
		"u_start":  u20,
		"u_height": 2,
	}, &updRes)
	if len(updRes.MediaWarnings) == 0 {
		t.Fatalf("expected cross-room DAC media warning when moving App-Server-01 to 5F-B机房")
	}

	// (e) Test Batch Cable Length Modification by Region Pair (生产核心区 <-> 灾备区 -> 180m) & Room Pair (3F-A机房 <-> 3F-A机房 -> 12m)
	len180 := 180.0
	var batchRes1 struct {
		AffectedCount int `json:"affected_count"`
	}
	applyLengthWithPreview := func(filter model.BatchLengthFilter) {
		t.Helper()
		var preview struct {
			PreviewToken string `json:"preview_token"`
		}
		if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/links/batch-length/preview", projA.ID), filter, &preview); code != http.StatusOK || preview.PreviewToken == "" {
			t.Fatalf("batch preview code=%d token=%q", code, preview.PreviewToken)
		}
		filter.PreviewToken = preview.PreviewToken
		if code := env.doJSON(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%s/links/batch-length", projA.ID), filter, &batchRes1); code != http.StatusOK {
			t.Fatalf("batch apply code=%d", code)
		}
	}
	applyLengthWithPreview(model.BatchLengthFilter{
		Dimension:     "region_pair",
		EndpointA:     "生产核心区",
		EndpointB:     "灾备区",
		Bidirectional: true,
		TargetLength:  &len180,
	})
	if batchRes1.AffectedCount != 2 {
		t.Fatalf("expected 2 cross-region links updated to 180m, got %d", batchRes1.AffectedCount)
	}

	len12 := 12.0
	applyLengthWithPreview(model.BatchLengthFilter{
		Dimension:     "room_pair",
		EndpointA:     "3F-A机房",
		EndpointB:     "3F-A机房",
		Bidirectional: true,
		TargetLength:  &len12,
	})
	if batchRes1.AffectedCount != 3 {
		t.Fatalf("expected 3 intra-room links in 3F-A机房 updated to 12m, got %d", batchRes1.AffectedCount)
	}

	// Verify BOM summary accuracy: 3 optical fiber links * 2 ends = 6 standalone optical modules (DAC & RJ45 excluded!)
	var bom model.BOMSummaryResponse
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/stats/bom", projA.ID), nil, &bom)
	if bom.TotalOpticsCount != 6 {
		t.Fatalf("expected exactly 6 standalone optical transceivers (excluding DAC & RJ45), got %d", bom.TotalOpticsCount)
	}
	if bom.MissingLengthCount != 0 {
		t.Fatalf("expected 0 missing lengths after batch update, got %d", bom.MissingLengthCount)
	}

	// (f) Export 6-Sheet LLD Workbook (with real PNG image) & audit all 6 sheets!
	pngDataURL := makeSamplePNGDataURL()
	expReqBytes, _ := json.Marshal(map[string]string{"topology_png_data_url": pngDataURL})
	expResp, err := http.Post(fmt.Sprintf("%s/api/v1/projects/%s/export/lld", env.server.URL, projA.ID), "application/json", bytes.NewReader(expReqBytes))
	if err != nil || expResp.StatusCode != http.StatusOK {
		t.Fatalf("export LLD failed: err=%v status=%v", err, expResp.StatusCode)
	}
	lldBytes, _ := io.ReadAll(expResp.Body)
	expResp.Body.Close()

	wb, err := excelize.OpenReader(bytes.NewReader(lldBytes))
	if err != nil {
		t.Fatalf("open exported LLD xlsx failed: %v", err)
	}
	defer wb.Close()

	sheets := wb.GetSheetList()
	expectedSheets := []string{
		"1.项目总览与拓扑图",
		"2.设备清单与位置规划表",
		"3.物理端口连线表",
		"4.光模块数量统计表",
		"5.线缆与跨机房布线统计表",
		"6.机柜立面排布图",
		"7.设备与板卡采购汇总表",
	}
	// Content-based assertion: every expected sheet must exist by NAME (order-independent),
	// and the workbook must not contain unexpected sheets either.
	sheetSet := make(map[string]bool, len(sheets))
	for _, s := range sheets {
		sheetSet[s] = true
	}
	if len(sheets) != len(expectedSheets) {
		t.Fatalf("expected exactly %d sheets in exported LLD, got %v", len(expectedSheets), sheets)
	}
	for _, wantName := range expectedSheets {
		if !sheetSet[wantName] {
			t.Fatalf("expected sheet %q missing from exported LLD, got %v", wantName, sheets)
		}
	}
	// G5: Sheet 5 must actually contain the 5-1 cable purchase sub-table with its header row
	s5Rows, _ := wb.GetRows("5.线缆与跨机房布线统计表")
	s5Has51Header := false
	s5HasLengthCol := false
	for _, r := range s5Rows {
		for _, cell := range r {
			if strings.Contains(cell, "表 5-1：线缆采购汇总总表") {
				s5Has51Header = true
			}
			if strings.Contains(cell, "线缆长度规格") {
				s5HasLengthCol = true
			}
		}
	}
	if !s5Has51Header || !s5HasLengthCol {
		t.Fatalf("expected Sheet 5 to contain sub-table 5-1 header and length column (found header=%v lengthCol=%v)", s5Has51Header, s5HasLengthCol)
	}

	// Test Excel Round-Trip Upsert: add a new row to Sheet 2 of the exported LLD and re-import into Project A!
	_ = wb.SetCellValue(sheets[1], "A6", 5)
	_ = wb.SetCellValue(sheets[1], "B6", "生产核心区")
	_ = wb.SetCellValue(sheets[1], "C6", "3F-A机房")
	_ = wb.SetCellValue(sheets[1], "D6", "A01")
	_ = wb.SetCellValue(sheets[1], "E6", 35)
	_ = wb.SetCellValue(sheets[1], "F6", 1)
	_ = wb.SetCellValue(sheets[1], "H6", "Access-SW-New01")
	_ = wb.SetCellValue(sheets[1], "I6", "接入交换机")
	_ = wb.SetCellValue(sheets[1], "L6", "SW-48T4X (48口千兆电+4万兆光)")

	var modifiedExcel bytes.Buffer
	_ = wb.Write(&modifiedExcel)

	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)
	fw, _ := mw.CreateFormFile("file", "roundtrip.xlsx")
	_, _ = fw.Write(modifiedExcel.Bytes())
	_ = mw.Close()

	impReq, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/v1/projects/%s/excel/import", env.server.URL, projA.ID), &bodyBuf)
	if err != nil {
		t.Fatal(err)
	}
	impReq.Header.Set("Content-Type", mw.FormDataContentType())
	impReq.Header.Set("X-LingTopo-Client", "1")
	impResp, err := http.DefaultClient.Do(impReq)
	if err != nil || impResp.StatusCode != http.StatusOK {
		t.Fatalf("re-import modified LLD failed: err=%v status=%d", err, impResp.StatusCode)
	}
	var impEnv struct {
		Code int                       `json:"code"`
		Data service.ExcelImportReport `json:"data"`
	}
	_ = json.NewDecoder(impResp.Body).Decode(&impEnv)
	impResp.Body.Close()

	if impEnv.Data.CreatedCount != 1 || impEnv.Data.UpdatedCount != 4 {
		t.Fatalf("expected CreatedCount=1 UpdatedCount=4 on roundtrip Upsert, got %+v", impEnv.Data)
	}

	// Confirm all 5 existing physical links survived the Excel re-import untouched!
	var linksAfter []model.ProjectLink
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/links", projA.ID), nil, &linksAfter)
	if len(linksAfter) != 5 {
		t.Fatalf("expected all 5 existing links preserved after Excel Upsert, got %d", len(linksAfter))
	}

	// (g) Verify A1 Health Check API, A3 reused device status, A2 Sheet 7 Procurement & Spare Ratio, and Sheet 8 Health Sheet
	var hc model.HealthCheckSummary
	if code := env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/health-check", projA.ID), nil, &hc); code != http.StatusOK {
		t.Fatalf("GET health-check failed: %d", code)
	}
	if len(hc.Issues) != hc.ErrorCount+hc.WarningCount+hc.InfoCount {
		t.Fatalf("health-check issue total mismatch: len=%d err=%d warn=%d info=%d", len(hc.Issues), hc.ErrorCount, hc.WarningCount, hc.InfoCount)
	}
	if hc.Passed != (hc.ErrorCount == 0) {
		t.Fatalf("health-check Passed=%v inconsistent with ErrorCount=%d", hc.Passed, hc.ErrorCount)
	}
	// Concrete (non self-referential) assertions: the DAC link moved cross-room in step (d)
	// must surface an R-07 short-reach media warning mentioning App-Server-01, and the
	// mixed-rate M-LAG peer-link group (100G + 40G members) must surface R-14.
	sawR07AppSrv := false
	sawR14 := false
	for _, iss := range hc.Issues {
		if iss.RuleID == "R-07" && strings.Contains(iss.Message, "App-Server-01") {
			sawR07AppSrv = true
		}
		if iss.RuleID == "R-14" && strings.Contains(iss.Message, "m-lag-peerlink") {
			sawR14 = true
		}
	}
	if !sawR07AppSrv {
		t.Fatalf("expected R-07 cross-room DAC media warning for App-Server-01 link, got %+v", hc.Issues)
	}
	if !sawR14 {
		t.Fatalf("expected R-14 mixed-rate aggregation warning for m-lag-peerlink group, got %+v", hc.Issues)
	}
	u30 := 30
	var reusedDev model.ProjectDevice
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", projA.ID), map[string]any{
		"hostname":    "Reused-Edge-SW01",
		"template_id": "builtin_sw_24ge_4x",
		"status":      "reused",
		"serial_no":   "SN-REUSED-001",
		"region":      "生产核心区",
		"room":        "3F-A机房",
		"cabinet":     "A01",
		"u_start":     u30,
	}, &reusedDev); code != http.StatusOK || reusedDev.Status != "reused" || reusedDev.SerialNo != "SN-REUSED-001" {
		t.Fatalf("expected reused device created with status/serial_no, got code=%d dev=%+v", code, reusedDev)
	}

	// Export LLD with IncludeHealthSheet=true and 10% spare ratio -> verify Sheet 7 & Sheet 8
	lldOptsBytes, _ := json.Marshal(map[string]any{
		"include_health_sheet": true,
		"optic_spare_ratio":    0.1,
		"cable_spare_ratio":    0.1,
	})
	expResp2, err := http.Post(fmt.Sprintf("%s/api/v1/projects/%s/export/lld", env.server.URL, projA.ID), "application/json", bytes.NewReader(lldOptsBytes))
	if err != nil || expResp2.StatusCode != http.StatusOK {
		t.Fatalf("export LLD with options failed: err=%v status=%v", err, expResp2.StatusCode)
	}
	lldBytes2, _ := io.ReadAll(expResp2.Body)
	expResp2.Body.Close()

	wb2, err := excelize.OpenReader(bytes.NewReader(lldBytes2))
	if err != nil {
		t.Fatalf("open exported LLD2 failed: %v", err)
	}
	defer wb2.Close()

	sheets2 := wb2.GetSheetList()
	expectedSheets2 := []string{
		"1.项目总览与拓扑图",
		"2.设备清单与位置规划表",
		"3.物理端口连线表",
		"4.光模块数量统计表",
		"5.线缆与跨机房布线统计表",
		"6.机柜立面排布图",
		"7.设备与板卡采购汇总表",
		"8.设计自检报告",
	}
	if len(sheets2) != len(expectedSheets2) {
		t.Fatalf("expected 8 sheets in LLD2, got %v", sheets2)
	}
	for i, want := range expectedSheets2 {
		if sheets2[i] != want {
			t.Fatalf("expected LLD2 sheet[%d]=%q, got %q", i, want, sheets2[i])
		}
	}
	s8A1, _ := wb2.GetCellValue("8.设计自检报告", "A1")
	if !strings.Contains(s8A1, "交付前设计自检报告") {
		t.Fatalf("expected Sheet 8 A1 header, got %q", s8A1)
	}

	// Verify Sheet 7 procurement totals: 6 devices total, 5 new, 1 reused (not counted as new!)
	s7Rows, _ := wb2.GetRows("7.设备与板卡采购汇总表")
	foundTotalRow := false
	for _, r := range s7Rows {
		if len(r) >= 9 && r[0] == "设备总计" {
			// Columns A..F merged so G=6(total), H=5(new), I=1(reused)
			if r[6] != "6" || r[7] != "5" || r[8] != "1" {
				t.Fatalf("unexpected Sheet 7 totals (want total=6, new=5, reused=1): %v", r)
			}
			foundTotalRow = true
		}
	}
	if !foundTotalRow {
		t.Fatalf("did not find 设备总计 row in Sheet 7: %+v", s7Rows)
	}
}

// Test 3: Project-Level Region/Room Settings, Init Setup Prompt & Skip, and Rename SSoT Cascade
func TestProjectSettingsInitSkipAndRenameCascade(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()

	var proj model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{
		"name": "区域机房设置测试项目",
	}, &proj); code != http.StatusOK {
		t.Fatalf("create project failed: %d", code)
	}

	// 1. Fresh project should have setup_completed == false so UI shows init prompt
	var initialSettings model.ProjectSettings
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/settings", proj.ID), nil, &initialSettings)
	if initialSettings.SetupCompleted {
		t.Fatalf("expected new empty project to have setup_completed=false")
	}

	// 2. Skip init setup -> setup_completed becomes true
	var skipped model.ProjectSettings
	env.doJSON(http.MethodPut, fmt.Sprintf("/api/v1/projects/%s/settings", proj.ID), model.UpdateProjectSettingsRequest{
		Regions:        []string{},
		Rooms:          []model.ProjectRoomItem{},
		SetupCompleted: true,
	}, &skipped)
	if !skipped.SetupCompleted {
		t.Fatalf("expected setup_completed=true after skip")
	}

	// 3. Configure regions & rooms and set defaults
	var configured model.ProjectSettings
	env.doJSON(http.MethodPut, fmt.Sprintf("/api/v1/projects/%s/settings", proj.ID), model.UpdateProjectSettingsRequest{
		Regions: []string{"核心区", "灾备区"},
		Rooms: []model.ProjectRoomItem{
			{Name: "1F机房", Region: "核心区", Remark: "主机房"},
			{Name: "2F机房", Region: "灾备区", Remark: "备机房"},
		},
		DefaultRegion:  "核心区",
		DefaultRoom:    "1F机房",
		SetupCompleted: true,
	}, &configured)
	if len(configured.Regions) != 2 || len(configured.Rooms) != 2 || configured.DefaultRoom != "1F机房" {
		t.Fatalf("unexpected configured settings: %+v", configured)
	}

	// 4. Create two devices in different rooms and link them
	u1 := 1
	var dev1, dev2 model.ProjectDevice
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "SW-A",
		"template_id": "builtin_sw_24ge_4x",
		"region":      "核心区",
		"room":        "1F机房",
		"cabinet":     "C01",
		"u_start":     u1,
	}, &dev1)
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "SW-B",
		"template_id": "builtin_sw_24ge_4x",
		"region":      "灾备区",
		"room":        "2F机房",
		"cabinet":     "C02",
		"u_start":     u1,
	}, &dev2)

	var ifs1, ifs2 []model.DeviceInterface
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/devices/%s/interfaces", proj.ID, dev1.ID), nil, &ifs1)
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/devices/%s/interfaces", proj.ID, dev2.ID), nil, &ifs2)

	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/links", proj.ID), map[string]any{
		"links": []map[string]any{{
			"src_device_id":    dev1.ID,
			"src_interface_id": ifs1[0].ID,
			"dst_device_id":    dev2.ID,
			"dst_interface_id": ifs2[0].ID,
			"part_category":    "rj45_cable",
			"fiber_type":       "Cat6非屏蔽网线",
			"link_usage":       "normal",
		}},
	}, nil)

	// 5. Rename "核心区" -> "生产区" and "1F机房" -> "A1机房" -> verify devices, racks, and links cascade!
	var renamed model.ProjectSettings
	env.doJSON(http.MethodPut, fmt.Sprintf("/api/v1/projects/%s/settings", proj.ID), model.UpdateProjectSettingsRequest{
		Regions: []string{"生产区", "灾备区"},
		Rooms: []model.ProjectRoomItem{
			{Name: "A1机房", Region: "生产区", Remark: "主机房"},
			{Name: "2F机房", Region: "灾备区", Remark: "备机房"},
		},
		DefaultRegion:  "生产区",
		DefaultRoom:    "A1机房",
		SetupCompleted: true,
		RegionRenames:  map[string]string{"核心区": "生产区"},
		RoomRenames:    map[string]string{"1F机房": "A1机房"},
	}, &renamed)

	var devsAfter []model.ProjectDevice
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), nil, &devsAfter)
	foundRenamed := false
	for _, d := range devsAfter {
		if d.ID == dev1.ID {
			if d.Region != "生产区" || d.Room != "A1机房" {
				t.Fatalf("expected dev1 cascaded to 生产区/A1机房, got %s/%s", d.Region, d.Room)
			}
			foundRenamed = true
		}
	}
	if !foundRenamed {
		t.Fatalf("dev1 not found after rename")
	}

	var racksAfter []model.ProjectCabinet
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/racks", proj.ID), nil, &racksAfter)
	hasA1Rack := false
	for _, rk := range racksAfter {
		if rk.Region == "生产区" && rk.Room == "A1机房" && rk.Cabinet == "C01" {
			hasA1Rack = true
		}
	}
	if !hasA1Rack {
		t.Fatalf("expected cabinet C01 to cascade to 生产区/A1机房, got %+v", racksAfter)
	}

	// 6. Clone project and verify settings are preserved
	var cloned model.ProjectRegistry
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/clone", proj.ID), map[string]string{
		"new_name": "克隆项目",
	}, &cloned)
	var clonedSettings model.ProjectSettings
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/settings", cloned.ID), nil, &clonedSettings)
	if !clonedSettings.SetupCompleted || clonedSettings.DefaultRoom != "A1机房" {
		t.Fatalf("expected cloned project settings preserved, got %+v", clonedSettings)
	}

	// 7. Reorder standard interface types and verify sort order persists
	var ifTypes []model.InterfaceTypeDict
	env.doJSON(http.MethodGet, "/api/v1/device-center/interface-types", nil, &ifTypes)
	if len(ifTypes) < 3 {
		t.Fatalf("expected >=3 interface types, got %d", len(ifTypes))
	}
	reversedCodes := []string{ifTypes[2].Code, ifTypes[1].Code, ifTypes[0].Code}
	var reordered []model.InterfaceTypeDict
	if code := env.doJSON(http.MethodPut, "/api/v1/device-center/interface-types/reorder", map[string]any{
		"codes": reversedCodes,
	}, &reordered); code != http.StatusOK {
		t.Fatalf("reorder interface types failed: %d", code)
	}
	if reordered[0].Code != reversedCodes[0] || reordered[1].Code != reversedCodes[1] || reordered[2].Code != reversedCodes[2] {
		t.Fatalf("expected reordered prefix %v, got %s,%s,%s", reversedCodes, reordered[0].Code, reordered[1].Code, reordered[2].Code)
	}
}

// Test 4: Topology Planning Restoration from Link Table Excel
// Covers: template download, missing-device friendly error blocking (zero dirty writes),
// unready chassis blocking, duplicate/nonexistent port blocking, full restoration with auto-layout,
// and 6-Sheet LLD Sheet 3 round-trip idempotent update.
func TestTopologyRestoreFromLinkTableE2E(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()

	var proj model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{
		"name": "连线表还原拓扑测试工程",
	}, &proj); code != http.StatusOK {
		t.Fatalf("create project failed: %d", code)
	}

	// Seed initial 2 devices (Core-SW01, Core-SW02) + 1 unready chassis (DR-Chassis-01)
	u40 := 40
	var core1, core2, chas model.ProjectDevice
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "Core-SW01",
		"template_id": "builtin_huawei_s6730_h48x6c_tv2",
		"role":        "核心交换机",
		"region":      "核心区",
		"room":        "3F-A机房",
		"cabinet":     "A01",
		"u_start":     u40,
		"on_canvas":   false,
	}, &core1)
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "Core-SW02",
		"template_id": "builtin_huawei_s6730_h48x6c_tv2",
		"role":        "核心交换机",
		"region":      "核心区",
		"room":        "3F-A机房",
		"cabinet":     "A02",
		"u_start":     u40,
		"on_canvas":   false,
	}, &core2)
	u1 := 1
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "DR-Chassis-01",
		"template_id": "builtin_chassis_4slot",
		"role":        "灾备核心框式",
		"region":      "灾备区",
		"room":        "5F-B机房",
		"cabinet":     "B01",
		"u_start":     u1,
	}, &chas)

	// 1. Download template & verify both sheets exist
	tplResp, err := http.Get(fmt.Sprintf("%s/api/v1/projects/%s/topology-plan/template", env.server.URL, proj.ID))
	if err != nil || tplResp.StatusCode != http.StatusOK {
		t.Fatalf("download template failed: err=%v status=%v", err, tplResp.StatusCode)
	}
	tplBytes, _ := io.ReadAll(tplResp.Body)
	tplResp.Body.Close()
	tplWb, err := excelize.OpenReader(bytes.NewReader(tplBytes))
	if err != nil {
		t.Fatalf("open template xlsx failed: %v", err)
	}
	tplSheets := tplWb.GetSheetList()
	_ = tplWb.Close()
	if len(tplSheets) != 2 || tplSheets[0] != "物理连线规划表" || tplSheets[1] != "本项目已录入设备与填写示例" {
		t.Fatalf("unexpected template sheets: %v", tplSheets)
	}

	buildLinkExcel := func(rows [][]any) []byte {
		f := excelize.NewFile()
		defer func() { _ = f.Close() }()
		sh := "物理连线规划表"
		f.SetSheetName("Sheet1", sh)
		headers := []string{"序号", "源设备名称", "源接口", "目的设备名称", "目的接口", "链路用途", "逻辑组/聚合号", "部件类别", "源模块型号", "目的模块型号", "光纤/线缆类型", "线缆长度(m)", "备注"}
		for i, h := range headers {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = f.SetCellValue(sh, col+"1", h)
		}
		for rIdx, r := range rows {
			for cIdx, v := range r {
				col, _ := excelize.ColumnNumberToName(cIdx + 1)
				_ = f.SetCellValue(sh, fmt.Sprintf("%s%d", col, rIdx+2), v)
			}
		}
		var buf bytes.Buffer
		_ = f.Write(&buf)
		return buf.Bytes()
	}

	uploadTopoPlan := func(endpoint string, xlsxBytes []byte, extra map[string]string) (int, map[string]any) {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "links.xlsx")
		_, _ = fw.Write(xlsxBytes)
		for k, v := range extra {
			_ = mw.WriteField(k, v)
		}
		_ = mw.Close()
		req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/v1/projects/%s/topology-plan/%s", env.server.URL, proj.ID, endpoint), &body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("X-LingTopo-Client", "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("post %s failed: %v", endpoint, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// 2. Upload link table referencing missing devices + unready chassis -> must block cleanly with friendly errors and 0 links written!
	missingBytes := buildLinkExcel([][]any{
		{1, "Core-SW01", "100GE1/0/1", "Core-SW02", "100GE1/0/1", "peer-link", "M-LAG-PeerLink", "", "", "", "", nil, ""},
		{2, "Core-SW01", "10GE1/0/1", "Leaf-Missing-01", "10GE1/0/1", "normal", "Eth-Trunk1", "", "", "", "", nil, ""},
		{3, "Leaf-Missing-01", "GE1/0/1", "Srv-Missing-02", "port1", "normal", "", "", "", "", "", 3, ""},
		{4, "Core-SW01", "100GE1/0/3", "DR-Chassis-01", "100GE1/0/1", "normal", "", "", "", "", "", nil, ""},
	})

	prevCode, prevRaw := uploadTopoPlan("preview", missingBytes, nil)
	if prevCode != http.StatusOK {
		t.Fatalf("preview expected 200, got %d", prevCode)
	}
	prevBytes, _ := json.Marshal(prevRaw["data"])
	var prevRes model.TopologyPlanPreviewResponse
	_ = json.Unmarshal(prevBytes, &prevRes)
	if prevRes.CanRestore {
		t.Fatalf("expected CanRestore=false when missing devices and unready chassis exist")
	}
	if len(prevRes.MissingDevices) != 2 {
		t.Fatalf("expected 2 missing devices (Leaf-Missing-01, Srv-Missing-02), got %+v", prevRes.MissingDevices)
	}
	if len(prevRes.UnreadyChassis) != 1 || prevRes.UnreadyChassis[0].Hostname != "DR-Chassis-01" {
		t.Fatalf("expected 1 unready chassis DR-Chassis-01, got %+v", prevRes.UnreadyChassis)
	}
	if !strings.Contains(prevRes.SummaryMessage, "Leaf-Missing-01") || !strings.Contains(prevRes.SummaryMessage, "Srv-Missing-02") {
		t.Fatalf("expected friendly summary listing missing devices, got: %s", prevRes.SummaryMessage)
	}

	// Attempt restore anyway -> must reject with HTTP 400 and write 0 links!
	badRestCode, badRestRaw := uploadTopoPlan("restore", missingBytes, nil)
	if badRestCode != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting restore with missing devices, got %d", badRestCode)
	}
	if msg, _ := badRestRaw["message"].(string); !strings.Contains(msg, "未录入系统") {
		t.Fatalf("expected friendly 未录入系统 message, got: %s", msg)
	}
	var linksDuringBlock []model.ProjectLink
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/links", proj.ID), nil, &linksDuringBlock)
	if len(linksDuringBlock) != 0 {
		t.Fatalf("expected 0 links written on blocked restore, got %d", len(linksDuringBlock))
	}

	// 3. Configure DR-Chassis-01 linecards and add Leaf-Missing-01 & Srv-Missing-02
	env.doJSON(http.MethodPut, fmt.Sprintf("/api/v1/projects/%s/devices/%s/chassis-cards", proj.ID, chas.ID), map[string]any{
		"slots": []map[string]string{{"slot_no": "1", "card_template_id": "builtin_card_36c_qsfp28"}},
	}, &chas)

	u30 := 30
	u10 := 10
	var leaf, srv model.ProjectDevice
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "Leaf-Missing-01",
		"template_id": "builtin_sw_24ge_4x",
		"role":        "接入交换机",
		"region":      "核心区",
		"room":        "3F-A机房",
		"cabinet":     "A03",
		"u_start":     u30,
		"on_canvas":   false,
	}, &leaf)
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "Srv-Missing-02",
		"template_id": "builtin_srv_2u_port1_9",
		"role":        "业务服务器",
		"region":      "核心区",
		"room":        "3F-A机房",
		"cabinet":     "A03",
		"u_start":     u10,
		"on_canvas":   false,
	}, &srv)

	// 4. Verify nonexistent port & duplicate port in sheet are caught cleanly
	portErrBytes := buildLinkExcel([][]any{
		{1, "Core-SW01", "10GE1/0/99", "Leaf-Missing-01", "10GE1/0/1", "normal", "", "", "", "", "", nil, ""},
		{2, "Core-SW01", "100GE1/0/1", "Core-SW02", "100GE1/0/1", "peer-link", "", "", "", "", "", nil, ""},
		{3, "Core-SW01", "100GE1/0/1", "DR-Chassis-01", "100GE1/0/1", "normal", "", "", "", "", "", nil, ""},
	})
	_, portErrRaw := uploadTopoPlan("preview", portErrBytes, nil)
	peBytes, _ := json.Marshal(portErrRaw["data"])
	var peRes model.TopologyPlanPreviewResponse
	_ = json.Unmarshal(peBytes, &peRes)
	if peRes.CanRestore || len(peRes.RowIssues) != 2 {
		t.Fatalf("expected 2 row issues (port_not_found + duplicate_port_in_sheet), got can=%v issues=%+v", peRes.CanRestore, peRes.RowIssues)
	}

	// 5. Upload valid complete link table (including CLI full port alias XGigabitEthernet1/0/1, zero-default blank length & explicit 5m length)
	validBytes := buildLinkExcel([][]any{
		{1, "Core-SW01", "100GE1/0/1", "Core-SW02", "100GE1/0/1", "peer-link", "M-LAG-PeerLink", "", "", "", "", 5, "M-LAG互联"},
		{2, "Core-SW01", "XGigabitEthernet1/0/1", "Leaf-Missing-01", "10GE1/0/1", "normal", "Eth-Trunk1", "", "", "", "", nil, "上联"},
		{3, "Leaf-Missing-01", "GE1/0/1", "Srv-Missing-02", "port1", "normal", "", "", "", "", "", 3, "服务器接入"},
		{4, "Core-SW01", "100GE1/0/3", "DR-Chassis-01", "100GE1/0/1", "normal", "DR-Trunk", "", "", "", "", 200, "跨机房主干"},
	})
	restCode, restRaw := uploadTopoPlan("restore", validBytes, map[string]string{
		"layout_mode":            "smart_hierarchy",
		"replace_existing_links": "false",
	})
	if restCode != http.StatusOK {
		t.Fatalf("expected 200 on valid restore, got %d: %v", restCode, restRaw)
	}
	resBytes, _ := json.Marshal(restRaw["data"])
	var restRes model.TopologyRestoreResult
	_ = json.Unmarshal(resBytes, &restRes)
	if restRes.CreatedLinks != 4 || restRes.PlacedDevices != 5 {
		t.Fatalf("expected 4 created links and 5 placed devices, got %+v", restRes)
	}

	// Verify links: zero-default blank length stayed nil, cross-room trunk auto-picked single-mode OS2!
	var restoredLinks []model.ProjectLink
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/links", proj.ID), nil, &restoredLinks)
	if len(restoredLinks) != 4 {
		t.Fatalf("expected 4 restored links, got %d", len(restoredLinks))
	}
	foundNilLen := false
	foundCrossRoomSingleMode := false
	for _, l := range restoredLinks {
		if l.SrcHostname == "Core-SW01" && l.DstHostname == "Leaf-Missing-01" {
			if l.CableLength != nil {
				t.Fatalf("expected nil cable_length when left blank in Excel, got %v", *l.CableLength)
			}
			foundNilLen = true
		}
		if l.DstHostname == "DR-Chassis-01" {
			if l.IsCrossRoom != "是" || !strings.Contains(l.FiberType, "OS2") {
				t.Fatalf("expected cross_room link to auto-select OS2 single-mode fiber, got space=%s fiber=%s", l.IsCrossRoom, l.FiberType)
			}
			foundCrossRoomSingleMode = true
		}
	}
	if !foundNilLen || !foundCrossRoomSingleMode {
		t.Fatalf("missing expected link assertions: nilLen=%v crossRoom=%v", foundNilLen, foundCrossRoomSingleMode)
	}

	// Verify hierarchical smart layout: in 3F-A机房, Core-SW01/Core-SW02 Y < Leaf-Missing-01 Y < Srv-Missing-02 Y
	var devsAfter []model.ProjectDevice
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), nil, &devsAfter)
	devMap := make(map[string]model.ProjectDevice)
	for _, d := range devsAfter {
		devMap[d.Hostname] = d
		if !d.OnCanvas {
			t.Fatalf("expected restored device %s to be placed on_canvas=true", d.Hostname)
		}
	}
	if !(devMap["Core-SW01"].CanvasY < devMap["Leaf-Missing-01"].CanvasY &&
		devMap["Leaf-Missing-01"].CanvasY < devMap["Srv-Missing-02"].CanvasY) {
		t.Fatalf("expected core < leaf < server Y hierarchy, got core=%.0f leaf=%.0f srv=%.0f",
			devMap["Core-SW01"].CanvasY, devMap["Leaf-Missing-01"].CanvasY, devMap["Srv-Missing-02"].CanvasY)
	}

	// 6. Export 6-Sheet LLD and round-trip Sheet 3 back into topology-plan/preview -> idempotent update!
	expResp, err := http.Post(fmt.Sprintf("%s/api/v1/projects/%s/export/lld", env.server.URL, proj.ID), "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil || expResp.StatusCode != http.StatusOK {
		t.Fatalf("export LLD failed: err=%v status=%v", err, expResp.StatusCode)
	}
	lldBytes, _ := io.ReadAll(expResp.Body)
	expResp.Body.Close()

	rtCode, rtRaw := uploadTopoPlan("preview", lldBytes, map[string]string{"replace_existing_links": "false"})
	if rtCode != http.StatusOK {
		t.Fatalf("round-trip LLD preview failed: %d", rtCode)
	}
	rtDataBytes, _ := json.Marshal(rtRaw["data"])
	var rtPrev model.TopologyPlanPreviewResponse
	_ = json.Unmarshal(rtDataBytes, &rtPrev)
	if !rtPrev.CanRestore || rtPrev.UpdateCount != 4 || rtPrev.CreateCount != 0 || rtPrev.SheetName != "3.物理端口连线表" {
		t.Fatalf("expected round-trip LLD Sheet 3 to match 4 existing links as updates, got %+v", rtPrev)
	}
}

// Test 6: Project Settings Default Rack U Height & Batch Rack U Adjustment Sync
func TestProjectRackUBatchAdjustAndSettingsSync(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()

	var proj model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{
		"name": "机柜U高批量调整测试",
	}, &proj); code != http.StatusOK {
		t.Fatalf("create project failed: %d", code)
	}

	// 1. Default rack U on new project should be 42
	var s0 model.ProjectSettings
	if code := env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/settings", proj.ID), nil, &s0); code != http.StatusOK {
		t.Fatalf("get settings failed: %d", code)
	}
	if s0.DefaultRackU != 42 {
		t.Fatalf("expected initial default_rack_u=42, got %d", s0.DefaultRackU)
	}

	// 2. Add two devices in two cabinets -> both start at 42U; U45 should be rejected while 42U
	u40 := 40
	u45 := 45
	u1 := 1
	var d1, d2 model.ProjectDevice
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "RACK-SW-01",
		"template_id": "builtin_sw_24ge_4x",
		"region":      "核心区",
		"room":        "A机房",
		"cabinet":     "R01",
		"u_start":     u40,
	}, &d1); code != http.StatusOK {
		t.Fatalf("create RACK-SW-01 failed: %d", code)
	}
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "RACK-SW-02",
		"template_id": "builtin_sw_24ge_4x",
		"region":      "核心区",
		"room":        "A机房",
		"cabinet":     "R02",
		"u_start":     u1,
	}, &d2); code != http.StatusOK {
		t.Fatalf("create RACK-SW-02 failed: %d", code)
	}
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "RACK-SW-OVER",
		"template_id": "builtin_sw_24ge_4x",
		"region":      "核心区",
		"room":        "A机房",
		"cabinet":     "R01",
		"u_start":     u45,
	}, nil); code != http.StatusBadRequest {
		t.Fatalf("expected U45 in 42U cabinet to return 400, got %d", code)
	}

	// 3. Update Project Settings to 47U -> batch updates existing cabinets to 47U
	var s1 model.ProjectSettings
	if code := env.doJSON(http.MethodPut, fmt.Sprintf("/api/v1/projects/%s/settings", proj.ID), model.UpdateProjectSettingsRequest{
		Regions:        []string{"核心区"},
		Rooms:          []model.ProjectRoomItem{{Name: "A机房", Region: "核心区"}},
		DefaultRackU:   47,
		SetupCompleted: true,
	}, &s1); code != http.StatusOK {
		t.Fatalf("update settings 47U failed: %d", code)
	}
	if s1.DefaultRackU != 47 {
		t.Fatalf("expected default_rack_u=47, got %d", s1.DefaultRackU)
	}

	var racks1 []model.ProjectCabinet
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/racks", proj.ID), nil, &racks1)
	if len(racks1) != 2 {
		t.Fatalf("expected 2 racks, got %d", len(racks1))
	}
	for _, rk := range racks1 {
		if rk.TotalU != 47 || rk.HasConflict {
			t.Fatalf("expected rack %s at 47U with no conflict, got total_u=%d conflict=%v", rk.Cabinet, rk.TotalU, rk.HasConflict)
		}
	}

	// 4. Add a new cabinet R03 at U45 -> should inherit project default 47U and succeed
	var d3 model.ProjectDevice
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "RACK-SW-03",
		"template_id": "builtin_sw_24ge_4x",
		"region":      "核心区",
		"room":        "A机房",
		"cabinet":     "R03",
		"u_start":     u45,
	}, &d3); code != http.StatusOK {
		t.Fatalf("create RACK-SW-03 at U45 in 47U project failed: %d", code)
	}
	var racks2 []model.ProjectCabinet
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/racks", proj.ID), nil, &racks2)
	for _, rk := range racks2 {
		if rk.Cabinet == "R03" && rk.TotalU != 47 {
			t.Fatalf("expected new rack R03 to inherit 47U, got %d", rk.TotalU)
		}
	}

	// 5. Unsafe batch shrink must fail atomically, retaining rack heights and default.
	if code := env.doJSON(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%s/racks/batch-u", proj.ID), map[string]any{
		"total_u": 36,
	}, nil); code != http.StatusConflict {
		t.Fatalf("expected 409 blocking unsafe batch-u 36U shrink, got %d", code)
	}
	var racksAfterBlockedShrink []model.ProjectCabinet
	if code := env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/racks", proj.ID), nil, &racksAfterBlockedShrink); code != http.StatusOK || len(racksAfterBlockedShrink) != 3 {
		t.Fatalf("unsafe batch shrink lost racks: status=%d racks=%+v", code, racksAfterBlockedShrink)
	}
	for _, rk := range racksAfterBlockedShrink {
		if rk.TotalU != 47 || rk.HasConflict {
			t.Fatalf("unsafe batch shrink changed rack %s: total_u=%d conflict=%v", rk.Cabinet, rk.TotalU, rk.HasConflict)
		}
	}
	var settingsAfterBlockedShrink model.ProjectSettings
	if code := env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/settings", proj.ID), nil, &settingsAfterBlockedShrink); code != http.StatusOK || settingsAfterBlockedShrink.DefaultRackU != 47 {
		t.Fatalf("unsafe batch shrink changed default rack U: status=%d settings=%+v", code, settingsAfterBlockedShrink)
	}

	// 6. Batch adjust via PATCH /racks/batch-u with manual value 50U -> updates all 3 racks, clears conflicts, and syncs settings.default_rack_u
	var batchRes struct {
		AffectedCount int `json:"affected_count"`
		TotalU        int `json:"total_u"`
	}
	if code := env.doJSON(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%s/racks/batch-u", proj.ID), map[string]any{
		"total_u": 50,
	}, &batchRes); code != http.StatusOK {
		t.Fatalf("batch-u 50U failed: %d", code)
	}
	if batchRes.AffectedCount != 3 || batchRes.TotalU != 50 {
		t.Fatalf("unexpected batch-u response: %+v", batchRes)
	}

	var s2 model.ProjectSettings
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/settings", proj.ID), nil, &s2)
	if s2.DefaultRackU != 50 {
		t.Fatalf("expected settings.default_rack_u synced to 50, got %d", s2.DefaultRackU)
	}
	var racks3 []model.ProjectCabinet
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/racks", proj.ID), nil, &racks3)
	for _, rk := range racks3 {
		if rk.TotalU != 50 || rk.HasConflict {
			t.Fatalf("expected rack %s batch-updated to 50U without conflict, got total_u=%d conflict=%v", rk.Cabinet, rk.TotalU, rk.HasConflict)
		}
	}

	// 7. Out-of-range U height (3 or 61) should be rejected
	if code := env.doJSON(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%s/racks/batch-u", proj.ID), map[string]any{
		"total_u": 61,
	}, nil); code != http.StatusBadRequest {
		t.Fatalf("expected 400 for out-of-range 61U, got %d", code)
	}
}

func makeSamplePNGDataURL() string {
	img := image.NewRGBA(image.Rect(0, 0, 120, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 120; x++ {
			img.Set(x, y, color.RGBA{R: 240, G: 245, B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}
