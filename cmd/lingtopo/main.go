package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"lingtopo"
	"lingtopo/internal/api"
	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/logger"
	"lingtopo/internal/service"
)

func main() {
	os.Exit(run())
}

func run() int {
	cfg, security, err := parseStartupFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "解析启动参数失败: %v\n", err)
		return 1
	}
	_ = os.Unsetenv("LINGTOPO_AUTH_TOKEN")

	rotLog, err := logger.InitGlobal(cfg.LogsDir, int64(cfg.LogMaxMB)*1024*1024, true)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化日志系统失败: %v\n", err)
		return 1
	}
	defer func() {
		if err := rotLog.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "关闭日志系统失败: %v\n", err)
		}
	}()

	logger.Info("main", "Starting LingTopo %s (OS=%s/%s DataRoot=%s)", config.AppVersion, runtime.GOOS, runtime.GOARCH, cfg.DataRoot)

	globalDB, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		logger.Error("main", "Failed to initialize global.db: %v", err)
		return 1
	}
	defer func() {
		if err := globalDB.Close(); err != nil {
			logger.Error("main", "Closing global database failed: %v", err)
		}
	}()

	projMgr := database.NewProjectDBManager(globalDB, cfg.ProjectsDir)
	defer func() {
		if err := projMgr.CloseAll(); err != nil {
			logger.Error("main", "Closing project databases failed: %v", err)
		}
	}()

	devCenter := service.NewDeviceCenterService(globalDB)
	backupSvc := service.NewBackupService(globalDB, projMgr, cfg.BackupsDir)
	projSvc := service.NewProjectService(globalDB, projMgr, devCenter, cfg.ProjectsDir)
	if err := projSvc.RecoverPendingProjectFileOperations(); err != nil {
		logger.Error("main", "Pending project file operation recovery failed: %v", err)
		fmt.Fprintf(os.Stderr, "恢复未完成的工程文件操作失败: %v\n", err)
		return 1
	}
	projSvc.SetBackupService(backupSvc)
	projSvc.SetExportsDir(cfg.ExportsDir)
	devSvc := service.NewDeviceService(projMgr, devCenter)
	devSvc.SetBackupService(backupSvc)
	rackSvc := service.NewRackService(projMgr)
	linkSvc := service.NewLinkService(projMgr, devCenter)
	excelImpSvc := service.NewExcelImportService(projMgr, devCenter)
	topoPlanSvc := service.NewTopologyPlanService(projMgr, devCenter)
	topoPlanSvc.SetBackupService(backupSvc)
	networkSvc := service.NewNetworkService(projMgr)
	healthSvc := service.NewHealthService(projMgr, devCenter, projSvc, devSvc, linkSvc, rackSvc)
	healthSvc.SetNetworkService(networkSvc)
	canvasSvc := service.NewCanvasService(projMgr)
	lldExpSvc := service.NewLLDExportService(projSvc, devSvc, linkSvc, rackSvc, devCenter)
	lldExpSvc.SetNetworkService(networkSvc)
	pdfExpSvc := service.NewPDFExportService(projSvc, cfg.ExportsDir)
	pdfExpSvc.SetRackService(rackSvc)
	exportCenterSvc := service.NewExportCenterService(cfg.ExportsDir, projSvc, lldExpSvc, pdfExpSvc, devSvc, linkSvc, rackSvc)
	starterSvc := service.NewStarterTemplateService(projSvc, devSvc, linkSvc, devCenter)
	diffSvc := service.NewDesignDiffService(projMgr, projSvc, backupSvc)
	wsHub := api.NewWSHub()

	webFS, err := lingtopo.GetWebDistFS()
	if err != nil {
		logger.Warn("main", "Embedded web dist FS warning: %v", err)
	}

	quitCh := make(chan os.Signal, 1)
	signal.Notify(quitCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quitCh)
	lifecycle := api.NewRequestLifecycle()

	deps := &api.ServerDeps{
		Config:          cfg,
		RotateLog:       rotLog,
		DevCenter:       devCenter,
		ProjectSvc:      projSvc,
		DeviceSvc:       devSvc,
		RackSvc:         rackSvc,
		LinkSvc:         linkSvc,
		ExcelImpSvc:     excelImpSvc,
		TopoPlanSvc:     topoPlanSvc,
		HealthSvc:       healthSvc,
		BackupSvc:       backupSvc,
		CanvasSvc:       canvasSvc,
		LLDExpSvc:       lldExpSvc,
		PDFExpSvc:       pdfExpSvc,
		ExportCenterSvc: exportCenterSvc,
		StarterSvc:      starterSvc,
		DiffSvc:         diffSvc,
		NetworkSvc:      networkSvc,
		WSHub:           wsHub,
		Lifecycle:       lifecycle,
		AllowedOrigins:  security.AllowedOrigins,
		Auth:            security.Auth,
		WebDistFS:       webFS,
		ShutdownFn: func() {
			time.Sleep(150 * time.Millisecond)
			select {
			case quitCh <- syscall.SIGTERM:
			default:
			}
		},
	}

	ln, err := listenWithPortFallback(cfg.Host, cfg.Port, net.Listen)
	if err != nil {
		logger.Error("main", "Failed to start HTTP server: %v", err)
		fmt.Fprintf(os.Stderr, "服务启动失败: %v\n", err)
		return 1
	}

	actualAddr := ln.Addr().(*net.TCPAddr)
	cfg.Port = actualAddr.Port
	router := api.NewRouter(deps)
	browserHost := cfg.Host
	if ip := net.ParseIP(browserHost); browserHost == "" || (ip != nil && ip.IsUnspecified()) {
		browserHost = "127.0.0.1"
		if ip != nil && ip.To4() == nil {
			browserHost = "::1"
		}
	}
	scheme := "http"
	if security.TLSConfig != nil {
		scheme = "https"
	}
	url := scheme + "://" + net.JoinHostPort(browserHost, fmt.Sprint(actualAddr.Port))
	logger.Info("main", "LingTopo Web Server listening on %s", url)

	isNonLoopback := !config.IsLoopbackHost(cfg.Host)
	if isNonLoopback {
		logger.Info("security", "Remote listener %s requires HTTPS and administrator session authentication", cfg.Host)
	}

	fmt.Println("======================================================================")
	fmt.Printf("  LingTopo 网络拓扑与 LLD 自动化设计系统 已启动!\n")
	fmt.Printf("  本地访问地址: %s\n", url)
	if isNonLoopback {
		fmt.Printf("  远程监听 (%s) 已启用 HTTPS 与管理员会话认证；请仅向可信用户提供登录凭据。\n", cfg.Host)
	}
	fmt.Printf("  运行数据目录: %s\n", cfg.DataRoot)
	fmt.Printf("  提示: 请保持本窗口运行，可在网页右上角点击 [安全退出] 关闭服务\n")
	fmt.Println("======================================================================")

	srv := newHTTPServer(router)
	srv.TLSConfig = security.TLSConfig

	go func() {
		var serveErr error
		if security.TLSConfig != nil {
			serveErr = srv.ServeTLS(ln, "", "")
		} else {
			serveErr = srv.Serve(ln)
		}
		if err := serveErr; err != nil && err != http.ErrServerClosed {
			logger.Error("main", "HTTP server stopped unexpectedly: %v", err)
			select {
			case quitCh <- syscall.SIGTERM:
			default:
			}
		}
	}()

	if !cfg.NoBrowser {
		go func() {
			time.Sleep(250 * time.Millisecond)
			openDefaultBrowser(url)
		}()
	}

	<-quitCh
	logger.Info("main", "Shutting down LingTopo server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var storageErr error
	drainErr := shutdownRuntime(ctx, srv, lifecycle, wsHub, func() {
		backupSvc.BackupAllOpenProjects("shutdown")
		storageErr = errors.Join(projMgr.CloseAll(), database.CheckpointDB(globalDB))
	})
	if err := errors.Join(drainErr, storageErr); err != nil {
		logger.Error("main", "LingTopo stopped with shutdown warnings: %v", err)
		return 1
	} else {
		logger.Info("main", "LingTopo requests drained and databases checkpointed; backup failures, if any, are logged separately.")
	}
	return 0
}

func openDefaultBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	cmd.Env = make([]string, 0)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(key, "LINGTOPO_AUTH_TOKEN") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	if err := cmd.Start(); err != nil {
		logger.Warn("main", "Auto-open default browser failed (%v), please visit %s manually", err, url)
		return
	}
	go func() { _ = cmd.Wait() }()
}
