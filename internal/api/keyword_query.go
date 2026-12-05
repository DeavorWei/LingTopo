package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"lingtopo/internal/filter"
)

// keywordQueryContext leaves ordinary queries on the request context. Exports do
// not call this helper and retain their existing, longer request lifetime.
func keywordQueryContext(c *gin.Context, deps *ServerDeps) (context.Context, context.CancelFunc) {
	if c.Query("keyword_mode") != string(filter.KeywordModeRegex) {
		return c.Request.Context(), func() {}
	}
	budget := deps.KeywordQueryTimeout
	if budget <= 0 {
		budget = 5 * time.Second
	}
	return context.WithTimeout(c.Request.Context(), budget)
}

func keywordQueryError(c *gin.Context, err error) {
	if kind, field, ok := filter.ValidationKind(err); ok {
		c.JSON(http.StatusBadRequest, gin.H{"code": -1, "message": err.Error(), "data": gin.H{"kind": kind, "field": field}})
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		c.JSON(http.StatusGatewayTimeout, gin.H{"code": -1, "message": "筛选超时，请缩小筛选范围后重试", "data": gin.H{"kind": "keyword_query_timeout", "field": "keyword"}})
		return
	}
	errResp(c, http.StatusBadRequest, err)
}
