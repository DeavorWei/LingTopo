//go:build windows || unix

package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPDFFileURL(t *testing.T) {
	paths := []string{filepath.Join(t.TempDir(), "设计 #100% + space", "topo.html"), filepath.Join("relative # %", "rack.html")}
	if runtime.GOOS == "windows" {
		paths = append(paths, `\\server\share\设计 #100% + space\topo.html`)
	}
	for _, path := range paths {
		got, err := fileURLForPath(path)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(got)
		if err != nil || u.Scheme != "file" || u.Fragment != "" || u.RawQuery != "" || strings.Contains(got, " ") || strings.Contains(got, "#") {
			t.Fatalf("path %q became invalid file URL %q: %v", path, got, err)
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.ToSlash(abs)
		decoded := u.Path
		if u.Host != "" {
			decoded = "//" + u.Host + u.Path
		} else if runtime.GOOS == "windows" {
			decoded = strings.TrimPrefix(decoded, "/")
		}
		if decoded != want {
			t.Fatalf("decoded URL path %q, want exact original %q (URL %s)", decoded, want, got)
		}
	}
}

func pdfHelperArgs(mode, ready string) []string {
	return []string{"-test.run=^TestPDFProcessHelper$", "--", mode, ready}
}

func TestPDFCommandOutputAndFailure(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"success", "fail"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			out, err := runPDFCommand(ctx, exe, pdfHelperArgs(mode, "")...)
			if !strings.Contains(string(out), "stdout") || !strings.Contains(string(out), "stderr") {
				t.Fatalf("combined diagnostics missing: %q", out)
			}
			if mode == "success" && err != nil {
				t.Fatal(err)
			}
			if mode == "fail" {
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) || exitErr.ExitCode() != 7 {
					t.Fatalf("exit status was not preserved: %v", err)
				}
			}
		})
	}
}

func TestPDFCommandStartFailures(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if out, err := runPDFCommand(ctx, exe, pdfHelperArgs("success", "")...); !errors.Is(err, context.Canceled) || len(out) != 0 {
		t.Fatalf("canceled command must not start: output=%q err=%v", out, err)
	}
	missing := filepath.Join(t.TempDir(), "missing-browser-executable")
	if out, err := runPDFCommand(context.Background(), missing); err == nil || len(out) != 0 {
		t.Fatalf("missing browser start failure was swallowed: output=%q err=%v", out, err)
	}
}

func TestPDFCommandStopsDescendants(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"parent-running", "parent-exit"} {
		t.Run(mode, func(t *testing.T) {
			ready := filepath.Join(t.TempDir(), "child.pid")
			timeout := time.Second
			if mode == "parent-exit" {
				timeout = 6 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			started := time.Now()
			out, err := runPDFCommand(ctx, exe, pdfHelperArgs(mode, ready)...)
			elapsed := time.Since(started)
			if mode == "parent-running" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("timeout error not preserved: %v; output=%s", err, out)
			}
			if mode == "parent-exit" && !errors.Is(err, exec.ErrWaitDelay) {
				t.Fatalf("inherited pipe wait not bounded with ErrWaitDelay: %v; output=%s", err, out)
			}
			if elapsed > 4*time.Second {
				t.Fatalf("PDF command waited too long: %v; output=%s", elapsed, out)
			}
			pidBytes, err := os.ReadFile(ready)
			if err != nil {
				t.Fatalf("helper did not spawn a descendant: %v; output=%s", err, out)
			}
			pid, err := strconv.Atoi(string(pidBytes))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if child, err := os.FindProcess(pid); err == nil {
					_ = child.Kill()
				}
			})
			beatPath := ready + ".heartbeat"
			before, err := os.ReadFile(beatPath)
			if err != nil {
				t.Fatalf("descendant did not run before cancellation: %v; output=%s", err, out)
			}
			time.Sleep(150 * time.Millisecond)
			after, err := os.ReadFile(beatPath)
			if err != nil || string(before) != string(after) {
				t.Fatalf("descendant remains active after command returned: before=%q after=%q err=%v", before, after, err)
			}
		})
	}
}

// TestPDFProcessHelper is also the fake browser/descendant executable. The leaf
// inherits both output handles and keeps them open after its parent exits.
func TestPDFProcessHelper(t *testing.T) {
	var mode, ready string
	for i, arg := range os.Args {
		if arg == "--" && len(os.Args) > i+2 {
			mode, ready = os.Args[i+1], os.Args[i+2]
			break
		}
	}
	if mode == "" {
		return
	}
	switch mode {
	case "success", "fail":
		fmt.Fprintln(os.Stdout, "stdout")
		fmt.Fprintln(os.Stderr, "stderr")
		if mode == "fail" {
			os.Exit(7)
		}
	case "parent-running", "parent-exit":
		child := exec.Command(os.Args[0], pdfHelperArgs("leaf", ready)...)
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(3)
		}
		if err := os.WriteFile(ready, []byte(strconv.Itoa(child.Process.Pid)), 0600); err != nil {
			os.Exit(4)
		}
		if mode == "parent-running" {
			time.Sleep(10 * time.Second)
		}
	case "leaf":
		fmt.Fprintln(os.Stdout, "inherited stdout")
		fmt.Fprintln(os.Stderr, "inherited stderr")
		until := time.Now().Add(10 * time.Second)
		for seq := 0; time.Now().Before(until); seq++ {
			if err := os.WriteFile(ready+".heartbeat", []byte(strconv.Itoa(seq)), 0600); err != nil {
				os.Exit(5)
			}
			time.Sleep(10 * time.Millisecond)
		}
	default:
		os.Exit(6)
	}
	os.Exit(0)
}
