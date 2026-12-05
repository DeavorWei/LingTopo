package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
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
	cfg, err := config.ParseFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "解析启动参数失败: %v\n", err)
		os.Exit(1)
	}

	rotLog, err := logger.InitGlobal(cfg.LogsDir, int64(cfg.LogMaxMB)*1024*1024, true)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化日志系统失败: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = rotLog.Close() }()

	logger.Info("main", "Starting LingTopo %s (OS=%s/%s DataRoot=%s)", config.AppVersion, runtime.GOOS, runtime.GOARCH, cfg.DataRoot)

	globalDB, err := database.OpenGlobalDB(cfg.GlobalDB)
	if err != nil {
		logger.Error("main", "Failed to initialize global.db: %v", err)
		os.Exit(1)
	}
	defer func() { _ = globalDB.Close() }()

	projMgr := database.NewProjectDBManager(globalDB, cfg.ProjectsDir)
	defer projMgr.CloseAll()

	devCenter := service.NewDeviceCenterService(globalDB)
	backupSvc := service.NewBackupService(globalDB, projMgr, cfg.BackupsDir)
	projSvc := service.NewProjectService(globalDB, projMgr, devCenter, cfg.ProjectsDir)
	projSvc.SetBackupService(backupSvc)
	projSvc.SetExportsDir(cfg.ExportsDir)
	devSvc := service.NewDeviceService(projMgr, devCenter)
	devSvc.SetBackupService(backupSvc)
	rackSvc := service.NewRackService(projMgr)
	linkSvc := service.NewLinkService(projMgr, devCenter)
	excelImpSvc := service.NewExcelImportService(projMgr, devCenter)
	topoPlanSvc := service.NewTopologyPlanService(projMgr, devCenter)
	topoPlanSvc.SetBackupService(backupSvc)
	healthSvc := service.NewHealthService(projMgr, devCenter, projSvc, devSvc, linkSvc, rackSvc)
	canvasSvc := service.NewCanvasService(projMgr)
	lldExpSvc := service.NewLLDExportService(projSvc, devSvc, linkSvc, rackSvc, devCenter)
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
		WSHub:           wsHub,
		WebDistFS:       webFS,
		ShutdownFn: func() {
			time.Sleep(150 * time.Millisecond)
			select {
			case quitCh <- syscall.SIGTERM:
			default:
			}
		},
	}

	router := api.NewRouter(deps)
	ln, err := listenWithPortFallback(cfg.Host, cfg.Port, net.Listen)
	if err != nil {
		logger.Error("main", "Failed to start HTTP server: %v", err)
		fmt.Fprintf(os.Stderr, "服务启动失败: %v\n", err)
		os.Exit(1)
	}

	actualAddr := ln.Addr().(*net.TCPAddr)
	url := fmt.Sprintf("http://%s:%d", cfg.Host, actualAddr.Port)
	logger.Info("main", "LingTopo Web Server listening on %s", url)

	isNonLoopback := !config.IsLoopbackHost(cfg.Host)
	if isNonLoopback {
		logger.Warn("security", "Server bound to non-loopback host %s without authentication — do not expose to untrusted networks", cfg.Host)
	}

	fmt.Println("======================================================================")
	fmt.Printf("  LingTopo 网络拓扑与 LLD 自动化设计系统 已启动!\n")
	fmt.Printf("  本地访问地址: %s\n", url)
	if isNonLoopback {
		fmt.Printf("  [安全警告] 当前监听在非回环地址 (%s) 且无内置鉴权，请勿直接暴露至公网或不可信局域网!\n", cfg.Host)
	}
	fmt.Printf("  运行数据目录: %s\n", cfg.DataRoot)
	fmt.Printf("  提示: 请保持本窗口运行，可在网页右上角点击 [安全退出] 关闭服务\n")
	fmt.Println("======================================================================")

	srv := &http.Server{
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			logger.Error("main", "HTTP server stopped unexpectedly: %v", err)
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
	_ = srv.Shutdown(ctx)
	backupSvc.BackupAllOpenProjects("shutdown")
	projMgr.CloseAll()
	logger.Info("main", "LingTopo exited cleanly.")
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
	if err := cmd.Start(); err != nil {
		logger.Warn("main", "Auto-open default browser failed (%v), please visit %s manually", err, url)
	}
}
