package api

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"lingtopo/internal/service"
)

const responseWarningHeader = "X-LingTopo-Warning"

// Warning headers contain percent-encoded UTF-8 so browsers can safely display
// the original localized message without invalid HTTP header bytes.
func appendResponseWarning(c *gin.Context, warning string) {
	warning = strings.TrimSpace(warning)
	if warning == "" {
		return
	}
	if prior := c.Writer.Header().Get(responseWarningHeader); prior != "" {
		if decoded, err := url.PathUnescape(prior); err == nil {
			warning = decoded + "\n" + warning
		}
	}
	c.Header(responseWarningHeader, url.PathEscape(warning))
}

func recordExportHistoryWarning(c *gin.Context, svc *service.ExportCenterService, projectID, kind, filename string, data []byte) {
	if svc == nil {
		return
	}
	item, err := svc.RecordFileExport(projectID, kind, filename, data)
	if err == nil {
		return
	}
	if item != nil {
		appendResponseWarning(c, fmt.Sprintf("文件和导出历史已保存，但历史维护未完成：%v", err))
	} else {
		appendResponseWarning(c, fmt.Sprintf("文件已生成，但导出历史未能保存：%v", err))
	}
}
