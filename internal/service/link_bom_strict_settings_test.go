package service

import (
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func TestGetBOMSummaryRejectsCorruptPersistedCableSettings(t *testing.T) {
	for _, tc := range []struct{ name, key, value, want string }{
		{"invalid_bool", "settings_auto_round_cable_length", "maybe", "settings_auto_round_cable_length"},
		{"invalid_json", "settings_standard_cable_lengths_json", "{", "settings_standard_cable_lengths_json"},
		{"invalid_length", "settings_standard_cable_lengths_json", `{"dac":[-1]}`, "settings_standard_cable_lengths_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, projects, _, _, links, _, _ := setupPhase4Env(t)
			p, err := projects.CreateProject(&model.ProjectRegistry{Name: "bom-strict-settings"})
			if err != nil {
				t.Fatal(err)
			}
			db, err := projects.projMgr.GetProjectDB(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec("INSERT INTO project_meta(key,value) VALUES(?,?)", tc.key, tc.value); err != nil {
				t.Fatal(err)
			}
			if summary, err := links.GetBOMSummary(p.ID); err == nil || summary != nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("invalid setting produced BOM summary=%+v err=%v; want error containing %q", summary, err, tc.want)
			}
		})
	}
}

func TestGetBOMSummaryDefaultsOnlyMissingAndAcceptsEmptyLengthMap(t *testing.T) {
	_, _, projects, _, _, links, _, _ := setupPhase4Env(t)
	p, err := projects.CreateProject(&model.ProjectRegistry{Name: "bom-settings-defaults"})
	if err != nil {
		t.Fatal(err)
	}
	if summary, err := links.GetBOMSummary(p.ID); err != nil || summary == nil {
		t.Fatalf("missing settings should use defaults: summary=%+v err=%v", summary, err)
	}
	db, err := projects.projMgr.GetProjectDB(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO project_meta(key,value) VALUES('settings_standard_cable_lengths_json','{}')"); err != nil {
		t.Fatal(err)
	}
	if summary, err := links.GetBOMSummary(p.ID); err != nil || summary == nil {
		t.Fatalf("empty settings map remains compatible: summary=%+v err=%v", summary, err)
	}
}

func TestGetBOMSummaryPropagatesMetaReadFailures(t *testing.T) {
	_, _, projects, _, _, links, _, _ := setupPhase4Env(t)
	p, err := projects.CreateProject(&model.ProjectRegistry{Name: "bom-settings-sql-failure"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := projects.projMgr.GetProjectDB(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("ALTER TABLE project_meta RENAME TO original_project_meta"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE VIEW project_meta AS SELECT key, missing_column AS value FROM original_project_meta"); err != nil {
		t.Fatal(err)
	}
	if summary, err := links.GetBOMSummary(p.ID); err == nil || summary != nil {
		t.Fatalf("BOM settings query failure was hidden: summary=%+v err=%v", summary, err)
	}
}
