package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// LinkService manages point-to-point physical links, mutually exclusive 3-tier space derivation,
// multi-dimensional batch cable length updates, and BOM aggregation.
type LinkService struct {
	projMgr   *database.ProjectDBManager
	devCenter *DeviceCenterService
}

func NewLinkService(projMgr *database.ProjectDBManager, devCenter *DeviceCenterService) *LinkService {
	return &LinkService{projMgr: projMgr, devCenter: devCenter}
}

// CreateLinkInput defines parameters to create a single physical port-to-port link.
type CreateLinkInput struct {
	SrcDeviceID    string   `json:"src_device_id"`
	SrcInterfaceID string   `json:"src_interface_id"`
	DstDeviceID    string   `json:"dst_device_id"`
	DstInterfaceID string   `json:"dst_interface_id"`
	PartCategory   string   `json:"part_category"`
	SrcOpticType   string   `json:"src_optic_type"`
	DstOpticType   string   `json:"dst_optic_type"`
	FiberType      string   `json:"fiber_type"`
	CableLength    *float64 `json:"cable_length"` // Strictly nil unless user explicitly inputs a value!
	LinkGroup      string   `json:"link_group"`
	LinkUsage      string   `json:"link_usage"` // peer-link | dad | stack-link | normal | mgmt | console
	Remark         string   `json:"remark"`
	Tags           []string `json:"tags"`
	ForceOverride  bool     `json:"force_override"`
	providedFields map[string]bool
}

// UnmarshalJSON records JSON field presence for partial updates; direct Go inputs retain their legacy string semantics.
func (in *CreateLinkInput) UnmarshalJSON(data []byte) error {
	type plain CreateLinkInput
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if raw, ok := fields["tags"]; ok {
		tags, err := model.DecodeLinkTagsField(raw)
		if err != nil {
			return err
		}
		decoded.Tags = tags
	}
	*in = CreateLinkInput(decoded)
	in.providedFields = make(map[string]bool, len(fields))
	for key := range fields {
		in.providedFields[strings.ToLower(key)] = true
	}
	return nil
}

// ComputeSpaceClassification implements the strictly mutually exclusive 3-tier cabling space rule:
// - intra_cabinet: cross_room="否", cross_cabinet="否"
// - cross_cabinet: cross_room="否", cross_cabinet="是"
// - cross_room:    cross_room="是", cross_cabinet="否" (mutually exclusive!)
func ComputeSpaceClassification(srcRegion, srcRoom, srcCab, dstRegion, dstRoom, dstCab string) (spaceType, isCrossRoom, isCrossCab string) {
	sr := NormalizeRegion(srcRegion)
	srm := strings.TrimSpace(srcRoom)
	sc := strings.TrimSpace(srcCab)
	dr := NormalizeRegion(dstRegion)
	drm := strings.TrimSpace(dstRoom)
	dc := strings.TrimSpace(dstCab)

	if sr != dr || (srm != "" && drm != "" && srm != drm) {
		return "cross_room", "是", "否"
	}
	if srm == "" || drm == "" || sc == "" || dc == "" {
		return "unknown", "待定", "待定"
	}
	if sc != dc {
		return "cross_cabinet", "否", "是"
	}
	return "intra_cabinet", "否", "否"
}

// DetectMediaWarning checks whether a cross-room link uses short-reach optics/DAC/stack cable.
func DetectMediaWarning(spaceType, partCategory, srcOptic, dstOptic, fiberType string) string {
	if spaceType != "cross_room" {
		return ""
	}
	upperOptic := strings.ToUpper(srcOptic + " " + dstOptic)
	upperFiber := strings.ToUpper(fiberType)
	if partCategory == "dac" || partCategory == "stack_cable" {
		return "跨机房链路使用了短距铜缆/堆叠线，建议核查距离或切换为单模光模块+OS2光纤"
	}
	if strings.Contains(upperOptic, "-SR") || strings.Contains(upperOptic, "-SX") ||
		strings.Contains(upperFiber, "OM3") || strings.Contains(upperFiber, "OM4") {
		return "跨机房链路当前配置为多模(SR/OM3/OM4)，若距离较远建议切换为单模(LR + OS2单模光纤)"
	}
	return ""
}

// RecalculateDeviceLinksSpaceTx updates space_type / is_cross_room / is_cross_cabinet for all links touching deviceID.
func RecalculateDeviceLinksSpaceTx(tx *sql.Tx, deviceID string) ([]string, error) {
	rows, err := tx.Query(`
		SELECT l.id, l.part_category, l.src_optic_type, l.dst_optic_type, l.fiber_type, l.space_type,
		       sd.hostname, sd.region, sd.room, sd.cabinet,
		       dd.hostname, dd.region, dd.room, dd.cabinet
		FROM project_links l
		JOIN project_devices sd ON l.src_device_id = sd.id
		JOIN project_devices dd ON l.dst_device_id = dd.id
		WHERE l.src_device_id = ? OR l.dst_device_id = ?
	`, deviceID, deviceID)
	if err != nil {
		return nil, err
	}
	type linkRow struct {
		id, partCat, srcOpt, dstOpt, fiber, oldSpace string
		sHost, sReg, sRoom, sCab                     string
		dHost, dReg, dRoom, dCab                     string
	}
	var list []linkRow
	for rows.Next() {
		var r linkRow
		if err := rows.Scan(
			&r.id, &r.partCat, &r.srcOpt, &r.dstOpt, &r.fiber, &r.oldSpace,
			&r.sHost, &r.sReg, &r.sRoom, &r.sCab,
			&r.dHost, &r.dReg, &r.dRoom, &r.dCab,
		); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	now := time.Now().Format("2006-01-02 15:04:05")
	var warnings []string
	for _, r := range list {
		sp, cr, cc := ComputeSpaceClassification(r.sReg, r.sRoom, r.sCab, r.dReg, r.dRoom, r.dCab)
		if _, err := tx.Exec(`
			UPDATE project_links SET space_type=?, is_cross_room=?, is_cross_cabinet=?, updated_at=? WHERE id=?
		`, sp, cr, cc, now, r.id); err != nil {
			return nil, err
		}
		if sp == "cross_room" && r.oldSpace != "cross_room" {
			if w := DetectMediaWarning(sp, r.partCat, r.srcOpt, r.dstOpt, r.fiber); w != "" {
				warnings = append(warnings, fmt.Sprintf("[%s <-> %s]: %s", r.sHost, r.dHost, w))
			}
		}
	}
	return warnings, nil
}

// RecalculateAllLinksSpaceTx recomputes space classification for all links (e.g., after region/room rename) and returns cross-room media warnings.
func RecalculateAllLinksSpaceTx(tx *sql.Tx, now string) ([]string, error) {
	rows, err := tx.Query(`
		SELECT l.id, l.part_category, l.src_optic_type, l.dst_optic_type, l.fiber_type, l.space_type,
		       sd.hostname, sd.region, sd.room, sd.cabinet,
		       dd.hostname, dd.region, dd.room, dd.cabinet
		FROM project_links l
		JOIN project_devices sd ON l.src_device_id = sd.id
		JOIN project_devices dd ON l.dst_device_id = dd.id
	`)
	if err != nil {
		return nil, err
	}
	type item struct {
		id, partCat, srcOpt, dstOpt, fiber, oldSpace string
		sHost, sr, srm, sc                           string
		dHost, dr, drm, dc                           string
	}
	var list []item
	for rows.Next() {
		var it item
		if err := rows.Scan(
			&it.id, &it.partCat, &it.srcOpt, &it.dstOpt, &it.fiber, &it.oldSpace,
			&it.sHost, &it.sr, &it.srm, &it.sc,
			&it.dHost, &it.dr, &it.drm, &it.dc,
		); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	var warnings []string
	for _, it := range list {
		sp, cr, cc := ComputeSpaceClassification(it.sr, it.srm, it.sc, it.dr, it.drm, it.dc)
		if _, err := tx.Exec(`
			UPDATE project_links SET space_type=?, is_cross_room=?, is_cross_cabinet=?, updated_at=? WHERE id=?
		`, sp, cr, cc, now, it.id); err != nil {
			return nil, err
		}
		if sp == "cross_room" && it.oldSpace != "cross_room" {
			if w := DetectMediaWarning(sp, it.partCat, it.srcOpt, it.dstOpt, it.fiber); w != "" {
				warnings = append(warnings, fmt.Sprintf("[%s <-> %s]: %s", it.sHost, it.dHost, w))
			}
		}
	}
	return warnings, nil
}

// ListLinks returns all physical links enriched with live source/destination device location & interface info.
func (s *LinkService) ListLinks(projectID string) ([]model.ProjectLink, error) {
	return s.ListLinksContext(context.Background(), projectID)
}

func (s *LinkService) ListLinksContext(ctx context.Context, projectID string) ([]model.ProjectLink, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return queryEnrichedLinks(contextQueryer{ctx, pdb}, "", nil)
}

func queryEnrichedLinks(pdb interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}, extraWhere string, args []any) ([]model.ProjectLink, error) {
	q := `
		SELECT l.id, l.src_device_id, l.src_interface_id, l.dst_device_id, l.dst_interface_id,
		       l.part_category, l.src_optic_type, l.dst_optic_type, l.fiber_type, l.cable_length,
		       l.link_group, l.link_usage, l.space_type, l.is_cross_room, l.is_cross_cabinet,
		       l.remark, l.tags_json, l.created_at, l.updated_at,
		       sd.hostname, sd.model, sd.region, sd.room, sd.cabinet, sd.u_start, sd.u_height,
		       si.port_name, si.connector, si.port_rate, si.supported_rates_json, si.interface_spec_code, si.port_role,
		       dd.hostname, dd.model, dd.region, dd.room, dd.cabinet, dd.u_start, dd.u_height,
		       di.port_name, di.connector, di.port_rate, di.supported_rates_json, di.interface_spec_code, di.port_role
		FROM project_links l
		JOIN project_devices sd ON l.src_device_id = sd.id
		JOIN device_interfaces si ON l.src_interface_id = si.id
		JOIN project_devices dd ON l.dst_device_id = dd.id
		JOIN device_interfaces di ON l.dst_interface_id = di.id
	`
	if extraWhere != "" {
		q += " WHERE " + extraWhere
	}
	q += " ORDER BY sd.region ASC, sd.room ASC, sd.hostname ASC, si.port_index ASC, l.created_at ASC"

	rows, err := pdb.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var links []model.ProjectLink
	for rows.Next() {
		var l model.ProjectLink
		var cableLen sql.NullFloat64
		var suStart, duStart sql.NullInt64
		var suHeight, duHeight int
		var srcSuppJSON, dstSuppJSON, tagsJSON string
		if err := rows.Scan(
			&l.ID, &l.SrcDeviceID, &l.SrcInterfaceID, &l.DstDeviceID, &l.DstInterfaceID,
			&l.PartCategory, &l.SrcOpticType, &l.DstOpticType, &l.FiberType, &cableLen,
			&l.LinkGroup, &l.LinkUsage, &l.SpaceType, &l.IsCrossRoom, &l.IsCrossCabinet,
			&l.Remark, &tagsJSON, &l.CreatedAt, &l.UpdatedAt,
			&l.SrcHostname, &l.SrcModel, &l.SrcRegion, &l.SrcRoom, &l.SrcCabinet, &suStart, &suHeight,
			&l.SrcPortName, &l.SrcConnector, &l.SrcPortRate, &srcSuppJSON, &l.SrcInterfaceSpecCode, &l.SrcPortRole,
			&l.DstHostname, &l.DstModel, &l.DstRegion, &l.DstRoom, &l.DstCabinet, &duStart, &duHeight,
			&l.DstPortName, &l.DstConnector, &l.DstPortRate, &dstSuppJSON, &l.DstInterfaceSpecCode, &l.DstPortRole,
		); err != nil {
			return nil, err
		}
		l.Tags, err = model.DecodeLinkTagsJSON(tagsJSON)
		if err != nil {
			return nil, fmt.Errorf("连线 [%s] 标签损坏: %w", l.ID, err)
		}
		l.SrcSupportedRates, err = model.DecodeSupportedRatesJSON(srcSuppJSON)
		if err != nil {
			return nil, fmt.Errorf("接口 [%s:%s] 能力损坏: %w", l.SrcHostname, l.SrcPortName, err)
		}
		l.DstSupportedRates, err = model.DecodeSupportedRatesJSON(dstSuppJSON)
		if err != nil {
			return nil, fmt.Errorf("接口 [%s:%s] 能力损坏: %w", l.DstHostname, l.DstPortName, err)
		}
		if err := model.ValidateStoredPortRates(l.SrcPortRate, l.SrcSupportedRates); err != nil {
			return nil, fmt.Errorf("接口 [%s:%s]: %w", l.SrcHostname, l.SrcPortName, err)
		}
		if err := model.ValidateStoredPortRates(l.DstPortRate, l.DstSupportedRates); err != nil {
			return nil, fmt.Errorf("接口 [%s:%s]: %w", l.DstHostname, l.DstPortName, err)
		}
		if cableLen.Valid {
			v := cableLen.Float64
			l.CableLength = &v
		}
		if suStart.Valid {
			v := int(suStart.Int64)
			l.SrcUText = model.FormatURange(&v, suHeight)
		}
		if duStart.Valid {
			v := int(duStart.Int64)
			l.DstUText = model.FormatURange(&v, duHeight)
		}
		// Keep derived space properties consistent at read time too
		l.SpaceType, l.IsCrossRoom, l.IsCrossCabinet = ComputeSpaceClassification(
			l.SrcRegion, l.SrcRoom, l.SrcCabinet, l.DstRegion, l.DstRoom, l.DstCabinet,
		)
		l.MediaWarning = DetectMediaWarning(l.SpaceType, l.PartCategory, l.SrcOpticType, l.DstOpticType, l.FiberType)
		links = append(links, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	confirmationRows, err := pdb.Query(`SELECT link_id, payload_json FROM link_media_confirmations`)
	if err != nil {
		if strings.Contains(err.Error(), "no such table: link_media_confirmations") {
			return links, nil
		}
		return nil, err
	}
	defer confirmationRows.Close()
	linkIndex := make(map[string]int, len(links))
	for i := range links {
		linkIndex[links[i].ID] = i
	}
	for confirmationRows.Next() {
		var id, raw string
		if err := confirmationRows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		i, ok := linkIndex[id]
		if !ok {
			continue
		}
		var confirmation model.LinkMediaConfirmation
		if err := json.Unmarshal([]byte(raw), &confirmation); err != nil {
			return nil, fmt.Errorf("连线 [%s] 人工确认证据损坏: %w", id, err)
		}
		if confirmation.Version != 1 || len(confirmation.Fingerprint) != 64 || len(confirmation.Errors) == 0 || confirmation.ConfirmedAt == "" {
			return nil, fmt.Errorf("连线 [%s] 人工确认证据结构无效", id)
		}
		links[i].MediaConfirmation = &confirmation
	}
	if err := confirmationRows.Err(); err != nil {
		return nil, err
	}
	return links, nil
}

// CreateLinks atomically creates one or multiple physical port-to-port links.
// cable_length is NEVER defaulted—it remains NULL unless explicitly passed by the user.
func (s *LinkService) CreateLinks(projectID string, inputs []CreateLinkInput) ([]model.ProjectLink, error) {
	if len(inputs) == 0 {
		return nil, fmt.Errorf("请至少提交一条连线配置")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	var opticMap map[string]model.OpticModuleDict
	var fiberMap map[string]model.FiberTypeDict
	if s.devCenter != nil {
		var dictErr error
		opticMap, fiberMap, dictErr = s.devCenter.GetMediaDicts()
		if dictErr != nil {
			return nil, fmt.Errorf("读取光模块/光纤字典失败，已中止连线校验: %w", dictErr)
		}
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	scope, err := LoadProjectCatalogScopeWithDevCenter(tx, s.devCenter)
	if err != nil {
		return nil, err
	}

	var createdIDs []any
	var placeholders []string
	rateWarnByID := make(map[string]string)
	now := time.Now().Format("2006-01-02 15:04:05")

	for idx, in := range inputs {
		if in.SrcInterfaceID == "" || in.DstInterfaceID == "" {
			return nil, fmt.Errorf("第 %d 条连线未选择源端口或目的端口", idx+1)
		}
		if in.SrcInterfaceID == in.DstInterfaceID {
			return nil, fmt.Errorf("源端口与目的端口不能为同一个接口")
		}
		if in.CableLength != nil && !isFinitePositive(*in.CableLength) {
			return nil, fmt.Errorf("线缆长度必须大于 0 米（留空则暂不设置）")
		}

		srcInfo, err := inspectInterfaceTx(tx, in.SrcInterfaceID)
		if err != nil {
			return nil, err
		}
		dstInfo, err := inspectInterfaceTx(tx, in.DstInterfaceID)
		if err != nil {
			return nil, err
		}
		if (in.SrcDeviceID != "" && in.SrcDeviceID != srcInfo.devID) || (in.DstDeviceID != "" && in.DstDeviceID != dstInfo.devID) {
			return nil, fmt.Errorf("设备 ID 与接口实际归属不一致")
		}
		if srcInfo.occupiedBy != "" {
			return nil, fmt.Errorf("源端接口 [%s : %s] 已被其他连线占用", srcInfo.hostname, srcInfo.portName)
		}
		if dstInfo.occupiedBy != "" {
			return nil, fmt.Errorf("目的端接口 [%s : %s] 已被其他连线占用", dstInfo.hostname, dstInfo.portName)
		}

		effSrcRate, effDstRate, targetSrcRate, targetDstRate, rateWarn, rateErr := NegotiatePortRates(
			srcInfo.hostname, srcInfo.portName, srcInfo.portRate, srcInfo.supportedRates,
			dstInfo.hostname, dstInfo.portName, dstInfo.portRate, dstInfo.supportedRates,
		)
		if rateErr != "" {
			return nil, fmt.Errorf("第 %d 条连线速率校验失败：%s", idx+1, rateErr)
		}
		if rateWarn != "" {
			logger.Info("link_svc", "CreateLinks rate negotiation notice proj=%s: %s", projectID, rateWarn)
		}
		if targetSrcRate != "" {
			if _, err := tx.Exec(`UPDATE device_interfaces SET port_rate = ? WHERE id = ?`, targetSrcRate, in.SrcInterfaceID); err != nil {
				return nil, err
			}
		}
		if targetDstRate != "" {
			if _, err := tx.Exec(`UPDATE device_interfaces SET port_rate = ? WHERE id = ?`, targetDstRate, in.DstInterfaceID); err != nil {
				return nil, err
			}
		}

		partCat, srcOptic, dstOptic, fiber := normalizeLinkParts(in.PartCategory, in.SrcOpticType, in.DstOpticType, in.FiberType)
		usage := normalizeLinkUsage(in.LinkUsage)
		sp, cr, cc := ComputeSpaceClassification(srcInfo.region, srcInfo.room, srcInfo.cabinet, dstInfo.region, dstInfo.room, dstInfo.cabinet)
		if err := scope.ValidateLinkMediaAllowed(partCat, srcOptic, dstOptic, fiber, opticMap, fiberMap); err != nil {
			return nil, fmt.Errorf("第 %d 条连线受项目选型限制：%w", idx+1, err)
		}

		remark := strings.TrimSpace(in.Remark)
		tags, err := model.NormalizeLinkTags(in.Tags)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条连线标签无效：%w", idx+1, err)
		}
		tagsJSON, err := json.Marshal(tags)
		if err != nil {
			return nil, err
		}
		mediaCtx := LinkMediaContext{
			SrcHostname:          srcInfo.hostname,
			SrcPortName:          srcInfo.portName,
			SrcConnector:         srcInfo.connector,
			SrcPortRate:          effSrcRate,
			SrcSupportedRates:    srcInfo.supportedRates,
			SrcPortRole:          srcInfo.portRole,
			SrcInterfaceSpecCode: srcInfo.specCode,
			DstHostname:          dstInfo.hostname,
			DstPortName:          dstInfo.portName,
			DstConnector:         dstInfo.connector,
			DstPortRate:          effDstRate,
			DstSupportedRates:    dstInfo.supportedRates,
			DstPortRole:          dstInfo.portRole,
			DstInterfaceSpecCode: dstInfo.specCode,
			PartCategory:         partCat,
			SrcOpticType:         srcOptic,
			DstOpticType:         dstOptic,
			FiberType:            fiber,
			SpaceType:            sp,
		}
		valRes := ValidateLinkMedia(mediaCtx, opticMap, fiberMap)
		if len(valRes.Errors) > 0 {
			if !in.ForceOverride {
				return nil, fmt.Errorf("第 %d 条连线介质/模块校验不通过：%s", idx+1, strings.Join(valRes.Errors, "；"))
			}
		}

		linkID := "lnk_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
		_, err = tx.Exec(`
			INSERT INTO project_links (
				id, src_device_id, src_interface_id, dst_device_id, dst_interface_id,
				part_category, src_optic_type, dst_optic_type, fiber_type, cable_length,
				link_group, link_usage, space_type, is_cross_room, is_cross_cabinet,
				remark, tags_json, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, linkID, srcInfo.devID, in.SrcInterfaceID, dstInfo.devID, in.DstInterfaceID,
			partCat, srcOptic, dstOptic, fiber, in.CableLength,
			strings.TrimSpace(in.LinkGroup), usage, sp, cr, cc,
			remark, string(tagsJSON), now, now)
		if err != nil {
			return nil, fmt.Errorf("保存连线失败: %w", err)
		}

		if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = ? WHERE id IN (?, ?)`,
			linkID, in.SrcInterfaceID, in.DstInterfaceID); err != nil {
			return nil, err
		}

		if len(valRes.Errors) > 0 {
			mediaLink := model.ProjectLink{ID: linkID, SrcDeviceID: srcInfo.devID, SrcInterfaceID: in.SrcInterfaceID, DstDeviceID: dstInfo.devID, DstInterfaceID: in.DstInterfaceID}
			confirmation, err := NewLinkMediaConfirmation(mediaLink, mediaCtx, valRes, opticMap, fiberMap)
			if err != nil {
				return nil, err
			}
			if err := StoreLinkMediaConfirmationTx(tx, linkID, confirmation); err != nil {
				return nil, err
			}
		}
		createdIDs = append(createdIDs, linkID)
		placeholders = append(placeholders, "?")
		if rateWarn != "" {
			rateWarnByID[linkID] = rateWarn
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("link_svc", "Created %d physical links in proj=%s", len(createdIDs), projectID)
	createdLinks, err := queryEnrichedLinks(pdb, fmt.Sprintf("l.id IN (%s)", strings.Join(placeholders, ",")), createdIDs)
	if err != nil {
		return nil, err
	}
	for i := range createdLinks {
		if rw := rateWarnByID[createdLinks[i].ID]; rw != "" {
			if createdLinks[i].MediaWarning != "" {
				createdLinks[i].MediaWarning += "；"
			}
			createdLinks[i].MediaWarning += rw
		}
	}
	return createdLinks, nil
}

// UpdateLink updates a single physical link (including optional port re-assignment, optics, cable_length, group, usage).
func (s *LinkService) UpdateLink(projectID, linkID string, in CreateLinkInput) (*model.ProjectLink, error) {
	if in.CableLength != nil && !isFinitePositive(*in.CableLength) {
		return nil, fmt.Errorf("线缆长度必须大于 0 米（留空则清除长度）")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	var opticMap map[string]model.OpticModuleDict
	var fiberMap map[string]model.FiberTypeDict
	if s.devCenter != nil {
		var dictErr error
		opticMap, fiberMap, dictErr = s.devCenter.GetMediaDicts()
		if dictErr != nil {
			return nil, fmt.Errorf("读取光模块/光纤字典失败，已中止连线校验: %w", dictErr)
		}
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	scope, err := LoadProjectCatalogScopeWithDevCenter(tx, s.devCenter)
	if err != nil {
		return nil, err
	}

	var oldSrcIf, oldDstIf, oldPartCat, oldSrcOpt, oldDstOpt, oldFiber, oldRemark, oldGroup, oldUsage string
	var oldLength sql.NullFloat64
	var oldTagsJSON string
	err = tx.QueryRow(`SELECT src_interface_id, dst_interface_id, part_category, src_optic_type, dst_optic_type, fiber_type, remark, link_group, link_usage, cable_length, tags_json FROM project_links WHERE id = ?`, linkID).
		Scan(&oldSrcIf, &oldDstIf, &oldPartCat, &oldSrcOpt, &oldDstOpt, &oldFiber, &oldRemark, &oldGroup, &oldUsage, &oldLength, &oldTagsJSON)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("连线不存在")
	}
	if err != nil {
		return nil, err
	}

	if in.CableLength == nil && !in.providedFields["cable_length"] && oldLength.Valid {
		in.CableLength = &oldLength.Float64
	}
	if in.providedFields != nil {
		preserveOmitted := func(field string, value *string, stored string) {
			if !in.providedFields[field] {
				*value = stored
			}
		}
		preserveOmitted("part_category", &in.PartCategory, oldPartCat)
		preserveOmitted("src_optic_type", &in.SrcOpticType, oldSrcOpt)
		preserveOmitted("dst_optic_type", &in.DstOpticType, oldDstOpt)
		preserveOmitted("fiber_type", &in.FiberType, oldFiber)
		preserveOmitted("link_group", &in.LinkGroup, oldGroup)
		preserveOmitted("link_usage", &in.LinkUsage, oldUsage)
		preserveOmitted("remark", &in.Remark, oldRemark)
	}

	oldTags, err := model.DecodeLinkTagsJSON(oldTagsJSON)
	if err != nil {
		return nil, fmt.Errorf("连线标签数据损坏: %w", err)
	}
	updatedTags := oldTags
	if in.providedFields == nil || in.providedFields["tags"] {
		updatedTags, err = model.NormalizeLinkTags(in.Tags)
		if err != nil {
			return nil, err
		}
	}
	tagsJSON, err := json.Marshal(updatedTags)
	if err != nil {
		return nil, err
	}

	newSrcIf := strings.TrimSpace(in.SrcInterfaceID)
	if newSrcIf == "" {
		newSrcIf = oldSrcIf
	}
	newDstIf := strings.TrimSpace(in.DstInterfaceID)
	if newDstIf == "" {
		newDstIf = oldDstIf
	}
	if newSrcIf == newDstIf {
		return nil, fmt.Errorf("源端口与目的端口不能相同")
	}

	srcInfo, err := inspectInterfaceTx(tx, newSrcIf)
	if err != nil {
		return nil, err
	}
	dstInfo, err := inspectInterfaceTx(tx, newDstIf)
	if err != nil {
		return nil, err
	}
	if (in.SrcDeviceID != "" && in.SrcDeviceID != srcInfo.devID) || (in.DstDeviceID != "" && in.DstDeviceID != dstInfo.devID) {
		return nil, fmt.Errorf("设备 ID 与接口实际归属不一致")
	}
	if srcInfo.occupiedBy != "" && srcInfo.occupiedBy != linkID {
		return nil, fmt.Errorf("源端接口 [%s : %s] 已被其他连线占用", srcInfo.hostname, srcInfo.portName)
	}
	if dstInfo.occupiedBy != "" && dstInfo.occupiedBy != linkID {
		return nil, fmt.Errorf("目的端接口 [%s : %s] 已被其他连线占用", dstInfo.hostname, dstInfo.portName)
	}

	effSrcRate, effDstRate, targetSrcRate, targetDstRate, rateWarn, rateErr := NegotiatePortRates(
		srcInfo.hostname, srcInfo.portName, srcInfo.portRate, srcInfo.supportedRates,
		dstInfo.hostname, dstInfo.portName, dstInfo.portRate, dstInfo.supportedRates,
	)
	if rateErr != "" {
		return nil, fmt.Errorf("速率校验失败：%s", rateErr)
	}
	if rateWarn != "" {
		logger.Info("link_svc", "UpdateLink rate negotiation notice proj=%s link=%s: %s", projectID, linkID, rateWarn)
	}

	// Free old interfaces first if changed
	if oldSrcIf != newSrcIf || oldDstIf != newDstIf {
		if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = NULL WHERE occupied_link_id = ?`, linkID); err != nil {
			return nil, err
		}
	}

	partCat, srcOptic, dstOptic, fiber := normalizeLinkParts(in.PartCategory, in.SrcOpticType, in.DstOpticType, in.FiberType)
	usage := normalizeLinkUsage(in.LinkUsage)
	sp, cr, cc := ComputeSpaceClassification(srcInfo.region, srcInfo.room, srcInfo.cabinet, dstInfo.region, dstInfo.room, dstInfo.cabinet)
	remark := strings.TrimSpace(in.Remark)

	mediaChanged := oldPartCat != partCat || oldSrcOpt != srcOptic || oldDstOpt != dstOptic || oldFiber != fiber
	if mediaChanged {
		if err := scope.ValidateLinkMediaAllowed(partCat, srcOptic, dstOptic, fiber, opticMap, fiberMap); err != nil {
			return nil, fmt.Errorf("受项目选型限制：%w", err)
		}
	}

	mediaCtx := LinkMediaContext{
		SrcHostname:          srcInfo.hostname,
		SrcPortName:          srcInfo.portName,
		SrcConnector:         srcInfo.connector,
		SrcPortRate:          effSrcRate,
		SrcSupportedRates:    srcInfo.supportedRates,
		SrcPortRole:          srcInfo.portRole,
		SrcInterfaceSpecCode: srcInfo.specCode,
		DstHostname:          dstInfo.hostname,
		DstPortName:          dstInfo.portName,
		DstConnector:         dstInfo.connector,
		DstPortRate:          effDstRate,
		DstSupportedRates:    dstInfo.supportedRates,
		DstPortRole:          dstInfo.portRole,
		DstInterfaceSpecCode: dstInfo.specCode,
		PartCategory:         partCat,
		SrcOpticType:         srcOptic,
		DstOpticType:         dstOptic,
		FiberType:            fiber,
		SpaceType:            sp,
	}
	valRes := ValidateLinkMedia(mediaCtx, opticMap, fiberMap)
	mediaLink := model.ProjectLink{ID: linkID, SrcDeviceID: srcInfo.devID, SrcInterfaceID: newSrcIf, DstDeviceID: dstInfo.devID, DstInterfaceID: newDstIf}
	var confirmation *model.LinkMediaConfirmation
	if len(valRes.Errors) > 0 {
		if in.ForceOverride {
			confirmation, err = NewLinkMediaConfirmation(mediaLink, mediaCtx, valRes, opticMap, fiberMap)
			if err != nil {
				return nil, err
			}
		} else {
			confirmation, err = LoadLinkMediaConfirmation(tx, linkID)
			if err != nil {
				return nil, err
			}
			confirmed, err := MatchesLinkMediaConfirmation(confirmation, mediaLink, mediaCtx, valRes, opticMap, fiberMap)
			if err != nil {
				return nil, err
			}
			if !confirmed {
				return nil, fmt.Errorf("介质/模块校验不通过：%s", strings.Join(valRes.Errors, "；"))
			}
		}
	}

	if targetSrcRate != "" {
		if _, err := tx.Exec(`UPDATE device_interfaces SET port_rate = ? WHERE id = ?`, targetSrcRate, newSrcIf); err != nil {
			return nil, err
		}
	}
	if targetDstRate != "" {
		if _, err := tx.Exec(`UPDATE device_interfaces SET port_rate = ? WHERE id = ?`, targetDstRate, newDstIf); err != nil {
			return nil, err
		}
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	_, err = tx.Exec(`
		UPDATE project_links SET
			src_device_id=?, src_interface_id=?, dst_device_id=?, dst_interface_id=?,
			part_category=?, src_optic_type=?, dst_optic_type=?, fiber_type=?, cable_length=?,
			link_group=?, link_usage=?, space_type=?, is_cross_room=?, is_cross_cabinet=?,
			remark=?, tags_json=?, updated_at=?
		WHERE id=?
	`, srcInfo.devID, newSrcIf, dstInfo.devID, newDstIf,
		partCat, srcOptic, dstOptic, fiber, in.CableLength,
		strings.TrimSpace(in.LinkGroup), usage, sp, cr, cc,
		remark, string(tagsJSON), now, linkID)
	if err != nil {
		return nil, err
	}

	if err := StoreLinkMediaConfirmationTx(tx, linkID, confirmation); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = ? WHERE id IN (?, ?)`,
		linkID, newSrcIf, newDstIf); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	res, err := queryEnrichedLinks(pdb, "l.id = ?", []any{linkID})
	if err != nil || len(res) == 0 {
		return nil, fmt.Errorf("读取更新后的连线失败")
	}
	// Surface the rate negotiation notice to the caller exactly like CreateLinks does
	// (media_warning is the UI's channel for non-blocking negotiation hints).
	if rateWarn != "" {
		if res[0].MediaWarning != "" {
			res[0].MediaWarning += "；"
		}
		res[0].MediaWarning += rateWarn
	}
	return &res[0], nil
}

// DeleteLink snapshots a physical link to recycle_bin_items, deletes it, and frees both endpoints' interfaces.
func (s *LinkService) DeleteLink(projectID, linkID string) error {
	_, err := s.deleteLinkInternal(projectID, linkID, false)
	return err
}

// DeleteLinkDetailed snapshots a physical link to recycle_bin_items, deletes it, and returns recycle metadata for undo toast.
func (s *LinkService) DeleteLinkDetailed(projectID, linkID string) (*model.DeleteLinkResult, error) {
	return s.deleteLinkInternal(projectID, linkID, true)
}

func (s *LinkService) deleteLinkInternal(projectID, linkID string, requireExists bool) (*model.DeleteLinkResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	recID, summary, err := SnapshotLinkToRecycleBinDetailTx(tx, linkID, "")
	if err != nil {
		return nil, fmt.Errorf("保存连线回收站快照失败: %w", err)
	}
	if requireExists && recID == "" {
		return nil, fmt.Errorf("连线不存在或已被删除")
	}
	if _, err := tx.Exec(`UPDATE device_interfaces SET occupied_link_id = NULL WHERE occupied_link_id = ?`, linkID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM project_links WHERE id = ?`, linkID); err != nil {
		return nil, err
	}
	if err := PruneRecycleBinTx(tx, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("link_svc", "Deleted link proj=%s id=%s recycle_id=%s", projectID, linkID, recID)
	return &model.DeleteLinkResult{
		Deleted:   true,
		RecycleID: recID,
		Summary:   summary,
	}, nil
}

// PreviewBatchDeleteLinks summarizes how many links and ports will be released by a batch link deletion.
func (s *LinkService) PreviewBatchDeleteLinks(projectID string, linkIDs []string) (*model.BatchDeleteLinksPreview, error) {
	cleanIDs := dedupNonEmptyIDs(linkIDs)
	if len(cleanIDs) == 0 {
		return &model.BatchDeleteLinksPreview{}, nil
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	placeholders := strings.TrimRight(strings.Repeat("?,", len(cleanIDs)), ",")
	args := make([]any, len(cleanIDs))
	for i, id := range cleanIDs {
		args[i] = id
	}
	rows, err := pdb.Query(fmt.Sprintf(`SELECT id, src_device_id, dst_device_id FROM project_links WHERE id IN (%s)`, placeholders), args...)
	if err != nil {
		return nil, err
	}
	linkCount := 0
	devSet := make(map[string]bool)
	for rows.Next() {
		var lid, srcID, dstID string
		if scanErr := rows.Scan(&lid, &srcID, &dstID); scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		linkCount++
		if srcID != "" {
			devSet[srcID] = true
		}
		if dstID != "" {
			devSet[dstID] = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	return &model.BatchDeleteLinksPreview{
		LinkCount:           linkCount,
		FreedPortCount:      linkCount * 2,
		AffectedDeviceCount: len(devSet),
	}, nil
}

// BatchDeleteLinks atomically snapshots selected links under one batch_id, releases all attached ports, and deletes the links.
func (s *LinkService) BatchDeleteLinks(projectID string, linkIDs []string) (*model.BatchDeleteLinksResult, error) {
	cleanIDs := dedupNonEmptyIDs(linkIDs)
	if len(cleanIDs) == 0 {
		return nil, fmt.Errorf("请至少选择 1 条要删除的连线")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	placeholders := strings.TrimRight(strings.Repeat("?,", len(cleanIDs)), ",")
	args := make([]any, len(cleanIDs))
	for i, id := range cleanIDs {
		args[i] = id
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(fmt.Sprintf(`SELECT id FROM project_links WHERE id IN (%s)`, placeholders), args...)
	if err != nil {
		return nil, err
	}
	var validIDs []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		validIDs = append(validIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	if len(validIDs) == 0 {
		return nil, fmt.Errorf("所选连线不存在或已被删除")
	}

	batchID := "batch_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	for _, id := range validIDs {
		if err := SnapshotLinkToRecycleBinWithBatchTx(tx, id, batchID); err != nil {
			return nil, fmt.Errorf("保存连线批量回收站快照失败: %w", err)
		}
	}

	vp := strings.TrimRight(strings.Repeat("?,", len(validIDs)), ",")
	vArgs := make([]any, len(validIDs))
	for i, id := range validIDs {
		vArgs[i] = id
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE device_interfaces SET occupied_link_id = NULL WHERE occupied_link_id IN (%s)`, vp), vArgs...); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`DELETE FROM project_links WHERE id IN (%s)`, vp), vArgs...); err != nil {
		return nil, err
	}
	if err := PruneRecycleBinTx(tx, batchID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("已批量删除 %d 条物理连线，释放 %d 个端口", len(validIDs), len(validIDs)*2)
	logger.Info("link_svc", "Batch deleted links proj=%s count=%d batch=%s", projectID, len(validIDs), batchID)
	return &model.BatchDeleteLinksResult{
		DeletedLinkCount: len(validIDs),
		BatchID:          batchID,
		Summary:          summary,
	}, nil
}

// ErrBatchPreviewConflict means the preview dependencies changed before apply.
var ErrBatchPreviewConflict = errors.New("批量预览已失效，请重新预览")

// PreviewBatchLength retains the legacy Go API; HTTP callers use PreviewBatchLengthWithToken.
func (s *LinkService) PreviewBatchLength(projectID string, filter model.BatchLengthFilter) ([]model.ProjectLink, error) {
	links, _, err := s.PreviewBatchLengthWithToken(projectID, filter)
	return links, err
}

// PreviewBatchLengthWithToken binds the filter and complete target/dependency content in one snapshot.
func (s *LinkService) PreviewBatchLengthWithToken(projectID string, filter model.BatchLengthFilter) ([]model.ProjectLink, string, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, "", err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = tx.Rollback() }()
	all, err := queryEnrichedLinks(tx, "", nil)
	if err != nil {
		return nil, "", err
	}
	token, err := batchPreviewDigest(tx, projectID, filter, all)
	if err != nil {
		return nil, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", err
	}
	return filterLinksForBatchLength(all, filter), token, nil
}

// batchPreviewDigest includes every link and endpoint dependency: excluded links may enter
// the result when their location, usage, length, or media changes. It never trusts timestamps.
func batchPreviewDigest(tx *sql.Tx, projectID string, filter model.BatchLengthFilter, all []model.ProjectLink) (string, error) {
	filter.PreviewToken = ""
	filter.TargetLength = nil // The preview describes the selection, independent of the chosen patch.
	filter.LinkIDs = dedupNonEmptyIDs(filter.LinkIDs)
	sort.Strings(filter.LinkIDs)
	ordered := append([]model.ProjectLink(nil), all...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	// Raw SQL rows retain fields absent from ProjectLink (roles, spec codes, slot, U values, occupancy).
	var dependencies [][]any
	for _, query := range []string{
		`SELECT id, src_device_id, src_interface_id, dst_device_id, dst_interface_id, part_category, src_optic_type, dst_optic_type, fiber_type, cable_length, link_group, link_usage, remark, tags_json FROM project_links ORDER BY id`,
		`SELECT id, device_id, port_name, port_rate, supported_rates_json, connector, interface_spec_code, port_role, slot_no, port_index, occupied_link_id FROM device_interfaces WHERE device_id IN (SELECT src_device_id FROM project_links UNION SELECT dst_device_id FROM project_links) ORDER BY id`,
		`SELECT id, hostname, model, region, room, cabinet, u_start, u_height FROM project_devices WHERE id IN (SELECT src_device_id FROM project_links UNION SELECT dst_device_id FROM project_links) ORDER BY id`,
	} {
		rows, err := tx.Query(query)
		if err != nil {
			return "", err
		}
		columns, err := rows.Columns()
		if err != nil {
			_ = rows.Close()
			return "", err
		}
		dependencies = append(dependencies, []any{query, columns})
		for rows.Next() {
			values := make([]any, len(columns))
			dest := make([]any, len(columns))
			for i := range values {
				dest[i] = &values[i]
			}
			if err := rows.Scan(dest...); err != nil {
				_ = rows.Close()
				return "", err
			}
			for i, value := range values {
				if data, ok := value.([]byte); ok {
					values[i] = string(data)
				}
			}
			dependencies = append(dependencies, values)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return "", err
		}
		if err := rows.Close(); err != nil {
			return "", err
		}
	}
	payload, err := json.Marshal(struct {
		Version      int
		ProjectID    string
		Filter       model.BatchLengthFilter
		Links        []model.ProjectLink
		Dependencies [][]any
	}{1, projectID, filter, ordered, dependencies})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func verifyBatchPreviewTx(tx *sql.Tx, projectID string, filter model.BatchLengthFilter, all []model.ProjectLink) error {
	if filter.PreviewToken == "" {
		return nil
	} // Compatibility for existing internal Go callers.
	token, err := batchPreviewDigest(tx, projectID, filter, all)
	if err != nil {
		return err
	}
	if token != filter.PreviewToken {
		return ErrBatchPreviewConflict
	}
	return nil
}

// ApplyBatchLength updates cable_length for all links matching the filter criteria in one transaction.
func (s *LinkService) ApplyBatchLength(projectID string, filter model.BatchLengthFilter) (int, error) {
	if filter.TargetLength != nil && !isFinitePositive(*filter.TargetLength) {
		return 0, fmt.Errorf("目标线缆长度必须大于 0 米（若需清空长度请传空值）")
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return 0, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	all, err := queryEnrichedLinks(tx, "", nil)
	if err != nil {
		return 0, err
	}
	if err := verifyBatchPreviewTx(tx, projectID, filter, all); err != nil {
		return 0, err
	}
	matched := filterLinksForBatchLength(all, filter)
	if len(matched) == 0 {
		return 0, nil
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	stmt, err := tx.Prepare(`UPDATE project_links SET cable_length = ?, updated_at = ? WHERE id = ?`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	for _, l := range matched {
		res, err := stmt.Exec(filter.TargetLength, now, l.ID)
		if err != nil {
			return 0, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return 0, fmt.Errorf("连线 [%s] 长度更新未完成，已取消批量更新", l.ID)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}

	logger.Info("link_svc", "Batch updated cable_length proj=%s dimension=%s count=%d", projectID, filter.Dimension, len(matched))
	return len(matched), nil
}

var validBatchLinkUsages = map[string]bool{
	"normal": true, "peer-link": true, "dad": true, "stack-link": true, "mgmt": true, "console": true,
}

func normalizeBatchLinkUsage(raw string) (string, error) {
	usage := strings.ToLower(strings.TrimSpace(raw))
	if !validBatchLinkUsages[usage] {
		return "", fmt.Errorf("不支持的链路用途 %q（仅支持 normal、peer-link、dad、stack-link、mgmt、console）", raw)
	}
	return usage, nil
}

// BatchUpdateLinkAttributes directly edits usage, group, remark, tags and/or media parts for the
// explicitly selected links in one atomic transaction. cable_length is never part of this path.
// Omitted fields are preserved; pointers make "present but empty" clear link_group / remark.
// Unknown link IDs are ignored and the affected count only covers updated existing links.
func (s *LinkService) BatchUpdateLinkAttributes(projectID string, req model.BatchUpdateLinkAttributesRequest) (int, []string, error) {
	linkIDs := dedupNonEmptyIDs(req.LinkIDs)
	if len(linkIDs) == 0 {
		return 0, []string{}, fmt.Errorf("请选择要修改的连线")
	}
	hasUsage := req.LinkUsage != nil
	hasGroup := req.LinkGroup != nil
	hasRemark := req.Remark != nil
	tagOp := strings.TrimSpace(req.TagOp)
	hasTags := tagOp != ""
	if !hasUsage && !hasGroup && !hasRemark && !hasTags && !req.UpdateMedia {
		return 0, []string{}, fmt.Errorf("请至少勾选一项要批量修改的属性")
	}

	update := model.BatchLinkUpdateRequest{
		BatchLengthFilter:  model.BatchLengthFilter{Dimension: "link_ids", LinkIDs: linkIDs},
		UpdateUsage:        hasUsage,
		UpdateGroup:        hasGroup,
		UpdateRemark:       hasRemark,
		UpdateMedia:        req.UpdateMedia,
		TargetPartCategory: req.PartCategory,
		TargetSrcOptic:     req.SrcOpticType,
		TargetDstOptic:     req.DstOpticType,
		TargetFiberType:    req.FiberType,
		ForceOverride:      req.ForceOverride,
		UpdateTags:         hasTags,
		TagOp:              tagOp,
	}
	if hasUsage {
		usage, err := normalizeBatchLinkUsage(*req.LinkUsage)
		if err != nil {
			return 0, []string{}, err
		}
		update.TargetUsage = usage
	}
	if hasGroup {
		update.TargetGroup = strings.TrimSpace(*req.LinkGroup)
	}
	if hasRemark {
		update.TargetRemark = strings.TrimSpace(*req.Remark)
	}
	if hasTags {
		switch tagOp {
		case "append", "remove":
			clean, err := model.NormalizeLinkTags(req.Tags)
			if err != nil {
				return 0, []string{}, err
			}
			if len(clean) == 0 {
				return 0, []string{}, fmt.Errorf("%s链路标签时至少需要提供一个有效标签", map[string]string{"append": "追加", "remove": "移除"}[tagOp])
			}
			update.Tags = clean
		case "replace":
			clean, err := model.NormalizeLinkTags(req.Tags)
			if err != nil {
				return 0, []string{}, err
			}
			update.Tags = clean
		default:
			return 0, []string{}, fmt.Errorf("链路标签批量操作仅支持 append、remove 或 replace")
		}
	}
	return s.ApplyBatchLinkUpdate(projectID, update)
}

// ApplyBatchLinkUpdate updates length, usage, link_group, remark, and/or media parts across filtered links with B1 validation (C3).
func (s *LinkService) ApplyBatchLinkUpdate(projectID string, req model.BatchLinkUpdateRequest) (int, []string, error) {
	if req.UpdateUsage {
		usage, err := normalizeBatchLinkUsage(req.TargetUsage)
		if err != nil {
			return 0, nil, err
		}
		req.TargetUsage = usage
	}
	if req.UpdateLength && req.TargetLength != nil && !isFinitePositive(*req.TargetLength) {
		return 0, nil, fmt.Errorf("目标线缆长度必须大于 0 米（若需清空长度请传空值）")
	}
	if !req.UpdateLength && !req.UpdateUsage && !req.UpdateGroup && !req.UpdateRemark && !req.UpdateMedia && !req.UpdateTags {
		return 0, nil, fmt.Errorf("请至少勾选一项要批量修改的属性")
	}
	if req.UpdateTags {
		req.TagOp = strings.TrimSpace(req.TagOp)
		if req.TagOp != "append" && req.TagOp != "remove" && req.TagOp != "replace" {
			return 0, nil, fmt.Errorf("链路标签批量操作仅支持 append、remove 或 replace")
		}
		clean, err := model.NormalizeLinkTags(req.Tags)
		if err != nil {
			return 0, nil, err
		}
		if req.TagOp != "replace" && len(clean) == 0 {
			return 0, nil, fmt.Errorf("追加或移除链路标签时至少需要提供一个有效标签")
		}
		req.Tags = clean
	}

	var opticMap map[string]model.OpticModuleDict
	var fiberMap map[string]model.FiberTypeDict
	if req.UpdateMedia && s.devCenter != nil {
		var dictErr error
		opticMap, fiberMap, dictErr = s.devCenter.GetMediaDicts()
		if dictErr != nil {
			return 0, nil, fmt.Errorf("读取光模块/光纤字典失败，已中止批量校验: %w", dictErr)
		}
	}

	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return 0, nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var scope *ProjectCatalogScope
	if req.UpdateMedia {
		scope, err = LoadProjectCatalogScopeWithDevCenter(tx, s.devCenter)
		if err != nil {
			return 0, nil, err
		}
	}

	all, err := queryEnrichedLinks(tx, "", nil)
	if err != nil {
		return 0, nil, err
	}
	if err := verifyBatchPreviewTx(tx, projectID, req.BatchLengthFilter, all); err != nil {
		return 0, nil, err
	}
	matched := filterLinksForBatchLength(all, req.BatchLengthFilter)
	if len(matched) == 0 {
		return 0, []string{}, nil
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	var warnings []string
	warnSet := make(map[string]bool)

	for _, l := range matched {
		cableLen := l.CableLength
		if req.UpdateLength {
			cableLen = req.TargetLength
		}
		usage := l.LinkUsage
		if req.UpdateUsage {
			usage = req.TargetUsage
		}
		group := l.LinkGroup
		if req.UpdateGroup {
			group = strings.TrimSpace(req.TargetGroup)
		}
		partCat, srcOpt, dstOpt, fiber := l.PartCategory, l.SrcOpticType, l.DstOpticType, l.FiberType
		remark := l.Remark
		if req.UpdateRemark {
			remark = strings.TrimSpace(req.TargetRemark)
		}
		tags := l.Tags
		if req.UpdateTags {
			tags, err = model.ApplyLinkTagOperation(l.Tags, req.TagOp, req.Tags)
			if err != nil {
				return 0, nil, err
			}
		}
		tagsJSON, err := json.Marshal(tags)
		if err != nil {
			return 0, nil, err
		}
		if req.UpdateMedia {
			catIn := strings.TrimSpace(req.TargetPartCategory)
			if catIn == "" {
				catIn = l.PartCategory
			}
			partCat, srcOpt, dstOpt, fiber = normalizeLinkParts(catIn, req.TargetSrcOptic, req.TargetDstOptic, req.TargetFiberType)
			if err := scope.ValidateLinkMediaAllowed(partCat, srcOpt, dstOpt, fiber, opticMap, fiberMap); err != nil {
				return 0, nil, fmt.Errorf("连线 [%s:%s ↔ %s:%s] 受项目选型限制：%w", l.SrcHostname, l.SrcPortName, l.DstHostname, l.DstPortName, err)
			}

			mediaCtx := LinkMediaContext{
				SrcHostname:          l.SrcHostname,
				SrcPortName:          l.SrcPortName,
				SrcConnector:         l.SrcConnector,
				SrcPortRate:          l.SrcPortRate,
				SrcSupportedRates:    l.SrcSupportedRates,
				SrcInterfaceSpecCode: l.SrcInterfaceSpecCode,
				SrcPortRole:          l.SrcPortRole,
				DstHostname:          l.DstHostname,
				DstPortName:          l.DstPortName,
				DstConnector:         l.DstConnector,
				DstPortRate:          l.DstPortRate,
				DstSupportedRates:    l.DstSupportedRates,
				DstInterfaceSpecCode: l.DstInterfaceSpecCode,
				DstPortRole:          l.DstPortRole,
				PartCategory:         partCat,
				SrcOpticType:         srcOpt,
				DstOpticType:         dstOpt,
				FiberType:            fiber,
				SpaceType:            l.SpaceType,
			}
			valRes := ValidateLinkMedia(mediaCtx, opticMap, fiberMap)
			var confirmation *model.LinkMediaConfirmation
			if len(valRes.Errors) > 0 {
				if req.ForceOverride {
					confirmation, err = NewLinkMediaConfirmation(l, mediaCtx, valRes, opticMap, fiberMap)
					if err != nil {
						return 0, nil, err
					}
				} else {
					confirmed, err := MatchesLinkMediaConfirmation(l.MediaConfirmation, l, mediaCtx, valRes, opticMap, fiberMap)
					if err != nil {
						return 0, nil, err
					}
					if !confirmed {
						return 0, nil, fmt.Errorf("连线 [%s:%s ↔ %s:%s] 介质校验不通过：%s", l.SrcHostname, l.SrcPortName, l.DstHostname, l.DstPortName, strings.Join(valRes.Errors, "；"))
					}
					confirmation = l.MediaConfirmation
				}
			}
			if err := StoreLinkMediaConfirmationTx(tx, l.ID, confirmation); err != nil {
				return 0, nil, err
			}
			for _, w := range valRes.Warnings {
				if !warnSet[w] {
					warnSet[w] = true
					warnings = append(warnings, w)
				}
			}
		}

		res, err := tx.Exec(`
			UPDATE project_links SET
				cable_length=?, link_usage=?, link_group=?, part_category=?,
				src_optic_type=?, dst_optic_type=?, fiber_type=?, remark=?, tags_json=?, updated_at=?
			WHERE id=?
		`, cableLen, usage, group, partCat, srcOpt, dstOpt, fiber, remark, string(tagsJSON), now, l.ID)
		if err != nil {
			return 0, nil, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return 0, nil, fmt.Errorf("连线 [%s] 更新未完成，已取消批量更新", l.ID)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	if warnings == nil {
		warnings = []string{}
	}
	logger.Info("link_svc", "Batch updated links proj=%s count=%d media=%v usage=%v group=%v remark=%v tags=%v",
		projectID, len(matched), req.UpdateMedia, req.UpdateUsage, req.UpdateGroup, req.UpdateRemark, req.UpdateTags)
	return len(matched), warnings, nil
}

func filterLinksForBatchLength(links []model.ProjectLink, f model.BatchLengthFilter) []model.ProjectLink {
	idSet := make(map[string]bool, len(f.LinkIDs))
	for _, id := range f.LinkIDs {
		idSet[id] = true
	}
	epA := strings.TrimSpace(f.EndpointA)
	epB := strings.TrimSpace(f.EndpointB)
	roomScope := strings.TrimSpace(f.RoomScope)
	matchesRoomScope := func(region, room string) bool {
		return strings.TrimSpace(room) == roomScope || formatRegionRoom(region, room) == roomScope
	}
	fiberFilter := strings.TrimSpace(f.FiberType)
	spaceFilter := strings.TrimSpace(f.SpaceType)
	usageFilter := strings.TrimSpace(f.UsageFilter)

	var out []model.ProjectLink
	for _, l := range links {
		if f.OnlyEmpty && l.CableLength != nil {
			continue
		}
		if fiberFilter != "" && l.FiberType != fiberFilter {
			continue
		}
		if spaceFilter != "" && l.SpaceType != spaceFilter {
			continue
		}
		if usageFilter != "" && l.LinkUsage != usageFilter {
			continue
		}

		match := false
		switch f.Dimension {
		case "link_ids":
			match = idSet[l.ID]
		case "region_pair":
			sReg := NormalizeRegion(l.SrcRegion)
			dReg := NormalizeRegion(l.DstRegion)
			match = matchPair(sReg, dReg, NormalizeRegion(epA), NormalizeRegion(epB), f.Bidirectional)
		case "room_pair":
			sRoom := strings.TrimSpace(l.SrcRoom)
			dRoom := strings.TrimSpace(l.DstRoom)
			sFull := formatRegionRoom(l.SrcRegion, l.SrcRoom)
			dFull := formatRegionRoom(l.DstRegion, l.DstRoom)
			match = matchPair(sRoom, dRoom, epA, epB, f.Bidirectional) ||
				matchPair(sFull, dFull, epA, epB, f.Bidirectional)
		case "cabinet_pair":
			if roomScope != "" && (!matchesRoomScope(l.SrcRegion, l.SrcRoom) || !matchesRoomScope(l.DstRegion, l.DstRoom)) {
				match = false
			} else {
				match = matchPair(strings.TrimSpace(l.SrcCabinet), strings.TrimSpace(l.DstCabinet), epA, epB, f.Bidirectional)
			}
		case "space_type":
			if roomScope != "" {
				match = matchesRoomScope(l.SrcRegion, l.SrcRoom) && matchesRoomScope(l.DstRegion, l.DstRoom)
			} else {
				match = true
			}
		}

		if match {
			out = append(out, l)
		}
	}
	return out
}

func matchPair(actualSrc, actualDst, wantA, wantB string, bidir bool) bool {
	if wantA == "" && wantB == "" {
		return false
	}
	if actualSrc == wantA && actualDst == wantB {
		return true
	}
	if bidir && actualSrc == wantB && actualDst == wantA {
		return true
	}
	return false
}

// DefaultStandardCableLengths returns standard purchasable lengths (in meters) per part_category (B4).
func DefaultStandardCableLengths() map[string][]float64 {
	return map[string][]float64{
		"dac":         {1, 2, 3, 5, 7},
		"aoc":         {3, 5, 7, 10, 15, 20, 30},
		"stack_cable": {1, 2, 3, 5},
		"fiber":       {1, 2, 3, 5, 7, 10, 15, 20, 30, 50, 80, 100},
		"copper":      {1, 2, 3, 5, 10, 15, 20, 30, 50},
	}
}

func cableLengthCategoryKey(partCategory string) string {
	switch strings.TrimSpace(partCategory) {
	case "dac":
		return "dac"
	case "aoc":
		return "aoc"
	case "stack_cable":
		return "stack_cable"
	case "rj45_cable", "console_cable", "copper_module":
		return "copper"
	default:
		return "fiber"
	}
}

// NormalizeStandardCableLength snaps length up to the next standard purchasable specification and reports whether it is standard or exceeds max (B4).
func NormalizeStandardCableLength(partCategory string, length float64, stdMap map[string][]float64) (rounded float64, isStandard bool, exceedsMax bool) {
	if len(stdMap) == 0 {
		stdMap = DefaultStandardCableLengths()
	}
	key := cableLengthCategoryKey(partCategory)
	candidates := stdMap[key]
	if len(candidates) == 0 {
		candidates = DefaultStandardCableLengths()[key]
	}
	if len(candidates) == 0 {
		return length, true, false
	}
	sorted := append([]float64(nil), candidates...)
	sort.Float64s(sorted)
	for _, c := range sorted {
		if math.Abs(length-c) < 1e-6 {
			return c, true, false
		}
		if c > length {
			return c, false, false
		}
	}
	// Length exceeds maximum standard preset -> return raw rounded up to ceiling meter, mark exceedsMax
	return math.Ceil(length), false, true
}

// GetBOMSummary computes Sheet 4 (Optics BOM) and Sheet 5 (Cables & Cross-Room/Cabinet BOM) in real time.
func (s *LinkService) GetBOMSummary(projectID string) (*model.BOMSummaryResponse, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	links, err := s.ListLinks(projectID)
	if err != nil {
		return nil, err
	}
	settings := &model.ProjectSettings{StandardCableLengths: DefaultStandardCableLengths()}
	var rawAuto, rawStd string
	err = pdb.QueryRow("SELECT value FROM project_meta WHERE key = 'settings_auto_round_cable_length'").Scan(&rawAuto)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("读取 settings_auto_round_cable_length 失败: %w", err)
	}
	if err == nil {
		settings.AutoRoundCableLength, err = strconv.ParseBool(strings.TrimSpace(rawAuto))
		if err != nil {
			return nil, fmt.Errorf("settings_auto_round_cable_length 不是有效布尔值: %w", err)
		}
	}
	err = pdb.QueryRow("SELECT value FROM project_meta WHERE key = 'settings_standard_cable_lengths_json'").Scan(&rawStd)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("读取 settings_standard_cable_lengths_json 失败: %w", err)
	}
	if err == nil {
		var parsed map[string][]float64
		if err := decodeProjectSettingsJSON("settings_standard_cable_lengths_json", rawStd, &parsed, '{'); err != nil {
			return nil, err
		}
		if err := validateProjectStandardCableLengths(parsed); err != nil {
			return nil, err
		}
		for k, v := range parsed {
			settings.StandardCableLengths[k] = v
		}
	}
	return BuildBOMSummaryFromLinksWithSettings(links, settings), nil
}

// BuildBOMSummaryFromLinks computes BOM statistics from an already-loaded slice of ProjectLink (avoiding duplicate DB queries).
func BuildBOMSummaryFromLinks(links []model.ProjectLink) *model.BOMSummaryResponse {
	return BuildBOMSummaryFromLinksWithSettings(links, nil)
}

// BuildBOMSummaryFromLinksWithSettings computes BOM statistics with optional B4 standard cable length normalization.
func BuildBOMSummaryFromLinksWithSettings(links []model.ProjectLink, settings *model.ProjectSettings) *model.BOMSummaryResponse {

	res := &model.BOMSummaryResponse{
		OpticsTotals:       []model.OpticsBOMItem{},
		OpticsByRoom:       []model.OpticsRoomSummaryItem{},
		OpticsByDevice:     []model.OpticsDeviceDetailItem{},
		CablePurchase:      []model.CablePurchaseBOMItem{},
		CableByRoom:        []model.CableRoomSummaryItem{},
		CrossRoomRoutes:    []model.CrossRoomRouteItem{},
		CrossCabinetRoutes: []model.CrossCabinetRouteItem{},
		TotalCablesCount:   len(links),
	}

	type opticAgg struct {
		item  model.OpticsBOMItem
		rooms map[string]bool
	}
	opticMap := make(map[string]*opticAgg)
	roomOpticMap := make(map[string]*model.OpticsRoomSummaryItem)
	devOpticMap := make(map[string]*model.OpticsDeviceDetailItem)

	addOptic := func(opticType, rate, connector, room, host, devModel, partCat string) {
		opticType = strings.TrimSpace(opticType)
		if opticType == "" {
			return
		}
		// Only standalone optical modules and copper SFP transceivers count into Sheet 4 Optics BOM!
		if partCat != "optic_fiber" && partCat != "copper_module" {
			return
		}
		res.TotalOpticsCount++
		modClass := "光模块"
		if partCat == "copper_module" || strings.Contains(opticType, "光电") || strings.Contains(strings.ToUpper(opticType), "COPPER") {
			modClass = "光电模块"
		}
		agg, ok := opticMap[opticType]
		if !ok {
			agg = &opticAgg{
				item: model.OpticsBOMItem{
					OpticType:   opticType,
					ModuleClass: modClass,
					Rate:        rate,
					Connector:   connector,
				},
				rooms: make(map[string]bool),
			}
			opticMap[opticType] = agg
		}
		agg.item.TotalCount++
		if strings.TrimSpace(room) != "" {
			agg.rooms[strings.TrimSpace(room)] = true
		}

		rm := emptyFallback(room, "未分配机房")
		rKey := rm + "||" + opticType
		rItem, rExists := roomOpticMap[rKey]
		if !rExists {
			rItem = &model.OpticsRoomSummaryItem{
				Room:      rm,
				OpticType: opticType,
			}
			roomOpticMap[rKey] = rItem
		}
		rItem.Count++

		dKey := rm + "||" + strings.TrimSpace(host) + "||" + opticType
		dItem, exists := devOpticMap[dKey]
		if !exists {
			dItem = &model.OpticsDeviceDetailItem{
				Room:      emptyFallback(room, "未分配机房"),
				Hostname:  host,
				Model:     devModel,
				OpticType: opticType,
			}
			devOpticMap[dKey] = dItem
		}
		dItem.Count++
	}

	cableMap := make(map[string]*model.CablePurchaseBOMItem)
	roomCableMap := make(map[string]*model.CableRoomSummaryItem)
	type crossRoomAgg struct {
		item   model.CrossRoomRouteItem
		usages map[string]bool
	}
	crossRoomMap := make(map[string]*crossRoomAgg)
	crossCabMap := make(map[string]*model.CrossCabinetRouteItem)

	for _, l := range links {
		if l.CableLength == nil {
			res.MissingLengthCount++
		}
		if l.MediaWarning != "" {
			res.MediaWarningCount++
		}

		// 1. Sheet 4 Optics BOM
		addOptic(l.SrcOpticType, l.SrcPortRate, l.SrcConnector, l.SrcRoom, l.SrcHostname, l.SrcModel, l.PartCategory)
		addOptic(l.DstOpticType, l.DstPortRate, l.DstConnector, l.DstRoom, l.DstHostname, l.DstModel, l.PartCategory)

		// 2. Sheet 5-1 Cable Purchase Totals (with optional B4 upward standard length normalization)
		fiber := emptyFallback(l.FiberType, "未指定线缆类型")
		rawLenLabel := FormatLengthLabel(l.CableLength)
		bomLenPtr := l.CableLength
		bomLenLabel := rawLenLabel
		roundedThis := false
		if settings != nil && settings.AutoRoundCableLength && l.CableLength != nil {
			normVal, _, _ := NormalizeStandardCableLength(l.PartCategory, *l.CableLength, settings.StandardCableLengths)
			bomLenPtr = &normVal
			bomLenLabel = FormatLengthLabel(bomLenPtr)
			if math.Abs(normVal-*l.CableLength) > 1e-6 {
				roundedThis = true
			}
		}
		spaceLabel := SpaceTypeLabel(l.SpaceType)
		cKey := fiber + "||" + bomLenLabel + "||" + spaceLabel
		cp, ok := cableMap[cKey]
		if !ok {
			var copyLen *float64
			if bomLenPtr != nil {
				v := *bomLenPtr
				copyLen = &v
			}
			cp = &model.CablePurchaseBOMItem{
				FiberType:   fiber,
				LengthLabel: bomLenLabel,
				LengthVal:   copyLen,
				SpaceLabel:  spaceLabel,
			}
			cableMap[cKey] = cp
		}
		cp.Count++
		if roundedThis {
			cp.Rounded = true
		}
		if l.CableLength != nil {
			cp.PlannedMeters = roundMeters(cp.PlannedMeters + *l.CableLength)
			cp.TotalMeters = roundMeters(cp.TotalMeters + *bomLenPtr)
		}

		// 2b. Sheet 5-2 Cable Summary by Room (cross-room links grouped under "跨机房")
		roomBucket := emptyFallback(l.SrcRoom, emptyFallback(l.DstRoom, "未分配机房"))
		if l.SpaceType == "cross_room" {
			roomBucket = "跨机房"
		}
		rcKey := roomBucket + "||" + fiber
		rc, ok := roomCableMap[rcKey]
		if !ok {
			rc = &model.CableRoomSummaryItem{
				Room:      roomBucket,
				FiberType: fiber,
			}
			roomCableMap[rcKey] = rc
		}
		rc.Count++
		if l.CableLength != nil {
			rc.TotalMeters = roundMeters(rc.TotalMeters + *l.CableLength)
			rc.HasLength = true
		}

		// 3. Sheet 5-3 Cross-Room Trunk Routes
		if l.SpaceType == "cross_room" {
			ep1, ep2 := canonicalPair(formatRegionRoom(l.SrcRegion, l.SrcRoom), formatRegionRoom(l.DstRegion, l.DstRoom))
			rKey := ep1 + "||" + ep2 + "||" + fiber + "||" + rawLenLabel
			cr, ok := crossRoomMap[rKey]
			if !ok {
				cr = &crossRoomAgg{
					item: model.CrossRoomRouteItem{
						EndpointA:   ep1,
						EndpointB:   ep2,
						FiberType:   fiber,
						LengthLabel: rawLenLabel,
					},
					usages: make(map[string]bool),
				}
				crossRoomMap[rKey] = cr
			}
			cr.item.Count++
			if l.CableLength != nil {
				cr.item.TotalMeters = roundMeters(cr.item.TotalMeters + *l.CableLength)
			}
			cr.usages[UsageDisplayLabel(l.LinkUsage)] = true
		}

		// 4. Sheet 5-3 Intra-Room Cross-Cabinet Routes
		if l.SpaceType == "cross_cabinet" {
			c1, c2 := canonicalPair(strings.TrimSpace(l.SrcCabinet), strings.TrimSpace(l.DstCabinet))
			pairStr := fmt.Sprintf("%s <-> %s", c1, c2)
			rm := emptyFallback(formatRegionRoom(l.SrcRegion, l.SrcRoom), "默认机房")
			ccKey := rm + "||" + pairStr + "||" + fiber + "||" + rawLenLabel
			ccItem, ok := crossCabMap[ccKey]
			if !ok {
				ccItem = &model.CrossCabinetRouteItem{
					Room:        rm,
					CabinetPair: pairStr,
					FiberType:   fiber,
					LengthLabel: rawLenLabel,
				}
				crossCabMap[ccKey] = ccItem
			}
			ccItem.Count++
			if l.CableLength != nil {
				ccItem.TotalMeters = roundMeters(ccItem.TotalMeters + *l.CableLength)
			}
		}
	}

	for _, agg := range opticMap {
		var rms []string
		for r := range agg.rooms {
			rms = append(rms, r)
		}
		sort.Strings(rms)
		agg.item.RoomsSummary = strings.Join(rms, "、")
		res.OpticsTotals = append(res.OpticsTotals, agg.item)
	}
	sort.Slice(res.OpticsTotals, func(i, j int) bool {
		return res.OpticsTotals[i].OpticType < res.OpticsTotals[j].OpticType
	})

	for _, r := range roomOpticMap {
		res.OpticsByRoom = append(res.OpticsByRoom, *r)
	}
	sort.Slice(res.OpticsByRoom, func(i, j int) bool {
		if res.OpticsByRoom[i].Room != res.OpticsByRoom[j].Room {
			return res.OpticsByRoom[i].Room < res.OpticsByRoom[j].Room
		}
		return res.OpticsByRoom[i].OpticType < res.OpticsByRoom[j].OpticType
	})

	for _, d := range devOpticMap {
		res.OpticsByDevice = append(res.OpticsByDevice, *d)
	}
	sort.Slice(res.OpticsByDevice, func(i, j int) bool {
		if res.OpticsByDevice[i].Room != res.OpticsByDevice[j].Room {
			return res.OpticsByDevice[i].Room < res.OpticsByDevice[j].Room
		}
		if res.OpticsByDevice[i].Hostname != res.OpticsByDevice[j].Hostname {
			return res.OpticsByDevice[i].Hostname < res.OpticsByDevice[j].Hostname
		}
		return res.OpticsByDevice[i].OpticType < res.OpticsByDevice[j].OpticType
	})

	for _, c := range cableMap {
		res.CablePurchase = append(res.CablePurchase, *c)
	}
	sort.Slice(res.CablePurchase, func(i, j int) bool {
		if res.CablePurchase[i].FiberType != res.CablePurchase[j].FiberType {
			return res.CablePurchase[i].FiberType < res.CablePurchase[j].FiberType
		}
		return res.CablePurchase[i].LengthLabel < res.CablePurchase[j].LengthLabel
	})

	for _, rc := range roomCableMap {
		res.CableByRoom = append(res.CableByRoom, *rc)
	}
	sort.Slice(res.CableByRoom, func(i, j int) bool {
		ri, rj := res.CableByRoom[i].Room, res.CableByRoom[j].Room
		if ri != rj {
			if ri == "跨机房" {
				return false
			}
			if rj == "跨机房" {
				return true
			}
			return ri < rj
		}
		return res.CableByRoom[i].FiberType < res.CableByRoom[j].FiberType
	})

	for _, cr := range crossRoomMap {
		var us []string
		for u := range cr.usages {
			us = append(us, u)
		}
		sort.Strings(us)
		cr.item.UsageSummary = strings.Join(us, "/")
		res.CrossRoomRoutes = append(res.CrossRoomRoutes, cr.item)
	}
	sort.Slice(res.CrossRoomRoutes, func(i, j int) bool {
		if res.CrossRoomRoutes[i].EndpointA != res.CrossRoomRoutes[j].EndpointA {
			return res.CrossRoomRoutes[i].EndpointA < res.CrossRoomRoutes[j].EndpointA
		}
		return res.CrossRoomRoutes[i].EndpointB < res.CrossRoomRoutes[j].EndpointB
	})

	for _, cc := range crossCabMap {
		res.CrossCabinetRoutes = append(res.CrossCabinetRoutes, *cc)
	}
	sort.Slice(res.CrossCabinetRoutes, func(i, j int) bool {
		if res.CrossCabinetRoutes[i].Room != res.CrossCabinetRoutes[j].Room {
			return res.CrossCabinetRoutes[i].Room < res.CrossCabinetRoutes[j].Room
		}
		return res.CrossCabinetRoutes[i].CabinetPair < res.CrossCabinetRoutes[j].CabinetPair
	})

	return res
}

type inspectedInterface struct {
	devID          string
	hostname       string
	region         string
	room           string
	cabinet        string
	portName       string
	specCode       string
	connector      string
	portRate       string
	supportedRates []string
	portRole       string
	occupiedBy     string
}

func inspectInterfaceTx(tx *sql.Tx, interfaceID string) (inspectedInterface, error) {
	var info inspectedInterface
	var occ sql.NullString
	var ratesJSON string
	err := tx.QueryRow(`
		SELECT d.id, d.hostname, d.region, d.room, d.cabinet,
		       i.port_name, i.interface_spec_code, i.connector, i.port_rate, i.supported_rates_json, i.port_role, i.occupied_link_id
		FROM device_interfaces i
		JOIN project_devices d ON i.device_id = d.id
		WHERE i.id = ?
	`, interfaceID).Scan(
		&info.devID, &info.hostname, &info.region, &info.room, &info.cabinet,
		&info.portName, &info.specCode, &info.connector, &info.portRate, &ratesJSON, &info.portRole, &occ,
	)
	if err == sql.ErrNoRows {
		return info, fmt.Errorf("未找到指定物理接口 (%s)", interfaceID)
	}
	if err != nil {
		return info, err
	}
	info.supportedRates, err = model.DecodeSupportedRatesJSON(ratesJSON)
	if err != nil {
		return info, fmt.Errorf("接口 [%s:%s] 能力损坏: %w", info.hostname, info.portName, err)
	}
	if err := model.ValidateStoredPortRates(info.portRate, info.supportedRates); err != nil {
		return info, fmt.Errorf("接口 [%s:%s]: %w", info.hostname, info.portName, err)
	}
	if occ.Valid {
		info.occupiedBy = occ.String
	}
	return info, nil
}

func normalizeLinkParts(partCat, srcOptic, dstOptic, fiber string) (string, string, string, string) {
	partCat = strings.TrimSpace(partCat)
	if partCat == "" {
		if strings.TrimSpace(srcOptic) != "" || strings.TrimSpace(dstOptic) != "" {
			partCat = "optic_fiber"
		} else {
			partCat = "rj45_cable"
		}
	}
	switch partCat {
	case "dac", "aoc", "stack_cable", "rj45_cable", "console_cable":
		// Integrated cables or built-in RJ45 ports do not use separate optical transceivers
		return partCat, "", "", strings.TrimSpace(fiber)
	default:
		return partCat, strings.TrimSpace(srcOptic), strings.TrimSpace(dstOptic), strings.TrimSpace(fiber)
	}
}

func normalizeLinkUsage(usage string) string {
	switch strings.ToLower(strings.TrimSpace(usage)) {
	case "peer-link":
		return "peer-link"
	case "dad":
		return "dad"
	case "stack-link":
		return "stack-link"
	case "mgmt":
		return "mgmt"
	case "console":
		return "console"
	default:
		return "normal"
	}
}

// UsageDisplayLabel returns human-readable label for link_usage.
func UsageDisplayLabel(usage string) string {
	switch usage {
	case "peer-link":
		return "peer-link (M-LAG核心)"
	case "dad":
		return "dad (双主检测)"
	case "stack-link":
		return "stack-link (堆叠)"
	case "mgmt":
		return "带外管理"
	case "console":
		return "Console管理"
	default:
		return "常规业务互联"
	}
}

// SpaceTypeLabel maps internal space_type to Chinese display label.
func SpaceTypeLabel(st string) string {
	switch st {
	case "intra_cabinet":
		return "同机柜内"
	case "cross_cabinet":
		return "同机房跨机柜"
	case "cross_room":
		return "跨机房"
	default:
		return "位置待定"
	}
}

// FormatLengthLabel formats nullable cable_length cleanly.
func FormatLengthLabel(v *float64) string {
	if v == nil {
		return "待确认长度"
	}
	if math.Abs(*v-math.Round(*v)) < 1e-6 {
		return fmt.Sprintf("%.0fm", *v)
	}
	return fmt.Sprintf("%.1fm", *v)
}

func formatRegionRoom(region, room string) string {
	reg := NormalizeRegion(region)
	rm := strings.TrimSpace(room)
	if reg != "" && reg != "默认区域" {
		return reg + "-" + rm
	}
	return rm
}

func canonicalPair(a, b string) (string, string) {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a > b {
		return b, a
	}
	return a, b
}

func emptyFallback(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return strings.TrimSpace(s)
}

func isFinitePositive(v float64) bool {
	return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func roundMeters(v float64) float64 {
	return math.Round(v*100) / 100
}

// BuildProcurementSummary computes equipment, chassis linecard, and rack accessory procurement
// breakdowns split by lifecycle status, serving as the single source of truth for Sheet 7 and online BOM Center.
func BuildProcurementSummary(devices []model.ProjectDevice) (
	devList []model.DevicePurchaseBOMItem,
	accList []model.DevicePurchaseBOMItem,
	cardList []model.LinecardPurchaseBOMItem,
	totalDevices int,
	totalLinecards int,
) {
	type devAgg struct {
		item  model.DevicePurchaseBOMItem
		rooms map[string]bool
	}
	devMap := make(map[string]*devAgg)
	accMap := make(map[string]*devAgg)

	for _, d := range devices {
		status := strings.ToLower(strings.TrimSpace(d.Status))
		if status == "" {
			status = "new" // Legacy devices predate explicit lifecycle status.
		}
		if status != "new" && status != "reused" && status != "relocated" && status != "retired" {
			continue // Unknown lifecycle data must never create a purchase requirement.
		}
		targetMap := devMap
		if strings.EqualFold(strings.TrimSpace(d.Category), "Accessory") {
			targetMap = accMap
		}
		key := strings.Join([]string{d.Vendor, d.Category, d.FormFactor, d.Model, fmt.Sprint(d.UHeight)}, "||")
		agg, ok := targetMap[key]
		if !ok {
			agg = &devAgg{
				item: model.DevicePurchaseBOMItem{
					Vendor:     d.Vendor,
					Category:   d.Category,
					FormFactor: d.FormFactor,
					Model:      d.Model,
					UHeight:    d.UHeight,
				},
				rooms: make(map[string]bool),
			}
			targetMap[key] = agg
		}
		if status != "retired" {
			agg.item.TotalCount++
		}
		switch status {
		case "reused":
			agg.item.ReusedCount++
		case "relocated":
			agg.item.RelocatedCount++
		case "retired":
			agg.item.RetiredCount++
		default:
			agg.item.NewCount++
		}
		if rm := strings.TrimSpace(d.Room); rm != "" {
			agg.rooms[rm] = true
		}
	}

	finalizeMap := func(m map[string]*devAgg, byCategory bool) ([]model.DevicePurchaseBOMItem, int) {
		out := make([]model.DevicePurchaseBOMItem, 0, len(m))
		sum := 0
		for _, agg := range m {
			rms := make([]string, 0, len(agg.rooms))
			for r := range agg.rooms {
				rms = append(rms, r)
			}
			sort.Strings(rms)
			agg.item.RoomsSummary = strings.Join(rms, "、")
			sum += agg.item.TotalCount
			out = append(out, agg.item)
		}
		sort.Slice(out, func(i, j int) bool {
			if byCategory && out[i].Category != out[j].Category {
				return out[i].Category < out[j].Category
			}
			if out[i].Model != out[j].Model {
				return out[i].Model < out[j].Model
			}
			if out[i].UHeight != out[j].UHeight {
				return out[i].UHeight < out[j].UHeight
			}
			return strings.Join([]string{out[i].Vendor, out[i].Category, out[i].FormFactor}, "||") < strings.Join([]string{out[j].Vendor, out[j].Category, out[j].FormFactor}, "||")
		})
		return out, sum
	}

	devList, totalDevices = finalizeMap(devMap, true)
	accList, _ = finalizeMap(accMap, false)

	type cardAgg struct {
		item       model.LinecardPurchaseBOMItem
		placements []string
	}
	cardMap := make(map[string]*cardAgg)
	for _, d := range devices {
		status := strings.ToLower(strings.TrimSpace(d.Status))
		if status == "" {
			status = "new"
		}
		if status != "new" && status != "reused" && status != "relocated" && status != "retired" {
			continue
		}
		isOld := status == "reused" || status == "relocated"
		for _, cc := range d.ChassisCards {
			agg, ok := cardMap[cc.CardModel]
			if !ok {
				agg = &cardAgg{item: model.LinecardPurchaseBOMItem{CardModel: cc.CardModel}}
				cardMap[cc.CardModel] = agg
			}
			if status != "retired" {
				agg.item.TotalCount++
			}
			if status == "retired" {
				agg.item.RetiredCount++
			} else if isOld {
				agg.item.OldCount++
			} else {
				agg.item.NewCount++
			}
			agg.placements = append(agg.placements, fmt.Sprintf("%s(Slot%s)", d.Hostname, cc.SlotNo))
		}
	}

	cardList = make([]model.LinecardPurchaseBOMItem, 0, len(cardMap))
	for _, agg := range cardMap {
		sort.Strings(agg.placements)
		agg.item.PlacementsSummary = strings.Join(agg.placements, "、")
		totalLinecards += agg.item.TotalCount
		cardList = append(cardList, agg.item)
	}
	sort.Slice(cardList, func(i, j int) bool {
		return cardList[i].CardModel < cardList[j].CardModel
	})
	return devList, accList, cardList, totalDevices, totalLinecards
}

// PopulateBOMProcurement fills BOMSummaryResponse procurement slices from live project devices.
func PopulateBOMProcurement(bom *model.BOMSummaryResponse, devices []model.ProjectDevice) {
	if bom == nil {
		return
	}
	devList, accList, cardList, totDevs, totCards := BuildProcurementSummary(devices)
	bom.DevicePurchase = devList
	bom.AccessoryPurchase = accList
	bom.LinecardPurchase = cardList
	bom.TotalDevicesCount = totDevs
	bom.TotalLinecardsCount = totCards
}
