package service

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

type deliveryCompletionEnv struct {
	*topologyImportAuditEnv
	lld     *LLDExportService
	pdf     *PDFExportService
	exports *ExportCenterService
}

func newDeliveryCompletionEnv(t *testing.T) *deliveryCompletionEnv {
	t.Helper()
	e := newTopologyImportAuditEnv(t)
	racks := NewRackService(e.manager)
	dir := t.TempDir()
	lld := NewLLDExportService(e.projects, e.devices, e.links, racks, e.center)
	pdf := NewPDFExportService(e.projects, dir)
	pdf.SetRackService(racks)
	return &deliveryCompletionEnv{e, lld, pdf, NewExportCenterService(dir, e.projects, lld, pdf, e.devices, e.links, racks)}
}

func TestDeliveryCompletionPortSheetUpstreamFailureBlocksArtifact(t *testing.T) {
	for _, fault := range []string{"query", "bad-json"} {
		t.Run(fault, func(t *testing.T) {
			e := newDeliveryCompletionEnv(t)
			e.addDevice(t, "a")
			devices, err := e.devices.ListDevices(e.projectID)
			if err != nil {
				t.Fatal(err)
			}
			want := "supported_rates_json"
			if fault == "query" {
				e.exec(t, e.db, "ALTER TABLE device_interfaces RENAME COLUMN port_index TO hidden_port_index")
				want = "port_index"
			} else {
				e.exec(t, e.db, "UPDATE device_interfaces SET supported_rates_json='{' WHERE id='pa'")
			}
			t.Run("builder", func(t *testing.T) {
				f := excelize.NewFile()
				defer f.Close()
				err := e.lld.buildSheet9PortAllocation(f, "Sheet1", buildLLDStyles(f), e.projectID, devices, nil)
				if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "a") {
					t.Fatalf("sheet9 builder lost upstream failure context: %v", err)
				}
			})
			methods := map[string]func() ([]byte, string, error){
				"standalone": func() ([]byte, string, error) { return e.lld.ExportPortAllocationXLSX(e.projectID) },
				"sheet9": func() ([]byte, string, error) {
					return e.lld.GenerateLLDWorkbook(e.projectID, LLDExportOptions{IncludePortAllocSheet: true})
				},
			}
			for name, generate := range methods {
				t.Run(name, func(t *testing.T) {
					data, filename, err := generate()
					if err == nil || len(data) != 0 || filename != "" || !strings.Contains(err.Error(), want) {
						t.Fatalf("upstream port failure published an artifact or lost context: bytes=%d name=%q err=%v", len(data), filename, err)
					}
				})
			}
		})
	}
}

func TestDeliveryCompletionPDFSettingsFailurePrecedesBrowserAndArtifacts(t *testing.T) {
	e := newDeliveryCompletionEnv(t)
	e.exec(t, e.db, "INSERT INTO project_meta(key,value) VALUES('settings_title_block_json','{') ON CONFLICT(key) DO UPDATE SET value=excluded.value")
	methods := map[string]func() ([]byte, string, error){
		"topology": func() ([]byte, string, error) {
			return e.pdf.RenderTopologyPDF(e.projectID, PDFExportRequest{SVGMarkup: "<svg/>"})
		},
		"rack-pdf": func() ([]byte, string, error) { return e.pdf.RenderRackElevationPDF(e.projectID, "", "A3") },
		"rack-svg": func() ([]byte, string, error) { return e.pdf.ExportRackElevationSVG(e.projectID, "") },
	}
	for name, generate := range methods {
		t.Run(name, func(t *testing.T) {
			data, filename, err := generate()
			if err == nil || len(data) != 0 || filename != "" || !strings.Contains(err.Error(), "settings_title_block_json") {
				t.Fatalf("settings failure was hidden or generated an artifact: bytes=%d name=%q err=%v", len(data), filename, err)
			}
		})
	}
	files, err := os.ReadDir(e.pdf.exportsDir)
	if err != nil || len(files) != 0 {
		t.Fatalf("failed settings left artifacts: %+v err=%v", files, err)
	}
}

func deliveryCompletionZIP(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string][]byte)
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		payload, readErr := io.ReadAll(r)
		closeErr := r.Close()
		if readErr != nil || closeErr != nil || len(payload) == 0 {
			t.Fatalf("incomplete ZIP entry %q: read=%v close=%v", f.Name, readErr, closeErr)
		}
		files[f.Name] = payload
	}
	return files
}

func TestDeliveryCompletionOptionalFailuresAreManifestWarnings(t *testing.T) {
	e := newDeliveryCompletionEnv(t)
	data, filename, err := e.exports.BuildDeliveryPackage(e.projectID, model.DeliveryPackageOptions{
		TopologyPNGDataURL: "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("not a PNG")),
		TopologySVGMarkup:  "<svg><g>",
	})
	var warning *ExportMaintenanceWarning
	if len(data) == 0 || filename == "" || !errors.As(err, &warning) {
		t.Fatalf("optional omissions must allow complete ZIP and warning: bytes=%d name=%q err=%v", len(data), filename, err)
	}
	files := deliveryCompletionZIP(t, data)
	manifest := string(files["交付清单_MANIFEST.txt"])
	if !strings.Contains(manifest, "PNG") || !strings.Contains(manifest, "SVG") || !strings.Contains(manifest, "未包含") {
		t.Fatalf("manifest hid optional omissions: %s", manifest)
	}
	for name := range files {
		if strings.HasPrefix(name, "03_") || strings.HasPrefix(name, "04_") {
			t.Fatalf("invalid optional image was published: %s", name)
		}
	}
}

func TestDeliveryCompletionArtifactFailureDiffersFromHistoryMaintenance(t *testing.T) {
	t.Run("required-content", func(t *testing.T) {
		e := newDeliveryCompletionEnv(t)
		e.exec(t, e.db, "INSERT INTO project_meta(key,value) VALUES('settings_title_block_json','{') ON CONFLICT(key) DO UPDATE SET value=excluded.value")
		data, filename, err := e.exports.BuildDeliveryPackage(e.projectID, model.DeliveryPackageOptions{})
		var warning *ExportMaintenanceWarning
		if err == nil || len(data) != 0 || filename != "" || errors.As(err, &warning) {
			t.Fatalf("required failure became deliverable maintenance warning: bytes=%d name=%q err=%v", len(data), filename, err)
		}
	})
	t.Run("history-maintenance", func(t *testing.T) {
		e := newDeliveryCompletionEnv(t)
		dir := e.exports.projectHistoryDir(e.projectID)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		const corrupt = "{broken-history"
		if err := os.WriteFile(e.exports.historyIndexPath(e.projectID), []byte(corrupt), 0600); err != nil {
			t.Fatal(err)
		}
		data, filename, err := e.exports.BuildDeliveryPackage(e.projectID, model.DeliveryPackageOptions{})
		var warning *ExportMaintenanceWarning
		if len(data) == 0 || filename == "" || !errors.As(err, &warning) || !strings.Contains(err.Error(), "解析导出历史") {
			t.Fatalf("complete ZIP was discarded after history failure: bytes=%d name=%q err=%v", len(data), filename, err)
		}
		files := deliveryCompletionZIP(t, data)
		hasWorkbook, hasSource := false, false
		for name := range files {
			hasWorkbook = hasWorkbook || strings.HasSuffix(name, ".xlsx")
			hasSource = hasSource || strings.HasSuffix(name, ".ltopo")
		}
		if !hasWorkbook || !hasSource {
			t.Fatalf("required artifacts missing: %+v", files)
		}
		raw, readErr := os.ReadFile(e.exports.historyIndexPath(e.projectID))
		if readErr != nil || string(raw) != corrupt {
			t.Fatalf("history failure overwrote original: %q err=%v", raw, readErr)
		}
	})
}

func TestExportHistoryCompletionDeleteResumesAfterRestart(t *testing.T) {
	for _, stage := range []string{"intent", "isolated", "indexed"} {
		t.Run(stage, func(t *testing.T) {
			s := newExportHistoryTestService(t)
			item, err := s.RecordFileExport("proj", "test", "file.bin", []byte("complete"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.prepareHistoryDeletionLocked("proj", *item); err != nil {
				t.Fatal(err)
			}
			original := filepath.Join(s.projectHistoryDir("proj"), item.DiskName)
			quarantine := filepath.Join(s.projectHistoryDir("proj"), ".deleted-"+historyDeletionKey(item.ID)+".bin")
			if stage != "intent" {
				if err := os.Rename(original, quarantine); err != nil {
					t.Fatal(err)
				}
			}
			if stage == "indexed" {
				if err := s.saveHistoryLocked("proj", nil); err != nil {
					t.Fatal(err)
				}
			}
			fresh := NewExportCenterService(s.exportsDir, nil, nil, nil, nil, nil, nil)
			if items, err := fresh.ListExportHistory("proj"); err != nil || len(items) != 0 {
				t.Fatalf("pending deletion leaked into list: %+v err=%v", items, err)
			}
			if b, n, err := fresh.ReadExportHistoryFile("proj", item.ID); err == nil || len(b) != 0 || n != "" {
				t.Fatalf("pending artifact downloaded: bytes=%d name=%q err=%v", len(b), n, err)
			}
			if err := fresh.DeleteExportHistoryItem("proj", item.ID); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{original, quarantine, fresh.historyDeletionPath("proj", item.ID)} {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Fatalf("restart left deletion state at %s: %v", path, err)
				}
			}
			if raw, err := fresh.loadHistoryLocked("proj"); err != nil || len(raw) != 0 {
				t.Fatalf("restart left raw record: %+v err=%v", raw, err)
			}
		})
	}
}

func TestExportHistoryCompletionIndexFailureKeepsRecoverableIsolation(t *testing.T) {
	s := newExportHistoryTestService(t)
	item, err := s.RecordFileExport("proj", "test", "file.bin", []byte("complete"))
	if err != nil {
		t.Fatal(err)
	}
	deletion, err := s.prepareHistoryDeletionLocked("proj", *item)
	if err != nil {
		t.Fatal(err)
	}
	index := s.historyIndexPath("proj")
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(index, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.finishHistoryDeletionLocked("proj", deletion, []model.ExportHistoryItem{*item}); err == nil {
		t.Fatal("index replacement failure was swallowed")
	}
	quarantine := filepath.Join(s.projectHistoryDir("proj"), ".deleted-"+historyDeletionKey(item.ID)+".bin")
	if raw, err := os.ReadFile(quarantine); err != nil || string(raw) != "complete" {
		t.Fatalf("index failure destroyed isolated file: %q err=%v", raw, err)
	}
	if _, err := os.Stat(s.historyDeletionPath("proj", item.ID)); err != nil {
		t.Fatalf("index failure destroyed retry intent: %v", err)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := s.saveHistoryLocked("proj", []model.ExportHistoryItem{*item}); err != nil {
		t.Fatal(err)
	}
	fresh := NewExportCenterService(s.exportsDir, nil, nil, nil, nil, nil, nil)
	if err := fresh.DeleteExportHistoryItem("proj", item.ID); err != nil {
		t.Fatal(err)
	}
}

func TestExportHistoryCompletionTombstoneFailurePreservesArtifact(t *testing.T) {
	s := newExportHistoryTestService(t)
	item, err := s.RecordFileExport("proj", "test", "file.bin", []byte("complete"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.historyDeletionPath("proj", item.ID), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.prepareHistoryDeletionLocked("proj", *item); err == nil {
		t.Fatal("tombstone publication failure was swallowed")
	}
	original := filepath.Join(s.projectHistoryDir("proj"), item.DiskName)
	if raw, err := os.ReadFile(original); err != nil || string(raw) != "complete" {
		t.Fatalf("failed intent touched artifact: %q err=%v", raw, err)
	}
	if items, err := s.loadHistoryLocked("proj"); err != nil || len(items) != 1 {
		t.Fatalf("failed intent changed raw history: %+v err=%v", items, err)
	}
}

func TestExportHistoryCompletionListHidesUnavailableRecords(t *testing.T) {
	s := newExportHistoryTestService(t)
	good, err := s.RecordFileExport("proj", "test", "good.bin", []byte("complete"))
	if err != nil {
		t.Fatal(err)
	}
	bad := []model.ExportHistoryItem{}
	for _, id := range []string{"missing", "short", "wrong-project", "unsafe", "directory"} {
		item := *good
		item.ID = id
		item.DiskName = id + ".bin"
		switch id {
		case "short":
			if err := os.WriteFile(filepath.Join(s.projectHistoryDir("proj"), item.DiskName), []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
		case "wrong-project":
			item.ProjectID = "elsewhere"
		case "unsafe":
			item.DiskName = "../outside.bin"
		case "directory":
			if err := os.Mkdir(filepath.Join(s.projectHistoryDir("proj"), item.DiskName), 0700); err != nil {
				t.Fatal(err)
			}
		}
		bad = append(bad, item)
	}
	if err := s.saveHistoryLocked("proj", append([]model.ExportHistoryItem{*good}, bad...)); err != nil {
		t.Fatal(err)
	}
	items, err := s.ListExportHistory("proj")
	if err != nil || len(items) != 1 || items[0].ID != good.ID {
		t.Fatalf("unavailable records appeared as downloads: %+v err=%v", items, err)
	}
	for _, item := range bad {
		if b, n, err := s.ReadExportHistoryFile("proj", item.ID); err == nil || len(b) != 0 || n != "" {
			t.Fatalf("bad history downloaded: id=%s bytes=%d name=%q err=%v", item.ID, len(b), n, err)
		}
	}
}
