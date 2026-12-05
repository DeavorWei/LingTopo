package database_test

import (
	"path/filepath"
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
	if len(tpls) != 334 {
		t.Fatalf("expected exactly 334 builtin device templates, got %d", len(tpls))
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
