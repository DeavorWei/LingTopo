package api_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"lingtopo/internal/api"
	"lingtopo/internal/model"
)

func TestHealthWSReflectsDeviceWritesAndDirectoryRegistration(t *testing.T) {
	env := setupTestServer(t, 1<<20)
	defer env.cleanup()
	var project model.ProjectRegistry
	if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]string{"name": "health sync"}, &project); status != http.StatusOK {
		t.Fatalf("create project: %d", status)
	}
	base := "/api/v1/projects/" + project.ID
	settings := model.UpdateProjectSettingsRequest{Regions: []string{"registered-region"}, Rooms: []model.ProjectRoomItem{{Name: "registered-room", Region: "registered-region"}}, DefaultRackU: 42, SetupCompleted: true}
	if status := env.doJSON(http.MethodPut, base+"/settings", settings, nil); status != http.StatusOK {
		t.Fatalf("initialize directory: %d", status)
	}
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(env.server.URL, "http")+"/api/v1/ws?projectId="+project.ID+"&clientId=observer", http.Header{"Origin": {env.server.URL}})
	if err != nil {
		t.Fatalf("connect observer: response=%v err=%v", resp, err)
	}
	defer conn.Close()
	readUpdate := func(reason string, scopes ...string) {
		t.Helper()
		if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var event api.WSEvent
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatal(err)
		}
		if event.ProjectID != project.ID || event.Reason != reason {
			t.Fatalf("wrong event: %+v", event)
		}
		for _, scope := range scopes {
			if !slices.Contains(event.Scope, scope) {
				t.Fatalf("observer would retain stale %s after %s: %+v", scope, reason, event)
			}
		}
	}
	assertDirectoryIssues := func(deviceID string, want int) {
		t.Helper()
		var report model.HealthCheckSummary
		if status := env.doJSON(http.MethodGet, base+"/health-check", nil, &report); status != http.StatusOK {
			t.Fatalf("health: %d", status)
		}
		count := 0
		for _, issue := range report.Issues {
			if issue.ObjectID == deviceID && issue.RuleID == "R-04" {
				count++
			}
		}
		if count != want {
			t.Fatalf("directory check count=%d want=%d report=%+v", count, want, report)
		}
	}
	var device model.ProjectDevice
	if status := env.doJSON(http.MethodPost, base+"/devices", map[string]string{"hostname": "sync-device", "template_id": "builtin_sw_24ge_4x", "region": "unregistered-region", "room": "unregistered-room"}, &device); status != http.StatusOK {
		t.Fatalf("create device: %d", status)
	}
	readUpdate("device_created", "devices", "racks", "health")
	assertDirectoryIssues(device.ID, 2)
	if status := env.doJSON(http.MethodPut, base+"/settings", settings, nil); status != http.StatusOK {
		t.Fatalf("save existing directory: %d", status)
	}
	readUpdate("project_settings_updated", "project", "health")
	assertDirectoryIssues(device.ID, 2) // Saving unrelated catalog entries cannot register observed locations.
	if status := env.doJSON(http.MethodPut, base+"/devices/"+device.ID, map[string]string{"region": "registered-region", "room": "registered-room"}, nil); status != http.StatusOK {
		t.Fatalf("update location: %d", status)
	}
	readUpdate("device_updated", "devices", "links", "bom", "health")
	assertDirectoryIssues(device.ID, 0)
	if status := env.doJSON(http.MethodDelete, base+"/devices/"+device.ID, nil, nil); status != http.StatusOK {
		t.Fatalf("delete device: %d", status)
	}
	readUpdate("device_deleted", "devices", "canvas", "health")
	assertDirectoryIssues(device.ID, 0)
}
