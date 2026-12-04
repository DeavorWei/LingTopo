package service

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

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

func TestBatchDeleteDevicesAndTwoPhaseBatchRestore(t *testing.T) {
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
	devSvc.SetBackupService(backupSvc)
	linkSvc := NewLinkService(projMgr, dc)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "批删两阶段恢复测试"})
	if err != nil {
		t.Fatal(err)
	}

	u1 := 1
	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-1", TemplateID: "builtin_sw_24ge_4x", Region: "核心区", Room: "1F", Cabinet: "C1", UStart: &u1, OnCanvas: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-2", TemplateID: "builtin_sw_24ge_4x", Region: "核心区", Room: "1F", Cabinet: "C2", UStart: &u1, OnCanvas: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	d3, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SW-3", TemplateID: "builtin_sw_24ge_4x", Region: "核心区", Room: "1F", Cabinet: "C3", UStart: &u1, OnCanvas: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	ifs1, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	ifs2, _ := devSvc.ListDeviceInterfaces(proj.ID, d2.ID)
	ifs3, _ := devSvc.ListDeviceInterfaces(proj.ID, d3.ID)

	// Link SW-1 <-> SW-2 and SW-2 <-> SW-3
	if _, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{
		{
			SrcDeviceID: d1.ID, SrcInterfaceID: ifs1[0].ID,
			DstDeviceID: d2.ID, DstInterfaceID: ifs2[0].ID,
			PartCategory: "rj45_cable", FiberType: "Cat6非屏蔽网线", LinkUsage: "normal",
		},
		{
			SrcDeviceID: d2.ID, SrcInterfaceID: ifs2[1].ID,
			DstDeviceID: d3.ID, DstInterfaceID: ifs3[0].ID,
			PartCategory: "rj45_cable", FiberType: "Cat6非屏蔽网线", LinkUsage: "normal",
		},
	}); err != nil {
		t.Fatalf("create links failed: %v", err)
	}

	prev, err := devSvc.PreviewBatchDeleteDevices(proj.ID, []string{d1.ID, d2.ID, d1.ID})
	if err != nil {
		t.Fatalf("PreviewBatchDeleteDevices failed: %v", err)
	}
	if prev.DeviceCount != 2 || prev.DevicesWithLinks != 2 || prev.AffectedLinkCount != 2 {
		t.Fatalf("unexpected preview: %+v", prev)
	}

	delRes, err := devSvc.BatchDeleteDevices(proj.ID, []string{d1.ID, d2.ID})
	if err != nil {
		t.Fatalf("BatchDeleteDevices failed: %v", err)
	}
	if delRes.DeletedDeviceCount != 2 || delRes.DeletedLinkCount != 2 || delRes.BatchID == "" {
		t.Fatalf("unexpected batch delete result: %+v", delRes)
	}

	devsLeft, _ := devSvc.ListDevices(proj.ID)
	linksLeft, _ := linkSvc.ListLinks(proj.ID)
	if len(devsLeft) != 1 || len(linksLeft) != 0 {
		t.Fatalf("expected 1 device and 0 links left, got devs=%d links=%d", len(devsLeft), len(linksLeft))
	}

	rbItems, err := backupSvc.ListRecycleBin(proj.ID)
	if err != nil || len(rbItems) != 2 || rbItems[0].BatchID != delRes.BatchID || rbItems[1].BatchID != delRes.BatchID {
		t.Fatalf("expected 2 recycle items sharing batch_id=%s, got %+v (err=%v)", delRes.BatchID, rbItems, err)
	}

	// Two-phase restore must restore both SW-1 and SW-2 AND both links (SW-1<->SW-2 and SW-2<->SW-3)
	restRes, err := backupSvc.RestoreRecycleBatch(proj.ID, delRes.BatchID)
	if err != nil {
		t.Fatalf("RestoreRecycleBatch failed: %v", err)
	}
	if restRes.RestoredDevices != 2 || restRes.RestoredLinks != 2 {
		t.Fatalf("expected 2 devices & 2 links restored, got %+v", restRes)
	}
	devsAfter, _ := devSvc.ListDevices(proj.ID)
	linksAfter, _ := linkSvc.ListLinks(proj.ID)
	if len(devsAfter) != 3 || len(linksAfter) != 2 {
		t.Fatalf("expected 3 devices & 2 links after batch restore, got devs=%d links=%d", len(devsAfter), len(linksAfter))
	}
}

func TestBatchDeleteLinksAndRestore(t *testing.T) {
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

	proj, _ := projSvc.CreateProject(&model.ProjectRegistry{Name: "连线批删测试"})
	u1 := 1
	d1, _ := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "A", TemplateID: "builtin_sw_24ge_4x", Room: "1F", Cabinet: "C1", UStart: &u1})
	d2, _ := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "B", TemplateID: "builtin_sw_24ge_4x", Room: "1F", Cabinet: "C2", UStart: &u1})
	ifs1, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	ifs2, _ := devSvc.ListDeviceInterfaces(proj.ID, d2.ID)

	links, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{
		{SrcDeviceID: d1.ID, SrcInterfaceID: ifs1[0].ID, DstDeviceID: d2.ID, DstInterfaceID: ifs2[0].ID, PartCategory: "rj45_cable", FiberType: "Cat6非屏蔽网线", LinkUsage: "normal"},
		{SrcDeviceID: d1.ID, SrcInterfaceID: ifs1[1].ID, DstDeviceID: d2.ID, DstInterfaceID: ifs2[1].ID, PartCategory: "rj45_cable", FiberType: "Cat6非屏蔽网线", LinkUsage: "normal"},
	})
	if err != nil || len(links) != 2 {
		t.Fatalf("create links failed: %v", err)
	}

	prev, err := linkSvc.PreviewBatchDeleteLinks(proj.ID, []string{links[0].ID, links[1].ID})
	if err != nil || prev.LinkCount != 2 || prev.FreedPortCount != 4 || prev.AffectedDeviceCount != 2 {
		t.Fatalf("unexpected link preview: %+v (err=%v)", prev, err)
	}

	delRes, err := linkSvc.BatchDeleteLinks(proj.ID, []string{links[0].ID, links[1].ID})
	if err != nil || delRes.DeletedLinkCount != 2 {
		t.Fatalf("BatchDeleteLinks failed: %+v err=%v", delRes, err)
	}

	ifs1After, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	if ifs1After[0].OccupiedLinkID != nil || ifs1After[1].OccupiedLinkID != nil {
		t.Fatalf("expected ports freed after BatchDeleteLinks")
	}

	restRes, err := backupSvc.RestoreRecycleBatch(proj.ID, delRes.BatchID)
	if err != nil || restRes.RestoredLinks != 2 {
		t.Fatalf("RestoreRecycleBatch for links failed: %+v err=%v", restRes, err)
	}
	linksAfter, _ := linkSvc.ListLinks(proj.ID)
	if len(linksAfter) != 2 {
		t.Fatalf("expected 2 links restored, got %d", len(linksAfter))
	}
}

func TestRecycleBinPruningAndEmptyAutoBackup(t *testing.T) {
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

	proj, _ := projSvc.CreateProject(&model.ProjectRegistry{Name: "回收站修剪与清空备份测试"})
	pdb, err := projMgr.GetProjectDB(proj.ID)
	if err != nil {
		t.Fatal(err)
	}

	tx, err := pdb.Begin()
	if err != nil {
		t.Fatal(err)
	}
	oldDate := time.Now().AddDate(0, 0, -45).Format("2006-01-02 15:04:05")
	recentOld := time.Now().Add(-2 * time.Hour).Format("2006-01-02 15:04:05")
	nowStr := time.Now().Format("2006-01-02 15:04:05")

	// 1 expired record (>30 days)
	_, _ = tx.Exec(`INSERT INTO recycle_bin_items (id, item_type, entity_id, batch_id, title, summary, payload_json, deleted_at) VALUES ('rb_expired', 'link', 'l_exp', '', 'expired', '', '{}', ?)`, oldDate)
	// 5 recent old single records
	for i := 0; i < 5; i++ {
		_, _ = tx.Exec(`INSERT INTO recycle_bin_items (id, item_type, entity_id, batch_id, title, summary, payload_json, deleted_at) VALUES (?, 'link', ?, '', 'old', '', '{}', ?)`,
			fmt.Sprintf("rb_old_%d", i), fmt.Sprintf("l_old_%d", i), recentOld)
	}
	// Latest oversized batch with 210 items (>200) -> MUST be preserved in full (exempted from 200 cap)
	for i := 0; i < 210; i++ {
		_, _ = tx.Exec(`INSERT INTO recycle_bin_items (id, item_type, entity_id, batch_id, title, summary, payload_json, deleted_at) VALUES (?, 'link', ?, 'batch_huge', 'huge', '', '{}', ?)`,
			fmt.Sprintf("rb_huge_%d", i), fmt.Sprintf("l_huge_%d", i), nowStr)
	}
	if err := PruneRecycleBinTx(tx, "batch_huge"); err != nil {
		_ = tx.Rollback()
		t.Fatalf("PruneRecycleBinTx failed: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	items, err := backupSvc.ListRecycleBin(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 210 {
		t.Fatalf("expected expired & older rows pruned while keeping all 210 items of latest oversized batch, got %d", len(items))
	}

	// Emptying non-empty recycle bin must automatically create a protective before_empty_recycle backup
	if err := backupSvc.EmptyRecycleBin(proj.ID); err != nil {
		t.Fatalf("EmptyRecycleBin failed: %v", err)
	}
	itemsAfter, _ := backupSvc.ListRecycleBin(proj.ID)
	if len(itemsAfter) != 0 {
		t.Fatalf("expected 0 items after EmptyRecycleBin, got %d", len(itemsAfter))
	}
	bks, err := backupSvc.ListBackups(proj.ID)
	if err != nil || len(bks) == 0 {
		t.Fatalf("expected automatic before_empty_recycle backup, got %d err=%v", len(bks), err)
	}
	foundPreEmpty := false
	for _, b := range bks {
		if b.Reason == "before_empty_recycle" {
			foundPreEmpty = true
			break
		}
	}
	if !foundPreEmpty {
		t.Fatalf("expected backup with reason 'before_empty_recycle', got %+v", bks)
	}
}
