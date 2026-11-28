package service

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
)

// ExportCenterService handles one-click delivery package ZIP generation (A10) and per-project export history persistence.
type ExportCenterService struct {
	exportsDir string
	projSvc    *ProjectService
	lldSvc     *LLDExportService
	pdfSvc     *PDFExportService
	devSvc     *DeviceService
	linkSvc    *LinkService
	rackSvc    *RackService
	mu         sync.Mutex
}

func NewExportCenterService(
	exportsDir string,
	projSvc *ProjectService,
	lldSvc *LLDExportService,
	pdfSvc *PDFExportService,
	devSvc *DeviceService,
	linkSvc *LinkService,
	rackSvc *RackService,
) *ExportCenterService {
	return &ExportCenterService{
		exportsDir: exportsDir,
		projSvc:    projSvc,
		lldSvc:     lldSvc,
		pdfSvc:     pdfSvc,
		devSvc:     devSvc,
		linkSvc:    linkSvc,
		rackSvc:    rackSvc,
	}
}

func (s *ExportCenterService) projectHistoryDir(projectID string) string {
	safe := sanitizeFilename(filepath.Base(projectID))
	if safe == "" {
		safe = "unknown"
	}
	return filepath.Join(s.exportsDir, "history", safe)
}

func (s *ExportCenterService) historyIndexPath(projectID string) string {
	return filepath.Join(s.projectHistoryDir(projectID), "history.json")
}

// RecordFileExport saves a copy of an exported artifact under exports/history/<projectID>/ and updates history.json (capped at 20).
func (s *ExportCenterService) RecordFileExport(projectID, kind, filename string, data []byte) (*model.ExportHistoryItem, error) {
	if len(data) == 0 || strings.TrimSpace(projectID) == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	dir := s.projectHistoryDir(projectID)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}

	id := "exp_" + strings.ReplaceAll(uuid.NewString()[:10], "-", "")
	safeName := sanitizeFilename(filepath.Base(filename))
	if safeName == "" {
		safeName = id + ".bin"
	}
	diskName := id + "_" + safeName
	fullPath := filepath.Join(dir, diskName)
	if err := os.WriteFile(fullPath, data, 0644); err != nil {
		return nil, err
	}

	item := model.ExportHistoryItem{
		ID:        id,
		ProjectID: projectID,
		Kind:      kind,
		Filename:  filename,
		DiskName:  diskName,
		SizeBytes: int64(len(data)),
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	items, _ := s.loadHistoryLocked(projectID)
	items = append([]model.ExportHistoryItem{item}, items...)
	if len(items) > 20 {
		for _, old := range items[20:] {
			if old.DiskName != "" {
				_ = os.Remove(filepath.Join(dir, old.DiskName))
			}
		}
		items = items[:20]
	}
	if err := s.saveHistoryLocked(projectID, items); err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *ExportCenterService) loadHistoryLocked(projectID string) ([]model.ExportHistoryItem, error) {
	raw, err := os.ReadFile(s.historyIndexPath(projectID))
	if err != nil {
		return []model.ExportHistoryItem{}, nil
	}
	var items []model.ExportHistoryItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return []model.ExportHistoryItem{}, nil
	}
	if items == nil {
		return []model.ExportHistoryItem{}, nil
	}
	return items, nil
}

func (s *ExportCenterService) saveHistoryLocked(projectID string, items []model.ExportHistoryItem) error {
	b, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.historyIndexPath(projectID), b, 0644)
}

// ListExportHistory lists recent export history entries (newest first).
func (s *ExportCenterService) ListExportHistory(projectID string) ([]model.ExportHistoryItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.loadHistoryLocked(projectID)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].CreatedAt > items[j].CreatedAt
	})
	return items, nil
}

// ReadExportHistoryFile reads the stored artifact bytes for download.
func (s *ExportCenterService) ReadExportHistoryFile(projectID, historyID string) ([]byte, string, error) {
	s.mu.Lock()
	items, _ := s.loadHistoryLocked(projectID)
	s.mu.Unlock()

	for _, it := range items {
		if it.ID == historyID {
			if it.DiskName == "" || strings.Contains(it.DiskName, "..") {
				return nil, "", fmt.Errorf("无效的历史文件名")
			}
			full := filepath.Join(s.projectHistoryDir(projectID), filepath.Base(it.DiskName))
			data, err := os.ReadFile(full)
			if err != nil {
				return nil, "", fmt.Errorf("历史导出文件已丢失: %w", err)
			}
			return data, it.Filename, nil
		}
	}
	return nil, "", fmt.Errorf("未找到指定的导出记录")
}

// DeleteExportHistoryItem deletes a stored export history record and its artifact file.
func (s *ExportCenterService) DeleteExportHistoryItem(projectID, historyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	items, _ := s.loadHistoryLocked(projectID)
	var kept []model.ExportHistoryItem
	found := false
	for _, it := range items {
		if it.ID == historyID {
			found = true
			if it.DiskName != "" && !strings.Contains(it.DiskName, "..") {
				_ = os.Remove(filepath.Join(s.projectHistoryDir(projectID), filepath.Base(it.DiskName)))
			}
			continue
		}
		kept = append(kept, it)
	}
	if !found {
		return fmt.Errorf("未找到指定的导出记录")
	}
	if kept == nil {
		kept = []model.ExportHistoryItem{}
	}
	return s.saveHistoryLocked(projectID, kept)
}

// BuildDeliveryPackage generates a single-click ZIP delivery bundle (A10).
func (s *ExportCenterService) BuildDeliveryPackage(projectID string, opts model.DeliveryPackageOptions) ([]byte, string, error) {
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}

	incHealth := opts.IncludeHealthSheet == nil || *opts.IncludeHealthSheet
	incPorts := opts.IncludePortAllocSheet == nil || *opts.IncludePortAllocSheet
	incLabels := opts.IncludeCableLabelsSheet == nil || *opts.IncludeCableLabelsSheet

	lldBytes, lldName, err := s.lldSvc.GenerateLLDWorkbook(projectID, LLDExportOptions{
		TopologyPNGDataURL:      opts.TopologyPNGDataURL,
		IncludeHealthSheet:      incHealth,
		IncludePortAllocSheet:   incPorts,
		IncludeCableLabelsSheet: incLabels,
		OpticSpareRatio:         opts.OpticSpareRatio,
		CableSpareRatio:         opts.CableSpareRatio,
	})
	if err != nil {
		return nil, "", fmt.Errorf("打包生成 LLD 台账失败: %w", err)
	}

	var labelsBytes []byte
	var labelsName string
	if incLabels {
		labelsBytes, labelsName, err = s.lldSvc.ExportCableLabelsXLSX(projectID)
		if err != nil {
			return nil, "", fmt.Errorf("打包生成跳线标签表失败: %w", err)
		}
	}

	rackSVGBytes, rackSVGName, _ := s.pdfSvc.ExportRackElevationSVG(projectID, "")
	ltopoPath, ltopoName, _ := s.projSvc.ExportProjectFile(projectID)
	var ltopoBytes []byte
	if strings.TrimSpace(ltopoPath) != "" {
		ltopoBytes, _ = os.ReadFile(ltopoPath)
	}
	devices, _ := s.devSvc.ListDevices(projectID)
	links, _ := s.linkSvc.ListLinks(projectID)
	racks, _ := s.rackSvc.ListRacks(projectID)

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)

	addEntry := func(name string, payload []byte) {
		if len(payload) == 0 {
			return
		}
		w, wErr := zw.Create(name)
		if wErr != nil {
			return
		}
		_, _ = w.Write(payload)
	}

	var manifestLines []string
	manifestLines = append(manifestLines,
		fmt.Sprintf("工程名称: %s", proj.Name),
		fmt.Sprintf("项目编号: %s | 版本: %s", emptyFallback(proj.ProjectCode, "-"), emptyFallback(proj.Version, "v1.0")),
		fmt.Sprintf("建设单位: %s | 设计人: %s", emptyFallback(proj.Customer, "-"), emptyFallback(proj.Author, "-")),
		fmt.Sprintf("打包时间: %s", time.Now().Format("2006-01-02 15:04:05")),
		fmt.Sprintf("工程规模: 设备 %d 台 / 物理链路 %d 条 / 机柜 %d 个", len(devices), len(links), len(racks)),
		"",
		"交付物文件清单:",
	)

	addEntry("01_"+lldName, lldBytes)
	manifestLines = append(manifestLines, fmt.Sprintf("- 01_%s (完整 LLD 台账，含自检报告/全量端口表/跳线标签表)", lldName))

	if len(labelsBytes) > 0 {
		addEntry("02_"+labelsName, labelsBytes)
		manifestLines = append(manifestLines, fmt.Sprintf("- 02_%s (施工跳线标签打印专表)", labelsName))
	}

	if pngBytes := decodeDataURLPNG(opts.TopologyPNGDataURL); len(pngBytes) > 0 {
		pngFile := fmt.Sprintf("03_%s_物理拓扑图.png", sanitizeFilename(proj.Name))
		addEntry(pngFile, pngBytes)
		manifestLines = append(manifestLines, fmt.Sprintf("- %s (高清拓扑架构图)", pngFile))
	}

	if strings.Contains(opts.TopologySVGMarkup, "<svg") {
		svgFile := fmt.Sprintf("04_%s_物理拓扑矢量图.svg", sanitizeFilename(proj.Name))
		addEntry(svgFile, []byte(sanitizeSVGMarkup(opts.TopologySVGMarkup)))
		manifestLines = append(manifestLines, fmt.Sprintf("- %s (可缩放矢量拓扑图)", svgFile))
	}

	if len(rackSVGBytes) > 0 {
		addEntry("05_"+rackSVGName, rackSVGBytes)
		manifestLines = append(manifestLines, fmt.Sprintf("- 05_%s (全项目机柜立面布置矢量图)", rackSVGName))
	}

	if opts.IncludePDF && s.pdfSvc != nil {
		if _, hasBrowser := DetectHeadlessBrowser(); hasBrowser {
			paper := opts.PaperSize
			if strings.TrimSpace(paper) == "" {
				paper = "A3"
			}
			if strings.Contains(opts.TopologySVGMarkup, "<svg") || len(opts.TopologyPNGDataURL) > 0 {
				if pdfBytes, pdfName, pErr := s.pdfSvc.RenderTopologyPDF(projectID, PDFExportRequest{
					ImageDataURL: opts.TopologyPNGDataURL,
					SVGMarkup:    opts.TopologySVGMarkup,
					PaperSize:    paper,
				}); pErr == nil && len(pdfBytes) > 0 {
					addEntry("06_"+pdfName, pdfBytes)
					manifestLines = append(manifestLines, fmt.Sprintf("- 06_%s (工程图框拓扑 PDF)", pdfName))
				}
			}
			if rackPDF, rackPDFName, rErr := s.pdfSvc.RenderRackElevationPDF(projectID, "", paper); rErr == nil && len(rackPDF) > 0 {
				addEntry("07_"+rackPDFName, rackPDF)
				manifestLines = append(manifestLines, fmt.Sprintf("- 07_%s (工程图框机柜立面 PDF)", rackPDFName))
			}
		}
	}

	if len(ltopoBytes) > 0 {
		if ltopoName == "" {
			ltopoName = sanitizeFilename(proj.Name) + ".ltopo"
		}
		addEntry("08_工程源文件_"+ltopoName, ltopoBytes)
		manifestLines = append(manifestLines, fmt.Sprintf("- 08_工程源文件_%s (LingTopo 工程存档文件)", ltopoName))
	}

	addEntry("交付清单_MANIFEST.txt", []byte(strings.Join(manifestLines, "\r\n")+"\r\n"))

	if err := zw.Close(); err != nil {
		return nil, "", fmt.Errorf("关闭交付压缩包失败: %w", err)
	}

	safeName := sanitizeFilename(proj.Name)
	if safeName == "" {
		safeName = projectID
	}
	zipName := fmt.Sprintf("%s_完整交付包_%s.zip", safeName, time.Now().Format("20060102_1504"))
	_, _ = s.RecordFileExport(projectID, "delivery_zip", zipName, zipBuf.Bytes())
	logger.Info("export_center", "Built delivery package proj=%s file=%s size=%dB", projectID, zipName, zipBuf.Len())
	return zipBuf.Bytes(), zipName, nil
}
