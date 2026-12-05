package service

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

type deliveryFaultZIP struct {
	failCreate string
	failWrite  string
	shortWrite string
	cause      error
	closeErr   error
	created    []string
	payloads   map[string]*bytes.Buffer
	closed     int
}

func (z *deliveryFaultZIP) Create(name string) (io.Writer, error) {
	z.created = append(z.created, name)
	if name == z.failCreate {
		return nil, z.cause
	}
	if name == z.failWrite {
		return deliveryFaultWriter{cause: z.cause}, nil
	}
	if name == z.shortWrite {
		return deliveryFaultWriter{short: true}, nil
	}
	if z.payloads == nil {
		z.payloads = make(map[string]*bytes.Buffer)
	}
	b := &bytes.Buffer{}
	z.payloads[name] = b
	return b, nil
}

func (z *deliveryFaultZIP) Close() error {
	z.closed++
	return z.closeErr
}

type deliveryFaultWriter struct {
	cause error
	short bool
}

func (w deliveryFaultWriter) Write(p []byte) (int, error) {
	if w.short {
		return len(p) - 1, nil
	}
	return 0, w.cause
}

func TestDeliveryArchivePropagatesFailures(t *testing.T) {
	cause := errors.New("injected ZIP failure")
	const manifest = "交付清单_MANIFEST.txt"
	cases := []struct {
		name string
		zip  deliveryFaultZIP
		want error
	}{
		{"create", deliveryFaultZIP{failCreate: "core.xlsx", cause: cause}, cause},
		{"write", deliveryFaultZIP{failWrite: "core.xlsx", cause: cause}, cause},
		{"short-write", deliveryFaultZIP{shortWrite: "core.xlsx"}, io.ErrShortWrite},
		{"manifest-create", deliveryFaultZIP{failCreate: manifest, cause: cause}, cause},
		{"manifest-write", deliveryFaultZIP{failWrite: manifest, cause: cause}, cause},
		{"manifest-short-write", deliveryFaultZIP{shortWrite: manifest}, io.ErrShortWrite},
		{"close", deliveryFaultZIP{closeErr: cause}, cause},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := writeDeliveryArchive(&tc.zip, []string{"交付物文件清单:"}, []deliveryArchiveEntry{
				{"core.xlsx", []byte("complete workbook"), "LLD", true},
			}, nil)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want wrapped %v", err, tc.want)
			}
			if tc.zip.closed != 1 {
				t.Fatalf("Close called %d times, want 1", tc.zip.closed)
			}
			if (tc.zip.failCreate == "core.xlsx" || tc.zip.failWrite == "core.xlsx" || tc.zip.shortWrite == "core.xlsx") && len(tc.zip.created) != 1 {
				t.Fatalf("manifest attempted after incomplete artifact: %v", tc.zip.created)
			}
		})
	}
	t.Run("write-and-close", func(t *testing.T) {
		closeErr := errors.New("injected close failure")
		z := &deliveryFaultZIP{failWrite: "core", cause: cause, closeErr: closeErr}
		err := writeDeliveryArchive(z, nil, []deliveryArchiveEntry{{"core", []byte("data"), "core", true}}, nil)
		if !errors.Is(err, cause) || !errors.Is(err, closeErr) {
			t.Fatalf("both write and close errors must survive: %v", err)
		}
	})
	t.Run("empty-required", func(t *testing.T) {
		z := &deliveryFaultZIP{}
		if err := writeDeliveryArchive(z, nil, []deliveryArchiveEntry{{name: "core", required: true}}, nil); err == nil {
			t.Fatal("empty required artifact returned success")
		}
		if len(z.created) != 0 {
			t.Fatalf("manifest attempted for empty core: %v", z.created)
		}
	})
}

type deliveryFailedSink struct {
	short bool
	cause error
}

func (w deliveryFailedSink) Write(p []byte) (int, error) {
	if w.short {
		return len(p) - 1, nil
	}
	return 0, w.cause
}

func TestDeliveryArchivePropagatesBackingWriterFailure(t *testing.T) {
	cause := errors.New("injected ZIP backing storage failure")
	for _, short := range []bool{false, true} {
		t.Run(fmt.Sprintf("short=%v", short), func(t *testing.T) {
			err := writeDeliveryArchive(zip.NewWriter(deliveryFailedSink{short: short, cause: cause}), nil,
				[]deliveryArchiveEntry{{"core.xlsx", []byte("workbook data"), "LLD", true}}, nil)
			want := cause
			if short {
				want = io.ErrShortWrite
			}
			if !errors.Is(err, want) {
				t.Fatalf("buffered ZIP finalization lost storage failure: got %v, want %v", err, want)
			}
		})
	}
}

func TestDeliveryArchiveManifestMatchesZIP(t *testing.T) {
	var buf bytes.Buffer
	entries := []deliveryArchiveEntry{
		{"core.xlsx", []byte("workbook"), "7 个基础工作表", true},
		{"optional.png", nil, "unavailable image", false},
		{"source.ltopo", []byte("source database"), "工程源文件", true},
	}
	if err := writeDeliveryArchive(zip.NewWriter(&buf), []string{"交付物文件清单:"}, entries, []string{"PDF：未检测到浏览器"}); err != nil {
		t.Fatal(err)
	}
	files := readDeliveryZIP(t, buf.Bytes())
	if len(files) != 3 || string(files["core.xlsx"]) != "workbook" || string(files["source.ltopo"]) != "source database" {
		t.Fatalf("unexpected ZIP artifacts: %v", files)
	}
	manifest := string(files["交付清单_MANIFEST.txt"])
	if !strings.Contains(manifest, "- core.xlsx (7 个基础工作表)") || !strings.Contains(manifest, "- source.ltopo (工程源文件)") || strings.Contains(manifest, "optional.png") || !strings.Contains(manifest, "未包含的可选交付物:") {
		t.Fatalf("manifest does not describe actual ZIP: %s", manifest)
	}
}

func readDeliveryZIP(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string][]byte)
	for _, file := range zr.File {
		rc, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		payload, readErr := io.ReadAll(rc)
		closeErr := rc.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("ZIP entry %s is incomplete: read=%v close=%v", file.Name, readErr, closeErr)
		}
		files[file.Name] = payload
	}
	return files
}

func TestDeliveryPackageManifestRespectsOptions(t *testing.T) {
	_, _, _, projSvc, _, _, _, _, _, _, center, _ := setupPhase5Env(t)
	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "DeliveryManifest"})
	if err != nil {
		t.Fatal(err)
	}
	snapshotDir := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, snapshotDir)
	}
	// Make missing optional PDF/SVG support deterministic even on a host with Edge.
	center.pdfSvc = nil
	no := false
	data, name, err := center.BuildDeliveryPackage(proj.ID, model.DeliveryPackageOptions{
		IncludeHealthSheet: &no, IncludePortAllocSheet: &no, IncludeCableLabelsSheet: &no, IncludePDF: true,
	})
	var warning *ExportMaintenanceWarning
	if len(data) == 0 || name == "" || !errors.As(err, &warning) || !strings.Contains(err.Error(), "PDF") {
		t.Fatalf("missing optional PDF must return completed ZIP and typed warning: bytes=%d name=%q err=%v", len(data), name, err)
	}
	snapshots, err := filepath.Glob(filepath.Join(snapshotDir, "lingtopo-export-*.ltopo"))
	if err != nil || len(snapshots) != 0 {
		t.Fatalf("delivery export leaked temporary project snapshots: %v err=%v", snapshots, err)
	}
	files := readDeliveryZIP(t, data)
	manifest := string(files["交付清单_MANIFEST.txt"])
	if !strings.Contains(manifest, "7 个基础工作表") || strings.Contains(manifest, "自检报告") || strings.Contains(manifest, "全量端口表") || strings.Contains(manifest, "跳线标签表") || strings.Contains(manifest, "完整 LLD") {
		t.Fatalf("manifest overclaims optional sheets: %s", manifest)
	}
	if !strings.Contains(manifest, "未包含的可选交付物:") || !strings.Contains(manifest, "PDF：") {
		t.Fatalf("unavailable requested PDF was not disclosed: %s", manifest)
	}
	for name := range files {
		if strings.HasSuffix(name, ".pdf") {
			t.Fatalf("unexpected PDF artifact %s", name)
		}
	}
}

func TestDeliveryPackageSnapshotFailureIsFatal(t *testing.T) {
	_, _, _, projSvc, _, _, _, _, _, _, center, _ := setupPhase5Env(t)
	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "DeliverySnapshotFailure"})
	if err != nil {
		t.Fatal(err)
	}
	blockedTemp := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blockedTemp, []byte("block snapshots"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, blockedTemp)
	}
	data, name, err := center.BuildDeliveryPackage(proj.ID, model.DeliveryPackageOptions{})
	if err == nil || len(data) != 0 || name != "" || !strings.Contains(err.Error(), "打包导出工程源文件失败") {
		t.Fatalf("source snapshot failure returned an incomplete successful package: bytes=%d name=%q err=%v", len(data), name, err)
	}
	history, err := center.ListExportHistory(proj.ID)
	if err != nil || len(history) != 0 {
		t.Fatalf("failed delivery package should not enter history: %+v err=%v", history, err)
	}
}
