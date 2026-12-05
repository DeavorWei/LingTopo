package service

import (
	"fmt"
	"testing"
	"time"

	"lingtopo/internal/model"
)

func TestM2_DeleteLinkDetailedAndUndoRestore(t *testing.T) {
	_, dc, projSvc, devSvc, _, linkSvc, _, backupSvc := setupPhase4Env(t)
	devSvc.SetBackupService(backupSvc)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "M2-LinkDeleteUndo"})
	if err != nil {
		t.Fatal(err)
	}
	tpls, err := dc.ListTemplates("", "", "")
	if err != nil || len(tpls) == 0 {
		t.Fatalf("expected seeded templates, err=%v", err)
	}
	var fixedTpl model.DeviceTemplate
	for _, tp := range tpls {
		if tp.FormFactor == "fixed" && tp.TotalPorts >= 2 {
			fixedTpl = tp
			break
		}
	}
	if fixedTpl.ID == "" {
		t.Fatalf("no fixed template with >=2 ports found")
	}

	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "LEAF-01", TemplateID: fixedTpl.ID, Room: "R1", Status: "new",
	})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "SPINE-01", TemplateID: fixedTpl.ID, Room: "R1", Status: "new",
	})
	if err != nil {
		t.Fatal(err)
	}

	ifs1, err := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	if err != nil || len(ifs1) == 0 {
		t.Fatalf("expected interfaces on d1, err=%v", err)
	}
	ifs2, err := devSvc.ListDeviceInterfaces(proj.ID, d2.ID)
	if err != nil || len(ifs2) == 0 {
		t.Fatalf("expected interfaces on d2, err=%v", err)
	}

	links, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID:    d1.ID,
		SrcInterfaceID: ifs1[0].ID,
		DstDeviceID:    d2.ID,
		DstInterfaceID: ifs2[0].ID,
		LinkUsage:      "normal",
		ForceOverride:  true,
	}})
	if err != nil || len(links) != 1 {
		t.Fatalf("CreateLinks failed: links=%d err=%v", len(links), err)
	}
	linkID := links[0].ID

	delRes, err := linkSvc.DeleteLinkDetailed(proj.ID, linkID)
	if err != nil {
		t.Fatalf("DeleteLinkDetailed failed: %v", err)
	}
	if !delRes.Deleted || delRes.RecycleID == "" || delRes.Summary == "" {
		t.Fatalf("unexpected DeleteLinkDetailed response: %+v", delRes)
	}

	// Both endpoint interfaces should now be free.
	ifs1After, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	ifs2After, _ := devSvc.ListDeviceInterfaces(proj.ID, d2.ID)
	if ifs1After[0].OccupiedLinkID != nil || ifs2After[0].OccupiedLinkID != nil {
		t.Fatalf("expected endpoints freed after delete, got src=%v dst=%v", ifs1After[0].OccupiedLinkID, ifs2After[0].OccupiedLinkID)
	}

	// Deleting a missing link with DeleteLinkDetailed must return an error.
	if _, err := linkSvc.DeleteLinkDetailed(proj.ID, "nonexistent-link"); err == nil {
		t.Fatalf("expected error deleting non-existent link")
	}

	// Undo via recycle bin restore should restore the link and port occupancy.
	if _, err := backupSvc.RestoreRecycleBinItem(proj.ID, delRes.RecycleID); err != nil {
		t.Fatalf("RestoreRecycleBinItem failed: %v", err)
	}
	ifs1Restored, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	if ifs1Restored[0].OccupiedLinkID == nil || *ifs1Restored[0].OccupiedLinkID != linkID {
		t.Fatalf("expected src interface restored with link %s, got %v", linkID, ifs1Restored[0].OccupiedLinkID)
	}
}

func TestM2_ListProjectInterfaces_FiltersAndPagination(t *testing.T) {
	_, dc, projSvc, devSvc, _, linkSvc, _, _ := setupPhase4Env(t)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "M2-PortMatrix"})
	if err != nil {
		t.Fatal(err)
	}
	tpls, _ := dc.ListTemplates("", "", "")
	var fixedTpl model.DeviceTemplate
	for _, tp := range tpls {
		if tp.FormFactor == "fixed" && tp.TotalPorts >= 2 {
			fixedTpl = tp
			break
		}
	}
	if fixedTpl.ID == "" {
		t.Fatalf("no fixed template with >=2 ports found")
	}

	d1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "CORE-A", TemplateID: fixedTpl.ID, Role: "core", Room: "DC-A", Status: "new",
	})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "ACCESS-B", TemplateID: fixedTpl.ID, Role: "access", Room: "DC-B", Status: "new",
	})
	if err != nil {
		t.Fatal(err)
	}

	ifs1, _ := devSvc.ListDeviceInterfaces(proj.ID, d1.ID)
	ifs2, _ := devSvc.ListDeviceInterfaces(proj.ID, d2.ID)
	if len(ifs1) < 2 || len(ifs2) < 2 {
		t.Fatalf("need at least 2 ports per template, got %d/%d", len(ifs1), len(ifs2))
	}

	_, err = linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID:    d1.ID,
		SrcInterfaceID: ifs1[0].ID,
		DstDeviceID:    d2.ID,
		DstInterfaceID: ifs2[0].ID,
		LinkUsage:      "peer-link",
		ForceOverride:  true,
	}})
	if err != nil {
		t.Fatal(err)
	}

	allPage, err := devSvc.ListProjectInterfaces(proj.ID, model.ProjectInterfacesFilter{
		Page: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	expectedTotal := len(ifs1) + len(ifs2)
	if allPage.Total != expectedTotal || allPage.FreeCount != expectedTotal-2 {
		t.Fatalf("unexpected totals: got total=%d free=%d want total=%d free=%d", allPage.Total, allPage.FreeCount, expectedTotal, expectedTotal-2)
	}
	if len(allPage.AvailableRates) == 0 || len(allPage.AvailableConnectors) == 0 {
		t.Fatalf("expected available rates and connectors populated")
	}

	usedPage, err := devSvc.ListProjectInterfaces(proj.ID, model.ProjectInterfacesFilter{
		Occupied: "used",
		Room:     "DC-A",
		Page:     1,
		PageSize: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	if usedPage.Total != 1 || len(usedPage.Items) != 1 {
		t.Fatalf("expected 1 used interface in DC-A, got total=%d len=%d", usedPage.Total, len(usedPage.Items))
	}
	row := usedPage.Items[0]
	if row.Hostname != "CORE-A" || row.PeerDeviceID != d2.ID || row.LinkUsage != "peer-link" || row.PeerSummary == "" {
		t.Fatalf("unexpected enriched row: %+v", row)
	}

	// Keyword matching peer hostname
	peerMatch, err := devSvc.ListProjectInterfaces(proj.ID, model.ProjectInterfacesFilter{
		Keyword: "ACCESS-B",
		Room:    "DC-A",
	})
	if err != nil {
		t.Fatal(err)
	}
	if peerMatch.Total != 1 || peerMatch.Items[0].ID != ifs1[0].ID {
		t.Fatalf("expected peer keyword match to return CORE-A linked port, got %+v", peerMatch.Items)
	}
}

func TestM2_ListProjectInterfaces_15kPerformance(t *testing.T) {
	_, _, projSvc, devSvc, _, _, _, _ := setupPhase4Env(t)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "M2-Perf15k"})
	if err != nil {
		t.Fatal(err)
	}
	pdb, err := devSvc.projMgr.GetProjectDB(proj.ID)
	if err != nil {
		t.Fatal(err)
	}

	const numDevices = 500
	const portsPerDev = 30 // 500 * 30 = 15,000 ports
	tx, err := pdb.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	devStmt, err := tx.Prepare(`
		INSERT INTO project_devices (
			id, hostname, vendor, category, model, role, form_factor, region, room, cabinet,
			u_height, mgmt_ip, chassis_ready, on_canvas, canvas_x, canvas_y,
			remark, created_at, updated_at
		) VALUES (?, ?, 'Huawei', 'Switch', 'CE6865', 'leaf', 'fixed', 'North', ?, ?, 1, '', 1, 0, 0, 0, '', '2026-01-01', '2026-01-01')
	`)
	if err != nil {
		t.Fatal(err)
	}
	ifStmt, err := tx.Prepare(`
		INSERT INTO device_interfaces (
			id, device_id, slot_no, interface_spec_code, port_name, port_index,
			connector, port_rate, supported_rates_json, port_role, occupied_link_id
		) VALUES (?, ?, '', '', ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		t.Fatal(err)
	}
	linkStmt, err := tx.Prepare(`
		INSERT INTO project_links (
			id, src_device_id, src_interface_id, dst_device_id, dst_interface_id,
			part_category, src_optic_type, dst_optic_type, fiber_type, cable_length,
			link_group, link_usage, space_type, is_cross_room, is_cross_cabinet, remark, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, 'optical', '', '', 'OS2', 10, '', 'normal', 'intra_cabinet', 0, 0, '', '2026-01-01', '2026-01-01')
	`)
	if err != nil {
		t.Fatal(err)
	}

	for d := 0; d < numDevices; d++ {
		devID := fmt.Sprintf("dev_%04d", d)
		host := fmt.Sprintf("SW-%04d", d)
		room := fmt.Sprintf("Room-%02d", d%5)
		cab := fmt.Sprintf("Cab-%02d", d%20)
		if _, err := devStmt.Exec(devID, host, room, cab); err != nil {
			t.Fatal(err)
		}
		for p := 0; p < portsPerDev; p++ {
			ifID := fmt.Sprintf("if_%04d_%02d", d, p)
			portName := fmt.Sprintf("25GE1/0/%d", p+1)
			rate := "25G"
			ratesJSON := `["25G","10G"]`
			conn := "SFP28"
			role := "service"
			if p >= 28 {
				rate = "100G"
				ratesJSON = `["100G","40G"]`
				conn = "QSFP28"
				role = "uplink"
			}
			var occ any = nil
			if p == 0 && d%2 == 1 {
				occ = fmt.Sprintf("lnk_%04d", d/2)
			} else if p == 0 && d%2 == 0 {
				occ = fmt.Sprintf("lnk_%04d", d/2)
			}
			if _, err := ifStmt.Exec(ifID, devID, portName, p+1, conn, rate, ratesJSON, role, occ); err != nil {
				t.Fatal(err)
			}
		}
		if d%2 == 1 {
			prevDev := fmt.Sprintf("dev_%04d", d-1)
			srcIf := fmt.Sprintf("if_%04d_00", d-1)
			dstIf := fmt.Sprintf("if_%04d_00", d)
			lnkID := fmt.Sprintf("lnk_%04d", d/2)
			if _, err := linkStmt.Exec(lnkID, prevDev, srcIf, devID, dstIf); err != nil {
				t.Fatal(err)
			}
		}
	}
	devStmt.Close()
	ifStmt.Close()
	linkStmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// Unfiltered page 1
	start := time.Now()
	p1, err := devSvc.ListProjectInterfaces(proj.ID, model.ProjectInterfacesFilter{
		Page: 1, PageSize: 50,
	})
	elapsed1 := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if p1.Total != numDevices*portsPerDev {
		t.Fatalf("expected 15000 ports, got %d", p1.Total)
	}
	if elapsed1 >= 200*time.Millisecond {
		t.Fatalf("unfiltered 15k page query too slow: %v (limit 200ms)", elapsed1)
	}

	// Filtered + deeper page
	start2 := time.Now()
	p2, err := devSvc.ListProjectInterfaces(proj.ID, model.ProjectInterfacesFilter{
		Keyword:  "SW-01",
		Occupied: "free",
		PortRate: "100G",
		Page:     2,
		PageSize: 50,
	})
	elapsed2 := time.Since(start2)
	if err != nil {
		t.Fatal(err)
	}
	if p2.Total == 0 {
		t.Fatalf("expected matching filtered rows in 15k dataset")
	}
	if elapsed2 >= 200*time.Millisecond {
		t.Fatalf("filtered 15k page query too slow: %v (limit 200ms)", elapsed2)
	}
	t.Logf("15k ports query timings: unfiltered=%v filtered=%v (matched=%d)", elapsed1, elapsed2, p2.Total)
}
