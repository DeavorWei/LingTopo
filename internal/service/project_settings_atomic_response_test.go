package service

import (
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func TestHealthResidualSettingsResponseFailureRollsBackAllWrites(t *testing.T) {
	for _, failure := range []string{"retained_project_title", "inherited_global_title", "global_sql"} {
		t.Run(failure, func(t *testing.T) {
			e := newHealthResidualEnv(t)
			if _, err := e.racks.ListRacks(e.id); err != nil {
				t.Fatal(err)
			}
			switch failure {
			case "retained_project_title":
				e.set(t, "settings_title_block_json", " ")
			default:
				if _, err := e.db.Exec("DELETE FROM project_meta WHERE key='settings_title_block_json'"); err != nil {
					t.Fatal(err)
				}
				if failure == "global_sql" {
					if _, err := e.projects.globalDB.Exec("DROP TABLE global_meta"); err != nil {
						t.Fatal(err)
					}
				} else {
					if _, err := e.projects.globalDB.Exec("INSERT INTO global_meta(key,value) VALUES('default_title_block_json',' ') ON CONFLICT(key) DO UPDATE SET value=excluded.value"); err != nil {
						t.Fatal(err)
					}
				}
			}
			snapshot := func() string {
				t.Helper()
				var parts []string
				for _, query := range []string{
					"SELECT json_group_array(json_object('key',key,'value',value)) FROM (SELECT key,value FROM project_meta ORDER BY key)",
					"SELECT json_group_array(json_object('id',id,'region',region,'room',room,'cabinet',cabinet,'updated',updated_at)) FROM (SELECT * FROM project_devices ORDER BY id)",
					"SELECT json_group_array(json_object('id',id,'region',region,'room',room,'cabinet',cabinet,'total_u',total_u)) FROM (SELECT * FROM project_cabinets ORDER BY id)",
				} {
					var value string
					if err := e.db.QueryRow(query).Scan(&value); err != nil {
						t.Fatal(err)
					}
					parts = append(parts, value)
				}
				return strings.Join(parts, "\n")
			}
			before := snapshot()
			req := model.UpdateProjectSettingsRequest{
				Regions: []string{"Renamed"}, DefaultRackU: 24, ApplyRackUToAll: true,
				RegionRenames: map[string]string{"UnknownRegion": "Renamed"},
			}
			settings, err := e.projects.UpdateProjectSettings(e.id, req)
			if err == nil || settings != nil {
				t.Fatalf("invalid retained/inherited response accepted: %+v %v", settings, err)
			}
			if after := snapshot(); after != before {
				t.Fatalf(`response validation failed after partial commit:
before=%s
after=%s`, before, after)
			}

			// Explicit replacement can repair the retained setting without reading a broken global fallback.
			req.TitleBlock = &model.TitleBlockConfig{Company: "Fixed"}
			settings, err = e.projects.UpdateProjectSettings(e.id, req)
			if err != nil || settings == nil || settings.TitleBlock.Company != "Fixed" || settings.DefaultRackU != 24 {
				t.Fatalf("valid replacement failed: %+v %v", settings, err)
			}
			var renamed, resized int
			if err := e.db.QueryRow("SELECT COUNT(*) FROM project_devices WHERE region='Renamed'").Scan(&renamed); err != nil {
				t.Fatal(err)
			}
			if err := e.db.QueryRow("SELECT COUNT(*) FROM project_cabinets WHERE total_u=24 AND region='Renamed'").Scan(&resized); err != nil {
				t.Fatal(err)
			}
			if renamed != 2 || resized != 2 {
				t.Fatalf("successful response did not commit exact writes: devices=%d cabinets=%d", renamed, resized)
			}
		})
	}
}
