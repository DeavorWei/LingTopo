package service_test

import (
	"bytes"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
	"lingtopo/internal/service"
)

func TestParseUText(t *testing.T) {
	cases := []struct {
		raw        string
		wantNil    bool
		wantStart  int
		wantHeight int
		wantErr    bool
	}{
		{raw: "", wantNil: true},
		{raw: " - ", wantNil: true},
		{raw: "待定", wantNil: true},
		{raw: "1", wantStart: 1, wantHeight: 0},
		{raw: "1U", wantStart: 1, wantHeight: 0},
		{raw: "1u", wantStart: 1, wantHeight: 0},
		{raw: " 40 U ", wantStart: 40, wantHeight: 0},
		{raw: " 40 u ", wantStart: 40, wantHeight: 0},
		{raw: "U1", wantStart: 1, wantHeight: 0},
		{raw: "u40", wantStart: 40, wantHeight: 0},
		{raw: "1U-2U", wantStart: 1, wantHeight: 2},
		{raw: "1u-3u", wantStart: 1, wantHeight: 3},
		{raw: "U40-U41", wantStart: 40, wantHeight: 2},
		{raw: "40~43", wantStart: 40, wantHeight: 4},
		{raw: "41u至40u", wantStart: 40, wantHeight: 2},
		{raw: "0", wantErr: true},
		{raw: "0U", wantErr: true},
		{raw: "0u", wantErr: true},
		{raw: "-1", wantErr: true},
		{raw: "U1U", wantErr: true},
		{raw: "1U-0U", wantErr: true},
		{raw: "abc", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			gotStart, gotH, err := service.ParseUText(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseUText(%q) expected error, got nil (start=%v, h=%d)", tc.raw, gotStart, gotH)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseUText(%q) unexpected error: %v", tc.raw, err)
			}
			if tc.wantNil {
				if gotStart != nil {
					t.Fatalf("ParseUText(%q) expected nil uStart, got %d", tc.raw, *gotStart)
				}
				return
			}
			if gotStart == nil || *gotStart != tc.wantStart {
				t.Fatalf("ParseUText(%q) uStart = %v, want %d", tc.raw, gotStart, tc.wantStart)
			}
			if gotH != tc.wantHeight {
				t.Fatalf("ParseUText(%q) inferredHeight = %d, want %d", tc.raw, gotH, tc.wantHeight)
			}
		})
	}
}

func TestParseUHeightText(t *testing.T) {
	cases := []struct {
		raw     string
		want    int
		wantErr bool
	}{
		{raw: "", want: 0},
		{raw: "-", want: 0},
		{raw: "待定", want: 0},
		{raw: "1", want: 1},
		{raw: "1U", want: 1},
		{raw: "1u", want: 1},
		{raw: " 2 U ", want: 2},
		{raw: " 14 u ", want: 14},
		{raw: "0", wantErr: true},
		{raw: "0U", wantErr: true},
		{raw: "0u", wantErr: true},
		{raw: "-2", wantErr: true},
		{raw: "U1", wantErr: true},
		{raw: "1UU", wantErr: true},
		{raw: "abc", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := service.ParseUHeightText(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseUHeightText(%q) expected error, got %d", tc.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseUHeightText(%q) unexpected error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Fatalf("ParseUHeightText(%q) = %d, want %d", tc.raw, got, tc.want)
			}
		})
	}
}

func TestImportDevicesExcel_UPositionAndHeightFormats(t *testing.T) {
	tmpDir := t.TempDir()
	cfg, err := config.InitDataDirs(filepath.Join(tmpDir, "data"), "127.0.0.1", 0, true, 10)
	if err != nil {
		t.Fatalf("InitDataDirs: %v", err)
	}
	rotLog, err := logger.InitGlobal(cfg.LogsDir, 1024*1024, false)
	if err != nil {
		t.Fatalf("InitGlobal: %v", err)
	}
	defer func() { _ = rotLog.Close() }()

	globalDB, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		t.Fatalf("OpenGlobalDB: %v", err)
	}
	defer func() { _ = globalDB.Close() }()

	projMgr := database.NewProjectDBManager(globalDB, cfg.ProjectsDir)
	defer projMgr.CloseAll()

	devCenter := service.NewDeviceCenterService(globalDB)
	projSvc := service.NewProjectService(globalDB, projMgr, devCenter, cfg.ProjectsDir)
	devSvc := service.NewDeviceService(projMgr, devCenter)
	excelImpSvc := service.NewExcelImportService(projMgr, devCenter)

	templates, err := devCenter.ListTemplates("", "", "")
	if err != nil || len(templates) == 0 {
		t.Fatalf("ListTemplates failed or empty: %v", err)
	}
	modelName := templates[0].Model

	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "u-format-test"})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	buildXlsx := func(rows [][]any) []byte {
		f := excelize.NewFile()
		defer func() { _ = f.Close() }()
		sheet := "设备清单"
		f.SetSheetName("Sheet1", sheet)

		headers := []string{"序号", "区域", "机房", "机柜", "起始U位", "占用U高", "设备名称", "设备角色", "设备型号", "管理IP", "备注"}
		for i, h := range headers {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = f.SetCellValue(sheet, col+"1", h)
		}
		for rIdx, row := range rows {
			for cIdx, val := range row {
				col, _ := excelize.ColumnNumberToName(cIdx + 1)
				_ = f.SetCellValue(sheet, fmt.Sprintf("%s%d", col, rIdx+2), val)
			}
		}
		var buf bytes.Buffer
		if err := f.Write(&buf); err != nil {
			t.Fatalf("write xlsx: %v", err)
		}
		return buf.Bytes()
	}

	xlsx1 := buildXlsx([][]any{
		{1, "区1", "机房A", "A01", "1", "1", "DEV-NUM", "接入交换机", modelName, "10.0.0.1", ""},
		{2, "区1", "机房A", "A01", "5U", "2U", "DEV-UPPER", "接入交换机", modelName, "10.0.0.2", ""},
		{3, "区1", "机房A", "A01", "10u", "3u", "DEV-LOWER", "接入交换机", modelName, "10.0.0.3", ""},
		{4, "区1", "机房A", "A01", "20U", "invalid", "DEV-BAD-H", "接入交换机", modelName, "10.0.0.4", ""},
	})

	report, err := excelImpSvc.ImportDevicesExcel(proj.ID, xlsx1)
	if err != nil {
		t.Fatalf("ImportDevicesExcel: %v", err)
	}
	if report.CreatedCount != 3 {
		t.Fatalf("CreatedCount = %d, want 3 (rowErrors=%v)", report.CreatedCount, report.RowErrors)
	}
	if len(report.RowErrors) != 1 {
		t.Fatalf("RowErrors = %v, want 1 error for invalid height", report.RowErrors)
	}

	// Verify Upsert also parses 1u / 4U formats on existing devices without overlapping U5-U6 / U10-U12.
	xlsx2 := buildXlsx([][]any{
		{1, "区1", "机房A", "A01", "15u", "4U", "DEV-NUM", "接入交换机", modelName, "10.0.0.1", ""},
	})
	report2, err := excelImpSvc.ImportDevicesExcel(proj.ID, xlsx2)
	if err != nil {
		t.Fatalf("ImportDevicesExcel upsert: %v", err)
	}
	if report2.UpdatedCount != 1 || len(report2.RowErrors) != 0 {
		t.Fatalf("upsert report = %+v, want UpdatedCount=1 and 0 errors", report2)
	}

	devs, err := devSvc.ListDevices(proj.ID)
	if err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
	got := make(map[string][2]int)
	for _, d := range devs {
		if d.UStart == nil {
			t.Fatalf("device %s has nil UStart", d.Hostname)
		}
		got[d.Hostname] = [2]int{*d.UStart, d.UHeight}
	}

	want := map[string][2]int{
		"DEV-NUM":   {15, 4},
		"DEV-UPPER": {5, 2},
		"DEV-LOWER": {10, 3},
	}
	for name, exp := range want {
		if got[name] != exp {
			t.Fatalf("device %s (u_start, u_height) = %v, want %v", name, got[name], exp)
		}
	}
}
