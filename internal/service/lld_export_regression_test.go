package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

func TestLLDProcurementShowsRetiredLinecardsSeparately(t *testing.T) {
	var devices []model.ProjectDevice
	for _, status := range []string{"new", "reused", "relocated", "retired", "unknown"} {
		devices = append(devices, model.ProjectDevice{
			Hostname: status, Vendor: "Vendor", Category: "Switch", FormFactor: "chassis", Model: "Chassis", UHeight: 4, Status: status,
			ChassisCards: []model.DeviceChassisCard{{CardModel: "LC-48", SlotNo: "1"}},
		})
	}
	f := excelize.NewFile()
	defer f.Close()
	(&LLDExportService{}).buildSheet7Procurement(f, "Sheet1", buildLLDStyles(f), devices)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	wb, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer wb.Close()
	rows, err := wb.GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	var cardData, cardTotal, cardHeader []string
	for i, row := range rows {
		if len(row) > 1 && row[1] == "LC-48" {
			cardData = row
			cardHeader = rows[i-1]
		}
		if len(row) > 0 && row[0] == "业务板卡总计" {
			cardTotal = row
		}
	}
	for _, row := range [][]string{cardData, cardTotal} {
		if len(row) < 7 || row[2] != "3" || row[3] != "1" || row[4] != "2" || row[6] != "1" {
			t.Fatalf("planned/new/old/retired card quantities are wrong: %v", row)
		}
	}
	if len(cardHeader) < 7 || cardHeader[2] != "规划总量(块)" || cardHeader[6] != "替换退网板卡" {
		t.Fatalf("card export does not label retired quantities separately: %v", cardHeader)
	}
	if !strings.Contains(cardData[5], "retired(Slot1)") || strings.Contains(cardData[5], "unknown") {
		t.Fatalf("linecard placements misrepresent lifecycle statuses: %v", cardData)
	}
	planned, _ := wb.GetCellValue("Sheet1", "G3")
	retired, _ := wb.GetCellValue("Sheet1", "K3")
	if planned != "3" || retired != "1" {
		t.Fatalf("equipment export must exclude retired devices from planned totals: planned=%s retired=%s", planned, retired)
	}
}
