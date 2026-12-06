package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

// Exercise route binding independently from service tests. In particular, an
// ignored keyword_field would turn every invalid-field request into a success.
func TestKeywordFieldHTTPContract(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Keyword field contract"}, &project); status != http.StatusOK {
		t.Fatalf("create project: %d", status)
	}
	base := fmt.Sprintf("%s/api/v1/projects/%s", env.server.URL, project.ID)
	request := func(path string, query url.Values) (int, http.Header, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, base+path+"?"+query.Encode(), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-LingTopo-Client", "1")
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, response.Header, body
	}
	workbookRows := func(headers http.Header, body []byte) [][]string {
		t.Helper()
		if headers.Get("Content-Disposition") == "" {
			t.Fatal("successful export must provide a download filename")
		}
		workbook, err := excelize.OpenReader(bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer workbook.Close()
		sheets := workbook.GetSheetList()
		if len(sheets) != 1 {
			t.Fatalf("unexpected exported sheets: %v", sheets)
		}
		rows, err := workbook.GetRows(sheets[0])
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}

	catalog := []struct {
		scope, crossScope string
		fields            []string
	}{
		{"devices", "peer_hostname", []string{"", "all", "hostname", "mgmt_ip", "model", "serial_no", "region", "room", "cabinet", "role", "tier", "tags"}},
		{"links", "mgmt_ip", []string{"", "all", "src_hostname", "dst_hostname", "src_port_name", "dst_port_name", "src_room", "dst_room", "src_optic_type", "dst_optic_type", "link_usage", "link_group"}},
		{"ports", "cabinet", []string{"", "all", "hostname", "device_model", "room", "port_name", "port_rate", "connector", "peer_hostname", "peer_port_name"}},
		{"oob", "tags", []string{"", "all", "hostname", "mgmt_ip", "room"}},
	}
	for _, scope := range catalog {
		listPath := "/filter-matches"
		if scope.scope == "ports" {
			listPath = "/interfaces"
		}
		for _, mode := range []string{"text", "regex"} {
			for _, field := range scope.fields {
				t.Run("empty-valid/"+scope.scope+"/"+mode+"/"+field, func(t *testing.T) {
					query := url.Values{"scope": {scope.scope}, "keyword_mode": {mode}, "keyword_field": {field}, "keyword": {""}}
					status, _, body := request(listPath, query)
					var result struct {
						Code int
						Data struct {
							IDs       []string
							Items     []json.RawMessage
							Total     int
							FreeCount int `json:"free_count"`
						}
					}
					if err := json.Unmarshal(body, &result); err != nil {
						t.Fatal(err)
					}
					if status != http.StatusOK || result.Code != 0 {
						t.Fatalf("valid field on empty project: %d %s", status, body)
					}
					if scope.scope == "ports" {
						if result.Data.Items == nil || len(result.Data.Items) != 0 || result.Data.Total != 0 || result.Data.FreeCount != 0 {
							t.Fatalf("empty interface result: %s", body)
						}
					} else if result.Data.IDs == nil || len(result.Data.IDs) != 0 {
						t.Fatalf("empty filter result must contain an ID array: %s", body)
					}
				})
			}
			for _, path := range []string{listPath, "/export/table/" + scope.scope, "/export/table"} {
				for _, field := range []string{"unknown_field", scope.crossScope, "hostname) OR 1=1 --"} {
					for _, keyword := range []string{"", "B$"} {
						t.Run("invalid/"+scope.scope+"/"+mode+path+"/"+field+"/"+keyword, func(t *testing.T) {
							query := url.Values{"scope": {scope.scope}, "tab": {scope.scope}, "keyword_mode": {mode}, "keyword_field": {field}, "keyword": {keyword}}
							status, headers, body := request(path, query)
							var result struct {
								Code int
								Data struct{ Kind, Field string }
							}
							if err := json.Unmarshal(body, &result); err != nil {
								t.Fatalf("validation must return JSON: %v", err)
							}
							if status != http.StatusBadRequest || result.Code == 0 || result.Data.Kind != "invalid_keyword_field" || result.Data.Field != "keyword_field" {
								t.Fatalf("invalid field response: status=%d body=%s", status, body)
							}
							if headers.Get("Content-Disposition") != "" {
								t.Fatal("invalid field must not start a download")
							}
						})
					}
				}
				if path == listPath {
					continue
				}
				t.Run("empty-export/"+scope.scope+"/"+mode+path, func(t *testing.T) {
					query := url.Values{"tab": {scope.scope}, "keyword_mode": {mode}, "keyword_field": {scope.fields[len(scope.fields)-1]}}
					status, headers, body := request(path, query)
					if status != http.StatusOK {
						t.Fatalf("empty filtered export: %d %s", status, body)
					}
					if rows := workbookRows(headers, body); len(rows) != 1 {
						t.Fatalf("empty export must contain only the header: %v", rows)
					}
				})
			}
		}
	}

	// The reported B$ case must be explained by the cabinet value, rather than
	// any special treatment of hyphens or an incorrectly interpreted end anchor.
	var device model.ProjectDevice
	if status := env.doJSON(http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/devices", project.ID), map[string]any{
		"hostname": "ATCB111-RackB-LCD-Drawer", "template_id": "builtin_sw_24ge_4x", "cabinet": "Rack B",
	}, &device); status != http.StatusOK {
		t.Fatalf("create regression device: %d", status)
	}
	for _, mode := range []string{"text", "regex"} {
		keyword := "Rack B"
		if mode == "regex" {
			keyword = "B$"
		}
		for _, field := range []string{"omitted", "", "all", "hostname", "cabinet"} {
			t.Run("reported-device/"+mode+"/"+field, func(t *testing.T) {
				query := url.Values{"scope": {"devices"}, "tab": {"devices"}, "keyword_mode": {mode}, "keyword": {keyword}}
				if field != "omitted" {
					query.Set("keyword_field", field)
				}
				status, _, body := request("/filter-matches", query)
				var result struct {
					Code int
					Data struct{ IDs []string }
				}
				if err := json.Unmarshal(body, &result); err != nil {
					t.Fatal(err)
				}
				want := []string{device.ID}
				if field == "hostname" {
					want = []string{}
				}
				if status != http.StatusOK || result.Code != 0 || !reflect.DeepEqual(result.Data.IDs, want) {
					t.Fatalf("reported device: status=%d body=%s want=%v", status, body, want)
				}
				for _, path := range []string{"/export/table/devices", "/export/table"} {
					status, headers, body := request(path, query)
					if status != http.StatusOK {
						t.Fatalf("regression export: %d %s", status, body)
					}
					rows := workbookRows(headers, body)
					if len(rows) != len(want)+1 {
						t.Fatalf("export and list disagree for %s: rows=%v IDs=%v", path, rows, want)
					}
					if len(want) > 0 {
						found := false
						for _, cell := range rows[1] {
							if cell == device.Hostname {
								found = true
							}
						}
						if !found {
							t.Fatalf("matching device missing from export: %v", rows)
						}
					}
				}
			})
		}
	}
}
