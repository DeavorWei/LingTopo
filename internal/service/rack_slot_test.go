package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func TestHalfWidthRackSlotLifecycleAndValidation(t *testing.T) {
	fix := newIOTagsFixture(t)
	racks := NewRackService(fix.manager)

	var ver int
	if err := fix.db.QueryRow(`PRAGMA user_version;`).Scan(&ver); err != nil {
		t.Fatal(err)
	}
	if ver != config.ProjectSchemaVersion {
		t.Fatalf("schema version = %d, want %d", ver, config.ProjectSchemaVersion)
	}

	u20 := 20
	devLeft, err := fix.devices.CreateDevice(fix.project.ID, CreateDeviceRequest{
		Hostname:   "TSN-SW-A",
		TemplateID: "builtin_sw_24ge_4x",
		Region:     "核心区",
		Room:       "RM-101",
		Cabinet:    "CabA",
		UStart:     &u20,
		UHeight:    1,
		RackSlot:   model.RackSlotLeft,
	})
	if err != nil {
		t.Fatalf("CreateDevice left failed: %v", err)
	}
	if devLeft.RackSlot != model.RackSlotLeft || devLeft.URangeText != "U20 (左半)" {
		t.Fatalf("got rack_slot=%q u_range_text=%q", devLeft.RackSlot, devLeft.URangeText)
	}

	// Sharing U20 with right slot must succeed
	devRight, err := fix.devices.CreateDevice(fix.project.ID, CreateDeviceRequest{
		Hostname:   "TSN-SW-B",
		TemplateID: "builtin_sw_24ge_4x",
		Region:     "核心区",
		Room:       "RM-101",
		Cabinet:    "CabA",
		UStart:     &u20,
		UHeight:    1,
		RackSlot:   model.RackSlotRight,
	})
	if err != nil {
		t.Fatalf("CreateDevice right on same U failed: %v", err)
	}

	// Overlapping same half-slot must fail
	if _, err := fix.devices.CreateDevice(fix.project.ID, CreateDeviceRequest{
		Hostname:   "TSN-SW-DUP-L",
		TemplateID: "builtin_sw_24ge_4x",
		Region:     "核心区",
		Room:       "RM-101",
		Cabinet:    "CabA",
		UStart:     &u20,
		UHeight:    1,
		RackSlot:   model.RackSlotLeft,
	}); err == nil {
		t.Fatalf("expected conflict for duplicate left slot at U20")
	}

	// Full-width device on U20 must conflict against half-width devices
	if _, err := fix.devices.CreateDevice(fix.project.ID, CreateDeviceRequest{
		Hostname:   "TSN-SW-FULL",
		TemplateID: "builtin_sw_24ge_4x",
		Region:     "核心区",
		Room:       "RM-101",
		Cabinet:    "CabA",
		UStart:     &u20,
		UHeight:    1,
		RackSlot:   model.RackSlotFull,
	}); err == nil {
		t.Fatalf("expected conflict for full slot at U20")
	}

	// Invalid rack_slot value must fail
	if _, err := fix.devices.CreateDevice(fix.project.ID, CreateDeviceRequest{
		Hostname:   "TSN-SW-BAD",
		TemplateID: "builtin_sw_24ge_4x",
		Region:     "核心区",
		Room:       "RM-101",
		Cabinet:    "CabA",
		UStart:     &u20,
		RackSlot:   "center",
	}); err == nil {
		t.Fatalf("expected error for invalid rack_slot")
	}

	// Move left device to U19 right slot, then back to U20 left slot
	if _, err := fix.devices.MoveDeviceRackSlot(fix.project.ID, devLeft.ID, model.MoveDeviceRackSlotRequest{
		UStart:   19,
		RackSlot: model.RackSlotRight,
	}); err != nil {
		t.Fatalf("MoveDeviceRackSlot to U19 right failed: %v", err)
	}
	if _, err := fix.devices.MoveDeviceRackSlot(fix.project.ID, devLeft.ID, model.MoveDeviceRackSlotRequest{
		UStart:   20,
		RackSlot: model.RackSlotLeft,
	}); err != nil {
		t.Fatalf("MoveDeviceRackSlot back to U20 left failed: %v", err)
	}

	cabList, err := racks.ListRacks(fix.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cabList) != 1 {
		t.Fatalf("expected 1 cabinet, got %d", len(cabList))
	}
	if cabList[0].HasConflict {
		t.Fatalf("unexpected conflict in cabinet: %v", cabList[0].Conflicts)
	}
	if cabList[0].UsedU != 1 || cabList[0].DeviceCount != 2 {
		t.Fatalf("UsedU=%d DeviceCount=%d, want UsedU=1 DeviceCount=2", cabList[0].UsedU, cabList[0].DeviceCount)
	}

	// Verify Sheet 6 Excel elevation places TSN-SW-A and TSN-SW-B side by side in adjacent columns
	xlsxBytes, _, err := fix.lld.GenerateLLDWorkbook(fix.project.ID, LLDExportOptions{})
	if err != nil {
		t.Fatalf("GenerateLLDWorkbook failed: %v", err)
	}
	wb, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer wb.Close()
	rows, err := wb.GetRows("6.机柜立面排布图")
	if err != nil {
		t.Fatal(err)
	}
	foundSideBySide := false
	for _, r := range rows {
		joined := strings.Join(r, " | ")
		if strings.Contains(joined, "TSN-SW-A") && strings.Contains(joined, "TSN-SW-B") {
			if strings.Contains(joined, "[U位冲突]") {
				t.Fatalf("Sheet 6 unexpectedly reported conflict: %s", joined)
			}
			foundSideBySide = true
			break
		}
	}
	if !foundSideBySide {
		t.Fatalf("Sheet 6 did not place TSN-SW-A and TSN-SW-B side by side on same U row")
	}

	// Verify SVG renders both devices without conflict red stroke
	svg := BuildRackElevationSVG(fix.project, &model.TitleBlockConfig{}, cabList, "RM-101")
	if !strings.Contains(svg, "TSN-SW-A") || !strings.Contains(svg, "TSN-SW-B") {
		t.Fatalf("SVG missing half-width devices: %s", svg)
	}
	if strings.Contains(svg, `stroke="#dc2626"`) {
		t.Fatalf("SVG should not show conflict stroke for left+right pair")
	}

	// Also verify MigrateProjectDB repairs missing/empty rack_slot idempotently
	if _, err := fix.db.Exec(`UPDATE project_devices SET rack_slot = '' WHERE id = ?`, devRight.ID); err != nil {
		t.Fatal(err)
	}
	tx, err := fix.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := database.EnsureProjectDataInvariants(tx); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := fix.devices.GetDevice(fix.project.ID, devRight.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.RackSlot != model.RackSlotFull {
		t.Fatalf("invariant did not normalize empty rack_slot to full, got %q", reloaded.RackSlot)
	}
}
