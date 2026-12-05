package service

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/filter"
	"lingtopo/internal/model"
)

// BenchmarkRegexFilters uses deterministic 1,000-device/10,000-port input.
// Run: go test ./internal/service -run '^$' -bench '^BenchmarkRegexFilters$' -benchtime=1x -benchmem -count=1
// Fixture creation is excluded; export time includes building and ZIP-encoding XLSX.
func BenchmarkRegexFilters(b *testing.B) {
	const devices, portsPerDevice = 1000, 10
	cfg, err := config.InitDataDirs(filepath.Join(b.TempDir(), "regex-bench"), "127.0.0.1", 0, true, 10)
	if err != nil {
		b.Fatal(err)
	}
	global, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		b.Fatal(err)
	}
	manager := database.NewProjectDBManager(global, cfg.ProjectsDir)
	b.Cleanup(func() { manager.CloseAll(); global.Close() })
	center := NewDeviceCenterService(global)
	projects := NewProjectService(global, manager, center, cfg.ProjectsDir)
	devSvc := NewDeviceService(manager, center)
	linkSvc := NewLinkService(manager, center)
	lld := NewLLDExportService(projects, devSvc, linkSvc, NewRackService(manager), center)
	project, err := projects.CreateProject(&model.ProjectRegistry{Name: "regex-benchmark"})
	if err != nil {
		b.Fatal(err)
	}
	db, err := manager.GetProjectDB(project.ID)
	if err != nil {
		b.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	defer tx.Rollback()
	dev, err := tx.Prepare("INSERT INTO project_devices(id,hostname,category,model,room,tags_json) VALUES(?,?,?,?,?,?)")
	if err != nil {
		b.Fatal(err)
	}
	defer dev.Close()
	port, err := tx.Prepare("INSERT INTO device_interfaces(id,device_id,port_name,port_index,connector,port_rate,supported_rates_json) VALUES(?,?,?,?,?,?,?)")
	if err != nil {
		b.Fatal(err)
	}
	defer port.Close()
	for i := 0; i < devices; i++ {
		id := fmt.Sprintf("bench-d-%06d", i)
		if _, err := dev.Exec(id, fmt.Sprintf("SW-%06d", i), "switch", "bench-model", "bench-room", `["LAN"]`); err != nil {
			b.Fatal(err)
		}
		for j := 0; j < portsPerDevice; j++ {
			if _, err := port.Exec(fmt.Sprintf("%s-p-%02d", id, j), id, fmt.Sprintf("GE-%02d", j), j, "RJ45", "1G", `["1G"]`); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.Run("IDs_1000_devices", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			ids, err := devSvc.ListProjectFilterMatches(ctx, project.ID, "devices", "^SW-", filter.KeywordModeRegex)
			if err != nil || len(ids) != devices {
				b.Fatalf("ids=%d err=%v", len(ids), err)
			}
		}
		b.ReportMetric(devices, "candidates/op")
	})
	b.Run("PortsPage_10000_candidates", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			page, err := devSvc.ListProjectInterfacesContext(ctx, project.ID, model.ProjectInterfacesFilter{KeywordMode: "regex", Keyword: "^SW-", Page: 1, PageSize: 50})
			if err != nil || page.Total != devices*portsPerDevice || len(page.Items) != 50 {
				b.Fatalf("page=%+v err=%v", page, err)
			}
		}
		b.ReportMetric(devices*portsPerDevice, "candidates/op")
	})
	b.Run("PortsScanOnce_10000_candidates", func(b *testing.B) {
		matcher, err := filter.CompileKeyword(filter.KeywordModeRegex, "^SW-")
		if err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			matched := 0
			scanned, err := devSvc.iterateProjectInterfacesRegex(ctx, project.ID, model.ProjectInterfacesFilter{}, matcher, func(model.ProjectInterfaceRow) error { matched++; return nil })
			if err != nil || scanned != devices*portsPerDevice || matched != scanned {
				b.Fatalf("scan=%d matched=%d err=%v", scanned, matched, err)
			}
		}
		b.ReportMetric(devices*portsPerDevice, "candidates/op")
	})
	b.Run("PortsExport_10000_rows", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		bytes := 0
		for i := 0; i < b.N; i++ {
			data, _, err := lld.ExportTableXLSXFilteredContext(ctx, project.ID, "ports", TableExportFilter{KeywordMode: "regex", Keyword: "^SW-"})
			if err != nil || len(data) == 0 {
				b.Fatal(err)
			}
			bytes += len(data)
		}
		b.ReportMetric(devices*portsPerDevice, "candidates/op")
		b.ReportMetric(float64(bytes)/float64(b.N), "xlsx-bytes/op")
	})
}
