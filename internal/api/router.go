package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"lingtopo/internal/config"
	"lingtopo/internal/filter"
	"lingtopo/internal/logger"
	"lingtopo/internal/model"
	"lingtopo/internal/service"
)

// bindOptionalJSON decodes the request body into obj; an empty body is allowed (fields keep
// zero values) but malformed JSON is rejected with 400 instead of being silently ignored.
func bindOptionalJSON(c *gin.Context, obj any) bool {
	if err := c.ShouldBindJSON(obj); err != nil && !errors.Is(err, io.EOF) {
		errResp(c, http.StatusBadRequest, fmt.Errorf("请求体解析失败: %w", err))
		return false
	}
	return true
}

// ServerDeps aggregates all initialized services for HTTP & WebSocket handlers.
type ServerDeps struct {
	Config          *config.AppConfig
	RotateLog       FrontendLogWriter
	DevCenter       *service.DeviceCenterService
	ProjectSvc      *service.ProjectService
	DeviceSvc       *service.DeviceService
	RackSvc         *service.RackService
	LinkSvc         *service.LinkService
	ExcelImpSvc     *service.ExcelImportService
	TopoPlanSvc     *service.TopologyPlanService
	HealthSvc       *service.HealthService
	BackupSvc       *service.BackupService
	CanvasSvc       *service.CanvasService
	LLDExpSvc       *service.LLDExportService
	PDFExpSvc       *service.PDFExportService
	ExportCenterSvc *service.ExportCenterService
	StarterSvc      *service.StarterTemplateService
	DiffSvc         *service.DesignDiffService
	NetworkSvc      *service.NetworkService
	WSHub           *WSHub
	WebDistFS       fs.FS
	ShutdownFn      func()
	Lifecycle       *RequestLifecycle
	AllowedOrigins  []string
	Auth            *AuthManager
	// KeywordQueryTimeout bounds interactive regex scans; zero uses five seconds.
	KeywordQueryTimeout time.Duration
}

func okResp(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "ok", "data": data})
}

func errResp(c *gin.Context, status int, err error) {
	var conflict *service.ErrDeviceUConflict
	if errors.As(err, &conflict) || errors.Is(err, service.ErrBatchPreviewConflict) {
		status = http.StatusConflict
	}
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) || errors.Is(err, errRequestTooLarge) {
		status = http.StatusRequestEntityTooLarge
	}
	msg := "请求失败"
	if err != nil {
		msg = err.Error()
	}
	if status >= http.StatusInternalServerError {
		logger.Error("http_error", "%s %s: %v", c.Request.Method, c.Request.URL.Path, err)
		msg = "服务器内部错误"
	}
	c.JSON(status, gin.H{"code": -1, "message": msg})
}

// Limit by the actual peer IP, never by untrusted forwarding headers.
func frontendLogRateLimit() gin.HandlerFunc {
	type bucket struct {
		tokens float64
		last   time.Time
	}
	var mu sync.Mutex
	buckets := make(map[string]bucket)
	lastCleanup := time.Now()
	return func(c *gin.Context) {
		ip, _, err := net.SplitHostPort(c.Request.RemoteAddr)
		if err != nil {
			ip = c.Request.RemoteAddr
		}
		now := time.Now()
		mu.Lock()
		if now.Sub(lastCleanup) >= time.Minute {
			for key, b := range buckets {
				if now.Sub(b.last) >= time.Minute {
					delete(buckets, key)
				}
			}
			lastCleanup = now
		}
		b, exists := buckets[ip]
		if !exists {
			b = bucket{tokens: 60, last: now}
		}
		b.tokens += now.Sub(b.last).Seconds() * 30
		if b.tokens > 60 {
			b.tokens = 60
		}
		b.last = now
		allowed := b.tokens >= 1
		if allowed {
			b.tokens--
		}
		buckets[ip] = b
		mu.Unlock()
		if !allowed {
			c.Header("Retry-After", "1")
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"code": -1, "message": "日志请求过于频繁"})
			return
		}
		c.Next()
	}
}

// NewRouter builds the Gin HTTP engine with unified error recovery, API v1 routes, and embedded SPA hosting.
func NewRouter(deps *ServerDeps) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.MaxMultipartMemory = 8 << 20 // larger uploads spill to temporary files
	if deps.Lifecycle == nil {
		deps.Lifecycle = NewRequestLifecycle()
	}
	if deps.WSHub == nil {
		deps.WSHub = NewWSHub()
	}
	origins := deps.AllowedOrigins
	if deps.Auth != nil {
		origins = nil
	}
	deps.WSHub.configure(func(id string) bool {
		if deps.ProjectSvc == nil {
			return false
		}
		_, err := deps.ProjectSvc.GetProject(id, false)
		return err == nil
	}, origins)
	r.Use(deps.Lifecycle.Middleware())

	r.Use(func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("http_panic", "Recovered panic on %s %s: %v\n%s", c.Request.Method, c.Request.URL.Path, rec, debug.Stack())
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
					"code":    -1,
					"message": "服务器内部错误",
				})
			}
		}()
		c.Next()
	})
	r.Use(requestSecurity(deps), requestAuthentication(deps), requestBodyLimit(deps))

	registerAuthRoutes(r, deps)
	v1 := r.Group("/api/v1")
	{
		// 1. Unified Frontend-to-Backend Single-Writer Log Ingestion Endpoint
		v1.POST("/logs", frontendLogRateLimit(), func(c *gin.Context) {
			raw, err := readLimitedBody(c.Request.Body, 512*1024)
			if err != nil {
				errResp(c, http.StatusBadRequest, err)
				return
			}
			items, err := decodeFrontendLogs(raw)
			if err != nil {
				errResp(c, http.StatusBadRequest, err)
				return
			}
			written := 0
			for _, it := range items {
				if deps.RotateLog == nil {
					c.JSON(http.StatusInternalServerError, gin.H{"code": -1, "message": "日志服务未初始化", "data": gin.H{"written": written}})
					return
				}
				if err := deps.RotateLog.WriteFrontendErr(it.Level, it.Module, it.Message, it.ClientTime); err != nil {
					// Count only confirmed successes; the failing record may have a partial write.
					logger.Error("frontend_logs", "写入日志失败: %v", err)
					c.JSON(http.StatusInternalServerError, gin.H{"code": -1, "message": "写入日志失败", "data": gin.H{"written": written}})
					return
				}
				written++
			}
			okResp(c, gin.H{"written": written})
		})

		// 2. System Info & Safe Shutdown
		v1.GET("/system/info", func(c *gin.Context) {
			browserPath, hasPDF := service.DetectHeadlessBrowser()
			cfg := config.AppConfig{}
			if deps.Config != nil {
				cfg = *deps.Config
			}
			if deps.Auth != nil {
				cfg.DataRoot, cfg.LogsDir, cfg.ProjectsDir, cfg.BackupsDir = "", "", "", ""
			}
			okResp(c, gin.H{
				"version":          config.AppVersion,
				"data_root":        cfg.DataRoot,
				"logs_dir":         cfg.LogsDir,
				"projects_dir":     cfg.ProjectsDir,
				"backups_dir":      cfg.BackupsDir,
				"headless_pdf":     hasPDF,
				"headless_browser": filepath.Base(browserPath),
				"listen_host":      cfg.Host,
				"is_non_loopback":  !config.IsLoopbackHost(cfg.Host),
			})
		})

		v1.POST("/system/shutdown", func(c *gin.Context) {
			logger.Info("system", "Received graceful shutdown request from UI")
			okResp(c, gin.H{"shutting_down": true})
			if deps.ShutdownFn != nil {
				go deps.ShutdownFn()
			}
		})

		// A6: Global Default Title Block Settings
		v1.GET("/system/title-block", func(c *gin.Context) {
			cfg, err := deps.ProjectSvc.GetGlobalTitleBlock()
			if err != nil {
				errResp(c, http.StatusInternalServerError, err)
				return
			}
			okResp(c, cfg)
		})

		v1.PUT("/system/title-block", func(c *gin.Context) {
			var req model.TitleBlockConfig
			if err := c.ShouldBindJSON(&req); err != nil {
				errResp(c, http.StatusBadRequest, err)
				return
			}
			saved, err := deps.ProjectSvc.SaveGlobalTitleBlock(req)
			if err != nil {
				errResp(c, http.StatusBadRequest, err)
				return
			}
			okResp(c, saved)
		})

		// C7: Starter Topology Templates
		v1.GET("/starter-templates", func(c *gin.Context) {
			if deps.StarterSvc == nil {
				okResp(c, []model.StarterTemplateInfo{})
				return
			}
			okResp(c, deps.StarterSvc.ListStarterTemplates())
		})

		v1.POST("/projects/from-starter", func(c *gin.Context) {
			if deps.StarterSvc == nil {
				errResp(c, http.StatusInternalServerError, fmt.Errorf("示例工程服务未初始化"))
				return
			}
			var req struct {
				StarterID   string `json:"starter_id"`
				Name        string `json:"name"`
				ProjectCode string `json:"project_code"`
				Customer    string `json:"customer"`
				Author      string `json:"author"`
				Version     string `json:"version"`
				Description string `json:"description"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				errResp(c, http.StatusBadRequest, err)
				return
			}
			proj, err := deps.StarterSvc.CreateProjectFromStarter(req.StarterID, &model.ProjectRegistry{
				Name:        req.Name,
				ProjectCode: req.ProjectCode,
				Customer:    req.Customer,
				Author:      req.Author,
				Version:     req.Version,
				Description: req.Description,
			})
			if err != nil {
				errResp(c, http.StatusBadRequest, err)
				return
			}
			okResp(c, proj)
		})

		// 3. WebSocket Real-time State Sync Endpoint
		v1.GET("/ws", deps.WSHub.HandleWS)

		// 4. Multi-Project Management Endpoints
		v1.GET("/projects", func(c *gin.Context) {
			list, err := deps.ProjectSvc.ListProjects()
			if err != nil {
				errResp(c, http.StatusInternalServerError, err)
				return
			}
			okResp(c, list)
		})

		v1.POST("/projects", func(c *gin.Context) {
			var req model.ProjectRegistry
			if err := c.ShouldBindJSON(&req); err != nil {
				errResp(c, http.StatusBadRequest, err)
				return
			}
			proj, err := deps.ProjectSvc.CreateProject(&req)
			if err != nil {
				errResp(c, http.StatusBadRequest, err)
				return
			}
			okResp(c, proj)
		})

		v1.POST("/projects/import-file", func(c *gin.Context) {
			if deps.Config == nil {
				errResp(c, http.StatusInternalServerError, errors.New("工程导入配置未初始化"))
				return
			}
			fh, err := c.FormFile("file")
			if err != nil {
				errResp(c, http.StatusBadRequest, fmt.Errorf("请上传 .ltopo 工程文件"))
				return
			}
			overrideName := c.PostForm("name")
			syncCustom := c.DefaultPostForm("sync_custom", "true") != "false"

			tmpFile, err := os.CreateTemp(deps.Config.ExportsDir, "import_*.ltopo")
			if err != nil {
				errResp(c, http.StatusInternalServerError, err)
				return
			}
			tmpPath := tmpFile.Name()
			_ = tmpFile.Close()
			defer func() { _ = os.Remove(tmpPath) }()

			if err := c.SaveUploadedFile(fh, tmpPath); err != nil {
				errResp(c, http.StatusInternalServerError, err)
				return
			}
			res, err := deps.ProjectSvc.ImportProjectFile(tmpPath, overrideName, syncCustom)
			if err != nil {
				errResp(c, http.StatusBadRequest, err)
				return
			}
			deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "project_imported", "projects", "device_center")
			okResp(c, res)
		})

		// 5. Global Device Center Endpoints (shared across ALL projects via global.db)
		dc := v1.Group("/device-center")
		{
			dc.GET("/interface-types", func(c *gin.Context) {
				list, err := deps.DevCenter.ListInterfaceTypes()
				if err != nil {
					errResp(c, http.StatusInternalServerError, err)
					return
				}
				okResp(c, list)
			})

			dc.PUT("/interface-types/reorder", func(c *gin.Context) {
				var req struct {
					Codes []string `json:"codes"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				list, err := deps.DevCenter.ReorderInterfaceTypes(req.Codes)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "interface_types_reordered", "device_center")
				okResp(c, list)
			})

			dc.GET("/templates", func(c *gin.Context) {
				list, err := deps.DevCenter.ListTemplates(
					c.Query("category"),
					c.Query("form_factor"),
					c.Query("keyword"),
				)
				if err != nil {
					errResp(c, http.StatusInternalServerError, err)
					return
				}
				okResp(c, list)
			})

			dc.POST("/templates", func(c *gin.Context) {
				var req model.DeviceTemplate
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				tpl, err := deps.DevCenter.CreateTemplate(&req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "template_created", "device_center")
				okResp(c, tpl)
			})

			dc.PUT("/templates/:tid", func(c *gin.Context) {
				var req model.DeviceTemplate
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				tpl, err := deps.DevCenter.UpdateTemplate(c.Param("tid"), &req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "template_updated", "device_center")
				okResp(c, tpl)
			})

			dc.POST("/templates/:tid/clone", func(c *gin.Context) {
				var req struct {
					NewModel string `json:"new_model"`
				}
				if !bindOptionalJSON(c, &req) {
					return
				}
				tpl, err := deps.DevCenter.CloneTemplate(c.Param("tid"), req.NewModel)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "template_cloned", "device_center")
				okResp(c, tpl)
			})

			dc.DELETE("/templates/:tid", func(c *gin.Context) {
				if err := deps.DevCenter.DeleteTemplate(c.Param("tid")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "template_deleted", "device_center")
				okResp(c, gin.H{"deleted": true})
			})

			dc.POST("/preview-ports", func(c *gin.Context) {
				var req struct {
					PortGroups []model.PortGroupDef `json:"port_groups"`
					SlotNo     string               `json:"slot_no"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				expanded, err := service.ExpandPortGroups(req.PortGroups, req.SlotNo)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				names := make([]string, 0, len(expanded))
				for _, p := range expanded {
					names = append(names, p.PortName)
				}
				okResp(c, gin.H{"total": len(names), "port_names": names})
			})

			dc.GET("/cards", func(c *gin.Context) {
				cards, err := deps.DevCenter.ListLinecards()
				if err != nil {
					errResp(c, http.StatusInternalServerError, err)
					return
				}
				okResp(c, cards)
			})

			dc.POST("/cards", func(c *gin.Context) {
				var req model.LinecardTemplate
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				card, err := deps.DevCenter.CreateLinecard(&req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "card_created", "device_center")
				okResp(c, card)
			})

			dc.DELETE("/cards/:cid", func(c *gin.Context) {
				if err := deps.DevCenter.DeleteLinecard(c.Param("cid")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "card_deleted", "device_center")
				okResp(c, gin.H{"deleted": true})
			})

			dc.GET("/optic-modules", func(c *gin.Context) {
				list, err := deps.DevCenter.ListOpticModules()
				if err != nil {
					errResp(c, http.StatusInternalServerError, err)
					return
				}
				okResp(c, list)
			})

			dc.POST("/optic-modules", func(c *gin.Context) {
				var req model.OpticModuleDict
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				saved, err := deps.DevCenter.SaveOpticModule(&req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "optic_dict_updated", "device_center", "health", "bom")
				okResp(c, saved)
			})

			dc.DELETE("/optic-modules", func(c *gin.Context) {
				if err := deps.DevCenter.DeleteOpticModule(c.Query("model")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "optic_dict_updated", "device_center", "health", "bom")
				okResp(c, gin.H{"deleted": true})
			})

			dc.GET("/fiber-types", func(c *gin.Context) {
				list, err := deps.DevCenter.ListFiberTypes()
				if err != nil {
					errResp(c, http.StatusInternalServerError, err)
					return
				}
				okResp(c, list)
			})

			dc.POST("/fiber-types", func(c *gin.Context) {
				var req model.FiberTypeDict
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				saved, err := deps.DevCenter.SaveFiberType(&req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "fiber_dict_updated", "device_center", "health", "bom")
				okResp(c, saved)
			})

			dc.DELETE("/fiber-types", func(c *gin.Context) {
				if err := deps.DevCenter.DeleteFiberType(c.Query("name")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "fiber_dict_updated", "device_center", "health", "bom")
				okResp(c, gin.H{"deleted": true})
			})

			// B7: Multi-vendor Port Aliases CRUD
			dc.GET("/port-aliases", func(c *gin.Context) {
				list, err := deps.DevCenter.ListPortAliases()
				if err != nil {
					errResp(c, http.StatusInternalServerError, err)
					return
				}
				okResp(c, list)
			})

			dc.POST("/port-aliases", func(c *gin.Context) {
				var req model.PortAliasDict
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				saved, err := deps.DevCenter.SavePortAlias(&req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "port_alias_updated", "device_center")
				okResp(c, saved)
			})

			dc.DELETE("/port-aliases", func(c *gin.Context) {
				if err := deps.DevCenter.DeletePortAlias(c.Query("alias")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "port_alias_updated", "device_center")
				okResp(c, gin.H{"deleted": true})
			})

			// C4: JSON Pack Export / Import & Spec Text Quick Builder
			dc.GET("/export-pack", func(c *gin.Context) {
				includeBuiltin := c.Query("include_builtin") == "1" || c.Query("include_builtin") == "true"
				pack, err := deps.DevCenter.ExportDeviceCenterPack(includeBuiltin)
				if err != nil {
					errResp(c, http.StatusInternalServerError, err)
					return
				}
				raw, err := json.MarshalIndent(pack, "", "  ")
				if err != nil {
					errResp(c, http.StatusInternalServerError, err)
					return
				}
				c.Header("Content-Disposition", `attachment; filename="LingTopo_DeviceCenter_Pack.json"`)
				c.Data(http.StatusOK, "application/json; charset=utf-8", raw)
			})

			dc.POST("/import-pack", func(c *gin.Context) {
				overwrite := c.Query("overwrite") == "1" || c.Query("overwrite") == "true" || c.PostForm("overwrite") == "true"
				var pack model.DeviceCenterPack
				if fh, err := c.FormFile("file"); err == nil && fh != nil {
					f, fErr := fh.Open()
					if fErr != nil {
						errResp(c, http.StatusBadRequest, fErr)
						return
					}
					defer f.Close()
					raw, rErr := readLimitedBody(f, 16*1024*1024)
					if rErr != nil {
						errResp(c, http.StatusBadRequest, rErr)
						return
					}
					if err := json.Unmarshal(raw, &pack); err != nil {
						errResp(c, http.StatusBadRequest, fmt.Errorf("JSON 设备库数据包解析失败: %w", err))
						return
					}
				} else {
					var wrapper struct {
						Pack      *model.DeviceCenterPack `json:"pack"`
						Overwrite bool                    `json:"overwrite"`
					}
					raw, rErr := readLimitedBody(c.Request.Body, 16*1024*1024)
					if rErr != nil {
						errResp(c, http.StatusBadRequest, rErr)
						return
					}
					if json.Unmarshal(raw, &wrapper) == nil && wrapper.Pack != nil {
						pack = *wrapper.Pack
						if wrapper.Overwrite {
							overwrite = true
						}
					} else if err := json.Unmarshal(raw, &pack); err != nil {
						errResp(c, http.StatusBadRequest, fmt.Errorf("JSON 设备库数据包解析失败: %w", err))
						return
					}
				}
				res, err := deps.DevCenter.ImportDeviceCenterPack(&pack, overwrite)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "device_pack_imported", "device_center", "health", "bom")
				okResp(c, res)
			})

			dc.POST("/parse-spec-text", func(c *gin.Context) {
				var req struct {
					SpecText string `json:"spec_text"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				groups, warnings, err := deps.DevCenter.ParseSpecTextToPortGroups(req.SpecText)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, gin.H{"port_groups": groups, "warnings": warnings})
			})
		}

		// 6. Per-Project Isolated Scope Endpoints (/api/v1/projects/:pid/...)
		proj := v1.Group("/projects/:pid", projectResourceGuard(deps))
		registerNetworkRoutes(proj, deps)
		{
			proj.GET("", func(c *gin.Context) {
				p, err := deps.ProjectSvc.GetProject(c.Param("pid"), c.Query("open") == "1")
				if err != nil {
					errResp(c, http.StatusNotFound, err)
					return
				}
				okResp(c, p)
			})

			// F4: Single-pass unified project snapshot endpoint
			proj.GET("/snapshot", func(c *gin.Context) {
				pid := c.Param("pid")
				projMeta, err := deps.ProjectSvc.GetProject(pid, false)
				if err != nil {
					errResp(c, http.StatusNotFound, err)
					return
				}
				settings, err := deps.ProjectSvc.GetProjectSettings(pid)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				devices, err := deps.DeviceSvc.ListDevices(pid)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				links, err := deps.LinkSvc.ListLinks(pid)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				racks, err := deps.RackSvc.ListRacks(pid)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				canvasState, err := deps.CanvasSvc.GetCanvasState(pid)
				if err != nil {
					errResp(c, http.StatusInternalServerError, fmt.Errorf("读取画布状态失败: %w", err))
					return
				}
				bom := service.BuildBOMSummaryFromLinksWithSettings(links, settings)
				service.PopulateBOMProcurement(bom, devices)
				var opticMap map[string]model.OpticModuleDict
				var fiberMap map[string]model.FiberTypeDict
				if deps.DevCenter != nil {
					var dictErr error
					opticMap, fiberMap, dictErr = deps.DevCenter.GetMediaDicts()
					if dictErr != nil {
						errResp(c, http.StatusInternalServerError, fmt.Errorf("读取光模块/光纤字典失败: %w", dictErr))
						return
					}
				}
				hc := service.EvaluateHealthCheck(settings, devices, links, racks, opticMap, fiberMap)

				okResp(c, model.ProjectSnapshot{
					Project:  projMeta,
					Devices:  devices,
					Links:    links,
					Racks:    racks,
					BOM:      bom,
					Settings: settings,
					Health:   hc,
					Canvas:   canvasState,
				})
			})

			proj.PUT("", func(c *gin.Context) {
				var req model.ProjectRegistry
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				p, err := deps.ProjectSvc.UpdateProject(c.Param("pid"), &req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(c.Param("pid"), c.GetHeader("X-Client-ID"), "project_meta_updated", "project")
				okResp(c, p)
			})

			proj.GET("/settings", func(c *gin.Context) {
				settings, err := deps.ProjectSvc.GetProjectSettings(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, settings)
			})

			proj.PUT("/settings", func(c *gin.Context) {
				var req model.UpdateProjectSettingsRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				updated, err := deps.ProjectSvc.UpdateProjectSettings(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "project_settings_updated", "project", "devices", "links", "bom", "racks", "health")
				okResp(c, updated)
			})

			proj.POST("/clone", func(c *gin.Context) {
				var req struct {
					NewName string `json:"new_name"`
				}
				if !bindOptionalJSON(c, &req) {
					return
				}
				p, err := deps.ProjectSvc.CloneProject(c.Param("pid"), req.NewName)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, p)
			})

			proj.DELETE("", func(c *gin.Context) {
				if err := deps.ProjectSvc.DeleteProject(c.Param("pid")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.DisconnectProject(c.Param("pid"))
				deps.WSHub.BroadcastGlobalUpdate(c.GetHeader("X-Client-ID"), "project_deleted", "projects")
				okResp(c, gin.H{"deleted": true})
			})

			proj.GET("/export-file", func(c *gin.Context) {
				fp, dlName, err := deps.ProjectSvc.ExportProjectFile(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				defer func() { _ = os.Remove(fp) }()
				c.FileAttachment(fp, dlName)
			})

			// Project Devices
			proj.GET("/devices", func(c *gin.Context) {
				list, err := deps.DeviceSvc.ListDevices(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, list)
			})

			proj.POST("/devices/batch/preview", func(c *gin.Context) {
				var req model.BatchCreateDevicesRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				prev, err := deps.DeviceSvc.PreviewBatchCreateDevices(c.Param("pid"), req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, prev)
			})

			batchCreateDevices := func(c *gin.Context) {
				var req model.BatchCreateDevicesRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.DeviceSvc.BatchCreateDevices(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "devices_batch_created", "devices", "racks", "health")
				okResp(c, res)
			}
			proj.POST("/devices/batch", batchCreateDevices)
			proj.POST("/devices/batch-create", batchCreateDevices)

			batchUpdateDevices := func(c *gin.Context) {
				var req model.BatchUpdateDevicesRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.DeviceSvc.BatchUpdateDevices(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "devices_batch_updated", "devices", "links", "bom", "racks", "health")
				okResp(c, res)
			}
			proj.PATCH("/devices/batch-update", batchUpdateDevices)
			proj.PUT("/devices/batch-update", batchUpdateDevices)
			registerProjectTagRoutes(proj, deps)

			// Sequential management IP auto-allocation (supports dry_run preview)
			proj.POST("/devices/allocate-mgmt-ip", func(c *gin.Context) {
				var req model.AllocateMgmtIPRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.DeviceSvc.AllocateMgmtIPs(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if !req.DryRun {
					deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "mgmt_ip_allocated", "devices", "racks", "health")
				}
				okResp(c, res)
			})

			proj.POST("/devices/batch-clone", func(c *gin.Context) {
				var req model.BatchCloneDevicesRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.DeviceSvc.BatchCloneDevices(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "devices_batch_cloned", "devices", "racks", "health")
				okResp(c, res)
			})

			proj.POST("/devices/batch-chassis-cards", func(c *gin.Context) {
				var req model.BatchChassisCardsRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.DeviceSvc.BatchConfigureChassisCards(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "chassis_cards_batch_updated", "devices", "links", "bom", "racks", "health")
				okResp(c, res)
			})

			proj.POST("/devices", func(c *gin.Context) {
				var req service.CreateDeviceRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				dev, err := deps.DeviceSvc.CreateDevice(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "device_created", "devices", "racks", "health")
				okResp(c, dev)
			})

			proj.PUT("/devices/:id", func(c *gin.Context) {
				var req service.UpdateDeviceRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.DeviceSvc.UpdateDevice(pid, c.Param("id"), req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "device_updated", "devices", "links", "bom", "racks", "health")
				okResp(c, res)
			})

			proj.DELETE("/devices/:id", func(c *gin.Context) {
				pid := c.Param("pid")
				res, err := deps.DeviceSvc.DeleteDeviceDetailed(pid, c.Param("id"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "device_deleted", "devices", "links", "bom", "racks", "canvas", "health")
				okResp(c, res)
			})

			proj.POST("/devices/batch-delete/preview", func(c *gin.Context) {
				var req model.BatchDeleteDevicesRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				prev, err := deps.DeviceSvc.PreviewBatchDeleteDevices(c.Param("pid"), req.DeviceIDs)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, prev)
			})

			proj.POST("/devices/batch-delete", func(c *gin.Context) {
				var req model.BatchDeleteDevicesRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.DeviceSvc.BatchDeleteDevices(pid, req.DeviceIDs)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				for _, warning := range res.MaintenanceWarnings {
					appendResponseWarning(c, warning)
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "devices_batch_deleted", "devices", "links", "racks", "bom", "canvas", "health")
				okResp(c, res)
			})

			proj.PUT("/devices/:id/chassis-cards", func(c *gin.Context) {
				var req struct {
					Slots []service.SlotCardConfigInput `json:"slots"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				dev, err := deps.DeviceSvc.ConfigureChassisCards(pid, c.Param("id"), req.Slots)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "chassis_cards_updated", "devices", "links", "bom", "racks", "health")
				okResp(c, dev)
			})

			proj.PATCH("/devices/positions", func(c *gin.Context) {
				var req struct {
					Positions []model.DevicePositionPatch `json:"positions"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				count, err := deps.DeviceSvc.UpdateDevicePositionsDetailed(pid, req.Positions)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "positions_updated", "positions")
				okResp(c, gin.H{"updated": count})
			})

			proj.PATCH("/devices/colors", func(c *gin.Context) {
				var req model.BatchDeviceColorRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				count, err := deps.DeviceSvc.BatchUpdateDeviceColorsDetailed(pid, req.DeviceIDs, req.CanvasColor)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "device_colors_updated", "devices")
				okResp(c, gin.H{"updated": count})
			})

			proj.POST("/devices/:id/clone", func(c *gin.Context) {
				var req model.CloneDeviceRequest
				if !bindOptionalJSON(c, &req) {
					return
				}
				pid := c.Param("pid")
				dev, err := deps.DeviceSvc.CloneDevice(pid, c.Param("id"), req.OffsetX, req.OffsetY)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "device_cloned", "devices", "racks", "health")
				okResp(c, dev)
			})

			// E1: Move device U slot / cabinet via drag-and-drop in rack view
			proj.PATCH("/devices/:id/rack-slot", func(c *gin.Context) {
				var req model.MoveDeviceRackSlotRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				dev, err := deps.DeviceSvc.MoveDeviceRackSlot(pid, c.Param("id"), req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "device_rack_moved", "devices", "links", "bom", "racks", "health")
				okResp(c, dev)
			})

			// B9: Change device template / model migration
			proj.POST("/devices/:id/change-template/preview", func(c *gin.Context) {
				var req struct {
					NewTemplateID string `json:"new_template_id"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				preview, err := deps.DeviceSvc.PreviewChangeDeviceTemplate(c.Param("pid"), c.Param("id"), req.NewTemplateID)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, preview)
			})

			proj.POST("/devices/:id/change-template", func(c *gin.Context) {
				var req model.ChangeDeviceTemplateRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.DeviceSvc.ChangeDeviceTemplate(pid, c.Param("id"), req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "device_template_changed", "devices", "links", "racks", "bom", "health")
				okResp(c, res)
			})

			proj.GET("/filter-matches", func(c *gin.Context) {
				scope := c.Query("scope")
				if scope != "devices" && scope != "links" && scope != "oob" {
					c.JSON(http.StatusBadRequest, gin.H{"code": -1, "message": "scope 仅支持 devices、links 或 oob", "data": gin.H{"kind": "invalid_filter_scope", "field": "scope"}})
					return
				}
				mode := filter.KeywordMode(c.Query("keyword_mode"))
				if mode == "" {
					mode = filter.KeywordModeText
				}
				queryCtx, cancel := keywordQueryContext(c, deps)
				defer cancel()
				keywordField := c.Query("keyword_field")
				if keywordField == "" {
					keywordField = string(filter.KeywordFieldAll)
				}
				ids, err := deps.DeviceSvc.ListProjectFilterMatchesWithField(queryCtx, c.Param("pid"), scope, c.Query("keyword"), mode, keywordField)
				if queryCtx.Err() != nil {
					err = queryCtx.Err()
				}
				if err != nil {
					keywordQueryError(c, err)
					return
				}
				if ids == nil {
					ids = []string{}
				}
				okResp(c, gin.H{"scope": scope, "keyword_mode": mode, "keyword_field": keywordField, "ids": ids})
			})

			proj.GET("/interfaces", func(c *gin.Context) {
				tags, err := parseTagQuery(c)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				colFilters, err := filter.ParseColumnFiltersJSON("ports", c.Query("col_filters"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				page, _ := strconv.Atoi(c.Query("page"))
				pageSize, _ := strconv.Atoi(c.Query("page_size"))
				flt := model.ProjectInterfacesFilter{
					Keyword:      c.Query("keyword"),
					KeywordMode:  c.Query("keyword_mode"),
					KeywordField: c.Query("keyword_field"),
					DeviceID:     c.Query("device_id"),
					Room:         c.Query("room"),
					Role:         c.Query("role"),
					PortRate:     c.Query("port_rate"),
					Connector:    c.Query("connector"),
					PortRole:     c.Query("port_role"),
					Occupied:     c.Query("occupied"),
					Tags:         tags,
					TagMode:      c.Query("tag_mode"),
					ColFilters:   colFilters,
					SortBy:       c.Query("sort_by"),
					SortOrder:    c.Query("sort_order"),
					Page:         page,
					PageSize:     pageSize,
				}
				queryCtx, cancel := keywordQueryContext(c, deps)
				defer cancel()
				res, err := deps.DeviceSvc.ListProjectInterfacesContext(queryCtx, c.Param("pid"), flt)
				if queryCtx.Err() != nil {
					err = queryCtx.Err()
				}
				if err != nil {
					keywordQueryError(c, err)
					return
				}
				okResp(c, res)
			})
			proj.GET("/interfaces/column-values", func(c *gin.Context) {
				tags, err := parseTagQuery(c)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				colFilters, err := filter.ParseColumnFiltersJSON("ports", c.Query("col_filters"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				limit, _ := strconv.Atoi(c.Query("limit"))
				flt := model.ProjectInterfacesFilter{
					Keyword:      c.Query("keyword"),
					KeywordMode:  c.Query("keyword_mode"),
					KeywordField: c.Query("keyword_field"),
					DeviceID:     c.Query("device_id"),
					Room:         c.Query("room"),
					Role:         c.Query("role"),
					PortRate:     c.Query("port_rate"),
					Connector:    c.Query("connector"),
					PortRole:     c.Query("port_role"),
					Occupied:     c.Query("occupied"),
					Tags:         tags,
					TagMode:      c.Query("tag_mode"),
					ColFilters:   colFilters,
				}
				queryCtx, cancel := keywordQueryContext(c, deps)
				defer cancel()
				res, err := deps.DeviceSvc.ListProjectInterfaceColumnValuesContext(
					queryCtx,
					c.Param("pid"),
					flt,
					c.Query("column"),
					c.Query("search"),
					limit,
				)
				if queryCtx.Err() != nil {
					err = queryCtx.Err()
				}
				if err != nil {
					keywordQueryError(c, err)
					return
				}
				okResp(c, res)
			})
			proj.GET("/devices/:id/interfaces", func(c *gin.Context) {
				list, err := deps.DeviceSvc.ListDeviceInterfaces(c.Param("pid"), c.Param("id"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, list)
			})

			proj.PATCH("/interfaces/:iid", func(c *gin.Context) {
				var req struct {
					PortRate      string `json:"port_rate"`
					ConfirmLinked bool   `json:"confirm_linked"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.DeviceSvc.SwitchInterfaceRateWithConfirm(pid, c.Param("iid"), req.PortRate, req.ConfirmLinked)
				if err != nil {
					var linkedErr *service.ErrLinkedPortRateSwitch
					if errors.As(err, &linkedErr) {
						c.JSON(http.StatusConflict, gin.H{
							"code":    -1,
							"message": linkedErr.Message,
							"data": gin.H{
								"requires_confirm":      true,
								"affected_link_id":      linkedErr.AffectedLinkID,
								"affected_link_summary": linkedErr.AffectedLinkSummary,
							},
						})
						return
					}
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "interface_rate_switched", "devices", "links", "bom", "health")
				okResp(c, res)
			})

			// Project Links & Multi-Dimensional Batch Cable Length Adjustment
			proj.GET("/links", func(c *gin.Context) {
				list, err := deps.LinkSvc.ListLinks(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, list)
			})

			proj.POST("/links", func(c *gin.Context) {
				raw, err := readLimitedBody(c.Request.Body, 2*1024*1024)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				trimmed := bytes.TrimSpace(raw)
				var inputs []service.CreateLinkInput
				if len(trimmed) > 0 && trimmed[0] == '[' {
					if err := json.Unmarshal(trimmed, &inputs); err != nil {
						errResp(c, http.StatusBadRequest, err)
						return
					}
				} else {
					var wrapper struct {
						Links []service.CreateLinkInput `json:"links"`
					}
					if json.Unmarshal(trimmed, &wrapper) == nil && len(wrapper.Links) > 0 {
						inputs = wrapper.Links
					} else {
						var single service.CreateLinkInput
						if err := json.Unmarshal(trimmed, &single); err != nil {
							errResp(c, http.StatusBadRequest, err)
							return
						}
						inputs = []service.CreateLinkInput{single}
					}
				}
				pid := c.Param("pid")
				created, err := deps.LinkSvc.CreateLinks(pid, inputs)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "links_created", "devices", "links", "bom", "health")
				okResp(c, created)
			})

			proj.PUT("/links/:id", func(c *gin.Context) {
				var req service.CreateLinkInput
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				updated, err := deps.LinkSvc.UpdateLink(pid, c.Param("id"), req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "link_updated", "devices", "links", "bom", "health")
				okResp(c, updated)
			})

			proj.DELETE("/links/:id", func(c *gin.Context) {
				pid := c.Param("pid")
				res, err := deps.LinkSvc.DeleteLinkDetailed(pid, c.Param("id"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "link_deleted", "devices", "links", "bom", "health")
				okResp(c, res)
			})

			proj.POST("/links/batch-delete/preview", func(c *gin.Context) {
				var req model.BatchDeleteLinksRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				prev, err := deps.LinkSvc.PreviewBatchDeleteLinks(c.Param("pid"), req.LinkIDs)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, prev)
			})

			proj.POST("/links/batch-delete", func(c *gin.Context) {
				var req model.BatchDeleteLinksRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.LinkSvc.BatchDeleteLinks(pid, req.LinkIDs)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "links_batch_deleted", "links", "devices", "bom", "health")
				okResp(c, res)
			})

			proj.PATCH("/links/batch-attributes", func(c *gin.Context) {
				var req model.BatchUpdateLinkAttributesRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				count, warnings, err := deps.LinkSvc.BatchUpdateLinkAttributes(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "batch_link_attributes_updated", "links", "bom", "health")
				okResp(c, gin.H{"affected_count": count, "media_warnings": warnings})
			})

			proj.POST("/links/batch-length/preview", func(c *gin.Context) {
				var filter model.BatchLengthFilter
				if err := c.ShouldBindJSON(&filter); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				matched, token, err := deps.LinkSvc.PreviewBatchLengthWithToken(c.Param("pid"), filter)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, gin.H{"count": len(matched), "links": matched, "preview_token": token})
			})

			proj.PATCH("/links/batch-length", func(c *gin.Context) {
				var filter model.BatchLengthFilter
				if err := c.ShouldBindJSON(&filter); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if strings.TrimSpace(filter.PreviewToken) == "" {
					errResp(c, http.StatusBadRequest, fmt.Errorf("请先预览批量修改，再提交预览令牌"))
					return
				}
				pid := c.Param("pid")
				count, err := deps.LinkSvc.ApplyBatchLength(pid, filter)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "batch_length_applied", "links", "bom", "health")
				okResp(c, gin.H{"affected_count": count})
			})

			proj.POST("/links/batch-update/preview", func(c *gin.Context) {
				var filter model.BatchLengthFilter
				if err := c.ShouldBindJSON(&filter); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				matched, token, err := deps.LinkSvc.PreviewBatchLengthWithToken(c.Param("pid"), filter)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, gin.H{"count": len(matched), "links": matched, "preview_token": token})
			})

			proj.PATCH("/links/batch-update", func(c *gin.Context) {
				var req model.BatchLinkUpdateRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if strings.TrimSpace(req.PreviewToken) == "" {
					errResp(c, http.StatusBadRequest, fmt.Errorf("请先预览批量修改，再提交预览令牌"))
					return
				}
				pid := c.Param("pid")
				count, warnings, err := deps.LinkSvc.ApplyBatchLinkUpdate(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "batch_links_updated", "links", "bom", "health")
				okResp(c, gin.H{"affected_count": count, "media_warnings": warnings})
			})

			// Racks & BOM
			proj.GET("/racks", func(c *gin.Context) {
				racks, err := deps.RackSvc.ListRacks(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, racks)
			})

			proj.POST("/racks", func(c *gin.Context) {
				var req model.CreateCabinetRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				cab, err := deps.RackSvc.CreateCabinet(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "rack_created", "racks", "health")
				okResp(c, cab)
			})

			proj.PUT("/racks/:id", func(c *gin.Context) {
				var req model.UpdateCabinetRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				warnings, err := deps.RackSvc.UpdateCabinetDetailed(pid, c.Param("id"), req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "rack_updated", "devices", "links", "bom", "racks", "health")
				okResp(c, gin.H{"updated": true, "media_warnings": warnings})
			})

			proj.DELETE("/racks/:id", func(c *gin.Context) {
				evict := strings.EqualFold(c.Query("evict_devices"), "true") || c.Query("evict_devices") == "1"
				pid := c.Param("pid")
				res, err := deps.RackSvc.DeleteCabinet(pid, c.Param("id"), evict)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "rack_deleted", "devices", "links", "bom", "racks", "health")
				okResp(c, res)
			})

			proj.PATCH("/racks/:id/capacities", func(c *gin.Context) {
				var req struct {
					MaxPowerW   float64 `json:"max_power_w"`
					MaxWeightKg float64 `json:"max_weight_kg"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				if err := deps.RackSvc.UpdateCabinetCapacities(pid, c.Param("id"), req.MaxPowerW, req.MaxWeightKg); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "rack_updated", "racks", "health")
				okResp(c, gin.H{"updated": true})
			})

			proj.PATCH("/racks/batch-u", func(c *gin.Context) {
				var req struct {
					TotalU      int  `json:"total_u"`
					OnlyDefault bool `json:"only_default"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				affected, err := deps.RackSvc.BatchUpdateTotalU(pid, req.TotalU, req.OnlyDefault)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "racks_batch_u_updated", "project", "devices", "racks", "health")
				okResp(c, gin.H{"affected_count": affected, "total_u": req.TotalU})
			})

			proj.GET("/stats/bom", func(c *gin.Context) {
				pid := c.Param("pid")
				bom, err := deps.LinkSvc.GetBOMSummary(pid)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if devs, dErr := deps.DeviceSvc.ListDevices(pid); dErr == nil {
					service.PopulateBOMProcurement(bom, devs)
				}
				okResp(c, bom)
			})

			// Excel Import & 6-Sheet LLD / PDF Export
			proj.GET("/excel/template", func(c *gin.Context) {
				b, err := deps.ExcelImpSvc.GenerateDeviceImportTemplateForProject(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusInternalServerError, err)
					return
				}
				c.Header("Content-Disposition", `attachment; filename="LingTopo_Device_Import_Template.xlsx"`)
				c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b)
			})

			proj.POST("/excel/preview", func(c *gin.Context) {
				fh, err := c.FormFile("file")
				if err != nil {
					errResp(c, http.StatusBadRequest, fmt.Errorf("请选择要预检的 .xlsx 文件"))
					return
				}
				f, err := fh.Open()
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				defer f.Close()
				fileBytes, err := readLimitedBody(f, 32*1024*1024)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				rep, err := deps.ExcelImpSvc.PreviewDevicesExcel(c.Param("pid"), fileBytes)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, rep)
			})

			proj.POST("/excel/import", func(c *gin.Context) {
				fh, err := c.FormFile("file")
				if err != nil {
					errResp(c, http.StatusBadRequest, fmt.Errorf("请选择要导入的 .xlsx 文件"))
					return
				}
				f, err := fh.Open()
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				defer f.Close()
				fileBytes, err := readLimitedBody(f, 32*1024*1024)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				report, err := deps.ExcelImpSvc.ImportDevicesExcel(pid, fileBytes)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "excel_imported", "devices", "links", "bom", "racks", "health")
				okResp(c, report)
			})

			// Topology Restoration from Link Matrix Excel
			proj.GET("/topology-plan/template", func(c *gin.Context) {
				b, err := deps.TopoPlanSvc.GenerateLinkPlanTemplate(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				c.Header("Content-Disposition", `attachment; filename="LingTopo_Topology_Link_Plan_Template.xlsx"`)
				c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b)
			})

			proj.POST("/topology-plan/preview", func(c *gin.Context) {
				fileBytes, opts, err := parseTopologyPlanUpload(c)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				preview, err := deps.TopoPlanSvc.PreviewTopologyFromExcel(c.Param("pid"), fileBytes, opts)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, preview)
			})

			proj.POST("/topology-plan/restore", func(c *gin.Context) {
				fileBytes, opts, err := parseTopologyPlanUpload(c)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				res, err := deps.TopoPlanSvc.RestoreTopologyFromExcel(pid, fileBytes, opts)
				if err != nil {
					if res != nil {
						c.JSON(http.StatusBadRequest, gin.H{"code": -1, "message": err.Error(), "data": res})
						return
					}
					errResp(c, http.StatusBadRequest, err)
					return
				}
				for _, warning := range res.MaintenanceWarnings {
					appendResponseWarning(c, warning)
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "topology_restored", "devices", "positions", "links", "bom", "racks", "health")
				okResp(c, res)
			})

			proj.POST("/export/lld", func(c *gin.Context) {
				var opts service.LLDExportOptions
				if !bindOptionalJSON(c, &opts) {
					return
				}
				pid := c.Param("pid")
				b, dlName, err := deps.LLDExpSvc.GenerateLLDWorkbook(pid, opts)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if deps.ExportCenterSvc != nil {
					recordExportHistoryWarning(c, deps.ExportCenterSvc, pid, "lld_xlsx", dlName, b)
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b)
			})

			exportTable := func(c *gin.Context) {
				tags, err := parseTagQuery(c)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				tab := c.Param("tab")
				if tab == "" {
					tab = c.Query("tab")
				}
				colScope := strings.ToLower(strings.TrimSpace(tab))
				if colScope != "links" && colScope != "ports" && colScope != "oob" {
					colScope = "devices"
				}
				colFilters, err := filter.ParseColumnFiltersJSON(colScope, c.Query("col_filters"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				isBoolTrue := func(v string) bool {
					return strings.EqualFold(v, "1") || strings.EqualFold(v, "true")
				}
				b, dlName, err := deps.LLDExpSvc.ExportTableXLSXFilteredContext(c.Request.Context(), c.Param("pid"), tab, service.TableExportFilter{
					Tags:              tags,
					TagMode:           c.Query("tag_mode"),
					LinkTagScope:      c.Query("link_tag_scope"),
					DeviceID:          c.Query("device_id"),
					Role:              c.Query("role"),
					PortRate:          c.Query("port_rate"),
					Connector:         c.Query("connector"),
					PortRole:          c.Query("port_role"),
					Occupied:          c.Query("occupied"),
					Keyword:           c.Query("keyword"),
					KeywordMode:       c.Query("keyword_mode"),
					KeywordField:      c.Query("keyword_field"),
					UsageFilter:       c.Query("usage"),
					OOBOnlyMissing:    isBoolTrue(c.Query("oob_only_missing")),
					OOBOnlyMissingIP:  isBoolTrue(c.Query("oob_only_missing_ip")),
					Region:            c.Query("region"),
					Room:              c.Query("room"),
					Cabinet:           c.Query("cabinet"),
					Category:          c.Query("category"),
					FormFactor:        c.Query("form_factor"),
					Tier:              c.Query("tier"),
					Status:            c.Query("status"),
					OnCanvas:          c.Query("on_canvas"),
					KPIPreset:         c.Query("kpi_preset"),
					SpaceType:         c.Query("space_type"),
					FiberType:         c.Query("fiber_type"),
					OnlyMissingLength: isBoolTrue(c.Query("only_missing_length")),
					OnlyMediaWarning:  isBoolTrue(c.Query("only_media_warning")),
					ColFilters:        colFilters,
					SortBy:            c.Query("sort_by"),
					SortOrder:         c.Query("sort_order"),
				})
				if err != nil {
					keywordQueryError(c, err)
					return
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b)
			}
			proj.GET("/export/table", exportTable)
			proj.GET("/export/table/:tab", exportTable)

			// A5: Full Port Allocation XLSX
			proj.GET("/export/port-allocation", func(c *gin.Context) {
				pid := c.Param("pid")
				b, dlName, err := deps.LLDExpSvc.ExportPortAllocationXLSX(pid)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if deps.ExportCenterSvc != nil {
					recordExportHistoryWarning(c, deps.ExportCenterSvc, pid, "port_alloc_xlsx", dlName, b)
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b)
			})

			// A12: Printable Cable Labels XLSX
			proj.GET("/export/cable-labels", func(c *gin.Context) {
				pid := c.Param("pid")
				b, dlName, err := deps.LLDExpSvc.ExportCableLabelsXLSX(pid)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if deps.ExportCenterSvc != nil {
					recordExportHistoryWarning(c, deps.ExportCenterSvc, pid, "cable_labels_xlsx", dlName, b)
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b)
			})

			// A11: Rack Elevation Independent Vector SVG & PDF
			proj.GET("/export/racks/svg", func(c *gin.Context) {
				pid := c.Param("pid")
				b, dlName, err := deps.PDFExpSvc.ExportRackElevationSVG(pid, c.Query("room"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if deps.ExportCenterSvc != nil {
					recordExportHistoryWarning(c, deps.ExportCenterSvc, pid, "rack_svg", dlName, b)
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "image/svg+xml; charset=utf-8", b)
			})

			proj.POST("/export/racks/pdf", func(c *gin.Context) {
				var req struct {
					RoomFilter string `json:"room_filter"`
					PaperSize  string `json:"paper_size"`
				}
				if !bindOptionalJSON(c, &req) {
					return
				}
				pid := c.Param("pid")
				b, dlName, err := deps.PDFExpSvc.RenderRackElevationPDF(pid, req.RoomFilter, req.PaperSize)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if deps.ExportCenterSvc != nil {
					recordExportHistoryWarning(c, deps.ExportCenterSvc, pid, "rack_pdf", dlName, b)
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "application/pdf", b)
			})

			proj.POST("/export/pdf", func(c *gin.Context) {
				var req service.PDFExportRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				b, dlName, err := deps.PDFExpSvc.RenderTopologyPDF(pid, req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if deps.ExportCenterSvc != nil {
					recordExportHistoryWarning(c, deps.ExportCenterSvc, pid, "topology_pdf", dlName, b)
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "application/pdf", b)
			})

			// A10: One-click Delivery Package ZIP & Export History
			proj.POST("/export/delivery-package", func(c *gin.Context) {
				if deps.ExportCenterSvc == nil {
					errResp(c, http.StatusInternalServerError, fmt.Errorf("导出中心服务未初始化"))
					return
				}
				var req model.DeliveryPackageOptions
				if !bindOptionalJSON(c, &req) {
					return
				}
				b, dlName, err := deps.ExportCenterSvc.BuildDeliveryPackage(c.Param("pid"), req)
				if err != nil {
					var warning *service.ExportMaintenanceWarning
					if !errors.As(err, &warning) || len(b) == 0 || dlName == "" {
						errResp(c, http.StatusBadRequest, err)
						return
					}
					appendResponseWarning(c, warning.Error())
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "application/zip", b)
			})

			// Port Panel Batch Data & ZIP Export
			proj.GET("/port-panels", func(c *gin.Context) {
				grouped, err := deps.DeviceSvc.ListAllDeviceInterfaces(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, grouped)
			})

			proj.POST("/export/port-panels/zip", func(c *gin.Context) {
				if deps.ExportCenterSvc == nil {
					errResp(c, http.StatusInternalServerError, fmt.Errorf("导出中心服务未初始化"))
					return
				}
				mediaType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
				var (
					b      []byte
					dlName string
					err    error
				)
				if mediaType == "multipart/form-data" {
					mr, mrErr := c.Request.MultipartReader()
					if mrErr != nil {
						errResp(c, http.StatusBadRequest, fmt.Errorf("解析多文件上传失败: %w", mrErr))
						return
					}
					var (
						zipName   string
						entries   []service.PortPanelZipBinaryEntry
						remaining = MaxRequestBodyBytes
					)
					for {
						part, nextErr := mr.NextPart()
						if errors.Is(nextErr, io.EOF) {
							break
						}
						if nextErr != nil {
							errResp(c, http.StatusBadRequest, fmt.Errorf("读取多文件上传分片失败: %w", nextErr))
							return
						}
						field := part.FormName()
						switch field {
						case "zip_name":
							rawName, readErr := readLimitedBody(part, 512)
							_ = part.Close()
							if readErr != nil {
								errResp(c, http.StatusBadRequest, fmt.Errorf("压缩包文件名过长或读取失败: %w", readErr))
								return
							}
							zipName = strings.TrimSpace(string(rawName))
						case "files", "file":
							if len(entries) >= service.MaxPortPanelZipFiles {
								_ = part.Close()
								errResp(c, http.StatusBadRequest, fmt.Errorf("单次最多打包 %d 张端口面板图片", service.MaxPortPanelZipFiles))
								return
							}
							payload, readErr := readLimitedBody(part, remaining)
							filename := part.FileName()
							_ = part.Close()
							if readErr != nil {
								if errors.Is(readErr, errRequestTooLarge) {
									errResp(c, http.StatusRequestEntityTooLarge, readErr)
								} else {
									errResp(c, http.StatusBadRequest, fmt.Errorf("读取端口面板图片 [%s] 失败: %w", filename, readErr))
								}
								return
							}
							remaining -= int64(len(payload))
							entries = append(entries, service.PortPanelZipBinaryEntry{
								Filename: filename,
								Content:  payload,
							})
						default:
							_ = part.Close()
						}
					}
					b, dlName, err = deps.ExportCenterSvc.BuildPortPanelsZipFromEntries(c.Param("pid"), zipName, entries)
				} else {
					var req service.PortPanelsZipRequest
					if bindErr := c.ShouldBindJSON(&req); bindErr != nil {
						errResp(c, http.StatusBadRequest, bindErr)
						return
					}
					b, dlName, err = deps.ExportCenterSvc.BuildPortPanelsZip(c.Param("pid"), req)
				}
				if err != nil {
					var warning *service.ExportMaintenanceWarning
					if !errors.As(err, &warning) || len(b) == 0 || dlName == "" {
						errResp(c, http.StatusBadRequest, err)
						return
					}
					appendResponseWarning(c, warning.Error())
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "application/zip", b)
			})

			proj.GET("/exports/history", func(c *gin.Context) {
				if deps.ExportCenterSvc == nil {
					okResp(c, []model.ExportHistoryItem{})
					return
				}
				items, err := deps.ExportCenterSvc.ListExportHistory(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, items)
			})

			proj.GET("/exports/history/:hid/download", func(c *gin.Context) {
				if deps.ExportCenterSvc == nil {
					errResp(c, http.StatusNotFound, fmt.Errorf("导出中心服务未初始化"))
					return
				}
				b, dlName, err := deps.ExportCenterSvc.ReadExportHistoryFile(c.Param("pid"), c.Param("hid"))
				if err != nil {
					errResp(c, http.StatusNotFound, err)
					return
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "application/octet-stream", b)
			})

			proj.DELETE("/exports/history/:hid", func(c *gin.Context) {
				if deps.ExportCenterSvc == nil {
					errResp(c, http.StatusNotFound, fmt.Errorf("导出中心服务未初始化"))
					return
				}
				if err := deps.ExportCenterSvc.DeleteExportHistoryItem(c.Param("pid"), c.Param("hid")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, gin.H{"deleted": true})
			})

			// Pre-delivery Design Health Check (A1)
			proj.GET("/health-check", func(c *gin.Context) {
				res, err := deps.HealthSvc.RunHealthCheck(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, res)
			})

			// Backups & Recycle Bin (F1)
			proj.GET("/backups", func(c *gin.Context) {
				list, err := deps.BackupSvc.ListBackups(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, list)
			})

			proj.POST("/backups", func(c *gin.Context) {
				var req struct {
					Reason string `json:"reason"`
				}
				if !bindOptionalJSON(c, &req) {
					return
				}
				if strings.TrimSpace(req.Reason) == "" {
					req.Reason = "manual"
				}
				item, err := deps.BackupSvc.CreateBackup(c.Param("pid"), req.Reason)
				if err != nil {
					var warning *service.BackupPruneWarning
					if !errors.As(err, &warning) || item == nil {
						errResp(c, http.StatusBadRequest, err)
						return
					}
					appendResponseWarning(c, warning.Error())
				}
				okResp(c, item)
			})

			proj.POST("/backups/:bid/restore", func(c *gin.Context) {
				pid := c.Param("pid")
				result := gin.H{"restored": true}
				if err := deps.BackupSvc.RestoreBackup(pid, c.Param("bid")); err != nil {
					var warning *service.BackupPruneWarning
					if !errors.As(err, &warning) || warning.Backup == nil {
						errResp(c, http.StatusBadRequest, err)
						return
					}
					appendResponseWarning(c, warning.Error())
					result["maintenance_warnings"] = []string{warning.Error()}
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "backup_restored", "project", "devices", "links", "bom", "racks", "canvas", "health")
				okResp(c, result)
			})

			proj.DELETE("/backups/:bid", func(c *gin.Context) {
				if err := deps.BackupSvc.DeleteBackup(c.Param("pid"), c.Param("bid")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, gin.H{"deleted": true})
			})

			// F2: Snapshot & Current Project Design Diff Comparison + Export
			proj.GET("/backups/diff", func(c *gin.Context) {
				if deps.DiffSvc == nil {
					errResp(c, http.StatusInternalServerError, fmt.Errorf("设计对比服务未初始化"))
					return
				}
				rep, err := deps.DiffSvc.CompareSnapshots(c.Param("pid"), c.Query("base"), c.Query("target"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, rep)
			})

			proj.GET("/backups/diff/export", func(c *gin.Context) {
				if deps.DiffSvc == nil {
					errResp(c, http.StatusInternalServerError, fmt.Errorf("设计对比服务未初始化"))
					return
				}
				b, dlName, err := deps.DiffSvc.ExportDesignDiffXLSX(c.Param("pid"), c.Query("base"), c.Query("target"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEncodeFilename(dlName)))
				c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b)
			})

			proj.GET("/recycle-bin", func(c *gin.Context) {
				list, err := deps.BackupSvc.ListRecycleBin(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, list)
			})

			proj.POST("/recycle-bin/batches/:bid/restore", func(c *gin.Context) {
				pid := c.Param("pid")
				res, err := deps.BackupSvc.RestoreRecycleBatch(pid, c.Param("bid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "recycle_batch_restored", "devices", "links", "racks", "bom", "health")
				okResp(c, res)
			})

			proj.DELETE("/recycle-bin/batches/:bid", func(c *gin.Context) {
				if err := deps.BackupSvc.PurgeRecycleBatch(c.Param("pid"), c.Param("bid")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, gin.H{"deleted": true})
			})

			proj.POST("/recycle-bin/:rid/restore", func(c *gin.Context) {
				pid := c.Param("pid")
				res, err := deps.BackupSvc.RestoreRecycleBinItem(pid, c.Param("rid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "recycle_restored", "devices", "links", "bom", "racks", "health")
				okResp(c, res)
			})

			proj.DELETE("/recycle-bin/:rid", func(c *gin.Context) {
				if err := deps.BackupSvc.PurgeRecycleBinItem(c.Param("pid"), c.Param("rid")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, gin.H{"deleted": true})
			})

			proj.DELETE("/recycle-bin", func(c *gin.Context) {
				result := gin.H{"emptied": true}
				if err := deps.BackupSvc.EmptyRecycleBin(c.Param("pid")); err != nil {
					var warning *service.BackupPruneWarning
					if !errors.As(err, &warning) || warning.Backup == nil {
						errResp(c, http.StatusBadRequest, err)
						return
					}
					appendResponseWarning(c, warning.Error())
					result["maintenance_warnings"] = []string{warning.Error()}
				}
				okResp(c, result)
			})

			// Canvas State, Preferences & D5 Annotations / External Schematic Nodes
			proj.GET("/canvas/state", func(c *gin.Context) {
				state, err := deps.CanvasSvc.GetCanvasState(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, state)
			})

			proj.POST("/canvas/annotations", func(c *gin.Context) {
				var req model.CanvasAnnotation
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				ann, err := deps.CanvasSvc.CreateAnnotation(pid, &req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "canvas_annotation_created", "canvas")
				okResp(c, ann)
			})

			proj.PUT("/canvas/annotations/:aid", func(c *gin.Context) {
				var req model.CanvasAnnotationPatch
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				ann, err := deps.CanvasSvc.UpdateAnnotation(pid, c.Param("aid"), &req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "canvas_annotation_updated", "canvas")
				okResp(c, ann)
			})

			proj.DELETE("/canvas/annotations/:aid", func(c *gin.Context) {
				pid := c.Param("pid")
				if err := deps.CanvasSvc.DeleteAnnotation(pid, c.Param("aid")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "canvas_annotation_deleted", "canvas")
				okResp(c, gin.H{"deleted": true})
			})

			proj.PUT("/canvas/prefs", func(c *gin.Context) {
				raw, err := readLimitedBody(c.Request.Body, 64*1024)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				if err := deps.CanvasSvc.SaveCanvasPrefs(c.Param("pid"), json.RawMessage(raw)); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, gin.H{"saved": true})
			})

			proj.DELETE("/canvas/active-layout", func(c *gin.Context) {
				pid := c.Param("pid")
				if err := deps.CanvasSvc.ClearActiveCanvasLayout(pid); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "canvas_realtime_selected", "canvas")
				okResp(c, gin.H{"cleared": true})
			})

			proj.GET("/canvas/layouts", func(c *gin.Context) {
				layouts, activeID, err := deps.CanvasSvc.ListCanvasLayouts(c.Param("pid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				okResp(c, gin.H{
					"layouts":          layouts,
					"active_layout_id": activeID,
				})
			})

			proj.GET("/canvas/layouts/:lid", func(c *gin.Context) {
				detail, err := deps.CanvasSvc.GetCanvasLayoutDetail(c.Param("pid"), c.Param("lid"))
				if err != nil {
					status := http.StatusBadRequest
					if errors.Is(err, service.ErrCanvasLayoutNotFound) {
						status = http.StatusNotFound
					}
					errResp(c, status, err)
					return
				}
				okResp(c, detail)
			})

			proj.PUT("/canvas/layouts/reorder", func(c *gin.Context) {
				var req model.ReorderCanvasLayoutsRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				ids := req.IDs
				if len(ids) == 0 {
					ids = req.LayoutIDs
				}
				pid := c.Param("pid")
				layouts, err := deps.CanvasSvc.ReorderCanvasLayouts(pid, ids)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "canvas_layouts_reordered", "canvas")
				okResp(c, layouts)
			})

			proj.POST("/canvas/layouts", func(c *gin.Context) {
				var req model.SaveCanvasLayoutRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				saved, err := deps.CanvasSvc.SaveCanvasLayout(pid, &req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "canvas_layout_saved", "canvas")
				okResp(c, saved)
			})

			proj.PUT("/canvas/layouts/:lid", func(c *gin.Context) {
				var req model.UpdateCanvasLayoutRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				pid := c.Param("pid")
				updated, err := deps.CanvasSvc.UpdateCanvasLayout(pid, c.Param("lid"), &req)
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "canvas_layout_updated", "canvas")
				okResp(c, updated)
			})

			proj.POST("/canvas/layouts/:lid/apply", func(c *gin.Context) {
				pid := c.Param("pid")
				res, err := deps.CanvasSvc.ApplyCanvasLayout(pid, c.Param("lid"))
				if err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "canvas_layout_applied", "positions", "canvas")
				okResp(c, res)
			})

			proj.DELETE("/canvas/layouts/:lid", func(c *gin.Context) {
				pid := c.Param("pid")
				if err := deps.CanvasSvc.DeleteCanvasLayout(pid, c.Param("lid")); err != nil {
					errResp(c, http.StatusBadRequest, err)
					return
				}
				deps.WSHub.BroadcastProjectUpdate(pid, c.GetHeader("X-Client-ID"), "canvas_layout_deleted", "canvas")
				okResp(c, gin.H{"deleted": true})
			})
		}
	}

	r.NoRoute(embeddedSPAFallback(deps.WebDistFS))

	return r
}

func urlEncodeFilename(s string) string {
	var b strings.Builder
	for _, bt := range []byte(s) {
		if (bt >= 'a' && bt <= 'z') || (bt >= 'A' && bt <= 'Z') || (bt >= '0' && bt <= '9') || bt == '-' || bt == '_' || bt == '.' {
			b.WriteByte(bt)
		} else {
			fmt.Fprintf(&b, "%%%02X", bt)
		}
	}
	return b.String()
}

func parseTopologyPlanUpload(c *gin.Context) ([]byte, model.TopologyRestoreOptions, error) {
	var opts model.TopologyRestoreOptions
	fh, err := c.FormFile("file")
	if err != nil {
		return nil, opts, fmt.Errorf("请选择要上传的连线表 .xlsx 文件")
	}
	f, err := fh.Open()
	if err != nil {
		return nil, opts, err
	}
	defer f.Close()

	fileBytes, err := readLimitedBody(f, 32*1024*1024)
	if err != nil {
		return nil, opts, err
	}
	opts.LayoutMode = strings.TrimSpace(c.DefaultPostForm("layout_mode", "smart_hierarchy"))
	opts.ReplaceExistingLinks = strings.EqualFold(strings.TrimSpace(c.PostForm("replace_existing_links")), "true")
	return fileBytes, opts, nil
}
