package service

import (
	"fmt"
	"testing"
	"time"

	"lingtopo/internal/model"
)

func TestM4_FullScale300Devices3000Links15000Ports(t *testing.T) {
	_, dc, projSvc, devSvc, rackSvc, linkSvc, _, _ := setupPhase4Env(t)

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "M4-Scale300x3k"})
	if err != nil {
		t.Fatal(err)
	}
	pdb, err := devSvc.projMgr.GetProjectDB(proj.ID)
	if err != nil {
		t.Fatal(err)
	}

	const numDevices = 300
	const portsPerDev = 50 // 300 * 50 = 15,000 ports
	const numLinks = 3000

	tx, err := pdb.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	devStmt, err := tx.Prepare(`
		INSERT INTO project_devices (
			id, hostname, vendor, category, model, role, form_factor, region, room, cabinet,
			u_start, u_height, mgmt_ip, chassis_ready, on_canvas, canvas_x, canvas_y,
			remark, created_at, updated_at
		) VALUES (?, ?, 'Huawei', 'Switch', 'CE6881', 'leaf', 'fixed', ?, ?, ?, ?, 1, ?, 1, 1, ?, ?, '', '2026-01-01', '2026-01-01')
	`)
	if err != nil {
		t.Fatal(err)
	}
	ifStmt, err := tx.Prepare(`
		INSERT INTO device_interfaces (
			id, device_id, slot_no, interface_spec_code, port_name, port_index,
			connector, port_rate, supported_rates_json, port_role, occupied_link_id
		) VALUES (?, ?, '', '', ?, ?, ?, ?, '["25G","10G"]', ?, ?)
	`)
	if err != nil {
		t.Fatal(err)
	}
	linkStmt, err := tx.Prepare(`
		INSERT INTO project_links (
			id, src_device_id, src_interface_id, dst_device_id, dst_interface_id,
			part_category, src_optic_type, dst_optic_type, fiber_type, cable_length,
			link_group, link_usage, space_type, is_cross_room, is_cross_cabinet, remark, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, 'optic_fiber', 'SFP28-25G-SR', 'SFP28-25G-SR', 'OM3 多模', 10, '', 'normal', ?, ?, ?, '', '2026-01-01', '2026-01-01')
	`)
	if err != nil {
		t.Fatal(err)
	}

	// Track occupied links per interface index: each link l consumes port k on devA and devB
	occLinks := make(map[string]string, numLinks*2)
	type linkTuple struct {
		id, srcD, srcIf, dstD, dstIf, space, xRoom, xCab string
	}
	linkTuples := make([]linkTuple, 0, numLinks)
	nextFreePort := make([]int, numDevices)

	for l := 0; l < numLinks; l++ {
		dA := l % numDevices
		dB := (dA + 1 + (l / numDevices)) % numDevices
		if dA == dB {
			dB = (dA + 1) % numDevices
		}
		pA := nextFreePort[dA]
		pB := nextFreePort[dB]
		nextFreePort[dA]++
		nextFreePort[dB]++
		if pA >= portsPerDev || pB >= portsPerDev {
			t.Fatalf("exceeded ports per device at link %d (%d/%d)", l, pA, pB)
		}

		lnkID := fmt.Sprintf("lnk_%04d", l)
		srcDev := fmt.Sprintf("dev_%03d", dA)
		dstDev := fmt.Sprintf("dev_%03d", dB)
		srcIf := fmt.Sprintf("if_%03d_%02d", dA, pA)
		dstIf := fmt.Sprintf("if_%03d_%02d", dB, pB)
		occLinks[srcIf] = lnkID
		occLinks[dstIf] = lnkID

		rmA := fmt.Sprintf("DC-%d", (dA%3)+1)
		rmB := fmt.Sprintf("DC-%d", (dB%3)+1)
		cabA := fmt.Sprintf("A%02d", (dA%15)+1)
		cabB := fmt.Sprintf("A%02d", (dB%15)+1)

		sp := "intra_cabinet"
		xr, xc := "否", "否"
		if rmA != rmB {
			sp = "cross_room"
			xr, xc = "是", "是"
		} else if cabA != cabB {
			sp = "cross_cabinet"
			xc = "是"
		}
		linkTuples = append(linkTuples, linkTuple{lnkID, srcDev, srcIf, dstDev, dstIf, sp, xr, xc})
	}

	for d := 0; d < numDevices; d++ {
		devID := fmt.Sprintf("dev_%03d", d)
		host := fmt.Sprintf("SW-%03d", d)
		region := "华北区"
		if d%2 == 1 {
			region = "华东区"
		}
		room := fmt.Sprintf("DC-%d", (d%3)+1)
		cab := fmt.Sprintf("A%02d", (d%15)+1)
		uStart := (d/15)*2 + 1
		mgmtIP := fmt.Sprintf("10.50.%d.%d", d/200+1, d%200+10)
		if _, err := devStmt.Exec(devID, host, region, room, cab, uStart, mgmtIP, float64((d%20)*180), float64((d/20)*130)); err != nil {
			t.Fatal(err)
		}
		for p := 0; p < portsPerDev; p++ {
			ifID := fmt.Sprintf("if_%03d_%02d", d, p)
			portName := fmt.Sprintf("25GE1/0/%d", p+1)
			var occ any
			if lnkID, ok := occLinks[ifID]; ok {
				occ = lnkID
			}
			if _, err := ifStmt.Exec(ifID, devID, portName, p+1, "SFP28", "25G", "service", occ); err != nil {
				t.Fatal(err)
			}
		}
	}

	for _, lt := range linkTuples {
		if _, err := linkStmt.Exec(lt.id, lt.srcD, lt.srcIf, lt.dstD, lt.dstIf, lt.space, lt.xRoom, lt.xCab); err != nil {
			t.Fatal(err)
		}
	}

	devStmt.Close()
	ifStmt.Close()
	linkStmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// Execute full snapshot pipeline and check timings
	t0 := time.Now()
	settings, err := projSvc.GetProjectSettings(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	devices, err := devSvc.ListDevices(proj.ID)
	if err != nil || len(devices) != numDevices {
		t.Fatalf("ListDevices got %d err=%v", len(devices), err)
	}
	links, err := linkSvc.ListLinks(proj.ID)
	if err != nil || len(links) != numLinks {
		t.Fatalf("ListLinks got %d err=%v", len(links), err)
	}
	racks, err := rackSvc.ListRacks(proj.ID)
	if err != nil || len(racks) == 0 {
		t.Fatalf("ListRacks got %d err=%v", len(racks), err)
	}
	bom := BuildBOMSummaryFromLinksWithSettings(links, settings)
	PopulateBOMProcurement(bom, devices)
	if bom.TotalDevicesCount != numDevices || bom.TotalCablesCount != numLinks || bom.TotalOpticsCount != numLinks*2 {
		t.Fatalf("unexpected BOM counts: devs=%d cables=%d optics=%d", bom.TotalDevicesCount, bom.TotalCablesCount, bom.TotalOpticsCount)
	}

	opticMap, fiberMap, _ := dc.GetMediaDicts()
	hc := EvaluateHealthCheck(settings, devices, links, racks, opticMap, fiberMap)
	if hc == nil {
		t.Fatalf("expected non-nil health check summary")
	}
	snapElapsed := time.Since(t0)

	t1 := time.Now()
	portPage, err := devSvc.ListProjectInterfaces(proj.ID, model.ProjectInterfacesFilter{
		Keyword: "SW-1",
		Page:    3,
		PageSize: 50,
	})
	portElapsed := time.Since(t1)
	if err != nil || portPage.Total == 0 || len(portPage.Items) == 0 {
		t.Fatalf("ListProjectInterfaces failed: page=%+v err=%v", portPage, err)
	}
	if portElapsed >= 200*time.Millisecond {
		t.Fatalf("15k port query exceeded 200ms limit: %v", portElapsed)
	}

	// Verify table exports under full scale
	expSvc := NewLLDExportService(projSvc, devSvc, linkSvc, rackSvc, dc)
	procXLSX, _, err := expSvc.ExportTableXLSXFiltered(proj.ID, "procurement", TableExportFilter{})
	if err != nil || len(procXLSX) < 1000 {
		t.Fatalf("procurement xlsx export failed: len=%d err=%v", len(procXLSX), err)
	}
	linksXLSX, _, err := expSvc.ExportTableXLSXFiltered(proj.ID, "links", TableExportFilter{Keyword: "SW-001"})
	if err != nil || len(linksXLSX) < 1000 {
		t.Fatalf("links xlsx export failed: len=%d err=%v", len(linksXLSX), err)
	}

	t.Logf("M4 Scale (300 devs / 3000 links / 15000 ports): snapshot+BOM+Health=%v, 15kPortsQuery=%v, racks=%d", snapElapsed, portElapsed, len(racks))
}
