package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"lingtopo/internal/api"
)

func TestStartupRequiresExplicitRemoteAuthorization(t *testing.T) {
	t.Setenv("LINGTOPO_AUTH_TOKEN", "")
	for _, tt := range []struct {
		name, host string
		flags      []string
		wantErr    bool
	}{
		{name: "loopback", host: "127.0.0.1"},
		{name: "IPv6 loopback", host: "::1"},
		{name: "wildcard empty", host: "", wantErr: true},
		{name: "wildcard IPv4", host: "0.0.0.0", wantErr: true},
		{name: "wildcard IPv6", host: "::", wantErr: true},
		{name: "remote IP", host: "192.0.2.1", wantErr: true},
		{name: "remote name", host: "server.test", wantErr: true},
		{name: "opt in without credentials rejected", host: "0.0.0.0", flags: []string{"--allow-remote"}, wantErr: true},
		{name: "false not authorization", host: "0.0.0.0", flags: []string{"--allow-remote=false"}, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"--data-dir", t.TempDir(), "--host=" + tt.host}, tt.flags...)
			_, _, err := parseStartupFlags(args)
			if (err != nil) != tt.wantErr {
				t.Fatalf("host=%q err=%v wantErr=%v", tt.host, err, tt.wantErr)
			}
			if tt.wantErr && !strings.Contains(err.Error(), "--allow-remote") {
				t.Fatalf("missing actionable security error: %v", err)
			}
		})
	}
}

func TestStartupExplicitDevelopmentOrigins(t *testing.T) {
	t.Setenv("LINGTOPO_AUTH_TOKEN", "")
	_, security, err := parseStartupFlags([]string{"--data-dir", t.TempDir(), "--allow-origin=http://localhost:5173", "--allow-origin", "http://127.0.0.1:5173"})
	if err != nil || len(security.AllowedOrigins) != 2 {
		t.Fatalf("security=%v err=%v", security, err)
	}
	for _, args := range [][]string{{"--allow-origin"}, {"--allow-origin=http://attacker.test"}, {"--allow-remote=garbage"}} {
		if _, _, err := parseStartupFlags(args); err == nil {
			t.Fatalf("accepted invalid startup flags %v", args)
		}
	}
}

func TestHTTPServerHasRequestAndIdleBounds(t *testing.T) {
	srv := newHTTPServer(http.NotFoundHandler())
	if srv.ReadTimeout <= 0 || srv.ReadHeaderTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 || srv.MaxHeaderBytes <= 0 {
		t.Fatalf("missing HTTP bounds: %+v", srv)
	}
}

func TestShutdownTimeoutWaitsForWriterBeforeCheckpoint(t *testing.T) {
	lifecycle := api.NewRequestLifecycle()
	hub := api.NewWSHub()
	entered, release := make(chan struct{}), make(chan struct{})
	r := gin.New()
	r.Use(lifecycle.Middleware())
	r.GET("/writer", func(c *gin.Context) { close(entered); <-release; c.Status(200) })
	s := httptest.NewUnstartedServer(r)
	s.Config = newHTTPServer(r)
	s.Start()
	defer s.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	requestDone := make(chan struct{})
	go func() {
		defer close(requestDone)
		resp, err := http.Get(s.URL + "/writer")
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("writer did not start")
	}
	checkpoint := make(chan struct{})
	shutdownDone := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	go func() { shutdownDone <- shutdownRuntime(ctx, s.Config, lifecycle, hub, func() { close(checkpoint) }) }()
	// Closing the network socket unblocks the client even though the handler is
	// intentionally still writing. This is the old checkpoint race trigger.
	select {
	case <-requestDone:
	case <-time.After(time.Second):
		t.Fatal("network connection did not close")
	}
	select {
	case <-checkpoint:
		t.Fatal("checkpoint raced a still-active writer")
	default:
	}
	close(release)
	select {
	case err := <-shutdownDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("shutdown deadline error lost: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown did not finish after writer completed")
	}
	select {
	case <-checkpoint:
	default:
		t.Fatal("checkpoint was not performed after draining")
	}
}

func TestListenWithPortFallbackSupportsIPv6(t *testing.T) {
	var address string
	ln, err := listenWithPortFallback("::1", 0, func(network, addr string) (net.Listener, error) { address = addr; return nil, errors.New("test bind") })
	if ln != nil || err == nil || address != "[::1]:0" {
		t.Fatalf("IPv6 bind address=%q err=%v", address, err)
	}
}
