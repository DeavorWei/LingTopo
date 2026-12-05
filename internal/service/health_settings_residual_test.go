package service

import (
	"database/sql"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

type healthResidualEnv struct {
	db       *sql.DB
	id       string
	projects *ProjectService
	racks    *RackService
	health   *HealthService
}

func newHealthResidualEnv(t *testing.T) healthResidualEnv {
	t.Helper()
	_, _, projects, _, racks, _, health, _ := setupPhase4Env(t)
	p, err := projects.CreateProject(&model.ProjectRegistry{Name: "health-settings-residual"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := projects.projMgr.GetProjectDB(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"one", "two"} {
		if _, err := db.Exec("INSERT INTO project_devices(id, hostname, category, model, region, room, cabinet, u_start) VALUES(?, ?, 'Switch', 'TestModel', 'UnknownRegion', 'UnknownRoom', ?, 1)", id, id, id); err != nil {
			t.Fatal(err)
		}
	}
	return healthResidualEnv{db, p.ID, projects, racks, health}
}

func (e healthResidualEnv) set(t *testing.T, key, value string) {
	t.Helper()
	if _, err := e.db.Exec("INSERT INTO project_meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value); err != nil {
		t.Fatal(err)
	}
}

func (e healthResidualEnv) assertNoCabinets(t *testing.T) {
	t.Helper()
	var count int
	if err := e.db.QueryRow("SELECT COUNT(*) FROM project_cabinets").Scan(&count); err != nil || count != 0 {
		t.Fatalf("unexpected cabinet mutation: count=%d err=%v", count, err)
	}
}

func TestHealthResidualR04RealServiceUsesExplicitCatalog(t *testing.T) {
	e := newHealthResidualEnv(t)
	e.set(t, "settings_regions_json", `["RegisteredRegion"]`)
	e.set(t, "settings_rooms_json", `[{"name":"RegisteredRoom","region":"RegisteredRegion","remark":"catalog"}]`)
	for run := 0; run < 2; run++ {
		settings, err := e.projects.GetProjectSettings(e.id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(settings.Regions, []string{"RegisteredRegion"}) || len(settings.Rooms) != 1 || settings.Rooms[0].Name != "RegisteredRoom" {
			t.Fatalf("observed locations registered themselves: %+v", settings)
		}
		if !reflect.DeepEqual(settings.SuggestedRegions, []string{"RegisteredRegion", "UnknownRegion"}) || len(settings.SuggestedRooms) != 2 || settings.SuggestedRooms[1].Name != "UnknownRoom" {
			t.Fatalf("UI lost observed suggestions: %+v", settings)
		}
		summary, err := e.health.RunHealthCheck(e.id)
		if err != nil {
			t.Fatal(err)
		}
		var findings []model.HealthCheckIssue
		for _, issue := range summary.Issues {
			if issue.RuleID == "R-04" {
				findings = append(findings, issue)
			}
		}
		if len(findings) != 4 {
			t.Fatalf("real RunHealthCheck run %d: R04=%d, want 4; %+v", run, len(findings), summary)
		}
	}
	var raw string
	if err := e.db.QueryRow("SELECT value FROM project_meta WHERE key='settings_regions_json'").Scan(&raw); err != nil || raw != `["RegisteredRegion"]` {
		t.Fatalf("catalog mutated: %q %v", raw, err)
	}
}

func TestHealthResidualCorruptSettingsDoNotRebuildOrDefault(t *testing.T) {
	e := newHealthResidualEnv(t)
	for _, tc := range []struct{ name, key, value string }{
		{"regions_syntax", "settings_regions_json", `["registered",`},
		{"regions_null", "settings_regions_json", "null"},
		{"regions_object", "settings_regions_json", "{}"},
		{"regions_null_member", "settings_regions_json", "[null]"},
		{"regions_empty_name", "settings_regions_json", `[" "]`},
		{"rooms_syntax", "settings_rooms_json", "["},
		{"rooms_null", "settings_rooms_json", "null"},
		{"rooms_object", "settings_rooms_json", "{}"},
		{"rooms_null_member", "settings_rooms_json", "[null]"},
		{"rooms_no_name", "settings_rooms_json", `[{"region":"R"}]`},
		{"rooms_wrong_type", "settings_rooms_json", `[{"name":"room","region":5}]`},
		{"disabled_syntax", "settings_health_disabled_rules_json", "["},
		{"disabled_null", "settings_health_disabled_rules_json", "null"},
		{"disabled_null_member", "settings_health_disabled_rules_json", "[null]"},
		{"disabled_wrong_type", "settings_health_disabled_rules_json", `[4]`},
		{"lengths_syntax", "settings_standard_cable_lengths_json", "{"},
		{"lengths_null", "settings_standard_cable_lengths_json", "null"},
		{"lengths_array", "settings_standard_cable_lengths_json", "[]"},
		{"lengths_negative", "settings_standard_cable_lengths_json", `{"dac":[-1]}`},
		{"lengths_null_member", "settings_standard_cable_lengths_json", `{"dac":[null]}`},
		{"lengths_empty", "settings_standard_cable_lengths_json", `{"dac":[]}`},
		{"title_syntax", "settings_title_block_json", "{"},
		{"title_null", "settings_title_block_json", "null"},
		{"title_array", "settings_title_block_json", "[]"},
		{"title_null_field", "settings_title_block_json", `{"company":null}`},
		{"title_wrong_type", "settings_title_block_json", `{"company":5}`},
		{"setup_bad_bool", "settings_setup_completed", "perhaps"},
		{"round_bad_bool", "settings_auto_round_cable_length", "perhaps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e.set(t, tc.key, tc.value)
			settings, err := e.projects.GetProjectSettings(e.id)
			if err == nil || settings != nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("bad settings defaulted: settings=%+v err=%v", settings, err)
			}
			if summary, err := e.health.RunHealthCheck(e.id); err == nil || summary != nil {
				t.Fatalf("false health verdict: %+v %v", summary, err)
			}
			e.assertNoCabinets(t)
			var raw string
			if err := e.db.QueryRow("SELECT value FROM project_meta WHERE key=?", tc.key).Scan(&raw); err != nil || raw != tc.value {
				t.Fatalf("damaged setting overwritten: %q %v", raw, err)
			}
			if _, err := e.db.Exec("DELETE FROM project_meta WHERE key=?", tc.key); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestHealthResidualSettingsReadSQLScanAndRowsFailures(t *testing.T) {
	for _, tc := range []struct{ name, view, want string }{
		{"sql", "SELECT missing_column AS key, '[]' AS value", "读取项目设置失败"},
		{"scan", "SELECT 'settings_regions_json' AS key, NULL AS value", "读取项目设置记录失败"},
		{"rows", "SELECT 'settings_regions_json' AS key, '[]' AS value UNION ALL SELECT 'settings_rooms_json', json_extract('broken', '$')", "遍历项目设置失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newHealthResidualEnv(t)
			if _, err := e.db.Exec("ALTER TABLE project_meta RENAME TO original_project_meta"); err != nil {
				t.Fatal(err)
			}
			if _, err := e.db.Exec("CREATE VIEW project_meta AS " + tc.view); err != nil {
				t.Fatal(err)
			}
			if settings, err := e.projects.GetProjectSettings(e.id); err == nil || settings != nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("failure hidden: settings=%+v err=%v want=%s", settings, err, tc.want)
			}
			if summary, err := e.health.RunHealthCheck(e.id); err == nil || summary != nil {
				t.Fatalf("failure produced health verdict: %+v %v", summary, err)
			}
			e.assertNoCabinets(t)
		})
	}
	for _, table := range []string{"project_devices", "project_cabinets"} {
		t.Run("suggestions_"+table, func(t *testing.T) {
			e := newHealthResidualEnv(t)
			if _, err := e.db.Exec("ALTER TABLE " + table + " RENAME TO original_" + table); err != nil {
				t.Fatal(err)
			}
			if _, err := e.db.Exec("CREATE VIEW " + table + " AS SELECT NULL AS region, 'room' AS room"); err != nil {
				t.Fatal(err)
			}
			if settings, err := e.projects.GetProjectSettings(e.id); err == nil || settings != nil || !strings.Contains(err.Error(), "位置建议记录失败") {
				t.Fatalf("suggestion Scan failure hidden: %+v %v", settings, err)
			}
		})
	}
}

func TestHealthResidualDefaultRackUAbsenceVersusInvalidAndSQL(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("CREATE TABLE project_meta(key TEXT PRIMARY KEY, value)"); err != nil {
		t.Fatal(err)
	}
	if got, err := GetProjectDefaultRackU(db); got != 42 || err != nil {
		t.Fatalf("absent default=%d err=%v", got, err)
	}
	for _, tc := range []struct {
		raw  string
		want int
	}{{"4", 4}, {"60", 60}, {" 24 ", 24}, {"", 0}, {"0", 0}, {"3", 0}, {"61", 0}, {"-1", 0}, {"42.0", 0}, {"NaN", 0}, {"9223372036854775808", 0}} {
		if _, err := db.Exec("INSERT INTO project_meta(key,value) VALUES('settings_default_rack_u',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", tc.raw); err != nil {
			t.Fatal(err)
		}
		got, err := GetProjectDefaultRackU(db)
		if got != tc.want || (err != nil) != (tc.want == 0) {
			t.Fatalf("raw=%q got=%d err=%v want=%d", tc.raw, got, err, tc.want)
		}
	}
	if _, err := db.Exec("UPDATE project_meta SET value=NULL"); err != nil {
		t.Fatal(err)
	}
	if got, err := GetProjectDefaultRackU(db); err == nil || got != 0 {
		t.Fatalf("Scan failure defaulted: %d %v", got, err)
	}
	if _, err := db.Exec("DROP TABLE project_meta"); err != nil {
		t.Fatal(err)
	}
	if got, err := GetProjectDefaultRackU(db); err == nil || got != 0 {
		t.Fatalf("SQL failure defaulted: %d %v", got, err)
	}
}

func TestHealthResidualBadDefaultUNeverMutatesOrMisclassifies(t *testing.T) {
	for _, bad := range []string{"broken", "0", "3", "61", "-1", ""} {
		t.Run(fmt.Sprintf("U_%q", bad), func(t *testing.T) {
			e := newHealthResidualEnv(t)
			e.set(t, "settings_default_rack_u", bad)
			if racks, err := e.racks.ListRacks(e.id); err == nil || racks != nil {
				t.Fatalf("bad U listed racks: %+v %v", racks, err)
			}
			if conflicts, err := ComputeDeviceUConflicts(e.db); err == nil || conflicts != nil {
				t.Fatalf("bad U produced conflict verdict: %v %v", conflicts, err)
			}
			if summary, err := e.health.RunHealthCheck(e.id); err == nil || summary != nil {
				t.Fatalf("bad U produced health verdict: %+v %v", summary, err)
			}
			if cabinet, err := e.racks.CreateCabinet(e.id, model.CreateCabinetRequest{Room: "room", Cabinet: "cab"}); err == nil || cabinet != nil {
				t.Fatalf("bad U created cabinet: %+v %v", cabinet, err)
			}
			if _, err := e.racks.BatchUpdateTotalU(e.id, 24); err == nil {
				t.Fatal("bad U was overwritten by batch update")
			}
			if _, err := e.projects.UpdateProjectSettings(e.id, model.UpdateProjectSettingsRequest{Regions: []string{"Renamed"}, DefaultRackU: 24, RegionRenames: map[string]string{"UnknownRegion": "Renamed"}}); err == nil {
				t.Fatal("bad U was overwritten by settings update")
			}
			tx, err := e.db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			start := 1
			if conflict, _, err := EnsureCabinetAndValidateUTx(tx, "", "UnknownRegion", "UnknownRoom", "new", &start, 1); err == nil || conflict {
				t.Fatalf("bad U insertion/misclassification: conflict=%v err=%v", conflict, err)
			}
			_ = tx.Rollback()
			e.assertNoCabinets(t)
			var raw, region string
			if err := e.db.QueryRow("SELECT value FROM project_meta WHERE key='settings_default_rack_u'").Scan(&raw); err != nil || raw != bad {
				t.Fatalf("bad U changed: %q %v", raw, err)
			}
			if err := e.db.QueryRow("SELECT region FROM project_devices WHERE id='one'").Scan(&region); err != nil || region != "UnknownRegion" {
				t.Fatalf("rename leaked: %q %v", region, err)
			}
		})
	}
}

func TestHealthResidualMissingDefaultUAndSettingsRemainCompatible(t *testing.T) {
	e := newHealthResidualEnv(t)
	settings, err := e.projects.GetProjectSettings(e.id)
	if err != nil || settings.DefaultRackU != 42 || len(settings.Regions) != 0 || len(settings.Rooms) != 0 {
		t.Fatalf("missing config failed: %+v %v", settings, err)
	}
	if summary, err := e.health.RunHealthCheck(e.id); err != nil || summary == nil {
		t.Fatalf("missing config health failed: %+v %v", summary, err)
	}
	racks, err := e.racks.ListRacks(e.id)
	if err != nil || len(racks) != 2 {
		t.Fatalf("legacy racks failed: %+v %v", racks, err)
	}
	for _, rack := range racks {
		if rack.TotalU != 42 || rack.HasConflict {
			t.Fatalf("legacy default U changed: %+v", rack)
		}
	}
	if _, err := e.projects.UpdateProjectSettings(e.id, model.UpdateProjectSettingsRequest{}); err != nil {
		t.Fatalf("omitted settings no longer work: %v", err)
	}
	var raw string
	if err := e.db.QueryRow("SELECT value FROM project_meta WHERE key='settings_health_disabled_rules_json'").Scan(&raw); err != nil || raw != "[]" {
		t.Fatalf("nil rules were persisted as invalid JSON: %q %v", raw, err)
	}
	if _, err := e.projects.GetProjectSettings(e.id); err != nil {
		t.Fatal(err)
	}
}

func TestHealthResidualInvalidMaterializationOrRequestCannotWrite(t *testing.T) {
	e := newHealthResidualEnv(t)
	settingsSnapshot := func() string {
		t.Helper()
		var snapshot string
		if err := e.db.QueryRow(`SELECT json_group_object(key, value) FROM (SELECT key, value FROM project_meta WHERE key LIKE 'settings_%' ORDER BY key)`).Scan(&snapshot); err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	before := settingsSnapshot()
	for _, invalid := range []int{-1, 0, 3, 61} {
		if err := EnsureProjectCabinetsMaterializedTx(e.db, invalid); err == nil {
			t.Fatalf("invalid materialization U=%d accepted", invalid)
		}
		e.assertNoCabinets(t)
	}
	if _, err := e.racks.CreateCabinet(e.id, model.CreateCabinetRequest{Room: "room", Cabinet: "cab", TotalU: -1}); err == nil {
		t.Fatal("negative cabinet request defaulted")
	}
	for _, req := range []model.UpdateProjectSettingsRequest{{DefaultRackU: -1}, {StandardCableLengths: map[string][]float64{"dac": {-1}}}, {StandardCableLengths: map[string][]float64{"dac": {math.Inf(1)}}}} {
		if _, err := e.projects.UpdateProjectSettings(e.id, req); err == nil {
			t.Fatalf("invalid settings accepted: %+v", req)
		}
	}
	e.assertNoCabinets(t)
	if after := settingsSnapshot(); after != before {
		t.Fatalf("invalid settings mutated meta: before=%s after=%s", before, after)
	}
}

func TestHealthResidualDefaultUSQLFailureCannotWrite(t *testing.T) {
	e := newHealthResidualEnv(t)
	if _, err := e.db.Exec("DROP TABLE project_meta"); err != nil {
		t.Fatal(err)
	}
	if racks, err := e.racks.ListRacks(e.id); err == nil || racks != nil {
		t.Fatalf("SQL failure listed racks: %+v %v", racks, err)
	}
	if conflicts, err := ComputeDeviceUConflicts(e.db); err == nil || conflicts != nil {
		t.Fatalf("SQL failure produced verdict: %v %v", conflicts, err)
	}
	if cabinet, err := e.racks.CreateCabinet(e.id, model.CreateCabinetRequest{Room: "room", Cabinet: "cab"}); err == nil || cabinet != nil {
		t.Fatalf("SQL failure created cabinet: %+v %v", cabinet, err)
	}
	if _, err := e.racks.BatchUpdateTotalU(e.id, 24); err == nil {
		t.Fatal("SQL failure bypassed batch capacity guard")
	}
	if _, err := e.projects.UpdateProjectSettings(e.id, model.UpdateProjectSettingsRequest{DefaultRackU: 24}); err == nil {
		t.Fatal("SQL failure bypassed settings capacity guard")
	}
	if summary, err := e.health.RunHealthCheck(e.id); err == nil || summary != nil {
		t.Fatalf("SQL failure produced health verdict: %+v %v", summary, err)
	}
	e.assertNoCabinets(t)
}

func TestHealthResidualTitleInheritanceFailureIsNotEmptyTemplate(t *testing.T) {
	e := newHealthResidualEnv(t)
	// Only projects without an explicit title block inherit the global template.
	if _, err := e.db.Exec("DELETE FROM project_meta WHERE key='settings_title_block_json'"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.projects.globalDB.Exec("DROP TABLE global_meta"); err != nil {
		t.Fatal(err)
	}
	if settings, err := e.projects.GetProjectSettings(e.id); err == nil || settings != nil || !strings.Contains(err.Error(), "继承全局默认图签失败") {
		t.Fatalf("inheritance SQL failure hidden: %+v %v", settings, err)
	}
	if summary, err := e.health.RunHealthCheck(e.id); err == nil || summary != nil {
		t.Fatalf("inheritance failure produced verdict: %+v %v", summary, err)
	}
	e.assertNoCabinets(t)
}

func TestHealthResidualR09KeepsDistinctCausesAndDeduplicatesRepeatedCauses(t *testing.T) {
	link := model.ProjectLink{ID: "link", PartCategory: "optic_fiber", SrcConnector: "SFP+", DstConnector: "SFP+", SrcPortRate: "10G", DstPortRate: "25G", SrcOpticType: "40G-module", DstOpticType: "100G-module"}
	optics := map[string]model.OpticModuleDict{"40G-module": {Model: "40G-module", Rate: "40G", InteropGroup: "40"}, "100G-module": {Model: "100G-module", Rate: "100G", InteropGroup: "100"}}
	one := EvaluateHealthCheck(nil, nil, []model.ProjectLink{link}, nil, optics, nil)
	twice := EvaluateHealthCheck(nil, nil, []model.ProjectLink{link, link}, nil, optics, nil)
	find := func(summary *model.HealthCheckSummary) []string {
		var messages []string
		for _, issue := range summary.Issues {
			if issue.RuleID == "R-09" {
				messages = append(messages, issue.Message)
			}
		}
		return messages
	}
	messages := find(one)
	if len(messages) != 1 || !strings.Contains(messages[0], "互通") || !strings.Contains(messages[0], "两端当前速率不一致") || !reflect.DeepEqual(messages, find(twice)) {
		t.Fatalf("R09 cause aggregation changed: once=%v twice=%v", messages, find(twice))
	}
}
