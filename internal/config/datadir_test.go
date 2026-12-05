package config

import "testing"

func TestIsLoopbackHostRejectsWildcard(t *testing.T) {
	for _, host := range []string{"", " ", "0.0.0.0", "::", "[::]", "example.com", "192.168.1.1"} {
		if IsLoopbackHost(host) {
			t.Errorf("wildcard or remote host %q accepted as loopback", host)
		}
	}
	for _, host := range []string{"localhost", "LOCALHOST", "127.0.0.1", "127.0.0.2", "::1", "[::1]"} {
		if !IsLoopbackHost(host) {
			t.Errorf("loopback host %q rejected", host)
		}
	}
}

func TestParseFlagsDefaultPort(t *testing.T) {
	if DefaultPort != 31943 || MaxPortConflicts != 5 {
		t.Fatalf("unexpected port defaults: DefaultPort=%d MaxPortConflicts=%d", DefaultPort, MaxPortConflicts)
	}

	cfg, err := ParseFlags([]string{"--data-dir", t.TempDir(), "--no-browser"})
	if err != nil {
		t.Fatalf("ParseFlags failed: %v", err)
	}
	if cfg.Port != DefaultPort {
		t.Fatalf("default port = %d, want %d", cfg.Port, DefaultPort)
	}
}
