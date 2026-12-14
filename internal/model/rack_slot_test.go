package model

import "testing"

func TestParseAndNormalizeRackSlot(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", RackSlotFull, false},
		{"full", RackSlotFull, false},
		{"FULL", RackSlotFull, false},
		{"全宽", RackSlotFull, false},
		{"left", RackSlotLeft, false},
		{"LEFT", RackSlotLeft, false},
		{"左半", RackSlotLeft, false},
		{"right", RackSlotRight, false},
		{"右半", RackSlotRight, false},
		{"middle", "", true},
	}
	for _, tc := range cases {
		got, err := ParseRackSlot(tc.in)
		if (err != nil) != tc.wantErr {
			t.Fatalf("ParseRackSlot(%q) err = %v, wantErr = %v", tc.in, err, tc.wantErr)
		}
		if err == nil && got != tc.want {
			t.Fatalf("ParseRackSlot(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := NormalizeRackSlot("bad"); got != RackSlotFull {
		t.Fatalf("NormalizeRackSlot(\"bad\") = %q, want %q", got, RackSlotFull)
	}
}

func TestRackSlotsOverlap(t *testing.T) {
	if RackSlotsOverlap(RackSlotLeft, RackSlotRight) {
		t.Fatalf("left and right should not overlap")
	}
	if RackSlotsOverlap(RackSlotRight, RackSlotLeft) {
		t.Fatalf("right and left should not overlap")
	}
	for _, pair := range [][2]string{
		{RackSlotFull, RackSlotFull},
		{RackSlotFull, RackSlotLeft},
		{RackSlotFull, RackSlotRight},
		{RackSlotLeft, RackSlotLeft},
		{RackSlotRight, RackSlotRight},
	} {
		if !RackSlotsOverlap(pair[0], pair[1]) {
			t.Fatalf("expected overlap for (%q, %q)", pair[0], pair[1])
		}
	}
}

func TestFormatURangeWithSlot(t *testing.T) {
	u := 20
	if got := FormatURangeWithSlot(&u, 1, RackSlotFull); got != "U20" {
		t.Fatalf("got %q, want U20", got)
	}
	if got := FormatURangeWithSlot(&u, 1, RackSlotLeft); got != "U20 (左半)" {
		t.Fatalf("got %q, want U20 (左半)", got)
	}
	if got := FormatURangeWithSlot(&u, 2, RackSlotRight); got != "U20-U21 (右半)" {
		t.Fatalf("got %q, want U20-U21 (右半)", got)
	}
	if got := FormatURangeWithSlot(nil, 1, RackSlotLeft); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
