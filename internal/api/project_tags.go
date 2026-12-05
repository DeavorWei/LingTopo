package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

func registerProjectTagRoutes(proj *gin.RouterGroup, deps *ServerDeps) {
	proj.PUT("/tags/rename", func(c *gin.Context) {
		var req struct {
			OldTag string `json:"old_tag"`
			NewTag string `json:"new_tag"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		pid := c.Param("pid")
		count, err := deps.DeviceSvc.RenameProjectTag(pid, req.OldTag, req.NewTag)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "project_tag_renamed", "devices", "canvas", "project", "settings", "racks")
		okResp(c, gin.H{"updated_count": count})
	})
	removeTag := func(c *gin.Context, tag string) {
		pid := c.Param("pid")
		count, err := deps.DeviceSvc.RemoveProjectTag(pid, tag)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "project_tag_removed", "devices", "canvas", "project", "settings", "racks")
		okResp(c, gin.H{"updated_count": count})
	}
	// Query parameters preserve valid tags such as "." and ".." that browsers
	// otherwise normalize as URL path segments before sending the request.
	proj.DELETE("/tags", func(c *gin.Context) {
		// URL.Query and Gin's Query silently discard malformed pairs and take
		// the first duplicate. Reject ambiguous input before any mutation.
		query, err := url.ParseQuery(c.Request.URL.RawQuery)
		if err != nil {
			errResp(c, http.StatusBadRequest, fmt.Errorf("解析 tag 查询参数失败: %w", err))
			return
		}
		tags := query["tag"]
		if len(tags) != 1 {
			errResp(c, http.StatusBadRequest, fmt.Errorf("必须提供且仅提供一个 tag 查询参数"))
			return
		}
		removeTag(c, tags[0])
	})
	// Keep the legacy catch-all for tag names containing decoded slashes.
	proj.DELETE("/tags/*tagName", func(c *gin.Context) {
		removeTag(c, strings.TrimPrefix(c.Param("tagName"), "/"))
	})
}
