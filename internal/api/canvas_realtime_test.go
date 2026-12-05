package api_test

import (
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"lingtopo/internal/model"
)

func TestCanvasRealtimeSelectionPersistsWithoutChangingContent(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Realtime view regression"}, &project); code != http.StatusOK {
		t.Fatalf("create project: %d", code)
	}
	base := fmt.Sprintf("/api/v1/projects/%s", project.ID)
	var device model.ProjectDevice
	if code := env.doJSON(http.MethodPost, base+"/devices", map[string]any{"hostname": "LAN realtime", "template_id": "builtin_sw_24ge_4x", "tags": []string{"LAN"}, "on_canvas": true, "canvas_x": 123, "canvas_y": 456}, &device); code != http.StatusOK {
		t.Fatalf("create device: %d", code)
	}
	if code := env.doJSON(http.MethodPost, base+"/canvas/annotations", map[string]any{"kind": "text", "title": "Keep this annotation", "x": 50, "y": 60}, nil); code != http.StatusOK {
		t.Fatalf("create annotation: %d", code)
	}
	var layout model.CanvasLayoutSummary
	if code := env.doJSON(http.MethodPost, base+"/canvas/layouts", map[string]any{"name": "LAN named", "prefs": map[string]any{"filter": map[string]any{"enabled": true, "tags": []string{"LAN"}}}, "viewport": map[string]any{"tx": 10, "ty": 20, "zoom": 1.25}}, &layout); code != http.StatusOK {
		t.Fatalf("save layout: %d", code)
	}
	if code := env.doJSON(http.MethodPost, base+"/canvas/layouts/"+layout.ID+"/apply", map[string]any{}, nil); code != http.StatusOK {
		t.Fatalf("apply layout: %d", code)
	}
	var before model.CanvasState
	if code := env.doJSON(http.MethodGet, base+"/canvas/state", nil, &before); code != http.StatusOK || before.ActiveLayoutID != layout.ID {
		t.Fatalf("named state: %d, %+v", code, before)
	}
	for attempt := 0; attempt < 2; attempt++ {
		var cleared struct {
			Cleared bool `json:"cleared"`
		}
		if code := env.doJSON(http.MethodDelete, base+"/canvas/active-layout", nil, &cleared); code != http.StatusOK || !cleared.Cleared {
			t.Fatalf("clear attempt %d: %d, %+v", attempt, code, cleared)
		}
		var after model.CanvasState
		if code := env.doJSON(http.MethodGet, base+"/canvas/state", nil, &after); code != http.StatusOK {
			t.Fatalf("reload state: %d", code)
		}
		if after.ActiveLayoutID != "" {
			t.Fatalf("realtime selection resurrected layout: %q", after.ActiveLayoutID)
		}
		expected := before
		expected.ActiveLayoutID = ""
		if !reflect.DeepEqual(after, expected) {
			t.Fatalf("clearing selection changed canvas content: before=%+v after=%+v", expected, after)
		}
	}
	var devices []model.ProjectDevice
	if code := env.doJSON(http.MethodGet, base+"/devices", nil, &devices); code != http.StatusOK || len(devices) != 1 || !devices[0].OnCanvas || devices[0].CanvasX != device.CanvasX || devices[0].CanvasY != device.CanvasY || !reflect.DeepEqual(devices[0].Tags, device.Tags) {
		t.Fatalf("realtime selection changed devices: %d, %+v", code, devices)
	}
	if code := env.doJSON(http.MethodPost, base+"/canvas/layouts/"+layout.ID+"/apply", map[string]any{}, nil); code != http.StatusOK {
		t.Fatalf("named layout no longer usable: %d", code)
	}
	var restored model.CanvasState
	if code := env.doJSON(http.MethodGet, base+"/canvas/state", nil, &restored); code != http.StatusOK || restored.ActiveLayoutID != layout.ID {
		t.Fatalf("named layout could not reactivate: %d, %+v", code, restored)
	}
}
