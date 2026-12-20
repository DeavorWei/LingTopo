package filter

import "testing"

func TestParseColumnFiltersJSONAndSort(t *testing.T) {
	parsed, err := ParseColumnFiltersJSON("ports", `{"port_rate":["10G","100G","10G"],"slot_no":["__EMPTY__"]}`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(parsed["port_rate"]) != 2 || parsed["port_rate"][0] != "10G" || parsed["port_rate"][1] != "100G" {
		t.Fatalf("unexpected port_rate values: %+v", parsed["port_rate"])
	}
	if len(parsed["slot_no"]) != 1 || parsed["slot_no"][0] != EmptyColumnFilterValue {
		t.Fatalf("unexpected slot_no values: %+v", parsed["slot_no"])
	}

	if _, err := ParseColumnFiltersJSON("ports", `{"__sql_inject":["x"]}`); err == nil {
		t.Fatalf("expected unknown column to fail validation")
	}

	col, ord, err := NormalizeTableSort("devices", "mgmt_ip", "DESC")
	if err != nil || col != "mgmt_ip" || ord != "desc" {
		t.Fatalf("unexpected sort normalization: col=%q ord=%q err=%v", col, ord, err)
	}
	if _, _, err := NormalizeTableSort("devices", "bad_col", "asc"); err == nil {
		t.Fatalf("expected bad sort column error")
	}
}

func TestNaturalIPAndRateHelpers(t *testing.T) {
	if NaturalCompare("SW-2", "SW-10") >= 0 {
		t.Fatalf("expected SW-2 < SW-10")
	}
	if NaturalCompare("GE1/0/2", "GE1/0/10") >= 0 {
		t.Fatalf("expected GE1/0/2 < GE1/0/10")
	}
	ip1, ok1 := ParseIPv4Uint32("10.0.0.2")
	ip2, ok2 := ParseIPv4Uint32("10.0.0.10")
	if !ok1 || !ok2 || ip1 >= ip2 {
		t.Fatalf("expected 10.0.0.2 < 10.0.0.10, got %d vs %d", ip1, ip2)
	}
	if _, ok := ParseIPv4Uint32("10.0.0.999"); ok {
		t.Fatalf("expected invalid ipv4")
	}
	r1, okR1 := ParsePortRateMbps("100M")
	r2, okR2 := ParsePortRateMbps("1G")
	r3, okR3 := ParsePortRateMbps("100G")
	if !okR1 || !okR2 || !okR3 || !(r1 < r2 && r2 < r3) {
		t.Fatalf("expected 100M < 1G < 100G, got %v %v %v", r1, r2, r3)
	}
}
