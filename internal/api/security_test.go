package api

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"lingtopo/internal/config"
)

func TestRequestSecurityRejectsBrowserAttacks(t *testing.T) {
	deps := &ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1", Port: 18080}}
	tests := []struct {
		name, host, origin, contentType, fetchSite, referer, nativeHeader string
		emptyOrigin                                                       bool
		want                                                              int
	}{
		{name: "same origin", origin: "http://127.0.0.1:18080", want: 200},
		{name: "native JSON", contentType: "application/json", want: 200},
		{name: "native explicit header", nativeHeader: "1", want: 200},
		{name: "no origin shutdown", want: 403},
		{name: "simple form", contentType: "application/x-www-form-urlencoded", want: 403},
		{name: "no-cors text", contentType: "text/plain", want: 403},
		{name: "no-cors multipart", contentType: "multipart/form-data; boundary=x", want: 403},
		{name: "empty origin", emptyOrigin: true, contentType: "application/json", want: 403},
		{name: "opaque origin", origin: "null", want: 403},
		{name: "host rebinding same origin", host: "attacker.test:18080", origin: "http://attacker.test:18080", want: 403},
		{name: "rebinding absent origin", host: "attacker.test:18080", nativeHeader: "1", want: 403},
		{name: "wrong listen port", host: "127.0.0.1:18081", origin: "http://127.0.0.1:18081", want: 403},
		{name: "other local port", origin: "http://127.0.0.1:5173", want: 403},
		{name: "other local name", origin: "http://localhost:18080", want: 403},
		{name: "scheme mismatch", origin: "https://127.0.0.1:18080", want: 403},
		{name: "origin URL path", origin: "http://127.0.0.1:18080/path", want: 403},
		{name: "origin userinfo", origin: "http://attacker@127.0.0.1:18080", want: 403},
		{name: "origin multiple", origin: "http://127.0.0.1:18080, http://attacker.test", want: 403},
		{name: "cross-site without origin", contentType: "application/json", fetchSite: "cross-site", want: 403},
		{name: "same-site port attack", contentType: "application/json", fetchSite: "same-site", want: 403},
		{name: "cross-site referer", contentType: "application/json", referer: "http://attacker.test/form", want: 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := gin.New()
			called := false
			r.Use(requestSecurity(deps))
			r.POST("/api/v1/system/shutdown", func(c *gin.Context) { called = true; c.Status(200) })
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18080/api/v1/system/shutdown", strings.NewReader("{}"))
			req.RemoteAddr = "127.0.0.1:54321"
			if tt.host != "" {
				req.Host = tt.host
			}
			if tt.origin != "" || tt.emptyOrigin {
				req.Header.Set("Origin", tt.origin)
			}
			req.Header.Set("Content-Type", tt.contentType)
			req.Header.Set("Sec-Fetch-Site", tt.fetchSite)
			req.Header.Set("Referer", tt.referer)
			req.Header.Set("X-LingTopo-Client", tt.nativeHeader)
			req.Header.Set("X-Forwarded-Host", "127.0.0.1:18080")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tt.want || called != (tt.want == 200) {
				t.Fatalf("status=%d called=%v body=%s", w.Code, called, w.Body.String())
			}
		})
	}
}

func TestRouterShutdownRequiresTrustedSource(t *testing.T) {
	called := make(chan struct{}, 1)
	r := NewRouter(&ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1", Port: 18080}, ShutdownFn: func() { called <- struct{}{} }})
	for _, headers := range []map[string]string{
		{},
		{"Origin": "http://attacker.test"},
		{"Origin": "null"},
		{"Content-Type": "text/plain"},
		{"X-LingTopo-Client": "1", "Sec-Fetch-Site": "cross-site"},
	} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:18080/api/v1/system/shutdown", nil)
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatalf("untrusted shutdown status=%d body=%s", w.Code, w.Body.String())
		}
	}
	select {
	case <-called:
		t.Fatal("untrusted shutdown callback executed")
	default:
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1:18080/api/v1/system/shutdown", nil)
	req.Header.Set("X-LingTopo-Client", "1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("trusted shutdown did not execute")
	}
}

func TestDevelopmentOriginRequiresExplicitLoopbackOptIn(t *testing.T) {
	deps := &ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1", Port: 18080}, AllowedOrigins: []string{"http://localhost:5173"}}
	for _, tt := range []struct {
		origin, remote string
		want           bool
	}{
		{"http://localhost:5173", "127.0.0.1:54321", true},
		{"http://localhost:5174", "127.0.0.1:54321", false},
		{"http://localhost:5173", "192.0.2.1:54321", false},
	} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:18080/", nil)
		req.RemoteAddr = tt.remote
		req.Header.Set("Origin", tt.origin)
		if got := validOrigin(req, deps, true); got != tt.want {
			t.Fatalf("%s from %s valid=%v want=%v", tt.origin, tt.remote, got, tt.want)
		}
	}
	for _, origin := range []string{"http://attacker.test:5173", "null", "http://localhost:5173/path", "http://localhost:5173/", "http://localhost:0", "http://user@localhost:5173"} {
		if ValidateDevelopmentOrigin(origin) == nil {
			t.Fatalf("accepted development origin %q", origin)
		}
	}
}

func TestDevelopmentCORSAllowsOnlyExplicitLocalClient(t *testing.T) {
	deps := &ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1", Port: 18080}, AllowedOrigins: []string{"http://localhost:5173"}}
	for _, tt := range []struct {
		name, origin, remote, method, requestedMethod, requestedHeaders string
		status                                                          int
	}{
		{"allowed preflight", "http://localhost:5173", "127.0.0.1:54321", "OPTIONS", "PATCH", "content-type, x-client-id, x-lingtopo-client", 204},
		{"allowed write", "http://localhost:5173", "127.0.0.1:54321", "PATCH", "", "", 200},
		{"other origin", "http://localhost:5174", "127.0.0.1:54321", "OPTIONS", "PATCH", "content-type", 403},
		{"remote client", "http://localhost:5173", "192.0.2.1:54321", "OPTIONS", "PATCH", "content-type", 403},
		{"arbitrary method", "http://localhost:5173", "127.0.0.1:54321", "OPTIONS", "TRACE", "content-type", 403},
		{"arbitrary header", "http://localhost:5173", "127.0.0.1:54321", "OPTIONS", "PATCH", "authorization", 403},
		{"mixed allowed header", "http://localhost:5173", "127.0.0.1:54321", "OPTIONS", "PATCH", "content-type, authorization", 403},
		{"untrusted origin", "http://attacker.test", "127.0.0.1:54321", "PATCH", "", "", 403},
	} {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			r := gin.New()
			r.Use(requestSecurity(deps))
			r.PATCH("/api/v1/test", func(c *gin.Context) { called = true; c.Status(http.StatusOK) })
			req := httptest.NewRequest(tt.method, "http://127.0.0.1:18080/api/v1/test", nil)
			req.RemoteAddr = tt.remote
			req.Header.Set("Origin", tt.origin)
			req.Header.Set("Sec-Fetch-Site", "same-site")
			if tt.requestedMethod != "" {
				req.Header.Set("Access-Control-Request-Method", tt.requestedMethod)
				req.Header.Set("Access-Control-Request-Headers", tt.requestedHeaders)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tt.status || called != (tt.status == 200) {
				t.Fatalf("status=%d want=%d called=%v body=%s", w.Code, tt.status, called, w.Body.String())
			}
			allow := w.Header().Get("Access-Control-Allow-Origin")
			if tt.status >= 400 {
				if allow != "" {
					t.Fatalf("rejected request received CORS permission: %s", allow)
				}
				return
			}
			if allow != tt.origin || w.Header().Get("Access-Control-Allow-Credentials") != "" {
				t.Fatalf("unexpected CORS permission: %v", w.Header())
			}
			if tt.status == 204 && w.Header().Get("Access-Control-Allow-Methods") != tt.requestedMethod {
				t.Fatalf("preflight method permission expanded: %v", w.Header())
			}
		})
	}
}

func TestHostValidationWildcardUsesLocalSocket(t *testing.T) {
	deps := &ServerDeps{Config: &config.AppConfig{Host: "0.0.0.0", Port: 18080}}
	for _, tt := range []struct {
		host string
		want bool
	}{{"192.0.2.10:18080", true}, {"192.0.2.11:18080", false}, {"attacker.test:18080", false}} {
		req := httptest.NewRequest("GET", "http://"+tt.host+"/", nil)
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 18080}))
		if got := validRequestHost(req, deps); got != tt.want {
			t.Fatalf("host %s valid=%v want=%v", tt.host, got, tt.want)
		}
	}
}

type repeatingReader struct{}

func (repeatingReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}

func TestBodyLimitRejectsCompleteChunkedBodyBeforeMutation(t *testing.T) {
	for _, tt := range []struct {
		name                string
		method, path        string
		size, contentLength int64
		want                int
	}{
		{"declared", "POST", "/api/v1/projects/import", MaxRequestBodyBytes + 1, MaxRequestBodyBytes + 1, 413},
		{"chunked trailing data", "POST", "/api/v1/projects/import", MaxRequestBodyBytes + 1, -1, 413},
		{"exact limit", "POST", "/api/v1/projects/import", MaxRequestBodyBytes, -1, 200},
		{"ordinary API exact limit", "POST", "/api/v1/probe", 4 << 20, -1, 200},
		{"ordinary API oversized", "POST", "/api/v1/probe", (4 << 20) + 1, -1, 413},
		{"GET body rejected", "GET", "/api/v1/probe", 2, -1, 413},
		{"non API body rejected", "POST", "/", 2, -1, 413},
	} {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			r := gin.New()
			r.Use(requestBodyLimit())
			r.Handle(tt.method, tt.path, func(c *gin.Context) { called = true; c.Status(200) })
			req := httptest.NewRequest(tt.method, "http://localhost"+tt.path, io.MultiReader(strings.NewReader("{}"), io.LimitReader(repeatingReader{}, tt.size-2)))
			req.ContentLength = tt.contentLength
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tt.want || called != (tt.want == 200) {
				t.Fatalf("status=%d handler=%v", w.Code, called)
			}
		})
	}
	if _, err := readLimitedBody(strings.NewReader("12345"), 4); err != errRequestTooLarge {
		t.Fatalf("truncation not rejected: %v", err)
	}
}

func TestLifecycleRejectsNewRequestsAndWaitsForActualCompletion(t *testing.T) {
	lifecycle := NewRequestLifecycle()
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	r := gin.New()
	r.Use(lifecycle.Middleware())
	r.GET("/", func(c *gin.Context) { close(entered); <-release; c.Status(200) })
	go func() {
		defer close(finished)
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	}()
	<-entered
	lifecycle.BeginShutdown()
	lifecycle.BeginShutdown()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 503 {
		t.Fatalf("new request status=%d", w.Code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := lifecycle.Wait(ctx); err != context.DeadlineExceeded {
		t.Fatalf("active handler was considered drained: %v", err)
	}
	close(release)
	<-finished
	if err := lifecycle.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}
