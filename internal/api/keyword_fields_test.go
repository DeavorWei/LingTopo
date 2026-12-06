package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

func TestKeywordFieldHTTPNonemptyScopesAndExportParity(t *testing.T) {
	env := setupTestServer(t, 10*1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]any{"name": "Selected field HTTP rows"}, &project); code != http.StatusOK {
		t.Fatalf("project=%d", code)
	}
	base := fmt.Sprintf("/api/v1/projects/%s", project.ID)
	var a, b model.ProjectDevice
	for _, tc := range []struct {
		hostname, room, ip string
		result             *model.ProjectDevice
	}{
		{"Host+&#中文", "源机房", "10.91.2.3", &a}, {"10.91.2.3", "目的机房", "", &b},
	} {
		if code := env.doJSON(http.MethodPost, base+"/devices", map[string]any{"hostname": tc.hostname, "room": tc.room, "mgmt_ip": tc.ip, "tags": []string{"Tag+&#中文"}, "template_id": "builtin_sw_24ge_4x"}, tc.result); code != http.StatusOK {
			t.Fatalf("device=%d", code)
		}
	}
	pdb, err := env.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	var aID, bID, aName, bName string
	if err = pdb.QueryRow("SELECT id,port_name FROM device_interfaces WHERE device_id=? ORDER BY port_index,id LIMIT 1", a.ID).Scan(&aID, &aName); err != nil {
		t.Fatal(err)
	}
	if err = pdb.QueryRow("SELECT id,port_name FROM device_interfaces WHERE device_id=? ORDER BY port_index,id LIMIT 1", b.ID).Scan(&bID, &bName); err != nil {
		t.Fatal(err)
	}
	var links []model.ProjectLink
	group := "组+&#中文"
	if code := env.doJSON(http.MethodPost, base+"/links", map[string]any{"src_interface_id": aID, "dst_interface_id": bID, "link_group": group, "force_override": true}, &links); code != http.StatusOK || len(links) != 1 {
		t.Fatalf("links=%v code=%d", links, code)
	}
	aName, bName = "SrcPort+&#中文", "DstPort+&#中文"
	for _, port := range []struct{ id, name string }{{aID, aName}, {bID, bName}} {
		if _, err := pdb.Exec("UPDATE device_interfaces SET port_name=? WHERE id=?", port.name, port.id); err != nil {
			t.Fatal(err)
		}
	}
	request := func(path string, query url.Values) (int, http.Header, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, env.server.URL+base+path+"?"+query.Encode(), nil)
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
	assertSet := func(got, want []string) {
		t.Helper()
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("rows=%q want=%q", got, want)
		}
	}
	for _, mode := range []string{"text", "regex"} {
		for _, tc := range []struct {
			scope, field, value string
			ids, keys           []string
		}{
			{"devices", "tags", "Tag+&#中文", []string{a.ID, b.ID}, []string{a.Hostname, b.Hostname}},
			{"devices", "hostname", "Tag+&#中文", []string{}, []string{}},
			{"links", "link_group", group, []string{links[0].ID}, []string{a.Hostname + "/" + b.Hostname}},
			{"links", "src_hostname", group, []string{}, []string{}},
			{"oob", "mgmt_ip", "10.91.2.3", []string{a.ID}, []string{a.Hostname}},
			{"oob", "room", "10.91.2.3", []string{}, []string{}},
			{"ports", "peer_hostname", a.Hostname, []string{bID}, []string{b.Hostname + "/" + bName}},
			{"ports", "peer_hostname", b.Hostname, []string{aID}, []string{a.Hostname + "/" + aName}},
			{"ports", "peer_port_name", bName, []string{aID}, []string{a.Hostname + "/" + aName}},
			{"ports", "peer_port_name", group, []string{}, []string{}},
		} {
			t.Run(mode+"/"+tc.scope+"/"+tc.field+"/"+tc.value, func(t *testing.T) {
				keyword := strings.ToLower(tc.value)
				if mode == "regex" {
					keyword = "^" + regexp.QuoteMeta(tc.value) + "$"
				}
				query := url.Values{"scope": {tc.scope}, "tab": {tc.scope}, "keyword_mode": {mode}, "keyword_field": {tc.field}, "keyword": {keyword}}
				path := "/filter-matches"
				if tc.scope == "ports" {
					path = "/interfaces"
				}
				status, _, body := request(path, query)
				if status != http.StatusOK {
					t.Fatalf("list status=%d body=%s", status, body)
				}
				var result struct {
					Code int
					Data struct {
						IDs          []string
						KeywordField string `json:"keyword_field"`
						Items        []model.ProjectInterfaceRow
						Total        int
						FreeCount    int `json:"free_count"`
					}
				}
				if err := json.Unmarshal(body, &result); err != nil {
					t.Fatal(err)
				}
				if result.Code != 0 {
					t.Fatalf("list=%s", body)
				}
				ids := result.Data.IDs
				if tc.scope == "ports" {
					ids = []string{}
					for _, row := range result.Data.Items {
						ids = append(ids, row.ID)
					}
					if result.Data.Total != len(tc.ids) || result.Data.FreeCount != 0 {
						t.Fatalf("port totals=%s", body)
					}
				} else if result.Data.KeywordField != tc.field {
					t.Fatalf("field=%s", body)
				}
				assertSet(ids, append([]string{}, tc.ids...))
				for _, path := range []string{"/export/table/" + tc.scope, "/export/table"} {
					status, headers, body := request(path, query)
					if status != http.StatusOK || headers.Get("Content-Disposition") == "" {
						t.Fatalf("export=%d body=%s", status, body)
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
					if len(rows) == 0 {
						t.Fatal("missing export headers")
					}
					keys := []string{}
					for _, row := range rows[1:] {
						mapped := map[string]string{}
						for i, value := range row {
							if i < len(rows[0]) {
								mapped[rows[0][i]] = value
							}
						}
						switch tc.scope {
						case "links":
							keys = append(keys, mapped["源设备名称"]+"/"+mapped["目的设备名称"])
						case "ports":
							keys = append(keys, mapped["设备名称"]+"/"+mapped["端口名称"])
						default:
							keys = append(keys, mapped["设备名称"])
						}
					}
					assertSet(keys, append([]string{}, tc.keys...))
				}
			})
		}
	}
}
