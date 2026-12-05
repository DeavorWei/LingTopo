package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"lingtopo/internal/config"
)

func wsTestServer(t *testing.T) (*WSHub, *httptest.Server) {
	t.Helper()
	h := NewWSHub()
	h.configure(func(id string) bool { return id == "p1" || id == "p2" }, nil)
	r := gin.New()
	r.Use(requestSecurity(&ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1"}}))
	r.GET("/ws", h.HandleWS)
	s := httptest.NewServer(r)
	t.Cleanup(func() { _ = h.Close(context.Background()); s.Close() })
	return h, s
}

func dialWS(t *testing.T, s *httptest.Server, project string) *websocket.Conn {
	t.Helper()
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.URL, "http")+"/ws?projectId="+project, http.Header{"Origin": {s.URL}})
	if err != nil {
		t.Fatalf("dial project=%s response=%v err=%v", project, resp, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestWSRejectsOriginHostAndInvalidInitialProjects(t *testing.T) {
	_, s := wsTestServer(t)
	for _, tt := range []struct {
		name, project, origin, host string
		emptyOrigin, duplicate      bool
		want                        int
	}{
		{name: "no origin", project: "p1", want: 403},
		{name: "empty origin", project: "p1", emptyOrigin: true, want: 403},
		{name: "opaque origin", project: "p1", origin: "null", want: 403},
		{name: "same-host rebinding", project: "p1", host: "attacker.test:18080", origin: "http://attacker.test:18080", want: 403},
		{name: "other loopback port", project: "p1", origin: "http://localhost:5173", want: 403},
		{name: "duplicate origin", project: "p1", origin: s.URL, duplicate: true, want: 403},
		{name: "empty project", origin: s.URL, want: 404},
		{name: "unknown project", project: "missing", origin: s.URL, want: 404},
	} {
		t.Run(tt.name, func(t *testing.T) {
			headers := http.Header{}
			if tt.origin != "" || tt.emptyOrigin {
				headers.Set("Origin", tt.origin)
			}
			if tt.duplicate {
				headers.Add("Origin", tt.origin)
			}
			if tt.host != "" {
				headers.Set("Host", tt.host)
			}
			conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.URL, "http")+"/ws?projectId="+tt.project, headers)
			if conn != nil {
				_ = conn.Close()
			}
			if resp != nil {
				defer resp.Body.Close()
			}
			if err == nil || resp == nil || resp.StatusCode != tt.want {
				t.Fatalf("accepted invalid WS or wrong status: resp=%v err=%v", resp, err)
			}
		})
	}
}

func TestWSProjectBroadcastIsolationAndExplicitGlobalEvents(t *testing.T) {
	h, s := wsTestServer(t)
	a, b := dialWS(t, s, "p1"), dialWS(t, s, "p2")
	h.BroadcastProjectUpdate("", "", "must-not-broadcast")
	h.BroadcastProjectUpdate("p1", "", "only-p1")
	h.BroadcastProjectUpdate("p2", "", "only-p2")
	for _, tt := range []struct {
		conn            *websocket.Conn
		project, reason string
	}{{a, "p1", "only-p1"}, {b, "p2", "only-p2"}} {
		_ = tt.conn.SetReadDeadline(time.Now().Add(time.Second))
		var event WSEvent
		if err := tt.conn.ReadJSON(&event); err != nil {
			t.Fatal(err)
		}
		if event.ProjectID != tt.project || event.Reason != tt.reason {
			t.Fatalf("cross-project or empty-project leak: %+v", event)
		}
	}
	h.BroadcastGlobalUpdate("", "device-center", "device_center")
	for _, conn := range []*websocket.Conn{a, b} {
		var event WSEvent
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatal(err)
		}
		if event.ProjectID != "" || event.Reason != "device-center" {
			t.Fatalf("unexpected global event: %+v", event)
		}
	}
}

func TestWSCloseWaitsForInFlightSubscriptionLookup(t *testing.T) {
	h, s := wsTestServer(t)
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	h.configure(func(id string) bool {
		if id == "blocked" {
			close(entered)
			<-release
			return false
		}
		return id == "p1"
	}, nil)
	conn := dialWS(t, s, "p1")
	if err := conn.WriteJSON(map[string]string{"action": "subscribe", "project_id": "blocked"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("subscription lookup did not start")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := h.Close(ctx); err != context.DeadlineExceeded {
		t.Fatalf("WS lookup was treated as finished: %v", err)
	}
	close(release)
	if err := h.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestWSRejectsInvalidSubscriptionAndDrainsAllWorkers(t *testing.T) {
	for _, project := range []string{"", "missing"} {
		t.Run("subscribe="+project, func(t *testing.T) {
			h, s := wsTestServer(t)
			conn := dialWS(t, s, "p1")
			if err := conn.WriteJSON(map[string]string{"action": "subscribe", "project_id": project}); err != nil {
				t.Fatal(err)
			}
			_ = conn.SetReadDeadline(time.Now().Add(time.Second))
			_, _, err := conn.ReadMessage()
			if !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
				t.Fatalf("invalid subscribe not rejected with policy error: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := h.Close(ctx); err != nil {
				t.Fatalf("worker drain failed: %v", err)
			}
			h.mu.RLock()
			count := len(h.clients)
			h.mu.RUnlock()
			if count != 0 {
				t.Fatalf("remaining clients=%d", count)
			}
		})
	}
	h, s := wsTestServer(t)
	conn := dialWS(t, s, "p1")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := h.Close(ctx); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseGoingAway) {
		t.Fatalf("WS did not receive graceful GoingAway close: %v", err)
	}
}
