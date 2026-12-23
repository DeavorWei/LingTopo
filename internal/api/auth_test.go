package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"lingtopo/internal/config"
)

// This is a deliberately synthetic fixture, never a deployable credential.
var testAuthToken = strings.Repeat("synthetic-test-token-", 3)

func newTestAuth(t *testing.T, secure bool) *AuthManager {
	t.Helper()
	a, err := NewAuthManager(testAuthToken, secure)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func authTestRouter(a *AuthManager) *gin.Engine {
	deps := &ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1"}, Auth: a}
	r := gin.New()
	r.Use(requestSecurity(deps), requestAuthentication(deps), requestBodyLimit())
	registerAuthRoutes(r, deps)
	r.GET("/", func(c *gin.Context) { c.String(200, "login shell") })
	r.GET("/api/v1/probe", func(c *gin.Context) { okResp(c, gin.H{"read": true}) })
	r.POST("/api/v1/probe", func(c *gin.Context) { okResp(c, gin.H{"written": true}) })
	return r
}

func authRequest(r http.Handler, method, path, body string, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "https://127.0.0.1:18080"+path, strings.NewReader(body))
	req.RemoteAddr = "192.0.2.1:54321"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-LingTopo-Client", "1")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if csrf != "" {
		req.Header.Set("X-LingTopo-CSRF", csrf)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decodeAuthStatus(t *testing.T, data []byte) struct {
	Enabled       bool   `json:"enabled"`
	Authenticated bool   `json:"authenticated"`
	CSRF          string `json:"csrf_token"`
} {
	t.Helper()
	var envelope struct {
		Data struct {
			Enabled       bool   `json:"enabled"`
			Authenticated bool   `json:"authenticated"`
			CSRF          string `json:"csrf_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.Data
}

func authLogin(t *testing.T, r http.Handler, old *http.Cookie) (*http.Cookie, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"token": testAuthToken})
	w := authRequest(r, "POST", "/api/v1/auth/login", string(body), old, "")
	if w.Code != 200 {
		t.Fatalf("login status=%d body=%s", w.Code, w.Body.String())
	}
	cookies := w.Result().Cookies()
	status := decodeAuthStatus(t, w.Body.Bytes())
	if len(cookies) != 1 || !status.Enabled || !status.Authenticated || len(status.CSRF) != 43 {
		t.Fatalf("invalid login response")
	}
	if bytes.Contains(w.Body.Bytes(), []byte(testAuthToken)) || bytes.Contains(w.Body.Bytes(), []byte(cookies[0].Value)) {
		t.Fatal("credential leaked in JSON")
	}
	return cookies[0], status.CSRF
}

func TestAuthRejectsNativeRequestsAndShutdownBeforeBusinessHandlers(t *testing.T) {
	r := NewRouter(&ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1"}, Auth: newTestAuth(t, true)})
	for _, tt := range []struct{ method, path string }{
		{"GET", "/api/v1/system/info"}, {"POST", "/api/v1/system/shutdown"},
		{"GET", "/api/v1/projects"}, {"GET", "/api/v1/ws?projectId=p1"},
		{"POST", "/api/v1/projects/import-file"},
	} {
		w := authRequest(r, tt.method, tt.path, "{}", nil, "")
		if w.Code != 401 {
			t.Fatalf("unauthorized %s %s status=%d", tt.method, tt.path, w.Code)
		}
	}
}

func TestAuthHTTPIdentityOriginAndCSRFMatrix(t *testing.T) {
	a := newTestAuth(t, true)
	r := authTestRouter(a)
	cookie, csrf := authLogin(t, r, nil)
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" || cookie.Name != "__Host-lingtopo-session" || cookie.MaxAge != 28800 {
		t.Fatalf("unsafe session cookie attributes: %+v", *cookie)
	}
	for _, tt := range []struct {
		name, method, csrf, origin, host string
		cookie                           bool
		want                             int
	}{
		{name: "native unauthenticated read", method: "GET", want: 401},
		{name: "public header cannot authenticate", method: "POST", want: 401},
		{name: "native authenticated read", method: "GET", cookie: true, want: 200},
		{name: "cookie without csrf", method: "POST", cookie: true, want: 403},
		{name: "public header cannot replace csrf", method: "POST", cookie: true, csrf: "1", want: 403},
		{name: "authenticated native write", method: "POST", cookie: true, csrf: csrf, want: 200},
		{name: "authenticated same origin write", method: "POST", cookie: true, csrf: csrf, origin: "https://127.0.0.1:18080", want: 200},
		{name: "origin cannot replace identity", method: "GET", origin: "https://127.0.0.1:18080", want: 401},
		{name: "identity cannot replace origin", method: "POST", cookie: true, csrf: csrf, origin: "https://attacker.test", want: 403},
		{name: "identity cannot replace host", method: "GET", cookie: true, host: "attacker.test:18080", origin: "https://attacker.test:18080", want: 403},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var body io.Reader
			if tt.method == http.MethodPost {
				body = strings.NewReader("{}")
			}
			req := httptest.NewRequest(tt.method, "https://127.0.0.1:18080/api/v1/probe", body)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-LingTopo-Client", "1")
			if tt.cookie {
				req.AddCookie(cookie)
			}
			if tt.csrf != "" {
				req.Header.Set("X-LingTopo-CSRF", tt.csrf)
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.host != "" {
				req.Host = tt.host
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tt.want, w.Body.String())
			}
		})
	}
	plain := httptest.NewRequest("GET", "http://127.0.0.1:18080/api/v1/auth/session", nil)
	plain.Header.Set("X-Forwarded-Proto", "https")
	plain.AddCookie(cookie)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, plain)
	if w.Code != 403 {
		t.Fatal("forwarded proto bypassed direct TLS requirement")
	}
}

func TestAuthSessionRotationExpiryLogoutAndLocalCompatibility(t *testing.T) {
	a := newTestAuth(t, true)
	r := authTestRouter(a)
	if w := authRequest(r, "GET", "/", "", nil, ""); w.Code != 200 {
		t.Fatal("login shell blocked")
	}
	w := authRequest(r, "GET", "/api/v1/auth/session", "", nil, "")
	status := decodeAuthStatus(t, w.Body.Bytes())
	if !status.Enabled || status.Authenticated || status.CSRF != "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("anonymous status disclosed a session")
	}
	old, _ := authLogin(t, r, nil)
	cookie, csrf := authLogin(t, r, old)
	if cookie.Value == old.Value || authRequest(r, "GET", "/api/v1/probe", "", old, "").Code != 401 {
		t.Fatal("login failed to rotate session")
	}
	if authRequest(r, "POST", "/api/v1/auth/logout", "{}", cookie, "").Code != 403 {
		t.Fatal("logout lacked csrf protection")
	}
	w = authRequest(r, "POST", "/api/v1/auth/logout", "{}", cookie, csrf)
	if w.Code != 200 || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("logout did not clear cookie")
	}
	if authRequest(r, "GET", "/api/v1/probe", "", cookie, "").Code != 401 {
		t.Fatal("revoked cookie still accepted")
	}
	cookie, _ = authLogin(t, r, nil)
	now := time.Now().Add(authSessionTTL + time.Second)
	a.now = func() time.Time { return now }
	if authRequest(r, "GET", "/api/v1/probe", "", cookie, "").Code != 401 {
		t.Fatal("expired cookie still accepted")
	}
	local := authTestRouter(nil)
	if authRequest(local, "POST", "/api/v1/probe", "{}", nil, "").Code != 200 {
		t.Fatal("default local compatibility broken")
	}
	deps := &ServerDeps{Config: &config.AppConfig{Host: "192.0.2.10"}}
	remote := gin.New()
	remote.Use(requestSecurity(deps), requestAuthentication(deps))
	remote.GET("/api/v1/probe", func(c *gin.Context) { c.Status(200) })
	w = httptest.NewRecorder()
	remote.ServeHTTP(w, httptest.NewRequest("GET", "http://192.0.2.10/api/v1/probe", nil))
	if w.Code != 503 {
		t.Fatal("remote router without authentication did not fail closed")
	}
}

func TestAuthLoginLimitsAndMalformedCredentialsNeverEcho(t *testing.T) {
	a := newTestAuth(t, true)
	r := authTestRouter(a)
	for _, body := range []string{
		"{", `{"token":123}`, `{"token":"wrong"} {}`,
		`{"token":"wrong","unknown":"credential-marker"}`,
	} {
		w := authRequest(r, "POST", "/api/v1/auth/login", body, nil, "")
		if w.Code != 400 || strings.Contains(w.Body.String(), "credential-marker") {
			t.Fatal("malformed credentials leaked or accepted")
		}
	}
	for i := 0; i < 4; i++ {
		if authRequest(r, "POST", "/api/v1/auth/login", `{"token":"wrong"}`, nil, "").Code != 401 {
			t.Fatal("unexpected initial login limit")
		}
	}
	w := authRequest(r, "POST", "/api/v1/auth/login", `{"token":"wrong"}`, nil, "")
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal("login brute force not limited")
	}
	w = authRequest(authTestRouter(newTestAuth(t, true)), "POST", "/api/v1/auth/login", strings.Repeat("x", 4097), nil, "")
	if w.Code != 413 {
		t.Fatalf("oversize credential request status=%d", w.Code)
	}
	for _, token := range []string{"", "short", " " + testAuthToken, testAuthToken + "\n"} {
		if _, err := NewAuthManager(token, true); err == nil {
			t.Fatal("invalid credential configuration accepted")
		}
	}
}

func TestAuthRemoteRouterRejectsInsecureManagersAndSpoofedTLS(t *testing.T) {
	for _, tt := range []struct {
		name string
		auth *AuthManager
		tls  bool
		want int
	}{
		{name: "no manager", want: http.StatusServiceUnavailable},
		{name: "insecure manager", auth: newTestAuth(t, false), tls: true, want: http.StatusServiceUnavailable},
		{name: "forwarded HTTPS is not TLS", auth: newTestAuth(t, true), want: http.StatusForbidden},
		{name: "direct TLS still requires identity", auth: newTestAuth(t, true), tls: true, want: http.StatusUnauthorized},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := NewRouter(&ServerDeps{Config: &config.AppConfig{Host: "192.0.2.10"}, Auth: tt.auth})
			scheme := "http"
			if tt.tls {
				scheme = "https"
			}
			req := httptest.NewRequest("GET", scheme+"://192.0.2.10/api/v1/system/info", nil)
			req.Header.Set("X-Forwarded-Proto", "https")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Fatalf("remote manual router status=%d want=%d", w.Code, tt.want)
			}
		})
	}
}

func TestAuthSessionTTLDoesNotRefreshAndExpiredCapacityRecovers(t *testing.T) {
	a := newTestAuth(t, true)
	now := time.Now().UTC().Truncate(time.Second)
	a.now = func() time.Time { return now }
	r := authTestRouter(a)
	cookie, _ := authLogin(t, r, nil)
	request := httptest.NewRequest("GET", "https://127.0.0.1/", nil)
	request.AddCookie(cookie)
	session := a.session(request)
	if session == nil || !session.expires.Equal(now.Add(8*time.Hour)) {
		t.Fatal("session TTL is not fixed at eight hours")
	}
	deadline := session.expires
	now = deadline.Add(-time.Second)
	if w := authRequest(r, "GET", "/api/v1/auth/session", "", cookie, ""); w.Code != 200 || len(w.Result().Cookies()) != 0 {
		t.Fatal("reading session refreshed its cookie")
	}
	if !session.expires.Equal(deadline) {
		t.Fatal("session expiry refreshed on read")
	}
	now = deadline
	if authRequest(r, "GET", "/api/v1/probe", "", cookie, "").Code != 401 {
		t.Fatal("expiry boundary accepted")
	}
	if len(a.sessions) != 0 {
		t.Fatal("expired session retained capacity")
	}
	select {
	case <-session.revoked:
	default:
		t.Fatal("expired session did not revoke websocket lease")
	}
	if _, _, err := a.issue(request); err != nil {
		t.Fatalf("capacity not reclaimed: %v", err)
	}
}

func TestAuthLoginSourceLimitsAndPeerAddresses(t *testing.T) {
	a := newTestAuth(t, true)
	now := time.Now()
	a.now = func() time.Time { return now }
	for i := 0; i < 128; i++ {
		peer := net.JoinHostPort("192.0.2."+strconv.Itoa(i+1), "12345")
		if !a.allowLogin(peer) {
			t.Fatalf("independent peer limited at %d", i)
		}
	}
	if !a.allowLogin("198.51.100.1:12345") {
		t.Fatal("other peers exhausted a global login budget")
	}
	for i := 1; i < 8; i++ {
		if !a.allowLogin("198.51.100.1:54321") {
			t.Fatal("per-IP limit reached too early")
		}
	}
	if a.allowLogin("198.51.100.1:23456") {
		t.Fatal("changing source port bypassed per-IP limit")
	}
	for i := 0; i < 8; i++ {
		if !a.allowLogin(net.JoinHostPort("2001:db8:1:2::"+strconv.Itoa(i+1), "12345")) {
			t.Fatal("IPv6 /64 limit reached too early")
		}
	}
	if a.allowLogin("[2001:db8:1:2::99]:12345") || !a.allowLogin("[2001:db8:1:3::1]:12345") {
		t.Fatal("IPv6 /64 sources were not isolated")
	}
	for i := 0; i <= authMaxAttemptSources; i++ {
		peer := net.JoinHostPort("198.18."+strconv.Itoa(i/256)+"."+strconv.Itoa(i%256), "12345")
		if !a.allowLogin(peer) || len(a.attempts) > authMaxAttemptSources {
			t.Fatalf("source capacity locked out a new peer or exceeded bounds at %d", i)
		}
	}
	now = now.Add(authAttemptWindow)
	if !a.allowLogin("198.51.100.1:12345") || len(a.attempts) != 1 {
		t.Fatal("login window did not recover")
	}
	b := newTestAuth(t, true)
	r := authTestRouter(b)
	for i := 0; i < 9; i++ {
		req := httptest.NewRequest("POST", "https://127.0.0.1:18080/api/v1/auth/login", strings.NewReader(`{"token":"wrong"}`))
		req.RemoteAddr = "192.0.2.1:12345"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "198.51.100."+strconv.Itoa(i+1))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		want := http.StatusUnauthorized
		if i == 8 {
			want = http.StatusTooManyRequests
		}
		if w.Code != want {
			t.Fatalf("forwarded IP bypass status=%d want=%d", w.Code, want)
		}
	}
}

func TestAuthSessionCapacityIsBounded(t *testing.T) {
	a := newTestAuth(t, true)
	r := httptest.NewRequest("POST", "https://127.0.0.1/", nil)
	for i := 0; i < authMaxSessions; i++ {
		if _, _, err := a.issue(r); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := a.issue(r); err == nil || len(a.sessions) != authMaxSessions {
		t.Fatal("unbounded sessions")
	}
}

func TestAuthBrowserCookieWebSocketHandshakeAndLogoutRevocation(t *testing.T) {
	a := newTestAuth(t, true)
	r := authTestRouter(a)
	h := NewWSHub()
	h.configure(func(id string) bool { return id == "p1" }, nil)
	r.GET("/api/v1/ws", h.HandleWS)
	s := httptest.NewTLSServer(r)
	t.Cleanup(func() { _ = h.Close(context.Background()); s.Close() })
	client := s.Client()
	client.Jar, _ = cookiejar.New(nil)
	body, _ := json.Marshal(map[string]string{"token": testAuthToken})
	resp, err := client.Post(s.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("TLS login status=%d", resp.StatusCode)
	}
	csrf := decodeAuthStatus(t, data).CSRF
	transport := client.Transport.(*http.Transport)
	wsURL := "wss" + strings.TrimPrefix(s.URL, "https") + "/api/v1/ws?projectId=p1"
	for _, tt := range []struct {
		name, origin string
		jar          bool
		want         int
	}{
		{"native missing identity", s.URL, false, 401}, {"cookie missing origin", "", true, 403}, {"cookie wrong origin", "https://attacker.test", true, 403},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dialer := websocket.Dialer{TLSClientConfig: transport.TLSClientConfig}
			if tt.jar {
				dialer.Jar = client.Jar
			}
			headers := http.Header{"X-LingTopo-Client": {"1"}}
			if tt.origin != "" {
				headers.Set("Origin", tt.origin)
			}
			conn, response, err := dialer.Dial(wsURL, headers)
			if conn != nil {
				_ = conn.Close()
			}
			if response != nil {
				_ = response.Body.Close()
			}
			if err == nil || response == nil || response.StatusCode != tt.want {
				t.Fatalf("WS accepted or incorrect status: %v %v", response, err)
			}
		})
	}
	dialer := websocket.Dialer{TLSClientConfig: transport.TLSClientConfig, Jar: client.Jar}
	conn, _, err := dialer.Dial(wsURL, http.Header{"Origin": {s.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	h.BroadcastProjectUpdate("p1", "", "authenticated")
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var event WSEvent
	if err := conn.ReadJSON(&event); err != nil || event.Reason != "authenticated" {
		t.Fatalf("authenticated WS failed: %v", err)
	}
	request, _ := http.NewRequest("POST", s.URL+"/api/v1/auth/logout", strings.NewReader("{}"))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-LingTopo-CSRF", csrf)
	resp, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("logout status=%d", resp.StatusCode)
	}
	if _, _, err = conn.ReadMessage(); !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
		t.Fatalf("revoked WS remained active: %v", err)
	}
}

func TestAuthWebSocketExpiresWithoutFurtherHTTPRequests(t *testing.T) {
	a := newTestAuth(t, false)
	r := authTestRouter(a)
	cookie, _ := authLogin(t, r, nil)
	req := httptest.NewRequest("GET", "http://127.0.0.1/", nil)
	req.AddCookie(cookie)
	session := a.session(req)
	session.expires = time.Now().Add(100 * time.Millisecond)
	h := NewWSHub()
	h.configure(func(id string) bool { return id == "p1" }, nil)
	r.GET("/api/v1/ws", h.HandleWS)
	s := httptest.NewServer(r)
	t.Cleanup(func() { _ = h.Close(context.Background()); s.Close() })
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.URL, "http")+"/api/v1/ws?projectId=p1", http.Header{"Origin": {s.URL}, "Cookie": {cookie.String()}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
		t.Fatalf("expired WS remained active: %v", err)
	}
}
