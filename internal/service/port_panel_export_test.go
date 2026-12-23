package service

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func TestPortPanelBatchInterfacesAndZipExport(t *testing.T) {
	cfg, err := config.InitDataDirs(filepath.Join(t.TempDir(), "lingTopoData"), "127.0.0.1", 0, true, 10)
	if err != nil {
		t.Fatalf("init dirs: %v", err)
	}
	gdb, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		t.Fatalf("open global db: %v", err)
	}
	defer gdb.Close()

	projMgr := database.NewProjectDBManager(gdb, cfg.ProjectsDir)
	defer projMgr.CloseAll()

	devCenterSvc := NewDeviceCenterService(gdb)
	projSvc := NewProjectService(gdb, projMgr, devCenterSvc, cfg.ProjectsDir)
	projSvc.SetExportsDir(cfg.ExportsDir)
	devSvc := NewDeviceService(projMgr, devCenterSvc)
	linkSvc := NewLinkService(projMgr, devCenterSvc)
	rackSvc := NewRackService(projMgr)
	lldSvc := NewLLDExportService(projSvc, devSvc, linkSvc, rackSvc, devCenterSvc)
	pdfSvc := NewPDFExportService(projSvc, cfg.ExportsDir)
	exportSvc := NewExportCenterService(cfg.ExportsDir, projSvc, lldSvc, pdfSvc, devSvc, linkSvc, rackSvc)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "PortPanelTest"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	tpls, err := devCenterSvc.ListTemplates("", "", "")
	if err != nil || len(tpls) == 0 {
		t.Fatalf("list templates: err=%v len=%d", err, len(tpls))
	}
	var fixedTplID string
	for _, tpl := range tpls {
		if tpl.FormFactor == "fixed" && tpl.TotalPorts > 0 {
			fixedTplID = tpl.ID
			break
		}
	}
	if fixedTplID == "" {
		t.Fatal("expected at least one builtin fixed template")
	}

	dev1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "SW-A", TemplateID: fixedTplID})
	if err != nil {
		t.Fatalf("create dev1: %v", err)
	}
	dev2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "SW-B", TemplateID: fixedTplID})
	if err != nil {
		t.Fatalf("create dev2: %v", err)
	}

	grouped, err := devSvc.ListAllDeviceInterfaces(proj.ID)
	if err != nil {
		t.Fatalf("ListAllDeviceInterfaces: %v", err)
	}
	if len(grouped[dev1.ID]) == 0 || len(grouped[dev2.ID]) == 0 {
		t.Fatalf("expected ports for both devices, got dev1=%d dev2=%d", len(grouped[dev1.ID]), len(grouped[dev2.ID]))
	}

	var pngBuffer bytes.Buffer
	if err := png.Encode(&pngBuffer, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuffer.Bytes()
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
	zipBytes, zipName, err := exportSvc.BuildPortPanelsZip(proj.ID, PortPanelsZipRequest{
		Files: []PortPanelZipFileEntry{
			{Filename: "../../SW-A.png", ContentBase64: "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)},
			{Filename: "SW-A.png", ContentBase64: base64.StdEncoding.EncodeToString(pngBytes)},
			{Filename: "SW-B_管理口.svg", ContentBase64: base64.StdEncoding.EncodeToString(svgBytes)},
		},
	})
	if err != nil {
		t.Fatalf("BuildPortPanelsZip: %v", err)
	}
	if !strings.HasSuffix(zipName, ".zip") || len(zipBytes) == 0 {
		t.Fatalf("unexpected zip result name=%q size=%d", zipName, len(zipBytes))
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	if len(zr.File) != 3 {
		t.Fatalf("expected 3 zip entries, got %d", len(zr.File))
	}
	names := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		if strings.Contains(f.Name, "..") || filepath.Base(f.Name) != f.Name {
			t.Fatalf("unsafe zip entry name: %q", f.Name)
		}
		names = append(names, f.Name)
	}
	wantNames := []string{"SW-A.png", "SW-A_2.png", "SW-B_管理口.svg"}
	for i, want := range wantNames {
		if names[i] != want {
			t.Fatalf("entry %d = %q, want %q (all=%v)", i, names[i], want, names)
		}
	}

	// Unsupported extension must fail cleanly
	if _, _, err := exportSvc.BuildPortPanelsZip(proj.ID, PortPanelsZipRequest{
		Files: []PortPanelZipFileEntry{
			{Filename: "bad.exe", ContentBase64: base64.StdEncoding.EncodeToString(pngBytes)},
		},
	}); err == nil {
		t.Fatal("expected error for unsupported extension")
	}

	// Binary entries API: valid PNG + SVG with UTF-8 BOM, and spoofed payload rejection
	binZip, binName, err := exportSvc.BuildPortPanelsZipFromEntries(proj.ID, "custom_panels", []PortPanelZipBinaryEntry{
		{Filename: "../SW-A.png", Content: pngBytes},
		{Filename: "SW-B.svg", Content: append([]byte{0xEF, 0xBB, 0xBF}, svgBytes...)},
	})
	if err != nil {
		t.Fatalf("BuildPortPanelsZipFromEntries: %v", err)
	}
	if binName != "custom_panels.zip" || len(binZip) == 0 {
		t.Fatalf("unexpected binary zip result name=%q size=%d", binName, len(binZip))
	}
	if _, _, err := exportSvc.BuildPortPanelsZipFromEntries(proj.ID, "", []PortPanelZipBinaryEntry{
		{Filename: "spoof.png", Content: []byte("not-a-real-png")},
	}); err == nil {
		t.Fatal("expected error for invalid PNG magic header")
	}
	if _, _, err := exportSvc.BuildPortPanelsZipFromEntries(proj.ID, "", []PortPanelZipBinaryEntry{
		{Filename: "truncated.png", Content: []byte("\x89PNG\r\n\x1a\n")},
	}); err == nil {
		t.Fatal("expected error for truncated PNG structure")
	}
	if _, _, err := exportSvc.BuildPortPanelsZipFromEntries(proj.ID, "", []PortPanelZipBinaryEntry{
		{Filename: "spoof.svg", Content: []byte("<html>not svg</html>")},
	}); err == nil {
		t.Fatal("expected error for invalid SVG payload")
	}

	// Verify export history recorded port_panels_zip
	history, err := exportSvc.ListExportHistory(proj.ID)
	if err != nil {
		t.Fatalf("list export history: %v", err)
	}
	if len(history) == 0 || history[0].Kind != "port_panels_zip" {
		t.Fatalf("expected port_panels_zip in history, got %+v", history)
	}
}
