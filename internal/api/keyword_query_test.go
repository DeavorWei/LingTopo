package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"lingtopo/internal/filter"
)

func TestKeywordQueryBudgets(t *testing.T) {
	for _, tc := range []struct {
		mode   string
		budget time.Duration
		want   time.Duration
	}{
		{"text", time.Millisecond, 0}, {"", 0, 0},
		{"regex", 0, 5 * time.Second}, {"regex", time.Second, time.Second},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/?keyword_mode="+tc.mode, nil)
		start := time.Now()
		queryCtx, cancel := keywordQueryContext(c, &ServerDeps{KeywordQueryTimeout: tc.budget})
		deadline, exists := queryCtx.Deadline()
		if exists != (tc.want > 0) {
			t.Fatalf("mode=%s deadline=%v", tc.mode, exists)
		}
		if exists && (deadline.Before(start.Add(tc.want)) || deadline.After(time.Now().Add(tc.want))) {
			t.Fatalf("unexpected budget %s", deadline.Sub(start))
		}
		cancel()
		if exists && queryCtx.Err() != context.Canceled {
			t.Fatal("cancel did not propagate")
		}
	}
	parent, cancel := context.WithCancel(context.Background())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/?keyword_mode=regex", nil).WithContext(parent)
	child, cleanup := keywordQueryContext(c, &ServerDeps{})
	defer cleanup()
	cancel()
	if child.Err() != context.Canceled {
		t.Fatal("client cancellation not inherited")
	}
}

func TestKeywordTypedErrors(t *testing.T) {
	_, invalid := filter.CompileKeyword(filter.KeywordModeRegex, "(")
	for _, tc := range []struct {
		err    error
		status int
		kind   string
	}{
		{invalid, http.StatusBadRequest, "invalid_regex"},
		{fmt.Errorf("wrapped: %w", context.DeadlineExceeded), http.StatusGatewayTimeout, "keyword_query_timeout"},
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		keywordQueryError(c, tc.err)
		var result struct {
			Code int
			Data struct{ Kind, Field string }
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != tc.status || result.Code == 0 || result.Data.Kind != tc.kind || result.Data.Field != "keyword" {
			t.Fatalf("unexpected error: %d %s", recorder.Code, recorder.Body.String())
		}
	}
}
