package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func newExportHistoryTestService(t *testing.T) *ExportCenterService {
	t.Helper()
	return NewExportCenterService(t.TempDir(), nil, nil, nil, nil, nil, nil)
}

func TestExportHistoryRetentionRemovesArtifacts(t *testing.T) {
	s := newExportHistoryTestService(t)
	var first *model.ExportHistoryItem
	for i := 0; i < 22; i++ {
		item, err := s.RecordFileExport("proj", "test", fmt.Sprintf("report-%d.xlsx", i), []byte("complete export"))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = item
		}
	}
	items, err := s.ListExportHistory("proj")
	if err != nil || len(items) != 20 {
		t.Fatalf("history has %d items, want 20: %v", len(items), err)
	}
	if _, err := os.Stat(filepath.Join(s.projectHistoryDir("proj"), first.DiskName)); !os.IsNotExist(err) {
		t.Fatalf("old artifact was not removed: %v", err)
	}
	files, err := os.ReadDir(s.projectHistoryDir("proj"))
	if err != nil || len(files) != 21 { // 20 artifacts and one index
		t.Fatalf("retention left unexpected files: count=%d err=%v", len(files), err)
	}
}

func blockExportArtifact(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "blocker"), []byte("prevent directory removal"), 0600); err != nil {
		t.Fatal(err)
	}
}

func unblockExportArtifact(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(filepath.Join(path, "blocker")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func TestExportHistoryDeleteFailureKeepsRecord(t *testing.T) {
	s := newExportHistoryTestService(t)
	item, err := s.RecordFileExport("proj", "test", "report.xlsx", []byte("export"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.projectHistoryDir("proj"), item.DiskName)
	blockExportArtifact(t, path)
	if err := s.DeleteExportHistoryItem("proj", item.ID); err == nil {
		t.Fatal("artifact removal failure was swallowed")
	}
	items, err := s.ListExportHistory("proj")
	if err != nil || len(items) != 0 {
		t.Fatalf("pending deletion must be hidden from available history: %+v err=%v", items, err)
	}
	rawItems, err := s.loadHistoryLocked("proj")
	if err != nil || len(rawItems) != 1 || rawItems[0].ID != item.ID {
		t.Fatalf("failed deletion lost its raw retry record: %+v err=%v", rawItems, err)
	}
	pending, err := s.loadHistoryDeletionsLocked("proj")
	if err != nil || pending[item.ID].Item.DiskName != item.DiskName {
		t.Fatalf("failed deletion lost its durable tombstone: %+v err=%v", pending, err)
	}
	unblockExportArtifact(t, path)
	if err := s.DeleteExportHistoryItem("proj", item.ID); err != nil {
		t.Fatalf("deletion of already missing artifact should finish cleanup: %v", err)
	}
	items, err = s.ListExportHistory("proj")
	if err != nil || len(items) != 0 {
		t.Fatalf("cleanup retry failed: %+v err=%v", items, err)
	}
}

func TestExportHistoryRetentionFailureKeepsPendingCleanup(t *testing.T) {
	s := newExportHistoryTestService(t)
	var first *model.ExportHistoryItem
	for i := 0; i < 20; i++ {
		item, err := s.RecordFileExport("proj", "test", fmt.Sprintf("report-%d.xlsx", i), []byte("export"))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = item
		}
	}
	path := filepath.Join(s.projectHistoryDir("proj"), first.DiskName)
	blockExportArtifact(t, path)
	item, err := s.RecordFileExport("proj", "test", "report-20.xlsx", []byte("new export"))
	if err == nil || item == nil {
		t.Fatalf("cleanup failure should report the persisted new item and error: item=%+v err=%v", item, err)
	}
	items, err := s.ListExportHistory("proj")
	if err != nil || len(items) != 20 {
		t.Fatalf("pending cleanup must be hidden: count=%d err=%v", len(items), err)
	}
	rawItems, err := s.loadHistoryLocked("proj")
	if err != nil || len(rawItems) != 21 {
		t.Fatalf("pending cleanup raw record was discarded: count=%d err=%v", len(rawItems), err)
	}
	pending, err := s.loadHistoryDeletionsLocked("proj")
	if err != nil || pending[first.ID].Item.DiskName != first.DiskName {
		t.Fatalf("pending retention cleanup lost its tombstone: %+v err=%v", pending, err)
	}
	if data, err := os.ReadFile(filepath.Join(s.projectHistoryDir("proj"), item.DiskName)); err != nil || string(data) != "new export" {
		t.Fatalf("new persisted export lost: %q err=%v", data, err)
	}
	unblockExportArtifact(t, path)
	if _, err := s.RecordFileExport("proj", "test", "report-21.xlsx", []byte("latest export")); err != nil {
		t.Fatalf("pending retention cleanup did not recover: %v", err)
	}
	items, err = s.ListExportHistory("proj")
	if err != nil || len(items) != 20 {
		t.Fatalf("retention did not return to its cap: count=%d err=%v", len(items), err)
	}
}

func TestExportHistoryCorruptIndexIsNotOverwritten(t *testing.T) {
	s := newExportHistoryTestService(t)
	item, err := s.RecordFileExport("proj", "test", "report.xlsx", []byte("export"))
	if err != nil {
		t.Fatal(err)
	}
	index := s.historyIndexPath("proj")
	corrupt := []byte("{ invalid history")
	if err := os.WriteFile(index, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordFileExport("proj", "test", "new.xlsx", []byte("new export")); err == nil {
		t.Fatal("corrupt index accepted and overwritten")
	}
	if _, err := s.ListExportHistory("proj"); err == nil {
		t.Fatal("corrupt index was presented as empty history")
	}
	if _, _, err := s.ReadExportHistoryFile("proj", item.ID); err == nil || !strings.Contains(err.Error(), "解析导出历史") {
		t.Fatalf("history read lost the parse error: %v", err)
	}
	if err := s.DeleteExportHistoryItem("proj", item.ID); err == nil {
		t.Fatal("delete swallowed corrupt index error")
	}
	data, err := os.ReadFile(index)
	if err != nil || string(data) != string(corrupt) {
		t.Fatalf("corrupt index was changed: %q err=%v", data, err)
	}
	files, err := os.ReadDir(s.projectHistoryDir("proj"))
	if err != nil || len(files) != 2 {
		t.Fatalf("failed registration left orphaned artifacts: count=%d err=%v", len(files), err)
	}
}

func TestExportHistoryFailedIndexReplaceCleansTemp(t *testing.T) {
	s := newExportHistoryTestService(t)
	if err := os.MkdirAll(s.historyIndexPath("proj"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.saveHistoryLocked("proj", []model.ExportHistoryItem{{ID: "new"}}); err == nil {
		t.Fatal("replacing a directory with the history index should fail")
	}
	files, err := os.ReadDir(s.projectHistoryDir("proj"))
	if err != nil || len(files) != 1 || files[0].Name() != "history.json" {
		t.Fatalf("failed index replacement left temp files: %+v err=%v", files, err)
	}
}

func TestExportHistoryCleanupRejectsTraversal(t *testing.T) {
	s := newExportHistoryTestService(t)
	if err := os.MkdirAll(s.projectHistoryDir("proj"), 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(s.exportsDir, "outside.bin")
	if err := os.WriteFile(outside, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../outside.bin", "..\\outside.bin", "/outside.bin", "nested/file"} {
		if err := s.removeHistoryArtifactLocked("proj", name); err == nil {
			t.Fatalf("unsafe history filename accepted: %q", name)
		}
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "keep me" {
		t.Fatalf("cleanup touched outside artifact: %q err=%v", data, err)
	}
}
