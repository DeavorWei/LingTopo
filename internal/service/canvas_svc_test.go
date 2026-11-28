package service

import (
	"path/filepath"
	"testing"

	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func TestCanvasServiceAndDeviceCloneAndBatchColor(t *testing.T) {
	cfg, err := config.InitDataDirs(filepath.Join(t.TempDir(), "lingTopoData"), "127.0.0.1", 0, true, 10)
	if err != nil {
		t.Fatal(err)
	}
	gdb, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		t.Fatal(err)
	}
	defer gdb.Close()

	projMgr := database.NewProjectDBManager(gdb, cfg.ProjectsDir)
	defer projMgr.CloseAll()

	devCenter := NewDeviceCenterService(gdb)
	projSvc := NewProjectService(gdb, projMgr, devCenter, cfg.ProjectsDir)
	devSvc := NewDeviceService(projMgr, devCenter)
	linkSvc := NewLinkService(projMgr, devCenter)
	rackSvc := NewRackService(projMgr)
	healthSvc := NewHealthService(projMgr, devCenter, projSvc, devSvc, linkSvc, rackSvc)
	canvasSvc := NewCanvasService(projMgr)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "Phase2CanvasTest"})
	if err != nil {
		t.Fatal(err)
	}

	u40 := 40
	dev1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname:    "Core-SW01",
		TemplateID:  "builtin_sw_24ge_4x",
		Tier:        "核心",
		Region:      "核心区",
		Room:        "A机房",
		Cabinet:     "A01",
		UStart:      &u40,
		UHeight:     1,
		OnCanvas:    true,
		CanvasX:     100,
		CanvasY:     120,
		CanvasColor: "#DBEAFE",
	})
	if err != nil {
		t.Fatal(err)
	}
	if dev1.CanvasColor != "#dbeafe" || dev1.Tier != "核心" {
		t.Fatalf("unexpected device fields: color=%s tier=%s", dev1.CanvasColor, dev1.Tier)
	}

	// Clone device -> Core-SW02, placed offset, UStart nil (no U conflict)
	cloned, err := devSvc.CloneDevice(proj.ID, dev1.ID, 50, 60)
	if err != nil {
		t.Fatalf("CloneDevice failed: %v", err)
	}
	if cloned.Hostname != "Core-SW02" || cloned.UStart != nil || cloned.CanvasX != 150 || cloned.CanvasY != 180 || cloned.CanvasColor != "#dbeafe" {
		t.Fatalf("unexpected cloned device: %+v", cloned)
	}

	// Batch update colors + clear validation
	if err := devSvc.BatchUpdateDeviceColors(proj.ID, []string{dev1.ID, cloned.ID}, "#DCFCE7"); err != nil {
		t.Fatalf("BatchUpdateDeviceColors failed: %v", err)
	}
	got, _ := devSvc.GetDevice(proj.ID, cloned.ID)
	if got.CanvasColor != "#dcfce7" {
		t.Fatalf("expected #dcfce7 after batch update, got %s", got.CanvasColor)
	}
	if err := devSvc.BatchUpdateDeviceColors(proj.ID, []string{dev1.ID}, "not-a-color"); err == nil {
		t.Fatalf("expected invalid hex color error")
	}

	// Viewport persistence
	if err := canvasSvc.SaveCanvasViewport(proj.ID, model.CanvasViewport{TX: -40, TY: 85, Zoom: 1.25}); err != nil {
		t.Fatalf("SaveCanvasViewport failed: %v", err)
	}

	// D5 Annotation + External Cloud schematic node CRUD
	ann, err := canvasSvc.CreateAnnotation(proj.ID, &model.CanvasAnnotation{
		Kind:           "cloud",
		Title:          "Internet 互联网",
		Content:        "联通/电信双线接入",
		X:              300,
		Y:              50,
		LinkedDeviceID: dev1.ID,
		LinkLabel:      "2×10G 专线",
	})
	if err != nil {
		t.Fatalf("CreateAnnotation failed: %v", err)
	}
	x360 := 360.0
	y75 := 75.0
	if _, err := canvasSvc.UpdateAnnotation(proj.ID, ann.ID, &model.CanvasAnnotationPatch{
		X: &x360,
		Y: &y75,
	}); err != nil {
		t.Fatalf("UpdateAnnotation partial coordinate failed: %v", err)
	}

	state, err := canvasSvc.GetCanvasState(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.Viewport == nil || state.Viewport.Zoom != 1.25 || len(state.Annotations) != 1 || state.Annotations[0].Title != "Internet 互联网" || state.Annotations[0].X != 360 {
		t.Fatalf("unexpected canvas state: %+v", state)
	}

	// Verify annotations stay completely isolated from BOM & HealthCheck
	bom, err := linkSvc.GetBOMSummary(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bom.TotalCablesCount != 0 || bom.TotalOpticsCount != 0 {
		t.Fatalf("expected external schematic node excluded from BOM, got %+v", bom)
	}
	hc, err := healthSvc.RunHealthCheck(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, iss := range hc.Issues {
		if iss.ObjectID == ann.ID {
			t.Fatalf("annotation leaked into health check issues: %+v", iss)
		}
	}

	if err := canvasSvc.DeleteAnnotation(proj.ID, ann.ID); err != nil {
		t.Fatalf("DeleteAnnotation failed: %v", err)
	}
}
