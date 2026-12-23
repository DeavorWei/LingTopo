package api

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Only navigation paths may fall back to the SPA. Missing assets, API paths and
// writes must retain their failure status instead of appearing to succeed.
func embeddedSPAFallback(dist fs.FS) gin.HandlerFunc {
	var files http.Handler
	if dist != nil {
		files = http.FileServer(http.FS(dist))
	}
	return func(c *gin.Context) {
		r := c.Request
		requestPath := r.URL.Path
		for _, segment := range strings.Split(requestPath, "/") {
			if strings.HasPrefix(segment, ".") {
				c.Status(http.StatusNotFound)
				return
			}
		}
		if requestPath == "/api" || strings.HasPrefix(requestPath, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"code": -1, "message": "API 路径不存在"})
			return
		}
		if dist == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			c.Status(http.StatusNotFound)
			return
		}
		cleanPath := path.Clean(requestPath)
		if (cleanPath != strings.TrimSuffix(requestPath, "/") && requestPath != "/") || strings.Contains(requestPath, "\\") {
			c.Status(http.StatusNotFound)
			return
		}
		name := strings.TrimPrefix(cleanPath, "/")
		if name != "" && name != "." && name != "index.html" {
			if info, err := fs.Stat(dist, name); err == nil {
				if !info.Mode().IsRegular() {
					c.Status(http.StatusNotFound)
					return
				}
				files.ServeHTTP(c.Writer, r)
				return
			}
		}
		accept := r.Header.Get("Accept")
		assetPath := (path.Ext(name) != "" && name != "index.html") || name == "assets" || strings.HasPrefix(name, "assets/")
		acceptsHTML := accept == "" || strings.Contains(accept, "text/html") || strings.Contains(accept, "*/*")
		if assetPath || !acceptsHTML {
			c.Status(http.StatusNotFound)
			return
		}
		index, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			c.String(http.StatusServiceUnavailable, "前端资源不可用")
			return
		}
		c.Header("Cache-Control", "no-cache")
		c.Header("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(c.Writer, r, "index.html", time.Time{}, bytes.NewReader(index))
	}
}
