package service

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func setupCatalogScopeTestEnv(t *testing.T) (
	*DeviceCenterService,
	*ProjectService,
	*DeviceService,
	*LinkService,
	*ExcelImportService,
	*model.ProjectRegistry,
) {
	t.Helper()
	cfg, err := config.InitDataDirs(filepath.Join(t.TempDir(), "lingTopoData"), "127.0.0.1", 0, true, 10)
	if err != nil {
		t.Fatal(err)
	}
	gdb, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gdb.Close() })
	projMgr := database.NewProjectDBManager(gdb, cfg.ProjectsDir)
	t.Cleanup(func() { projMgr.CloseAll() })

	dc := NewDeviceCenterService(gdb)
	projSvc := NewProjectService(gdb, projMgr, dc, cfg.ProjectsDir)
	devSvc := NewDeviceService(projMgr, dc)
	linkSvc := NewLinkService(projMgr, dc)
	excelSvc := NewExcelImportService(projMgr, dc)
	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: "CatalogScope_Test"})
	if err != nil {
		t.Fatal(err)
	}
	return dc, projSvc, devSvc, linkSvc, excelSvc, proj
}

func makeExcelBytesForRows(t *testing.T, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := "设备清单"
	f.SetSheetName("Sheet1", sheet)
	headers := []any{"序号", "区域", "机房", "机柜", "起始U位", "占用U高", "设备名称", "设备角色", "设备型号", "设备状态", "序列号", "网络层级", "管理IP", "标签", "备注"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"1", h)
	}
	for rIdx, row := range rows {
		for cIdx, v := range row {
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			_ = f.SetCellValue(sheet, col+string(rune('2'+rIdx)), v)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestProjectCatalogScope_DefaultsAndPartialUpdates(t *testing.T) {
	dc, projSvc, _, _, _, proj := setupCatalogScopeTestEnv(t)

	builtinTplIDs, err := dc.ListBuiltinTemplateIDs()
	if err != nil {
		t.Fatal(err)
	}
	if len(builtinTplIDs) != 330 {
		t.Fatalf("expected 330 builtin templates, got %d", len(builtinTplIDs))
	}
	builtinOptics, err := dc.ListBuiltinOpticModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(builtinOptics) == 0 {
		t.Fatal("expected builtin optic modules to be seeded")
	}

	settings, err := projSvc.GetProjectSettings(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if settings.TemplateScopeRestricted || settings.OpticScopeRestricted {
		t.Fatalf("default project should not be restricted: tpl=%v optic=%v", settings.TemplateScopeRestricted, settings.OpticScopeRestricted)
	}
	if len(settings.AllowedTemplateIDs) != len(builtinTplIDs) {
		t.Fatalf("default project should include all builtin templates: got %d want %d", len(settings.AllowedTemplateIDs), len(builtinTplIDs))
	}
	if len(settings.AllowedOpticModels) != len(builtinOptics) {
		t.Fatalf("default project should include all builtin optics: got %d want %d", len(settings.AllowedOpticModels), len(builtinOptics))
	}

	// Retired accessories must not appear in defaults
	for _, retired := range []string{"builtin_acc_odf_24", "builtin_acc_pdu_1u", "builtin_acc_cable_mgr_1u", "builtin_acc_blank_1u"} {
		for _, id := range settings.AllowedTemplateIDs {
			if id == retired {
				t.Fatalf("retired builtin %s must not be in default allowed templates", retired)
			}
		}
	}

	// Updating unrelated settings must NOT restrict or clear catalog scopes
	updated, err := projSvc.UpdateProjectSettings(proj.ID, model.UpdateProjectSettingsRequest{
		Regions: []string{"核心区"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.TemplateScopeRestricted || updated.OpticScopeRestricted {
		t.Fatalf("partial region update must not enable catalog restrictions")
	}

	// JSON null for allowed_template_ids must be rejected
	var badReq model.UpdateProjectSettingsRequest
	if err := json.Unmarshal([]byte(`{"allowed_template_ids": null}`), &badReq); err == nil {
		t.Fatal("expected JSON null for allowed_template_ids to be rejected")
	}
	if err := json.Unmarshal([]byte(`{"allowed_optic_models": null}`), &badReq); err == nil {
		t.Fatal("expected JSON null for allowed_optic_models to be rejected")
	}
}

func TestProjectCatalogScope_DeviceEnforcement(t *testing.T) {
	_, projSvc, devSvc, _, excelSvc, proj := setupCatalogScopeTestEnv(t)

	// Create a device BEFORE restricting so we can verify legacy UpdateDevice remains allowed.
	legacy, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "Legacy-SW-01", TemplateID: "builtin_sw_48ge_4x",
	})
	if err != nil {
		t.Fatal(err)
	}

	allowed := []string{"builtin_sw_24ge_4x"}
	updated, err := projSvc.UpdateProjectSettings(proj.ID, model.UpdateProjectSettingsRequest{
		AllowedTemplateIDs: &allowed,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.TemplateScopeRestricted || len(updated.AllowedTemplateIDs) != 1 || updated.AllowedTemplateIDs[0] != "builtin_sw_24ge_4x" {
		t.Fatalf("unexpected restricted template settings: %+v", updated)
	}

	// Allowed template succeeds
	okDev, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "Allowed-SW-01", TemplateID: "builtin_sw_24ge_4x",
	})
	if err != nil {
		t.Fatalf("expected allowed template creation to succeed, got %v", err)
	}

	// Disallowed template rejected in CreateDevice
	if _, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{
		Hostname: "Blocked-SW-01", TemplateID: "builtin_sw_48ge_4x",
	}); err == nil || !strings.Contains(err.Error(), "未在当前项目允许") {
		t.Fatalf("expected CreateDevice rejection for disallowed template, got %v", err)
	}

	// BatchCreateDevices rejects disallowed template
	if _, err := devSvc.BatchCreateDevices(proj.ID, model.BatchCreateDevicesRequest{
		TemplateID: "builtin_sw_48ge_4x",
		Items:      []model.BatchCreateDeviceItem{{Hostname: "Batch-Blocked-01"}},
	}); err == nil || !strings.Contains(err.Error(), "未在当前项目允许") {
		t.Fatalf("expected BatchCreateDevices rejection, got %v", err)
	}

	// ChangeDeviceTemplate rejects disallowed target template
	if _, err := devSvc.ChangeDeviceTemplate(proj.ID, okDev.ID, model.ChangeDeviceTemplateRequest{
		NewTemplateID: "builtin_sw_48ge_4x",
	}); err == nil || !strings.Contains(err.Error(), "未在当前项目允许") {
		t.Fatalf("expected ChangeDeviceTemplate rejection, got %v", err)
	}

	// CloneDevice & BatchCloneDevices reject cloning legacy disallowed device
	if _, err := devSvc.CloneDevice(proj.ID, legacy.ID, 40, 40); err == nil || !strings.Contains(err.Error(), "未在当前项目允许") {
		t.Fatalf("expected CloneDevice rejection for disallowed source template, got %v", err)
	}
	if _, err := devSvc.BatchCloneDevices(proj.ID, model.BatchCloneDevicesRequest{DeviceIDs: []string{legacy.ID}, CountPerDevice: 1}); err == nil || !strings.Contains(err.Error(), "未在当前项目允许") {
		t.Fatalf("expected BatchCloneDevices rejection for disallowed source template, got %v", err)
	}

	// Legacy device attribute edit remains allowed
	if _, err := devSvc.UpdateDevice(proj.ID, legacy.ID, UpdateDeviceRequest{Remark: "保留编辑能力"}); err != nil {
		t.Fatalf("expected UpdateDevice on legacy device to succeed, got %v", err)
	}

	// Excel import rejects disallowed new model & accepts allowed model
	xlsBytes := makeExcelBytesForRows(t, [][]any{
		{1, "区", "房", "A01", 1, 1, "Imp-Blocked", "接入交换机", legacy.Model, "新增", "", "接入", "", "", ""},
		{2, "区", "房", "A01", 5, 1, "Imp-Allowed", "接入交换机", okDev.Model, "新增", "", "接入", "", "", ""},
	})
	rep, err := excelSvc.ImportDevicesExcel(proj.ID, xlsBytes)
	if err != nil {
		t.Fatal(err)
	}
	if rep.CreatedCount != 1 || len(rep.RowErrors) != 1 || !strings.Contains(rep.RowErrors[0], "未在当前项目允许") {
		t.Fatalf("unexpected excel import report: %+v", rep)
	}

	// Project-scoped Excel template reference sheet contains only allowed model
	tplXLSX, err := excelSvc.GenerateDeviceImportTemplateForProject(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(tplXLSX))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	refRows, err := f.GetRows("可用设备型号参考")
	if err != nil {
		t.Fatal(err)
	}
	if len(refRows) != 2 || refRows[1][0] != okDev.Model {
		t.Fatalf("expected only allowed model %q in template ref sheet, got %+v", okDev.Model, refRows)
	}

	// ResetTemplateScope restores default unrestricted builtin list
	reset, err := projSvc.UpdateProjectSettings(proj.ID, model.UpdateProjectSettingsRequest{
		ResetTemplateScope: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reset.TemplateScopeRestricted || len(reset.AllowedTemplateIDs) != 330 {
		t.Fatalf("expected reset template scope to restore 330 builtins, got restricted=%v len=%d", reset.TemplateScopeRestricted, len(reset.AllowedTemplateIDs))
	}
}

func TestProjectCatalogScope_OpticAndFiberRestrictedWhileCablesFree(t *testing.T) {
	_, projSvc, devSvc, linkSvc, _, proj := setupCatalogScopeTestEnv(t)

	sw1, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "SW-A", TemplateID: "builtin_sw_24ge_4x"})
	if err != nil {
		t.Fatal(err)
	}
	sw2, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "SW-B", TemplateID: "builtin_sw_24ge_4x"})
	if err != nil {
		t.Fatal(err)
	}
	if1, _ := devSvc.ListDeviceInterfaces(proj.ID, sw1.ID)
	if2, _ := devSvc.ListDeviceInterfaces(proj.ID, sw2.ID)
	var rj1, rj2, x1, x2 []model.DeviceInterface
	for _, p := range if1 {
		if p.Connector == "RJ45" && p.PortRole == "service" {
			rj1 = append(rj1, p)
		} else if p.Connector == "SFP+" {
			x1 = append(x1, p)
		}
	}
	for _, p := range if2 {
		if p.Connector == "RJ45" && p.PortRole == "service" {
			rj2 = append(rj2, p)
		} else if p.Connector == "SFP+" {
			x2 = append(x2, p)
		}
	}

	// Create a historical optical link with LR before restricting optics
	legacyLinkRes, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: sw1.ID, SrcInterfaceID: x1[0].ID,
		DstDeviceID: sw2.ID, DstInterfaceID: x2[0].ID,
		PartCategory: "optic_fiber",
		SrcOpticType: "10G-SFP+-LR (单模10km)",
		DstOpticType: "10G-SFP+-LR (单模10km)",
		FiberType:    "LC-LC OS2单模双芯光纤",
	}})
	if err != nil {
		t.Fatal(err)
	}
	legacyLink := legacyLinkRes[0]

	// Restrict project optics to ONLY 10G-SFP+-SR (multi-mode)
	allowedOptics := []string{"10G-SFP+-SR (多模)"}
	updated, err := projSvc.UpdateProjectSettings(proj.ID, model.UpdateProjectSettingsRequest{
		AllowedOpticModels: &allowedOptics,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.OpticScopeRestricted || len(updated.AllowedOpticModels) != 1 {
		t.Fatalf("unexpected optic settings: %+v", updated)
	}

	// Non-media update on legacy optical link remains allowed
	lenVal := 12.0
	if _, err := linkSvc.UpdateLink(proj.ID, legacyLink.ID, CreateLinkInput{
		SrcInterfaceID: x1[0].ID, DstInterfaceID: x2[0].ID,
		PartCategory: legacyLink.PartCategory, SrcOpticType: legacyLink.SrcOpticType,
		DstOpticType: legacyLink.DstOpticType, FiberType: legacyLink.FiberType,
		CableLength: &lenVal, Remark: "补充长度",
	}); err != nil {
		t.Fatalf("expected non-media UpdateLink on legacy link to succeed, got %v", err)
	}

	// Disallowed optic blocked even with ForceOverride=true
	if _, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: sw1.ID, SrcInterfaceID: x1[1].ID,
		DstDeviceID: sw2.ID, DstInterfaceID: x2[1].ID,
		PartCategory:  "optic_fiber",
		SrcOpticType:  "10G-SFP+-LR (单模10km)",
		DstOpticType:  "10G-SFP+-LR (单模10km)",
		FiberType:     "LC-LC OS2单模双芯光纤",
		ForceOverride: true,
	}}); err == nil || !strings.Contains(err.Error(), "受项目选型限制") {
		t.Fatalf("expected disallowed optic to be blocked even with ForceOverride, got %v", err)
	}

	// Incompatible / non-matching fiber blocked even with ForceOverride=true
	if _, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: sw1.ID, SrcInterfaceID: x1[1].ID,
		DstDeviceID: sw2.ID, DstInterfaceID: x2[1].ID,
		PartCategory:  "optic_fiber",
		SrcOpticType:  "10G-SFP+-SR (多模)",
		DstOpticType:  "10G-SFP+-SR (多模)",
		FiberType:     "LC-LC OS2单模双芯光纤",
		ForceOverride: true,
	}}); err == nil || !strings.Contains(err.Error(), "受项目选型限制") {
		t.Fatalf("expected mismatched fiber to be blocked even with ForceOverride, got %v", err)
	}

	// Allowed optic + matching MM fiber succeeds
	if _, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: sw1.ID, SrcInterfaceID: x1[1].ID,
		DstDeviceID: sw2.ID, DstInterfaceID: x2[1].ID,
		PartCategory: "optic_fiber",
		SrcOpticType: "10G-SFP+-SR (多模)",
		DstOpticType: "10G-SFP+-SR (多模)",
		FiberType:    "LC-LC OM3多模双芯光纤",
	}}); err != nil {
		t.Fatalf("expected allowed optic+fiber link to succeed, got %v", err)
	}

	// Batch media update with disallowed optic blocked even with ForceOverride=true
	if _, _, err := linkSvc.ApplyBatchLinkUpdate(proj.ID, model.BatchLinkUpdateRequest{
		BatchLengthFilter:  model.BatchLengthFilter{Dimension: "link_ids", LinkIDs: []string{legacyLink.ID}},
		UpdateMedia:        true,
		TargetPartCategory: "optic_fiber",
		TargetSrcOptic:     "10G-SFP+-LR (单模10km)",
		TargetDstOptic:     "10G-SFP+-LR (单模10km)",
		TargetFiberType:    "LC-LC OS2单模双芯光纤",
		ForceOverride:      true,
	}); err == nil || !strings.Contains(err.Error(), "受项目选型限制") {
		t.Fatalf("expected batch media update with disallowed optic to be blocked, got %v", err)
	}

	// Cables remain completely UNRESTRICTED!
	// 1) RJ45 copper cable
	if _, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: sw1.ID, SrcInterfaceID: rj1[0].ID,
		DstDeviceID: sw2.ID, DstInterfaceID: rj2[0].ID,
		PartCategory: "rj45_cable",
		FiberType:    "Cat6非屏蔽网线",
	}}); err != nil {
		t.Fatalf("expected rj45_cable to remain unrestricted, got %v", err)
	}
	// 2) DAC cable
	if _, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: sw1.ID, SrcInterfaceID: x1[2].ID,
		DstDeviceID: sw2.ID, DstInterfaceID: x2[2].ID,
		PartCategory: "dac",
		FiberType:    "SFP+高速电缆(DAC)",
	}}); err != nil {
		t.Fatalf("expected dac cable to remain unrestricted, got %v", err)
	}
	// 3) Stack cable
	if _, err := linkSvc.CreateLinks(proj.ID, []CreateLinkInput{{
		SrcDeviceID: sw1.ID, SrcInterfaceID: x1[3].ID,
		DstDeviceID: sw2.ID, DstInterfaceID: x2[3].ID,
		PartCategory: "stack_cable",
		FiberType:    "SFP+专用堆叠电缆",
	}}); err != nil {
		t.Fatalf("expected stack_cable to remain unrestricted, got %v", err)
	}

	// ResetOpticScope restores unrestricted default
	reset, err := projSvc.UpdateProjectSettings(proj.ID, model.UpdateProjectSettingsRequest{
		ResetOpticScope: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reset.OpticScopeRestricted {
		t.Fatal("expected ResetOpticScope to clear optic restriction")
	}
}
