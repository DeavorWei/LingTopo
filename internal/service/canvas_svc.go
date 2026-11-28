package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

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

// GetCanvasState returns saved canvas viewport and all D5 annotations/schematic nodes.
func (s *CanvasService) GetCanvasState(projectID string) (*model.CanvasState, error) {
	pdb, err := s.projMgr.GetProjectDB(projectID)
	if err != nil {
		return nil, err
	}

	var vp *model.CanvasViewport
	var vpJSON string
	if err := pdb.QueryRow(`SELECT value FROM project_meta WHERE key = 'canvas_viewport'`).Scan(&vpJSON); err == nil && strings.TrimSpace(vpJSON) != "" {
		var parsed model.CanvasViewport
		if json.Unmarshal([]byte(vpJSON), &parsed) == nil && parsed.Zoom >= 0.1 {
			vp = &parsed
		}
	}

	anns, err := s.listAnnotationsDB(pdb)
	if err != nil {
		return nil, err
	}
	return &model.CanvasState{
		Viewport:    vp,
		Annotations: anns,
	}, nil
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
