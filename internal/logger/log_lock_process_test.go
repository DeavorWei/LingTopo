package logger

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLogDirectoryLockAcrossProcesses(t *testing.T) {
	logsDir := t.TempDir()
	owner, err := NewRotateLogger(logsDir, 1024, false)
	if errors.Is(err, errInterprocessLogLockUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if err := owner.WriteEntryErr("INFO", "BE", "test", "original process owns this log"); err != nil {
		t.Fatal(err)
	}
	activePath := filepath.Join(logsDir, "log.log")
	before, err := os.ReadFile(activePath)
	if err != nil {
		t.Fatal(err)
	}

	runChild := func(expect string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLogDirectoryLockProcessHelper$")
		cmd.Env = append(os.Environ(), "LINGTOPO_LOG_LOCK_TEST_DIR="+logsDir, "LINGTOPO_LOG_LOCK_TEST_EXPECT="+expect)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("log lock child (%s): %v\n%s", expect, err, output)
		}
	}
	// A failed contender must not modify the active file or release its owner's
	// lock, including after that contender process has exited.
	runChild("locked")
	runChild("locked")
	after, err := os.ReadFile(activePath)
	if err != nil || string(after) != string(before) {
		t.Fatalf("competing process changed active log: before=%q after=%q err=%v", before, after, err)
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	runChild("available")
}

func TestLogDirectoryLockProcessHelper(t *testing.T) {
	logsDir := os.Getenv("LINGTOPO_LOG_LOCK_TEST_DIR")
	if logsDir == "" {
		t.Skip("child process helper")
	}
	logger, err := NewRotateLogger(logsDir, 1024, false)
	switch os.Getenv("LINGTOPO_LOG_LOCK_TEST_EXPECT") {
	case "locked":
		if err == nil {
			_ = logger.Close()
			t.Fatal("competing process acquired an owned logs directory")
		}
		if !strings.Contains(err.Error(), "lock logs directory:") {
			t.Fatalf("initialization failed for a reason other than the directory lock: %v", err)
		}
	case "available":
		if err != nil {
			t.Fatalf("closed owner did not release directory lock: %v", err)
		}
		if err := logger.WriteEntryErr("INFO", "BE", "test", "next process owns this log"); err != nil {
			t.Fatal(err)
		}
		if err := logger.Close(); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("missing lock test expectation")
	}
}
