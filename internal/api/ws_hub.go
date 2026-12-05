package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// WSEvent represents a server-to-client real-time state sync broadcast message.
type WSEvent struct {
	Type           string   `json:"type"`
	ProjectID      string   `json:"project_id"`
	Timestamp      string   `json:"timestamp"`
	SourceClientID string   `json:"source_client_id,omitempty"`
	Scope          []string `json:"scope"`
	Reason         string   `json:"reason"`
}

type wsClient struct {
	conn      *websocket.Conn
	projectID string
	clientID  string
	writeMu   sync.Mutex
	done      chan struct{}
	closeOnce sync.Once
	session   *authSession
}

func (cl *wsClient) close() {
	cl.closeOnce.Do(func() { close(cl.done); _ = cl.conn.Close() })
}

func (cl *wsClient) closeAuth() {
	_ = cl.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "登录会话已结束"), time.Now().Add(time.Second))
	cl.close()
}

// WSHub owns upgraded sockets and their goroutines, which http.Server.Shutdown
// deliberately does not close or wait for.
type WSHub struct {
	mu             sync.RWMutex
	clients        map[*wsClient]struct{}
	closing        bool
	workers        sync.WaitGroup
	closed         chan struct{}
	closeOnce      sync.Once
	projectExists  func(string) bool
	allowedOrigins []string
}

func NewWSHub() *WSHub {
	return &WSHub{clients: make(map[*wsClient]struct{}), closed: make(chan struct{})}
}

func (h *WSHub) configure(projectExists func(string) bool, origins []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.projectExists = projectExists
	h.allowedOrigins = append([]string(nil), origins...)
}

func (h *WSHub) validProject(id string) bool {
	if id == "" || strings.TrimSpace(id) != id {
		return false
	}
	h.mu.RLock()
	exists, closing := h.projectExists, h.closing
	h.mu.RUnlock()
	return !closing && exists != nil && exists(id)
}

func (h *WSHub) HandleWS(c *gin.Context) {
	projectID := c.Query("projectId")
	if !h.validProject(projectID) {
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"code": -1, "message": "订阅工程不存在"})
		return
	}
	h.mu.RLock()
	origins := append([]string(nil), h.allowedOrigins...)
	h.mu.RUnlock()
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool {
		// The router checks Host independently, before this exact-origin comparison.
		return validOrigin(r, &ServerDeps{AllowedOrigins: origins}, true)
	}}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	cl := &wsClient{conn: conn, projectID: projectID, clientID: c.Query("clientId"), done: make(chan struct{}), session: authSessionFromContext(c)}
	h.mu.Lock()
	if h.closing {
		h.mu.Unlock()
		cl.close()
		return
	}
	h.clients[cl] = struct{}{}
	h.workers.Add(2)
	h.mu.Unlock()
	go h.readLoop(cl)
	go h.pingLoop(cl)
}

func (h *WSHub) readLoop(cl *wsClient) {
	defer h.workers.Done()
	defer func() {
		cl.close()
		h.mu.Lock()
		delete(h.clients, cl)
		h.mu.Unlock()
	}()
	conn := cl.conn
	conn.SetReadLimit(4096)
	_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(90 * time.Second)) })
	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if cl.session != nil && !cl.session.active(time.Now()) {
			cl.close()
			return
		}
		var sub struct {
			Action    string `json:"action"`
			ProjectID string `json:"project_id"`
		}
		if json.Unmarshal(msg, &sub) != nil || sub.Action != "subscribe" {
			continue
		}
		if !h.validProject(sub.ProjectID) {
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "订阅工程不存在"), time.Now().Add(time.Second))
			return
		}
		h.mu.Lock()
		if h.closing {
			h.mu.Unlock()
			return
		}
		cl.projectID = sub.ProjectID
		h.mu.Unlock()
	}
}

func (h *WSHub) pingLoop(cl *wsClient) {
	defer h.workers.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	var expired <-chan time.Time
	var revoked <-chan struct{}
	if cl.session != nil {
		timer := time.NewTimer(time.Until(cl.session.expires))
		defer timer.Stop()
		expired, revoked = timer.C, cl.session.revoked
	}
	for {
		select {
		case <-cl.done:
			return
		case <-expired:
			cl.closeAuth()
			return
		case <-revoked:
			cl.closeAuth()
			return
		case <-ticker.C:
			if err := cl.conn.WriteControl(websocket.PingMessage, []byte("ping"), time.Now().Add(5*time.Second)); err != nil {
				cl.close()
				return
			}
		}
	}
}

// Close prevents further upgrades, closes every socket, and waits for readers
// (including subscription lookups) and ping goroutines to finish.
func (h *WSHub) Close(ctx context.Context) error {
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closing = true
		clients := make([]*wsClient, 0, len(h.clients))
		for cl := range h.clients {
			clients = append(clients, cl)
		}
		h.mu.Unlock()
		for _, cl := range clients {
			if ctx.Err() == nil {
				deadline := time.Now().Add(100 * time.Millisecond)
				if limit, ok := ctx.Deadline(); ok && limit.Before(deadline) {
					deadline = limit
				}
				_ = cl.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "server shutting down"), deadline)
			}
			cl.close()
		}
		go func() { h.workers.Wait(); close(h.closed) }()
	})
	select {
	case <-h.closed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// BroadcastProjectUpdate only sends to the exact, nonempty project. Global
// device-center notifications use the deliberately separate broadcast method.
func (h *WSHub) BroadcastProjectUpdate(projectID, sourceClientID, reason string, scope ...string) {
	if strings.TrimSpace(projectID) == "" {
		return
	}
	h.broadcast(projectID, sourceClientID, reason, false, scope...)
}

func (h *WSHub) BroadcastGlobalUpdate(sourceClientID, reason string, scope ...string) {
	h.broadcast("", sourceClientID, reason, true, scope...)
}

func (h *WSHub) broadcast(projectID, sourceClientID, reason string, global bool, scope ...string) {
	ev := WSEvent{Type: "EVENT_PROJECT_UPDATED", ProjectID: projectID, Timestamp: time.Now().Format(time.RFC3339Nano), SourceClientID: sourceClientID, Scope: scope, Reason: reason}
	payload, err := json.Marshal(ev)
	if err != nil {
		return
	}
	h.mu.RLock()
	targets := make([]*wsClient, 0, len(h.clients))
	if !h.closing {
		for cl := range h.clients {
			if cl.projectID != "" && (global || cl.projectID == projectID) {
				targets = append(targets, cl)
			}
		}
	}
	h.mu.RUnlock()
	for _, cl := range targets {
		if cl.session != nil && !cl.session.active(time.Now()) {
			cl.closeAuth()
			continue
		}
		cl.writeMu.Lock()
		_ = cl.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		err := cl.conn.WriteMessage(websocket.TextMessage, payload)
		cl.writeMu.Unlock()
		if err != nil {
			cl.close()
		}
	}
}
