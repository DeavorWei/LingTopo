package service

import (
	"bytes"
	"database/sql"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"lingtopo/internal/model"
)

// GenerateNetworkImportTemplate creates a 2-sheet Excel template for importing VLANs and IP prefixes.
func (s *NetworkService) GenerateNetworkImportTemplate() ([]byte, string, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	s1 := "VLAN规划表"
	s2 := "IP网段规划表"
	f.SetSheetName("Sheet1", s1)
	_, _ = f.NewSheet(s2)

	vHeaders := []string{"VLAN作用域", "VLAN ID*", "英文短名", "中文业务名", "用途", "所属VRF", "纯二层(是/否)", "状态", "备注"}
	for i, h := range vHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(s1, cell, h)
	}
	_ = f.SetSheetRow(s1, "A2", &[]any{"Global", 10, "VLAN_MGMT", "设备管理VLAN", "mgmt", "default", "否", "active", "示例行"})
	_ = f.SetSheetRow(s1, "A3", &[]any{"Global", 100, "VLAN_OA_3F", "三楼办公网", "service", "default", "否", "active", "示例行"})

	pHeaders := []string{"所属VRF", "CIDR*", "类型", "网段名称", "关联VLAN ID", "默认网关", "网关模式", "DHCP模式", "DHCP范围/Relay", "区域", "机房", "状态", "备注"}
	for i, h := range pHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(s2, cell, h)
	}
	_ = f.SetSheetRow(s2, "A2", &[]any{"default", "10.10.0.0/16", "container", "园区总聚合段", "", "", "none", "none", "", "", "", "active", "聚合容器"})
	_ = f.SetSheetRow(s2, "A3", &[]any{"default", "10.10.100.0/24", "subnet", "三楼办公网", 100, "10.10.100.1", "single", "relay", "10.10.1.10", "", "", "active", "示例子网"})

	autoFitWorkbook(f)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "LingTopo_VLAN与IP网段导入模板.xlsx", nil
}

type parsedNetworkImport struct {
	vlans    []model.ProjectVLAN
	prefixes []model.ProjectIPPrefix
	vrfNames map[string]string // lower -> original
	preview  model.NetworkExcelImportPreview
}

func parseNetworkImportExcel(r io.Reader) (*parsedNetworkImport, error) {
	const maxUploadBytes = 32 << 20
	data, err := io.ReadAll(io.LimitReader(r, maxUploadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取 Excel 文件失败: %w", err)
	}
	if len(data) > maxUploadBytes {
		return nil, fmt.Errorf("Excel 文件不能超过 32 MiB")
	}
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 128 << 20, UnzipXMLSizeLimit: 64 << 20})
	if err != nil {
		return nil, fmt.Errorf("无法解析 Excel 文件: %w", err)
	}
	defer func() { _ = f.Close() }()
	sheetRows := make(map[string][][]string)
	for _, name := range f.GetSheetList() {
		if name != "VLAN规划表" && name != "IP网段规划表" {
			continue
		}
		rows, err := readImportSheetRows(f, name)
		if err != nil {
			return nil, fmt.Errorf("读取工作表 [%s] 失败: %w", name, err)
		}
		sheetRows[name] = rows
	}

	out := &parsedNetworkImport{
		vrfNames: make(map[string]string),
		preview:  model.NetworkExcelImportPreview{CanImport: true, Issues: []model.NetworkExcelIssue{}},
	}
	addIssue := func(sheet string, row int, level, msg string) {
		out.preview.Issues = append(out.preview.Issues, model.NetworkExcelIssue{Sheet: sheet, RowNo: row, Level: level, Message: msg})
		if level == "error" {
			out.preview.CanImport = false
		}
	}
	cellVal := func(row []string, idx int) string {
		if idx < len(row) {
			return strings.TrimSpace(row[idx])
		}
		return ""
	}

	if rows := sheetRows["VLAN规划表"]; len(rows) > 1 {
		seen := make(map[string]int)
		for i := 1; i < len(rows); i++ {
			row := rows[i]
			rawID := cellVal(row, 1)
			if rawID == "" {
				continue
			}
			vid, err := strconv.Atoi(rawID)
			if err != nil || vid < 1 || vid > 4094 {
				addIssue("VLAN规划表", i+1, "error", fmt.Sprintf("VLAN ID [%s] 无效（1~4094）", rawID))
				continue
			}
			dom := normalizeVLANDomain(cellVal(row, 0))
			dk := dom + "::" + strconv.Itoa(vid)
			if prev, dup := seen[dk]; dup {
				addIssue("VLAN规划表", i+1, "error", fmt.Sprintf("与第 %d 行 VLAN %d (%s) 重复", prev, vid, dom))
				continue
			}
			seen[dk] = i + 1
			l2Only := cellVal(row, 6) == "是" || strings.EqualFold(cellVal(row, 6), "true") || cellVal(row, 6) == "1"
			vrfName := cellVal(row, 5)
			if !l2Only {
				vrfName = emptyFallback(vrfName, "default")
			}
			if vrfName != "" {
				out.vrfNames[strings.ToLower(vrfName)] = vrfName
			}
			out.vlans = append(out.vlans, model.ProjectVLAN{
				VLANDomain:  dom,
				VLANID:      vid,
				Name:        emptyFallback(cellVal(row, 2), fmt.Sprintf("VLAN_%d", vid)),
				DisplayName: cellVal(row, 3),
				Purpose:     emptyFallback(cellVal(row, 4), "service"),
				VRFName:     vrfName,
				IsL2Only:    l2Only,
				Status:      emptyFallback(cellVal(row, 7), "active"),
				Remark:      cellVal(row, 8),
			})
		}
	}

	if rows := sheetRows["IP网段规划表"]; len(rows) > 1 {
		seen := make(map[string]int)
		for i := 1; i < len(rows); i++ {
			row := rows[i]
			rawCIDR := cellVal(row, 1)
			if rawCIDR == "" {
				continue
			}
			pfx, err := netip.ParsePrefix(rawCIDR)
			if err != nil {
				addIssue("IP网段规划表", i+1, "error", fmt.Sprintf("CIDR [%s] 格式无效", rawCIDR))
				continue
			}
			pfx = pfx.Masked()
			vrfName := emptyFallback(cellVal(row, 0), "default")
			out.vrfNames[strings.ToLower(vrfName)] = vrfName
			pk := strings.ToLower(vrfName) + "::" + pfx.String()
			if prev, dup := seen[pk]; dup {
				addIssue("IP网段规划表", i+1, "error", fmt.Sprintf("与第 %d 行网段 %s 重复", prev, pfx.String()))
				continue
			}
			seen[pk] = i + 1
			vlanNum := 0
			if rawV := cellVal(row, 4); rawV != "" {
				if vn, verr := strconv.Atoi(rawV); verr == nil && vn >= 1 && vn <= 4094 {
					vlanNum = vn
				} else {
					addIssue("IP网段规划表", i+1, "warning", fmt.Sprintf("关联 VLAN ID [%s] 无法解析，已忽略", rawV))
				}
			}
			gw := cellVal(row, 5)
			if gw != "" {
				if a, aerr := netip.ParseAddr(gw); aerr != nil || !pfx.Contains(a) {
					addIssue("IP网段规划表", i+1, "error", fmt.Sprintf("默认网关 [%s] 不在网段 %s 内", gw, pfx.String()))
					continue
				}
			}
			ver := 4
			if pfx.Addr().Is6() {
				ver = 6
			}
			out.prefixes = append(out.prefixes, model.ProjectIPPrefix{
				VRFName:     vrfName,
				CIDR:        pfx.String(),
				IPVersion:   ver,
				PrefixLen:   pfx.Bits(),
				NodeType:    emptyFallback(cellVal(row, 2), "subnet"),
				Name:        cellVal(row, 3),
				VLANNumber:  vlanNum,
				GatewayIP:   gw,
				GatewayMode: emptyFallback(cellVal(row, 6), "single"),
				DHCPMode:    emptyFallback(cellVal(row, 7), "none"),
				DHCPRange:   cellVal(row, 8),
				Region:      cellVal(row, 9),
				Room:        cellVal(row, 10),
				Status:      emptyFallback(cellVal(row, 11), "active"),
				Remark:      cellVal(row, 12),
			})
		}
	}

	out.preview.VLANRows = len(out.vlans)
	out.preview.PrefixRows = len(out.prefixes)
	if out.preview.VLANRows == 0 && out.preview.PrefixRows == 0 {
		out.preview.CanImport = false
		out.preview.SummaryMessage = "未识别到可导入的 VLAN 或 IP 网段数据行"
	} else if out.preview.CanImport {
		out.preview.SummaryMessage = fmt.Sprintf("预检通过：%d 条 VLAN，%d 条 IP 网段", out.preview.VLANRows, out.preview.PrefixRows)
	} else {
		out.preview.SummaryMessage = fmt.Sprintf("预检发现阻断错误，请修正后重试（共 %d 条问题）", len(out.preview.Issues))
	}
	return out, nil
}

func (s *NetworkService) PreviewNetworkExcelImport(r io.Reader) (*model.NetworkExcelImportPreview, error) {
	parsed, err := parseNetworkImportExcel(r)
	if err != nil {
		return nil, err
	}
	return &parsed.preview, nil
}

func (s *NetworkService) CommitNetworkExcelImport(projectID string, r io.Reader) (*model.NetworkExcelImportResult, error) {
	parsed, err := parseNetworkImportExcel(r)
	if err != nil {
		return nil, err
	}
	if !parsed.preview.CanImport {
		return nil, fmt.Errorf("%s", parsed.preview.SummaryMessage)
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res := &model.NetworkExcelImportResult{}
	now := nowTimestamp()
	vrfIDByName := make(map[string]string)
	vrfs, _ := listVRFsQ(tx)
	for _, v := range vrfs {
		vrfIDByName[strings.ToLower(strings.TrimSpace(v.Name))] = v.ID
	}
	touchedVRFs := make(map[string]bool)
	ensureVRFByName := func(name string) (string, error) {
		key := strings.ToLower(strings.TrimSpace(name))
		if id, ok := vrfIDByName[key]; ok {
			return id, nil
		}
		id := "vrf_" + uuid.NewString()[:12]
		color := defaultVRFPalette[len(vrfIDByName)%len(defaultVRFPalette)]
		if _, err := tx.Exec(`INSERT INTO project_vrfs (id, name, display_name, rd, rt_import, rt_export, color, is_default, remark, created_at, updated_at) VALUES (?, ?, ?, '', '', '', ?, 0, 'Excel导入创建', ?, ?)`,
			id, name, name, color, now, now); err != nil {
			return "", err
		}
		vrfIDByName[key] = id
		res.CreatedVRFs++
		return id, nil
	}

	vlanIDByKey := make(map[string]string)
	for _, v := range parsed.vlans {
		var vrfRef sql.NullString
		if v.VRFName != "" {
			vrfID, err := ensureVRFByName(v.VRFName)
			if err != nil {
				return nil, err
			}
			vrfRef = sql.NullString{String: vrfID, Valid: true}
		}
		domain := normalizeVLANDomain(v.VLANDomain)
		key := fmt.Sprintf("%s::%d", domain, v.VLANID)
		var existingID string
		qErr := tx.QueryRow(`SELECT id FROM project_vlans WHERE vlan_domain = ? AND vlan_id = ?`, domain, v.VLANID).Scan(&existingID)
		if qErr != nil && qErr != sql.ErrNoRows {
			return nil, qErr
		}
		if qErr == nil && existingID != "" {
			if _, err := tx.Exec(`UPDATE project_vlans SET name=?, display_name=?, purpose=?, vrf_id=?, is_l2_only=?, status=?, remark=?, updated_at=? WHERE id=?`,
				v.Name, v.DisplayName, v.Purpose, vrfRef, boolToInt(v.IsL2Only), v.Status, v.Remark, now, existingID); err != nil {
				return nil, err
			}
			vlanIDByKey[key] = existingID
			res.UpdatedVLANs++
		} else {
			vid := "vlan_" + uuid.NewString()[:12]
			if _, err := tx.Exec(`INSERT INTO project_vlans (id, vlan_domain, vlan_id, name, display_name, purpose, vrf_id, is_l2_only, status, color, tags_json, remark, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', '[]', ?, ?, ?)`,
				vid, domain, v.VLANID, v.Name, v.DisplayName, v.Purpose, vrfRef, boolToInt(v.IsL2Only), v.Status, v.Remark, now, now); err != nil {
				return nil, err
			}
			vlanIDByKey[key] = vid
			res.CreatedVLANs++
		}
	}

	for _, p := range parsed.prefixes {
		vrfID, err := ensureVRFByName(p.VRFName)
		if err != nil {
			return nil, err
		}
		touchedVRFs[vrfID] = true
		var vlanRef sql.NullString
		if p.VLANNumber > 0 {
			// The template has no domain column for prefixes. Only resolve an
			// unambiguous VLAN in this VRF (or an unbound L2 VLAN).
			rows, err := tx.Query(`SELECT id, vlan_domain FROM project_vlans WHERE vlan_id = ? AND (vrf_id = ? OR vrf_id IS NULL OR vrf_id = '')`, p.VLANNumber, vrfID)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var id, domain string
				if err := rows.Scan(&id, &domain); err != nil {
					_ = rows.Close()
					return nil, err
				}
				if vlanRef.Valid {
					_ = rows.Close()
					return nil, fmt.Errorf("网段 %s 关联 VLAN %d 存在多个作用域，无法确定唯一 VLAN", p.CIDR, p.VLANNumber)
				}
				key := fmt.Sprintf("%s::%d", normalizeVLANDomain(domain), p.VLANNumber)
				if importedID, ok := vlanIDByKey[key]; ok {
					id = importedID
				}
				vlanRef = sql.NullString{String: id, Valid: true}
			}
			rowErr := rows.Err()
			closeErr := rows.Close()
			if rowErr != nil {
				return nil, rowErr
			}
			if closeErr != nil {
				return nil, closeErr
			}
		}
		var existingID string
		qErr := tx.QueryRow(`SELECT id FROM project_ip_prefixes WHERE vrf_id = ? AND cidr = ?`, vrfID, p.CIDR).Scan(&existingID)
		if qErr != nil && qErr != sql.ErrNoRows {
			return nil, qErr
		}
		pfx, err := netip.ParsePrefix(p.CIDR)
		if err != nil {
			return nil, err
		}
		if err := validateLeafOverlapTx(tx, vrfID, existingID, p.NodeType, pfx); err != nil {
			return nil, err
		}
		if qErr == nil && existingID != "" {
			if _, err := tx.Exec(`UPDATE project_ip_prefixes SET node_type=?, status=?, name=?, vlan_id=?, gateway_ip=?, gateway_mode=?, dhcp_mode=?, dhcp_range=?, region=?, room=?, remark=?, updated_at=? WHERE id=?`,
				p.NodeType, p.Status, p.Name, nullableStr(nullStringPtr(vlanRef)), p.GatewayIP, p.GatewayMode, p.DHCPMode, p.DHCPRange, p.Region, p.Room, p.Remark, now, existingID); err != nil {
				return nil, err
			}
			res.UpdatedPrefixes++
		} else {
			pid := "pfx_" + uuid.NewString()[:12]
			if _, err := tx.Exec(`INSERT INTO project_ip_prefixes (id, vrf_id, parent_id, cidr, ip_version, prefix_len, node_type, status, name, vlan_id, gateway_ip, gateway_mode, dhcp_mode, dhcp_range, region, room, remark, created_at, updated_at) VALUES (?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				pid, vrfID, p.CIDR, p.IPVersion, p.PrefixLen, p.NodeType, p.Status, p.Name, nullableStr(nullStringPtr(vlanRef)), p.GatewayIP, p.GatewayMode, p.DHCPMode, p.DHCPRange, p.Region, p.Room, p.Remark, now, now); err != nil {
				return nil, err
			}
			res.CreatedPrefixes++
		}
	}
	for vrfID := range touchedVRFs {
		if err := recomputePrefixParentsTx(tx, vrfID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return res, nil
}
