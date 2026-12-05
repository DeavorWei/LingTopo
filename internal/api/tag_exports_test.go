package api_test

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

// Exercise the real route binding and workbook bytes, including the route alias.
func TestProjectTagFilteredExportAPI(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Filtered exports"}, &project); code != http.StatusOK {
		t.Fatalf("create project: %d", code)
	}
	base := fmt.Sprintf("/api/v1/projects/%s", project.ID)
	devices := make(map[string]model.ProjectDevice)
	for _, item := range []struct {
		host string
		tags []string
	}{
		{"EXPORT-LAN", []string{"LAN", "研发,办公"}},
		{"EXPORT-VLAN", []string{"VLAN10"}},
	} {
		var device model.ProjectDevice
		body := map[string]any{"hostname": item.host, "template_id": "builtin_sw_24ge_4x", "tags": item.tags}
		if code := env.doJSON(http.MethodPost, base+"/devices", body, &device); code != http.StatusOK {
			t.Fatalf("create device: %d", code)
		}
		devices[item.host] = device
	}
	lan, vlan := devices["EXPORT-LAN"], devices["EXPORT-VLAN"]
	for _, tc := range []struct {
		name, path string
		query      url.Values
		count      int
		host       string
	}{
		{"exact comma label", "/export/table/devices", url.Values{"tags": {`["研发,办公"]`}}, 1, lan.Hostname},
		{"legacy route and tag", "/export/table", url.Values{"tab": {"devices"}, "tag": {"LAN"}}, 1, lan.Hostname},
		{"all tagged ports", "/export/table/ports", url.Values{"tags": {`["LAN"]`}, "device_id": {lan.ID}, "occupied": {"free"}}, lan.TotalPorts, lan.Hostname},
		{"device id constraint", "/export/table/ports", url.Values{"tags": {`["LAN"]`}, "device_id": {vlan.ID}}, 0, ""},
		{"occupied constraint", "/export/table/ports", url.Values{"tags": {`["LAN"]`}, "occupied": {"used"}}, 0, ""},
		{"rate constraint", "/export/table/ports", url.Values{"tags": {`["LAN"]`}, "port_rate": {"999T"}}, 0, ""},
		{"connector constraint", "/export/table/ports", url.Values{"tags": {`["LAN"]`}, "connector": {"NO-CONNECTOR"}}, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, env.server.URL+base+tc.path+"?"+tc.query.Encode(), nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-LingTopo-Client", "1")
			response, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			data, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != http.StatusOK {
				t.Fatalf("download: %d %s", response.StatusCode, data)
			}
			if response.Header.Get("Content-Disposition") == "" {
				t.Fatal("missing download filename")
			}
			workbook, err := excelize.OpenReader(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			defer workbook.Close()
			sheets := workbook.GetSheetList()
			if len(sheets) != 1 {
				t.Fatalf("unexpected sheets: %v", sheets)
			}
			rows, err := workbook.GetRows(sheets[0])
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != tc.count+1 {
				t.Fatalf("exported rows=%d, want=%d", len(rows)-1, tc.count)
			}
			hostColumn := -1
			for i, header := range rows[0] {
				if header == "设备名称" {
					hostColumn = i
					break
				}
			}
			if hostColumn < 0 {
				t.Fatalf("missing hostname column: %v", rows[0])
			}
			for _, row := range rows[1:] {
				if len(row) <= hostColumn || row[hostColumn] != tc.host {
					t.Fatalf("unexpected device row: %v", row)
				}
			}
		})
	}
}
