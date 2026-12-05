package api_test

import (
	"fmt"
	"net/http"
	"testing"

	"lingtopo/internal/model"
)

func TestPhase6_Snapshot_Diff_And_SystemInfo(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()

	// 1. F5 /system/info returns listen_host & is_non_loopback
	var sysInfo map[string]any
	if code := env.doJSON(http.MethodGet, "/api/v1/system/info", nil, &sysInfo); code != http.StatusOK {
		t.Fatalf("GET /system/info failed: %d", code)
	}
	if nonLoop, ok := sysInfo["is_non_loopback"].(bool); !ok || nonLoop {
		t.Fatalf("expected 127.0.0.1 test server to report is_non_loopback=false, got %v", sysInfo["is_non_loopback"])
	}

	// 2. Create project & devices -> verify F4 GET /projects/:pid/snapshot
	var proj model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Phase6_API_Test"}, &proj); code != http.StatusOK {
		t.Fatalf("POST /projects failed: %d", code)
	}
	var d1 model.ProjectDevice
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "SW-API-01",
		"template_id": "builtin_sw_24ge_4x",
	}, &d1); code != http.StatusOK {
		t.Fatalf("POST /devices failed: %d", code)
	}

	var snap model.ProjectSnapshot
	if code := env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/snapshot", proj.ID), nil, &snap); code != http.StatusOK {
		t.Fatalf("GET /snapshot failed: %d", code)
	}
	if snap.Project == nil || len(snap.Devices) != 1 || snap.BOM == nil || snap.Settings == nil || snap.Health == nil {
		t.Fatalf("incomplete F4 snapshot payload: %+v", snap)
	}

	// 3. F2 create labeled snapshot -> modify -> diff endpoint
	var bk model.BackupItem
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/backups", proj.ID), map[string]any{"reason": "v1.0"}, &bk); code != http.StatusOK {
		t.Fatalf("POST /backups failed: %d", code)
	}
	var d2 model.ProjectDevice
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", proj.ID), map[string]any{
		"hostname":    "SW-API-02",
		"template_id": "builtin_sw_24ge_4x",
	}, &d2); code != http.StatusOK {
		t.Fatalf("POST /devices #2 failed: %d", code)
	}

	var diffRep model.DesignDiffReport
	if code := env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/backups/diff?base=%s&target=current", proj.ID, bk.ID), nil, &diffRep); code != http.StatusOK {
		t.Fatalf("GET /backups/diff failed: %d", code)
	}
	if diffRep.AddedDevices != 1 || diffRep.RemovedDevices != 0 || diffRep.ModifiedDevices != 0 {
		t.Fatalf("expected 1 added device in diff, got %+v", diffRep)
	}

	// 4. Canvas prefs & saved topology layouts API
	if code := env.doJSON(http.MethodPut, fmt.Sprintf("/api/v1/projects/%s/canvas/prefs", proj.ID), map[string]any{
		"nodeStyle": "compact",
		"gridMode":  "mesh",
	}, nil); code != http.StatusOK {
		t.Fatalf("PUT /canvas/prefs failed: %d", code)
	}
	var savedLay model.CanvasLayoutSummary
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/canvas/layouts", proj.ID), map[string]any{
		"name":        "API演示视图",
		"description": "测试切换",
	}, &savedLay); code != http.StatusOK {
		t.Fatalf("POST /canvas/layouts failed: %d", code)
	}
	var listRes struct {
		Layouts        []model.CanvasLayoutSummary `json:"layouts"`
		ActiveLayoutID string                      `json:"active_layout_id"`
	}
	if code := env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/canvas/layouts", proj.ID), nil, &listRes); code != http.StatusOK {
		t.Fatalf("GET /canvas/layouts failed: %d", code)
	}
	if len(listRes.Layouts) != 1 || listRes.ActiveLayoutID != savedLay.ID {
		t.Fatalf("unexpected layouts list: %+v", listRes)
	}
	if code := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/canvas/layouts/%s/apply", proj.ID, savedLay.ID), nil, nil); code != http.StatusOK {
		t.Fatalf("POST /canvas/layouts/:lid/apply failed: %d", code)
	}
	if code := env.doJSON(http.MethodDelete, fmt.Sprintf("/api/v1/projects/%s/canvas/layouts/%s", proj.ID, savedLay.ID), nil, nil); code != http.StatusOK {
		t.Fatalf("DELETE /canvas/layouts/:lid failed: %d", code)
	}
}
