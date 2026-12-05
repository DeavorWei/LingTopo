package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func TestBatchLinkHTTPRequiresCurrentPreview(t *testing.T) {
	for _, operation := range []string{"batch-length", "batch-update"} {
		t.Run(operation, func(t *testing.T) {
			env := setupTestServer(t, 1024*1024)
			defer env.cleanup()
			var project model.ProjectRegistry
			if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]string{"name": "预览一致性"}, &project); status != http.StatusOK {
				t.Fatalf("create project: %d", status)
			}
			projectPath := fmt.Sprintf("/api/v1/projects/%s", project.ID)
			var devices [2]model.ProjectDevice
			var ports [2]string
			for i := range devices {
				if status := env.doJSON(http.MethodPost, projectPath+"/devices", map[string]string{"hostname": fmt.Sprintf("preview-%d", i), "template_id": "builtin_sw_24ge_4x"}, &devices[i]); status != http.StatusOK {
					t.Fatalf("create device: %d", status)
				}
				var interfaces []model.DeviceInterface
				if status := env.doJSON(http.MethodGet, projectPath+"/devices/"+devices[i].ID+"/interfaces", nil, &interfaces); status != http.StatusOK {
					t.Fatalf("list interfaces: %d", status)
				}
				for _, iface := range interfaces {
					if strings.Contains(strings.ToUpper(iface.Connector), "RJ45") {
						ports[i] = iface.ID
						break
					}
				}
				if ports[i] == "" {
					t.Fatal("fixture has no copper port")
				}
			}
			var links []model.ProjectLink
			if status := env.doJSON(http.MethodPost, projectPath+"/links", map[string]any{"links": []map[string]any{{
				"src_device_id": devices[0].ID, "src_interface_id": ports[0],
				"dst_device_id": devices[1].ID, "dst_interface_id": ports[1],
				"part_category": "rj45_cable", "fiber_type": "Cat6非屏蔽网线",
			}}}, &links); status != http.StatusOK || len(links) != 1 {
				t.Fatalf("create link status=%d links=%d", status, len(links))
			}
			endpoint := projectPath + "/links/" + operation
			request := map[string]any{"dimension": "link_ids", "link_ids": []string{links[0].ID}, "target_length": 12.0}
			if operation == "batch-update" {
				request["update_length"] = true
				request["update_group"] = true
				request["target_group"] = "preview-applied"
			}
			if status := env.doJSON(http.MethodPatch, endpoint, request, nil); status != http.StatusBadRequest {
				t.Fatalf("missing token status=%d", status)
			}
			var preview struct {
				Count        int    `json:"count"`
				PreviewToken string `json:"preview_token"`
			}
			previewCurrent := func() {
				t.Helper()
				delete(request, "preview_token")
				if status := env.doJSON(http.MethodPost, endpoint+"/preview", request, &preview); status != http.StatusOK || preview.Count != 1 || preview.PreviewToken == "" {
					t.Fatalf("preview status=%d count=%d token=%q", status, preview.Count, preview.PreviewToken)
				}
				request["preview_token"] = preview.PreviewToken
			}
			previewCurrent()
			token := preview.PreviewToken
			request["preview_token"] = token + "tampered"
			if status := env.doJSON(http.MethodPatch, endpoint, request, nil); status != http.StatusConflict {
				t.Fatalf("tampered token status=%d", status)
			}
			request["preview_token"] = token
			db, err := env.projMgr.GetProjectDB(project.ID)
			if err != nil {
				t.Fatal(err)
			}
			// Do not touch updated_at: the token must cover actual contents.
			if _, err := db.Exec("UPDATE project_links SET remark = ? WHERE id = ?", "另一位使用者已修改", links[0].ID); err != nil {
				t.Fatal(err)
			}
			if status := env.doJSON(http.MethodPatch, endpoint, request, nil); status != http.StatusConflict {
				t.Fatalf("stale preview status=%d", status)
			}
			var current []model.ProjectLink
			if status := env.doJSON(http.MethodGet, projectPath+"/links", nil, &current); status != http.StatusOK || len(current) != 1 {
				t.Fatalf("read links status=%d len=%d", status, len(current))
			}
			if current[0].CableLength != nil || current[0].LinkGroup != "" || current[0].Remark != "另一位使用者已修改" {
				t.Fatalf("rejected apply changed data: %+v", current[0])
			}
			previewCurrent()
			var result struct {
				AffectedCount int `json:"affected_count"`
			}
			if status := env.doJSON(http.MethodPatch, endpoint, request, &result); status != http.StatusOK || result.AffectedCount != 1 {
				t.Fatalf("fresh apply status=%d affected=%d", status, result.AffectedCount)
			}
			if status := env.doJSON(http.MethodGet, projectPath+"/links", nil, &current); status != http.StatusOK || len(current) != 1 || current[0].CableLength == nil || *current[0].CableLength != 12 {
				t.Fatalf("fresh apply result status=%d links=%+v", status, current)
			}
			if operation == "batch-update" && current[0].LinkGroup != "preview-applied" {
				t.Fatalf("group update not applied: %+v", current[0])
			}
			if status := env.doJSON(http.MethodPatch, endpoint, request, nil); status != http.StatusConflict {
				t.Fatalf("consumed preview remained valid after content changed: %d", status)
			}
		})
	}
}
