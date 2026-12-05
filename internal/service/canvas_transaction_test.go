package service

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func TestCanvasAtomicAnnotationPatch(t *testing.T) {
	s, _, pid := newCanvasCorruptionFixture(t)
	ann, err := s.CreateAnnotation(pid, &model.CanvasAnnotation{Kind: "text", Title: "initial"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 32; i++ {
		title, x := fmt.Sprintf("title-%d", i), float64(i)
		start, results := make(chan struct{}), make(chan error, 2)
		go func() {
			<-start
			_, err := s.UpdateAnnotation(pid, ann.ID, &model.CanvasAnnotationPatch{Title: &title})
			results <- err
		}()
		go func() {
			<-start
			_, err := s.UpdateAnnotation(pid, ann.ID, &model.CanvasAnnotationPatch{X: &x})
			results <- err
		}()
		close(start)
		for n := 0; n < 2; n++ {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		got, err := s.ListAnnotations(pid)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Title != title || got[0].X != x {
			t.Fatalf("disjoint concurrent patches lost data: want title=%s x=%v, got %+v", title, x, got)
		}
	}
}

func TestCanvasAtomicLayoutPatch(t *testing.T) {
	s, _, pid := newCanvasCorruptionFixture(t)
	layout, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "initial"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 32; i++ {
		name, desc := fmt.Sprintf("name-%d", i), fmt.Sprintf("description-%d", i)
		start, results := make(chan struct{}), make(chan error, 2)
		go func() {
			<-start
			_, err := s.UpdateCanvasLayout(pid, layout.ID, &model.UpdateCanvasLayoutRequest{Name: &name})
			results <- err
		}()
		go func() {
			<-start
			_, err := s.UpdateCanvasLayout(pid, layout.ID, &model.UpdateCanvasLayoutRequest{Description: &desc})
			results <- err
		}()
		close(start)
		for n := 0; n < 2; n++ {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		got, active, err := s.ListCanvasLayouts(pid)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Name != name || got[0].Description != desc || active != layout.ID {
			t.Fatalf("disjoint layout patches lost data: %+v active=%s", got, active)
		}
	}
}

func TestCanvasAnnotationRejectsMissingReferenceAndInvalidGeometry(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	if _, err := s.CreateAnnotation(pid, nil); err == nil {
		t.Fatal("nil annotation accepted")
	}
	if _, err := s.CreateAnnotation(pid, &model.CanvasAnnotation{Title: "missing", LinkedDeviceID: "other-project-device"}); err == nil {
		t.Fatal("missing device accepted")
	}
	if _, err := s.CreateAnnotation(pid, &model.CanvasAnnotation{Title: "invalid", X: math.Inf(1)}); err == nil {
		t.Fatal("infinite coordinate accepted")
	}
	ann, err := s.CreateAnnotation(pid, &model.CanvasAnnotation{Title: "preserve"})
	if err != nil {
		t.Fatal(err)
	}
	missing, invalid := "deleted-device", -1.0
	if _, err := s.UpdateAnnotation(pid, ann.ID, &model.CanvasAnnotationPatch{LinkedDeviceID: &missing}); err == nil {
		t.Fatal("stale device reference accepted")
	}
	if _, err := s.UpdateAnnotation(pid, ann.ID, &model.CanvasAnnotationPatch{Width: &invalid}); err == nil {
		t.Fatal("invalid width accepted")
	}
	got, err := s.ListAnnotations(pid)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].LinkedDeviceID != "" || got[0].Width != ann.Width {
		t.Fatalf("failed request mutated annotation: %+v", got)
	}
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TABLE project_devices"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateAnnotation(pid, ann.ID, &model.CanvasAnnotationPatch{LinkedDeviceID: &missing}); err == nil || !strings.Contains(err.Error(), "检查标注关联设备失败") {
		t.Fatalf("SQL failure hidden: %v", err)
	}
}

func TestCanvasApplyClearsDeletedDeviceReferenceAndLabel(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO project_devices (id,hostname,category,model,on_canvas) VALUES ('device','host','switch','test',1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAnnotation(pid, &model.CanvasAnnotation{Title: "linked", LinkedDeviceID: "device", LinkLabel: "old circuit"}); err != nil {
		t.Fatal(err)
	}
	layout, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "before deletion"})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a legacy snapshot retained outside the normal deletion cleanup.
	if _, err := db.Exec("DELETE FROM project_devices WHERE id='device'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyCanvasLayout(pid, layout.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListAnnotations(pid)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].LinkedDeviceID != "" || got[0].LinkLabel != "" {
		t.Fatalf("deleted reference resurrected: %+v", got)
	}
}

func TestCanvasApplySQLFailureRollsBackWholeCanvas(t *testing.T) {
	s, mgr, pid := newCanvasCorruptionFixture(t)
	db, err := mgr.GetProjectDB(pid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO project_devices (id,hostname,category,model,on_canvas,canvas_x) VALUES ('device','host','switch','test',1,10)"); err != nil {
		t.Fatal(err)
	}
	ann, err := s.CreateAnnotation(pid, &model.CanvasAnnotation{Title: "saved"})
	if err != nil {
		t.Fatal(err)
	}
	layout, err := s.SaveCanvasLayout(pid, &model.SaveCanvasLayoutRequest{Name: "saved"})
	if err != nil {
		t.Fatal(err)
	}
	current := "current"
	if _, err := s.UpdateAnnotation(pid, ann.ID, &model.CanvasAnnotationPatch{Title: &current}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE project_devices SET canvas_x=99 WHERE id='device'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TRIGGER fail_canvas_restore BEFORE INSERT ON canvas_annotations BEGIN SELECT RAISE(ABORT, 'injected annotation write failure'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyCanvasLayout(pid, layout.ID); err == nil || !strings.Contains(err.Error(), "injected annotation write failure") {
		t.Fatalf("expected injected failure, got %v", err)
	}
	var x float64
	if err := db.QueryRow("SELECT canvas_x FROM project_devices WHERE id='device'").Scan(&x); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListAnnotations(pid)
	if err != nil {
		t.Fatal(err)
	}
	if x != 99 || len(got) != 1 || got[0].Title != "current" {
		t.Fatalf("partial apply committed: x=%v annotations=%+v", x, got)
	}
}
