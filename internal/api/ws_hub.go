package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"lingtopo/internal/logger"
)

func isLoopbackHostname(h string) bool {
	clean := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(h), "]"), "[")
	if strings.EqualFold(clean, "localhost") {
		return true
	}
	if ip := net.ParseIP(clean); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		if strings.EqualFold(u.Host, r.Host) {
			return true
		}
		reqHost := r.Host
		if hostOnly, _, err := net.SplitHostPort(r.Host); err == nil {
			reqHost = hostOnly
		}
		if isLoopbackHostname(u.Hostname()) && isLoopbackHostname(reqHost) {
			return true
		}
		logger.Warn("security", "Rejected cross-origin WebSocket connection from origin=%s host=%s", origin, r.Host)
		return false
	},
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
	conn      *websocket.Conn
	projectID string
	clientID  string
	writeMu   sync.Mutex
}

// WSHub manages WebSocket clients strictly for server-to-frontend real-time state synchronization.
// (Frontend logs never use WebSocket; they exclusively call POST /api/v1/logs).
type WSHub struct {
	mu      sync.RWMutex
	clients map[*wsClient]struct{}
}

func NewWSHub() *WSHub {
	return &WSHub{
		clients: make(map[*wsClient]struct{}),
	}
}

func (h *WSHub) HandleWS(c *gin.Context) {
	projectID := c.Query("projectId")
	clientID := c.Query("clientId")

	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}

	cl := &wsClient{
		conn:      conn,
		projectID: projectID,
		clientID:  clientID,
	}

	h.mu.Lock()
	h.clients[cl] = struct{}{}
	h.mu.Unlock()

	go func() {
		defer func() {
			h.mu.Lock()
			delete(h.clients, cl)
			h.mu.Unlock()
			_ = conn.Close()
		}()
		conn.SetReadLimit(4096)
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		conn.SetPongHandler(func(string) error {
			_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
			return nil
		})
		for {
			// Drain keepalive / project switch messages if any
			_, msg, err := conn.ReadMessage()
			if err != nil {
				break
			}
			var sub struct {
				Action    string `json:"action"`
				ProjectID string `json:"project_id"`
			}
			if json.Unmarshal(msg, &sub) == nil && sub.Action == "subscribe" {
				h.mu.Lock()
				cl.projectID = sub.ProjectID
				h.mu.Unlock()
			}
		}
	}()

	// Periodic ping loop
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			h.mu.RLock()
			_, alive := h.clients[cl]
			h.mu.RUnlock()
			if !alive {
				return
			}
			cl.writeMu.Lock()
			err := cl.conn.WriteControl(websocket.PingMessage, []byte("ping"), time.Now().Add(5*time.Second))
			cl.writeMu.Unlock()
			if err != nil {
				_ = cl.conn.Close()
				return
			}
		}
	}()
}

// BroadcastProjectUpdate pushes an update notification to all clients viewing projectID (or global if projectID == "").
func (h *WSHub) BroadcastProjectUpdate(projectID, sourceClientID, reason string, scope ...string) {
	ev := WSEvent{
		Type:           "EVENT_PROJECT_UPDATED",
		ProjectID:      projectID,
		Timestamp:      time.Now().Format(time.RFC3339Nano),
		SourceClientID: sourceClientID,
		Scope:          scope,
		Reason:         reason,
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return
	}

	h.mu.RLock()
	targets := make([]*wsClient, 0, len(h.clients))
	for cl := range h.clients {
		if projectID == "" || cl.projectID == "" || cl.projectID == projectID {
			targets = append(targets, cl)
		}
	}
	h.mu.RUnlock()

	for _, cl := range targets {
		cl.writeMu.Lock()
		_ = cl.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		err := cl.conn.WriteMessage(websocket.TextMessage, payload)
		cl.writeMu.Unlock()
		if err != nil {
			_ = cl.conn.Close()
		}
	}
}
