package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

func TestKeywordRegexRoutes(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Regex route regression"}, &project); code != http.StatusOK {
		t.Fatalf("create project: %d", code)
	}
	base := fmt.Sprintf("/api/v1/projects/%s", project.ID)
	request := func(path string, query url.Values) (int, http.Header, []byte) {
		t.Helper()
		response, err := http.Get(env.server.URL + base + path + "?" + query.Encode())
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
	// Validate before scanning, even with no devices and on both export aliases.
	for _, route := range []struct {
		path  string
		query url.Values
	}{
		{"/filter-matches", url.Values{"scope": {"devices"}}},
		{"/filter-matches", url.Values{"scope": {"links"}}},
		{"/filter-matches", url.Values{"scope": {"oob"}}},
		{"/interfaces", url.Values{}},
		{"/export/table/devices", url.Values{}},
		{"/export/table/links", url.Values{}},
		{"/export/table/ports", url.Values{}},
		{"/export/table/oob", url.Values{}},
		{"/export/table", url.Values{"tab": {"devices"}}},
	} {
		for _, invalid := range []struct{ mode, keyword, kind, field string }{
			{"regex", "(", "invalid_regex", "keyword"},
			{"regex", "(?=SW)", "invalid_regex", "keyword"},
			{"regex", strings.Repeat("汉", 171), "keyword_too_long", "keyword"},
			{"javascript", "SW", "invalid_keyword_mode", "keyword_mode"},
		} {
			t.Run(route.path+"/"+route.query.Get("scope")+"/"+invalid.kind, func(t *testing.T) {
				query := url.Values{}
				for key, values := range route.query {
					query[key] = append([]string(nil), values...)
				}
				query.Set("keyword_mode", invalid.mode)
				query.Set("keyword", invalid.keyword)
				status, headers, body := request(route.path, query)
				var result struct {
					Code int
					Data struct{ Kind, Field string }
				}
				if err := json.Unmarshal(body, &result); err != nil {
					t.Fatalf("expected JSON: %v: %s", err, body)
				}
				if status != http.StatusBadRequest || result.Code == 0 || result.Data.Kind != invalid.kind || result.Data.Field != invalid.field {
					t.Fatalf("invalid response: status=%d body=%s", status, body)
				}
				if headers.Get("Content-Disposition") != "" {
					t.Fatal("validation error must not be a download")
				}
			})
		}
	}
	// Empty regex input removes only the keyword constraint; empty projects still
	// return a non-null ID array and the normalized mode for every local scope.
	for _, scope := range []string{"devices", "links", "oob"} {
		t.Run("empty-success/"+scope, func(t *testing.T) {
			status, _, body := request("/filter-matches", url.Values{"scope": {scope}, "keyword_mode": {"regex"}, "keyword": {""}})
			var result struct {
				Code int
				Data struct {
					Scope       string
					KeywordMode string `json:"keyword_mode"`
					IDs         []string
				}
			}
			if err := json.Unmarshal(body, &result); err != nil {
				t.Fatal(err)
			}
			if status != http.StatusOK || result.Code != 0 || result.Data.Scope != scope || result.Data.KeywordMode != "regex" || result.Data.IDs == nil || len(result.Data.IDs) != 0 {
				t.Fatalf("empty successful match response: %d %s", status, body)
			}
		})
	}
	status, _, body := request("/filter-matches", url.Values{"scope": {"ports"}})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid scope: %d %s", status, body)
	}

	var target model.ProjectDevice
	if code := env.doJSON(http.MethodPost, base+"/devices", map[string]any{"hostname": "SW+&#中文", "template_id": "builtin_sw_24ge_4x", "tags": []string{"业务网"}}, &target); code != http.StatusOK {
		t.Fatalf("create device: %d", code)
	}
	var other model.ProjectDevice
	if code := env.doJSON(http.MethodPost, base+"/devices", map[string]any{"hostname": "SW-OTHER", "template_id": "builtin_sw_24ge_4x"}, &other); code != http.StatusOK {
		t.Fatalf("create second device: %d", code)
	}
	pattern := "^sw\\+&#中文$"
	query := url.Values{"scope": {"devices"}, "keyword_mode": {"regex"}, "keyword": {pattern}}
	status, _, body = request("/filter-matches", query)
	var matches struct {
		Code int
		Data struct {
			Scope string
			IDs   []string
		}
	}
	if err := json.Unmarshal(body, &matches); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || matches.Code != 0 || matches.Data.Scope != "devices" || !reflect.DeepEqual(matches.Data.IDs, []string{target.ID}) {
		t.Fatalf("raw regex result: %d %s", status, body)
	}
	query.Set("keyword", "^SW-")
	query.Del("keyword_mode")
	status, _, body = request("/filter-matches", query)
	if err := json.Unmarshal(body, &matches); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || len(matches.Data.IDs) != 0 || matches.Data.IDs == nil {
		t.Fatalf("default mode must be text, with an array: %d %s", status, body)
	}

	query = url.Values{"keyword_mode": {"regex"}, "keyword": {pattern}}
	for _, path := range []string{"/export/table/devices", "/export/table"} {
		query.Set("tab", "devices")
		status, headers, body := request(path, query)
		if status != http.StatusOK || headers.Get("Content-Disposition") == "" {
			t.Fatalf("export: %d %s", status, body)
		}
		workbook, err := excelize.OpenReader(bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		rows, err := workbook.GetRows(workbook.GetSheetList()[0])
		_ = workbook.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 {
			t.Fatalf("filtered export rows=%d", len(rows)-1)
		}
		found := false
		for _, cell := range rows[1] {
			if cell == target.Hostname {
				found = true
			}
			if cell == other.Hostname {
				t.Fatal("unmatched device exported")
			}
		}
		if !found {
			t.Fatalf("missing exact match in workbook: %v", rows[1])
		}
	}
}
