package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// CanvasService manages canvas-only visual state (saved viewport + D5 annotations/external schematic nodes).
// These objects are intentionally isolated from project_links, BOM, racks, and health checks.
type CanvasService struct {
	projMgr *database.ProjectDBManager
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

	vp := s.readViewportMetaDB(pdb)
	prefs := s.readPrefsMetaDB(pdb)
	activeLayoutID := s.readActiveLayoutMetaDB(pdb)

	layouts, err := s.listCanvasLayoutsDB(pdb)
	if err != nil {
		return nil, err
	}

	anns, err := s.listAnnotationsDB(pdb)
	if err != nil {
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

func (s *CanvasService) readViewportMetaDB(pdb *sql.DB) *model.CanvasViewport {
	var vpJSON string
	if err := pdb.QueryRow(`SELECT value FROM project_meta WHERE key = 'canvas_viewport'`).Scan(&vpJSON); err == nil && strings.TrimSpace(vpJSON) != "" {
		var parsed model.CanvasViewport
		if json.Unmarshal([]byte(vpJSON), &parsed) == nil && parsed.Zoom >= 0.1 {
			return &parsed
		}
	}
	return nil
}

func (s *CanvasService) readPrefsMetaDB(pdb *sql.DB) json.RawMessage {
	var raw string
	if err := pdb.QueryRow(`SELECT value FROM project_meta WHERE key = 'canvas_prefs'`).Scan(&raw); err == nil {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "{") && json.Valid([]byte(trimmed)) {
			return json.RawMessage(trimmed)
		}
	}
	return nil
}

func (s *CanvasService) readActiveLayoutMetaDB(pdb *sql.DB) string {
	var id string
	if err := pdb.QueryRow(`SELECT value FROM project_meta WHERE key = 'active_canvas_layout_id'`).Scan(&id); err == nil {
		return strings.TrimSpace(id)
	}
	return ""
}

// SaveCanvasPrefs persists per-project canvas visual preferences in project_meta.
func (s *CanvasService) SaveCanvasPrefs(projectID string, rawPrefs json.RawMessage) error {
	trimmed := strings.TrimSpace(string(rawPrefs))
	if !strings.HasPrefix(trimmed, "{") || !json.Valid([]byte(trimmed)) {
		return fmt.Errorf("无效的画布显示配置 JSON")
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

func (s *CanvasService) listCanvasLayoutsDB(pdb *sql.DB) ([]model.CanvasLayoutSummary, error) {
	rows, err := pdb.Query(`
		SELECT id, name, description, device_count, created_at, updated_at
		FROM canvas_layouts
		ORDER BY updated_at DESC, created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []model.CanvasLayoutSummary{}
	for rows.Next() {
		var item model.CanvasLayoutSummary
		if err := rows.Scan(
			&item.ID, &item.Name, &item.Description, &item.DeviceCount, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// ListCanvasLayouts returns all saved topology layout views and the active layout ID for a project.
func (s *CanvasService) ListCanvasLayouts(projectID string) ([]model.CanvasLayoutSummary, string, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, "", err
	}
	list, err := s.listCanvasLayoutsDB(pdb)
	if err != nil {
		return nil, "", err
	}
	return list, s.readActiveLayoutMetaDB(pdb), nil
}

func (s *CanvasService) captureCanvasLayoutPayloadDB(
	pdb *sql.DB,
	reqViewport *model.CanvasViewport,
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

	anns, err := s.listAnnotationsDB(pdb)
	if err != nil {
		return model.CanvasLayoutPayload{}, 0, err
	}

	var vp *model.CanvasViewport
	if reqViewport != nil && reqViewport.Zoom >= 0.1 && reqViewport.Zoom <= 5.0 {
		vpCopy := *reqViewport
		vp = &vpCopy
	} else {
		vp = s.readViewportMetaDB(pdb)
	}

	var prefs json.RawMessage
	trimmedPrefs := strings.TrimSpace(string(reqPrefs))
	if strings.HasPrefix(trimmedPrefs, "{") && json.Valid([]byte(trimmedPrefs)) {
		prefs = json.RawMessage(trimmedPrefs)
	} else {
		prefs = s.readPrefsMetaDB(pdb)
	}

	return model.CanvasLayoutPayload{
		Positions:   positions,
		Viewport:    vp,
		Annotations: anns,
		Prefs:       prefs,
	}, onCanvasCount, nil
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

	payload, deviceCount, err := s.captureCanvasLayoutPayloadDB(pdb, req.Viewport, req.Prefs)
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
		err := pdb.QueryRow(`
			SELECT id, name, description, created_at FROM canvas_layouts WHERE id = ?
		`, overwriteID).Scan(&existing.ID, &existing.Name, &existing.Description, &existing.CreatedAt)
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
			if err := pdb.QueryRow(`SELECT COUNT(*) FROM canvas_layouts WHERE name = ? AND id != ?`, newName, overwriteID).Scan(&dup); err != nil {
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

		if _, err := pdb.Exec(`
			UPDATE canvas_layouts
			SET name = ?, description = ?, device_count = ?, payload_json = ?, updated_at = ?
			WHERE id = ?
		`, existing.Name, existing.Description, deviceCount, string(payloadBytes), now, overwriteID); err != nil {
			return nil, err
		}
		_, _ = pdb.Exec(`
			INSERT INTO project_meta (key, value) VALUES ('active_canvas_layout_id', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value
		`, overwriteID)

		existing.DeviceCount = deviceCount
		existing.UpdatedAt = now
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
	if err := pdb.QueryRow(`SELECT COUNT(*) FROM canvas_layouts WHERE name = ?`, name).Scan(&dup); err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, fmt.Errorf("已存在同名的拓扑视图，请更换名称或覆盖保存")
	}

	id := "tlay_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	desc := strings.TrimSpace(req.Description)
	if _, err := pdb.Exec(`
		INSERT INTO canvas_layouts (id, name, description, device_count, payload_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, id, name, desc, deviceCount, string(payloadBytes), now, now); err != nil {
		return nil, err
	}
	_, _ = pdb.Exec(`
		INSERT INTO project_meta (key, value) VALUES ('active_canvas_layout_id', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, id)

	logger.Info("canvas_svc", "Saved layout proj=%s id=%s name=%s devices=%d", projectID, id, name, deviceCount)
	return &model.CanvasLayoutSummary{
		ID:          id,
		Name:        name,
		Description: desc,
		DeviceCount: deviceCount,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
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

	var cur model.CanvasLayoutSummary
	var payloadJSON string
	err = pdb.QueryRow(`
		SELECT id, name, description, device_count, payload_json, created_at, updated_at
		FROM canvas_layouts WHERE id = ?
	`, layoutID).Scan(&cur.ID, &cur.Name, &cur.Description, &cur.DeviceCount, &payloadJSON, &cur.CreatedAt, &cur.UpdatedAt)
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
		if err := pdb.QueryRow(`SELECT COUNT(*) FROM canvas_layouts WHERE name = ? AND id != ?`, trimmed, layoutID).Scan(&dup); err != nil {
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
		payload, deviceCount, err := s.captureCanvasLayoutPayloadDB(pdb, req.Viewport, req.Prefs)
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
	if _, err := pdb.Exec(`
		UPDATE canvas_layouts
		SET name = ?, description = ?, device_count = ?, payload_json = ?, updated_at = ?
		WHERE id = ?
	`, cur.Name, cur.Description, cur.DeviceCount, payloadJSON, cur.UpdatedAt, layoutID); err != nil {
		return nil, err
	}
	return &cur, nil
}

// ApplyCanvasLayout restores device canvas coordinates/colors, annotations, viewport, and display preferences from a saved layout view.
func (s *CanvasService) ApplyCanvasLayout(projectID, layoutID string) (*model.ApplyCanvasLayoutResult, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	var summary model.CanvasLayoutSummary
	var payloadJSON string
	err = pdb.QueryRow(`
		SELECT id, name, description, device_count, payload_json, created_at, updated_at
		FROM canvas_layouts WHERE id = ?
	`, layoutID).Scan(&summary.ID, &summary.Name, &summary.Description, &summary.DeviceCount, &payloadJSON, &summary.CreatedAt, &summary.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("拓扑视图不存在")
	}
	if err != nil {
		return nil, err
	}

	var payload model.CanvasLayoutPayload
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		return nil, fmt.Errorf("解析拓扑视图数据失败: %w", err)
	}

	tx, err := pdb.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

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

	if payload.Viewport != nil && payload.Viewport.Zoom >= 0.1 && payload.Viewport.Zoom <= 5.0 {
		vpBytes, _ := json.Marshal(payload.Viewport)
		if _, err := tx.Exec(`
			INSERT INTO project_meta (key, value) VALUES ('canvas_viewport', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value
		`, string(vpBytes)); err != nil {
			return nil, err
		}
	}

	trimmedPrefs := strings.TrimSpace(string(payload.Prefs))
	if strings.HasPrefix(trimmedPrefs, "{") && json.Valid([]byte(trimmedPrefs)) {
		if _, err := tx.Exec(`
			INSERT INTO project_meta (key, value) VALUES ('canvas_prefs', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value
		`, trimmedPrefs); err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(`
		INSERT INTO project_meta (key, value) VALUES ('active_canvas_layout_id', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, layoutID); err != nil {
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
		Viewport:       payload.Viewport,
		Prefs:          payload.Prefs,
	}, nil
}

// DeleteCanvasLayout deletes a saved topology layout view.
func (s *CanvasService) DeleteCanvasLayout(projectID, layoutID string) error {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	res, err := pdb.Exec(`DELETE FROM canvas_layouts WHERE id = ?`, layoutID)
	if err != nil {
		return err
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return fmt.Errorf("拓扑视图不存在")
	}
	_, _ = pdb.Exec(`DELETE FROM project_meta WHERE key = 'active_canvas_layout_id' AND value = ?`, layoutID)
	return nil
}

// SaveCanvasViewport persists per-project canvas pan/zoom coordinates in project_meta.
func (s *CanvasService) SaveCanvasViewport(projectID string, vp model.CanvasViewport) error {
	if vp.Zoom < 0.1 || vp.Zoom > 5.0 {
		return fmt.Errorf("无效的画布缩放倍率: %.2f", vp.Zoom)
	}
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(vp)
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

func (s *CanvasService) listAnnotationsDB(pdb *sql.DB) ([]model.CanvasAnnotation, error) {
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
		list = append(list, a)
	}
	return list, rows.Err()
}

// CreateAnnotation creates a new D5 canvas annotation or external schematic node.
func (s *CanvasService) CreateAnnotation(projectID string, req *model.CanvasAnnotation) (*model.CanvasAnnotation, error) {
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

	_, err = pdb.Exec(`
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

	var cur model.CanvasAnnotation
	err = pdb.QueryRow(`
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
	if req.Width != nil && *req.Width > 0 {
		cur.Width = *req.Width
	}
	if req.Height != nil && *req.Height > 0 {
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

	_, err = pdb.Exec(`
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
	if rows, _ := res.RowsAffected(); rows == 0 {
		return fmt.Errorf("画布标注不存在")
	}
	return nil
}
