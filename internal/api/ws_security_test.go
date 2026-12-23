package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"lingtopo/internal/config"
)

func wsTestServer(t *testing.T) (*WSHub, *httptest.Server) {
	t.Helper()
	return wsTestServerWithSession(t, nil)
}

func wsTestServerWithSession(t *testing.T, session *authSession) (*WSHub, *httptest.Server) {
	t.Helper()
	h := NewWSHub()
	h.configure(func(id string) bool { return id == "p1" || id == "p2" }, nil)
	r := gin.New()
	r.Use(requestSecurity(&ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1"}}))
	if session != nil {
		r.Use(func(c *gin.Context) { c.Set(authSessionContextKey, session); c.Next() })
	}
	r.GET("/ws", h.HandleWS)
	s := httptest.NewServer(r)
	t.Cleanup(func() { _ = h.Close(context.Background()); s.Close() })
	return h, s
}

// Block server writes after the handshake, without relying on OS socket buffers.
type wsBlockedConn struct {
	net.Conn
	blocked atomic.Bool
	entered chan struct{}
	closed  chan struct{}
	once    sync.Once
}

func (c *wsBlockedConn) Write(p []byte) (int, error) {
	if c.blocked.Load() {
		select {
		case c.entered <- struct{}{}:
		default:
		}
		<-c.closed
		return 0, net.ErrClosed
	}
	return c.Conn.Write(p)
}

func (c *wsBlockedConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

type wsBlockedListener struct {
	net.Listener
	accepted chan *wsBlockedConn
}

func (l *wsBlockedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	conn := &wsBlockedConn{Conn: c, entered: make(chan struct{}, 1), closed: make(chan struct{})}
	l.accepted <- conn
	return conn, nil
}

func wsBlockedTestServer(t *testing.T, session *authSession) (*WSHub, *httptest.Server, <-chan *wsBlockedConn) {
	t.Helper()
	h := NewWSHub()
	h.configure(func(id string) bool { return id == "p1" || id == "p2" }, nil)
	r := gin.New()
	if session != nil {
		r.Use(func(c *gin.Context) { c.Set(authSessionContextKey, session); c.Next() })
	}
	r.GET("/ws", h.HandleWS)
	s := httptest.NewUnstartedServer(r)
	l := &wsBlockedListener{Listener: s.Listener, accepted: make(chan *wsBlockedConn, maxWSClients)}
	s.Listener = l
	s.Start()
	t.Cleanup(func() { _ = h.Close(context.Background()); s.Close() })
	return h, s, l.accepted
}

func TestWSSlowClientDoesNotBlockBroadcast(t *testing.T) {
	h, s, accepted := wsBlockedTestServer(t, nil)
	_ = dialWS(t, s, "p1")
	slow := <-accepted
	healthy := dialWS(t, s, "p2")
	<-accepted
	slow.blocked.Store(true)
	h.BroadcastProjectUpdate("p1", "", "block-writer")
	select {
	case <-slow.entered:
	case <-time.After(time.Second):
		t.Fatal("writer did not start")
	}
	for i := 0; i < wsSendBuffer; i++ {
		h.BroadcastProjectUpdate("p1", "", "fill-queue")
	}
	start := time.Now()
	h.BroadcastGlobalUpdate("", "still-responsive")
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("broadcast blocked for %s", elapsed)
	}
	h.mu.RLock()
	remaining := len(h.clients)
	h.mu.RUnlock()
	if remaining != 1 {
		t.Fatalf("slow client not removed: %d clients", remaining)
	}
	_ = healthy.SetReadDeadline(time.Now().Add(time.Second))
	var event WSEvent
	if err := healthy.ReadJSON(&event); err != nil || event.Reason != "still-responsive" {
		t.Fatalf("healthy client starved: event=%+v err=%v", event, err)
	}
	select {
	case <-slow.closed:
	case <-time.After(time.Second):
		t.Fatal("slow writer not interrupted")
	}
}

func TestWSRevokedSessionDoesNotBlockBroadcast(t *testing.T) {
	session := &authSession{expires: time.Now().Add(time.Hour), revoked: make(chan struct{})}
	h, s, accepted := wsBlockedTestServer(t, session)
	dialWS(t, s, "p1")
	slow := <-accepted
	slow.blocked.Store(true)
	h.BroadcastProjectUpdate("p1", "", "block-writer")
	select {
	case <-slow.entered:
	case <-time.After(time.Second):
		t.Fatal("writer did not start")
	}
	close(session.revoked)
	start := time.Now()
	h.BroadcastProjectUpdate("p1", "", "revoked")
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("revoked session blocked broadcast for %s", elapsed)
	}
	h.mu.RLock()
	remaining := len(h.clients)
	h.mu.RUnlock()
	if remaining != 0 {
		t.Fatalf("revoked session not removed: %d", remaining)
	}
	select {
	case <-slow.closed:
	case <-time.After(time.Second):
		t.Fatal("revoked connection not closed")
	}
}

func TestWSConnectionLimits(t *testing.T) {
	for _, kind := range []string{"source", "session", "global"} {
		t.Run(kind, func(t *testing.T) {
			var session *authSession
			if kind == "session" {
				session = &authSession{expires: time.Now().Add(time.Hour), revoked: make(chan struct{})}
			}
			h, s := wsTestServerWithSession(t, session)
			if kind == "source" {
				for i := 0; i < maxWSClientsPerSource; i++ {
					dialWS(t, s, "p1")
				}
			} else {
				// Reserved upgrades must count too, before becoming active clients.
				count := maxWSClients
				if kind == "session" {
					count = maxWSClientsPerSource
				}
				h.mu.Lock()
				for i := 0; i < count; i++ {
					h.slots[&wsClient{source: fmt.Sprintf("source-%d", i), session: session}] = struct{}{}
				}
				h.mu.Unlock()
			}
			conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.URL, "http")+"/ws?projectId=p1", http.Header{"Origin": {s.URL}})
			if conn != nil {
				_ = conn.Close()
			}
			if resp != nil {
				defer resp.Body.Close()
			}
			if err == nil || resp == nil || resp.StatusCode != http.StatusTooManyRequests {
				t.Fatalf("limit bypassed: resp=%v err=%v", resp, err)
			}
			var body map[string]interface{}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body["message"] == nil {
				t.Fatalf("expected JSON error: body=%v err=%v", body, err)
			}
		})
	}
}

func TestWSCloseConcurrentBlockedWritersReturnsQuickly(t *testing.T) {
	h, s, accepted := wsBlockedTestServer(t, nil)
	const count = 16
	blocked := make([]*wsBlockedConn, 0, count)
	for i := 0; i < count; i++ {
		dialWS(t, s, "p1")
		conn := <-accepted
		conn.blocked.Store(true)
		blocked = append(blocked, conn)
	}
	h.BroadcastProjectUpdate("p1", "", "block-writers")
	for _, conn := range blocked {
		select {
		case <-conn.entered:
		case <-time.After(time.Second):
			t.Fatal("writer did not start")
		}
	}
	start := time.Now()
	results := make(chan error, 4)
	for i := 0; i < cap(results); i++ {
		go func() { results <- h.Close(context.Background()) }()
	}
	for i := 0; i < cap(results); i++ {
		if err := <-results; err != nil {
			t.Fatalf("close did not drain workers: %v", err)
		}
	}
	if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
		t.Fatalf("serial shutdown took %s", elapsed)
	}
	h.mu.RLock()
	remaining, slots := len(h.clients), len(h.slots)
	h.mu.RUnlock()
	if remaining != 0 || slots != 0 {
		t.Fatalf("shutdown leaked clients=%d slots=%d", remaining, slots)
	}
}

func TestWSDisconnectProject(t *testing.T) {
	h, s := wsTestServer(t)
	a, b := dialWS(t, s, "p1"), dialWS(t, s, "p2")
	h.DisconnectProject("p1")
	_ = a.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := a.ReadMessage(); !websocket.IsCloseError(err, websocket.ClosePolicyViolation, websocket.CloseGoingAway) {
		t.Fatalf("target subscription not disconnected: %v", err)
	}
	h.BroadcastProjectUpdate("p2", "", "unaffected")
	_ = b.SetReadDeadline(time.Now().Add(time.Second))
	var event WSEvent
	if err := b.ReadJSON(&event); err != nil || event.Reason != "unaffected" {
		t.Fatalf("unrelated subscription affected: event=%+v err=%v", event, err)
	}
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
