package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"lingtopo/internal/model"
)

func deviceDomainEnv(t *testing.T) (*DeviceCenterService, *model.ProjectRegistry, *DeviceService, *LinkService) {
	t.Helper()
	_, dc, projects, devices, _, links, _, _ := setupPhase4Env(t)
	project, err := projects.CreateProject(&model.ProjectRegistry{Name: t.Name()})
	if err != nil {
		t.Fatal(err)
	}
	return dc, project, devices, links
}

func deviceDomainCreate(t *testing.T, devices *DeviceService, projectID, host, templateID string) *model.ProjectDevice {
	t.Helper()
	device, err := devices.CreateDevice(projectID, CreateDeviceRequest{Hostname: host, TemplateID: templateID})
	if err != nil {
		t.Fatal(err)
	}
	return device
}

func deviceDomainTemplate(t *testing.T, dc *DeviceCenterService, name string, ports ...model.PortGroupDef) *model.DeviceTemplate {
	t.Helper()
	template, err := dc.CreateTemplate(&model.DeviceTemplate{Model: name, Category: "Switch", FormFactor: "fixed", UHeight: 1, PortGroups: ports})
	if err != nil {
		t.Fatal(err)
	}
	return template
}

func deviceDomainPort(spec, name, rate string, supported ...string) model.PortGroupDef {
	return model.PortGroupDef{InterfaceSpecCode: spec, Prefix: name, NoIndex: true, Count: 1, DefaultRate: rate, SupportedRates: supported, PortRole: "service"}
}

func deviceDomainPatch(t *testing.T, raw string) UpdateDeviceRequest {
	t.Helper()
	var patch UpdateDeviceRequest
	if err := json.Unmarshal([]byte(raw), &patch); err != nil {
		t.Fatal(err)
	}
	return patch
}

func TestDeviceDomainUpdatePreservesOmittedAndClearsExplicitValues(t *testing.T) {
	_, project, devices, _ := deviceDomainEnv(t)
	u, power, weight := 5, 300.0, 10.0
	original, err := devices.CreateDevice(project.ID, CreateDeviceRequest{
		Hostname: "EDGE01", TemplateID: "builtin_sw_24ge_4x", Role: "core", Tier: "tier1", Status: "reused", SerialNo: "SN001",
		Region: "R1", Room: "Room1", Cabinet: "Cab1", UStart: &u, UHeight: 2, PowerW: &power, WeightKg: &weight,
		MgmtIP: "10.2.0.1", OnCanvas: true, CanvasX: 100, CanvasY: 200, CanvasColor: "#123456", Remark: "keep me",
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := devices.UpdateDevice(project.ID, original.ID, deviceDomainPatch(t, `{"canvas_color":"#ABC","canvas_x":0}`))
	if err != nil {
		t.Fatal(err)
	}
	d := result.Device
	if d.Hostname != original.Hostname || d.MgmtIP != original.MgmtIP || d.SerialNo != original.SerialNo || d.UStart == nil || *d.UStart != u ||
		d.Region != original.Region || d.Room != original.Room || d.Cabinet != original.Cabinet || d.Role != original.Role || d.Tier != original.Tier ||
		d.Status != "reused" || d.UHeight != 2 || d.PowerW != power || d.WeightKg != weight || d.Remark != "keep me" || !d.OnCanvas || d.CanvasY != 200 || d.CanvasX != 0 || d.CanvasColor != "#abc" {
		t.Fatalf("partial color/position update erased unrelated data: %+v", d)
	}
	// Existing Go callers keep their scalar field types and can issue partial nonzero edits.
	if _, err := devices.UpdateDevice(project.ID, d.ID, UpdateDeviceRequest{Remark: "Go patch"}); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"u_start":0}`, `{"u_start":null}`} {
		if _, err := devices.UpdateDevice(project.ID, d.ID, deviceDomainPatch(t, `{"u_start":5}`)); err != nil {
			t.Fatal(err)
		}
		result, err = devices.UpdateDevice(project.ID, d.ID, deviceDomainPatch(t, raw))
		if err != nil || result.Device.UStart != nil {
			t.Fatalf("explicit U clear %s failed: %+v %v", raw, result, err)
		}
	}
	result, err = devices.UpdateDevice(project.ID, d.ID, deviceDomainPatch(t, `{"role":"","tier":"","status":"","serial_no":"","region":"","room":"","cabinet":"","u_start":null,"mgmt_ip":"","remark":"","on_canvas":false,"canvas_x":0,"canvas_y":0,"canvas_color":"","power_w":0,"weight_kg":0}`))
	if err != nil {
		t.Fatal(err)
	}
	d = result.Device
	if d.Hostname != "EDGE01" || d.Role != "" || d.Tier != "" || d.Status != "new" || d.SerialNo != "" || d.Region != "" || d.Room != "" || d.Cabinet != "" ||
		d.UStart != nil || d.UHeight != 2 || d.MgmtIP != "" || d.Remark != "" || d.OnCanvas || d.CanvasX != 0 || d.CanvasY != 0 || d.CanvasColor != "" || d.PowerW != 0 || d.WeightKg != 0 {
		t.Fatalf("explicit empty/zero fields were not applied: %+v", d)
	}
	for _, raw := range []string{`{"hostname":""}`, `{"u_height":0}`, `{"power_w":-1}`} {
		if _, err := devices.UpdateDevice(project.ID, d.ID, deviceDomainPatch(t, raw)); err == nil {
			t.Fatalf("invalid required value accepted: %s", raw)
		}
	}
}

func TestDeviceDomainBatchVisualUpdatesValidateTargetsAndCountUnique(t *testing.T) {
	_, project, devices, _ := deviceDomainEnv(t)
	d := deviceDomainCreate(t, devices, project.ID, "VIS01", "builtin_sw_24ge_4x")
	if n, err := devices.UpdateDevicePositionsDetailed(project.ID, []model.DevicePositionPatch{{ID: d.ID, OnCanvas: true, CanvasX: 10, CanvasY: 20}, {ID: "missing", OnCanvas: false}}); err == nil || n != 0 {
		t.Fatalf("missing off-canvas ID should roll back all positions: n=%d err=%v", n, err)
	}
	if n, err := devices.BatchUpdateDeviceColorsDetailed(project.ID, []string{d.ID, "missing"}, "#abc"); err == nil || n != 0 {
		t.Fatalf("missing color target accepted: %d %v", n, err)
	}
	check, err := devices.GetDevice(project.ID, d.ID)
	if err != nil || check.OnCanvas || check.CanvasX != 0 || check.CanvasColor != "" {
		t.Fatalf("failed batch partially committed: %+v %v", check, err)
	}
	n, err := devices.BatchUpdateDeviceColorsDetailed(project.ID, []string{d.ID, " " + d.ID + " "}, "#ABC")
	if err != nil || n != 1 {
		t.Fatalf("color count must reflect unique devices: %d %v", n, err)
	}
	n, err = devices.UpdateDevicePositionsDetailed(project.ID, []model.DevicePositionPatch{{ID: d.ID, CanvasX: 1}, {ID: " " + d.ID + " ", OnCanvas: true, CanvasX: 30, CanvasY: 40}})
	if err != nil || n != 1 {
		t.Fatalf("position count must reflect unique devices: %d %v", n, err)
	}
	var partial []model.DevicePositionPatch
	if err := json.Unmarshal([]byte(fmt.Sprintf(`[{"id":%q,"canvas_x":0}]`, d.ID)), &partial); err != nil {
		t.Fatal(err)
	}
	if n, err := devices.UpdateDevicePositionsDetailed(project.ID, partial); err != nil || n != 1 {
		t.Fatalf("partial position failed: %d %v", n, err)
	}
	check, err = devices.GetDevice(project.ID, d.ID)
	if err != nil || !check.OnCanvas || check.CanvasX != 0 || check.CanvasY != 40 || check.CanvasColor != "#abc" {
		t.Fatalf("omitted visual values reset: %+v %v", check, err)
	}
	if err := devices.BatchUpdateDeviceColors(project.ID, []string{d.ID}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := devices.UpdateDevicePositionsDetailed(project.ID, []model.DevicePositionPatch{{ID: " "}}); err == nil {
		t.Fatal("blank position ID accepted")
	}
	if _, err := devices.BatchUpdateDeviceColorsDetailed(project.ID, []string{d.ID, " "}, "#fff"); err == nil {
		t.Fatal("blank color ID accepted")
	}
}

func TestDeviceDomainChassisSlotsUseDeviceSnapshotAndRollbackBatch(t *testing.T) {
	dc, project, devices, _ := deviceDomainEnv(t)
	template, err := dc.CreateTemplate(&model.DeviceTemplate{Model: "RegressionChassis", FormFactor: "chassis", Category: "Switch", UHeight: 2, ChassisSlots: model.ChassisSlotsSpec{LPUSlots: []string{"1", "2"}}})
	if err != nil {
		t.Fatal(err)
	}
	cards, err := dc.ListLinecards()
	if err != nil || len(cards) == 0 {
		t.Fatalf("missing linecard fixture: %v", err)
	}
	a := deviceDomainCreate(t, devices, project.ID, "CH01", template.ID)
	b := deviceDomainCreate(t, devices, project.ID, "CH02", template.ID)
	if _, err := devices.ConfigureChassisCards(project.ID, a.ID, []SlotCardConfigInput{{SlotNo: "99", CardTemplateID: cards[0].ID}}); err == nil {
		t.Fatal("undeclared LPU slot 99 accepted")
	}
	pdb, err := devices.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	template.ChassisSlots.LPUSlots = []string{"2"}
	raw, err := json.Marshal(template)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.Exec(`UPDATE project_devices SET template_snapshot_json=? WHERE id=?`, string(raw), b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := devices.BatchConfigureChassisCards(project.ID, model.BatchChassisCardsRequest{DeviceIDs: []string{a.ID, b.ID}, Slots: []SlotCardConfigInput{{SlotNo: "1", CardTemplateID: cards[0].ID}}}); err == nil {
		t.Fatal("batch ignored per-device snapshot slot declarations")
	}
	for _, id := range []string{a.ID, b.ID} {
		check, err := devices.GetDevice(project.ID, id)
		if err != nil || check.ChassisReady || len(check.ChassisCards) != 0 {
			t.Fatalf("invalid slot batch partially committed: %+v %v", check, err)
		}
	}
	if _, err := devices.ConfigureChassisCards(project.ID, a.ID, []SlotCardConfigInput{{SlotNo: " 1 ", CardTemplateID: cards[0].ID}}); err != nil {
		t.Fatalf("declared slot rejected: %v", err)
	}
}

func TestDeviceDomainCloneNamesAreTransactionalAndCaseInsensitive(t *testing.T) {
	_, project, devices, _ := deviceDomainEnv(t)
	src := deviceDomainCreate(t, devices, project.ID, "SW01", "builtin_sw_24ge_4x")
	deviceDomainCreate(t, devices, project.ID, "sw02", "builtin_sw_24ge_4x")
	const workers = 8
	start := make(chan struct{})
	failures := make(chan error, workers)
	var group sync.WaitGroup
	for i := 0; i < workers; i++ {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			<-start
			if i%2 == 0 {
				_, err := devices.CloneDevice(project.ID, src.ID, 0, 0)
				failures <- err
				return
			}
			_, err := devices.BatchCloneDevices(project.ID, model.BatchCloneDevicesRequest{DeviceIDs: []string{src.ID}, CountPerDevice: 2})
			failures <- err
		}(i)
	}
	close(start)
	group.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatalf("concurrent clone failed: %v", err)
		}
	}
	all, err := devices.ListDevices(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 14 {
		t.Fatalf("expected 2 original + 12 cloned devices, got %d", len(all))
	}
	seen := map[string]bool{}
	for _, d := range all {
		name := strings.ToLower(d.Hostname)
		if seen[name] {
			t.Fatalf("case-insensitive hostname collision: %s", d.Hostname)
		}
		seen[name] = true
	}
	if !seen["sw03"] || !seen["sw14"] {
		t.Fatalf("clone suffix allocation skipped/overwrote names: %+v", seen)
	}
}

func TestDeviceDomainDeletePrunesLiveAndSavedCanvasReferences(t *testing.T) {
	_, project, devices, _ := deviceDomainEnv(t)
	a := deviceDomainCreate(t, devices, project.ID, "DEL01", "builtin_sw_24ge_4x")
	b := deviceDomainCreate(t, devices, project.ID, "DEL02", "builtin_sw_24ge_4x")
	pdb, err := devices.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{a.ID, b.ID} {
		if _, err := pdb.Exec(`INSERT INTO canvas_annotations(id, linked_device_id, link_label) VALUES(?, ?, 'wire')`, fmt.Sprintf("ann%d", i), id); err != nil {
			t.Fatal(err)
		}
	}
	raw := fmt.Sprintf(`{"positions":[{"device_id":%q,"on_canvas":true,"future_position":9},{"device_id":%q,"on_canvas":false}],"annotations":[{"id":"ann0","linked_device_id":%q,"link_label":"wire","future_annotation":true},{"id":"ann1","linked_device_id":%q,"link_label":"wire"}],"future_layout":{"keep":true}}`, a.ID, b.ID, a.ID, b.ID)
	if _, err := pdb.Exec(`INSERT INTO canvas_layouts(id, name, device_count, payload_json) VALUES('layout1', 'Saved', 1, ?)`, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := devices.DeleteDeviceDetailed(project.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	verify := func(wantPositions int, deleted string) {
		t.Helper()
		var linked, label, payloadRaw string
		if err := pdb.QueryRow(`SELECT linked_device_id, link_label FROM canvas_annotations WHERE id=?`, deleted).Scan(&linked, &label); err != nil {
			t.Fatal(err)
		}
		if linked != "" || label != "" {
			t.Fatalf("live annotation retains deleted endpoint: %q %q", linked, label)
		}
		var count int
		if err := pdb.QueryRow(`SELECT payload_json, device_count FROM canvas_layouts WHERE id='layout1'`).Scan(&payloadRaw, &count); err != nil {
			t.Fatal(err)
		}
		var payload model.CanvasLayoutPayload
		if err := json.Unmarshal([]byte(payloadRaw), &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Positions) != wantPositions || count != 0 {
			t.Fatalf("saved layout retains deleted positions/count: %+v count=%d", payload, count)
		}
		for _, annotation := range payload.Annotations {
			if annotation.ID == deleted && (annotation.LinkedDeviceID != "" || annotation.LinkLabel != "") {
				t.Fatalf("saved annotation retains deleted endpoint: %+v", annotation)
			}
		}
		if !strings.Contains(payloadRaw, "future_layout") || !strings.Contains(payloadRaw, "future_annotation") {
			t.Fatalf("cleanup dropped unrelated layout extension data: %s", payloadRaw)
		}
	}
	verify(1, "ann0")
	if _, err := devices.BatchDeleteDevices(project.ID, []string{b.ID}); err != nil {
		t.Fatal(err)
	}
	verify(0, "ann1")
}

func TestDeviceDomainVisualLayoutGuardProtectsUserEdits(t *testing.T) {
	before := json.RawMessage(`{"positions":[{"device_id":"a","canvas_x":1},{"device_id":"x"},{"device_id":"b","canvas_x":2}],"annotations":[],"future":{"keep":true}}`)
	for _, test := range []struct {
		name, current string
		allowed       bool
	}{
		{"all_deleted", `{"positions":[{"device_id":"x"}],"annotations":[],"future":{"keep":true}}`, true},
		{"first_restored", `{"positions":[{"device_id":"a","canvas_x":1},{"device_id":"x"}],"annotations":[],"future":{"keep":true}}`, true},
		{"second_restored", `{"positions":[{"device_id":"x"},{"device_id":"b","canvas_x":2}],"annotations":[],"future":{"keep":true}}`, true},
		{"user_changed_grouped_position", `{"positions":[{"device_id":"a","canvas_x":9},{"device_id":"x"}],"annotations":[],"future":{"keep":true}}`, false},
		{"user_reordered_grouped_position", `{"positions":[{"device_id":"x"},{"device_id":"a","canvas_x":1}],"annotations":[],"future":{"keep":true}}`, false},
		{"user_duplicated_grouped_position", `{"positions":[{"device_id":"a","canvas_x":1},{"device_id":"a","canvas_x":1},{"device_id":"x"}],"annotations":[],"future":{"keep":true}}`, false},
		{"user_changed_unrelated_field", `{"positions":[{"device_id":"x"}],"annotations":[],"future":{"keep":false}}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			allowed, err := compatibleVisualLayout(before, json.RawMessage(test.current), map[string]bool{"a": true, "b": true})
			if err != nil || allowed != test.allowed {
				t.Fatalf("layout compatibility=%v, want %v, err=%v", allowed, test.allowed, err)
			}
		})
	}
}

func TestDeviceDomainRackConflictIsTypedAndPreservesPartialPlacement(t *testing.T) {
	_, project, devices, _ := deviceDomainEnv(t)
	u1, u2 := 1, 2
	a, err := devices.CreateDevice(project.ID, CreateDeviceRequest{Hostname: "RACK01", TemplateID: "builtin_sw_24ge_4x", Room: "Room", Cabinet: "Cab", UStart: &u1})
	if err != nil {
		t.Fatal(err)
	}
	_, err = devices.CreateDevice(project.ID, CreateDeviceRequest{Hostname: "RACK02", TemplateID: "builtin_sw_24ge_4x", Room: "Room", Cabinet: "Cab", UStart: &u2})
	if err != nil {
		t.Fatal(err)
	}
	_, err = devices.UpdateDevice(project.ID, a.ID, deviceDomainPatch(t, `{"u_start":2}`))
	var conflict *ErrDeviceUConflict
	if !errors.As(err, &conflict) {
		t.Fatalf("rack conflict must be typed for HTTP 409: %v", err)
	}
	check, err := devices.GetDevice(project.ID, a.ID)
	if err != nil || check.UStart == nil || *check.UStart != u1 || check.Room != "Room" || check.Cabinet != "Cab" {
		t.Fatalf("rejected placement mutated device: %+v %v", check, err)
	}
	pdb, err := devices.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.Exec(`UPDATE project_cabinets SET total_u=42 WHERE room='Room' AND cabinet='Cab'`); err != nil {
		t.Fatal(err)
	}
	u45 := 45
	_, err = devices.CreateDevice(project.ID, CreateDeviceRequest{Hostname: "RACK45", TemplateID: "builtin_sw_24ge_4x", Room: "Room", Cabinet: "Cab", UStart: &u45})
	if err == nil || errors.As(err, &conflict) {
		t.Fatalf("cabinet boundary violation must stay HTTP 400, got %v", err)
	}
	_, err = devices.UpdateDevice(project.ID, a.ID, deviceDomainPatch(t, `{"u_start":45}`))
	if errors.As(err, &conflict) || err == nil {
		t.Fatalf("out-of-range UpdateDevice must be HTTP 400, got %v", err)
	}
}

func TestDeviceDomainTemplateChangeNegotiatesOrRollsBackAllEndpoints(t *testing.T) {
	for _, mode := range []string{"negotiate", "media_error", "rate_error_after_peer_write", "media_error_with_unmatched_delete"} {
		t.Run(mode, func(t *testing.T) {
			dc, project, devices, links := deviceDomainEnv(t)
			oldTemplate := deviceDomainTemplate(t, dc, "Old", deviceDomainPort("OPTIC_SFP28_25G", "p1", "10G", "10G", "25G"), deviceDomainPort("OPTIC_SFP28_25G", "p2", "10G", "10G", "25G"))
			peerTemplate := deviceDomainTemplate(t, dc, "Peer", deviceDomainPort("OPTIC_SFP28_25G", "p1", "10G", "10G", "25G"))
			targetPort := deviceDomainPort("OPTIC_SFP28_25G", "p1", "25G", "25G")
			if strings.HasPrefix(mode, "media_error") {
				targetPort = deviceDomainPort("ETH_RJ45_10G", "p1", "10G", "10G")
			}
			targetPorts := []model.PortGroupDef{targetPort}
			if mode != "media_error_with_unmatched_delete" {
				targetPorts = append(targetPorts, deviceDomainPort("OPTIC_SFP28_25G", "p2", "25G", "25G"))
			}
			target := deviceDomainTemplate(t, dc, "New", targetPorts...)
			device := deviceDomainCreate(t, devices, project.ID, "HOST", oldTemplate.ID)
			peer := deviceDomainCreate(t, devices, project.ID, "PEER1", peerTemplate.ID)
			oldPorts, err := devices.ListDeviceInterfaces(project.ID, device.ID)
			if err != nil {
				t.Fatal(err)
			}
			peerPorts, err := devices.ListDeviceInterfaces(project.ID, peer.ID)
			if err != nil {
				t.Fatal(err)
			}
			inputs := []CreateLinkInput{{SrcDeviceID: device.ID, SrcInterfaceID: oldPorts[0].ID, DstDeviceID: peer.ID, DstInterfaceID: peerPorts[0].ID, PartCategory: "dac"}}
			if mode == "rate_error_after_peer_write" || mode == "media_error_with_unmatched_delete" {
				limited := deviceDomainTemplate(t, dc, "Limited", deviceDomainPort("OPTIC_SFP_PLUS_10G", "p1", "10G", "10G"))
				peer2 := deviceDomainCreate(t, devices, project.ID, "PEER2", limited.ID)
				ports, err := devices.ListDeviceInterfaces(project.ID, peer2.ID)
				if err != nil {
					t.Fatal(err)
				}
				inputs = append(inputs, CreateLinkInput{SrcDeviceID: device.ID, SrcInterfaceID: oldPorts[1].ID, DstDeviceID: peer2.ID, DstInterfaceID: ports[0].ID, PartCategory: "dac"})
			}
			createdLinks, err := links.CreateLinks(project.ID, inputs)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := devices.PreviewChangeDeviceTemplate(project.ID, device.ID, target.ID)
			if err != nil {
				t.Fatal(err)
			}
			if preview.CanMigrateSafely != (mode == "negotiate") {
				t.Fatalf("preview safety ignores physical compatibility: %+v", preview)
			}
			beforeCommit, err := devices.ListDeviceInterfaces(project.ID, peer.ID)
			if err != nil || beforeCommit[0].PortRate != "10G" {
				t.Fatalf("read-only preview mutated peer rate: %+v %v", beforeCommit, err)
			}
			result, changeErr := devices.ChangeDeviceTemplate(project.ID, device.ID, model.ChangeDeviceTemplateRequest{NewTemplateID: target.ID, DeleteUnmatchedLinks: mode == "media_error_with_unmatched_delete"})
			peerAfter, err := devices.ListDeviceInterfaces(project.ID, peer.ID)
			if err != nil {
				t.Fatal(err)
			}
			current, err := devices.GetDevice(project.ID, device.ID)
			if err != nil {
				t.Fatal(err)
			}
			portsAfter, err := devices.ListDeviceInterfaces(project.ID, device.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "negotiate" {
				if changeErr != nil || result.MigratedLinks != 1 || current.TemplateID != target.ID || peerAfter[0].PortRate != "25G" || portsAfter[0].PortRate != "25G" || portsAfter[0].ID == oldPorts[0].ID {
					t.Fatalf("template migration did not negotiate both endpoints: result=%+v err=%v current=%+v peer=%+v ports=%+v", result, changeErr, current, peerAfter, portsAfter)
				}
			} else {
				want := "介质"
				if mode == "rate_error_after_peer_write" {
					want = "速率"
				}
				if changeErr == nil || !strings.Contains(changeErr.Error(), want) {
					t.Fatalf("incompatible template change accepted or wrong failure: %v", changeErr)
				}
				if current.TemplateID != oldTemplate.ID || portsAfter[0].ID != oldPorts[0].ID || portsAfter[0].PortRate != "10G" || peerAfter[0].PortRate != "10G" {
					t.Fatalf("failed migration partially committed source/peer: current=%+v ports=%+v peer=%+v", current, portsAfter, peerAfter)
				}
				if portsAfter[0].OccupiedLinkID == nil || *portsAfter[0].OccupiedLinkID != createdLinks[0].ID {
					t.Fatal("failed migration lost original occupied link")
				}
				remainingLinks, err := links.ListLinks(project.ID)
				if err != nil || len(remainingLinks) != len(createdLinks) {
					t.Fatalf("failed migration deleted unmatched links: %+v %v", remainingLinks, err)
				}
				pdb, err := devices.projMgr.GetProjectDB(project.ID)
				if err != nil {
					t.Fatal(err)
				}
				var recycleCount int
				if err := pdb.QueryRow(`SELECT COUNT(*) FROM recycle_bin_items`).Scan(&recycleCount); err != nil {
					t.Fatal(err)
				}
				if recycleCount != 0 {
					t.Fatalf("failed migration committed %d recycle snapshots", recycleCount)
				}
			}
		})
	}
}
