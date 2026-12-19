package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

type batchLinkAttributesHTTPFixture struct {
	env         *testEnv
	projectPath string
	endpoint    string
	devices     [2]model.ProjectDevice
}

func setupBatchLinkAttributesHTTP(t *testing.T, connector string) (*batchLinkAttributesHTTPFixture, []string) {
	t.Helper()
	env := setupTestServer(t, 1024*1024)
	var project model.ProjectRegistry
	if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]string{"name": "批量连线属性契约"}, &project); status != http.StatusOK {
		env.cleanup()
		t.Fatalf("create project: %d", status)
	}
	f := &batchLinkAttributesHTTPFixture{
		env:         env,
		projectPath: fmt.Sprintf("/api/v1/projects/%s", project.ID),
		endpoint:    fmt.Sprintf("/api/v1/projects/%s/links/batch-attributes", project.ID),
	}
	ports := make([]string, 2)
	for i := range f.devices {
		if status := env.doJSON(http.MethodPost, f.projectPath+"/devices", map[string]string{"hostname": fmt.Sprintf("attrs-%d", i), "template_id": "builtin_sw_24ge_4x"}, &f.devices[i]); status != http.StatusOK {
			env.cleanup()
			t.Fatalf("create device %d: %d", i, status)
		}
		var interfaces []model.DeviceInterface
		if status := env.doJSON(http.MethodGet, f.projectPath+"/devices/"+f.devices[i].ID+"/interfaces", nil, &interfaces); status != http.StatusOK {
			env.cleanup()
			t.Fatalf("list interfaces %d: %d", i, status)
		}
		for _, iface := range interfaces {
			if strings.EqualFold(strings.TrimSpace(iface.Connector), connector) {
				ports[i] = iface.ID
				break
			}
		}
		if ports[i] == "" {
			env.cleanup()
			t.Fatalf("device %d has no %s port", i, connector)
		}
	}
	return f, ports
}

func (f *batchLinkAttributesHTTPFixture) createLink(t *testing.T, ports []string, fields map[string]any) model.ProjectLink {
	t.Helper()
	body := map[string]any{
		"src_device_id": f.devices[0].ID, "src_interface_id": ports[0],
		"dst_device_id": f.devices[1].ID, "dst_interface_id": ports[1],
	}
	for k, v := range fields {
		body[k] = v
	}
	var links []model.ProjectLink
	if status := f.env.doJSON(http.MethodPost, f.projectPath+"/links", map[string]any{"links": []map[string]any{body}}, &links); status != http.StatusOK || len(links) != 1 {
		t.Fatalf("create link: status=%d count=%d", status, len(links))
	}
	return links[0]
}

func (f *batchLinkAttributesHTTPFixture) readLinks(t *testing.T) []model.ProjectLink {
	t.Helper()
	var links []model.ProjectLink
	if status := f.env.doJSON(http.MethodGet, f.projectPath+"/links", nil, &links); status != http.StatusOK {
		t.Fatalf("read links: status=%d", status)
	}
	return links
}

// patchRaw returns the HTTP status and the unified error message for a raw PATCH request.
func (f *batchLinkAttributesHTTPFixture) patchRaw(t *testing.T, body any) (int, string) {
	t.Helper()
	rawBody, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req, err := http.NewRequest(http.MethodPatch, f.env.server.URL+f.endpoint, bytes.NewReader(rawBody))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-LingTopo-Client", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PATCH %s: %v", f.endpoint, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var envelope struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &envelope)
	return resp.StatusCode, envelope.Message
}

func TestBatchLinkAttributesHTTPContract(t *testing.T) {
	f, ports := setupBatchLinkAttributesHTTP(t, "RJ45")
	defer f.env.cleanup()
	link := f.createLink(t, ports, map[string]any{"part_category": "rj45_cable", "fiber_type": "Cat6非屏蔽网线"})

	// Validation errors are 400 with Chinese messages.
	status, msg := f.patchRaw(t, map[string]any{"link_ids": []string{link.ID}})
	if status != http.StatusBadRequest || !strings.Contains(msg, "请至少勾选一项要批量修改的属性") {
		t.Fatalf("attribute-less request: status=%d message=%q", status, msg)
	}
	status, msg = f.patchRaw(t, map[string]any{"link_ids": []string{"  "}, "remark": "x"})
	if status != http.StatusBadRequest || !strings.Contains(msg, "请选择要修改的连线") {
		t.Fatalf("empty selection: status=%d message=%q", status, msg)
	}
	status, msg = f.patchRaw(t, map[string]any{"link_ids": []string{link.ID}, "link_usage": "bogus"})
	if status != http.StatusBadRequest || !strings.Contains(msg, "不支持的链路用途") {
		t.Fatalf("invalid usage: status=%d message=%q", status, msg)
	}
	status, msg = f.patchRaw(t, map[string]any{"link_ids": []string{link.ID}, "tag_op": "merge", "tags": []string{"x"}})
	if status != http.StatusBadRequest || !strings.Contains(msg, "仅支持 append、remove 或 replace") {
		t.Fatalf("invalid tag_op: status=%d message=%q", status, msg)
	}

	// Full attribute batch edit: usage, group, remark, tags and unknown-ID tolerance.
	var result struct {
		AffectedCount int      `json:"affected_count"`
		MediaWarnings []string `json:"media_warnings"`
	}
	status = f.env.doJSON(http.MethodPatch, f.endpoint, map[string]any{
		"link_ids":   []string{link.ID, "lnk_missing"},
		"link_usage": "MGMT",
		"link_group": "  G-API  ",
		"remark":     "  api remark  ",
		"tag_op":     "append",
		"tags":       []string{"A", "a", "B"},
	}, &result)
	if status != http.StatusOK || result.AffectedCount != 1 || result.MediaWarnings == nil || len(result.MediaWarnings) != 0 {
		t.Fatalf("attribute batch edit: status=%d result=%+v", status, result)
	}
	links := f.readLinks(t)
	if len(links) != 1 {
		t.Fatalf("links after edit: %d", len(links))
	}
	l := links[0]
	if l.LinkUsage != "mgmt" || l.LinkGroup != "G-API" || l.Remark != "api remark" || strings.Join(l.Tags, ",") != "A,B" || l.CableLength != nil || l.PartCategory != "rj45_cable" || l.FiberType != "Cat6非屏蔽网线" {
		t.Fatalf("attribute batch edit mismatch: %+v", l)
	}

	// Present-empty link_group / remark clear those fields; omitted link_usage and tags survive.
	status = f.env.doJSON(http.MethodPatch, f.endpoint, map[string]any{
		"link_ids":   []string{link.ID},
		"link_group": "",
		"remark":     "",
	}, &result)
	if status != http.StatusOK || result.AffectedCount != 1 {
		t.Fatalf("clear fields: status=%d result=%+v", status, result)
	}
	l = f.readLinks(t)[0]
	if l.LinkGroup != "" || l.Remark != "" || l.LinkUsage != "mgmt" || strings.Join(l.Tags, ",") != "A,B" || l.CableLength != nil {
		t.Fatalf("present-empty clear mismatch: %+v", l)
	}

	// tag_op replace with [] clears the tag list.
	status = f.env.doJSON(http.MethodPatch, f.endpoint, map[string]any{
		"link_ids": []string{link.ID},
		"tag_op":   "replace",
		"tags":     []string{},
	}, &result)
	if status != http.StatusOK || result.AffectedCount != 1 {
		t.Fatalf("clear tags: status=%d result=%+v", status, result)
	}
	if l = f.readLinks(t)[0]; len(l.Tags) != 0 || l.CableLength != nil {
		t.Fatalf("clear tags mismatch: %+v", l)
	}

	// Unknown IDs only: 200 with zero affected.
	status = f.env.doJSON(http.MethodPatch, f.endpoint, map[string]any{
		"link_ids": []string{"lnk_unknown"},
		"remark":   "nobody",
	}, &result)
	if status != http.StatusOK || result.AffectedCount != 0 || result.MediaWarnings == nil {
		t.Fatalf("unknown IDs: status=%d result=%+v", status, result)
	}
}

func TestBatchLinkAttributesHTTPMediaForceOverride(t *testing.T) {
	f, ports := setupBatchLinkAttributesHTTP(t, "SFP+")
	defer f.env.cleanup()
	link := f.createLink(t, ports, map[string]any{
		"part_category":  "optic_fiber",
		"src_optic_type": "10G-SFP+-SR (多模)",
		"dst_optic_type": "10G-SFP+-SR (多模)",
		"fiber_type":     "LC-LC OM3多模双芯光纤",
	})
	if link.CableLength != nil || link.SrcOpticType != "10G-SFP+-SR (多模)" {
		t.Fatalf("unexpected created optic link: %+v", link)
	}

	// SM optic + MM fiber is blocked without force_override; the message feeds the force dialog.
	req := map[string]any{
		"link_ids":       []string{link.ID},
		"update_media":   true,
		"part_category":  "optic_fiber",
		"src_optic_type": "10G-SFP+-LR (单模10km)",
		"dst_optic_type": "10G-SFP+-LR (单模10km)",
		"fiber_type":     "LC-LC OM3多模双芯光纤",
	}
	status, msg := f.patchRaw(t, req)
	if status != http.StatusBadRequest || !strings.Contains(msg, "介质校验不通过") {
		t.Fatalf("blocked media update: status=%d message=%q", status, msg)
	}
	if l := f.readLinks(t)[0]; l.SrcOpticType != "10G-SFP+-SR (多模)" || l.DstOpticType != "10G-SFP+-SR (多模)" || l.FiberType != "LC-LC OM3多模双芯光纤" || l.CableLength != nil {
		t.Fatalf("blocked media update changed the link: %+v", l)
	}

	// force_override confirms and applies the media bundle; cable_length stays nil.
	req["force_override"] = true
	var result struct {
		AffectedCount int      `json:"affected_count"`
		MediaWarnings []string `json:"media_warnings"`
	}
	if status := f.env.doJSON(http.MethodPatch, f.endpoint, req, &result); status != http.StatusOK || result.AffectedCount != 1 || result.MediaWarnings == nil {
		t.Fatalf("force_override media update: status=%d result=%+v", status, result)
	}
	l := f.readLinks(t)[0]
	if l.SrcOpticType != "10G-SFP+-LR (单模10km)" || l.DstOpticType != "10G-SFP+-LR (单模10km)" || l.FiberType != "LC-LC OM3多模双芯光纤" || l.PartCategory != "optic_fiber" || l.CableLength != nil {
		t.Fatalf("force_override media update mismatch: %+v", l)
	}
}
