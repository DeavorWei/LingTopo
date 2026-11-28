package service

import (
	"path/filepath"
	"testing"

	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func TestBackupAndRecycleBinLifecycle(t *testing.T) {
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

	dc := NewDeviceCenterService(gdb)
	backupSvc := NewBackupService(gdb, projMgr, cfg.BackupsDir)
	projSvc := NewProjectService(gdb, projMgr, dc, cfg.ProjectsDir)
	projSvc.SetBackupService(backupSvc)
	devSvc := NewDeviceService(projMgr, dc)
	linkSvc := NewLinkService(projMgr, dc)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "备份恢复测试"})
	if err != nil {
		t.Fatal(err)
	}

	u1 := 1
	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-A", TemplateID: "builtin_sw_24ge_4x", Region: "核心区", Room: "1F", Cabinet: "C1", UStart: &u1, OnCanvas: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-B", TemplateID: "builtin_sw_24ge_4x", Region: "核心区", Room: "1F", Cabinet: "C2", UStart: &u1, OnCanvas: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	ifs1, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	ifs2, _ := devSvc.ListDeviceInterfaces(proj.ID, d2.ID)

	createdLinks, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: d1.ID, SrcInterfaceID: ifs1[0].ID,
		DstDeviceID: d2.ID, DstInterfaceID: ifs2[0].ID,
		PartCategory: "rj45_cable", FiberType: "Cat6非屏蔽网线", LinkUsage: "normal",
	}})
	if err != nil || len(createdLinks) != 1 {
		t.Fatalf("create link failed: %v", err)
	}

	// 1. Create backup before deletion
	bk, err := backupSvc.CreateBackup(proj.ID, "before_delete")
	if err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}

	// 2. Delete device SW-A -> goes to recycle bin with its attached link
	if err := devSvc.DeleteDevice(proj.ID, d1.ID); err != nil {
		t.Fatalf("DeleteDevice failed: %v", err)
	}
	devsAfterDel, _ := devSvc.ListDevices(proj.ID)
	linksAfterDel, _ := linkSvc.ListLinks(proj.ID)
	if len(devsAfterDel) != 1 || len(linksAfterDel) != 0 {
		t.Fatalf("expected 1 device & 0 links after delete, got devs=%d links=%d", len(devsAfterDel), len(linksAfterDel))
	}

	rbList, err := backupSvc.ListRecycleBin(proj.ID)
	if err != nil || len(rbList) != 1 || rbList[0].ItemType != "device" {
		t.Fatalf("expected 1 device item in recycle bin, got %+v (err=%v)", rbList, err)
	}

	// 3. Restore SW-A from recycle bin -> device AND link must come back!
	res, err := backupSvc.RestoreRecycleBinItem(proj.ID, rbList[0].ID)
	if err != nil {
		t.Fatalf("RestoreRecycleBinItem failed: %v", err)
	}
	if res.RestoredLinks != 1 {
		t.Fatalf("expected 1 restored link, got %+v", res)
	}
	devsRestored, _ := devSvc.ListDevices(proj.ID)
	linksRestored, _ := linkSvc.ListLinks(proj.ID)
	if len(devsRestored) != 2 || len(linksRestored) != 1 {
		t.Fatalf("expected 2 devices & 1 link after recycle restore, got devs=%d links=%d", len(devsRestored), len(linksRestored))
	}

	// 4. Add a 3rd device, then restore from earlier backup -> 3rd device disappears and pre_restore backup is created
	u5 := 5
	_, err = devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-C", TemplateID: "builtin_sw_24ge_4x", Region: "核心区", Room: "1F", Cabinet: "C1", UStart: &u5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := backupSvc.RestoreBackup(proj.ID, bk.ID); err != nil {
		t.Fatalf("RestoreBackup failed: %v", err)
	}
	devsAfterBk, _ := devSvc.ListDevices(proj.ID)
	if len(devsAfterBk) != 2 {
		t.Fatalf("expected 2 devices after restoring backup, got %d", len(devsAfterBk))
	}
	bks, _ := backupSvc.ListBackups(proj.ID)
	if len(bks) < 2 {
		t.Fatalf("expected at least 2 backups (manual + pre_restore), got %d", len(bks))
	}
}
