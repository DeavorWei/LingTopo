//go:build windows

package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

// Use a real Windows sharing violation to fail retention cleanup after a usable
// SQLite snapshot exists. No production bypass or mocked service return is used.
func TestBackupMaintenanceHTTPPreservesSuccessfulOperations(t *testing.T) {
	for _, operation := range []string{"create", "restore", "empty", "empty_sql_failure"} {
		t.Run(operation, func(t *testing.T) {
			env := setupTestServer(t, 1<<20)
			defer env.cleanup()
			var project model.ProjectRegistry
			if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]string{"name": "维护警告原工程"}, &project); status != http.StatusOK {
				t.Fatalf("create project: %d", status)
			}
			base := "/api/v1/projects/" + project.ID
			var target model.BackupItem
			if status := env.doJSON(http.MethodPost, base+"/backups", nil, &target); status != http.StatusOK || target.ID == "" {
				t.Fatalf("initial usable backup: status=%d backup=%+v", status, target)
			}
			if operation == "restore" {
				if status := env.doJSON(http.MethodPut, base, map[string]string{"name": "恢复前新名称"}, nil); status != http.StatusOK {
					t.Fatalf("change live project metadata: %d", status)
				}
			}
			if strings.HasPrefix(operation, "empty") {
				var device model.ProjectDevice
				if status := env.doJSON(http.MethodPost, base+"/devices", map[string]string{"hostname": "recycled", "template_id": "builtin_sw_24ge_4x"}, &device); status != http.StatusOK {
					t.Fatalf("create recycle fixture: %d", status)
				}
				if status := env.doJSON(http.MethodDelete, base+"/devices/"+device.ID, nil, nil); status != http.StatusOK {
					t.Fatalf("delete recycle fixture: %d", status)
				}
				if operation == "empty_sql_failure" {
					db, err := env.projMgr.GetProjectDB(project.ID)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := db.Exec("CREATE TRIGGER fail_empty BEFORE DELETE ON recycle_bin_items BEGIN SELECT RAISE(ABORT, 'injected recycle deletion failure'); END"); err != nil {
						t.Fatal(err)
					}
				}
			}
			backupDir := filepath.Join(env.cfg.BackupsDir, project.ID)
			var lockedPath string
			for i := 0; i < 20; i++ {
				path := filepath.Join(backupDir, fmt.Sprintf("old-%02d.ltopo", i))
				if err := os.WriteFile(path, []byte("retention-only fixture"), 0644); err != nil {
					t.Fatal(err)
				}
				at := time.Date(2000, 1, 1, 0, i, 0, 0, time.UTC)
				if err := os.Chtimes(path, at, at); err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					lockedPath = path
				}
			}
			widePath, err := syscall.UTF16PtrFromString(lockedPath)
			if err != nil {
				t.Fatal(err)
			}
			handle, err := syscall.CreateFile(widePath, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer syscall.CloseHandle(handle)
			method, endpoint := http.MethodPost, base+"/backups"
			if operation == "restore" {
				endpoint += "/" + target.ID + "/restore"
			}
			if strings.HasPrefix(operation, "empty") {
				method, endpoint = http.MethodDelete, base+"/recycle-bin"
			}
			req, err := http.NewRequest(method, env.server.URL+endpoint, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-LingTopo-Client", "1")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if operation == "empty_sql_failure" {
				if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("X-LingTopo-Warning") != "" || !strings.Contains(string(raw), "injected recycle deletion failure") {
					t.Fatalf("mutation failure disguised as successful maintenance warning: status=%d header=%q body=%s", resp.StatusCode, resp.Header.Get("X-LingTopo-Warning"), raw)
				}
			} else {
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("successful operation status=%d body=%s", resp.StatusCode, raw)
				}
				header := resp.Header.Get("X-LingTopo-Warning")
				for _, ch := range header {
					if ch < 32 || ch > 126 {
						t.Fatalf("unsafe HTTP warning: %q", header)
					}
				}
				warning, err := url.PathUnescape(header)
				if err != nil || !strings.Contains(warning, "已完整创建") || !strings.Contains(warning, "清理失败") || !strings.Contains(warning, "old-00.ltopo") {
					t.Fatalf("missing retention warning: %q err=%v", warning, err)
				}
				var envelope struct {
					Code int
					Data json.RawMessage
				}
				if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Code != 0 {
					t.Fatalf("bad success envelope: %s %v", raw, err)
				}
				if operation == "create" {
					var item model.BackupItem
					if err := json.Unmarshal(envelope.Data, &item); err != nil || item.ID == "" || item.SizeBytes == 0 {
						t.Fatalf("usable backup omitted: %s %v", envelope.Data, err)
					}
					check, err := database.OpenExistingSQLite(filepath.Join(backupDir, item.ID), true)
					if err != nil {
						t.Fatal(err)
					}
					var result string
					checkErr := check.QueryRow("PRAGMA quick_check").Scan(&result)
					closeErr := check.Close()
					if checkErr != nil || closeErr != nil || result != "ok" {
						t.Fatalf("new backup unusable: %s %v %v", result, checkErr, closeErr)
					}
				} else {
					var result struct {
						Restored bool
						Emptied  bool
						Warnings []string `json:"maintenance_warnings"`
					}
					if err := json.Unmarshal(envelope.Data, &result); err != nil || len(result.Warnings) != 1 || result.Warnings[0] != warning || (operation == "restore" && !result.Restored) || (operation == "empty" && !result.Emptied) {
						t.Fatalf("JSON success/warning contract mismatch: %s %v", envelope.Data, err)
					}
				}
			}
			if operation == "restore" {
				var restored model.ProjectRegistry
				if status := env.doJSON(http.MethodGet, base, nil, &restored); status != http.StatusOK || restored.Name != project.Name {
					t.Fatalf("restore was only reported, not applied: status=%d project=%+v", status, restored)
				}
			}
			if strings.HasPrefix(operation, "empty") {
				db, err := env.projMgr.GetProjectDB(project.ID)
				if err != nil {
					t.Fatal(err)
				}
				var count int
				if err := db.QueryRow("SELECT COUNT(*) FROM recycle_bin_items").Scan(&count); err != nil {
					t.Fatal(err)
				}
				if (operation == "empty" && count != 0) || (operation == "empty_sql_failure" && count == 0) {
					t.Fatalf("recycle mutation outcome inconsistent: operation=%s count=%d", operation, count)
				}
			}
		})
	}
}
