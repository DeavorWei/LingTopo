package service

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func auditDeviceCenter(t *testing.T) (*DeviceCenterService, *sql.DB) {
	t.Helper()
	db, err := database.OpenGlobalDB(filepath.Join(t.TempDir(), "global.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewDeviceCenterService(db), db
}

func TestDeviceCenterRejectsCorruptDictionaryJSON(t *testing.T) {
	for _, tc := range []struct {
		table, column string
		load          func(*DeviceCenterService) error
	}{
		{"interface_type_dict", "supported_rates_json", func(s *DeviceCenterService) error { _, err := s.ListInterfaceTypes(); return err }},
		{"interface_type_dict", "allowed_parts_json", func(s *DeviceCenterService) error { _, err := s.ListInterfaceTypes(); return err }},
		{"device_templates", "port_groups_json", func(s *DeviceCenterService) error { _, err := s.ListTemplates("", "", ""); return err }},
		{"device_templates", "chassis_slots_json", func(s *DeviceCenterService) error { _, err := s.GetTemplate("builtin_sw_24ge_4x"); return err }},
		{"linecard_templates", "port_groups_json", func(s *DeviceCenterService) error { _, err := s.ListLinecards(); return err }},
	} {
		t.Run(tc.table+"/"+tc.column, func(t *testing.T) {
			s, db := auditDeviceCenter(t)
			if _, err := db.Exec("UPDATE "+tc.table+" SET "+tc.column+" = ?", "{broken"); err != nil {
				t.Fatal(err)
			}
			if err := tc.load(s); err == nil || !strings.Contains(err.Error(), "损坏") {
				t.Fatalf("corrupt data must be explicit, got %v", err)
			}
		})
	}
}

func TestDeviceTemplateModelUniqueness(t *testing.T) {
	s, db := auditDeviceCenter(t)
	first, err := s.CreateTemplate(&model.DeviceTemplate{Model: "Audit-Unique", Category: "Accessory", UHeight: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTemplate(&model.DeviceTemplate{Model: " audit-UNIQUE ", Category: "Accessory", UHeight: 1}); err == nil {
		t.Fatal("case/space duplicate created")
	}
	other, err := s.CreateTemplate(&model.DeviceTemplate{Model: "Audit-Other", Category: "Accessory", UHeight: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTemplate(other.ID, &model.DeviceTemplate{Model: "AUDIT-UNIQUE", Category: "Accessory", UHeight: 1}); err == nil {
		t.Fatal("update introduced duplicate")
	}
	if _, err := db.Exec(`INSERT INTO device_templates(id, model, category) VALUES (?, ?, ?)`, "direct-duplicate", "audit-unique", "Accessory"); err == nil {
		t.Fatal("database did not enforce normalized uniqueness")
	}
	found, err := s.FindTemplateByModel(" AUDIT-unique ")
	if err != nil || found == nil || found.ID != first.ID {
		t.Fatalf("lookup: %+v, %v", found, err)
	}
}

func TestDeviceCenterValidatesCapabilitiesAndPackVersion(t *testing.T) {
	s, _ := auditDeviceCenter(t)
	for _, tc := range []struct {
		name  string
		group model.PortGroupDef
	}{
		{"unknown", model.PortGroupDef{InterfaceSpecCode: "unknown", Prefix: "P", Count: 1}},
		{"connector", model.PortGroupDef{InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", Connector: "QSFP28", Prefix: "P", Count: 1}},
		{"rate", model.PortGroupDef{InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", SupportedRates: []string{"25G"}, DefaultRate: "25G", Prefix: "P", Count: 1}},
		{"default", model.PortGroupDef{InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", SupportedRates: []string{"1G"}, DefaultRate: "10G", Prefix: "P", Count: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.CreateTemplate(&model.DeviceTemplate{Model: "Invalid-" + tc.name, UHeight: 1, PortGroups: []model.PortGroupDef{tc.group}}); err == nil {
				t.Fatal("invalid capability accepted")
			}
		})
	}
	if _, err := s.CreateTemplate(&model.DeviceTemplate{Model: "Valid-Subset", UHeight: 1, PortGroups: []model.PortGroupDef{{InterfaceSpecCode: "OPTIC_SFP_PLUS_10G", DefaultRate: "1G", SupportedRates: []string{"1G"}, Prefix: "GE", Count: 2}}}); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"", "2.0", "999"} {
		if _, err := s.ImportDeviceCenterPack(&model.DeviceCenterPack{FormatVersion: version}, true); err == nil {
			t.Fatalf("unsupported version %q accepted", version)
		}
	}
}

func TestDeviceCenterPackProtectsBuiltinAliasCaseVariants(t *testing.T) {
	s, db := auditDeviceCenter(t)
	var alias, canonical string
	if err := db.QueryRow(`SELECT alias, canonical FROM port_alias_dict WHERE is_builtin=1 AND LOWER(alias) != alias LIMIT 1`).Scan(&alias, &canonical); err != nil {
		t.Fatal(err)
	}
	pack := &model.DeviceCenterPack{FormatVersion: "1.0", PortAliases: []model.PortAliasDict{{Alias: strings.ToLower(alias), Canonical: "BadPrefix"}}}
	res, err := s.ImportDeviceCenterPack(pack, true)
	if err != nil || res.ImportedAliases != 0 || res.SkippedCount != 1 {
		t.Fatalf("builtin alias overwritten: %+v %v", res, err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM port_alias_dict WHERE LOWER(alias)=LOWER(?)`, alias).Scan(&count); err != nil || count != 1 {
		t.Fatalf("case variant inserted: %d %v", count, err)
	}
	var got string
	if err := db.QueryRow(`SELECT canonical FROM port_alias_dict WHERE alias=?`, alias).Scan(&got); err != nil || got != canonical {
		t.Fatalf("builtin changed: %q %v", got, err)
	}
}

func TestLegacyDuplicateTemplatesArePreservedAndDisambiguated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "global.db")
	db, err := database.OpenGlobalDB(path)
	if err != nil {
		t.Fatal(err)
	}
	var original string
	if err := db.QueryRow(`SELECT model FROM device_templates WHERE id='builtin_sw_24ge_4x'`).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP INDEX idx_device_templates_normalized_model`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO device_templates(id, model, category, remark) VALUES ('legacy-custom', ?, 'Accessory', 'keep me')`, strings.ToLower(original)); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = database.OpenGlobalDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := NewDeviceCenterService(db)
	tpl, err := s.GetTemplate("legacy-custom")
	if err != nil || !strings.Contains(tpl.Model, "-Recovered-") || !strings.Contains(tpl.Remark, "keep me") {
		t.Fatalf("legacy data lost: %+v %v", tpl, err)
	}
	found, err := s.FindTemplateByModel(original)
	if err != nil || found == nil || !found.IsBuiltin {
		t.Fatalf("ambiguous lookup: %+v %v", found, err)
	}
	name := tpl.Model
	if err := database.SeedBuiltinData(db); err != nil {
		t.Fatal(err)
	}
	tpl, err = s.GetTemplate("legacy-custom")
	if err != nil || tpl.Model != name {
		t.Fatalf("seed was not idempotent: %+v %v", tpl, err)
	}
}

func TestDeviceCenterRejectsStructurallyInvalidJSON(t *testing.T) {
	for _, tc := range []struct {
		name, query, value string
		load               func(*DeviceCenterService) error
	}{
		{"rates_null", "UPDATE interface_type_dict SET supported_rates_json=? WHERE code='ETH_RJ45_1G'", "null", func(s *DeviceCenterService) error { _, e := s.ListInterfaceTypes(); return e }},
		{"rates_null_item", "UPDATE interface_type_dict SET supported_rates_json=? WHERE code='ETH_RJ45_1G'", "[null]", func(s *DeviceCenterService) error { _, e := s.ListInterfaceTypes(); return e }},
		{"parts_null", "UPDATE interface_type_dict SET allowed_parts_json=? WHERE code='ETH_RJ45_1G'", "null", func(s *DeviceCenterService) error { _, e := s.ListInterfaceTypes(); return e }},
		{"parts_null_item", "UPDATE interface_type_dict SET allowed_parts_json=? WHERE code='ETH_RJ45_1G'", "[null]", func(s *DeviceCenterService) error { _, e := s.ListInterfaceTypes(); return e }},
		{"template_null", "UPDATE device_templates SET port_groups_json=? WHERE id='builtin_sw_24ge_4x'", "null", func(s *DeviceCenterService) error { _, e := s.GetTemplate("builtin_sw_24ge_4x"); return e }},
		{"template_null_item", "UPDATE device_templates SET port_groups_json=? WHERE id='builtin_sw_24ge_4x'", "[null]", func(s *DeviceCenterService) error { _, e := s.ListTemplates("", "", ""); return e }},
		{"template_empty", "UPDATE device_templates SET port_groups_json=? WHERE id='builtin_sw_24ge_4x'", "[]", func(s *DeviceCenterService) error { _, e := s.ListTemplates("", "", ""); return e }},
		{"chassis_null", "UPDATE device_templates SET chassis_slots_json=? WHERE id='builtin_sw_24ge_4x'", "null", func(s *DeviceCenterService) error { _, e := s.GetTemplate("builtin_sw_24ge_4x"); return e }},
		{"chassis_no_slots", "UPDATE device_templates SET chassis_slots_json=? WHERE id='builtin_chassis_4slot'", "{}", func(s *DeviceCenterService) error { _, e := s.GetTemplate("builtin_chassis_4slot"); return e }},
		{"chassis_null_slot", "UPDATE device_templates SET chassis_slots_json=? WHERE id='builtin_chassis_4slot'", `{"lpu_slots":[null]}`, func(s *DeviceCenterService) error { _, e := s.GetTemplate("builtin_chassis_4slot"); return e }},
		{"card_null", "UPDATE linecard_templates SET port_groups_json=? WHERE id='builtin_card_48x_sfp_plus'", "null", func(s *DeviceCenterService) error { _, e := s.GetLinecard("builtin_card_48x_sfp_plus"); return e }},
		{"card_null_item", "UPDATE linecard_templates SET port_groups_json=? WHERE id='builtin_card_48x_sfp_plus'", "[null]", func(s *DeviceCenterService) error { _, e := s.ListLinecards(); return e }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db := auditDeviceCenter(t)
			if _, err := db.Exec(tc.query, tc.value); err != nil {
				t.Fatal(err)
			}
			if err := tc.load(s); err == nil || !strings.Contains(err.Error(), "损坏") {
				t.Fatalf("invalid JSON shape was not explicit: %v", err)
			}
		})
	}
}

func TestDeviceCenterRejectsInvalidChassisSlotsBeforeWrite(t *testing.T) {
	s, _ := auditDeviceCenter(t)
	specs, err := s.GetInterfaceTypeMap()
	if err != nil {
		t.Fatal(err)
	}
	for _, slots := range []model.ChassisSlotsSpec{
		{LPUSlots: []string{""}},
		{LPUSlots: []string{"1", " 1 "}},
		{LPUSlots: []string{"1"}, MPUSlots: []string{"1"}},
	} {
		tpl := model.DeviceTemplate{Model: "Invalid-Slots", FormFactor: "chassis", UHeight: 1, ChassisSlots: slots}
		if _, err := s.CreateTemplate(&tpl); err == nil {
			t.Fatal("invalid slots were persisted and would fail subsequent reads")
		}
		if err := normalizeAndValidateTemplateWithSpecs(&tpl, false, specs); err == nil {
			t.Fatal("pack validation accepted invalid slots")
		}
	}
}

func TestDeviceCenterKeepsValidEmptyChassisAndAccessoryGroups(t *testing.T) {
	s, _ := auditDeviceCenter(t)
	if _, err := s.GetTemplate("builtin_chassis_4slot"); err != nil {
		t.Fatal(err)
	}
	created, err := s.CreateTemplate(&model.DeviceTemplate{Model: "Empty-Accessory", Category: "Accessory", UHeight: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetTemplate(created.ID); err != nil {
		t.Fatal(err)
	}
}
