package api

import (
	"bytes"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"lingtopo/internal/model"
)

func registerNetworkRoutes(proj *gin.RouterGroup, deps *ServerDeps) {
	if deps.NetworkSvc == nil {
		return
	}
	g := proj.Group("/network")

	// Snapshot
	g.GET("/snapshot", func(c *gin.Context) {
		snap, err := deps.NetworkSvc.GetProjectNetworkSnapshot(c.Param("pid"))
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		okResp(c, snap)
	})

	// VRFs
	g.GET("/vrfs", func(c *gin.Context) {
		list, err := deps.NetworkSvc.ListVRFs(c.Param("pid"))
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		okResp(c, list)
	})
	g.POST("/vrfs", func(c *gin.Context) {
		var req model.ProjectVRF
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.CreateVRF(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "create_vrf", "vrfs", "health")
		okResp(c, item)
	})
	g.PUT("/vrfs/:vid", func(c *gin.Context) {
		var req model.ProjectVRF
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.UpdateVRF(c.Param("pid"), c.Param("vid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "update_vrf", "vrfs", "vlans", "ipam", "health")
		okResp(c, item)
	})
	g.DELETE("/vrfs/:vid", func(c *gin.Context) {
		if err := deps.NetworkSvc.DeleteVRF(c.Param("pid"), c.Param("vid")); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "delete_vrf", "vrfs", "vlans", "ipam", "health")
		okResp(c, gin.H{"deleted": true})
	})
	g.PUT("/vrfs/:vid/devices", func(c *gin.Context) {
		var req struct {
			DeviceIDs []string `json:"device_ids"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		if err := deps.NetworkSvc.SetVRFDevices(c.Param("pid"), c.Param("vid"), req.DeviceIDs); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "set_vrf_devices", "vrfs")
		okResp(c, gin.H{"ok": true})
	})

	// VLANs
	g.GET("/vlans", func(c *gin.Context) {
		list, err := deps.NetworkSvc.ListVLANs(c.Param("pid"), c.Query("domain"), c.Query("vrf_id"))
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		okResp(c, list)
	})
	g.POST("/vlans", func(c *gin.Context) {
		var req model.ProjectVLAN
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.CreateVLAN(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "create_vlan", "vlans", "vrfs", "health")
		okResp(c, item)
	})
	g.POST("/vlans/batch", func(c *gin.Context) {
		var req model.BatchCreateVLANRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		res, err := deps.NetworkSvc.BatchCreateVLANs(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "batch_create_vlans", "vlans", "ipam", "vrfs", "health")
		okResp(c, res)
	})
	g.PUT("/vlans/:id", func(c *gin.Context) {
		var req model.ProjectVLAN
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.UpdateVLAN(c.Param("pid"), c.Param("id"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "update_vlan", "vlans", "health")
		okResp(c, item)
	})
	g.DELETE("/vlans/:id", func(c *gin.Context) {
		if err := deps.NetworkSvc.DeleteVLAN(c.Param("pid"), c.Param("id")); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "delete_vlan", "vlans", "ipam", "health")
		okResp(c, gin.H{"deleted": true})
	})
	g.GET("/vlans/:id/trace", func(c *gin.Context) {
		res, err := deps.NetworkSvc.TraceVLAN(c.Param("pid"), c.Param("id"))
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		okResp(c, res)
	})

	// IPAM Prefixes
	g.GET("/prefixes", func(c *gin.Context) {
		tree := c.Query("tree") == "1" || c.Query("tree") == "true"
		list, err := deps.NetworkSvc.ListPrefixes(c.Param("pid"), c.Query("vrf_id"), c.Query("node_type"), tree)
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		okResp(c, list)
	})
	g.POST("/prefixes", func(c *gin.Context) {
		var req model.ProjectIPPrefix
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.CreatePrefix(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "create_prefix", "ipam", "vlans", "vrfs", "health")
		okResp(c, item)
	})
	g.PUT("/prefixes/:id", func(c *gin.Context) {
		var req model.ProjectIPPrefix
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.UpdatePrefix(c.Param("pid"), c.Param("id"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "update_prefix", "ipam", "vlans", "vrfs", "health")
		okResp(c, item)
	})
	g.DELETE("/prefixes/:id", func(c *gin.Context) {
		if err := deps.NetworkSvc.DeletePrefix(c.Param("pid"), c.Param("id")); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "delete_prefix", "ipam", "vlans", "vrfs", "health")
		okResp(c, gin.H{"deleted": true})
	})
	g.POST("/prefixes/:id/split-preview", func(c *gin.Context) {
		var req model.PrefixSplitRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		res, err := deps.NetworkSvc.PreviewSplitPrefix(c.Param("pid"), c.Param("id"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		okResp(c, res)
	})
	g.POST("/prefixes/:id/split", func(c *gin.Context) {
		var req model.PrefixSplitRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		items, err := deps.NetworkSvc.CommitSplitPrefix(c.Param("pid"), c.Param("id"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "split_prefix", "ipam", "health")
		okResp(c, items)
	})
	g.POST("/prefixes/merge", func(c *gin.Context) {
		var req model.PrefixMergeRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.MergePrefixes(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "merge_prefixes", "ipam", "health")
		okResp(c, item)
	})

	// IP Addresses
	g.GET("/ips", func(c *gin.Context) {
		list, err := deps.NetworkSvc.ListIPAddresses(c.Param("pid"), c.Query("vrf_id"), c.Query("prefix_id"), c.Query("device_id"))
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		okResp(c, list)
	})
	g.POST("/ips", func(c *gin.Context) {
		var req model.ProjectIPAddress
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.CreateIPAddress(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		scopes := []string{"ipam", "l2l3", "health"}
		if item.Role == "mgmt" {
			scopes = append(scopes, "devices")
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "create_ip", scopes...)
		okResp(c, item)
	})
	g.PUT("/ips/:id", func(c *gin.Context) {
		var req model.ProjectIPAddress
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.UpdateIPAddress(c.Param("pid"), c.Param("id"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		scopes := []string{"ipam", "l2l3", "health"}
		if item.Role == "mgmt" {
			scopes = append(scopes, "devices")
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "update_ip", scopes...)
		okResp(c, item)
	})
	g.DELETE("/ips/:id", func(c *gin.Context) {
		if err := deps.NetworkSvc.DeleteIPAddress(c.Param("pid"), c.Param("id")); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "delete_ip", "ipam", "l2l3", "devices", "health")
		okResp(c, gin.H{"deleted": true})
	})
	g.POST("/ips/allocate-next", func(c *gin.Context) {
		var req model.AllocateNextIPRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		res, err := deps.NetworkSvc.AllocateNextIP(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		scopes := []string{"ipam", "health"}
		if req.Role == "mgmt" {
			scopes = append(scopes, "devices")
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "allocate_ip", scopes...)
		okResp(c, res)
	})

	// LAGs
	g.GET("/lags", func(c *gin.Context) {
		list, err := deps.NetworkSvc.ListLAGs(c.Param("pid"), c.Query("device_id"))
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		okResp(c, list)
	})
	g.POST("/lags", func(c *gin.Context) {
		var req model.DeviceLAG
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.CreateLAG(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "create_lag", "l2l3", "health")
		okResp(c, item)
	})
	g.PUT("/lags/:id", func(c *gin.Context) {
		var req model.DeviceLAG
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.UpdateLAG(c.Param("pid"), c.Param("id"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "update_lag", "l2l3", "health")
		okResp(c, item)
	})
	g.DELETE("/lags/:id", func(c *gin.Context) {
		if err := deps.NetworkSvc.DeleteLAG(c.Param("pid"), c.Param("id")); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "delete_lag", "l2l3", "health")
		okResp(c, gin.H{"deleted": true})
	})
	g.POST("/lags/sync-from-links", func(c *gin.Context) {
		cnt, err := deps.NetworkSvc.SyncLAGsFromLinks(c.Param("pid"))
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "sync_lags", "l2l3", "health")
		okResp(c, gin.H{"created": cnt})
	})

	// Port L2/L3 Configs
	g.GET("/ports/config", func(c *gin.Context) {
		list, err := deps.NetworkSvc.ListPortConfigs(c.Param("pid"), c.Query("device_id"))
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		okResp(c, list)
	})
	g.PUT("/ports/config", func(c *gin.Context) {
		var req struct {
			Configs []model.DevicePortL2L3Config `json:"configs"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		if err := deps.NetworkSvc.UpsertPortConfigs(c.Param("pid"), req.Configs); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "upsert_port_configs", "l2l3", "vlans", "health")
		okResp(c, gin.H{"updated": len(req.Configs)})
	})

	// Link Quick L2/L3 Wizard
	g.POST("/links/:linkId/quick-config", func(c *gin.Context) {
		var req model.QuickLinkL2L3ConfigRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		res, err := deps.NetworkSvc.QuickConfigLink(c.Param("pid"), c.Param("linkId"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "quick_config_link", "l2l3", "vlans", "ipam", "vrfs", "health")
		okResp(c, res)
	})

	// L3 Interfaces
	g.GET("/l3-interfaces", func(c *gin.Context) {
		list, err := deps.NetworkSvc.ListL3Interfaces(c.Param("pid"), c.Query("device_id"), c.Query("vrf_id"))
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		okResp(c, list)
	})
	g.POST("/l3-interfaces", func(c *gin.Context) {
		var req model.DeviceL3Interface
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.CreateL3Interface(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "create_l3_if", "l2l3", "ipam", "vrfs", "health")
		okResp(c, item)
	})
	g.POST("/l3-interfaces/batch-loopback", func(c *gin.Context) {
		var req model.BatchLoopbackRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		cnt, err := deps.NetworkSvc.BatchCreateLoopbacks(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "batch_loopback", "l2l3", "ipam", "vrfs", "health")
		okResp(c, gin.H{"created": cnt})
	})
	g.PUT("/l3-interfaces/:id", func(c *gin.Context) {
		var req model.DeviceL3Interface
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.UpdateL3Interface(c.Param("pid"), c.Param("id"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "update_l3_if", "l2l3", "ipam", "vrfs", "health")
		okResp(c, item)
	})
	g.DELETE("/l3-interfaces/:id", func(c *gin.Context) {
		if err := deps.NetworkSvc.DeleteL3Interface(c.Param("pid"), c.Param("id")); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "delete_l3_if", "l2l3", "ipam", "health")
		okResp(c, gin.H{"deleted": true})
	})

	// Gateway Groups
	g.GET("/gateway-groups", func(c *gin.Context) {
		list, err := deps.NetworkSvc.ListGatewayGroups(c.Param("pid"))
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		okResp(c, list)
	})
	g.POST("/gateway-groups", func(c *gin.Context) {
		var req model.GatewayGroup
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.SaveGatewayGroup(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "save_gateway_group", "l2l3", "ipam", "health")
		okResp(c, item)
	})
	g.PUT("/gateway-groups/:id", func(c *gin.Context) {
		var req model.GatewayGroup
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		req.ID = c.Param("id")
		item, err := deps.NetworkSvc.SaveGatewayGroup(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "save_gateway_group", "l2l3", "ipam", "health")
		okResp(c, item)
	})
	g.DELETE("/gateway-groups/:id", func(c *gin.Context) {
		if err := deps.NetworkSvc.DeleteGatewayGroup(c.Param("pid"), c.Param("id")); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "delete_gateway_group", "l2l3", "ipam", "health")
		okResp(c, gin.H{"deleted": true})
	})

	// HA Domains
	g.GET("/ha-domains", func(c *gin.Context) {
		list, err := deps.NetworkSvc.ListHADomains(c.Param("pid"))
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		okResp(c, list)
	})
	g.POST("/ha-domains", func(c *gin.Context) {
		var req model.HADomain
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		item, err := deps.NetworkSvc.SaveHADomain(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "save_ha_domain", "l2l3")
		okResp(c, item)
	})
	g.PUT("/ha-domains/:id", func(c *gin.Context) {
		var req model.HADomain
		if err := c.ShouldBindJSON(&req); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		req.ID = c.Param("id")
		item, err := deps.NetworkSvc.SaveHADomain(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "save_ha_domain", "l2l3")
		okResp(c, item)
	})
	g.DELETE("/ha-domains/:id", func(c *gin.Context) {
		if err := deps.NetworkSvc.DeleteHADomain(c.Param("pid"), c.Param("id")); err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "delete_ha_domain", "l2l3")
		okResp(c, gin.H{"deleted": true})
	})

	// Bootstrap from physical L1 topology
	g.POST("/bootstrap-from-physical", func(c *gin.Context) {
		var req model.BootstrapNetworkRequest
		if !bindOptionalJSON(c, &req) {
			return
		}
		res, err := deps.NetworkSvc.BootstrapFromPhysical(c.Param("pid"), req)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "bootstrap_network", "vrfs", "vlans", "ipam", "l2l3", "health")
		okResp(c, res)
	})

	// Excel template & import
	g.GET("/excel/template", func(c *gin.Context) {
		data, filename, err := deps.NetworkSvc.GenerateNetworkImportTemplate()
		if err != nil {
			errResp(c, http.StatusInternalServerError, err)
			return
		}
		c.Header("Content-Disposition", "attachment; filename*=UTF-8''"+urlEncodeFilename(filename))
		c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
	})
	g.POST("/excel/preview", func(c *gin.Context) {
		file, err := c.FormFile("file")
		if err != nil {
			errResp(c, http.StatusBadRequest, fmt.Errorf("请选择 Excel 文件"))
			return
		}
		f, err := file.Open()
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		defer func() { _ = f.Close() }()
		data, err := readLimitedBody(f, 32<<20)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		preview, err := deps.NetworkSvc.PreviewNetworkExcelImport(bytes.NewReader(data))
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		okResp(c, preview)
	})
	g.POST("/excel/commit", func(c *gin.Context) {
		file, err := c.FormFile("file")
		if err != nil {
			errResp(c, http.StatusBadRequest, fmt.Errorf("请选择 Excel 文件"))
			return
		}
		f, err := file.Open()
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		defer func() { _ = f.Close() }()
		data, err := readLimitedBody(f, 32<<20)
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		res, err := deps.NetworkSvc.CommitNetworkExcelImport(c.Param("pid"), bytes.NewReader(data))
		if err != nil {
			errResp(c, http.StatusBadRequest, err)
			return
		}
		deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "import_network_excel", "vrfs", "vlans", "ipam", "health")
		okResp(c, res)
	})
}
