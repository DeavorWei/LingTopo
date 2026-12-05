package api_test

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

func TestExportDownloadReportsHistoryFailureWithoutDiscardingFile(t *testing.T) {
	env := setupTestServer(t, 1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]string{"name": "导出维护回归"}, &project); status != http.StatusOK {
		t.Fatalf("create project: %d", status)
	}
	historyDir := filepath.Join(env.cfg.ExportsDir, "history", project.ID)
	if err := os.MkdirAll(historyDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(historyDir, "history.json"), []byte("{broken"), 0644); err != nil {
		t.Fatal(err)
	}
	endpoints := []struct {
		method, path string
		workbook     bool
	}{
		{http.MethodPost, "/export/lld", true},
		{http.MethodGet, "/export/port-allocation", true},
		{http.MethodGet, "/export/cable-labels", true},
		{http.MethodGet, "/export/racks/svg", false},
	}
	for _, endpoint := range endpoints {
		t.Run(endpoint.path, func(t *testing.T) {
			req, err := http.NewRequest(endpoint.method, fmt.Sprintf("%s/api/v1/projects/%s%s", env.server.URL, project.ID, endpoint.path), nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-LingTopo-Client", "1")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("download status=%d body=%s", resp.StatusCode, data)
			}
			if resp.Header.Get("Content-Disposition") == "" {
				t.Fatal("missing download filename")
			}
			warning := resp.Header.Get("X-LingTopo-Warning")
			if warning == "" {
				t.Fatal("history failure was hidden from download response")
			}
			for _, ch := range warning {
				if ch < 32 || ch > 126 {
					t.Fatalf("warning is not HTTP-safe: %q", warning)
				}
			}
			decoded, err := url.PathUnescape(warning)
			if err != nil || !strings.Contains(decoded, "导出历史未能保存") {
				t.Fatalf("warning=%q err=%v", decoded, err)
			}
			if endpoint.workbook {
				workbook, err := excelize.OpenReader(bytes.NewReader(data))
				if err != nil {
					t.Fatalf("download is not an XLSX workbook: %v", err)
				}
				if err := workbook.Close(); err != nil {
					t.Fatal(err)
				}
			} else if !bytes.Contains(data, []byte("<svg")) {
				t.Fatalf("download is not SVG: %s", data)
			}
		})
	}
}

func TestExportDownloadHealthyHistoryHasNoWarning(t *testing.T) {
	env := setupTestServer(t, 1024*1024)
	defer env.cleanup()
	var project model.ProjectRegistry
	if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]string{"name": "正常导出回归"}, &project); status != http.StatusOK {
		t.Fatalf("create project: %d", status)
	}
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/projects/%s/export/port-allocation", env.server.URL, project.ID), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-LingTopo-Client", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("download status=%d", resp.StatusCode)
	}
	if warning := resp.Header.Get("X-LingTopo-Warning"); warning != "" {
		t.Fatalf("unexpected warning: %q", warning)
	}
	var history []model.ExportHistoryItem
	if status := env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/exports/history", project.ID), nil, &history); status != http.StatusOK || len(history) != 1 {
		t.Fatalf("history status=%d count=%d", status, len(history))
	}
}
