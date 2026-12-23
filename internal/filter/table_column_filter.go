package filter

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	EmptyColumnFilterValue = "__EMPTY__"
	MaxColumnFilterColumns = 32
	MaxColumnFilterValues  = 2000
)

var allowedScopeColumns = map[string]map[string]bool{
	"devices": {
		"hostname":  true,
		"category":  true,
		"vendor":    true,
		"model":     true,
		"tags":      true,
		"tier":      true,
		"status":    true,
		"location":  true,
		"u_height":  true,
		"mgmt_ip":   true,
		"ports":     true,
		"on_canvas": true,
	},
	"links": {
		"src_loc":          true,
		"src_hostname":     true,
		"src_port_name":    true,
		"src_optic_type":   true,
		"dst_loc":          true,
		"dst_hostname":     true,
		"dst_port_name":    true,
		"dst_optic_type":   true,
		"link_group":       true,
		"link_usage":       true,
		"fiber_type":       true,
		"link_tags":        true,
		"cable_length":     true,
		"is_cross_cabinet": true,
		"is_cross_room":    true,
	},
	"ports": {
		"hostname":     true,
		"loc":          true,
		"slot_no":      true,
		"port_name":    true,
		"port_rate":    true,
		"connector":    true,
		"port_role":    true,
		"status":       true,
		"peer_summary": true,
		"link_usage":   true,
	},
	"oob": {
		"hostname":     true,
		"loc":          true,
		"tier":         true,
		"mgmt_ip":      true,
		"covered":      true,
		"peersSummary": true,
	},
}

// IsAllowedTableColumn reports whether column is a whitelisted filter/sort column for scope.
func IsAllowedTableColumn(scope, column string) bool {
	cols, ok := allowedScopeColumns[strings.ToLower(strings.TrimSpace(scope))]
	if !ok {
		return false
	}
	return cols[strings.TrimSpace(column)]
}

// NormalizeSortOrder validates and normalizes sort direction ("", "asc", or "desc").
func NormalizeSortOrder(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "asc", "desc":
		return v, nil
	default:
		return "", fmt.Errorf("无效排序方向 %q，仅支持 asc 或 desc", raw)
	}
}

// NormalizeTableSort validates sort_by and sort_order against the scope column whitelist.
func NormalizeTableSort(scope, sortBy, sortOrder string) (string, string, error) {
	col := strings.TrimSpace(sortBy)
	ord, err := NormalizeSortOrder(sortOrder)
	if err != nil {
		return "", "", err
	}
	if col == "" {
		return "", "", nil
	}
	if !IsAllowedTableColumn(scope, col) {
		return "", "", fmt.Errorf("不支持按列 %q 排序", col)
	}
	if ord == "" {
		ord = "asc"
	}
	return col, ord, nil
}

// ValidateColumnFilters validates and normalizes a column filter map for scope.
func ValidateColumnFilters(scope string, raw map[string][]string) (map[string][]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > MaxColumnFilterColumns {
		return nil, fmt.Errorf("列筛选数量超过上限 (%d)", MaxColumnFilterColumns)
	}
	normalized := make(map[string][]string, len(raw))
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}
	// Resolve whitespace aliases in lexical order, rather than map iteration order.
	sort.Strings(keys)
	for _, rawCol := range keys {
		values := raw[rawCol]
		col := strings.TrimSpace(rawCol)
		if col == "" {
			continue
		}
		if !IsAllowedTableColumn(scope, col) {
			return nil, fmt.Errorf("不支持按列 %q 筛选", col)
		}
		if len(values) == 0 {
			continue
		}
		if len(values) > MaxColumnFilterValues {
			return nil, fmt.Errorf("列 %q 筛选值数量超过上限 (%d)", col, MaxColumnFilterValues)
		}
		seen := make(map[string]bool, len(values))
		dedup := make([]string, 0, len(values))
		for _, v := range values {
			val := strings.TrimSpace(v)
			if val == "" {
				val = EmptyColumnFilterValue
			}
			if seen[val] {
				continue
			}
			seen[val] = true
			dedup = append(dedup, val)
		}
		if len(dedup) > 0 {
			normalized[col] = dedup
		}
	}
	if len(normalized) == 0 {
		return nil, nil
	}
	return normalized, nil
}

// ParseColumnFiltersJSON parses a JSON object of column -> string[] filters.
func ParseColumnFiltersJSON(scope, raw string) (map[string][]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var decoded map[string][]string
	if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil {
		return nil, fmt.Errorf("列筛选参数 col_filters 格式无效: %w", err)
	}
	return ValidateColumnFilters(scope, decoded)
}

// MatchColumnValues checks whether any normalized row value matches the allowed set.
// If rowValues is empty or all whitespace, it is treated as EmptyColumnFilterValue.
func MatchColumnValues(rowValues []string, allowed map[string]bool) bool {
	if len(allowed) == 0 {
		return true
	}
	hasValue := false
	for _, raw := range rowValues {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		hasValue = true
		if allowed[v] {
			return true
		}
	}
	if !hasValue {
		return allowed[EmptyColumnFilterValue]
	}
	return false
}

// NaturalCompare compares two strings case-insensitively with natural numeric chunk comparison.
func NaturalCompare(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	ia, ib := 0, 0
	for ia < len(ra) && ib < len(rb) {
		da := unicode.IsDigit(ra[ia])
		db := unicode.IsDigit(rb[ib])
		if da && db {
			ea := ia
			for ea < len(ra) && unicode.IsDigit(ra[ea]) {
				ea++
			}
			eb := ib
			for eb < len(rb) && unicode.IsDigit(rb[eb]) {
				eb++
			}
			sa := strings.TrimLeft(string(ra[ia:ea]), "0")
			sb := strings.TrimLeft(string(rb[ib:eb]), "0")
			if len(sa) != len(sb) {
				if len(sa) < len(sb) {
					return -1
				}
				return 1
			}
			if sa != sb {
				if sa < sb {
					return -1
				}
				return 1
			}
			// Same numeric value: prefer fewer leading zeros
			if (ea - ia) != (eb - ib) {
				if (ea - ia) < (eb - ib) {
					return -1
				}
				return 1
			}
			ia, ib = ea, eb
			continue
		}
		la := unicode.ToLower(ra[ia])
		lb := unicode.ToLower(rb[ib])
		if la != lb {
			if la < lb {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	if ia < len(ra) {
		return 1
	}
	if ib < len(rb) {
		return -1
	}
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// ParseIPv4Uint32 parses an IPv4 address (optionally with /CIDR prefix) to uint32.
func ParseIPv4Uint32(raw string) (uint32, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		maskStr := s[idx+1:]
		mask, err := strconv.Atoi(maskStr)
		if err != nil || mask < 0 || mask > 32 {
			return 0, false
		}
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return 0, false
	}
	var acc uint32
	for _, p := range parts {
		if len(p) == 0 || len(p) > 3 {
			return 0, false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 255 {
			return 0, false
		}
		acc = (acc << 8) | uint32(n)
	}
	return acc, true
}

// ParsePortRateMbps converts rate strings like "100M", "2.5G", "100G", "1T" into Mbps.
func ParsePortRateMbps(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	i := 0
	dotSeen := false
	for i < len(s) {
		ch := s[i]
		if ch >= '0' && ch <= '9' {
			i++
			continue
		}
		if ch == '.' && !dotSeen && i > 0 {
			dotSeen = true
			i++
			continue
		}
		break
	}
	if i == 0 {
		return 0, false
	}
	amount, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0, false
	}
	rest := strings.TrimSpace(strings.ToLower(s[i:]))
	if rest == "" {
		return 0, false
	}
	switch rest[0] {
	case 'k':
		return amount * 0.001, true
	case 'm':
		return amount, true
	case 'g':
		return amount * 1000.0, true
	case 't':
		return amount * 1_000_000.0, true
	default:
		return 0, false
	}
}
