package api_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"lingtopo/internal/api"
	"lingtopo/internal/model"
)

func TestHealthWSGlobalMediaWritesInvalidateCurrentProject(t *testing.T) {
	env := setupTestServer(t, 1<<20)
	defer env.cleanup()
	var project model.ProjectRegistry
	if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]string{"name": "global media sync"}, &project); status != http.StatusOK {
		t.Fatalf("project: %d", status)
	}
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(env.server.URL, "http")+"/api/v1/ws?projectId="+project.ID+"&clientId=observer", http.Header{"Origin": {env.server.URL}})
	if err != nil {
		t.Fatalf("observer: %v %v", resp, err)
	}
	defer conn.Close()
	readUpdate := func(reason string) {
		t.Helper()
		if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var event api.WSEvent
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatal(err)
		}
		if event.ProjectID != "" || event.Reason != reason {
			t.Fatalf("not a global media event: %+v", event)
		}
		for _, scope := range []string{"device_center", "health", "bom"} {
			if !slices.Contains(event.Scope, scope) {
				t.Fatalf("global update leaves stale %s: %+v", scope, event)
			}
		}
	}
	var optics []model.OpticModuleDict
	if status := env.doJSON(http.MethodGet, "/api/v1/device-center/optic-modules", nil, &optics); status != http.StatusOK || len(optics) == 0 {
		t.Fatalf("optic fixture: %d %+v", status, optics)
	}
	optic := optics[0]
	optic.Model = "test-global-media-optic"
	if status := env.doJSON(http.MethodPost, "/api/v1/device-center/optic-modules", optic, nil); status != http.StatusOK {
		t.Fatalf("save optic: %d", status)
	}
	readUpdate("optic_dict_updated")
	if status := env.doJSON(http.MethodDelete, "/api/v1/device-center/optic-modules?model="+url.QueryEscape(optic.Model), nil, nil); status != http.StatusOK {
		t.Fatalf("delete optic: %d", status)
	}
	readUpdate("optic_dict_updated")
	var fibers []model.FiberTypeDict
	if status := env.doJSON(http.MethodGet, "/api/v1/device-center/fiber-types", nil, &fibers); status != http.StatusOK || len(fibers) == 0 {
		t.Fatalf("fiber fixture: %d %+v", status, fibers)
	}
	fiber := fibers[0]
	fiber.Name = "test-global-media-fiber"
	if status := env.doJSON(http.MethodPost, "/api/v1/device-center/fiber-types", fiber, nil); status != http.StatusOK {
		t.Fatalf("save fiber: %d", status)
	}
	readUpdate("fiber_dict_updated")
	if status := env.doJSON(http.MethodDelete, "/api/v1/device-center/fiber-types?name="+url.QueryEscape(fiber.Name), nil, nil); status != http.StatusOK {
		t.Fatalf("delete fiber: %d", status)
	}
	readUpdate("fiber_dict_updated")
	pack := model.DeviceCenterPack{FormatVersion: "1.0", OpticModules: []model.OpticModuleDict{optic}, FiberTypes: []model.FiberTypeDict{fiber}}
	if status := env.doJSON(http.MethodPost, "/api/v1/device-center/import-pack", pack, nil); status != http.StatusOK {
		t.Fatalf("import media pack: %d", status)
	}
	readUpdate("device_pack_imported")
}
