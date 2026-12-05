package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"lingtopo/internal/api"
	"lingtopo/internal/config"
	"lingtopo/internal/logger"
)

// Runtime-only security flags are kept in cmd; configuration remains reusable
// by tests and non-server consumers. No stdin prompt can authorize remote bind.
type startupSecurity struct {
	AllowedOrigins []string
	Auth           *api.AuthManager
	TLSConfig      *tls.Config
}

func parseStartupFlags(args []string) (*config.AppConfig, *startupSecurity, error) {
	filtered := make([]string, 0, len(args))
	var origins []string
	allowRemote := false
	var certFile, keyFile string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if arg == "--" || !strings.HasPrefix(arg, "-") {
			filtered = append(filtered, args[i:]...)
			break
		}
		switch name {
		case "allow-remote":
			allowRemote = true
			if hasValue {
				var err error
				allowRemote, err = strconv.ParseBool(value)
				if err != nil {
					return nil, nil, fmt.Errorf("无效 --allow-remote: %w", err)
				}
			}
		case "tls-cert", "tls-key":
			if !hasValue {
				i++
				if i >= len(args) {
					return nil, nil, fmt.Errorf("--%s 需要文件路径", name)
				}
				value = args[i]
			}
			if value == "" {
				return nil, nil, fmt.Errorf("--%s 需要文件路径", name)
			}
			if name == "tls-cert" {
				certFile = value
			} else {
				keyFile = value
			}
		case "allow-origin":
			if !hasValue {
				i++
				if i >= len(args) {
					return nil, nil, fmt.Errorf("--allow-origin 需要 Origin 参数")
				}
				value = args[i]
			}
			if err := api.ValidateDevelopmentOrigin(value); err != nil {
				return nil, nil, err
			}
			origins = append(origins, value)
		default:
			filtered = append(filtered, arg)
			// Preserve string/integer values verbatim, even if they start with '-'.
			if !hasValue && (name == "host" || name == "port" || name == "data-dir" || name == "log-max-mb") && i+1 < len(args) {
				i++
				filtered = append(filtered, args[i])
			}
		}
	}
	cfg, err := config.ParseFlags(filtered)
	if err != nil {
		return nil, nil, err
	}
	if !config.IsLoopbackHost(cfg.Host) && !allowRemote {
		return nil, nil, fmt.Errorf("非回环监听 %q 需要显式 --allow-remote、LINGTOPO_AUTH_TOKEN 和 TLS", cfg.Host)
	}
	security := &startupSecurity{AllowedOrigins: origins}
	if (certFile == "") != (keyFile == "") {
		return nil, nil, fmt.Errorf("--tls-cert 与 --tls-key 必须同时提供")
	}
	if certFile != "" {
		certificate, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, nil, fmt.Errorf("TLS 证书或私钥不可用（请检查文件和证书配对）")
		}
		security.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}
	}
	token := os.Getenv("LINGTOPO_AUTH_TOKEN")
	if token != "" {
		security.Auth, err = api.NewAuthManager(token, security.TLSConfig != nil)
		if err != nil {
			return nil, nil, err
		}
	}
	if !config.IsLoopbackHost(cfg.Host) && (security.Auth == nil || security.TLSConfig == nil) {
		return nil, nil, fmt.Errorf("非回环监听需要 --allow-remote、LINGTOPO_AUTH_TOKEN（至少32字节随机秘密）、--tls-cert 和 --tls-key")
	}
	if security.Auth != nil && len(origins) > 0 {
		return nil, nil, fmt.Errorf("启用身份认证时禁止 --allow-origin，请使用同源页面")
	}
	cfg.Host = strings.Trim(cfg.Host, "[]")
	return cfg, security, nil
}

func newHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

// The deadline limits network draining, not the lifetime of a database writer.
// After forcing sockets closed we still wait for actual handlers and WS workers
// before any checkpoint/backup/DB close. Request cancellation is not completion.
func shutdownRuntime(ctx context.Context, srv *http.Server, lifecycle *api.RequestLifecycle, hub *api.WSHub, checkpoint func()) error {
	lifecycle.BeginShutdown()
	wsErr := hub.Close(ctx)
	httpErr := srv.Shutdown(ctx)
	if httpErr != nil {
		logger.Warn("main", "HTTP graceful deadline reached; closing sockets and waiting for active handlers: %v", httpErr)
		_ = srv.Close()
	}
	if wsErr != nil {
		logger.Warn("main", "Waiting for WebSocket subscription work after shutdown deadline: %v", wsErr)
	}
	_ = lifecycle.Wait(context.Background())
	_ = hub.Close(context.Background())
	checkpoint()
	return errors.Join(wsErr, httpErr)
}
