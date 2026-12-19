package service

import (
	"path/filepath"
	"testing"

	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func TestCanvasLayoutOrderPersistence(t *testing.T) {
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
	projSvc := NewProjectService(gdb, projMgr, NewDeviceCenterService(gdb), cfg.ProjectsDir)
	canvasSvc := NewCanvasService(projMgr)
	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "LayoutOrderTest"})
	if err != nil {
		t.Fatal(err)
	}

	save := func(name string) *model.CanvasLayoutSummary {
		t.Helper()
		layout, err := canvasSvc.SaveCanvasLayout(proj.ID, &model.SaveCanvasLayoutRequest{Name: name})
		if err != nil {
			t.Fatalf("save %s: %v", name, err)
		}
		return layout
	}
	layoutA := save("A")
	layoutB := save("B")
	layoutC := save("C")
	listIDs := func() []string {
		t.Helper()
		list, _, err := canvasSvc.ListCanvasLayouts(proj.ID)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, len(list))
		for index, item := range list {
			ids[index] = item.ID
		}
		return ids
	}
	if got := listIDs(); len(got) != 3 || got[0] != layoutA.ID || got[1] != layoutB.ID || got[2] != layoutC.ID {
		t.Fatalf("new views should append at the end, got %v", got)
	}

	renamed := "B-updated"
	if _, err := canvasSvc.UpdateCanvasLayout(proj.ID, layoutB.ID, &model.UpdateCanvasLayoutRequest{
		Name: &renamed, UpdateSnapshot: true,
	}); err != nil {
		t.Fatal(err)
	}
	if got := listIDs(); got[0] != layoutA.ID || got[1] != layoutB.ID || got[2] != layoutC.ID {
		t.Fatalf("updating a view must not change its order, got %v", got)
	}

	reordered, err := canvasSvc.ReorderCanvasLayouts(proj.ID, []string{layoutC.ID, layoutA.ID, layoutB.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(reordered) != 3 || reordered[0].ID != layoutC.ID || reordered[1].ID != layoutA.ID || reordered[2].ID != layoutB.ID {
		t.Fatalf("unexpected reordered response: %+v", reordered)
	}
	if got := listIDs(); got[0] != layoutC.ID || got[1] != layoutA.ID || got[2] != layoutB.ID {
		t.Fatalf("reordered ids were not persisted: %v", got)
	}

	layoutD := save("D")
	if got := listIDs(); len(got) != 4 || got[3] != layoutD.ID {
		t.Fatalf("new view after reorder should append at the end, got %v", got)
	}
	if _, err := canvasSvc.ReorderCanvasLayouts(proj.ID, []string{"missing-layout"}); err == nil {
		t.Fatal("expected unknown layout id to be rejected")
	}
}
