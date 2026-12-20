package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

func TestServerPortColumnFilterSortAndExport(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()

	var project model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Column Filter Project"}, &project); code != http.StatusOK {
		t.Fatalf("create project: %d", code)
	}
	base := fmt.Sprintf("/api/v1/projects/%s", project.ID)

	// Fetch a builtin template with ports
	var templates []model.DeviceTemplate
	if code := env.doJSON(http.MethodGet, "/api/v1/device-center/templates", nil, &templates); code != http.StatusOK || len(templates) == 0 {
		t.Fatalf("list templates: %d count=%d", code, len(templates))
	}
	var tplID string
	for _, tpl := range templates {
		if tpl.FormFactor == "fixed" && tpl.TotalPorts >= 4 {
			tplID = tpl.ID
			break
		}
	}
	if tplID == "" {
		t.Fatalf("no suitable fixed template found")
	}

	var devA, devB, devC model.ProjectDevice
	if code := env.doJSON(http.MethodPost, base+"/devices", map[string]any{
		"hostname": "SW-10", "template_id": tplID, "room": "DC1", "cabinet": "A01", "mgmt_ip": "10.0.0.10",
	}, &devA); code != http.StatusOK {
		t.Fatalf("create devA: %d", code)
	}
	if code := env.doJSON(http.MethodPost, base+"/devices", map[string]any{
		"hostname": "SW-2", "template_id": tplID, "room": "DC1", "cabinet": "A02", "mgmt_ip": "10.0.0.2",
	}, &devB); code != http.StatusOK {
		t.Fatalf("create devB: %d", code)
	}
	if code := env.doJSON(http.MethodPost, base+"/devices", map[string]any{
		"hostname": "SW-EMPTY", "template_id": tplID, "room": "DC2", "cabinet": "B01", "mgmt_ip": "",
	}, &devC); code != http.StatusOK {
		t.Fatalf("create devC: %d", code)
	}

	// Update a few port rates directly in project DB to verify bandwidth sorting (100M < 1G < 10G < 100G < 400G)
	pdb, err := env.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatalf("get project db: %v", err)
	}
	var ifIDs []string
	rows, err := pdb.Query("SELECT id FROM device_interfaces WHERE device_id = ? ORDER BY port_index ASC LIMIT 4", devA.ID)
	if err != nil {
		t.Fatalf("query interfaces: %v", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ifIDs = append(ifIDs, id)
	}
	rows.Close()
	if len(ifIDs) < 4 {
		t.Fatalf("expected >=4 interfaces on devA, got %d", len(ifIDs))
	}
	customRates := []string{"100G", "100M", "400G", "25G"}
	for idx, rate := range customRates {
		supported := fmt.Sprintf(`[%q]`, rate)
		if _, err := pdb.Exec("UPDATE device_interfaces SET port_rate = ?, supported_rates_json = ? WHERE id = ?", rate, supported, ifIDs[idx]); err != nil {
			t.Fatalf("update rate: %v", err)
		}
	}

	// 1. Test /interfaces with col_filters + sort_by=port_rate asc across devA
	colFiltersJSON, _ := json.Marshal(map[string][]string{
		"hostname":  {"SW-10"},
		"port_rate": {"100M", "25G", "100G", "400G"},
	})
	q := url.Values{
		"col_filters": {string(colFiltersJSON)},
		"sort_by":     {"port_rate"},
		"sort_order":  {"asc"},
		"page":        {"1"},
		"page_size":   {"2"},
	}
	var page1 model.ProjectInterfacesPage
	if code := env.doJSON(http.MethodGet, base+"/interfaces?"+q.Encode(), nil, &page1); code != http.StatusOK {
		t.Fatalf("list ports page1: %d", code)
	}
	if page1.Total != 4 || len(page1.Items) != 2 {
		t.Fatalf("unexpected page1 total=%d len=%d", page1.Total, len(page1.Items))
	}
	if page1.Items[0].PortRate != "100M" || page1.Items[1].PortRate != "25G" {
		t.Fatalf("expected 100M then 25G on page 1, got %s, %s", page1.Items[0].PortRate, page1.Items[1].PortRate)
	}

	q.Set("page", "2")
	var page2 model.ProjectInterfacesPage
	if code := env.doJSON(http.MethodGet, base+"/interfaces?"+q.Encode(), nil, &page2); code != http.StatusOK {
		t.Fatalf("list ports page2: %d", code)
	}
	if len(page2.Items) < 2 || page2.Items[0].PortRate != "100G" || page2.Items[1].PortRate != "400G" {
		t.Fatalf("expected 100G then 400G on page 2, got %+v", page2.Items)
	}

	// 2. Test regex mode with col_filters + sort_by=port_rate desc
	qRegex := url.Values{
		"keyword":      {"^SW-10$"},
		"keyword_mode": {"regex"},
		"col_filters":  {string(colFiltersJSON)},
		"sort_by":      {"port_rate"},
		"sort_order":   {"desc"},
		"page":         {"1"},
		"page_size":    {"4"},
	}
	var regexPage model.ProjectInterfacesPage
	if code := env.doJSON(http.MethodGet, base+"/interfaces?"+qRegex.Encode(), nil, &regexPage); code != http.StatusOK {
		t.Fatalf("list ports regex: %d", code)
	}
	if len(regexPage.Items) < 4 || regexPage.Items[0].PortRate != "400G" || regexPage.Items[1].PortRate != "100G" {
		t.Fatalf("expected 400G, 100G first in regex desc sort, got %+v", regexPage.Items)
	}

	// 3. Test /interfaces/column-values cross-filtering (excludes target column itself)
	qVals := url.Values{
		"room":        {"DC1"},
		"col_filters": {`{"hostname":["SW-10"]}`},
		"column":      {"hostname"},
	}
	var vals model.ProjectInterfaceColumnValues
	if code := env.doJSON(http.MethodGet, base+"/interfaces/column-values?"+qVals.Encode(), nil, &vals); code != http.StatusOK {
		t.Fatalf("column-values hostname: %d", code)
	}
	// Under room=DC1, opening hostname must show BOTH SW-2 and SW-10 (excluding hostname's own filter), NOT SW-EMPTY (DC2)
	if vals.TotalDistinct != 2 || vals.Items[0].Value != "SW-2" || vals.Items[1].Value != "SW-10" {
		t.Fatalf("expected [SW-2, SW-10] under DC1 cross-filter, got %+v", vals)
	}

	// Invalid column name must return 400
	if code := env.doJSON(http.MethodGet, base+"/interfaces/column-values?column=bad_col", nil, nil); code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid column, got %d", code)
	}

	// 4. Test devices XLSX export with col_filters + sort_by=mgmt_ip asc (empty IP last)
	devExportQ := url.Values{
		"col_filters": {`{"hostname":["SW-10","SW-2","SW-EMPTY"]}`},
		"sort_by":     {"mgmt_ip"},
		"sort_order":  {"asc"},
	}
	resp, err := http.Get(env.server.URL + base + "/export/table/devices?" + devExportQ.Encode())
	if err != nil {
		t.Fatalf("export devices: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("export devices status %d: %s", resp.StatusCode, string(b))
	}
	xlsxBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatalf("open exported xlsx: %v", err)
	}
	defer f.Close()
	sheet := f.GetSheetName(0)
	sheetRows, err := f.GetRows(sheet)
	if err != nil {
		t.Fatalf("read rows: %v", err)
	}
	// Find header row with "设备名称" and check exported order: SW-2 (10.0.0.2), SW-10 (10.0.0.10), SW-EMPTY ("")
	hostCol := -1
	dataStart := -1
	for rIdx, r := range sheetRows {
		for cIdx, cell := range r {
			if cell == "设备名称" {
				hostCol = cIdx
				dataStart = rIdx + 1
				break
			}
		}
		if hostCol >= 0 {
			break
		}
	}
	if hostCol < 0 || dataStart+3 > len(sheetRows) {
		t.Fatalf("unexpected devices export sheet structure: rows=%d", len(sheetRows))
	}
	gotOrder := []string{
		sheetRows[dataStart][hostCol],
		sheetRows[dataStart+1][hostCol],
		sheetRows[dataStart+2][hostCol],
	}
	if gotOrder[0] != "SW-2" || gotOrder[1] != "SW-10" || gotOrder[2] != "SW-EMPTY" {
		t.Fatalf("expected exported device order [SW-2 SW-10 SW-EMPTY], got %v", gotOrder)
	}
}
