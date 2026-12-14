package model

import (
	"fmt"
	"strings"
)

const (
	RackSlotFull  = "full"
	RackSlotLeft  = "left"
	RackSlotRight = "right"
)

// NormalizeRackSlot normalizes a horizontal rack mounting slot to full/left/right.
// Empty or unrecognized values normalize to "full" when empty, or return an error if invalid.
func ParseRackSlot(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", RackSlotFull, "全宽", "整槽", "normal":
		return RackSlotFull, nil
	case RackSlotLeft, "l", "左", "左半", "左槽", "左半宽":
		return RackSlotLeft, nil
	case RackSlotRight, "r", "右", "右半", "右槽", "右半宽":
		return RackSlotRight, nil
	default:
		return "", fmt.Errorf("无效安装槽位 %q: 仅支持 full、left 或 right", raw)
	}
}

// NormalizeRackSlot returns "full", "left", or "right", falling back to "full".
func NormalizeRackSlot(raw string) string {
	slot, err := ParseRackSlot(raw)
	if err != nil {
		return RackSlotFull
	}
	return slot
}

// RackSlotsOverlap returns true if two devices in the same cabinet occupy overlapping horizontal space.
// Half-width "left" and "right" can share the same U range without conflict.
func RackSlotsOverlap(a, b string) bool {
	na := NormalizeRackSlot(a)
	nb := NormalizeRackSlot(b)
	if na == RackSlotFull || nb == RackSlotFull {
		return true
	}
	return na == nb
}

// FormatRackSlotLabel returns a short display label for non-full rack slots.
func FormatRackSlotLabel(slot string) string {
	switch NormalizeRackSlot(slot) {
	case RackSlotLeft:
		return "左半"
	case RackSlotRight:
		return "右半"
	default:
		return ""
	}
}

// FormatURangeWithSlot formats U-range with an optional half-width slot suffix (e.g. "U20 (左半)").
func FormatURangeWithSlot(uStart *int, uHeight int, rackSlot string) string {
	base := FormatURange(uStart, uHeight)
	if base == "" {
		return ""
	}
	label := FormatRackSlotLabel(rackSlot)
	if label == "" {
		return base
	}
	return base + " (" + label + ")"
}
