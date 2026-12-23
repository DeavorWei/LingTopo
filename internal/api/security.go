package api

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"lingtopo/internal/logger"
)

// MaxRequestBodyBytes includes JSON images and multipart framing. Bodies are
// checked completely before a handler can make any persistent changes.
const MaxRequestBodyBytes int64 = 64 << 20

var errRequestTooLarge = errors.New("请求体超过大小限制")

func isLoopbackHostname(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func requestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

// authority parses a real authority, never a URL, userinfo or a DNS lookup.
func authority(raw, scheme string) (host, port string, ok bool) {
	if raw == "" || strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "/\\?#@") {
		return "", "", false
	}
	u, err := url.Parse(scheme + "://" + raw)
	if err != nil || u.Host != raw || u.User != nil || u.Hostname() == "" {
		return "", "", false
	}
	host = strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	}
	port = u.Port()
	if port == "" {
		if strings.HasSuffix(raw, ":") {
			return "", "", false
		}
		port = "80"
		if scheme == "https" {
			port = "443"
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", "", false
	}
	return host, strconv.Itoa(n), true
}

// ValidateDevelopmentOrigin only permits explicit loopback origins. There is no
// automatic trust of other local ports, which can serve an unrelated web page.
func ValidateDevelopmentOrigin(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return fmt.Errorf("无效的开发 Origin: %s", raw)
	}
	host, _, ok := authority(u.Host, u.Scheme)
	if !ok || !isLoopbackHostname(host) {
		return fmt.Errorf("开发 Origin 必须是显式回环地址: %s", raw)
	}
	return nil
}

func validRequestHost(r *http.Request, deps *ServerDeps) bool {
	host, port, ok := authority(r.Host, requestScheme(r))
	if !ok {
		return false
	}
	bindHost := "127.0.0.1"
	if deps.Config != nil {
		bindHost = strings.Trim(deps.Config.Host, "[]")
		if deps.Config.Port > 0 && port != strconv.Itoa(deps.Config.Port) {
			return false
		}
	}
	if isLoopbackHostname(bindHost) {
		return isLoopbackHostname(host)
	}
	bindIP := net.ParseIP(bindHost)
	if bindHost == "" || (bindIP != nil && bindIP.IsUnspecified()) {
		// With a wildcard listener, trust the concrete local socket address, not an
		// arbitrary attacker-controlled DNS name or forwarded header.
		local, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
		if !ok {
			return false
		}
		localHost, _, err := net.SplitHostPort(local.String())
		if err != nil {
			return false
		}
		if strings.EqualFold(host, "localhost") {
			return isLoopbackHostname(localHost)
		}
		hostIP, localIP := net.ParseIP(host), net.ParseIP(localHost)
		return hostIP != nil && localIP != nil && hostIP.Equal(localIP)
	}
	if bindIP != nil {
		return host == bindIP.String()
	}
	return strings.EqualFold(host, bindHost)
}

func sameOrigin(raw string, r *http.Request) bool {
	u, err := url.Parse(raw)
	if err != nil || u == nil || u.Scheme != requestScheme(r) || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	host, port, ok := authority(u.Host, u.Scheme)
	reqHost, reqPort, reqOK := authority(r.Host, requestScheme(r))
	return ok && reqOK && host == reqHost && port == reqPort
}

func allowedDevelopmentOrigin(raw string, r *http.Request, allowed []string) bool {
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !isLoopbackHostname(remoteHost) {
		return false
	}
	for _, origin := range allowed {
		if raw == origin && ValidateDevelopmentOrigin(origin) == nil {
			return true
		}
	}
	return false
}

func validOrigin(r *http.Request, deps *ServerDeps, required bool) bool {
	origins, present := r.Header["Origin"]
	if !present {
		return !required
	}
	if len(origins) != 1 || origins[0] == "" {
		return false
	}
	return sameOrigin(origins[0], r) || (deps.Auth == nil && allowedDevelopmentOrigin(origins[0], r, deps.AllowedOrigins))
}

func requestSecurity(deps *ServerDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		r := c.Request
		if r.TLS != nil {
			c.Header("Strict-Transport-Security", "max-age=31536000")
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/ws" {
			c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; worker-src 'self' blob:; object-src 'none'; frame-ancestors 'none'; base-uri 'self'")
		}
		if !validRequestHost(r, deps) || !validOrigin(r, deps, false) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": -1, "message": "拒绝不可信的 Host 或 Origin"})
			return
		}
		devOrigin := deps.Auth == nil && allowedDevelopmentOrigin(r.Header.Get("Origin"), r, deps.AllowedOrigins)
		sites, referers := r.Header.Values("Sec-Fetch-Site"), r.Header.Values("Referer")
		if len(sites) > 1 || len(referers) > 1 {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": -1, "message": "拒绝重复的请求来源头"})
			return
		}
		site := ""
		if len(sites) == 1 {
			site = sites[0]
		}
		if site != "" && site != "same-origin" && site != "none" && !devOrigin {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": -1, "message": "拒绝跨站请求"})
			return
		}
		if len(referers) == 1 && referers[0] != "" {
			u, err := url.Parse(referers[0])
			if err != nil || u.User != nil || !(sameOrigin(u.Scheme+"://"+u.Host, r) || (deps.Auth == nil && allowedDevelopmentOrigin(u.Scheme+"://"+u.Host, r, deps.AllowedOrigins))) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": -1, "message": "拒绝跨站 Referer"})
				return
			}
		}
		// Native callers can send JSON or this explicit non-simple header. HTML
		// forms, sendBeacon and opaque no-cors requests cannot forge either.
		unsafe := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
		contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if unsafe && r.Header.Get("Origin") == "" && r.Header.Get("X-LingTopo-Client") != "1" && contentType != "application/json" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": -1, "message": "原生写请求需要 application/json 或 X-LingTopo-Client: 1"})
			return
		}
		if devOrigin && !developmentCORS(c) {
			return
		}
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Cross-Origin-Resource-Policy", "same-origin")
		c.Next()
	}
}

// An explicit development origin still needs a browser-readable CORS response.
// Keep the permission as narrow as the existing API client; never allow wildcard
// origins, credentials, arbitrary methods or arbitrary request headers.
func developmentCORS(c *gin.Context) bool {
	r := c.Request
	method := r.Method
	preflight := method == http.MethodOptions && len(r.Header.Values("Access-Control-Request-Method")) > 0
	if preflight {
		// Preflight returns before the body-limit middleware, so enforce its
		// zero-byte limit here too, including unknown-length/chunked bodies.
		if r.ContentLength > 0 {
			abortBodyError(c, errRequestTooLarge)
			return false
		}
		if r.Body != nil {
			if _, err := readLimitedBody(r.Body, 0); err != nil {
				abortBodyError(c, err)
				return false
			}
		}
		methods := r.Header.Values("Access-Control-Request-Method")
		if len(methods) != 1 {
			c.AbortWithStatus(http.StatusForbidden)
			return false
		}
		method = methods[0]
	}
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		c.AbortWithStatus(http.StatusForbidden)
		return false
	}
	if preflight {
		for _, values := range r.Header.Values("Access-Control-Request-Headers") {
			for _, header := range strings.Split(values, ",") {
				switch strings.ToLower(strings.TrimSpace(header)) {
				case "content-type", "x-client-id", "x-lingtopo-client":
				default:
					c.AbortWithStatus(http.StatusForbidden)
					return false
				}
			}
		}
	}
	c.Header("Access-Control-Allow-Origin", r.Header.Get("Origin"))
	c.Writer.Header().Add("Vary", "Origin")
	if preflight {
		c.Writer.Header().Add("Vary", "Access-Control-Request-Method")
		c.Writer.Header().Add("Vary", "Access-Control-Request-Headers")
		c.Header("Access-Control-Allow-Methods", method)
		c.Header("Access-Control-Allow-Headers", "Content-Type, X-Client-ID, X-LingTopo-Client")
		c.AbortWithStatus(http.StatusNoContent)
		return false
	}
	c.Header("Access-Control-Expose-Headers", "Content-Disposition, X-LingTopo-Warning")
	return true
}

func readLimitedBody(r io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, errRequestTooLarge
	}
	return raw, nil
}

func requestBodyLimit(dependencies ...*ServerDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		r := c.Request
		limit := int64(4 << 20)
		switch {
		case r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions || !strings.HasPrefix(r.URL.Path, "/api/"):
			limit = 0
		case r.URL.Path == "/api/v1/auth/login":
			limit = 4096
		case r.URL.Path == "/api/v1/logs":
			limit = 512 << 10
		default:
			for _, segment := range strings.Split(r.URL.Path, "/") {
				for _, category := range []string{"import", "restore", "export", "backup", "port-panels", "batch", "canvas", "topology", "excel", "pack", "media", "templates", "linecards", "upload", "layout", "snapshot", "cards"} {
					if segment == category || strings.HasPrefix(segment, category+"-") {
						limit = MaxRequestBodyBytes
					}
				}
			}
		}
		if r.ContentLength > limit {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"code": -1, "message": errRequestTooLarge.Error()})
			return
		}
		if r.Body == nil {
			c.Next()
			return
		}
		original := r.Body
		defer original.Close()
		limited := http.MaxBytesReader(c.Writer, original, limit)
		// Keep small requests in memory; spill large uploads to disk with bounded
		// copying. This also rejects oversized chunked bodies before any mutation.
		prefix, err := io.ReadAll(io.LimitReader(limited, (1<<20)+1))
		if err != nil {
			abortBodyError(c, err)
			return
		}
		if len(prefix) <= 1<<20 {
			r.Body = io.NopCloser(bytes.NewReader(prefix))
		} else {
			tmpDir := ""
			if len(dependencies) > 0 && dependencies[0] != nil && dependencies[0].Config != nil && dependencies[0].Config.DataRoot != "" {
				tmpDir = filepath.Join(dependencies[0].Config.DataRoot, ".tmp")
				if err := os.MkdirAll(tmpDir, 0700); err != nil {
					abortTempStorageError(c, err)
					return
				}
			}
			f, err := os.CreateTemp(tmpDir, "lingtopo-request-*")
			if err != nil {
				abortTempStorageError(c, err)
				return
			}
			defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
			writer := requestTempWriter{f}
			if _, err = writer.Write(prefix); err == nil {
				_, err = io.Copy(writer, limited)
			}
			if err != nil {
				if errors.Is(err, errTempStorage) {
					abortTempStorageError(c, err)
				} else {
					abortBodyError(c, err)
				}
				return
			}
			if _, err = f.Seek(0, io.SeekStart); err != nil {
				abortTempStorageError(c, err)
				return
			}
			r.Body = f
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		c.Next()
	}
}

var errTempStorage = errors.New("服务器临时存储异常")

type requestTempWriter struct{ io.Writer }

func (w requestTempWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return n, fmt.Errorf("%w: %v", errTempStorage, err)
	}
	return n, nil
}

func abortTempStorageError(c *gin.Context, err error) {
	logger.Error("http_temp_storage", "%v", err)
	c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"code": -1, "message": errTempStorage.Error()})
}

func abortBodyError(c *gin.Context, err error) {
	status := http.StatusBadRequest
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) || errors.Is(err, errRequestTooLarge) {
		status = http.StatusRequestEntityTooLarge
	}
	message := "请求体读取失败"
	if status == http.StatusRequestEntityTooLarge {
		message = errRequestTooLarge.Error()
	}
	c.AbortWithStatusJSON(status, gin.H{"code": -1, "message": message})
}
