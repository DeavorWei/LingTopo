package service

import (
	"context"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// PDFExportService detects local Chromium/Edge/Chrome and renders landscape vector PDFs with an engineering title block.
type PDFExportService struct {
	projSvc    *ProjectService
	exportsDir string
}

func NewPDFExportService(projSvc *ProjectService, exportsDir string) *PDFExportService {
	return &PDFExportService{
		projSvc:    projSvc,
		exportsDir: exportsDir,
	}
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

// PDFExportRequest carries topology SVG or high-DPI PNG data URL and paper size.
type PDFExportRequest struct {
	ImageDataURL string `json:"image_data_url"`
	SVGMarkup    string `json:"svg_markup"`
	PaperSize    string `json:"paper_size"` // A3 | A4
}

// RenderTopologyPDF renders a standard engineering framed landscape PDF via local headless Edge/Chrome.
func (s *PDFExportService) RenderTopologyPDF(projectID string, req PDFExportRequest) ([]byte, string, error) {
	browserBin, ok := DetectHeadlessBrowser()
	if !ok {
		return nil, "", fmt.Errorf("未在本机检测到 Chrome 或 Microsoft Edge 浏览器，请先使用高清 PNG 或矢量 SVG 导出")
	}
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}

	paper := "A3 landscape"
	if strings.EqualFold(req.PaperSize, "A4") {
		paper = "A4 landscape"
	}

	id := strings.ReplaceAll(uuid.NewString()[:10], "-", "")
	htmlPath := filepath.Join(s.exportsDir, fmt.Sprintf("topo_%s.html", id))
	pdfPath := filepath.Join(s.exportsDir, fmt.Sprintf("topo_%s.pdf", id))
	defer func() {
		_ = os.Remove(htmlPath)
		_ = os.Remove(pdfPath)
	}()

	htmlContent := buildEngineeringFrameHTML(proj, paper, req.SVGMarkup, req.ImageDataURL)
	if err := os.WriteFile(htmlPath, []byte(htmlContent), 0644); err != nil {
		return nil, "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	fileURL := "file:///" + filepath.ToSlash(htmlPath)
	cmd := exec.CommandContext(ctx, browserBin,
		"--headless",
		"--disable-gpu",
		"--no-sandbox",
		"--no-pdf-header-footer",
		"--print-to-pdf="+pdfPath,
		fileURL,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		logger.Warn("pdf_export", "Headless print-to-pdf failed: %v, out=%s", err, string(out))
		return nil, "", fmt.Errorf("调用本机无头浏览器生成 PDF 失败: %v", err)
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

func buildEngineeringFrameHTML(proj *model.ProjectRegistry, paper, svgMarkup, imageDataURL string) string {
	var bodyGraphic string
	if strings.TrimSpace(svgMarkup) != "" && strings.Contains(svgMarkup, "<svg") {
		bodyGraphic = svgMarkup
	} else {
		bodyGraphic = fmt.Sprintf(`<img src="%s" style="max-width:100%%;max-height:100%%;object-fit:contain;" />`, html.EscapeString(imageDataURL))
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
  .title-bar { height: 56px; border-top: 2px solid #0f172a; display: grid; grid-template-columns: 3fr 2fr 1.5fr 1.5fr 1.5fr; font-size: 12px; }
  .cell { border-right: 1px solid #334155; display: flex; flex-direction: column; justify-content: center; padding: 4px 10px; }
  .cell:last-child { border-right: none; }
  .lbl { color: #64748b; font-size: 10px; }
  .val { color: #0f172a; font-weight: 700; font-size: 13px; margin-top: 2px; }
</style>
</head>
<body>
  <div class="canvas-box">%s</div>
  <div class="title-bar">
    <div class="cell"><span class="lbl">工程项目名称</span><span class="val">%s</span></div>
    <div class="cell"><span class="lbl">建设单位 / 客户</span><span class="val">%s</span></div>
    <div class="cell"><span class="lbl">项目编号 / 版本</span><span class="val">%s (%s)</span></div>
    <div class="cell"><span class="lbl">设计人</span><span class="val">%s</span></div>
    <div class="cell"><span class="lbl">出图日期</span><span class="val">%s</span></div>
  </div>
</body>
</html>`,
		paper,
		bodyGraphic,
		html.EscapeString(proj.Name),
		html.EscapeString(emptyFallback(proj.Customer, "-")),
		html.EscapeString(emptyFallback(proj.ProjectCode, "LLD")),
		html.EscapeString(emptyFallback(proj.Version, "v1.0")),
		html.EscapeString(emptyFallback(proj.Author, "-")),
		time.Now().Format("2006-01-02"),
	)
}
