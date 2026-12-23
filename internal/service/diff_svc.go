package service

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/glebarez/go-sqlite"
	"github.com/xuri/excelize/v2"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

// DesignDiffService compares two project states/backups (F2) and exports change reports.
type DesignDiffService struct {
	projMgr   *database.ProjectDBManager
	projSvc   *ProjectService
	backupSvc *BackupService
}

func NewDesignDiffService(projMgr *database.ProjectDBManager, projSvc *ProjectService, backupSvc *BackupService) *DesignDiffService {
	return &DesignDiffService{
		projMgr:   projMgr,
		projSvc:   projSvc,
		backupSvc: backupSvc,
	}
}

type diffDeviceSnap struct {
	Hostname     string
	Model        string
	Role         string
	Tier         string
	Status       string
	Region       string
	Room         string
	Cabinet      string
	URange       string
	MgmtIP       string
	SerialNo     string
	PowerW       string
	WeightKg     string
	Remark       string
	Tags         string
	TagsJSON     string
	CardsSummary string
}

type diffLinkSnap struct {
	Key          string
	Display      string
	PartCategory string
	SrcOpticType string
	DstOpticType string
	FiberType    string
	CableLength  string
	LinkUsage    string
	LinkGroup    string
	Remark       string
	Tags         string
	TagsJSON     string
}

// Every comparison reads a private SQLite snapshot, so file replacement and live
// writes cannot change either side while the report is being assembled.
func (s *DesignDiffService) resolveSnapshotDB(projectID, snapshotID string) (path string, label string, err error) {
	tmp, err := os.CreateTemp("", "lingtopo-diff-*.ltopo")
	if err != nil {
		return "", "", err
	}
	path = tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(path)
		return "", "", err
	}
	id := strings.TrimSpace(snapshotID)
	if id == "" || strings.EqualFold(id, "current") {
		err = s.projMgr.SnapshotProject(projectID, path)
		label = "当前实时工程 (current)"
	} else if s.backupSvc == nil {
		err = fmt.Errorf("未配置备份服务")
	} else {
		s.backupSvc.mu.Lock()
		var source string
		source, err = s.backupSvc.ResolveBackupPath(projectID, id)
		if err == nil {
			err = database.SnapshotSQLiteFile(source, path)
		}
		s.backupSvc.mu.Unlock()
		label = id
	}
	if err != nil {
		_ = os.Remove(path)
		return "", "", err
	}
	return path, label, nil
}

func loadSnapshotState(dbPath string) (map[string]diffDeviceSnap, map[string]diffLinkSnap, error) {
	db, err := database.OpenExistingSQLite(dbPath, true)
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()

	// Probe optional columns so pre-v4 and pre-v7 backups remain readable.
	hasPW, hasWK, hasTags, hasRackSlot := false, false, false, false
	colRows, err := tx.Query(`PRAGMA table_info(project_devices)`)
	if err != nil {
		return nil, nil, err
	}
	for colRows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if err := colRows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			colRows.Close()
			return nil, nil, err
		}
		hasPW = hasPW || name == "power_w"
		hasWK = hasWK || name == "weight_kg"
		hasTags = hasTags || name == "tags_json"
		hasRackSlot = hasRackSlot || name == "rack_slot"
	}
	if err := colRows.Err(); err != nil {
		colRows.Close()
		return nil, nil, err
	}
	colRows.Close()

	// Link tags are a v10 column; older backups must still load as [].
	hasLinkTags := false
	linkColRows, err := tx.Query(`PRAGMA table_info(project_links)`)
	if err != nil {
		return nil, nil, err
	}
	for linkColRows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if err := linkColRows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			linkColRows.Close()
			return nil, nil, err
		}
		hasLinkTags = hasLinkTags || name == "tags_json"
	}
	if err := linkColRows.Err(); err != nil {
		linkColRows.Close()
		return nil, nil, err
	}
	linkColRows.Close()

	powerExpr, weightExpr := "0.0", "0.0"
	if hasPW {
		powerExpr = "COALESCE(power_w,0)"
	}
	if hasWK {
		weightExpr = "COALESCE(weight_kg,0)"
	}
	tagsExpr := "'[]'"
	if hasTags {
		tagsExpr = "tags_json"
	}
	rackSlotExpr := "'full'"
	if hasRackSlot {
		rackSlotExpr = "COALESCE(NULLIF(TRIM(rack_slot), ''), 'full')"
	}
	devSQL := `SELECT hostname, model, role, tier, status, region, room, cabinet, u_start, u_height, ` + rackSlotExpr + `, mgmt_ip, COALESCE(serial_no,''), remark, ` + powerExpr + `, ` + weightExpr + `, ` + tagsExpr + ` FROM project_devices`
	dRows, err := tx.Query(devSQL)
	if err != nil {
		return nil, nil, fmt.Errorf("读取快照设备表失败: %w", err)
	}
	defer dRows.Close()

	devs := make(map[string]diffDeviceSnap)
	for dRows.Next() {
		var d diffDeviceSnap
		var uStart sql.NullInt64
		var uH int
		var pw, wk float64
		var tagsJSON, rackSlot string
		if err := dRows.Scan(&d.Hostname, &d.Model, &d.Role, &d.Tier, &d.Status, &d.Region, &d.Room, &d.Cabinet, &uStart, &uH, &rackSlot, &d.MgmtIP, &d.SerialNo, &d.Remark, &pw, &wk, &tagsJSON); err != nil {
			return nil, nil, err
		}
		tags, err := model.DecodeDeviceTagsJSON(tagsJSON)
		if err != nil {
			return nil, nil, fmt.Errorf("读取快照设备 [%s] 标签失败: %w", d.Hostname, err)
		}
		encodedTags, _ := json.Marshal(tags)
		d.TagsJSON = string(encodedTags)
		d.Tags = strings.Join(tags, "、")
		for _, tag := range tags {
			if strings.Contains(tag, "、") {
				d.Tags = d.TagsJSON
				break
			}
		}
		var uPtr *int
		if uStart.Valid {
			v := int(uStart.Int64)
			uPtr = &v
		}
		d.URange = model.FormatURangeWithSlot(uPtr, uH, rackSlot)
		if uPtr == nil {
			d.URange = fmt.Sprintf("%dU", uH)
		}
		d.PowerW = fmt.Sprintf("%gW", pw)
		d.WeightKg = fmt.Sprintf("%.1fkg", wk)
		devs[d.Hostname] = d
	}

	if err := dRows.Err(); err != nil {
		return nil, nil, err
	}
	dRows.Close()

	// Old snapshots may predate chassis cards. Compare stable configuration,
	// not generated row IDs, and canonicalize JSON to ignore formatting changes.
	var hasCards bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'device_chassis_cards')`).Scan(&hasCards); err != nil {
		return nil, nil, err
	}
	if hasCards {
		cardRows, err := tx.Query(`SELECT d.hostname, c.slot_no, c.card_template_id, c.card_model, c.port_groups_json
			FROM device_chassis_cards c JOIN project_devices d ON d.id = c.device_id
			ORDER BY d.hostname, CAST(c.slot_no AS INTEGER), c.slot_no`)
		if err != nil {
			return nil, nil, fmt.Errorf("读取快照板卡表失败: %w", err)
		}
		type cardSummary struct {
			Slot     string          `json:"slot"`
			Template string          `json:"template"`
			Model    string          `json:"model"`
			Ports    json.RawMessage `json:"ports"`
		}
		cards := make(map[string][]cardSummary)
		for cardRows.Next() {
			var host, ports string
			var card cardSummary
			if err := cardRows.Scan(&host, &card.Slot, &card.Template, &card.Model, &ports); err != nil {
				cardRows.Close()
				return nil, nil, err
			}
			var portGroups any
			if err := json.Unmarshal([]byte(ports), &portGroups); err != nil {
				cardRows.Close()
				return nil, nil, fmt.Errorf("读取快照设备 [%s] 板卡配置失败: %w", host, err)
			}
			card.Ports, err = json.Marshal(portGroups)
			if err != nil {
				cardRows.Close()
				return nil, nil, err
			}
			cards[host] = append(cards[host], card)
		}
		if err := cardRows.Err(); err != nil {
			cardRows.Close()
			return nil, nil, err
		}
		cardRows.Close()
		for host, configured := range cards {
			summary, err := json.Marshal(configured)
			if err != nil {
				return nil, nil, err
			}
			d := devs[host]
			d.CardsSummary = string(summary)
			devs[host] = d
		}
	}

	linkTagsExpr := "'[]'"
	if hasLinkTags {
		linkTagsExpr = "l.tags_json"
	}
	linkSQL := `
		SELECT sd.hostname, si.port_name, dd.hostname, di.port_name,
		       l.part_category, l.src_optic_type, l.dst_optic_type, l.fiber_type,
		       l.cable_length, l.link_usage, l.link_group, l.remark, ` + linkTagsExpr + `
		FROM project_links l
		JOIN project_devices sd ON sd.id = l.src_device_id
		JOIN device_interfaces si ON si.id = l.src_interface_id
		JOIN project_devices dd ON dd.id = l.dst_device_id
		JOIN device_interfaces di ON di.id = l.dst_interface_id
	`
	lRows, err := tx.Query(linkSQL)
	if err != nil {
		return nil, nil, fmt.Errorf("读取快照连线表失败: %w", err)
	}
	defer lRows.Close()

	links := make(map[string]diffLinkSnap)
	for lRows.Next() {
		var sh, sp, dh, dp, part, sOpt, dOpt, fiber, usage, grp, rem, tagsJSON string
		var lenNull sql.NullFloat64
		if err := lRows.Scan(&sh, &sp, &dh, &dp, &part, &sOpt, &dOpt, &fiber, &lenNull, &usage, &grp, &rem, &tagsJSON); err != nil {
			return nil, nil, err
		}
		linkTags, err := model.DecodeLinkTagsJSON(tagsJSON)
		if err != nil {
			return nil, nil, fmt.Errorf("读取快照连线 [%s:%s <-> %s:%s] 标签失败: %w", sh, sp, dh, dp, err)
		}
		encodedLinkTags, _ := json.Marshal(linkTags)
		linkTagsText := strings.Join(linkTags, "、")
		for _, tag := range linkTags {
			if strings.Contains(tag, "、") {
				linkTagsText = string(encodedLinkTags)
				break
			}
		}
		endA := sh + ":" + sp
		endB := dh + ":" + dp
		normKey := endA + " <-> " + endB
		optA, optB := sOpt, dOpt
		if endB < endA {
			normKey = endB + " <-> " + endA
			optA, optB = dOpt, sOpt
		}
		lenStr := "-"
		if lenNull.Valid {
			lenStr = strconv.FormatFloat(lenNull.Float64, 'f', -1, 64) + "m"
		}
		links[normKey] = diffLinkSnap{
			Key:          normKey,
			Display:      normKey,
			PartCategory: part,
			SrcOpticType: optA,
			DstOpticType: optB,
			FiberType:    fiber,
			CableLength:  lenStr,
			LinkUsage:    usage,
			LinkGroup:    grp,
			Remark:       rem,
			Tags:         linkTagsText,
			TagsJSON:     string(encodedLinkTags),
		}
	}

	if err := lRows.Err(); err != nil {
		return nil, nil, err
	}
	return devs, links, nil
}

// CompareSnapshots computes structured device & link differences between baseID and targetID (F2).
func (s *DesignDiffService) CompareSnapshots(projectID, baseID, targetID string) (*model.DesignDiffReport, error) {
	basePath, baseLabel, err := s.resolveSnapshotDB(projectID, baseID)
	if err != nil {
		return nil, err
	}
	defer os.Remove(basePath)
	targetPath, targetLabel := basePath, baseLabel
	normalizeID := func(id string) string {
		id = strings.TrimSpace(id)
		if id == "" || strings.EqualFold(id, "current") {
			return "current"
		}
		return id
	}
	if normalizeID(baseID) != normalizeID(targetID) {
		targetPath, targetLabel, err = s.resolveSnapshotDB(projectID, targetID)
		if err != nil {
			return nil, err
		}
		defer os.Remove(targetPath)
	}

	baseDevs, baseLinks, err := loadSnapshotState(basePath)
	if err != nil {
		return nil, err
	}
	targetDevs, targetLinks, err := loadSnapshotState(targetPath)
	if err != nil {
		return nil, err
	}

	rep := &model.DesignDiffReport{
		BaseID:      emptyFallback(strings.TrimSpace(baseID), "current"),
		TargetID:    emptyFallback(strings.TrimSpace(targetID), "current"),
		BaseLabel:   baseLabel,
		TargetLabel: targetLabel,
		DeviceDiffs: []model.DeviceDiffItem{},
		LinkDiffs:   []model.LinkDiffItem{},
	}

	devKeysSet := make(map[string]bool)
	for k := range baseDevs {
		devKeysSet[k] = true
	}
	for k := range targetDevs {
		devKeysSet[k] = true
	}
	var devKeys []string
	for k := range devKeysSet {
		devKeys = append(devKeys, k)
	}
	sort.Strings(devKeys)

	for _, k := range devKeys {
		b, inBase := baseDevs[k]
		t, inTarget := targetDevs[k]
		if !inBase && inTarget {
			rep.AddedDevices++
			rep.DeviceDiffs = append(rep.DeviceDiffs, model.DeviceDiffItem{
				Action:   "added",
				Hostname: k,
				Model:    t.Model,
				Summary:  fmt.Sprintf("新增设备 %s (%s)", k, t.Model),
			})
			continue
		}
		if inBase && !inTarget {
			rep.RemovedDevices++
			rep.DeviceDiffs = append(rep.DeviceDiffs, model.DeviceDiffItem{
				Action:   "removed",
				Hostname: k,
				Model:    b.Model,
				Summary:  fmt.Sprintf("移除设备 %s (%s)", k, b.Model),
			})
			continue
		}
		var changes []model.FieldDiff
		addField := func(f, lbl, v1, v2 string) {
			if v1 != v2 {
				changes = append(changes, model.FieldDiff{Field: f, Label: lbl, Before: v1, After: v2})
			}
		}
		addField("model", "型号", b.Model, t.Model)
		addField("chassis_cards", "机框板卡", b.CardsSummary, t.CardsSummary)
		addField("role", "角色", b.Role, t.Role)
		addField("tier", "层级", b.Tier, t.Tier)
		addField("status", "利旧状态", b.Status, t.Status)
		addField("region", "区域", b.Region, t.Region)
		addField("room", "机房", b.Room, t.Room)
		addField("cabinet", "机柜", b.Cabinet, t.Cabinet)
		addField("u_range", "U位", b.URange, t.URange)
		addField("mgmt_ip", "管理IP", b.MgmtIP, t.MgmtIP)
		addField("serial_no", "序列号", b.SerialNo, t.SerialNo)
		if b.TagsJSON != t.TagsJSON {
			changes = append(changes, model.FieldDiff{Field: "tags", Label: "标签", Before: b.Tags, After: t.Tags})
		}
		addField("power_w", "功耗", b.PowerW, t.PowerW)
		addField("weight_kg", "重量", b.WeightKg, t.WeightKg)
		addField("remark", "备注", b.Remark, t.Remark)
		if len(changes) > 0 {
			rep.ModifiedDevices++
			var parts []string
			for _, ch := range changes {
				parts = append(parts, fmt.Sprintf("%s: %s -> %s", ch.Label, emptyFallback(ch.Before, "-"), emptyFallback(ch.After, "-")))
			}
			rep.DeviceDiffs = append(rep.DeviceDiffs, model.DeviceDiffItem{
				Action:   "modified",
				Hostname: k,
				Model:    t.Model,
				Summary:  strings.Join(parts, "; "),
				Changes:  changes,
			})
		}
	}

	linkKeysSet := make(map[string]bool)
	for k := range baseLinks {
		linkKeysSet[k] = true
	}
	for k := range targetLinks {
		linkKeysSet[k] = true
	}
	var linkKeys []string
	for k := range linkKeysSet {
		linkKeys = append(linkKeys, k)
	}
	sort.Strings(linkKeys)

	for _, k := range linkKeys {
		b, inBase := baseLinks[k]
		t, inTarget := targetLinks[k]
		if !inBase && inTarget {
			rep.AddedLinks++
			rep.LinkDiffs = append(rep.LinkDiffs, model.LinkDiffItem{
				Action:  "added",
				Key:     t.Display,
				Summary: fmt.Sprintf("新增连线 [%s] %s", t.FiberType, t.CableLength),
			})
			continue
		}
		if inBase && !inTarget {
			rep.RemovedLinks++
			rep.LinkDiffs = append(rep.LinkDiffs, model.LinkDiffItem{
				Action:  "removed",
				Key:     b.Display,
				Summary: fmt.Sprintf("移除连线 [%s] %s", b.FiberType, b.CableLength),
			})
			continue
		}
		var changes []model.FieldDiff
		addLField := func(f, lbl, v1, v2 string) {
			if v1 != v2 {
				changes = append(changes, model.FieldDiff{Field: f, Label: lbl, Before: v1, After: v2})
			}
		}
		addLField("part_category", "部件类别", b.PartCategory, t.PartCategory)
		addLField("src_optic_type", "A端模块", b.SrcOpticType, t.SrcOpticType)
		addLField("dst_optic_type", "B端模块", b.DstOpticType, t.DstOpticType)
		addLField("fiber_type", "光纤/线缆类型", b.FiberType, t.FiberType)
		addLField("cable_length", "线缆长度", b.CableLength, t.CableLength)
		addLField("link_usage", "链路用途", b.LinkUsage, t.LinkUsage)
		addLField("link_group", "逻辑组", b.LinkGroup, t.LinkGroup)
		addLField("remark", "备注", b.Remark, t.Remark)
		if b.TagsJSON != t.TagsJSON {
			changes = append(changes, model.FieldDiff{Field: "tags", Label: "链路标签", Before: b.Tags, After: t.Tags})
		}
		if len(changes) > 0 {
			rep.ModifiedLinks++
			var parts []string
			for _, ch := range changes {
				parts = append(parts, fmt.Sprintf("%s: %s -> %s", ch.Label, emptyFallback(ch.Before, "-"), emptyFallback(ch.After, "-")))
			}
			rep.LinkDiffs = append(rep.LinkDiffs, model.LinkDiffItem{
				Action:  "modified",
				Key:     t.Display,
				Summary: strings.Join(parts, "; "),
				Changes: changes,
			})
		}
	}

	return rep, nil
}

// ExportDesignDiffXLSX builds a formatted "设计变更说明表" Excel workbook comparing two snapshots (F2).
func (s *DesignDiffService) ExportDesignDiffXLSX(projectID, baseID, targetID string) ([]byte, string, error) {
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}
	rep, err := s.CompareSnapshots(projectID, baseID, targetID)
	if err != nil {
		return nil, "", err
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	st := buildLLDStyles(f)

	s1 := "1.设计变更总览"
	s2 := "2.设备变更明细"
	s3 := "3.物理连线变更明细"
	f.SetSheetName("Sheet1", s1)
	_, _ = f.NewSheet(s2)
	_, _ = f.NewSheet(s3)

	// Sheet 1 Overview
	_ = f.SetColWidth(s1, "A", "A", 24)
	_ = f.SetColWidth(s1, "B", "B", 54)
	_ = f.MergeCell(s1, "A1", "B1")
	_ = f.SetCellValue(s1, "A1", fmt.Sprintf("%s — 设计变更说明表", proj.Name))
	_ = f.SetCellStyle(s1, "A1", "B1", st.titleBanner)

	rows1 := [][]any{
		{"基准快照 (Base)", rep.BaseLabel},
		{"目标版本 (Target)", rep.TargetLabel},
		{"生成时间", time.Now().Format("2006-01-02 15:04:05")},
		{"新增设备数量", rep.AddedDevices},
		{"移除设备数量", rep.RemovedDevices},
		{"修改设备数量", rep.ModifiedDevices},
		{"新增连线数量", rep.AddedLinks},
		{"移除连线数量", rep.RemovedLinks},
		{"修改连线数量", rep.ModifiedLinks},
	}
	for i, r := range rows1 {
		rowNo := i + 3
		_ = f.SetCellValue(s1, fmt.Sprintf("A%d", rowNo), r[0])
		_ = f.SetCellValue(s1, fmt.Sprintf("B%d", rowNo), r[1])
		_ = f.SetCellStyle(s1, fmt.Sprintf("A%d", rowNo), fmt.Sprintf("A%d", rowNo), st.metaLabel)
		_ = f.SetCellStyle(s1, fmt.Sprintf("B%d", rowNo), fmt.Sprintf("B%d", rowNo), st.metaValue)
	}

	actionLabel := func(a string) (string, int) {
		switch a {
		case "added":
			return "新增", st.tdPassGreen
		case "removed":
			return "移除", st.tdAlertRed
		default:
			return "修改", st.tdWarnAmber
		}
	}

	// Sheet 2 Device Diffs
	_ = f.SetColWidth(s2, "A", "A", 10)
	_ = f.SetColWidth(s2, "B", "B", 24)
	_ = f.SetColWidth(s2, "C", "C", 26)
	_ = f.SetColWidth(s2, "D", "D", 64)
	for idx, h := range []string{"变更类型", "设备名称", "设备型号", "变更字段与前后对比明细"} {
		col, _ := excelize.ColumnNumberToName(idx + 1)
		_ = f.SetCellValue(s2, col+"1", h)
		_ = f.SetCellStyle(s2, col+"1", col+"1", st.thNavy)
	}
	for i, d := range rep.DeviceDiffs {
		r := i + 2
		lbl, actSt := actionLabel(d.Action)
		_ = f.SetCellValue(s2, fmt.Sprintf("A%d", r), lbl)
		_ = f.SetCellStyle(s2, fmt.Sprintf("A%d", r), fmt.Sprintf("A%d", r), actSt)
		_ = f.SetCellValue(s2, fmt.Sprintf("B%d", r), d.Hostname)
		_ = f.SetCellStyle(s2, fmt.Sprintf("B%d", r), fmt.Sprintf("B%d", r), st.tdNormal)
		_ = f.SetCellValue(s2, fmt.Sprintf("C%d", r), d.Model)
		_ = f.SetCellStyle(s2, fmt.Sprintf("C%d", r), fmt.Sprintf("C%d", r), st.tdNormal)
		_ = f.SetCellValue(s2, fmt.Sprintf("D%d", r), d.Summary)
		_ = f.SetCellStyle(s2, fmt.Sprintf("D%d", r), fmt.Sprintf("D%d", r), st.tdNormal)
	}
	freezeTopRow(f, s2)

	// Sheet 3 Link Diffs
	_ = f.SetColWidth(s3, "A", "A", 10)
	_ = f.SetColWidth(s3, "B", "B", 44)
	_ = f.SetColWidth(s3, "C", "C", 64)
	for idx, h := range []string{"变更类型", "物理链路两端 (A <-> B)", "变更字段与前后对比明细"} {
		col, _ := excelize.ColumnNumberToName(idx + 1)
		_ = f.SetCellValue(s3, col+"1", h)
		_ = f.SetCellStyle(s3, col+"1", col+"1", st.thTeal)
	}
	for i, l := range rep.LinkDiffs {
		r := i + 2
		lbl, actSt := actionLabel(l.Action)
		_ = f.SetCellValue(s3, fmt.Sprintf("A%d", r), lbl)
		_ = f.SetCellStyle(s3, fmt.Sprintf("A%d", r), fmt.Sprintf("A%d", r), actSt)
		_ = f.SetCellValue(s3, fmt.Sprintf("B%d", r), l.Key)
		_ = f.SetCellStyle(s3, fmt.Sprintf("B%d", r), fmt.Sprintf("B%d", r), st.tdNormal)
		_ = f.SetCellValue(s3, fmt.Sprintf("C%d", r), l.Summary)
		_ = f.SetCellStyle(s3, fmt.Sprintf("C%d", r), fmt.Sprintf("C%d", r), st.tdNormal)
	}
	freezeTopRow(f, s3)
	autoFitWorkbook(f)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, "", err
	}
	dlName := fmt.Sprintf("%s_设计变更说明表_%s.xlsx", sanitizeFilename(proj.Name), time.Now().Format("20060102_1504"))
	return buf.Bytes(), dlName, nil
}
