package api

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"lingtopo/internal/config"
)

func TestEmbeddedSPAFallbackKeepsFailuresAndHEADSemantics(t *testing.T) {
	index := "<!doctype html><title>LingTopo test</title>"
	dist := fstest.MapFS{
		"index.html":    {Data: []byte(index)},
		"assets/app.js": {Data: []byte("console.log('ok');")},
	}
	router := NewRouter(&ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1", Port: 18080}, WebDistFS: dist})
	for _, tt := range []struct {
		method, path, accept string
		status               int
		body                 string
	}{
		{http.MethodGet, "/", "text/html", 200, index},
		{http.MethodGet, "/index.html", "text/html", 200, index},
		{http.MethodGet, "/projects/p1/canvas", "text/html", 200, index},
		{http.MethodHead, "/projects/p1/canvas", "text/html", 200, ""},
		{http.MethodGet, "/assets/app.js", "*/*", 200, "console.log('ok');"},
		{http.MethodHead, "/assets/app.js", "*/*", 200, ""},
		{http.MethodGet, "/api", "text/html", 404, ""},
		{http.MethodGet, "/api/v1/missing", "text/html", 404, ""},
		{http.MethodGet, "/missing.js", "*/*", 404, ""},
		{http.MethodGet, "/assets/missing", "*/*", 404, ""},
		{http.MethodGet, "/assets/", "text/html", 404, ""},
		{http.MethodGet, "/projects/p1/canvas", "application/json", 404, ""},
		{http.MethodPost, "/projects/p1/canvas", "text/html", 404, ""},
	} {
		t.Run(tt.method+" "+tt.path+" "+tt.accept, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "http://127.0.0.1:18080"+tt.path, nil)
			req.Header.Set("Accept", tt.accept)
			req.Header.Set("X-LingTopo-Client", "1")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tt.status {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tt.status, w.Body.String())
			}
			if tt.status == 200 && w.Body.String() != tt.body {
				t.Fatalf("body=%q want=%q", w.Body.String(), tt.body)
			}
			if tt.status != 200 && strings.Contains(w.Body.String(), index) {
				t.Fatalf("failure was replaced with SPA index: %s", w.Body.String())
			}
			if tt.status == 200 && strings.Contains(tt.accept, "text/html") && w.Header().Get("Cache-Control") != "no-cache" {
				t.Fatal("SPA index can be served stale after an update")
			}
		})
	}
}

func TestEmbeddedSPAMissingIndexIsUnavailable(t *testing.T) {
	for _, dist := range []fs.FS{nil, fstest.MapFS{}} {
		router := NewRouter(&ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1", Port: 18080}, WebDistFS: dist})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18080/", nil))
		if w.Code == http.StatusOK {
			t.Fatalf("missing embedded frontend falsely reported success: %s", w.Body.String())
		}
	}
}
