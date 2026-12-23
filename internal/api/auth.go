package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"lingtopo/internal/config"
)

const (
	authSessionTTL        = 8 * time.Hour
	authMaxSessions       = 64
	authAttemptWindow     = 5 * time.Minute
	authMaxAttemptSources = 4096
	maxLoginAttempts      = 8
	authSessionContextKey = "lingtopo.auth.session"
)

// AuthManager is explicit server configuration, independent of process environment.
// Only SHA-256 digests of the administrator token and session cookies are retained.
// Restarting the server revokes all sessions; no credentials are persisted.
type AuthManager struct {
	mu        sync.Mutex
	tokenHash [32]byte
	secure    bool
	sessions  map[[32]byte]*authSession
	attempts  map[string]authAttempts
	now       func() time.Time
}

type authAttempts struct {
	start time.Time
	count int
}

type authSession struct {
	key     [32]byte
	csrf    string
	expires time.Time
	revoked chan struct{}
}

func (s *authSession) active(now time.Time) bool {
	if !now.Before(s.expires) {
		return false
	}
	select {
	case <-s.revoked:
		return false
	default:
		return true
	}
}

// NewAuthManager accepts a high-entropy shared administrator token, never a public
// client marker. secure=true requires direct TLS and a __Host- Secure cookie.
func NewAuthManager(token string, secure bool) (*AuthManager, error) {
	if len(token) < 32 || len(token) > 1024 || strings.TrimSpace(token) != token || strings.ContainsAny(token, "\r\n\x00") {
		return nil, errors.New("LINGTOPO_AUTH_TOKEN 必须为32至1024字节、无首尾空白的随机秘密")
	}
	characters := make(map[rune]struct{})
	for _, character := range token {
		characters[character] = struct{}{}
	}
	if len(characters) < 8 {
		return nil, errors.New("LINGTOPO_AUTH_TOKEN 必须包含至少8种不同字符，请使用随机生成的秘密")
	}
	return &AuthManager{tokenHash: sha256.Sum256([]byte(token)), secure: secure,
		sessions: make(map[[32]byte]*authSession), attempts: make(map[string]authAttempts), now: time.Now}, nil
}

func (a *AuthManager) cookieName() string {
	if a.secure {
		return "__Host-lingtopo-session"
	}
	return "lingtopo-session"
}

func (a *AuthManager) cookie(value string, expires time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{Name: a.cookieName(), Value: value, Path: "/", HttpOnly: true,
		Secure: a.secure, SameSite: http.SameSiteStrictMode, Expires: expires, MaxAge: maxAge}
}

func (a *AuthManager) pruneLocked(now time.Time) {
	for key, session := range a.sessions {
		if !session.active(now) {
			a.revokeLocked(key)
		}
	}
	for ip, attempt := range a.attempts {
		if now.Sub(attempt.start) >= authAttemptWindow {
			delete(a.attempts, ip)
		}
	}
}

func (a *AuthManager) revokeLocked(key [32]byte) {
	if session, ok := a.sessions[key]; ok {
		close(session.revoked)
		delete(a.sessions, key)
	}
}

func (a *AuthManager) session(r *http.Request) *authSession {
	var value string
	count := 0
	for _, cookie := range r.Cookies() {
		if cookie.Name == a.cookieName() {
			value = cookie.Value
			count++
		}
	}
	if count != 1 || len(value) != 43 {
		return nil
	}
	key := sha256.Sum256([]byte(value))
	a.mu.Lock()
	defer a.mu.Unlock()
	session := a.sessions[key]
	if session != nil && !session.active(a.now()) {
		a.revokeLocked(key)
		return nil
	}
	return session
}

// Rate limits use the real peer address, never X-Forwarded-For. Both maps and the
// number of sessions are bounded even when the listener is exposed to the network.
func (a *AuthManager) allowLogin(remote string) bool {
	ip, _, err := net.SplitHostPort(remote)
	if err != nil {
		ip = "unknown"
	} else if address := net.ParseIP(strings.SplitN(ip, "%", 2)[0]); address != nil && address.To4() == nil {
		ip = address.Mask(net.CIDRMask(64, 128)).String() + "/64"
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	a.pruneLocked(now)
	attempt, exists := a.attempts[ip]
	if !exists {
		// pruneLocked has removed all expired windows. Never evict an active
		// blocked source: new peers must not be able to erase its login limit.
		if len(a.attempts) >= authMaxAttemptSources {
			var oldestIP string
			var oldest time.Time
			first := true
			for source, entry := range a.attempts {
				if entry.count >= maxLoginAttempts {
					continue
				}
				if first || entry.start.Before(oldest) {
					oldestIP, oldest = source, entry.start
					first = false
				}
			}
			if first {
				return false
			}
			delete(a.attempts, oldestIP)
		}
		attempt = authAttempts{start: now}
	}
	if attempt.count >= maxLoginAttempts {
		return false
	}
	attempt.count++
	a.attempts[ip] = attempt
	return true
}

func randomAuthValue() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func (a *AuthManager) issue(r *http.Request) (*http.Cookie, *authSession, error) {
	value, err := randomAuthValue()
	if err != nil {
		return nil, nil, err
	}
	csrf, err := randomAuthValue()
	if err != nil {
		return nil, nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	a.pruneLocked(now)
	// Reauthentication rotates and revokes this browser's previous session.
	for _, cookie := range r.Cookies() {
		if cookie.Name == a.cookieName() {
			a.revokeLocked(sha256.Sum256([]byte(cookie.Value)))
		}
	}
	if len(a.sessions) >= authMaxSessions {
		return nil, nil, errors.New("会话数量已达上限，请退出其他会话或等待过期")
	}
	session := &authSession{key: sha256.Sum256([]byte(value)), csrf: csrf, expires: now.Add(authSessionTTL), revoked: make(chan struct{})}
	a.sessions[session.key] = session
	return a.cookie(value, session.expires, int(authSessionTTL.Seconds())), session, nil
}

func authSessionFromContext(c *gin.Context) *authSession {
	value, _ := c.Get(authSessionContextKey)
	session, _ := value.(*authSession)
	return session
}

func protectedAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/") || path == "/ws"
}

func requestAuthentication(deps *ServerDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		r := c.Request
		if !protectedAPIPath(r.URL.Path) {
			c.Next()
			return
		}
		c.Header("Cache-Control", "no-store")
		a := deps.Auth
		// Fail closed even for routers assembled outside the command entry point.
		if deps.Config != nil && !config.IsLoopbackHost(deps.Config.Host) && (a == nil || !a.secure) {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"code": -1, "message": "远程访问必须配置 HTTPS 身份认证"})
			return
		}
		if a == nil {
			c.Next()
			return
		}
		if a.secure && r.TLS == nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": -1, "message": "认证请求必须使用 HTTPS"})
			return
		}
		if (r.URL.Path == "/api/v1/auth/session" && r.Method == http.MethodGet) ||
			(r.URL.Path == "/api/v1/auth/login" && r.Method == http.MethodPost) {
			c.Next()
			return
		}
		session := a.session(r)
		if session == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": -1, "message": "请先登录 LingTopo"})
			return
		}
		unsafe := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
		if unsafe && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-LingTopo-CSRF")), []byte(session.csrf)) != 1 {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": -1, "message": "会话写请求缺少有效 CSRF 校验"})
			return
		}
		c.Set(authSessionContextKey, session)
		c.Next()
	}
}

func registerAuthRoutes(r *gin.Engine, deps *ServerDeps) {
	r.GET("/api/v1/auth/session", func(c *gin.Context) {
		if deps.Auth == nil {
			okResp(c, gin.H{"enabled": false, "authenticated": true})
			return
		}
		writeAuthStatus(c, deps.Auth.session(c.Request))
	})
	r.POST("/api/v1/auth/login", func(c *gin.Context) {
		a := deps.Auth
		if a == nil {
			okResp(c, gin.H{"enabled": false, "authenticated": true})
			return
		}
		if !a.allowLogin(c.Request.RemoteAddr) {
			c.Header("Retry-After", "300")
			errResp(c, http.StatusTooManyRequests, errors.New("登录尝试过多，请稍后重试"))
			return
		}
		mediaType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if mediaType != "application/json" {
			errResp(c, http.StatusUnsupportedMediaType, errors.New("登录需要 application/json"))
			return
		}
		// Do not echo a JSON decoder error: it could contain submitted credentials.
		var req struct {
			Token string `json:"token"`
		}
		decoder := json.NewDecoder(io.LimitReader(c.Request.Body, 4097))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF {
			errResp(c, http.StatusBadRequest, errors.New("登录请求格式无效"))
			return
		}
		digest := sha256.Sum256([]byte(req.Token))
		if subtle.ConstantTimeCompare(digest[:], a.tokenHash[:]) != 1 {
			errResp(c, http.StatusUnauthorized, errors.New("登录凭据无效"))
			return
		}
		cookie, session, err := a.issue(c.Request)
		if err != nil {
			errResp(c, http.StatusServiceUnavailable, errors.New("暂时无法创建会话"))
			return
		}
		http.SetCookie(c.Writer, cookie)
		writeAuthStatus(c, session)
	})
	r.POST("/api/v1/auth/logout", func(c *gin.Context) {
		if a := deps.Auth; a != nil {
			if session := authSessionFromContext(c); session != nil {
				a.mu.Lock()
				a.revokeLocked(session.key)
				a.mu.Unlock()
			}
			http.SetCookie(c.Writer, a.cookie("", time.Unix(1, 0), -1))
		}
		okResp(c, gin.H{"logged_out": true})
	})
}

func writeAuthStatus(c *gin.Context, session *authSession) {
	data := gin.H{"enabled": true, "authenticated": session != nil}
	if session != nil {
		data["csrf_token"] = session.csrf
		data["expires_at"] = session.expires.UTC().Format(time.RFC3339)
	}
	okResp(c, data)
}
