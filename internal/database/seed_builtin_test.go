package database_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/database"
	"lingtopo/internal/service"
)

func TestSeedBuiltinHuaweiSwitchesAndCards(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "global.db")
	db, err := database.OpenGlobalDB(dbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB failed: %v", err)
	}
	defer db.Close()

	svc := service.NewDeviceCenterService(db)

	specMap, err := svc.GetInterfaceTypeMap()
	if err != nil {
		t.Fatalf("GetInterfaceTypeMap failed: %v", err)
	}

	tpls, err := svc.ListTemplates("", "", "")
	if err != nil {
		t.Fatalf("ListTemplates failed: %v", err)
	}
	if len(tpls) != 330 {
		t.Fatalf("expected exactly 330 builtin device templates, got %d", len(tpls))
	}

	foundTarget := false
	foundS6730 := false
	foundS6780 := false
	foundCE6885 := false
	foundCE8865 := false
	foundCE9875 := false

	for _, tpl := range tpls {
		if tpl.FormFactor == "fixed" && tpl.Category != "Accessory" && len(tpl.PortGroups) == 0 {
			t.Errorf("fixed template %s (%s) has no port groups", tpl.ID, tpl.Model)
		}
		if tpl.FormFactor == "chassis" && len(tpl.ChassisSlots.LPUSlots) == 0 {
			t.Errorf("chassis template %s (%s) has no LPU slots", tpl.ID, tpl.Model)
		}
		for _, g := range tpl.PortGroups {
			if _, ok := specMap[g.InterfaceSpecCode]; !ok {
				t.Errorf("template %s (%s) references unknown interface spec %q", tpl.ID, tpl.Model, g.InterfaceSpecCode)
			}
		}
		ports, err := service.ExpandPortGroups(tpl.PortGroups, "")
		if err != nil {
			t.Errorf("template %s (%s) ExpandPortGroups failed: %v", tpl.ID, tpl.Model, err)
		}
		if len(ports) != tpl.TotalPorts {
			t.Errorf("template %s (%s) expanded %d ports, TotalPorts=%d", tpl.ID, tpl.Model, len(ports), tpl.TotalPorts)
		}

		switch tpl.Model {
		case "S5732-H44S4X6QZ-V2":
			foundTarget = true
			if tpl.TotalPorts != 56 {
				t.Errorf("S5732-H44S4X6QZ-V2 expected 56 ports (44+4+6+1+1), got %d", tpl.TotalPorts)
			}
		case "S6730-H48X6C-TV2":
			foundS6730 = true
			if tpl.ID != "builtin_huawei_s6730_h48x6c_tv2" || tpl.TotalPorts != 56 {
				t.Errorf("S6730-H48X6C-TV2 mismatch: id=%s ports=%d", tpl.ID, tpl.TotalPorts)
			}
		case "S6780-H4Z":
			foundS6780 = true
			if tpl.FormFactor != "chassis" || len(tpl.ChassisSlots.LPUSlots) != 4 {
				t.Errorf("S6780-H4Z mismatch: form=%s slots=%v", tpl.FormFactor, tpl.ChassisSlots.LPUSlots)
			}
		case "CE6885-48YS8CQ":
			foundCE6885 = true
			if tpl.TotalPorts != 58 {
				t.Errorf("CE6885-48YS8CQ expected 58 ports (48+8+1+1), got %d", tpl.TotalPorts)
			}
		case "CE8865-4C":
			foundCE8865 = true
			if tpl.FormFactor != "chassis" || tpl.UHeight != 2 || len(tpl.ChassisSlots.LPUSlots) != 4 {
				t.Errorf("CE8865-4C mismatch: form=%s u=%d slots=%v", tpl.FormFactor, tpl.UHeight, tpl.ChassisSlots.LPUSlots)
			}
		case "CE9875-128EO":
			foundCE9875 = true
			if tpl.UHeight != 4 || tpl.TotalPorts != 132 {
				t.Errorf("CE9875-128EO expected 4U and 132 ports (128+2+1+1), got %dU %d ports", tpl.UHeight, tpl.TotalPorts)
			}
		}
	}

	if !foundTarget {
		t.Errorf("S5732-H44S4X6QZ-V2 not found in builtin templates")
	}
	if !foundS6730 {
		t.Errorf("S6730-H48X6C-TV2 not found in builtin templates")
	}
	if !foundS6780 {
		t.Errorf("S6780-H4Z not found in builtin templates")
	}
	if !foundCE6885 || !foundCE8865 || !foundCE9875 {
		t.Errorf("missing CloudEngine templates: ce6885=%v ce8865=%v ce9875=%v", foundCE6885, foundCE8865, foundCE9875)
	}

	cards, err := svc.ListLinecards()
	if err != nil {
		t.Fatalf("ListLinecards failed: %v", err)
	}
	if len(cards) != 25 {
		t.Fatalf("expected exactly 25 builtin linecards, got %d", len(cards))
	}
	for _, c := range cards {
		for _, g := range c.PortGroups {
			if _, ok := specMap[g.InterfaceSpecCode]; !ok {
				t.Errorf("linecard %s (%s) references unknown interface spec %q", c.ID, c.CardModel, g.InterfaceSpecCode)
			}
		}
		if _, err := service.ExpandPortGroups(c.PortGroups, "1"); err != nil {
			t.Errorf("linecard %s (%s) ExpandPortGroups failed: %v", c.ID, c.CardModel, err)
		}
	}
}

func TestRetiredBuiltinAccessoriesRemoved(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "global.db")
	db, err := database.OpenGlobalDB(dbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB failed: %v", err)
	}
	defer db.Close()

	retired := []struct {
		id    string
		model string
	}{
		{"builtin_acc_cable_mgr_1u", "1U水平理线器"},
		{"builtin_acc_odf_24", "1U 24口ODF光纤配线架"},
		{"builtin_acc_pdu_1u", "1U机柜PDU电源分配单元"},
		{"builtin_acc_blank_1u", "1U机柜盲板/预留位"},
	}

	assertRetiredAbsent := func(phase string) {
		t.Helper()
		for _, item := range retired {
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM device_templates WHERE id = ?`, item.id).Scan(&count); err != nil {
				t.Fatalf("%s query %s failed: %v", phase, item.id, err)
			}
			if count != 0 {
				t.Fatalf("%s expected retired builtin %s to be deleted, got count=%d", phase, item.id, count)
			}
		}
		var patchCount int
		if err := db.QueryRow(`SELECT COUNT(*) FROM device_templates WHERE id = 'builtin_acc_patch_24' AND is_builtin = 1`).Scan(&patchCount); err != nil {
			t.Fatalf("%s query patch panel failed: %v", phase, err)
		}
		if patchCount != 1 {
			t.Fatalf("%s expected builtin_acc_patch_24 to remain, got count=%d", phase, patchCount)
		}
	}

	assertRetiredAbsent("fresh_open")

	// Simulate an existing global.db that still contains the retired builtin rows plus a custom accessory.
	for _, item := range retired {
		if _, err := db.Exec(`
			INSERT INTO device_templates (id, vendor, category, form_factor, model, display_name, u_height, power_w, weight_kg, icon_type, port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at)
			VALUES (?, 'Generic', 'Accessory', 'fixed', ?, ?, 1, 0, 1, 'accessory', '[]', '{}', '', 1, '', '')
		`, item.id, item.model, item.model); err != nil {
			t.Fatalf("seed legacy retired row %s failed: %v", item.id, err)
		}
	}
	if _, err := db.Exec(`
		INSERT INTO device_templates (id, vendor, category, form_factor, model, display_name, u_height, power_w, weight_kg, icon_type, port_groups_json, chassis_slots_json, remark, is_builtin, created_at, updated_at)
		VALUES ('custom_odf_user', 'Custom', 'Accessory', 'fixed', '用户自定义ODF-48', '用户自定义ODF-48', 1, 0, 2, 'accessory', '[]', '{}', '', 0, '', '')
	`); err != nil {
		t.Fatalf("seed custom accessory failed: %v", err)
	}

	if err := database.SeedBuiltinData(db); err != nil {
		t.Fatalf("re-seed failed: %v", err)
	}
	assertRetiredAbsent("reseed_cleanup")

	var customCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM device_templates WHERE id = 'custom_odf_user' AND is_builtin = 0`).Scan(&customCount); err != nil {
		t.Fatalf("query custom accessory failed: %v", err)
	}
	if customCount != 1 {
		t.Fatalf("expected custom accessory to be preserved, got count=%d", customCount)
	}
}

func TestSeedBuiltinGenericServersLANAndManagement(t *testing.T) {
	db, err := database.OpenGlobalDB(filepath.Join(t.TempDir(), "global.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := service.NewDeviceCenterService(db)
	cases := []struct {
		id, model string
		height    int
	}{
		{"builtin_srv_1u_port1_9", "1U通用机架服务器 (port1-9)", 1},
		{"builtin_srv_2u_port1_9", "2U通用机架服务器 (port1-9)", 2},
	}
	check := func(t *testing.T) {
		t.Helper()
		for _, tc := range cases {
			t.Run(tc.id, func(t *testing.T) {
				tpl, err := svc.GetTemplate(tc.id)
				if err != nil {
					t.Fatal(err)
				}
				if tpl.ID != tc.id || tpl.Model != tc.model || tpl.UHeight != tc.height {
					t.Errorf("template identity changed: id=%q model=%q height=%d", tpl.ID, tpl.Model, tpl.UHeight)
				}
				if len(tpl.PortGroups) != 2 || tpl.TotalPorts != 10 {
					t.Fatalf("want LAN group plus independent meth (10 ports), got %d groups and %d ports", len(tpl.PortGroups), tpl.TotalPorts)
				}
				mgmt := tpl.PortGroups[1]
				if mgmt.Prefix != "meth" || mgmt.Count != 1 || !mgmt.NoIndex {
					t.Errorf("meth must be one exact unnumbered port: %+v", mgmt)
				}
				for _, text := range []string{tpl.DisplayName, tpl.Remark} {
					if !strings.Contains(text, "LAN") || !strings.Contains(text, "meth") {
						t.Errorf("display/remark must describe LAN and independent meth: %q", text)
					}
				}
				ports, err := service.ExpandPortGroups(tpl.PortGroups, "")
				if err != nil {
					t.Fatal(err)
				}
				if len(ports) != 10 {
					t.Fatalf("want exactly port1..port9 plus meth, got %d ports", len(ports))
				}
				for i, port := range ports {
					name, spec, role := fmt.Sprintf("port%d", i+1), "ETH_RJ45_1G", "service"
					if i == 9 {
						name, spec, role = "meth", "MGMT_ETH_RJ45", "mgmt"
					}
					if port.PortName != name || port.PortIndex != i+1 || port.InterfaceSpecCode != spec || port.PortRole != role {
						t.Errorf("port %d identity/role mismatch: %+v", i+1, port)
					}
					if port.Connector != "RJ45" || port.PortRate != "1G" || len(port.SupportedRates) != 1 || port.SupportedRates[0] != "1G" {
						t.Errorf("port %s must be 1G RJ45 without optical capabilities: %+v", name, port)
					}
				}
			})
		}
	}
	t.Run("initial", check)

	// Simulate historical seed rows only in this test's temporary database.
	legacyGroups := `[{"group_name":"legacy optical ports","interface_spec_code":"OPTIC_SFP_PLUS_10G","connector":"SFP+","default_rate":"10G","supported_rates":["1G","2.5G","10G"],"prefix":"port","start_index":1,"count":9,"port_role":"service"}]`
	for _, tc := range cases {
		if _, err := db.Exec(`UPDATE device_templates SET port_groups_json=?, display_name='legacy', remark='legacy' WHERE id=?`, legacyGroups, tc.id); err != nil {
			t.Fatal(err)
		}
	}
	for _, phase := range []string{"reseed", "idempotent"} {
		if err := database.SeedBuiltinData(db); err != nil {
			t.Fatal(err)
		}
		t.Run(phase, check)
	}
}
