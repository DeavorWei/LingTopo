package service

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"lingtopo/internal/filter"
	"lingtopo/internal/model"
)

func toAllowedSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}

func deviceCategoryFormDisplay(d model.ProjectDevice) string {
	ff := "盒式"
	if d.FormFactor == "chassis" {
		ff = "框式"
	}
	return d.Category + "·" + ff
}

func deviceTierRoleDisplay(d model.ProjectDevice) string {
	parts := make([]string, 0, 2)
	if s := strings.TrimSpace(d.Tier); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(d.Role); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, " · ")
}

func deviceLocationDisplay(d model.ProjectDevice) string {
	parts := make([]string, 0, 2)
	if s := strings.TrimSpace(d.Room); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(d.Cabinet); s != "" {
		parts = append(parts, s)
	}
	loc := strings.Join(parts, " / ")
	if loc == "" {
		loc = "未设机房"
	}
	u := strings.TrimSpace(d.URangeText)
	if u == "" {
		u = "未填U"
	}
	return loc + " · " + u
}

func deviceCanvasStateKey(d model.ProjectDevice) string {
	if d.OnCanvas {
		return "on_canvas"
	}
	if d.FormFactor == "chassis" && !d.ChassisReady {
		return "chassis_unready"
	}
	return "off_canvas"
}

func deviceColumnValues(d model.ProjectDevice, col string) []string {
	switch col {
	case "hostname":
		return []string{d.Hostname}
	case "category":
		return []string{deviceCategoryFormDisplay(d)}
	case "vendor":
		return []string{d.Vendor}
	case "model":
		return []string{d.Model}
	case "tags":
		return d.Tags
	case "tier":
		return []string{deviceTierRoleDisplay(d)}
	case "status":
		if strings.TrimSpace(d.Status) == "" {
			return []string{"new"}
		}
		return []string{d.Status}
	case "location":
		return []string{deviceLocationDisplay(d)}
	case "u_height":
		return []string{strconv.Itoa(d.UHeight)}
	case "mgmt_ip":
		return []string{d.MgmtIP}
	case "ports":
		return []string{fmt.Sprintf("%d/%d", d.UsedPorts, d.TotalPorts)}
	case "on_canvas":
		return []string{deviceCanvasStateKey(d)}
	default:
		return nil
	}
}

func filterDevicesByColumns(devices []model.ProjectDevice, colFilters map[string][]string) []model.ProjectDevice {
	if len(colFilters) == 0 {
		return devices
	}
	sets := make(map[string]map[string]bool, len(colFilters))
	for k, vals := range colFilters {
		sets[k] = toAllowedSet(vals)
	}
	out := make([]model.ProjectDevice, 0, len(devices))
	for _, d := range devices {
		matched := true
		for col, allowed := range sets {
			if !filter.MatchColumnValues(deviceColumnValues(d, col), allowed) {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, d)
		}
	}
	return out
}

func sortDevicesByColumn(devices []model.ProjectDevice, sortBy, sortOrder string) {
	if sortBy == "" || len(devices) <= 1 {
		return
	}
	desc := strings.EqualFold(sortOrder, "desc")
	statusRank := map[string]int{"new": 0, "reused": 1, "relocated": 2, "retired": 3}
	canvasRank := map[string]int{"on_canvas": 0, "chassis_unready": 1, "off_canvas": 2}

	firstTag := func(tags []string) string {
		clean := make([]string, 0, len(tags))
		for _, t := range tags {
			if s := strings.TrimSpace(t); s != "" {
				clean = append(clean, s)
			}
		}
		if len(clean) == 0 {
			return ""
		}
		sort.Slice(clean, func(i, j int) bool { return filter.NaturalCompare(clean[i], clean[j]) < 0 })
		return clean[0]
	}

	sort.SliceStable(devices, func(i, j int) bool {
		a, b := devices[i], devices[j]
		var aEmpty, bEmpty bool
		var cmp int

		switch sortBy {
		case "hostname":
			aEmpty, bEmpty = strings.TrimSpace(a.Hostname) == "", strings.TrimSpace(b.Hostname) == ""
			cmp = filter.NaturalCompare(a.Hostname, b.Hostname)
		case "category":
			va, vb := deviceCategoryFormDisplay(a), deviceCategoryFormDisplay(b)
			cmp = filter.NaturalCompare(va, vb)
		case "vendor":
			aEmpty, bEmpty = strings.TrimSpace(a.Vendor) == "", strings.TrimSpace(b.Vendor) == ""
			cmp = filter.NaturalCompare(a.Vendor, b.Vendor)
		case "model":
			aEmpty, bEmpty = strings.TrimSpace(a.Model) == "", strings.TrimSpace(b.Model) == ""
			cmp = filter.NaturalCompare(a.Model, b.Model)
		case "tags":
			va, vb := firstTag(a.Tags), firstTag(b.Tags)
			aEmpty, bEmpty = va == "", vb == ""
			cmp = filter.NaturalCompare(va, vb)
		case "tier":
			va, vb := deviceTierRoleDisplay(a), deviceTierRoleDisplay(b)
			aEmpty, bEmpty = va == "", vb == ""
			cmp = filter.NaturalCompare(va, vb)
		case "status":
			ra, okA := statusRank[a.Status]
			if !okA {
				ra = 99
			}
			rb, okB := statusRank[b.Status]
			if !okB {
				rb = 99
			}
			cmp = ra - rb
		case "location":
			aEmpty = strings.TrimSpace(a.Room) == "" && strings.TrimSpace(a.Cabinet) == "" && (a.UStart == nil || *a.UStart <= 0)
			bEmpty = strings.TrimSpace(b.Room) == "" && strings.TrimSpace(b.Cabinet) == "" && (b.UStart == nil || *b.UStart <= 0)
			if cmp = filter.NaturalCompare(strings.TrimSpace(a.Room), strings.TrimSpace(b.Room)); cmp == 0 {
				if cmp = filter.NaturalCompare(strings.TrimSpace(a.Cabinet), strings.TrimSpace(b.Cabinet)); cmp == 0 {
					ua, ub := math.MaxInt, math.MaxInt
					if a.UStart != nil && *a.UStart > 0 {
						ua = *a.UStart
					}
					if b.UStart != nil && *b.UStart > 0 {
						ub = *b.UStart
					}
					cmp = ua - ub
				}
			}
		case "u_height":
			cmp = a.UHeight - b.UHeight
		case "mgmt_ip":
			va, vb := strings.TrimSpace(a.MgmtIP), strings.TrimSpace(b.MgmtIP)
			aEmpty, bEmpty = va == "", vb == ""
			if !aEmpty && !bEmpty {
				ia, okA := filter.ParseIPv4Uint32(va)
				ib, okB := filter.ParseIPv4Uint32(vb)
				switch {
				case okA && okB:
					if ia < ib {
						cmp = -1
					} else if ia > ib {
						cmp = 1
					}
				case okA:
					cmp = -1
				case okB:
					cmp = 1
				default:
					cmp = filter.NaturalCompare(va, vb)
				}
			}
		case "ports":
			cmp = a.UsedPorts - b.UsedPorts
			if cmp == 0 {
				cmp = a.TotalPorts - b.TotalPorts
			}
		case "on_canvas":
			cmp = canvasRank[deviceCanvasStateKey(a)] - canvasRank[deviceCanvasStateKey(b)]
		default:
			return false
		}

		if aEmpty && bEmpty {
			return false
		}
		if aEmpty {
			return false
		}
		if bEmpty {
			return true
		}
		if cmp == 0 {
			return false
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}

func linkLocDisplay(room, cabinet, uText string) string {
	r := strings.TrimSpace(room)
	if r == "" {
		r = "-"
	}
	c := strings.TrimSpace(cabinet)
	if c == "" {
		c = "-"
	}
	return strings.TrimSpace(r + " / " + c + " " + strings.TrimSpace(uText))
}

func linkColumnValues(l model.ProjectLink, col string) []string {
	switch col {
	case "src_loc":
		return []string{linkLocDisplay(l.SrcRoom, l.SrcCabinet, l.SrcUText)}
	case "src_hostname":
		return []string{l.SrcHostname}
	case "src_port_name":
		return []string{l.SrcPortName}
	case "src_optic_type":
		return []string{l.SrcOpticType}
	case "dst_loc":
		return []string{linkLocDisplay(l.DstRoom, l.DstCabinet, l.DstUText)}
	case "dst_hostname":
		return []string{l.DstHostname}
	case "dst_port_name":
		return []string{l.DstPortName}
	case "dst_optic_type":
		return []string{l.DstOpticType}
	case "link_group":
		return []string{l.LinkGroup}
	case "link_usage":
		return []string{l.LinkUsage}
	case "fiber_type":
		return []string{l.FiberType}
	case "link_tags":
		return l.Tags
	case "cable_length":
		if l.CableLength == nil {
			return nil
		}
		return []string{strconv.FormatFloat(*l.CableLength, 'f', -1, 64)}
	case "is_cross_cabinet":
		return []string{l.IsCrossCabinet}
	case "is_cross_room":
		return []string{l.IsCrossRoom}
	default:
		return nil
	}
}

func filterLinksByColumns(links []model.ProjectLink, colFilters map[string][]string) []model.ProjectLink {
	if len(colFilters) == 0 {
		return links
	}
	sets := make(map[string]map[string]bool, len(colFilters))
	for k, vals := range colFilters {
		sets[k] = toAllowedSet(vals)
	}
	out := make([]model.ProjectLink, 0, len(links))
	for _, l := range links {
		matched := true
		for col, allowed := range sets {
			if !filter.MatchColumnValues(linkColumnValues(l, col), allowed) {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, l)
		}
	}
	return out
}

func sortLinksByColumn(links []model.ProjectLink, sortBy, sortOrder string) {
	if sortBy == "" || len(links) <= 1 {
		return
	}
	desc := strings.EqualFold(sortOrder, "desc")
	firstTag := func(tags []string) string {
		clean := make([]string, 0, len(tags))
		for _, t := range tags {
			if s := strings.TrimSpace(t); s != "" {
				clean = append(clean, s)
			}
		}
		if len(clean) == 0 {
			return ""
		}
		sort.Slice(clean, func(i, j int) bool { return filter.NaturalCompare(clean[i], clean[j]) < 0 })
		return clean[0]
	}

	sort.SliceStable(links, func(i, j int) bool {
		a, b := links[i], links[j]
		var aEmpty, bEmpty bool
		var cmp int

		switch sortBy {
		case "cable_length":
			aEmpty, bEmpty = a.CableLength == nil, b.CableLength == nil
			if !aEmpty && !bEmpty {
				if *a.CableLength < *b.CableLength {
					cmp = -1
				} else if *a.CableLength > *b.CableLength {
					cmp = 1
				}
			}
		case "link_tags":
			va, vb := firstTag(a.Tags), firstTag(b.Tags)
			aEmpty, bEmpty = va == "", vb == ""
			cmp = filter.NaturalCompare(va, vb)
		default:
			valsA, valsB := linkColumnValues(a, sortBy), linkColumnValues(b, sortBy)
			va, vb := "", ""
			if len(valsA) > 0 {
				va = strings.TrimSpace(valsA[0])
			}
			if len(valsB) > 0 {
				vb = strings.TrimSpace(valsB[0])
			}
			aEmpty, bEmpty = va == "", vb == ""
			cmp = filter.NaturalCompare(va, vb)
		}

		if aEmpty && bEmpty {
			return false
		}
		if aEmpty {
			return false
		}
		if bEmpty {
			return true
		}
		if cmp == 0 {
			return false
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}

func buildOOBPeerInfo(links []model.ProjectLink) map[string][]string {
	peerMap := make(map[string][]string)
	for _, l := range links {
		if l.LinkUsage != "mgmt" && l.LinkUsage != "console" {
			continue
		}
		peerMap[l.SrcDeviceID] = append(peerMap[l.SrcDeviceID], fmt.Sprintf("[%s] %s→%s:%s", l.LinkUsage, l.SrcPortName, l.DstHostname, l.DstPortName))
		peerMap[l.DstDeviceID] = append(peerMap[l.DstDeviceID], fmt.Sprintf("[%s] %s→%s:%s", l.LinkUsage, l.DstPortName, l.SrcHostname, l.SrcPortName))
	}
	return peerMap
}

func oobColumnValues(d model.ProjectDevice, peers []string, col string) []string {
	switch col {
	case "hostname":
		return []string{d.Hostname}
	case "loc":
		r := strings.TrimSpace(d.Room)
		if r == "" {
			r = "-"
		}
		c := strings.TrimSpace(d.Cabinet)
		if c == "" {
			c = "-"
		}
		return []string{r + " / " + c}
	case "tier":
		return []string{d.Tier}
	case "mgmt_ip":
		return []string{d.MgmtIP}
	case "covered":
		if len(peers) > 0 {
			return []string{fmt.Sprintf("已覆盖 (%d)", len(peers))}
		}
		return []string{"未接入带外"}
	case "peersSummary":
		return []string{strings.Join(peers, "；")}
	default:
		return nil
	}
}

func filterOOBDevicesByColumns(devices []model.ProjectDevice, links []model.ProjectLink, colFilters map[string][]string) []model.ProjectDevice {
	if len(colFilters) == 0 {
		return devices
	}
	peerMap := buildOOBPeerInfo(links)
	sets := make(map[string]map[string]bool, len(colFilters))
	for k, vals := range colFilters {
		sets[k] = toAllowedSet(vals)
	}
	out := make([]model.ProjectDevice, 0, len(devices))
	for _, d := range devices {
		peers := peerMap[d.ID]
		matched := true
		for col, allowed := range sets {
			if !filter.MatchColumnValues(oobColumnValues(d, peers, col), allowed) {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, d)
		}
	}
	return out
}

func sortOOBDevicesByColumn(devices []model.ProjectDevice, links []model.ProjectLink, sortBy, sortOrder string) {
	if sortBy == "" || len(devices) <= 1 {
		return
	}
	peerMap := buildOOBPeerInfo(links)
	desc := strings.EqualFold(sortOrder, "desc")
	sort.SliceStable(devices, func(i, j int) bool {
		a, b := devices[i], devices[j]
		var aEmpty, bEmpty bool
		var cmp int
		switch sortBy {
		case "covered":
			cmp = len(peerMap[a.ID]) - len(peerMap[b.ID])
		case "mgmt_ip":
			va, vb := strings.TrimSpace(a.MgmtIP), strings.TrimSpace(b.MgmtIP)
			aEmpty, bEmpty = va == "", vb == ""
			if !aEmpty && !bEmpty {
				ia, okA := filter.ParseIPv4Uint32(va)
				ib, okB := filter.ParseIPv4Uint32(vb)
				switch {
				case okA && okB:
					if ia < ib {
						cmp = -1
					} else if ia > ib {
						cmp = 1
					}
				case okA:
					cmp = -1
				case okB:
					cmp = 1
				default:
					cmp = filter.NaturalCompare(va, vb)
				}
			}
		default:
			var va, vb string
			if values := oobColumnValues(a, peerMap[a.ID], sortBy); len(values) > 0 {
				va = strings.TrimSpace(values[0])
			}
			if values := oobColumnValues(b, peerMap[b.ID], sortBy); len(values) > 0 {
				vb = strings.TrimSpace(values[0])
			}
			aEmpty, bEmpty = va == "", vb == ""
			cmp = filter.NaturalCompare(va, vb)
		}
		if aEmpty && bEmpty {
			return false
		}
		if aEmpty {
			return false
		}
		if bEmpty {
			return true
		}
		if cmp == 0 {
			return false
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}
