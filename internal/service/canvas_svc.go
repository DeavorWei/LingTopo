package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// ErrCanvasLayoutNotFound indicates that the requested project does not own the layout.
var ErrCanvasLayoutNotFound = errors.New("拓扑视图不存在")

// CanvasService manages canvas-only visual state (saved viewport + D5 annotations/external schematic nodes).
// These objects are intentionally isolated from project_links, BOM, racks, and health checks.
type CanvasService struct {
	projMgr *database.ProjectDBManager
}

// canvasReader lets each composite operation read from its own SQL snapshot.
// A transaction must never re-enter *sql.DB: project databases have one connection.
type canvasReader interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

func NewCanvasService(projMgr *database.ProjectDBManager) *CanvasService {
	return &CanvasService{projMgr: projMgr}
}

func normalizeAnnotationKind(kind string) (string, error) {
	k := strings.TrimSpace(strings.ToLower(kind))
	switch k {
	case "", "text":
		return "text", nil
	case "box", "cloud", "internet", "isp", "existing_net":
		return k, nil
	default:
		return "", fmt.Errorf("不支持的标注类型: %s", kind)
	}
}

func defaultAnnotationSize(kind string) (float64, float64) {
	switch kind {
	case "box":
		return 240, 140
	case "cloud", "internet", "isp":
		return 150, 76
	case "existing_net":
		return 170, 72
	default:
		return 160, 48
	}
}

// GetCanvasState returns saved canvas viewport, preferences, saved layout views, and all annotations/schematic nodes.
func (s *CanvasService) GetCanvasState(projectID string) (*model.CanvasState, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	vp, err := s.readViewportMetaDB(tx)
	if err != nil {
		return nil, fmt.Errorf("读取画布视口失败: %w", err)
	}
	prefs, err := s.readPrefsMetaDB(tx)
	if err != nil {
		return nil, fmt.Errorf("读取画布配置失败: %w", err)
	}
	activeLayoutID, err := s.readActiveLayoutMetaDB(tx)
	if err != nil {
		return nil, fmt.Errorf("读取活动画布布局失败: %w", err)
	}

	layouts, err := s.listCanvasLayoutsDB(tx)
	if err != nil {
		return nil, err
	}

	anns, err := s.listAnnotationsDB(tx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &model.CanvasState{
		Viewport:       vp,
		Prefs:          prefs,
		ActiveLayoutID: activeLayoutID,
		Layouts:        layouts,
		Annotations:    anns,
	}, nil
}

func (s *CanvasService) readViewportMetaDB(pdb canvasReader) (*model.CanvasViewport, error) {
	var vpJSON string
	err := pdb.QueryRow(`SELECT value FROM project_meta WHERE key = 'canvas_viewport'`).Scan(&vpJSON)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeCanvasViewport(vpJSON)
}

func (s *CanvasService) readPrefsMetaDB(pdb canvasReader) (json.RawMessage, error) {
	var raw string
	err := pdb.QueryRow(`SELECT value FROM project_meta WHERE key = 'canvas_prefs'`).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") || !json.Valid([]byte(trimmed)) {
		return nil, fmt.Errorf("画布显示配置 JSON 损坏")
	}
	if _, err := decodeCanvasPrefs(json.RawMessage(trimmed)); err != nil {
		return nil, err
	}
	return json.RawMessage(trimmed), nil
}

func (s *CanvasService) readActiveLayoutMetaDB(pdb canvasReader) (string, error) {
	var id string
	err := pdb.QueryRow(`SELECT value FROM project_meta WHERE key = 'active_canvas_layout_id'`).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(id), nil
}

// ClearActiveCanvasLayout persists realtime mode without changing saved views or canvas content.
func (s *CanvasService) ClearActiveCanvasLayout(projectID string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	_, err = pdb.Exec(`DELETE FROM project_meta WHERE key = 'active_canvas_layout_id'`)
	return err
}

// decodeCanvasPrefs preserves legacy opaque display preferences while validating
// optional routing/collapse extensions on every persisted read and write path.
func decodeCanvasPrefs(raw json.RawMessage) (*canvasFilterState, error) {
	filter, err := decodeCanvasFilterPrefs(raw)
	if err != nil || len(raw) == 0 {
		return filter, err
	}
	prefs, err := canvasFilterObject(raw)
	if err != nil {
		return nil, err
	}
	for key := range prefs {
		for _, canonical := range []string{"collapsedFrameKeys", "edgeRouting"} {
			if key != canonical && strings.EqualFold(key, canonical) {
				return nil, fmt.Errorf("画布显示字段名无效: %s", key)
			}
		}
	}
	if value, exists := prefs["collapsedFrameKeys"]; exists {
		keys, err := canvasFilterStrings(value)
		if err != nil {
			return nil, fmt.Errorf("画布 collapsedFrameKeys 无效: %w", err)
		}
		if len(keys) > 200 {
			return nil, fmt.Errorf("画布 collapsedFrameKeys 最多 200 项")
		}
		for _, key := range keys {
			if utf8.RuneCountInString(key) > 128 {
				return nil, fmt.Errorf("画布 collapsedFrameKeys 单项最多 128 个字符")
			}
		}
	}
	if value, exists := prefs["edgeRouting"]; exists {
		routing, err := canvasFilterObject(value)
		if err != nil {
			return nil, fmt.Errorf("画布 edgeRouting 无效: %w", err)
		}
		for key := range routing {
			if key != "trunkMinLinkCount" && strings.EqualFold(key, "trunkMinLinkCount") {
				return nil, fmt.Errorf("画布 edgeRouting 字段名无效: %s", key)
			}
		}
		if value, exists := routing["trunkMinLinkCount"]; exists {
			var count float64
			if err := json.Unmarshal(value, &count); err != nil || count < 2 || count > 50 || math.Trunc(count) != count {
				return nil, fmt.Errorf("画布 edgeRouting.trunkMinLinkCount 必须为 2..50 的整数")
			}
			// Check the exact JSON number, since float64 can round a fractional
			// value such as 2.0000000000000001 to an integer. Range-check above
			// first so unbounded exponents cannot allocate a huge rational.
			if exact, ok := new(big.Rat).SetString(strings.TrimSpace(string(value))); !ok || !exact.IsInt() {
				return nil, fmt.Errorf("画布 edgeRouting.trunkMinLinkCount 必须为 2..50 的整数")
			}
		}
	}
	return filter, nil
}

// SaveCanvasPrefs persists per-project canvas visual preferences in project_meta.
func (s *CanvasService) SaveCanvasPrefs(projectID string, rawPrefs json.RawMessage) error {
	trimmed := strings.TrimSpace(string(rawPrefs))
	if !strings.HasPrefix(trimmed, "{") || !json.Valid([]byte(trimmed)) {
		return fmt.Errorf("无效的画布显示配置 JSON")
	}
	if _, err := decodeCanvasPrefs(json.RawMessage(trimmed)); err != nil {
		return err
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	_, err = pdb.Exec(`
		INSERT INTO project_meta (key, value) VALUES ('canvas_prefs', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, trimmed)
	return err
}

func (s *CanvasService) listCanvasLayoutsDB(pdb canvasReader) ([]model.CanvasLayoutSummary, error) {
	rows, err := pdb.Query(
		`SELECT id, name, description, device_count, payload_json, created_at, updated_at, sort_order
		FROM canvas_layouts
		ORDER BY sort_order ASC, created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []model.CanvasLayoutSummary{}
	payloads := []model.CanvasLayoutPayload{}
	filters := []*canvasFilterState{}
	needsDevices := false
	for rows.Next() {
		var item model.CanvasLayoutSummary
		var raw string
		if err := rows.Scan(
			&item.ID, &item.Name, &item.Description, &item.DeviceCount, &raw, &item.CreatedAt, &item.UpdatedAt, &item.SortOrder,
		); err != nil {
			return nil, err
		}
		payload, err := decodeCanvasLayoutPayload(raw)
		if err != nil {
			return nil, fmt.Errorf("解析拓扑视图 %s 数据失败: %w", item.ID, err)
		}
		filter, err := decodeCanvasPrefs(payload.Prefs)
		if err != nil {
			return nil, err
		}
		needsDevices = needsDevices || filter != nil
		list = append(list, item)
		payloads = append(payloads, payload)
		filters = append(filters, filter)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Release the layout result before any device query. Project databases have
	// a single connection, and all summaries share this one device read.
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var devices []canvasFilterDevice
	if needsDevices {
		devices, err = readCanvasFilterDevicesDB(pdb)
		if err != nil {
			return nil, err
		}
	}
	for i := range list {
		fillCanvasLayoutSummary(&list[i], payloads[i], filters[i], devices)
	}
	return list, nil
}

// ListCanvasLayouts returns all saved topology layout views and the active layout ID for a project.
func (s *CanvasService) ListCanvasLayouts(projectID string) ([]model.CanvasLayoutSummary, string, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, "", err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = tx.Rollback() }()

	list, err := s.listCanvasLayoutsDB(tx)
	if err != nil {
		return nil, "", err
	}
	activeLayoutID, err := s.readActiveLayoutMetaDB(tx)
	if err != nil {
		return nil, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", err
	}
	return list, activeLayoutID, nil
}

// GetCanvasLayoutDetail reads one project's saved snapshot without changing the
// active layout, live device coordinates, annotations, viewport, or preferences.
func (s *CanvasService) GetCanvasLayoutDetail(projectID, layoutID string) (*model.CanvasLayoutDetail, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var summary model.CanvasLayoutSummary
	var raw string
	err = tx.QueryRow(
		`SELECT id, name, description, device_count, payload_json, created_at, updated_at, sort_order
		FROM canvas_layouts WHERE id = ?`, layoutID,
	).Scan(&summary.ID, &summary.Name, &summary.Description, &summary.DeviceCount, &raw, &summary.CreatedAt, &summary.UpdatedAt, &summary.SortOrder)
	if err == sql.ErrNoRows {
		return nil, ErrCanvasLayoutNotFound
	}
	if err != nil {
		return nil, err
	}
	payload, err := decodeCanvasLayoutPayload(raw)
	if err != nil {
		return nil, fmt.Errorf("解析拓扑视图数据失败: %w", err)
	}
	if err := summarizeCanvasLayoutDB(tx, &summary, payload); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &model.CanvasLayoutDetail{
		Summary: summary, Positions: payload.Positions, Annotations: payload.Annotations,
		Viewport: payload.Viewport, Prefs: payload.Prefs,
	}, nil
}

var globalCanvasStyleAndDisplayKeys = map[string]bool{
	"nodeStyle":          true,
	"labelFields":        true,
	"canvasTheme":        true,
	"customBgColor":      true,
	"gridMode":           true,
	"showRoomFrames":     true,
	"showDomainFrames":   true,
	"showMiniMap":        true,
	"neighborHighlight":  true,
	"portLabelMode":      true,
	"aggregateLinksMode": true,
	"edgeRouting":        true,
	"arrangePrefs":       true,
}

var canvasViewScopedPrefKeys = map[string]bool{
	"filter":             true,
	"frameGroupMode":     true,
	"collapsedFrameKeys": true,
}

// stripGlobalCanvasPrefs drops global canvas style/display preferences so saved
// topology views only persist view-scoped settings (e.g. filter, frame grouping,
// collapsed frames) and any legacy unknown keys.
func stripGlobalCanvasPrefs(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	fields, err := canvasFilterObject(raw)
	if err != nil {
		return nil, err
	}
	for key := range globalCanvasStyleAndDisplayKeys {
		delete(fields, key)
	}
	if len(fields) == 0 {
		return nil, nil
	}
	out, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(out), nil
}

// mergeAppliedLayoutPrefs preserves live global canvas style/display settings
// while replacing only view-scoped preferences from the target saved view.
func mergeAppliedLayoutPrefs(currentMeta, layoutPrefs json.RawMessage) (json.RawMessage, bool, error) {
	var currentFields map[string]json.RawMessage
	if len(currentMeta) > 0 {
		var err error
		currentFields, err = canvasFilterObject(currentMeta)
		if err != nil {
			return nil, false, err
		}
	}
	var layoutFields map[string]json.RawMessage
	if len(layoutPrefs) > 0 {
		var err error
		layoutFields, err = canvasFilterObject(layoutPrefs)
		if err != nil {
			return nil, false, err
		}
	}
	_, layoutHasFrameGroup := layoutFields["frameGroupMode"]
	result := make(map[string]json.RawMessage, len(currentFields)+len(canvasViewScopedPrefKeys))
	for key, val := range currentFields {
		if key == "filter" || key == "collapsedFrameKeys" {
			continue
		}
		if key == "frameGroupMode" && layoutHasFrameGroup {
			continue
		}
		result[key] = val
	}
	for key := range canvasViewScopedPrefKeys {
		if val, ok := layoutFields[key]; ok {
			result[key] = val
		}
	}
	if len(result) == 0 {
		return nil, len(currentMeta) > 0, nil
	}
	out, err := json.Marshal(result)
	if err != nil {
		return nil, false, err
	}
	return json.RawMessage(out), true, nil
}

func (s *CanvasService) captureCanvasLayoutPayloadDB(
	pdb canvasReader,
	_ *model.CanvasViewport,
	reqPrefs json.RawMessage,
) (model.CanvasLayoutPayload, int, error) {
	rows, err := pdb.Query(`
		SELECT id, on_canvas, canvas_x, canvas_y, canvas_color
		FROM project_devices
		ORDER BY id ASC
	`)
	if err != nil {
		return model.CanvasLayoutPayload{}, 0, err
	}
	defer rows.Close()

	positions := []model.CanvasLayoutPosition{}
	onCanvasCount := 0
	for rows.Next() {
		var pos model.CanvasLayoutPosition
		var onCanvasInt int
		if err := rows.Scan(&pos.DeviceID, &onCanvasInt, &pos.CanvasX, &pos.CanvasY, &pos.CanvasColor); err != nil {
			return model.CanvasLayoutPayload{}, 0, err
		}
		pos.OnCanvas = onCanvasInt != 0
		if pos.OnCanvas {
			onCanvasCount++
		}
		positions = append(positions, pos)
	}
	if err := rows.Err(); err != nil {
		return model.CanvasLayoutPayload{}, 0, err
	}
	if err := rows.Close(); err != nil {
		return model.CanvasLayoutPayload{}, 0, err
	}

	anns, err := s.listAnnotationsDB(pdb)
	if err != nil {
		return model.CanvasLayoutPayload{}, 0, err
	}

	var prefs json.RawMessage
	if len(reqPrefs) > 0 {
		trimmedPrefs := strings.TrimSpace(string(reqPrefs))
		if !strings.HasPrefix(trimmedPrefs, "{") || !json.Valid([]byte(trimmedPrefs)) {
			return model.CanvasLayoutPayload{}, 0, fmt.Errorf("无效的画布显示配置 JSON")
		}
		prefs = json.RawMessage(trimmedPrefs)
		if _, err := decodeCanvasPrefs(prefs); err != nil {
			return model.CanvasLayoutPayload{}, 0, err
		}
	} else {
		prefs, err = s.readPrefsMetaDB(pdb)
		if err != nil {
			return model.CanvasLayoutPayload{}, 0, fmt.Errorf("读取画布配置失败: %w", err)
		}
	}
	prefs, err = stripGlobalCanvasPrefs(prefs)
	if err != nil {
		return model.CanvasLayoutPayload{}, 0, err
	}

	return model.CanvasLayoutPayload{
		Positions:   positions,
		Viewport:    nil,
		Annotations: anns,
		Prefs:       prefs,
	}, onCanvasCount, nil
}

// execCanvasSingleRow also detects triggers that silently ignore a requested write.
func execCanvasSingleRow(tx *sql.Tx, query string, args ...any) error {
	res, err := tx.Exec(query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("画布目标写入未完成（影响 %d 行）", n)
	}
	return nil
}

// SaveCanvasLayout captures the current topology canvas into a new or existing named layout view.
func (s *CanvasService) SaveCanvasLayout(projectID string, req *model.SaveCanvasLayoutRequest) (*model.CanvasLayoutSummary, error) {
	if req == nil {
		return nil, fmt.Errorf("保存拓扑视图参数不能为空")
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
	payload, deviceCount, err := s.captureCanvasLayoutPayloadDB(tx, req.Viewport, req.Prefs)
	if err != nil {
		return nil, err
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	overwriteID := strings.TrimSpace(req.OverwriteID)
	if overwriteID != "" {
		var existing model.CanvasLayoutSummary
		err := tx.QueryRow(`
			SELECT id, name, description, created_at, sort_order FROM canvas_layouts WHERE id = ?
		`, overwriteID).Scan(&existing.ID, &existing.Name, &existing.Description, &existing.CreatedAt, &existing.SortOrder)
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("要覆盖的拓扑视图不存在")
		}
		if err != nil {
			return nil, err
		}

		newName := strings.TrimSpace(req.Name)
		if newName != "" {
			if utf8.RuneCountInString(newName) > 64 {
				return nil, fmt.Errorf("拓扑视图名称不能超过 64 个字符")
			}
			var dup int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM canvas_layouts WHERE name = ? AND id != ?`, newName, overwriteID).Scan(&dup); err != nil {
				return nil, err
			}
			if dup > 0 {
				return nil, fmt.Errorf("已存在同名的拓扑视图，请更换名称或覆盖保存")
			}
			existing.Name = newName
		}
		if desc := strings.TrimSpace(req.Description); desc != "" || newName != "" {
			existing.Description = desc
		}

		if err := execCanvasSingleRow(tx, `
			UPDATE canvas_layouts
			SET name = ?, description = ?, device_count = ?, payload_json = ?, updated_at = ?
			WHERE id = ?
		`, existing.Name, existing.Description, deviceCount, string(payloadBytes), now, overwriteID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`
			INSERT INTO project_meta (key, value) VALUES ('active_canvas_layout_id', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value
		`, overwriteID); err != nil {
			return nil, err
		}

		existing.DeviceCount = deviceCount
		existing.UpdatedAt = now
		if err := summarizeCanvasLayoutDB(tx, &existing, payload); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		logger.Info("canvas_svc", "Overwrote layout proj=%s id=%s name=%s devices=%d", projectID, overwriteID, existing.Name, deviceCount)
		return &existing, nil
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("请输入拓扑视图名称")
	}
	if utf8.RuneCountInString(name) > 64 {
		return nil, fmt.Errorf("拓扑视图名称不能超过 64 个字符")
	}
	var dup int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM canvas_layouts WHERE name = ?`, name).Scan(&dup); err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, fmt.Errorf("已存在同名的拓扑视图，请更换名称或覆盖保存")
	}

	id := "tlay_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	desc := strings.TrimSpace(req.Description)
	var nextSortOrder int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) + 10 FROM canvas_layouts`).Scan(&nextSortOrder); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`
		INSERT INTO canvas_layouts (id, name, description, device_count, payload_json, sort_order, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, id, name, desc, deviceCount, string(payloadBytes), nextSortOrder, now, now); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`
		INSERT INTO project_meta (key, value) VALUES ('active_canvas_layout_id', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, id); err != nil {
		return nil, err
	}

	summary := model.CanvasLayoutSummary{
		ID:          id,
		Name:        name,
		Description: desc,
		DeviceCount: deviceCount,
		SortOrder:   nextSortOrder,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := summarizeCanvasLayoutDB(tx, &summary, payload); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("canvas_svc", "Saved layout proj=%s id=%s name=%s devices=%d", projectID, id, name, deviceCount)
	return &summary, nil
}

// UpdateCanvasLayout updates metadata (name/description) or refreshes the snapshot of a saved topology layout view.
func (s *CanvasService) UpdateCanvasLayout(projectID, layoutID string, req *model.UpdateCanvasLayoutRequest) (*model.CanvasLayoutSummary, error) {
	if req == nil {
		return nil, fmt.Errorf("更新参数不能为空")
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

	var cur model.CanvasLayoutSummary
	var payloadJSON string
	err = tx.QueryRow(`
		SELECT id, name, description, device_count, payload_json, created_at, updated_at, sort_order
		FROM canvas_layouts WHERE id = ?
	`, layoutID).Scan(&cur.ID, &cur.Name, &cur.Description, &cur.DeviceCount, &payloadJSON, &cur.CreatedAt, &cur.UpdatedAt, &cur.SortOrder)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("拓扑视图不存在")
	}
	if err != nil {
		return nil, err
	}

	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" {
			return nil, fmt.Errorf("拓扑视图名称不能为空")
		}
		if utf8.RuneCountInString(trimmed) > 64 {
			return nil, fmt.Errorf("拓扑视图名称不能超过 64 个字符")
		}
		var dup int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM canvas_layouts WHERE name = ? AND id != ?`, trimmed, layoutID).Scan(&dup); err != nil {
			return nil, err
		}
		if dup > 0 {
			return nil, fmt.Errorf("已存在同名的拓扑视图，请更换名称或覆盖保存")
		}
		cur.Name = trimmed
	}
	if req.Description != nil {
		cur.Description = strings.TrimSpace(*req.Description)
	}
	if req.UpdateSnapshot {
		payload, deviceCount, err := s.captureCanvasLayoutPayloadDB(tx, req.Viewport, req.Prefs)
		if err != nil {
			return nil, err
		}
		rawBytes, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		payloadJSON = string(rawBytes)
		cur.DeviceCount = deviceCount
	}

	cur.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := execCanvasSingleRow(tx, `
		UPDATE canvas_layouts
		SET name = ?, description = ?, device_count = ?, payload_json = ?, updated_at = ?
		WHERE id = ?
	`, cur.Name, cur.Description, cur.DeviceCount, payloadJSON, cur.UpdatedAt, layoutID); err != nil {
		return nil, err
	}
	payload, err := decodeCanvasLayoutPayload(payloadJSON)
	if err != nil {
		return nil, fmt.Errorf("解析拓扑视图数据失败: %w", err)
	}
	if err := summarizeCanvasLayoutDB(tx, &cur, payload); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &cur, nil
}

// ReorderCanvasLayouts persists a user-defined display order for saved layout views.
// Missing ids keep their relative order after the supplied sequence.
func (s *CanvasService) ReorderCanvasLayouts(projectID string, ids []string) ([]model.CanvasLayoutSummary, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("拓扑视图排序列表不能为空")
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

	rows, err := tx.Query(`SELECT id FROM canvas_layouts ORDER BY sort_order ASC, created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	var existingIDs []string
	existingSet := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		existingIDs = append(existingIDs, id)
		existingSet[id] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	ordered := make([]string, 0, len(existingIDs))
	seen := make(map[string]bool, len(existingIDs))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		if !existingSet[id] {
			return nil, fmt.Errorf("拓扑视图不存在: %s", id)
		}
		seen[id] = true
		ordered = append(ordered, id)
	}
	if len(ordered) == 0 {
		return nil, fmt.Errorf("拓扑视图排序列表不能为空")
	}
	for _, id := range existingIDs {
		if !seen[id] {
			seen[id] = true
			ordered = append(ordered, id)
		}
	}
	for index, id := range ordered {
		if _, err := tx.Exec(`UPDATE canvas_layouts SET sort_order = ? WHERE id = ?`, (index+1)*10, id); err != nil {
			return nil, err
		}
	}

	list, err := s.listCanvasLayoutsDB(tx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("canvas_svc", "Reordered layouts proj=%s count=%d", projectID, len(ordered))
	return list, nil
}

func requireCanvasObject(raw json.RawMessage, keys ...string) error {
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		return fmt.Errorf("需要 JSON 对象")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, key := range keys {
		value, ok := fields[key]
		if !ok || strings.TrimSpace(string(value)) == "null" {
			return fmt.Errorf("缺少有效的 %s 字段", key)
		}
	}
	return nil
}

func validateCanvasViewport(vp model.CanvasViewport) error {
	for _, value := range []float64{vp.TX, vp.TY, vp.Zoom} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("画布视口坐标和缩放必须为有限数值")
		}
	}
	if vp.Zoom < 0.1 || vp.Zoom > 5.0 {
		return fmt.Errorf("画布视口缩放值无效: %v", vp.Zoom)
	}
	return nil
}

func decodeCanvasViewport(raw string) (*model.CanvasViewport, error) {
	if err := requireCanvasObject(json.RawMessage(raw), "tx", "ty", "zoom"); err != nil {
		return nil, fmt.Errorf("画布视口 JSON 损坏: %w", err)
	}
	var vp model.CanvasViewport
	if err := json.Unmarshal([]byte(raw), &vp); err != nil {
		return nil, fmt.Errorf("画布视口 JSON 损坏: %w", err)
	}
	if err := validateCanvasViewport(vp); err != nil {
		return nil, err
	}
	return &vp, nil
}

func decodeCanvasLayoutPayload(raw string) (model.CanvasLayoutPayload, error) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") || !json.Valid([]byte(trimmed)) {
		return model.CanvasLayoutPayload{}, fmt.Errorf("拓扑视图 JSON 损坏")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &fields); err != nil {
		return model.CanvasLayoutPayload{}, err
	}
	// Decode only canonical fields. Struct JSON decoding is case-insensitive,
	// whereas the raw-object validation below is case-sensitive. Mixing the two
	// would allow aliases to replace validated arrays and break their alignment.
	for field := range fields {
		for _, canonical := range []string{"positions", "annotations", "viewport", "prefs"} {
			if field != canonical && strings.EqualFold(field, canonical) {
				return model.CanvasLayoutPayload{}, fmt.Errorf("拓扑视图字段名无效: %s", field)
			}
		}
	}
	for _, key := range []string{"positions", "annotations"} {
		value, ok := fields[key]
		if !ok || !strings.HasPrefix(strings.TrimSpace(string(value)), "[") {
			return model.CanvasLayoutPayload{}, fmt.Errorf("拓扑视图缺少有效的 %s 数组", key)
		}
	}
	var payload model.CanvasLayoutPayload
	if err := json.Unmarshal(fields["positions"], &payload.Positions); err != nil {
		return model.CanvasLayoutPayload{}, err
	}
	if err := json.Unmarshal(fields["annotations"], &payload.Annotations); err != nil {
		return model.CanvasLayoutPayload{}, err
	}
	payload.Prefs = fields["prefs"]
	var positionItems, annotationItems []json.RawMessage
	if err := json.Unmarshal(fields["positions"], &positionItems); err != nil {
		return model.CanvasLayoutPayload{}, err
	}
	if err := json.Unmarshal(fields["annotations"], &annotationItems); err != nil {
		return model.CanvasLayoutPayload{}, err
	}
	seenDevices := make(map[string]bool)
	for i, pos := range payload.Positions {
		if err := requireCanvasObject(positionItems[i], "device_id", "on_canvas", "canvas_x", "canvas_y"); err != nil {
			return model.CanvasLayoutPayload{}, fmt.Errorf("拓扑视图位置 %d 损坏: %w", i+1, err)
		}
		if strings.TrimSpace(pos.DeviceID) == "" || seenDevices[pos.DeviceID] {
			return model.CanvasLayoutPayload{}, fmt.Errorf("拓扑视图包含空白或重复设备 ID")
		}
		seenDevices[pos.DeviceID] = true
	}
	seenAnnotations := make(map[string]bool)
	for i, ann := range payload.Annotations {
		if err := requireCanvasObject(annotationItems[i], "id", "kind", "x", "y", "width", "height"); err != nil {
			return model.CanvasLayoutPayload{}, fmt.Errorf("拓扑视图标注 %d 损坏: %w", i+1, err)
		}
		if strings.TrimSpace(ann.ID) == "" || seenAnnotations[ann.ID] || strings.TrimSpace(ann.Kind) == "" || ann.Width <= 0 || ann.Height <= 0 {
			return model.CanvasLayoutPayload{}, fmt.Errorf("拓扑视图包含无效或重复标注")
		}
		if err := validateCanvasAnnotation(ann); err != nil {
			return model.CanvasLayoutPayload{}, err
		}
		seenAnnotations[ann.ID] = true
	}
	if rawViewport, exists := fields["viewport"]; exists {
		viewport, err := decodeCanvasViewport(string(rawViewport))
		if err != nil {
			return model.CanvasLayoutPayload{}, err
		}
		payload.Viewport = viewport
	}
	if _, err := decodeCanvasPrefs(payload.Prefs); err != nil {
		return model.CanvasLayoutPayload{}, fmt.Errorf("拓扑视图包含损坏的显示配置 JSON: %w", err)
	}
	return payload, nil
}

// ApplyCanvasLayout restores device canvas coordinates/colors, annotations, viewport, and display preferences from a saved layout view.
func (s *CanvasService) ApplyCanvasLayout(projectID, layoutID string) (*model.ApplyCanvasLayoutResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var summary model.CanvasLayoutSummary
	var payloadJSON string
	err = tx.QueryRow(`
		SELECT id, name, description, device_count, payload_json, created_at, updated_at, sort_order
		FROM canvas_layouts WHERE id = ?
	`, layoutID).Scan(&summary.ID, &summary.Name, &summary.Description, &summary.DeviceCount, &payloadJSON, &summary.CreatedAt, &summary.UpdatedAt, &summary.SortOrder)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("拓扑视图不存在")
	}
	if err != nil {
		return nil, err
	}

	payload, err := decodeCanvasLayoutPayload(payloadJSON)
	if err != nil {
		return nil, fmt.Errorf("解析拓扑视图数据失败: %w", err)
	}

	type devGuard struct {
		formFactor   string
		chassisReady int
	}
	existingDevs := make(map[string]devGuard)
	devRows, err := tx.Query(`SELECT id, form_factor, chassis_ready FROM project_devices`)
	if err != nil {
		return nil, err
	}
	for devRows.Next() {
		var did, ff string
		var ready int
		if err := devRows.Scan(&did, &ff, &ready); err != nil {
			_ = devRows.Close()
			return nil, err
		}
		existingDevs[did] = devGuard{formFactor: ff, chassisReady: ready}
	}
	if err := devRows.Err(); err != nil {
		_ = devRows.Close()
		return nil, err
	}
	_ = devRows.Close()

	now := time.Now().Format("2006-01-02 15:04:05")
	appliedCount := 0
	skippedCount := 0
	for _, pos := range payload.Positions {
		g, exists := existingDevs[pos.DeviceID]
		if !exists {
			skippedCount++
			continue
		}
		onCanvas := pos.OnCanvas
		if onCanvas && g.formFactor == "chassis" && g.chassisReady == 0 {
			onCanvas = false
		}
		if _, err := tx.Exec(`
			UPDATE project_devices
			SET on_canvas = ?, canvas_x = ?, canvas_y = ?, canvas_color = ?, updated_at = ?
			WHERE id = ?
		`, boolToInt(onCanvas), pos.CanvasX, pos.CanvasY, pos.CanvasColor, now, pos.DeviceID); err != nil {
			return nil, err
		}
		appliedCount++
	}

	if payload.Annotations != nil {
		if _, err := tx.Exec(`DELETE FROM canvas_annotations`); err != nil {
			return nil, err
		}
		for _, ann := range payload.Annotations {
			linkedID := strings.TrimSpace(ann.LinkedDeviceID)
			if linkedID != "" {
				if _, ok := existingDevs[linkedID]; !ok {
					linkedID = ""
					ann.LinkLabel = ""
				}
			}
			annID := strings.TrimSpace(ann.ID)
			if annID == "" {
				annID = "ann_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
			}
			if _, err := tx.Exec(`
				INSERT INTO canvas_annotations (
					id, kind, title, content, x, y, width, height,
					bg_color, border_color, text_color, linked_device_id, link_label,
					z_index, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, annID, ann.Kind, ann.Title, ann.Content, ann.X, ann.Y, ann.Width, ann.Height,
				ann.BgColor, ann.BorderColor, ann.TextColor, linkedID, ann.LinkLabel,
				ann.ZIndex, ann.CreatedAt, ann.UpdatedAt); err != nil {
				return nil, err
			}
		}
	}

	currentPrefs, err := s.readPrefsMetaDB(tx)
	if err != nil {
		return nil, fmt.Errorf("读取画布配置失败: %w", err)
	}
	mergedPrefs, shouldWritePrefs, err := mergeAppliedLayoutPrefs(currentPrefs, payload.Prefs)
	if err != nil {
		return nil, fmt.Errorf("合并画布配置失败: %w", err)
	}
	if shouldWritePrefs {
		if len(mergedPrefs) > 0 {
			if _, err := tx.Exec(`
				INSERT INTO project_meta (key, value) VALUES ('canvas_prefs', ?)
				ON CONFLICT(key) DO UPDATE SET value = excluded.value
			`, string(mergedPrefs)); err != nil {
				return nil, err
			}
		} else {
			if _, err := tx.Exec(`DELETE FROM project_meta WHERE key = 'canvas_prefs'`); err != nil {
				return nil, err
			}
		}
	}

	if _, err := tx.Exec(`
		INSERT INTO project_meta (key, value) VALUES ('active_canvas_layout_id', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, layoutID); err != nil {
		return nil, err
	}

	if err := summarizeCanvasLayoutDB(tx, &summary, payload); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	logger.Info("canvas_svc", "Applied layout proj=%s id=%s name=%s applied=%d skipped=%d", projectID, layoutID, summary.Name, appliedCount, skippedCount)
	return &model.ApplyCanvasLayoutResult{
		Layout:         summary,
		AppliedDevices: appliedCount,
		SkippedDevices: skippedCount,
		Viewport:       nil,
		Prefs:          mergedPrefs,
	}, nil
}

// DeleteCanvasLayout deletes a saved topology layout view.
func (s *CanvasService) DeleteCanvasLayout(projectID, layoutID string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`DELETE FROM canvas_layouts WHERE id = ?`, layoutID)
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("拓扑视图不存在")
	}
	if _, err := tx.Exec(`DELETE FROM project_meta WHERE key = 'active_canvas_layout_id' AND value = ?`, layoutID); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveCanvasViewport persists per-project canvas pan/zoom coordinates in project_meta.
func (s *CanvasService) SaveCanvasViewport(projectID string, vp model.CanvasViewport) error {
	if err := validateCanvasViewport(vp); err != nil {
		return err
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(vp)
	if err != nil {
		return err
	}
	_, err = pdb.Exec(`
		INSERT INTO project_meta (key, value) VALUES ('canvas_viewport', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, string(raw))
	return err
}

// ListAnnotations returns all canvas annotations & external schematic nodes for a project.
func (s *CanvasService) ListAnnotations(projectID string) ([]model.CanvasAnnotation, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}
	return s.listAnnotationsDB(pdb)
}

func (s *CanvasService) listAnnotationsDB(pdb canvasReader) ([]model.CanvasAnnotation, error) {
	rows, err := pdb.Query(`
		SELECT id, kind, title, content, x, y, width, height,
		       bg_color, border_color, text_color, linked_device_id, link_label,
		       z_index, created_at, updated_at
		FROM canvas_annotations
		ORDER BY z_index ASC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []model.CanvasAnnotation{}
	for rows.Next() {
		var a model.CanvasAnnotation
		if err := rows.Scan(
			&a.ID, &a.Kind, &a.Title, &a.Content, &a.X, &a.Y, &a.Width, &a.Height,
			&a.BgColor, &a.BorderColor, &a.TextColor, &a.LinkedDeviceID, &a.LinkLabel,
			&a.ZIndex, &a.CreatedAt, &a.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if err := validateCanvasAnnotation(a); err != nil {
			return nil, fmt.Errorf("画布标注 %s 数据损坏: %w", a.ID, err)
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

// validateCanvasAnnotation checks values shared by requests and stored snapshots.
func validateCanvasAnnotation(ann model.CanvasAnnotation) error {
	if _, err := normalizeAnnotationKind(ann.Kind); err != nil {
		return err
	}
	if strings.TrimSpace(ann.Title) == "" && strings.TrimSpace(ann.Content) == "" {
		return fmt.Errorf("标注标题或内容不能同时为空")
	}
	for _, value := range []float64{ann.X, ann.Y, ann.Width, ann.Height} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("标注坐标和尺寸必须为有限数值")
		}
	}
	if ann.Width <= 0 || ann.Height <= 0 {
		return fmt.Errorf("标注宽高必须大于零")
	}
	return nil
}

func validateAnnotationDevice(q canvasReader, linkedID string) error {
	if linkedID == "" {
		return nil
	}
	var exists int
	if err := q.QueryRow("SELECT 1 FROM project_devices WHERE id = ?", linkedID).Scan(&exists); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("标注关联设备不存在或已删除: %s", linkedID)
		}
		return fmt.Errorf("检查标注关联设备失败: %w", err)
	}
	return nil
}

// CreateAnnotation creates a new D5 canvas annotation or external schematic node.
func (s *CanvasService) CreateAnnotation(projectID string, req *model.CanvasAnnotation) (*model.CanvasAnnotation, error) {
	if req == nil {
		return nil, fmt.Errorf("创建标注参数不能为空")
	}
	kind, err := normalizeAnnotationKind(req.Kind)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.Title)
	content := strings.TrimSpace(req.Content)
	if title == "" && content == "" {
		return nil, fmt.Errorf("标注标题或内容不能同时为空")
	}

	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	w, h := req.Width, req.Height
	defW, defH := defaultAnnotationSize(kind)
	if w <= 0 {
		w = defW
	}
	if h <= 0 {
		h = defH
	}
	zIdx := req.ZIndex
	if zIdx == 0 {
		if kind == "box" {
			zIdx = 4
		} else {
			zIdx = 12
		}
	}

	id := "ann_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	now := time.Now().Format("2006-01-02 15:04:05")
	out := &model.CanvasAnnotation{
		ID:             id,
		Kind:           kind,
		Title:          title,
		Content:        content,
		X:              req.X,
		Y:              req.Y,
		Width:          w,
		Height:         h,
		BgColor:        strings.TrimSpace(req.BgColor),
		BorderColor:    strings.TrimSpace(req.BorderColor),
		TextColor:      strings.TrimSpace(req.TextColor),
		LinkedDeviceID: strings.TrimSpace(req.LinkedDeviceID),
		LinkLabel:      strings.TrimSpace(req.LinkLabel),
		ZIndex:         zIdx,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	if err := validateCanvasAnnotation(*out); err != nil {
		return nil, err
	}
	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := validateAnnotationDevice(tx, out.LinkedDeviceID); err != nil {
		return nil, err
	}
	_, err = tx.Exec(`
		INSERT INTO canvas_annotations (
			id, kind, title, content, x, y, width, height,
			bg_color, border_color, text_color, linked_device_id, link_label,
			z_index, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, out.ID, out.Kind, out.Title, out.Content, out.X, out.Y, out.Width, out.Height,
		out.BgColor, out.BorderColor, out.TextColor, out.LinkedDeviceID, out.LinkLabel,
		out.ZIndex, out.CreatedAt, out.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	logger.Info("canvas_svc", "Created annotation proj=%s id=%s kind=%s", projectID, out.ID, out.Kind)
	return out, nil
}

// UpdateAnnotation updates attributes or coordinates of a canvas annotation.
func (s *CanvasService) UpdateAnnotation(projectID, annID string, req *model.CanvasAnnotationPatch) (*model.CanvasAnnotation, error) {
	if req == nil {
		return nil, fmt.Errorf("更新参数不能为空")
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

	var cur model.CanvasAnnotation
	err = tx.QueryRow(`
		SELECT id, kind, title, content, x, y, width, height,
		       bg_color, border_color, text_color, linked_device_id, link_label,
		       z_index, created_at, updated_at
		FROM canvas_annotations WHERE id = ?
	`, annID).Scan(
		&cur.ID, &cur.Kind, &cur.Title, &cur.Content, &cur.X, &cur.Y, &cur.Width, &cur.Height,
		&cur.BgColor, &cur.BorderColor, &cur.TextColor, &cur.LinkedDeviceID, &cur.LinkLabel,
		&cur.ZIndex, &cur.CreatedAt, &cur.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("画布标注不存在")
	}
	if err != nil {
		return nil, err
	}

	if req.Kind != nil && strings.TrimSpace(*req.Kind) != "" {
		k, kErr := normalizeAnnotationKind(*req.Kind)
		if kErr != nil {
			return nil, kErr
		}
		cur.Kind = k
	}
	if req.Title != nil {
		cur.Title = strings.TrimSpace(*req.Title)
	}
	if req.Content != nil {
		cur.Content = strings.TrimSpace(*req.Content)
	}
	if req.Width != nil {
		cur.Width = *req.Width
	}
	if req.Height != nil {
		cur.Height = *req.Height
	}
	if req.ZIndex != nil {
		cur.ZIndex = *req.ZIndex
	}
	if req.X != nil {
		cur.X = *req.X
	}
	if req.Y != nil {
		cur.Y = *req.Y
	}
	if req.BgColor != nil {
		cur.BgColor = strings.TrimSpace(*req.BgColor)
	}
	if req.BorderColor != nil {
		cur.BorderColor = strings.TrimSpace(*req.BorderColor)
	}
	if req.TextColor != nil {
		cur.TextColor = strings.TrimSpace(*req.TextColor)
	}
	if req.LinkedDeviceID != nil {
		cur.LinkedDeviceID = strings.TrimSpace(*req.LinkedDeviceID)
	}
	if req.LinkLabel != nil {
		cur.LinkLabel = strings.TrimSpace(*req.LinkLabel)
	}
	cur.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")

	if err := validateCanvasAnnotation(cur); err != nil {
		return nil, err
	}
	if err := validateAnnotationDevice(tx, cur.LinkedDeviceID); err != nil {
		return nil, err
	}
	err = execCanvasSingleRow(tx, `
		UPDATE canvas_annotations SET
			kind=?, title=?, content=?, x=?, y=?, width=?, height=?,
			bg_color=?, border_color=?, text_color=?, linked_device_id=?, link_label=?,
			z_index=?, updated_at=?
		WHERE id=?
	`, cur.Kind, cur.Title, cur.Content, cur.X, cur.Y, cur.Width, cur.Height,
		cur.BgColor, cur.BorderColor, cur.TextColor, cur.LinkedDeviceID, cur.LinkLabel,
		cur.ZIndex, cur.UpdatedAt, annID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &cur, nil
}

// DeleteAnnotation deletes a canvas annotation or external schematic node.
func (s *CanvasService) DeleteAnnotation(projectID, annID string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	res, err := pdb.Exec(`DELETE FROM canvas_annotations WHERE id = ?`, annID)
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("画布标注不存在")
	}
	return nil
}
