package api_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"lingtopo/internal/model"
)

func TestExportHistoryHTTPResumesDeletionWithoutExposingArtifact(t *testing.T) {
	for _, stage := range []string{"intent", "isolated", "indexed", "missing"} {
		t.Run(stage, func(t *testing.T) {
			env := setupTestServer(t, 1<<20)
			defer env.cleanup()
			var project, other model.ProjectRegistry
			for _, p := range []*model.ProjectRegistry{&project, &other} {
				if code := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]string{"name": "history-retry"}, p); code != http.StatusOK {
					t.Fatalf("create project: %d", code)
				}
			}
			base := fmt.Sprintf("/api/v1/projects/%s", project.ID)
			if code := env.doJSON(http.MethodGet, base+"/export/port-allocation", nil, nil); code != http.StatusOK {
				t.Fatalf("create export: %d", code)
			}
			var history []model.ExportHistoryItem
			if code := env.doJSON(http.MethodGet, base+"/exports/history", nil, &history); code != http.StatusOK || len(history) != 1 {
				t.Fatalf("history: %d %+v", code, history)
			}
			item := history[0]
			dir := filepath.Join(env.cfg.ExportsDir, "history", project.ID)
			original := filepath.Join(dir, item.DiskName)
			key := fmt.Sprintf("%x", sha256.Sum256([]byte(item.ID)))
			tombstone := filepath.Join(dir, ".deleting-"+key+".json")
			quarantine := filepath.Join(dir, ".deleted-"+key+".bin")
			index := filepath.Join(dir, "history.json")
			if stage != "missing" {
				raw, err := json.Marshal(map[string]any{"version": 1, "project_id": project.ID, "item": item})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(tombstone, raw, 0600); err != nil {
					t.Fatal(err)
				}
				if stage != "intent" {
					if err := os.Rename(original, quarantine); err != nil {
						t.Fatal(err)
					}
				}
				if stage == "indexed" {
					if err := os.WriteFile(index, []byte("[]"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			} else if err := os.Remove(original); err != nil {
				t.Fatal(err)
			}

			if code := env.doJSON(http.MethodGet, base+"/exports/history", nil, &history); code != http.StatusOK || len(history) != 0 {
				t.Fatalf("pending or missing artifact exposed: %d %+v", code, history)
			}
			if code := env.doJSON(http.MethodGet, base+"/exports/history/"+item.ID+"/download", nil, nil); code != http.StatusNotFound {
				t.Fatalf("pending or missing artifact downloadable: %d", code)
			}
			foreign := fmt.Sprintf("/api/v1/projects/%s/exports/history/%s", other.ID, item.ID)
			if code := env.doJSON(http.MethodDelete, foreign, nil, nil); code != http.StatusNotFound {
				t.Fatalf("cross-project deletion accepted: %d", code)
			}
			before, err := os.ReadFile(index)
			if err != nil {
				t.Fatal(err)
			}
			if stage != "missing" {
				if _, err := os.Stat(tombstone); err != nil {
					t.Fatalf("foreign request changed owner tombstone: %v", err)
				}
			} else if len(before) == 0 {
				t.Fatal("foreign request discarded raw history")
			}

			if code := env.doJSON(http.MethodDelete, base+"/exports/history/"+item.ID, nil, nil); code != http.StatusOK {
				t.Fatalf("deletion retry blocked: %d", code)
			}
			for _, path := range []string{original, quarantine, tombstone} {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Fatalf("delete left %s: %v", path, err)
				}
			}
			raw, err := os.ReadFile(index)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &history); err != nil || len(history) != 0 {
				t.Fatalf("delete retained raw record: %s %v", raw, err)
			}
			if code := env.doJSON(http.MethodDelete, base+"/exports/history/"+item.ID, nil, nil); code != http.StatusNotFound {
				t.Fatalf("finished deletion lost missing-resource boundary: %d", code)
			}
		})
	}
}
