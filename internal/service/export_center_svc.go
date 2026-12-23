package service

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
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

// ExportMaintenanceWarning reports incomplete optional delivery content or history
// maintenance after the requested artifact has already been generated in full.
// Callers may deliver the returned bytes/name and surface this warning separately.
// It must never be used for failure to generate required artifact content.
type ExportMaintenanceWarning struct {
	Err error
}

func (w *ExportMaintenanceWarning) Error() string {
	return "导出文件已生成，但交付/历史维护未完成: " + w.Err.Error()
}

func (w *ExportMaintenanceWarning) Unwrap() error { return w.Err }

func exportMaintenanceWarning(err error) error {
	if err == nil {
		return nil
	}
	return &ExportMaintenanceWarning{Err: err}
}

// RecordFileExport saves a copy of an exported artifact under exports/history/<projectID>/ and updates history.json (capped at 20).
func (s *ExportCenterService) RecordFileExport(projectID, kind, filename string, data []byte) (recorded *model.ExportHistoryItem, err error) {
	defer func() { err = exportMaintenanceWarning(err) }()
	if len(data) == 0 || strings.TrimSpace(projectID) == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	dir := s.projectHistoryDir(projectID)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}

	pendingCleanupErr := s.resumeHistoryDeletionsLocked(projectID)
	items, err := s.loadHistoryLocked(projectID)
	if err != nil {
		return nil, errors.Join(pendingCleanupErr, err)
	}
	id := "exp_" + strings.ReplaceAll(uuid.NewString()[:10], "-", "")
	safeName := sanitizeFilename(filepath.Base(filename))
	if safeName == "" {
		safeName = id + ".bin"
	}
	diskName := id + "_" + safeName
	fullPath := filepath.Join(dir, diskName)
	if err := os.WriteFile(fullPath, data, 0644); err != nil {
		_ = os.Remove(fullPath)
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

	items = append([]model.ExportHistoryItem{item}, items...)
	// Publish all records before deleting old artifacts. A failed index write
	// must not destroy previous exports or leave the new artifact untracked.
	if err := s.saveHistoryLocked(projectID, items); err != nil {
		if removeErr := os.Remove(fullPath); removeErr != nil && !os.IsNotExist(removeErr) {
			err = errors.Join(err, fmt.Errorf("清理未登记导出文件失败: %w", removeErr))
		}
		return nil, err
	}
	if len(items) > 20 {
		for _, old := range items[20:] {
			pendingCleanupErr = errors.Join(pendingCleanupErr, s.deleteHistoryItemLocked(projectID, old.ID))
		}
	}
	return &item, pendingCleanupErr
}

func (s *ExportCenterService) loadHistoryLocked(projectID string) ([]model.ExportHistoryItem, error) {
	raw, err := os.ReadFile(s.historyIndexPath(projectID))
	if os.IsNotExist(err) {
		return []model.ExportHistoryItem{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取导出历史失败: %w", err)
	}
	var items []model.ExportHistoryItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("解析导出历史失败: %w", err)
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
	tmp, err := os.CreateTemp(s.projectHistoryDir(projectID), ".history-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	n, writeErr := tmp.Write(b)
	if writeErr == nil && n != len(b) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.historyIndexPath(projectID))
}

// ListExportHistory lists recent export history entries (newest first).
func (s *ExportCenterService) ListExportHistory(projectID string) ([]model.ExportHistoryItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.loadHistoryLocked(projectID)
	if err != nil {
		return nil, err
	}
	deletions, err := s.loadHistoryDeletionsLocked(projectID)
	if err != nil {
		return nil, err
	}
	visible := make([]model.ExportHistoryItem, 0, len(items))
	for _, item := range items {
		if _, deleting := deletions[item.ID]; !deleting && s.historyArtifactAvailable(projectID, item) {
			visible = append(visible, item)
		}
	}
	sort.SliceStable(visible, func(i, j int) bool {
		return visible[i].CreatedAt > visible[j].CreatedAt
	})
	return visible, nil
}

// ReadExportHistoryFile reads the stored artifact bytes for download.
func (s *ExportCenterService) ReadExportHistoryFile(projectID, historyID string) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.loadHistoryLocked(projectID)
	if err != nil {
		return nil, "", err
	}

	deletions, err := s.loadHistoryDeletionsLocked(projectID)
	if err != nil {
		return nil, "", err
	}
	if _, deleting := deletions[historyID]; deleting {
		return nil, "", fmt.Errorf("导出记录正在删除，可重试删除以完成清理")
	}
	for _, it := range items {
		if it.ID == historyID {
			if !s.historyArtifactAvailable(projectID, it) {
				return nil, "", fmt.Errorf("历史导出文件已丢失或损坏")
			}
			full := filepath.Join(s.projectHistoryDir(projectID), filepath.Base(it.DiskName))
			data, err := os.ReadFile(full)
			if err != nil {
				return nil, "", fmt.Errorf("历史导出文件已丢失: %w", err)
			}
			if int64(len(data)) != it.SizeBytes {
				return nil, "", fmt.Errorf("历史导出文件大小与登记不一致")
			}
			return data, it.Filename, nil
		}
	}
	return nil, "", fmt.Errorf("未找到指定的导出记录")
}

// Export deletion intent is durably saved before touching the artifact. Keeping the
// complete item allows a later process to finish even after the index was updated.
type exportHistoryDeletion struct {
	Version   int                     `json:"version"`
	ProjectID string                  `json:"project_id"`
	Item      model.ExportHistoryItem `json:"item"`
}

func historyDeletionKey(historyID string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(historyID)))
}

func (s *ExportCenterService) historyDeletionPath(projectID, historyID string) string {
	return filepath.Join(s.projectHistoryDir(projectID), ".deleting-"+historyDeletionKey(historyID)+".json")
}

func validHistoryDiskName(name string) bool {
	return name != "" && name != "." && !strings.Contains(name, "..") &&
		!strings.ContainsAny(name, "/\\:") && filepath.Base(name) == name && !strings.HasPrefix(name, ".")
}

func (s *ExportCenterService) historyArtifactAvailable(projectID string, item model.ExportHistoryItem) bool {
	if item.ID == "" || item.ProjectID != projectID || strings.TrimSpace(item.Filename) == "" ||
		item.SizeBytes <= 0 || !validHistoryDiskName(item.DiskName) {
		return false
	}
	path := filepath.Join(s.projectHistoryDir(projectID), item.DiskName)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != item.SizeBytes {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

func (s *ExportCenterService) loadHistoryDeletionsLocked(projectID string) (map[string]exportHistoryDeletion, error) {
	pending := make(map[string]exportHistoryDeletion)
	entries, err := os.ReadDir(s.projectHistoryDir(projectID))
	if os.IsNotExist(err) {
		return pending, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取导出删除墓碑失败: %w", err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".deleting-") || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(s.projectHistoryDir(projectID), entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("读取导出删除墓碑 %q 失败: %w", path, err)
		}
		var deletion exportHistoryDeletion
		if err := json.Unmarshal(raw, &deletion); err != nil {
			return nil, fmt.Errorf("解析导出删除墓碑 %q 失败: %w", path, err)
		}
		if deletion.Version != 1 || deletion.ProjectID != projectID || deletion.Item.ProjectID != projectID ||
			deletion.Item.ID == "" || !validHistoryDiskName(deletion.Item.DiskName) ||
			path != s.historyDeletionPath(projectID, deletion.Item.ID) {
			return nil, fmt.Errorf("无效的导出删除墓碑 %q，已保留以便恢复", path)
		}
		pending[deletion.Item.ID] = deletion
	}
	return pending, nil
}

func (s *ExportCenterService) prepareHistoryDeletionLocked(projectID string, item model.ExportHistoryItem) (exportHistoryDeletion, error) {
	deletion := exportHistoryDeletion{Version: 1, ProjectID: projectID, Item: item}
	if item.ID == "" || item.ProjectID != projectID || !validHistoryDiskName(item.DiskName) {
		return deletion, fmt.Errorf("无效的导出删除记录")
	}
	raw, err := json.Marshal(deletion)
	if err != nil {
		return deletion, err
	}
	tmp, err := os.CreateTemp(s.projectHistoryDir(projectID), ".deletion-*.tmp")
	if err != nil {
		return deletion, err
	}
	defer os.Remove(tmp.Name())
	n, writeErr := tmp.Write(raw)
	if writeErr == nil && n != len(raw) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return deletion, fmt.Errorf("持久保存导出删除墓碑失败: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.historyDeletionPath(projectID, item.ID)); err != nil {
		return deletion, fmt.Errorf("发布导出删除墓碑失败: %w", err)
	}
	return deletion, nil
}

// finishHistoryDeletionLocked is restartable at every boundary: isolate, index,
// remove quarantine, remove tombstone. No failure discards its recovery intent.
func (s *ExportCenterService) finishHistoryDeletionLocked(projectID string, deletion exportHistoryDeletion, items []model.ExportHistoryItem) error {
	dir := s.projectHistoryDir(projectID)
	original := filepath.Join(dir, deletion.Item.DiskName)
	quarantine := filepath.Join(dir, ".deleted-"+historyDeletionKey(deletion.Item.ID)+".bin")
	info, err := os.Lstat(original)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("隔离历史导出文件 %q 失败: 不是普通文件，墓碑已保留", original)
		}
		if _, qErr := os.Lstat(quarantine); qErr == nil {
			return fmt.Errorf("隔离历史导出文件失败: 原文件与隔离文件同时存在，墓碑已保留")
		} else if !os.IsNotExist(qErr) {
			return qErr
		}
		if err := os.Rename(original, quarantine); err != nil {
			return fmt.Errorf("隔离历史导出文件 %q 失败，墓碑已保留: %w", original, err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("检查历史导出文件失败，墓碑已保留: %w", err)
	}
	kept := make([]model.ExportHistoryItem, 0, len(items))
	for _, item := range items {
		if item.ID != deletion.Item.ID {
			kept = append(kept, item)
		}
	}
	if err := s.saveHistoryLocked(projectID, kept); err != nil {
		return fmt.Errorf("收尾导出历史索引失败，隔离文件与墓碑已保留: %w", err)
	}
	if err := os.Remove(quarantine); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("清理隔离导出文件失败，墓碑已保留: %w", err)
	}
	if err := os.Remove(s.historyDeletionPath(projectID, deletion.Item.ID)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("清理导出删除墓碑失败，可重试: %w", err)
	}
	return nil
}

func (s *ExportCenterService) deleteHistoryItemLocked(projectID, historyID string) error {
	items, err := s.loadHistoryLocked(projectID)
	if err != nil {
		return err
	}
	pending, err := s.loadHistoryDeletionsLocked(projectID)
	if err != nil {
		return err
	}
	if deletion, ok := pending[historyID]; ok {
		return s.finishHistoryDeletionLocked(projectID, deletion, items)
	}
	for _, item := range items {
		if item.ID == historyID {
			deletion, err := s.prepareHistoryDeletionLocked(projectID, item)
			if err != nil {
				return err
			}
			return s.finishHistoryDeletionLocked(projectID, deletion, items)
		}
	}
	return fmt.Errorf("未找到指定的导出记录")
}

func (s *ExportCenterService) resumeHistoryDeletionsLocked(projectID string) error {
	pending, err := s.loadHistoryDeletionsLocked(projectID)
	if err != nil {
		return err
	}
	var cleanupErr error
	for id := range pending {
		cleanupErr = errors.Join(cleanupErr, s.deleteHistoryItemLocked(projectID, id))
	}
	return cleanupErr
}

// DeleteExportHistoryItem first saves durable deletion intent, then isolates the
// artifact and updates the index. Calling it again resumes a failed deletion.
func (s *ExportCenterService) DeleteExportHistoryItem(projectID, historyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deleteHistoryItemLocked(projectID, historyID)
}

func (s *ExportCenterService) removeHistoryArtifactLocked(projectID, diskName string) error {
	if diskName == "" {
		return nil
	}
	if strings.Contains(diskName, "..") || strings.ContainsAny(diskName, "/\\") || filepath.Base(diskName) != diskName {
		return fmt.Errorf("无效的历史文件名 %q", diskName)
	}
	if err := os.Remove(filepath.Join(s.projectHistoryDir(projectID), diskName)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("清理历史导出文件 %q 失败: %w", diskName, err)
	}
	return nil
}

type deliveryZIPWriter interface {
	Create(string) (io.Writer, error)
	Close() error
}

type deliveryArchiveEntry struct {
	name        string
	payload     []byte
	description string
	required    bool
}

func writeDeliveryEntry(zw deliveryZIPWriter, name string, payload []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return fmt.Errorf("创建交付压缩包条目 %q 失败: %w", name, err)
	}
	n, err := w.Write(payload)
	if err != nil {
		return fmt.Errorf("写入交付压缩包条目 %q 失败: %w", name, err)
	}
	if n != len(payload) {
		return fmt.Errorf("写入交付压缩包条目 %q 不完整 (%d/%d): %w", name, n, len(payload), io.ErrShortWrite)
	}
	return nil
}

// writeDeliveryArchive only lists fully written artifacts and never returns success
// before the ZIP central directory and all compressed entries have been finalized.
func writeDeliveryArchive(zw deliveryZIPWriter, manifestLines []string, entries []deliveryArchiveEntry, omissions []string) (err error) {
	defer func() {
		if closeErr := zw.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("关闭交付压缩包失败: %w", closeErr))
		}
	}()
	for _, entry := range entries {
		if len(entry.payload) == 0 {
			if entry.required {
				return fmt.Errorf("交付文件 %q 内容为空", entry.name)
			}
			continue
		}
		if err := writeDeliveryEntry(zw, entry.name, entry.payload); err != nil {
			return err
		}
		manifestLines = append(manifestLines, fmt.Sprintf("- %s (%s)", entry.name, entry.description))
	}
	if len(omissions) > 0 {
		manifestLines = append(manifestLines, "", "未包含的可选交付物:")
		for _, omission := range omissions {
			manifestLines = append(manifestLines, "- "+omission)
		}
	}
	return writeDeliveryEntry(zw, "交付清单_MANIFEST.txt", []byte(strings.Join(manifestLines, "\r\n")+"\r\n"))
}

func deliverySVGBytes(markup string) ([]byte, error) {
	payload := []byte(sanitizeSVGMarkup(markup))
	d := xml.NewDecoder(bytes.NewReader(payload))
	var root struct {
		XMLName xml.Name
	}
	if err := d.Decode(&root); err != nil {
		return nil, fmt.Errorf("矢量图数据无效: %w", err)
	}
	if root.XMLName.Local != "svg" {
		return nil, fmt.Errorf("矢量图根元素必须为 svg")
	}
	for {
		token, err := d.Token()
		if err == io.EOF {
			return payload, nil
		}
		if err != nil {
			return nil, fmt.Errorf("矢量图数据无效: %w", err)
		}
		if text, ok := token.(xml.CharData); ok && strings.TrimSpace(string(text)) == "" {
			continue
		}
		return nil, fmt.Errorf("矢量图包含根元素之外的数据")
	}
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

	// A topology image is optional: validate it before passing it to strict exporters.
	var omissions []string
	pngBytes, pngErr := decodeDataURLPNGChecked(opts.TopologyPNGDataURL)
	if pngErr != nil {
		omissions = append(omissions, "高清拓扑架构图 PNG：图像数据无效")
		opts.TopologyPNGDataURL = ""
	}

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
	lldSheets := []string{"7 个基础工作表"}
	if incHealth {
		lldSheets = append(lldSheets, "自检报告")
	}
	if incPorts {
		lldSheets = append(lldSheets, "全量端口表")
	}
	if incLabels {
		lldSheets = append(lldSheets, "跳线标签表")
	}
	entries := []deliveryArchiveEntry{{"01_" + lldName, lldBytes, "LLD 台账，含" + strings.Join(lldSheets, "/"), true}}
	if incLabels {
		labelsBytes, labelsName, err := s.lldSvc.ExportCableLabelsXLSX(projectID)
		if err != nil {
			return nil, "", fmt.Errorf("打包生成跳线标签表失败: %w", err)
		}
		entries = append(entries, deliveryArchiveEntry{"02_" + labelsName, labelsBytes, "施工跳线标签打印专表", true})
	}

	if len(pngBytes) > 0 {
		pngFile := fmt.Sprintf("03_%s_物理拓扑图.png", sanitizeFilename(proj.Name))
		entries = append(entries, deliveryArchiveEntry{pngFile, pngBytes, "高清拓扑架构图", true})
	}
	if strings.TrimSpace(opts.TopologySVGMarkup) != "" {
		svgBytes, svgErr := deliverySVGBytes(opts.TopologySVGMarkup)
		if svgErr != nil {
			omissions = append(omissions, "拓扑矢量图 SVG："+svgErr.Error())
		} else {
			svgFile := fmt.Sprintf("04_%s_物理拓扑矢量图.svg", sanitizeFilename(proj.Name))
			entries = append(entries, deliveryArchiveEntry{svgFile, svgBytes, "可缩放矢量拓扑图", true})
		}
	}
	if s.pdfSvc != nil {
		rackSVGBytes, rackSVGName, err := s.pdfSvc.ExportRackElevationSVG(projectID, "")
		if err != nil {
			omissions = append(omissions, "机柜立面 SVG："+err.Error())
		} else if len(rackSVGBytes) == 0 || strings.TrimSpace(rackSVGName) == "" {
			omissions = append(omissions, "机柜立面 SVG：产物为空")
		} else {
			entries = append(entries, deliveryArchiveEntry{"05_" + rackSVGName, rackSVGBytes, "全项目机柜立面布置矢量图", true})
		}
	} else {
		omissions = append(omissions, "机柜立面 SVG：导出服务未初始化")
	}

	if opts.IncludePDF {
		_, hasBrowser := DetectHeadlessBrowser()
		if s.pdfSvc == nil || !hasBrowser {
			omissions = append(omissions, "PDF：未初始化导出服务或未检测到本机 Chrome/Edge 浏览器")
		} else {
			paper := opts.PaperSize
			if strings.TrimSpace(paper) == "" {
				paper = "A3"
			}
			if strings.Contains(opts.TopologySVGMarkup, "<svg") || len(opts.TopologyPNGDataURL) > 0 {
				pdfBytes, pdfName, err := s.pdfSvc.RenderTopologyPDF(projectID, PDFExportRequest{
					ImageDataURL: opts.TopologyPNGDataURL,
					SVGMarkup:    opts.TopologySVGMarkup,
					PaperSize:    paper,
				})
				if err != nil {
					omissions = append(omissions, "拓扑 PDF："+err.Error())
				} else if len(pdfBytes) == 0 || strings.TrimSpace(pdfName) == "" {
					omissions = append(omissions, "拓扑 PDF：产物为空")
				} else {
					entries = append(entries, deliveryArchiveEntry{"06_" + pdfName, pdfBytes, "工程图框拓扑 PDF", true})
				}
			} else {
				omissions = append(omissions, "拓扑 PDF：未提供拓扑图像")
			}
			rackPDF, rackPDFName, err := s.pdfSvc.RenderRackElevationPDF(projectID, "", paper)
			if err != nil {
				omissions = append(omissions, "机柜立面 PDF："+err.Error())
			} else if len(rackPDF) == 0 || strings.TrimSpace(rackPDFName) == "" {
				omissions = append(omissions, "机柜立面 PDF：产物为空")
			} else {
				entries = append(entries, deliveryArchiveEntry{"07_" + rackPDFName, rackPDF, "工程图框机柜立面 PDF", true})
			}
		}
	}

	ltopoPath, ltopoName, err := s.projSvc.ExportProjectFile(projectID)
	if err != nil {
		return nil, "", fmt.Errorf("打包导出工程源文件失败: %w", err)
	}
	defer os.Remove(ltopoPath)
	ltopoBytes, err := os.ReadFile(ltopoPath)
	if err != nil {
		return nil, "", fmt.Errorf("打包读取工程源文件失败: %w", err)
	}
	if ltopoName == "" {
		ltopoName = sanitizeFilename(proj.Name) + ".ltopo"
	}
	entries = append(entries, deliveryArchiveEntry{"08_工程源文件_" + ltopoName, ltopoBytes, "LingTopo 工程存档文件", true})
	devices, err := s.devSvc.ListDevices(projectID)
	if err != nil {
		return nil, "", fmt.Errorf("读取交付清单设备数量失败: %w", err)
	}
	links, err := s.linkSvc.ListLinks(projectID)
	if err != nil {
		return nil, "", fmt.Errorf("读取交付清单链路数量失败: %w", err)
	}
	racks, err := s.rackSvc.ListRacks(projectID)
	if err != nil {
		return nil, "", fmt.Errorf("读取交付清单机柜数量失败: %w", err)
	}
	manifestLines := []string{
		fmt.Sprintf("工程名称: %s", proj.Name),
		fmt.Sprintf("项目编号: %s | 版本: %s", emptyFallback(proj.ProjectCode, "-"), emptyFallback(proj.Version, "v1.0")),
		fmt.Sprintf("建设单位: %s | 设计人: %s", emptyFallback(proj.Customer, "-"), emptyFallback(proj.Author, "-")),
		fmt.Sprintf("打包时间: %s", time.Now().Format("2006-01-02 15:04:05")),
		fmt.Sprintf("工程规模: 设备 %d 台 / 物理链路 %d 条 / 机柜 %d 个", len(devices), len(links), len(racks)),
		"",
		"交付物文件清单:",
	}
	var zipBuf bytes.Buffer
	if err := writeDeliveryArchive(zip.NewWriter(&zipBuf), manifestLines, entries, omissions); err != nil {
		return nil, "", err
	}

	safeName := sanitizeFilename(proj.Name)
	if safeName == "" {
		safeName = projectID
	}
	zipName := fmt.Sprintf("%s_完整交付包_%s.zip", safeName, time.Now().Format("20060102_1504"))
	var maintenanceErr error
	for _, omission := range omissions {
		maintenanceErr = errors.Join(maintenanceErr, fmt.Errorf("可选交付物未包含: %s", omission))
	}
	if _, err := s.RecordFileExport(projectID, "delivery_zip", zipName, zipBuf.Bytes()); err != nil {
		maintenanceErr = errors.Join(maintenanceErr, err)
		logger.Warn("export_center", "Record delivery package history failed proj=%s: %v", projectID, err)
	}
	logger.Info("export_center", "Built delivery package proj=%s file=%s size=%dB", projectID, zipName, zipBuf.Len())
	return zipBuf.Bytes(), zipName, exportMaintenanceWarning(maintenanceErr)
}

const MaxPortPanelZipFiles = 2000

var pngMagicHeader = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

type PortPanelZipFileEntry struct {
	Filename      string `json:"filename"`
	ContentBase64 string `json:"content_base64"`
}

type PortPanelZipBinaryEntry struct {
	Filename string
	Content  []byte
}

type PortPanelsZipRequest struct {
	ZipName string                  `json:"zip_name,omitempty"`
	Files   []PortPanelZipFileEntry `json:"files"`
}

func validatePortPanelPayload(stem, ext string, payload []byte) error {
	if len(payload) == 0 {
		return fmt.Errorf("文件 [%s%s] 内容为空", stem, ext)
	}
	switch ext {
	case ".png":
		if err := validatePNGImage(payload); err != nil {
			return fmt.Errorf("文件 [%s%s]: %w", stem, ext, err)
		}
	case ".svg":
		if _, err := sanitizePortPanelSVG(payload); err != nil {
			return fmt.Errorf("文件 [%s%s] 不是有效的 SVG 矢量数据", stem, ext)
		}
	}
	return nil
}

func sanitizePortPanelSVG(payload []byte) ([]byte, error) {
	raw := string(bytes.TrimPrefix(payload, []byte{0xEF, 0xBB, 0xBF}))
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "<!doctype") || strings.Contains(lower, "<!entity") {
		return nil, fmt.Errorf("SVG 不允许 DOCTYPE 或 ENTITY 声明")
	}
	cleaned := sanitizeSVGMarkup(raw)
	if strings.TrimSpace(cleaned) == "" || !strings.Contains(cleaned, "<svg") {
		return nil, fmt.Errorf("SVG 矢量数据无效")
	}
	return []byte(cleaned), nil
}

func sanitizePortPanelEntryName(raw string, fallbackIndex int) (string, string, error) {
	cleaned := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	base := filepath.Base(cleaned)
	if base == "" || base == "." || base == "/" || base == ".." {
		return "", "", fmt.Errorf("第 %d 个导出文件名为空或非法", fallbackIndex+1)
	}
	ext := strings.ToLower(filepath.Ext(base))
	if ext != ".png" && ext != ".svg" {
		return "", "", fmt.Errorf("不支持的端口面板图片格式 %q（仅支持 .png / .svg）", ext)
	}
	stem := strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
	stem = sanitizeFilename(stem)
	if stem == "" {
		stem = fmt.Sprintf("device_%d", fallbackIndex+1)
	}
	return stem, ext, nil
}

// BuildPortPanelsZip packages client-rendered base64 port panel images (PNG/SVG) into a single ZIP
// and records the exported archive in the project's export history.
func (s *ExportCenterService) BuildPortPanelsZip(projectID string, req PortPanelsZipRequest) ([]byte, string, error) {
	if len(req.Files) == 0 {
		return nil, "", fmt.Errorf("没有可打包导出的端口面板图片")
	}
	if len(req.Files) > MaxPortPanelZipFiles {
		return nil, "", fmt.Errorf("单次最多打包 %d 张端口面板图片（当前 %d 张）", MaxPortPanelZipFiles, len(req.Files))
	}

	entries := make([]PortPanelZipBinaryEntry, 0, len(req.Files))
	for i, item := range req.Files {
		stem, ext, err := sanitizePortPanelEntryName(item.Filename, i)
		if err != nil {
			return nil, "", err
		}
		rawB64 := strings.TrimSpace(item.ContentBase64)
		if idx := strings.Index(rawB64, ","); idx >= 0 && strings.HasPrefix(strings.ToLower(rawB64[:idx]), "data:") {
			rawB64 = rawB64[idx+1:]
		}
		if rawB64 == "" {
			return nil, "", fmt.Errorf("文件 [%s%s] 内容为空", stem, ext)
		}
		payload, err := base64.StdEncoding.DecodeString(rawB64)
		if err != nil {
			return nil, "", fmt.Errorf("文件 [%s%s] Base64 解码失败: %w", stem, ext, err)
		}
		entries = append(entries, PortPanelZipBinaryEntry{
			Filename: item.Filename,
			Content:  payload,
		})
	}
	return s.BuildPortPanelsZipFromEntries(projectID, req.ZipName, entries)
}

// BuildPortPanelsZipFromEntries packages raw binary PNG/SVG port panel files into a single ZIP
// and records the exported archive in the project's export history.
func (s *ExportCenterService) BuildPortPanelsZipFromEntries(projectID, customZipName string, entries []PortPanelZipBinaryEntry) ([]byte, string, error) {
	if len(entries) == 0 {
		return nil, "", fmt.Errorf("没有可打包导出的端口面板图片")
	}
	if len(entries) > MaxPortPanelZipFiles {
		return nil, "", fmt.Errorf("单次最多打包 %d 张端口面板图片（当前 %d 张）", MaxPortPanelZipFiles, len(entries))
	}
	proj, err := s.projSvc.GetProject(projectID, false)
	if err != nil {
		return nil, "", err
	}

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	usedNames := make(map[string]int, len(entries))

	for i, item := range entries {
		stem, ext, err := sanitizePortPanelEntryName(item.Filename, i)
		if err != nil {
			_ = zw.Close()
			return nil, "", err
		}
		payload := item.Content
		if ext == ".svg" {
			payload, err = sanitizePortPanelSVG(payload)
		} else {
			err = validatePortPanelPayload(stem, ext, payload)
		}
		if err != nil {
			_ = zw.Close()
			return nil, "", fmt.Errorf("文件 [%s%s]: %w", stem, ext, err)
		}

		finalName := stem + ext
		lowerKey := strings.ToLower(finalName)
		if count, exists := usedNames[lowerKey]; exists {
			next := count + 1
			for {
				candidate := fmt.Sprintf("%s_%d%s", stem, next, ext)
				if _, taken := usedNames[strings.ToLower(candidate)]; !taken {
					finalName = candidate
					usedNames[lowerKey] = next
					usedNames[strings.ToLower(candidate)] = 1
					break
				}
				next++
			}
		} else {
			usedNames[lowerKey] = 1
		}

		hdr := &zip.FileHeader{
			Name:     finalName,
			Method:   zip.Deflate,
			Modified: time.Now(),
		}
		if ext == ".png" {
			hdr.Method = zip.Store
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return nil, "", fmt.Errorf("写入 ZIP 条目 [%s] 失败: %w", finalName, err)
		}
		if _, err := w.Write(payload); err != nil {
			_ = zw.Close()
			return nil, "", fmt.Errorf("写入 ZIP 数据 [%s] 失败: %w", finalName, err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", fmt.Errorf("封装端口面板 ZIP 失败: %w", err)
	}

	safeProj := sanitizeFilename(proj.Name)
	if safeProj == "" {
		safeProj = projectID
	}
	zipName := fmt.Sprintf("%s_设备端口面板图_%s.zip", safeProj, time.Now().Format("20060102_1504"))
	if custom := sanitizeFilename(strings.TrimSuffix(strings.TrimSpace(customZipName), ".zip")); custom != "" {
		zipName = custom + ".zip"
	}

	var maintenanceErr error
	if _, err := s.RecordFileExport(projectID, "port_panels_zip", zipName, zipBuf.Bytes()); err != nil {
		maintenanceErr = err
		logger.Warn("export_center", "Record port panels zip history failed proj=%s: %v", projectID, err)
	}
	logger.Info("export_center", "Built port panels zip proj=%s files=%d file=%s size=%dB", projectID, len(entries), zipName, zipBuf.Len())
	return zipBuf.Bytes(), zipName, exportMaintenanceWarning(maintenanceErr)
}
