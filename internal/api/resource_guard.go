package api

import (
	"database/sql"
	"errors"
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
		var table, resourceID string
		switch {
		case id != "" && strings.Contains(path, "/devices/:id"):
			_, err = deps.DeviceSvc.GetDevice(pid, id)
		case id != "" && strings.Contains(path, "/links/:id"):
			table, resourceID = "project_links", id
		case id != "" && strings.Contains(path, "/racks/:id"):
			table, resourceID = "project_cabinets", id
		case c.Param("iid") != "" && strings.Contains(path, "/interfaces/:iid"):
			table, resourceID = "device_interfaces", c.Param("iid")
		case c.Param("vid") != "" && strings.Contains(path, "/network/vrfs/:vid"):
			table, resourceID = "project_vrfs", c.Param("vid")
		case id != "" && strings.Contains(path, "/network/vlans/:id"):
			table, resourceID = "project_vlans", id
		case id != "" && strings.Contains(path, "/network/prefixes/:id"):
			table, resourceID = "project_ip_prefixes", id
		case id != "" && strings.Contains(path, "/network/ips/:id"):
			table, resourceID = "project_ip_addresses", id
		case id != "" && strings.Contains(path, "/network/lags/:id"):
			table, resourceID = "device_lags", id
		case c.Param("linkId") != "" && strings.Contains(path, "/network/links/:linkId/quick-config"):
			table, resourceID = "project_links", c.Param("linkId")
		case id != "" && strings.Contains(path, "/network/l3-interfaces/:id"):
			table, resourceID = "device_l3_interfaces", id
		case id != "" && strings.Contains(path, "/network/gateway-groups/:id"):
			table, resourceID = "project_gateway_groups", id
		case id != "" && strings.Contains(path, "/network/ha-domains/:id"):
			table, resourceID = "project_ha_domains", id
		case c.Param("aid") != "":
			table, resourceID = "canvas_annotations", c.Param("aid")
		case c.Param("lid") != "":
			table, resourceID = "canvas_layouts", c.Param("lid")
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
		if table != "" {
			pdb, dbErr := deps.ProjectSvc.GetProjectDB(pid)
			err = dbErr
			if err == nil {
				var exists int
				// Table names come only from the fixed allowlist above; IDs are bound.
				err = pdb.QueryRowContext(c.Request.Context(), "SELECT 1 FROM "+table+" WHERE id = ? LIMIT 1", resourceID).Scan(&exists)
				if errors.Is(err, sql.ErrNoRows) {
					found, err = false, nil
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
