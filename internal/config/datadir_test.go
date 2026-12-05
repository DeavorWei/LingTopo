package config

import "testing"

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
