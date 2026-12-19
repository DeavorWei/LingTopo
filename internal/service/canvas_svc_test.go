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

func TestCanvasService_PrefsAndSavedLayouts(t *testing.T) {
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

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "SavedLayoutTest"})
	if err != nil {
		t.Fatal(err)
	}

	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname:    "Core-01",
		TemplateID:  "builtin_sw_24ge_4x",
		OnCanvas:    true,
		CanvasX:     120,
		CanvasY:     180,
		CanvasColor: "#dbeafe",
	})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname:   "Acc-01",
		TemplateID: "builtin_sw_24ge_4x",
		OnCanvas:   true,
		CanvasX:    420,
		CanvasY:    180,
	})
	if err != nil {
		t.Fatal(err)
	}
	unreadyChassis, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname:   "Chassis-Unready",
		TemplateID: "builtin_chassis_4slot",
		OnCanvas:   false,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := canvasSvc.SaveCanvasPrefs(proj.ID, []byte(`{"nodeStyle":"compact","gridMode":"dot"}`)); err != nil {
		t.Fatalf("SaveCanvasPrefs failed: %v", err)
	}
	if err := canvasSvc.SaveCanvasViewport(proj.ID, model.CanvasViewport{TX: 10, TY: 20, Zoom: 1.1}); err != nil {
		t.Fatalf("SaveCanvasViewport failed: %v", err)
	}
	ann1, err := canvasSvc.CreateAnnotation(proj.ID, &model.CanvasAnnotation{
		Kind: "text", Title: "Demo A Note", X: 50, Y: 60, LinkedDeviceID: d1.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Save layout A
	layoutA, err := canvasSvc.SaveCanvasLayout(proj.ID, &model.SaveCanvasLayoutRequest{
		Name:        "演示视图A",
		Description: "逻辑组网视图",
		Viewport:    &model.CanvasViewport{TX: 10, TY: 20, Zoom: 1.1},
		Prefs:       []byte(`{"nodeStyle":"compact","aggregateLinksMode":true}`),
	})
	if err != nil {
		t.Fatalf("SaveCanvasLayout A failed: %v", err)
	}
	if layoutA.DeviceCount != 2 {
		t.Fatalf("expected 2 on_canvas devices in layoutA, got %d", layoutA.DeviceCount)
	}

	// Duplicate name rejected
	if _, err := canvasSvc.SaveCanvasLayout(proj.ID, &model.SaveCanvasLayoutRequest{Name: "演示视图A"}); err == nil {
		t.Fatalf("expected duplicate layout name error")
	}

	// Move devices, change color, remove annotation, save layout B
	if err := devSvc.UpdateDevicePositions(proj.ID, []model.DevicePositionPatch{
		{ID: d1.ID, OnCanvas: true, CanvasX: 900, CanvasY: 500},
		{ID: d2.ID, OnCanvas: false, CanvasX: 0, CanvasY: 0},
	}); err != nil {
		t.Fatal(err)
	}
	if err := devSvc.BatchUpdateDeviceColors(proj.ID, []string{d1.ID}, "#fee2e2"); err != nil {
		t.Fatal(err)
	}
	if err := canvasSvc.DeleteAnnotation(proj.ID, ann1.ID); err != nil {
		t.Fatal(err)
	}

	layoutB, err := canvasSvc.SaveCanvasLayout(proj.ID, &model.SaveCanvasLayoutRequest{
		Name:        "演示视图B",
		Description: "机房聚焦视图",
		Viewport:    &model.CanvasViewport{TX: -120, TY: 45, Zoom: 0.85},
		Prefs:       []byte(`{"nodeStyle":"card","aggregateLinksMode":false}`),
	})
	if err != nil {
		t.Fatalf("SaveCanvasLayout B failed: %v", err)
	}
	if layoutB.DeviceCount != 1 {
		t.Fatalf("expected 1 on_canvas device in layoutB, got %d", layoutB.DeviceCount)
	}

	// Deleting d2 prunes its positions from saved layouts before applying them.
	if err := devSvc.DeleteDevice(proj.ID, d2.ID); err != nil {
		t.Fatal(err)
	}

	// Apply layout A -> d1 & annotation & viewport & prefs should revert to A
	resA, err := canvasSvc.ApplyCanvasLayout(proj.ID, layoutA.ID)
	if err != nil {
		t.Fatalf("ApplyCanvasLayout A failed: %v", err)
	}
	// d1 and the unready chassis remain in positions; the chassis stays off canvas.
	if resA.Layout.DeviceCount != 1 || resA.AppliedDevices != 2 || resA.SkippedDevices != 0 {
		t.Fatalf("unexpected apply counts after pruning deleted device: %+v", resA)
	}
	gotD1, _ := devSvc.GetDevice(proj.ID, d1.ID)
	if gotD1.CanvasX != 120 || gotD1.CanvasY != 180 || gotD1.CanvasColor != "#dbeafe" {
		t.Fatalf("expected d1 restored to layoutA coordinates/color, got %+v", gotD1)
	}
	gotChassis, _ := devSvc.GetDevice(proj.ID, unreadyChassis.ID)
	if gotChassis.OnCanvas {
		t.Fatalf("unready chassis must remain off canvas")
	}

	st, err := canvasSvc.GetCanvasState(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.ActiveLayoutID != layoutA.ID || len(st.Layouts) != 2 || len(st.Annotations) != 1 || st.Viewport == nil || st.Viewport.TX != 10 || st.Viewport.TY != 20 || st.Viewport.Zoom != 1.1 {
		t.Fatalf("unexpected canvas state after apply A: %+v", st)
	}
	if resA.Viewport != nil {
		t.Fatalf("expected ApplyCanvasLayout to omit viewport, got %+v", resA.Viewport)
	}
	if string(st.Prefs) != `{"gridMode":"dot","nodeStyle":"compact"}` {
		t.Fatalf("expected live global prefs preserved after apply A, got %s", st.Prefs)
	}
	detailA, err := canvasSvc.GetCanvasLayoutDetail(proj.ID, layoutA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detailA.Viewport != nil || len(detailA.Prefs) != 0 {
		t.Fatalf("expected saved layout A to omit viewport and global prefs, got viewport=%+v prefs=%s", detailA.Viewport, detailA.Prefs)
	}

	// Rename layout B and verify BOM/HealthCheck stay unaffected
	newName := "演示视图B-重命名"
	updatedB, err := canvasSvc.UpdateCanvasLayout(proj.ID, layoutB.ID, &model.UpdateCanvasLayoutRequest{
		Name: &newName,
	})
	if err != nil || updatedB.Name != newName {
		t.Fatalf("UpdateCanvasLayout rename failed: %v (%+v)", err, updatedB)
	}

	bom, err := linkSvc.GetBOMSummary(proj.ID)
	if err != nil || bom.TotalCablesCount != 0 {
		t.Fatalf("expected BOM unaffected, err=%v", err)
	}
	if _, err := healthSvc.RunHealthCheck(proj.ID); err != nil {
		t.Fatalf("RunHealthCheck failed: %v", err)
	}

	if err := canvasSvc.DeleteCanvasLayout(proj.ID, layoutA.ID); err != nil {
		t.Fatalf("DeleteCanvasLayout failed: %v", err)
	}
	listAfter, activeAfter, err := canvasSvc.ListCanvasLayouts(proj.ID)
	if err != nil || len(listAfter) != 1 || activeAfter != "" {
		t.Fatalf("expected 1 layout & cleared active ID after delete, got len=%d active=%q err=%v", len(listAfter), activeAfter, err)
	}
}
