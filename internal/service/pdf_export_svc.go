package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// PDFExportService detects local Chromium/Edge/Chrome and renders landscape vector PDFs with an engineering title block.
type PDFExportService struct {
	projSvc    *ProjectService
	rackSvc    *RackService
	exportsDir string
}

func NewPDFExportService(projSvc *ProjectService, exportsDir string) *PDFExportService {
	return &PDFExportService{
		projSvc:    projSvc,
		exportsDir: exportsDir,
	}
}

func (s *PDFExportService) SetRackService(rackSvc *RackService) {
	s.rackSvc = rackSvc
}

// DetectHeadlessBrowser probes standard Windows paths and PATH for Chrome or Edge.
func DetectHeadlessBrowser() (string, bool) {
	candidates := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		candidates = append(candidates,
			filepath.Join(localApp, `Microsoft\Edge\Application\msedge.exe`),
			filepath.Join(localApp, `Google\Chrome\Application\chrome.exe`),
		)
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, true
		}
	}
	for _, bin := range []string{"msedge", "chrome", "chromium"} {
		if p, err := exec.LookPath(bin); err == nil {
			return p, true
		}
	}
	return "", false
}

// PDFExportRequest carries topology SVG or high-DPI PNG data URL and paper size (A4/A3/A2/A1/A0).
type PDFExportRequest struct {
	ImageDataURL string `json:"image_data_url"`
	SVGMarkup    string `json:"svg_markup"`
	PaperSize    string `json:"paper_size"` // A4 | A3 | A2 | A1 | A0
	RoomFilter   string `json:"room_filter,omitempty"`
}

func resolvePaperCSSSize(paperSize string) string {
	switch strings.ToUpper(strings.TrimSpace(paperSize)) {
	case "A4":
		return "297mm 210mm"
	case "A2":
		return "594mm 420mm"
	case "A1":
		return "841mm 594mm"
	case "A0":
		return "1189mm 841mm"
	default:
		return "420mm 297mm" // A3 landscape
	}
}

// fileURLForPath keeps spaces, Unicode, #, ? and % inside the local path.
func fileURLForPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("解析 PDF 临时文件路径失败: %w", err)
	}
	slashPath := filepath.ToSlash(abs)
	u := url.URL{Scheme: "file"}
	if strings.HasPrefix(slashPath, "//") {
		parts := strings.SplitN(strings.TrimPrefix(slashPath, "//"), "/", 2)
		u.Host = parts[0]
		if len(parts) == 2 {
			u.Path = "/" + parts[1]
		}
	} else {
		if !strings.HasPrefix(slashPath, "/") {
			slashPath = "/" + slashPath // Windows drive letter
		}
		u.Path = slashPath
	}
	return u.String(), nil
}

type pdfCommandOutput struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *pdfCommandOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *pdfCommandOutput) Bytes() []byte {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]byte(nil), o.buf.Bytes()...)
}

// runPDFCommand bounds both process exit and inherited output pipes. The platform
// helper contains descendants before execution and also cleans up an exited
// browser's remaining children, which CommandContext alone cannot do.
func runPDFCommand(ctx context.Context, browserBin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, browserBin, args...)
	cmd.WaitDelay = 2 * time.Second
	tree, err := newPDFProcessTree(cmd)
	if err != nil {
		return nil, err
	}
	defer tree.close()
	cmd.Cancel = tree.terminate
	var out pdfCommandOutput
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := tree.start(); err != nil {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		return out.Bytes(), err
	}
	err = cmd.Wait()
	cleanupErr := tree.terminate()
	if ctx.Err() != nil {
		err = errors.Join(ctx.Err(), err)
	}
	if cleanupErr != nil {
		err = errors.Join(err, fmt.Errorf("终止 PDF 浏览器进程树失败: %w", cleanupErr))
	}
	return out.Bytes(), err
}

// RenderTopologyPDF renders a standard engineering framed landscape PDF via local headless Edge/Chrome.
func (s *PDFExportService) RenderTopologyPDF(projectID string, req PDFExportRequest) ([]byte, string, error) {
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}
	settings, err := s.projSvc.GetProjectSettings(projectID)
	if err != nil {
		return nil, "", fmt.Errorf("读取工程图签设置失败: %w", err)
	}
	var tb *model.TitleBlockConfig
	if settings != nil {
		tbCopy := settings.TitleBlock
		tb = &tbCopy
	}

	browserBin, ok := DetectHeadlessBrowser()
	if !ok {
		return nil, "", fmt.Errorf("未在本机检测到 Chrome 或 Microsoft Edge 浏览器，请先使用高清 PNG 或矢量 SVG 导出")
	}
	paperCSS := resolvePaperCSSSize(req.PaperSize)

	id := strings.ReplaceAll(uuid.NewString()[:10], "-", "")
	htmlPath := filepath.Join(s.exportsDir, fmt.Sprintf("topo_%s.html", id))
	pdfPath := filepath.Join(s.exportsDir, fmt.Sprintf("topo_%s.pdf", id))
	defer func() {
		_ = os.Remove(htmlPath)
		_ = os.Remove(pdfPath)
	}()

	htmlContent := buildEngineeringFrameHTML(proj, tb, paperCSS, "物理拓扑架构图", req.SVGMarkup, req.ImageDataURL)
	if err := os.WriteFile(htmlPath, []byte(htmlContent), 0644); err != nil {
		return nil, "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	fileURL, err := fileURLForPath(htmlPath)
	if err != nil {
		return nil, "", err
	}
	out, err := runPDFCommand(ctx, browserBin,
		"--headless",
		"--disable-gpu",
		"--no-sandbox",
		"--no-pdf-header-footer",
		"--print-to-pdf="+pdfPath,
		fileURL,
	)
	if err != nil {
		logger.Warn("pdf_export", "Headless print-to-pdf failed: %v, out=%s", err, string(out))
		return nil, "", fmt.Errorf("调用本机无头浏览器生成 PDF 失败: %w", err)
	}

	pdfBytes, err := os.ReadFile(pdfPath)
	if err != nil || len(pdfBytes) == 0 {
		return nil, "", fmt.Errorf("未生成有效的 PDF 文件")
	}

	safeName := sanitizeFilename(proj.Name)
	if safeName == "" {
		safeName = projectID
	}
	dlName := fmt.Sprintf("%s_物理拓扑架构图_%s.pdf", safeName, time.Now().Format("20060102_1504"))
	logger.Info("pdf_export", "Exported vector PDF proj=%s size=%dB via %s", projectID, len(pdfBytes), filepath.Base(browserBin))
	return pdfBytes, dlName, nil
}

// ExportRackElevationSVG exports rack elevation vector SVG markup (A11).
func (s *PDFExportService) ExportRackElevationSVG(projectID, roomFilter string) ([]byte, string, error) {
	if s.rackSvc == nil {
		return nil, "", fmt.Errorf("机柜服务未初始化")
	}
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}
	settings, err := s.projSvc.GetProjectSettings(projectID)
	if err != nil {
		return nil, "", fmt.Errorf("读取工程图签设置失败: %w", err)
	}
	racks, err := s.rackSvc.ListRacks(projectID)
	if err != nil {
		return nil, "", err
	}
	var tb *model.TitleBlockConfig
	if settings != nil {
		tbCopy := settings.TitleBlock
		tb = &tbCopy
	}
	svg := BuildRackElevationSVG(proj, tb, racks, roomFilter)
	safeName := sanitizeFilename(proj.Name)
	if safeName == "" {
		safeName = projectID
	}
	dlName := fmt.Sprintf("%s_机柜立面布置图_%s.svg", safeName, time.Now().Format("20060102_1504"))
	return []byte(svg), dlName, nil
}

// RenderRackElevationPDF renders a standalone engineering rack elevation PDF via local headless Edge/Chrome (A11).
func (s *PDFExportService) RenderRackElevationPDF(projectID, roomFilter, paperSize string) ([]byte, string, error) {
	if s.rackSvc == nil {
		return nil, "", fmt.Errorf("机柜服务未初始化")
	}
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}
	settings, err := s.projSvc.GetProjectSettings(projectID)
	if err != nil {
		return nil, "", fmt.Errorf("读取工程图签设置失败: %w", err)
	}
	racks, err := s.rackSvc.ListRacks(projectID)
	if err != nil {
		return nil, "", err
	}
	var tb *model.TitleBlockConfig
	if settings != nil {
		tbCopy := settings.TitleBlock
		tb = &tbCopy
	}

	browserBin, ok := DetectHeadlessBrowser()
	if !ok {
		return nil, "", fmt.Errorf("未在本机检测到 Chrome 或 Microsoft Edge 浏览器，请先使用矢量 SVG 导出")
	}
	svg := BuildRackElevationSVG(proj, tb, racks, roomFilter)
	paperCSS := resolvePaperCSSSize(paperSize)

	id := strings.ReplaceAll(uuid.NewString()[:10], "-", "")
	htmlPath := filepath.Join(s.exportsDir, fmt.Sprintf("rack_%s.html", id))
	pdfPath := filepath.Join(s.exportsDir, fmt.Sprintf("rack_%s.pdf", id))
	defer func() {
		_ = os.Remove(htmlPath)
		_ = os.Remove(pdfPath)
	}()

	defaultTitle := "机柜立面安装布置图"
	if strings.TrimSpace(roomFilter) != "" {
		defaultTitle = fmt.Sprintf("机柜立面安装布置图（%s）", roomFilter)
	}
	htmlContent := buildEngineeringFrameHTML(proj, tb, paperCSS, defaultTitle, svg, "")
	if err := os.WriteFile(htmlPath, []byte(htmlContent), 0644); err != nil {
		return nil, "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	fileURL, err := fileURLForPath(htmlPath)
	if err != nil {
		return nil, "", err
	}
	out, err := runPDFCommand(ctx, browserBin,
		"--headless",
		"--disable-gpu",
		"--no-sandbox",
		"--no-pdf-header-footer",
		"--print-to-pdf="+pdfPath,
		fileURL,
	)
	if err != nil {
		logger.Warn("pdf_export", "Headless rack print-to-pdf failed: %v, out=%s", err, string(out))
		return nil, "", fmt.Errorf("调用本机无头浏览器生成机柜立面 PDF 失败: %w", err)
	}

	pdfBytes, err := os.ReadFile(pdfPath)
	if err != nil || len(pdfBytes) == 0 {
		return nil, "", fmt.Errorf("未生成有效的机柜立面 PDF 文件")
	}

	safeName := sanitizeFilename(proj.Name)
	if safeName == "" {
		safeName = projectID
	}
	dlName := fmt.Sprintf("%s_机柜立面布置图_%s.pdf", safeName, time.Now().Format("20060102_1504"))
	return pdfBytes, dlName, nil
}

// BuildRackElevationSVG generates clean, crisp, self-contained vector SVG of cabinet elevations (A11).
func BuildRackElevationSVG(proj *model.ProjectRegistry, tb *model.TitleBlockConfig, racks []model.ProjectCabinet, roomFilter string) string {
	filter := strings.TrimSpace(roomFilter)
	var filtered []model.ProjectCabinet
	for _, r := range racks {
		if filter != "" && !strings.EqualFold(strings.TrimSpace(r.Room), filter) {
			continue
		}
		filtered = append(filtered, r)
	}

	if len(filtered) == 0 {
		return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 300" width="800" height="300"><rect width="800" height="300" fill="#ffffff" stroke="#cbd5e1"/><text x="400" y="150" text-anchor="middle" font-size="16" fill="#64748b" font-family="Microsoft YaHei, sans-serif">暂无符合条件的机柜立面数据（%s）</text></svg>`, html.EscapeString(proj.Name))
	}

	cols := 4
	if len(filtered) < cols {
		cols = len(filtered)
	}
	if cols < 1 {
		cols = 1
	}

	rackW := 240
	gapX := 36
	gapY := 44
	padX := 32
	padY := 48
	uPx := 13
	headerH := 42
	footerH := 34

	// Compute max U per row of cabinets
	rows := (len(filtered) + cols - 1) / cols
	rowHeights := make([]int, rows)
	for r := 0; r < rows; r++ {
		maxU := 42
		for c := 0; c < cols; c++ {
			idx := r*cols + c
			if idx >= len(filtered) {
				break
			}
			if filtered[idx].TotalU > maxU {
				maxU = filtered[idx].TotalU
			}
		}
		rowHeights[r] = headerH + maxU*uPx + footerH
	}

	totalW := padX*2 + cols*rackW + (cols-1)*gapX
	totalH := padY * 2
	for r, h := range rowHeights {
		totalH += h
		if r < rows-1 {
			totalH += gapY
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" style="background:#ffffff;font-family:'Microsoft YaHei',sans-serif;">`, totalW, totalH, totalW, totalH)
	title := fmt.Sprintf("%s — 机柜立面安装布置图 (%d 个机柜)", html.EscapeString(proj.Name), len(filtered))
	if filter != "" {
		title = fmt.Sprintf("%s / %s — 机柜立面安装布置图 (%d 个机柜)", html.EscapeString(proj.Name), html.EscapeString(filter), len(filtered))
	}
	fmt.Fprintf(&b, `<text x="%d" y="28" font-size="15" font-weight="700" fill="#0f172a">%s</text>`, padX, title)

	fillForCat := func(dv model.RackDeviceSlot) (string, string) {
		if dv.HasConflict {
			return "#fee2e2", "#b91c1c"
		}
		if dv.FormFactor == "chassis" || strings.Contains(dv.Role, "核心") {
			return "#1e3a8a", "#ffffff"
		}
		switch dv.Category {
		case "Firewall":
			return "#ffedd5", "#9a3412"
		case "Router":
			return "#d1fae5", "#065f46"
		case "Server":
			return "#ede9fe", "#5b21b6"
		case "Accessory":
			return "#e2e8f0", "#334155"
		default:
			return "#dbeafe", "#1e40af"
		}
	}

	curY := padY
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			idx := r*cols + c
			if idx >= len(filtered) {
				break
			}
			cab := filtered[idx]
			x := padX + c*(rackW+gapX)
			maxU := cab.TotalU
			if maxU <= 0 {
				maxU = 42
			}
			bodyH := maxU * uPx

			// Cabinet frame & header
			fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" fill="#f8fafc" stroke="#334155" stroke-width="1.5" rx="4"/>`, x, curY, rackW, headerH+bodyH+footerH)
			fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" fill="#1e293b" rx="4"/>`, x, curY, rackW, headerH)
			fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="12" font-weight="700" fill="#ffffff">%s · %s</text>`, x+10, curY+17, html.EscapeString(cab.Room), html.EscapeString(cab.Cabinet))
			fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="10" fill="#94a3b8">%dU 机柜 (%s)</text>`, x+10, curY+32, maxU, html.EscapeString(emptyFallback(cab.Region, "默认区域")))

			gridTop := curY + headerH
			rulerW := 26
			slotX := x + rulerW
			slotW := rackW - rulerW - 6

			for u := 1; u <= maxU; u++ {
				uy := gridTop + (maxU-u)*uPx
				fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#e2e8f0" stroke-width="0.6"/>`, x, uy+uPx, x+rackW, uy+uPx)
				if u == 1 || u%5 == 0 || u == maxU {
					fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="end" font-size="8" fill="#64748b">%02d</text>`, x+rulerW-4, uy+uPx-3, u)
				}
			}

			for _, dv := range cab.Devices {
				if dv.UStart <= 0 || dv.UHeight <= 0 {
					continue
				}
				uEnd := dv.UStart + dv.UHeight - 1
				if uEnd > maxU {
					uEnd = maxU
				}
				dy := gridTop + (maxU-uEnd)*uPx + 1
				dh := (uEnd-dv.UStart+1)*uPx - 2
				if dh < 8 {
					dh = 8
				}
				bg, fg := fillForCat(dv)
				drawX := slotX
				drawW := slotW
				maxRunes := 26
				fontSize := "9"
				switch model.NormalizeRackSlot(dv.RackSlot) {
				case model.RackSlotLeft:
					drawW = (slotW - 2) / 2
					maxRunes = 13
					fontSize = "7.5"
				case model.RackSlotRight:
					halfW := (slotW - 2) / 2
					drawX = slotX + halfW + 2
					drawW = slotW - halfW - 2
					maxRunes = 13
					fontSize = "7.5"
				}
				stroke := "#475569"
				if dv.HasConflict {
					stroke = "#dc2626"
				}
				fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" fill="%s" stroke="%s" stroke-width="0.8" rx="2"/>`, drawX, dy, drawW, dh, bg, stroke)
				lbl := dv.Hostname
				if dv.UHeight >= 2 && model.NormalizeRackSlot(dv.RackSlot) == model.RackSlotFull {
					lbl = fmt.Sprintf("%s [%s]", dv.Hostname, dv.Model)
				}
				if len([]rune(lbl)) > maxRunes {
					runes := []rune(lbl)
					lbl = string(runes[:maxRunes-1]) + "…"
				}
				fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="%s" font-weight="600" fill="%s">%s</text>`, drawX+4, dy+dh/2+3, fontSize, fg, html.EscapeString(lbl))
			}

			fy := gridTop + bodyH
			fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" fill="#f1f5f9"/>`, x, fy, rackW, footerH)
			fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="9.5" font-weight="600" fill="#0f172a">已用 %dU/%dU · %d台</text>`, x+8, fy+14, cab.UsedU, maxU, cab.DeviceCount)
			fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="9" fill="#475569">功耗 %.0fW · 承重 %.1fkg</text>`, x+8, fy+27, cab.TotalPowerW, cab.TotalWeightKg)
		}
		curY += rowHeights[r] + gapY
	}
	b.WriteString(`</svg>`)
	return b.String()
}

var (
	reSVGScriptBlock = regexp.MustCompile(`(?is)<\s*script\b[^>]*>.*?<\s*/\s*script\s*>|<\s*script\b[^>]*\/?>`)
	reSVGIframeBlock = regexp.MustCompile(`(?is)<\s*(?:iframe|object|embed|meta|link)\b[^>]*>.*?<\s*/\s*(?:iframe|object|embed|meta|link)\s*>|<\s*(?:iframe|object|embed|meta|link)\b[^>]*\/?>`)
	reSVGEventAttr   = regexp.MustCompile(`(?is)\s+on[a-z0-9_-]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	// RE2 has no backreferences, so quoted/unquoted values are captured via separate branches.
	reSVGAnyHref  = regexp.MustCompile(`(?is)((?:xlink:)?(?:href|src)\s*=\s*)(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reSVGStyleURL = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)'"]*))\s*\)`)
)

// unsafeSVGURI reports whether a URI value (href/src/url()) is dangerous after decoding HTML
// entities, so `&#106;avascript:` and similar encodings cannot smuggle a scheme past the filter.
func unsafeSVGURI(raw string) bool {
	t := strings.TrimSpace(strings.ToLower(html.UnescapeString(raw)))
	if strings.HasPrefix(t, "javascript:") || strings.HasPrefix(t, "vbscript:") || strings.HasPrefix(t, "file:") {
		return true
	}
	if strings.HasPrefix(t, "data:") && !strings.HasPrefix(t, "data:image/") {
		return true
	}
	return false
}

// firstNonEmptyGroup returns the first non-empty capture starting at idx.
func firstNonEmptyGroup(sub []string, idx int) string {
	for i := idx; i < len(sub); i++ {
		if sub[i] != "" {
			return sub[i]
		}
	}
	return ""
}

// sanitizeSVGMarkupOnce performs a single sanitization pass over uploaded SVG before headless
// rendering. foreignObject blocks are intentionally PRESERVED (draw.io/Inkscape text labels live
// inside them): their inner scripts, event handlers, iframe/object/embed/meta/link tags and
// dangerous URIs are stripped by the generic rules below just like any other SVG content.
func sanitizeSVGMarkupOnce(raw string) string {
	s := reSVGScriptBlock.ReplaceAllString(raw, "")
	s = reSVGIframeBlock.ReplaceAllString(s, "")
	s = reSVGEventAttr.ReplaceAllString(s, "")
	s = reSVGAnyHref.ReplaceAllStringFunc(s, func(m string) string {
		sub := reSVGAnyHref.FindStringSubmatch(m)
		if len(sub) == 5 {
			val := firstNonEmptyGroup(sub, 2)
			if unsafeSVGURI(val) {
				return sub[1] + `"#"`
			}
		}
		return m
	})
	s = reSVGStyleURL.ReplaceAllStringFunc(s, func(m string) string {
		sub := reSVGStyleURL.FindStringSubmatch(m)
		if len(sub) == 4 {
			val := firstNonEmptyGroup(sub, 1)
			if unsafeSVGURI(val) {
				return "url(#)"
			}
		}
		return m
	})
	return s
}

// sanitizeSVGMarkup sanitizes repeatedly until the output is stable (defence in depth against
// decomposed / nested payloads that only surface after earlier strips).
func sanitizeSVGMarkup(raw string) string {
	s := raw
	for i := 0; i < 5; i++ {
		next := sanitizeSVGMarkupOnce(s)
		if next == s {
			return s
		}
		s = next
	}
	return s
}

func buildEngineeringFrameHTML(proj *model.ProjectRegistry, tb *model.TitleBlockConfig, paperCSS, defaultTitle, svgMarkup, imageDataURL string) string {
	var bodyGraphic string
	if strings.TrimSpace(svgMarkup) != "" && strings.Contains(svgMarkup, "<svg") {
		bodyGraphic = sanitizeSVGMarkup(svgMarkup)
	} else {
		bodyGraphic = fmt.Sprintf(`<img src="%s" style="max-width:100%%;max-height:100%%;object-fit:contain;" />`, html.EscapeString(imageDataURL))
	}

	company := ""
	logoURL := ""
	drawingTitle := defaultTitle
	drawingNo := ""
	designer := emptyFallback(proj.Author, "-")
	reviewer := "-"
	approver := "-"
	drawDate := time.Now().Format("2006-01-02")

	if tb != nil {
		if strings.TrimSpace(tb.Company) != "" {
			company = tb.Company
		}
		if isSafeRasterLogoDataURL(tb.LogoDataURL) {
			logoURL = strings.TrimSpace(tb.LogoDataURL)
		}
		if strings.TrimSpace(tb.DrawingTitle) != "" {
			drawingTitle = tb.DrawingTitle
		}
		if strings.TrimSpace(tb.DrawingNo) != "" {
			drawingNo = tb.DrawingNo
		}
		if strings.TrimSpace(tb.Designer) != "" {
			designer = tb.Designer
		}
		if strings.TrimSpace(tb.Reviewer) != "" {
			reviewer = tb.Reviewer
		}
		if strings.TrimSpace(tb.Approver) != "" {
			approver = tb.Approver
		}
		if strings.TrimSpace(tb.Date) != "" {
			drawDate = tb.Date
		}
	}

	logoHTML := ""
	if logoURL != "" {
		logoHTML = fmt.Sprintf(`<div class="cell logo-cell"><img src="%s" alt="Logo" style="max-height:42px;max-width:110px;object-fit:contain;" /></div>`, html.EscapeString(logoURL))
	} else if company != "" {
		logoHTML = fmt.Sprintf(`<div class="cell"><span class="lbl">承建/设计单位</span><span class="val">%s</span></div>`, html.EscapeString(company))
	}

	codeVer := fmt.Sprintf("%s (%s)", emptyFallback(proj.ProjectCode, "LLD"), emptyFallback(proj.Version, "v1.0"))
	if drawingNo != "" {
		codeVer = fmt.Sprintf("%s · %s", drawingNo, emptyFallback(proj.Version, "v1.0"))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8" />
<style>
  @page { size: %s; margin: 10mm; }
  * { box-sizing: border-box; margin: 0; padding: 0; font-family: "Microsoft YaHei", sans-serif; }
  body { width: 100vw; height: 100vh; display: flex; flex-direction: column; border: 2px solid #0f172a; padding: 8px; }
  .canvas-box { flex: 1; display: flex; align-items: center; justify-content: center; overflow: hidden; padding: 12px; }
  .canvas-box svg { max-width: 100%%; max-height: 100%%; width: auto; height: auto; }
  .title-bar { min-height: 58px; border-top: 2px solid #0f172a; display: flex; font-size: 11px; }
  .cell { flex: 1; border-right: 1px solid #334155; display: flex; flex-direction: column; justify-content: center; padding: 4px 8px; }
  .cell.wide { flex: 1.8; }
  .cell.logo-cell { flex: 0 0 120px; align-items: center; }
  .cell:last-child { border-right: none; }
  .lbl { color: #64748b; font-size: 9.5px; }
  .val { color: #0f172a; font-weight: 700; font-size: 12px; margin-top: 2px; }
</style>
</head>
<body>
  <div class="canvas-box">%s</div>
  <div class="title-bar">
    %s
    <div class="cell wide"><span class="lbl">工程项目 / 图纸名称</span><span class="val">%s — %s</span></div>
    <div class="cell"><span class="lbl">建设单位 / 客户</span><span class="val">%s</span></div>
    <div class="cell"><span class="lbl">图号 / 版本</span><span class="val">%s</span></div>
    <div class="cell"><span class="lbl">设计 / 校核 / 审核</span><span class="val">%s / %s / %s</span></div>
    <div class="cell"><span class="lbl">出图日期</span><span class="val">%s</span></div>
  </div>
</body>
</html>`,
		paperCSS,
		bodyGraphic,
		logoHTML,
		html.EscapeString(proj.Name),
		html.EscapeString(drawingTitle),
		html.EscapeString(emptyFallback(proj.Customer, "-")),
		html.EscapeString(codeVer),
		html.EscapeString(designer),
		html.EscapeString(reviewer),
		html.EscapeString(approver),
		html.EscapeString(drawDate),
	)
}
