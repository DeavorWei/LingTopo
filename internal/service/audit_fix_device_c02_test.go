package service

import (
	"database/sql"
	"testing"

	"lingtopo/internal/model"
)

func auditC02Exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func auditC02Count(t *testing.T, db *sql.DB, want int, query string, args ...any) {
	t.Helper()
	var got int
	if err := db.QueryRow(query, args...).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("count=%d, want %d: %s", got, want, query)
	}
}

func TestAuditC02TemplateChangeMigratesPortConfiguration(t *testing.T) {
	for _, failMedia := range []bool{false, true} {
		name := "success"
		if failMedia {
			name = "media_failure_rolls_back"
		}
		t.Run(name, func(t *testing.T) {
			dc, project, devices, links := deviceDomainEnv(t)
			old := deviceDomainTemplate(t, dc, "C02 Old",
				deviceDomainPort("OPTIC_SFP_PLUS_10G", "p1", "10G", "10G"),
				deviceDomainPort("OPTIC_SFP_PLUS_10G", "p2", "10G", "10G"))
			targetPort := deviceDomainPort("OPTIC_SFP_PLUS_10G", "p1", "10G", "10G")
			if failMedia {
				targetPort = deviceDomainPort("ETH_RJ45_10G", "p1", "10G", "10G")
			}
			target := deviceDomainTemplate(t, dc, "C02 New", targetPort)
			device := deviceDomainCreate(t, devices, project.ID, "C02-HOST", old.ID)
			peer := deviceDomainCreate(t, devices, project.ID, "C02-PEER", old.ID)
			db, err := devices.projMgr.GetProjectDB(project.ID)
			if err != nil {
				t.Fatal(err)
			}
			portID := func(deviceID, name string) string {
				t.Helper()
				var id string
				if err := db.QueryRow(`SELECT id FROM device_interfaces WHERE device_id=? AND port_name=?`, deviceID, name).Scan(&id); err != nil {
					t.Fatal(err)
				}
				return id
			}
			mappedID, unmappedID := portID(device.ID, "p1"), portID(device.ID, "p2")
			created, err := links.CreateLinks(project.ID, []CreateLinkInput{{
				SrcDeviceID: device.ID, SrcInterfaceID: mappedID,
				DstDeviceID: peer.ID, DstInterfaceID: portID(peer.ID, "p1"), PartCategory: "dac",
			}})
			if err != nil || len(created) != 1 {
				t.Fatalf("create link: %v, %v", created, err)
			}
			linkID := created[0].ID
			for _, config := range []struct{ id, target string }{{"mapped", mappedID}, {"unmapped", unmappedID}} {
				auditC02Exec(t, db, `INSERT INTO device_port_l2l3_configs(id,device_id,target_type,target_id,port_mode,description) VALUES(?,?,'interface',?,'routed','keep config')`, config.id, device.ID, config.target)
			}
			auditC02Exec(t, db, `INSERT INTO device_l3_interfaces(id,device_id,if_type,if_name,physical_interface_id,description) VALUES('l3',?,'routed','routed-p1',?,'keep L3')`, device.ID, mappedID)
			// Simulate evidence for the old endpoint snapshot; it must not survive re-identification.
			auditC02Exec(t, db, `INSERT INTO link_media_confirmations(link_id,payload_json) VALUES(?,?)`, linkID,
				`{"version":1,"fingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","errors":["old media mismatch"],"confirmed_at":"2026-01-01 00:00:00"}`)
			if _, err := devices.PreviewChangeDeviceTemplate(project.ID, device.ID, target.ID); err != nil {
				t.Fatal(err)
			}
			auditC02Count(t, db, 1, `SELECT COUNT(*) FROM link_media_confirmations WHERE link_id=?`, linkID)
			result, err := devices.ChangeDeviceTemplate(project.ID, device.ID, model.ChangeDeviceTemplateRequest{
				NewTemplateID: target.ID, ManualMappings: map[string]string{mappedID: "p1"},
			})
			if failMedia {
				if err == nil {
					t.Fatal("incompatible media accepted")
				}
				auditC02Count(t, db, 1, `SELECT COUNT(*) FROM device_port_l2l3_configs WHERE id='mapped' AND target_id=?`, mappedID)
				auditC02Count(t, db, 1, `SELECT COUNT(*) FROM device_port_l2l3_configs WHERE id='unmapped' AND target_id=?`, unmappedID)
				auditC02Count(t, db, 1, `SELECT COUNT(*) FROM device_l3_interfaces WHERE id='l3' AND physical_interface_id=?`, mappedID)
				auditC02Count(t, db, 1, `SELECT COUNT(*) FROM link_media_confirmations WHERE link_id=?`, linkID)
				return
			}
			if err != nil || result.MigratedLinks != 1 {
				t.Fatalf("change template: %+v, %v", result, err)
			}
			newID := portID(device.ID, "p1")
			if newID == mappedID {
				t.Fatal("old interface was not replaced")
			}
			auditC02Count(t, db, 1, `SELECT COUNT(*) FROM device_port_l2l3_configs WHERE id='mapped' AND target_id=? AND port_mode='routed' AND description='keep config'`, newID)
			auditC02Count(t, db, 1, `SELECT COUNT(*) FROM device_l3_interfaces WHERE id='l3' AND physical_interface_id=? AND description='keep L3'`, newID)
			auditC02Count(t, db, 0, `SELECT COUNT(*) FROM device_port_l2l3_configs WHERE id='unmapped' OR target_id IN (?,?)`, mappedID, unmappedID)
			auditC02Count(t, db, 0, `SELECT COUNT(*) FROM device_interfaces WHERE id IN (?,?)`, mappedID, unmappedID)
			auditC02Count(t, db, 0, `SELECT COUNT(*) FROM link_media_confirmations WHERE link_id=?`, linkID)
		})
	}
}

func TestAuditC02ChassisCardChangeCleansPortConfiguration(t *testing.T) {
	for _, replace := range []bool{true, false} {
		name := "remove"
		if replace {
			name = "replace"
		}
		t.Run(name, func(t *testing.T) {
			dc, project, devices, _ := deviceDomainEnv(t)
			template, err := dc.CreateTemplate(&model.DeviceTemplate{
				Model: "C02 Chassis", FormFactor: "chassis", Category: "Switch", UHeight: 2,
				ChassisSlots: model.ChassisSlotsSpec{LPUSlots: []string{"1", "2"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			cards, err := dc.ListLinecards()
			if err != nil || len(cards) < 2 {
				t.Fatalf("need two linecard fixtures: %v", err)
			}
			device := deviceDomainCreate(t, devices, project.ID, "C02-CHASSIS", template.ID)
			initial := []SlotCardConfigInput{{SlotNo: "1", CardTemplateID: cards[0].ID}, {SlotNo: "2", CardTemplateID: cards[0].ID}}
			if _, err := devices.ConfigureChassisCards(project.ID, device.ID, initial); err != nil {
				t.Fatal(err)
			}
			db, err := devices.projMgr.GetProjectDB(project.ID)
			if err != nil {
				t.Fatal(err)
			}
			auditC02Exec(t, db, `INSERT INTO device_port_l2l3_configs(id,device_id,target_type,target_id) SELECT 'cfg_' || id, device_id, 'interface', id FROM device_interfaces WHERE device_id=?`, device.ID)
			var kept int
			if err := db.QueryRow(`SELECT COUNT(*) FROM device_interfaces WHERE device_id=? AND slot_no='2'`, device.ID).Scan(&kept); err != nil || kept == 0 {
				t.Fatalf("missing slot 2 interfaces: %d, %v", kept, err)
			}
			desired := []SlotCardConfigInput{initial[1]}
			if replace {
				desired = append(desired, SlotCardConfigInput{SlotNo: "1", CardTemplateID: cards[1].ID})
			}
			if _, err := devices.ConfigureChassisCards(project.ID, device.ID, desired); err != nil {
				t.Fatal(err)
			}
			auditC02Count(t, db, kept, `SELECT COUNT(*) FROM device_port_l2l3_configs WHERE device_id=?`, device.ID)
			auditC02Count(t, db, 0, `SELECT COUNT(*) FROM device_port_l2l3_configs c LEFT JOIN device_interfaces i ON i.id=c.target_id WHERE c.target_type='interface' AND i.id IS NULL`)
			auditC02Count(t, db, 0, `SELECT COUNT(*) FROM device_port_l2l3_configs c JOIN device_interfaces i ON i.id=c.target_id WHERE i.device_id=? AND i.slot_no='1'`, device.ID)
		})
	}
}

func TestAuditH08DeleteDevicesCleansMgmtIPAM(t *testing.T) {
	for _, batch := range []bool{false, true} {
		name := "single"
		if batch {
			name = "batch"
		}
		t.Run(name, func(t *testing.T) {
			_, project, devices, _ := deviceDomainEnv(t)
			create := func(host, ip string) *model.ProjectDevice {
				t.Helper()
				d, err := devices.CreateDevice(project.ID, CreateDeviceRequest{Hostname: host, TemplateID: "builtin_sw_24ge_4x", MgmtIP: ip})
				if err != nil {
					t.Fatal(err)
				}
				return d
			}
			a := create("H08-DELETE-A", "10.88.0.1")
			b := create("H08-DELETE-B", "10.88.0.2")
			kept := create("H08-KEEP", "10.88.0.3")
			db, err := devices.projMgr.GetProjectDB(project.ID)
			if err != nil {
				t.Fatal(err)
			}
			auditC02Count(t, db, 3, `SELECT COUNT(*) FROM project_ip_addresses WHERE role='mgmt'`)
			// Only mgmt rows are device-owned here; standalone host allocations must survive.
			auditC02Exec(t, db, `INSERT INTO project_ip_addresses(id,ip_addr,role,device_id) VALUES('host-ip','10.88.1.1','host',?)`, a.ID)
			if batch {
				result, err := devices.BatchDeleteDevices(project.ID, []string{a.ID, " " + b.ID + " ", a.ID, "missing", ""})
				if err != nil || result.DeletedDeviceCount != 2 {
					t.Fatalf("batch delete: %+v, %v", result, err)
				}
			} else if _, err := devices.DeleteDeviceDetailed(project.ID, a.ID); err != nil {
				t.Fatal(err)
			}
			wantMgmt := 2
			if batch {
				wantMgmt = 1
			}
			auditC02Count(t, db, wantMgmt, `SELECT COUNT(*) FROM project_ip_addresses WHERE role='mgmt'`)
			auditC02Count(t, db, 0, `SELECT COUNT(*) FROM project_ip_addresses a LEFT JOIN project_devices d ON d.id=a.device_id WHERE a.role='mgmt' AND d.id IS NULL`)
			auditC02Count(t, db, 1, `SELECT COUNT(*) FROM project_ip_addresses WHERE role='mgmt' AND device_id=?`, kept.ID)
			auditC02Count(t, db, 1, `SELECT COUNT(*) FROM project_ip_addresses WHERE id='host-ip' AND role='host'`)
		})
	}
}
