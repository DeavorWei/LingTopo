package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func startupTLSFixture(t *testing.T) (string, string) {
	t.Helper()
	s := httptest.NewTLSServer(http.NotFoundHandler())
	certificate := s.TLS.Certificates[0]
	s.Close()
	key, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

func TestStartupRemoteRequiresTokenAndDirectTLS(t *testing.T) {
	certFile, keyFile := startupTLSFixture(t)
	token := strings.Repeat("synthetic-startup-fixture-", 3)
	for _, tt := range []struct {
		name, token string
		flags       []string
		ok          bool
	}{
		{name: "all requirements", token: token, flags: []string{"--allow-remote", "--tls-cert", certFile, "--tls-key", keyFile}, ok: true},
		{name: "authorization missing", token: token, flags: []string{"--tls-cert", certFile, "--tls-key", keyFile}},
		{name: "TLS missing", token: token, flags: []string{"--allow-remote"}},
		{name: "token missing", flags: []string{"--allow-remote", "--tls-cert", certFile, "--tls-key", keyFile}},
		{name: "token too short", token: "short", flags: []string{"--allow-remote", "--tls-cert", certFile, "--tls-key", keyFile}},
		{name: "TLS pair incomplete", token: token, flags: []string{"--allow-remote", "--tls-cert", certFile}},
		{name: "invalid TLS pair", token: token, flags: []string{"--allow-remote", "--tls-cert", certFile, "--tls-key", certFile}},
		{name: "authenticated cross-origin disabled", token: token, flags: []string{"--allow-remote", "--tls-cert", certFile, "--tls-key", keyFile, "--allow-origin=http://localhost:5173"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LINGTOPO_AUTH_TOKEN", tt.token)
			args := append([]string{"--data-dir", t.TempDir(), "--host=0.0.0.0", "--no-browser"}, tt.flags...)
			cfg, security, err := parseStartupFlags(args)
			if (err == nil) != tt.ok {
				t.Fatalf("startup allowed=%v want=%v err=%v", err == nil, tt.ok, err)
			}
			if err != nil {
				if tt.token != "" && strings.Contains(err.Error(), tt.token) {
					t.Fatal("startup error exposed credential")
				}
				return
			}
			if cfg.Host != "0.0.0.0" || security.Auth == nil || security.TLSConfig == nil || security.TLSConfig.MinVersion < tls.VersionTLS12 || len(security.TLSConfig.Certificates) != 1 {
				t.Fatal("remote startup lacks authentication or TLS policy")
			}
		})
	}
}
