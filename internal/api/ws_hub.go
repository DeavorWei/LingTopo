package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const (
	wsSendBuffer          = 64
	maxWSClients          = 256
	maxWSClientsPerSource = 32
	wsCloseGrace          = 100 * time.Millisecond
)

type wsCloseRequest struct {
	code   int
	reason string
}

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
	conn        *websocket.Conn
	projectID   string
	clientID    string
	source      string
	send        chan []byte
	closeReq    chan wsCloseRequest
	requestOnce sync.Once
	done        chan struct{}
	closeOnce   sync.Once
	session     *authSession
}

func (cl *wsClient) close() {
	cl.closeOnce.Do(func() { close(cl.done); _ = cl.conn.Close() })
}

func (cl *wsClient) closeAuth() {
	cl.requestClose(websocket.ClosePolicyViolation, "登录会话已结束")
}

// Only writeLoop explicitly writes frames (Gorilla serializes automatic replies).
// Force-close also interrupts a blocked data write.
// send is never closed, so concurrent broadcasts cannot panic during removal.
func (cl *wsClient) requestClose(code int, reason string) {
	cl.requestOnce.Do(func() {
		cl.closeReq <- wsCloseRequest{code, reason}
		time.AfterFunc(wsCloseGrace, cl.close)
	})
}

// WSHub owns upgraded sockets and their goroutines, which http.Server.Shutdown
// deliberately does not close or wait for.
type WSHub struct {
	mu      sync.RWMutex
	clients map[*wsClient]struct{}
	// slots includes in-flight upgrades, preventing concurrent quota bypasses.
	slots           map[*wsClient]struct{}
	closing         bool
	workers         sync.WaitGroup
	closed          chan struct{}
	closeOnce       sync.Once
	projectExists   func(string) bool
	allowedOrigins  []string
	deletedProjects map[string]time.Time
}

func NewWSHub() *WSHub {
	return &WSHub{clients: make(map[*wsClient]struct{}), slots: make(map[*wsClient]struct{}), closed: make(chan struct{}), deletedProjects: make(map[string]time.Time)}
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
	// The callback may perform I/O; never invoke it while holding h.mu.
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
	source, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		source = c.Request.RemoteAddr
	}
	cl := &wsClient{clientID: c.Query("clientId"), source: source,
		done: make(chan struct{}), send: make(chan []byte, wsSendBuffer), closeReq: make(chan wsCloseRequest, 1), session: authSessionFromContext(c)}
	h.mu.Lock()
	sourceCount, sessionCount := 0, 0
	for existing := range h.slots {
		if existing.source == source {
			sourceCount++
		}
		if cl.session != nil && existing.session == cl.session {
			sessionCount++
		}
	}
	if h.closing || len(h.slots) >= maxWSClients || sourceCount >= maxWSClientsPerSource || sessionCount >= maxWSClientsPerSource {
		h.mu.Unlock()
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"code": -1, "message": "WebSocket 连接数已达上限"})
		return
	}
	h.slots[cl] = struct{}{}
	h.workers.Add(1)
	h.mu.Unlock()
	defer h.workers.Done()
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		h.mu.Lock()
		delete(h.slots, cl)
		h.mu.Unlock()
		return
	}
	cl.conn = conn
	h.mu.Lock()
	// Recheck deletion atomically with registration after the unlocked lookup.
	_, deleted := h.deletedProjects[projectID]
	if h.closing || deleted {
		delete(h.slots, cl)
		h.mu.Unlock()
		cl.close()
		return
	}
	cl.projectID = projectID
	h.clients[cl] = struct{}{}
	h.workers.Add(3)
	h.mu.Unlock()
	go h.readLoop(cl)
	go h.writeLoop(cl)
	go h.authLoop(cl)
}

func (h *WSHub) readLoop(cl *wsClient) {
	defer h.workers.Done()
	defer func() {
		cl.close()
		h.mu.Lock()
		delete(h.clients, cl)
		delete(h.slots, cl)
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
			cl.closeAuth()
			<-cl.done
			return
		}
		var sub struct {
			Action    string `json:"action"`
			ProjectID string `json:"project_id"`
		}
		if json.Unmarshal(msg, &sub) != nil || sub.Action != "subscribe" {
			continue
		}
		valid := h.validProject(sub.ProjectID)
		h.mu.Lock()
		_, deleted := h.deletedProjects[sub.ProjectID]
		if !valid || h.closing || deleted {
			h.mu.Unlock()
			cl.requestClose(websocket.ClosePolicyViolation, "订阅工程不存在")
			<-cl.done
			return
		}
		cl.projectID = sub.ProjectID
		h.mu.Unlock()
	}
}

// Keep authentication revocation responsive even while writeLoop is in socket I/O.
func (h *WSHub) authLoop(cl *wsClient) {
	defer h.workers.Done()
	if cl.session == nil {
		return
	}
	timer := time.NewTimer(time.Until(cl.session.expires))
	defer timer.Stop()
	select {
	case <-cl.done:
		return
	case <-timer.C:
	case <-cl.session.revoked:
	}
	cl.closeAuth()
}

func (h *WSHub) writeLoop(cl *wsClient) {
	defer h.workers.Done()
	defer cl.close()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		// Prioritize shutdown over queued application events.
		select {
		case req := <-cl.closeReq:
			_ = cl.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(req.code, req.reason), time.Now().Add(wsCloseGrace))
			return
		default:
		}
		select {
		case <-cl.done:
			return
		case req := <-cl.closeReq:
			_ = cl.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(req.code, req.reason), time.Now().Add(wsCloseGrace))
			return
		case payload := <-cl.send:
			_ = cl.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := cl.conn.WriteMessage(websocket.TextMessage, payload); err != nil {
				return
			}
		case <-ticker.C:
			if err := cl.conn.WriteControl(websocket.PingMessage, []byte("ping"), time.Now().Add(5*time.Second)); err != nil {
				cl.close()
				return
			}
		}
	}
}

// Close prevents further upgrades, closes every socket, and waits for readers
// (including subscription lookups) and writers to finish, within 500ms.
func (h *WSHub) Close(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closing = true
		clients := make([]*wsClient, 0, len(h.clients))
		for cl := range h.clients {
			clients = append(clients, cl)
		}
		h.mu.Unlock()
		for _, cl := range clients {
			cl.requestClose(websocket.CloseGoingAway, "server shutting down")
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

// DisconnectProject revokes current subscriptions without blocking the caller.
func (h *WSHub) DisconnectProject(projectID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	for id, deletedAt := range h.deletedProjects {
		if now.Sub(deletedAt) > 10*time.Minute {
			delete(h.deletedProjects, id)
		}
	}
	// Project UUIDs are never reused. Reject registrations whose unlocked
	// existence lookup raced with this deletion.
	h.deletedProjects[projectID] = now
	for cl := range h.clients {
		if cl.projectID == projectID {
			delete(h.clients, cl)
			cl.requestClose(websocket.ClosePolicyViolation, "订阅工程已移除")
		}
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
			h.removeClient(cl)
			continue
		}
		select {
		case <-cl.done:
		case cl.send <- payload:
		default:
			cl.requestClose(websocket.ClosePolicyViolation, "客户端接收过慢")
			h.removeClient(cl)
		}
	}
}

func (h *WSHub) removeClient(cl *wsClient) {
	h.mu.Lock()
	delete(h.clients, cl)
	h.mu.Unlock()
}
