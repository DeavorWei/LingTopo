package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// Check nested IDs against the requested project before dispatch, including
// otherwise-idempotent deletes and empty child listings. Service queries remain
// scoped to the project database as the persistence-level boundary.
func projectResourceGuard(deps *ServerDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		pid := c.Param("pid")
		if _, err := deps.ProjectSvc.GetProject(pid, false); err != nil {
			c.Abort()
			errResp(c, http.StatusNotFound, err)
			return
		}
		found := true
		var err error
		path := c.FullPath()
		id := c.Param("id")
		switch {
		case id != "" && strings.Contains(path, "/devices/:id"):
			_, err = deps.DeviceSvc.GetDevice(pid, id)
		case id != "" && strings.Contains(path, "/links/:id"):
			items, listErr := deps.LinkSvc.ListLinks(pid)
			err, found = listErr, false
			for _, item := range items {
				if item.ID == id {
					found = true
					break
				}
			}
		case id != "" && strings.Contains(path, "/racks/:id"):
			items, listErr := deps.RackSvc.ListRacks(pid)
			err, found = listErr, false
			for _, item := range items {
				if item.ID == id {
					found = true
					break
				}
			}
		case c.Param("aid") != "":
			items, listErr := deps.CanvasSvc.ListAnnotations(pid)
			err, found = listErr, false
			for _, item := range items {
				if item.ID == c.Param("aid") {
					found = true
					break
				}
			}
		case c.Param("lid") != "" && c.Request.Method == http.MethodGet && strings.HasSuffix(path, "/canvas/layouts/:lid"):
			// The detail handler checks ownership with one project-scoped query.
			// Do not decode unrelated snapshots before serving a read-only detail.
		case c.Param("lid") != "":
			items, _, listErr := deps.CanvasSvc.ListCanvasLayouts(pid)
			err, found = listErr, false
			for _, item := range items {
				if item.ID == c.Param("lid") {
					found = true
					break
				}
			}
		case c.Param("bid") != "" && strings.Contains(path, "/backups/:bid"):
			items, listErr := deps.BackupSvc.ListBackups(pid)
			err, found = listErr, false
			for _, item := range items {
				if item.ID == c.Param("bid") {
					found = true
					break
				}
			}
		case c.Param("rid") != "" || (c.Param("bid") != "" && strings.Contains(path, "/recycle-bin/batches/")):
			items, listErr := deps.BackupSvc.ListRecycleBin(pid)
			err, found = listErr, false
			for _, item := range items {
				if (c.Param("rid") != "" && item.ID == c.Param("rid")) || (c.Param("bid") != "" && item.BatchID == c.Param("bid")) {
					found = true
					break
				}
			}
		case c.Param("hid") != "" && deps.ExportCenterSvc != nil && c.Request.Method == http.MethodDelete:
			found, err = deps.ExportCenterSvc.HasExportHistoryItemForDeletion(pid, c.Param("hid"))
		case c.Param("hid") != "" && deps.ExportCenterSvc != nil:
			items, listErr := deps.ExportCenterSvc.ListExportHistory(pid)
			err, found = listErr, false
			for _, item := range items {
				if item.ID == c.Param("hid") {
					found = true
					break
				}
			}
		}
		if err != nil || !found {
			c.Abort()
			if err == nil {
				err = fmt.Errorf("子资源不存在或不属于当前工程")
			}
			errResp(c, http.StatusNotFound, err)
			return
		}
		c.Next()
	}
}
