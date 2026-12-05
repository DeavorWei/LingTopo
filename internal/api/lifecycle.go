package api

import (
	"context"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"
)

// RequestLifecycle blocks new handlers at shutdown and observes actual handler
// completion. Closing an HTTP socket alone does not stop a database writer.
type RequestLifecycle struct {
	mu      sync.Mutex
	closing bool
	active  int
	drained chan struct{}
}

func NewRequestLifecycle() *RequestLifecycle {
	return &RequestLifecycle{drained: make(chan struct{})}
}

func (l *RequestLifecycle) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		l.mu.Lock()
		if l.closing {
			l.mu.Unlock()
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"code": -1, "message": "服务正在关闭"})
			return
		}
		l.active++
		l.mu.Unlock()
		defer func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.active--
			if l.closing && l.active == 0 {
				close(l.drained)
			}
		}()
		c.Next()
	}
}

func (l *RequestLifecycle) BeginShutdown() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closing {
		return
	}
	l.closing = true
	if l.active == 0 {
		close(l.drained)
	}
}

func (l *RequestLifecycle) Wait(ctx context.Context) error {
	select {
	case <-l.drained:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
