package service

import (
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"

	"lingtopo/internal/model"
)

func dataFinalExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func dataFinalCount(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestDataFinalPortRatesRequireValidCapabilityProof(t *testing.T) {
	dc, project, devices, _ := deviceDomainEnv(t)
	tpl := deviceDomainTemplate(t, dc, "FinalRateProof", deviceDomainPort("OPTIC_SFP_PLUS_10G", "p1", "10G", "1G", "10G"))
	device := deviceDomainCreate(t, devices, project.ID, "rate-proof", tpl.ID)
	db, err := devices.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	ports, err := devices.ListDeviceInterfaces(project.ID, device.ID)
	if err != nil || len(ports) != 1 {
		t.Fatalf("ports: %+v %v", ports, err)
	}
	portID := ports[0].ID
	assertRate := func(want string) {
		t.Helper()
		var got string
		if err := db.QueryRow("SELECT port_rate FROM device_interfaces WHERE id=?", portID).Scan(&got); err != nil || got != want {
			t.Fatalf("rate=%q want=%q err=%v", got, want, err)
		}
	}
	for _, raw := range []string{`{broken`, `null`, `{}`, `[""]`, `["10G","10g"]`, `["NOT_A_REAL_RATE"]`} {
		t.Run(raw, func(t *testing.T) {
			dataFinalExec(t, db, "UPDATE device_interfaces SET port_rate='',supported_rates_json=? WHERE id=?", raw, portID)
			if _, err := devices.ListDeviceInterfaces(project.ID, device.ID); err == nil {
				t.Fatal("device list accepted corrupt capability")
			}
			if _, err := devices.ListProjectInterfaces(project.ID, model.ProjectInterfacesFilter{}); err == nil {
				t.Fatal("project list accepted corrupt capability")
			}
			if _, err := devices.SwitchInterfaceRateWithConfirm(project.ID, portID, "NOT_A_REAL_RATE", true); err == nil {
				t.Fatal("switch accepted corrupt capability")
			}
			assertRate("")
		})
	}
	dataFinalExec(t, db, "UPDATE device_interfaces SET port_rate='',supported_rates_json='[]' WHERE id=?", portID)
	if _, err := devices.ListDeviceInterfaces(project.ID, device.ID); err != nil {
		t.Fatal(err)
	}
	if err := devices.SwitchInterfaceRate(project.ID, portID, "NOT_A_REAL_RATE"); err == nil {
		t.Fatal("empty capabilities authorized arbitrary target")
	}
	assertRate("")
	dataFinalExec(t, db, `UPDATE device_interfaces SET port_rate='10G',supported_rates_json='["1G","10G"]' WHERE id=?`, portID)
	if err := devices.SwitchInterfaceRate(project.ID, portID, "NOT_A_REAL_RATE"); err == nil {
		t.Fatal("valid capabilities authorized arbitrary target")
	}
	assertRate("10G")
	if err := devices.SwitchInterfaceRate(project.ID, portID, " 1g "); err != nil {
		t.Fatal(err)
	}
	assertRate("1G")
	dataFinalExec(t, db, `UPDATE device_interfaces SET port_rate='',supported_rates_json='["100G"]' WHERE id=?`, portID)
	if err := devices.SwitchInterfaceRate(project.ID, portID, "100G"); err == nil {
		t.Fatal("SFP+ inherited forged 100G capability")
	}
	assertRate("")
	dataFinalExec(t, db, `UPDATE device_interfaces SET interface_spec_code='',connector='SFP+',supported_rates_json='["1G","10G"]' WHERE id=?`, portID)
	if err := devices.SwitchInterfaceRate(project.ID, portID, "10G"); err != nil {
		t.Fatalf("valid legacy port proof: %v", err)
	}
	dataFinalExec(t, db, `UPDATE device_interfaces SET connector='unknown' WHERE id=?`, portID)
	if err := devices.SwitchInterfaceRate(project.ID, portID, "1G"); err == nil {
		t.Fatal("unregistered connector authorized switch")
	}
	assertRate("10G")
	dataFinalExec(t, db, `UPDATE device_interfaces SET connector='SFP+' WHERE id=?`, portID)
	dataFinalExec(t, dc.globalDB, `UPDATE interface_type_dict SET supported_rates_json='["NOT_A_REAL_RATE"]' WHERE code='OPTIC_SFP_PLUS_10G'`)
	if err := devices.SwitchInterfaceRate(project.ID, portID, "1G"); err == nil {
		t.Fatal("corrupt dictionary authorized switch")
	}
	assertRate("10G")
}

func TestDataFinalStoredTemplateConsumptionRejectsContradictionsWithoutWrites(t *testing.T) {
	dc, project, devices, _ := deviceDomainEnv(t)
	tpl := deviceDomainTemplate(t, dc, "FinalStoredTemplate", deviceDomainPort("OPTIC_SFP_PLUS_10G", "p1", "10G", "1G", "10G"))
	device := deviceDomainCreate(t, devices, project.ID, "stored-template", tpl.ID)
	db, err := devices.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	beforeDevices, beforePorts := dataFinalCount(t, db, "project_devices"), dataFinalCount(t, db, "device_interfaces")
	var sourceSnapshot string
	if err := db.QueryRow("SELECT template_snapshot_json FROM project_devices WHERE id=?", device.ID).Scan(&sourceSnapshot); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`[{"interface_spec_code":"OPTIC_SFP_PLUS_10G","connector":"SFP+","default_rate":"100G","supported_rates":["100G"],"prefix":"p","count":1}]`,
		`[{"interface_spec_code":"OPTIC_SFP_PLUS_10G","connector":"SFP+","default_rate":"10G","supported_rates":[],"prefix":"p","count":1}]`,
	} {
		dataFinalExec(t, dc.globalDB, "UPDATE device_templates SET port_groups_json=? WHERE id=?", raw, tpl.ID)
		if _, err := dc.GetTemplate(tpl.ID); err == nil {
			t.Fatal("GetTemplate accepted invalid historical capability")
		}
		if _, err := dc.FindTemplateByModel(tpl.Model); err == nil {
			t.Fatal("model lookup accepted invalid historical capability")
		}
		if _, err := devices.CreateDevice(project.ID, CreateDeviceRequest{Hostname: "rejected", TemplateID: tpl.ID}); err == nil {
			t.Fatal("created invalid template")
		}
		if _, err := devices.PreviewChangeDeviceTemplate(project.ID, device.ID, tpl.ID); err == nil {
			t.Fatal("preview accepted invalid template")
		}
		if _, err := devices.ChangeDeviceTemplate(project.ID, device.ID, model.ChangeDeviceTemplateRequest{NewTemplateID: tpl.ID}); err == nil {
			t.Fatal("change accepted invalid template")
		}
		var snapshot map[string]json.RawMessage
		if err := json.Unmarshal([]byte(sourceSnapshot), &snapshot); err != nil {
			t.Fatal(err)
		}
		snapshot["port_groups"] = json.RawMessage(raw)
		encoded, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		dataFinalExec(t, db, "UPDATE project_devices SET template_snapshot_json=? WHERE id=?", string(encoded), device.ID)
		if _, err := devices.CloneDevice(project.ID, device.ID, 0, 0); err == nil {
			t.Fatal("clone accepted invalid snapshot")
		}
		if _, err := devices.BatchCloneDevices(project.ID, model.BatchCloneDevicesRequest{DeviceIDs: []string{device.ID}}); err == nil {
			t.Fatal("batch clone accepted invalid snapshot")
		}
		if dataFinalCount(t, db, "project_devices") != beforeDevices || dataFinalCount(t, db, "device_interfaces") != beforePorts {
			t.Fatal("rejected consume changed project rows")
		}
		var stored string
		if err := dc.globalDB.QueryRow("SELECT port_groups_json FROM device_templates WHERE id=?", tpl.ID).Scan(&stored); err != nil || stored != raw {
			t.Fatalf("consumer rewrote source: %q %v", stored, err)
		}
	}
}

func TestDataFinalStoredTemplatePreservesSubsetAndMissingFieldDefaults(t *testing.T) {
	dc, project, devices, _ := deviceDomainEnv(t)
	tpl := deviceDomainTemplate(t, dc, "FinalLegacyValid", deviceDomainPort("OPTIC_SFP_PLUS_10G", "p1", "1G", "1G"))
	for _, tc := range []struct {
		name, raw, rate string
		rates           []string
	}{
		{"subset", `[{"interface_spec_code":"OPTIC_SFP_PLUS_10G","connector":"SFP+","default_rate":"1G","supported_rates":["1G"],"prefix":"p","count":1}]`, "1G", []string{"1G"}},
		{"missing", `[{"interface_spec_code":"OPTIC_SFP_PLUS_10G","prefix":"p","count":1}]`, "10G", []string{"1G", "2.5G", "10G"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dataFinalExec(t, dc.globalDB, "UPDATE device_templates SET port_groups_json=? WHERE id=?", tc.raw, tpl.ID)
			device := deviceDomainCreate(t, devices, project.ID, tc.name, tpl.ID)
			clone, err := devices.CloneDevice(project.ID, device.ID, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{device.ID, clone.ID} {
				ports, err := devices.ListDeviceInterfaces(project.ID, id)
				if err != nil || len(ports) != 1 || ports[0].PortRate != tc.rate || !reflect.DeepEqual(ports[0].SupportedRates, tc.rates) {
					t.Fatalf("legacy capability changed: %+v %v", ports, err)
				}
			}
			var stored string
			if err := dc.globalDB.QueryRow("SELECT port_groups_json FROM device_templates WHERE id=?", tpl.ID).Scan(&stored); err != nil || stored != tc.raw {
				t.Fatalf("consumer rewrote legacy source: %q %v", stored, err)
			}
		})
	}
}

func TestDataFinalStoredLinecardRejectsInvalidConsumption(t *testing.T) {
	dc, project, devices, _ := deviceDomainEnv(t)
	tpl, err := dc.CreateTemplate(&model.DeviceTemplate{Model: "FinalChassis", Category: "Switch", FormFactor: "chassis", UHeight: 2, ChassisSlots: model.ChassisSlotsSpec{LPUSlots: []string{"1"}}})
	if err != nil {
		t.Fatal(err)
	}
	device := deviceDomainCreate(t, devices, project.ID, "final-chassis", tpl.ID)
	cards, err := dc.ListLinecards()
	if err != nil || len(cards) == 0 {
		t.Fatalf("linecards: %v", err)
	}
	card := cards[0]
	if _, err := devices.ConfigureChassisCards(project.ID, device.ID, []SlotCardConfigInput{{SlotNo: "1", CardTemplateID: card.ID}}); err != nil {
		t.Fatal(err)
	}
	db, err := devices.projMgr.GetProjectDB(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	before := dataFinalCount(t, db, "device_interfaces")
	bad := `[{"interface_spec_code":"OPTIC_SFP_PLUS_10G","connector":"SFP+","default_rate":"100G","supported_rates":["100G"],"prefix":"p","count":1}]`
	dataFinalExec(t, dc.globalDB, "UPDATE linecard_templates SET port_groups_json=? WHERE id=?", bad, card.ID)
	if _, err := dc.GetLinecard(card.ID); err == nil {
		t.Fatal("GetLinecard accepted invalid capability")
	}
	if _, err := devices.ConfigureChassisCards(project.ID, device.ID, []SlotCardConfigInput{{SlotNo: "1", CardTemplateID: card.ID}}); err == nil {
		t.Fatal("configuration accepted invalid linecard")
	}
	dataFinalExec(t, db, "UPDATE device_chassis_cards SET port_groups_json=? WHERE device_id=?", bad, device.ID)
	if _, err := devices.CloneDevice(project.ID, device.ID, 0, 0); err == nil {
		t.Fatal("chassis clone accepted invalid card snapshot")
	}
	if dataFinalCount(t, db, "project_devices") != 1 || dataFinalCount(t, db, "device_interfaces") != before {
		t.Fatal("invalid linecard consumption changed instances")
	}
}

func TestDataFinalBuiltinCatalogConsumption(t *testing.T) {
	dc, _ := auditDeviceCenter(t)
	templates, err := dc.ListTemplates("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	cards, err := dc.ListLinecards()
	if err != nil {
		t.Fatal(err)
	}
	if len(templates) != 334 || len(cards) != 25 {
		t.Fatalf("catalog=%d templates/%d cards want334/25", len(templates), len(cards))
	}
	for _, tpl := range templates {
		if _, err := dc.GetTemplate(tpl.ID); err != nil {
			t.Fatalf("builtin %s: %v", tpl.ID, err)
		}
	}
	for _, card := range cards {
		if _, err := dc.GetLinecard(card.ID); err != nil {
			t.Fatalf("builtin card %s: %v", card.ID, err)
		}
	}
	t.Logf("all %d templates and %d linecards pass consumption validation", len(templates), len(cards))
}
