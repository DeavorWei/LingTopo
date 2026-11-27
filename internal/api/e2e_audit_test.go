package api_test

import (
	"bytes"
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
	projSvc := service.NewProjectService(globalDB, projMgr, devCenter, cfg.ProjectsDir)
	devSvc := service.NewDeviceService(projMgr, devCenter)
	rackSvc := service.NewRackService(projMgr)
	linkSvc := service.NewLinkService(projMgr)
	excelImpSvc := service.NewExcelImportService(projMgr, devCenter)
	lldExpSvc := service.NewLLDExportService(projSvc, devSvc, linkSvc, rackSvc)
	pdfExpSvc := service.NewPDFExportService(projSvc, cfg.ExportsDir)
	wsHub := api.NewWSHub()

	router := api.NewRouter(&api.ServerDeps{
		Config:      cfg,
		RotateLog:   rotLog,
		DevCenter:   devCenter,
		ProjectSvc:  projSvc,
		DeviceSvc:   devSvc,
		RackSvc:     rackSvc,
		LinkSvc:     linkSvc,
		ExcelImpSvc: excelImpSvc,
		LLDExpSvc:   lldExpSvc,
		PDFExpSvc:   pdfExpSvc,
		WSHub:       wsHub,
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

	// 1. Verify builtin S6730-H48X6C-TV2 & Generic Server port1-9 templates
	var tpls []model.DeviceTemplate
	env.doJSON(http.MethodGet, "/api/v1/device-center/templates", nil, &tpls)
	if len(tpls) < 10 {
		t.Fatalf("expected >=10 builtin templates, got %d", len(tpls))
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
	if badCode != http.StatusBadRequest {
		t.Fatalf("expected 400 BadRequest on overlapping U40 in A01, got %d", badCode)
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

	// Add 2U Server (default port1~port9) in same cabinet A01 U20 (occupies U20-U21)
	u20 := 20
	env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", projA.ID), map[string]any{
		"hostname":    "App-Server-01",
		"template_id": "builtin_srv_2u_port1_9",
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
		t.Fatalf("expected 2U server with 9 ports and U20-U21, got ports=%d u=%s", srv1.TotalPorts, srv1.URangeText)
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

	// Verify Server ports are port1..port9
	_ = findPort(srv1Ifs, "port1")
	_ = findPort(srv1Ifs, "port9")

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
	env.doJSON(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%s/links/batch-length", projA.ID), model.BatchLengthFilter{
		Dimension:     "region_pair",
		EndpointA:     "生产核心区",
		EndpointB:     "灾备区",
		Bidirectional: true,
		TargetLength:  &len180,
	}, &batchRes1)
	if batchRes1.AffectedCount != 2 {
		t.Fatalf("expected 2 cross-region links updated to 180m, got %d", batchRes1.AffectedCount)
	}

	len12 := 12.0
	env.doJSON(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%s/links/batch-length", projA.ID), model.BatchLengthFilter{
		Dimension:     "room_pair",
		EndpointA:     "3F-A机房",
		EndpointB:     "3F-A机房",
		Bidirectional: true,
		TargetLength:  &len12,
	}, &batchRes1)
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
	if len(sheets) != 6 {
		t.Fatalf("expected 6 sheets in exported LLD, got %d: %v", len(sheets), sheets)
	}
	if sheets[5] != "6.机柜立面排布图" {
		t.Fatalf("expected 6th sheet to be '6.机柜立面排布图', got %s", sheets[5])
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

	impResp, err := http.Post(fmt.Sprintf("%s/api/v1/projects/%s/excel/import", env.server.URL, projA.ID), mw.FormDataContentType(), &bodyBuf)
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
