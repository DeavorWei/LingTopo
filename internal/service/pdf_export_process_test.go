//go:build windows || unix

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lingtopo/internal/model"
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
			if mode == "parent-exit" && runtime.GOOS != "windows" {
				// WaitDelay must still bound inherited pipes, but an already
				// reaped Unix leader no longer provides a safe numeric PGID.
				return
			}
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
	case "sleep":
		time.Sleep(10 * time.Second)
	case "environment":
		fmt.Fprint(os.Stdout, os.Getenv("LINGTOPO_AUTH_TOKEN"))
		fmt.Fprint(os.Stdout, os.Getenv("LINGTOPO_PDF_TEST_VISIBLE"))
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

func pdfTestPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPDFRasterDataURLValidation(t *testing.T) {
	validPNG := pdfTestPNG(t)
	encode := func(data []byte) string { return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data) }
	if !isSafePDFRasterDataURL(encode(validPNG)) {
		t.Fatal("valid PNG was rejected")
	}
	for _, size := range [][2]uint32{{16385, 1}, {8001, 8000}, {0, 1}} {
		oversized := append([]byte(nil), validPNG...)
		binary.BigEndian.PutUint32(oversized[16:20], size[0])
		binary.BigEndian.PutUint32(oversized[20:24], size[1])
		binary.BigEndian.PutUint32(oversized[29:33], crc32.ChecksumIEEE(oversized[12:29]))
		if isSafePDFRasterDataURL(encode(oversized)) {
			t.Fatalf("invalid dimensions %v were accepted", size)
		}
	}
	for _, raw := range []string{
		"http://127.0.0.1/private", "https://example.com/a.png", "//example.com/a.png",
		"file:///etc/passwd", "relative.png", "data:image/svg+xml;base64,PHN2Zy8+",
		"data:image/png;base64,not-base64!", "data:image/png;base64,", "data:image/jpg;base64," + base64.StdEncoding.EncodeToString(validPNG),
		"data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(validPNG),
	} {
		if isSafePDFRasterDataURL(raw) {
			t.Fatalf("unsafe raster accepted: %q", raw)
		}
		page := buildEngineeringFrameHTML(&model.ProjectRegistry{}, nil, "A3", "test", "", raw)
		if strings.Contains(page, "<img") {
			t.Fatalf("unsafe ImageDataURL rendered: %q", raw)
		}
	}
	page := buildEngineeringFrameHTML(&model.ProjectRegistry{}, nil, "A3", "test", "", encode(validPNG))
	if !strings.Contains(page, "<img") || !strings.Contains(page, `content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:;"`) {
		t.Fatal("valid image or restrictive CSP is missing")
	}
}

func TestSanitizeSVGXMLDeclaration(t *testing.T) {
	raw := `<?xml version="1.0" encoding="UTF-8"?><svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>`
	if got := sanitizeSVGMarkup(raw); !strings.Contains(got, "<svg") || !strings.Contains(got, "<rect") {
		t.Fatalf("R-M01: XML declaration must preserve safe SVG content: %q", got)
	}
	raw = `<?xml-stylesheet type="text/xsl" href="evil.xsl"?><svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>`
	if got := sanitizeSVGMarkup(raw); got != "" {
		t.Fatalf("R-M01: XML stylesheet processing instruction must be rejected: %q", got)
	}
}

func TestPDFSVGWhitelist(t *testing.T) {
	for _, raw := range []string{
		`<svg/onload="alert(1)"></svg>`,
		`<!DOCTYPE svg [<!ENTITY xxe SYSTEM "file:///etc/passwd">]><svg>&xxe;</svg>`,
		`<?xml-stylesheet href="http://127.0.0.1/a.css"?><svg/>`,
		`<svg><g></svg>`, `<svg/><svg/>`,
	} {
		if got := sanitizeSVGMarkup(raw); got != "" {
			t.Fatalf("malformed/active XML must fail closed: %q => %q", raw, got)
		}
	}
	for _, uri := range []string{
		"\tjavascript:alert(1)", "java&#x09;script:alert(1)", "&#106;avascript:alert(1)",
		"http://127.0.0.1/private", "https://example.com/x", "//example.com/x", "file:///etc/passwd",
		"data:image/svg+xml;base64,PHN2Zy8+", "relative.png", "vbscript:alert(1)",
	} {
		for _, attr := range []string{"href", "xlink:href", "src"} {
			raw := `<svg xmlns:xlink="http://www.w3.org/1999/xlink"><image ` + attr + `="` + uri + `"/></svg>`
			got := sanitizeSVGMarkup(raw)
			if got != "<svg><image></image></svg>" {
				t.Fatalf("unsafe %s URI %q survived or broke XML: %s", attr, uri, got)
			}
		}
		raw := `<svg><rect style="fill:url('` + uri + `')" fill="url('` + uri + `')"/></svg>`
		if got := sanitizeSVGMarkup(raw); got != "<svg><rect></rect></svg>" {
			t.Fatalf("unsafe CSS URI %q survived: %s", uri, got)
		}
	}
	for _, tag := range []string{"script", "iframe", "object", "embed", "meta", "link", "base", "style", "animate", "animateMotion", "animateTransform", "set", "discard"} {
		raw := `<svg><` + tag + `>@import 'http://127.0.0.1/';</` + tag + `><rect onload="alert(1)"/></svg>`
		if got := sanitizeSVGMarkup(raw); got != "<svg><rect></rect></svg>" {
			t.Fatalf("dangerous %s content survived: %s", tag, got)
		}
	}
	for _, css := range []string{`fill:u\72l(http://localhost/x)`, `fill:u/**/rl(http://localhost/x)`, `@import 'http://localhost/x'`, `fill:url(http://localhost/x`, `width:expression(alert(1))`, `background:image-set('http://localhost/x' 1x)`, `background:var(--external)`} {
		if _, ok := safePDFSVGStyle(css); ok {
			t.Fatalf("obfuscated CSS accepted: %q", css)
		}
	}
	good := `<svg xmlns="http://www.w3.org/2000/svg"><!--[if x]>evil<![endif]--><defs><linearGradient id="g"><stop offset="0"/></linearGradient></defs><rect fill="url(#g)"/><foreignObject><div xmlns="http://www.w3.org/1999/xhtml" style="display:flex;font-family:Arial"><span><p><b>B</b><i>I</i><strong>S</strong><em>E</em><br/>label &amp; 文本</p></span></div></foreignObject></svg>`
	got := sanitizeSVGMarkup(good)
	for _, want := range []string{"<foreignObject>", `<div xmlns="http://www.w3.org/1999/xhtml"`, "<span>", "label &amp; 文本", `fill="url(#g)"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("safe SVG/foreignObject lost %q: %s", want, got)
		}
	}
	if strings.Contains(got, "evil") || sanitizeSVGMarkup(got) != got {
		t.Fatalf("comments survived or sanitizer is not idempotent: %s", got)
	}
	raster := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pdfTestPNG(t))
	if got := sanitizeSVGMarkup(`<svg><image href="` + raster + `"/><use href="#node"/></svg>`); !strings.Contains(got, raster) || !strings.Contains(got, `href="#node"`) {
		t.Fatalf("safe references rejected: %s", got)
	}
}

func TestPDFCommandFiltersAuthToken(t *testing.T) {
	t.Setenv("LINGTOPO_AUTH_TOKEN", "must-not-leak")
	t.Setenv("LINGTOPO_PDF_TEST_VISIBLE", "visible")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := runPDFCommand(ctx, exe, pdfHelperArgs("environment", "")...)
	if err != nil || string(out) != "visible" {
		t.Fatalf("environment filtering failed: output=%q error=%v", out, err)
	}
}

func TestPDFProcessTreeDoesNotTerminateAfterReap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows job handles are not numeric Unix process group IDs")
	}
	// Simulate a stale process reference using a separate, live group. The
	// reaped flag must stop cleanup from signalling that group at all.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, pdfHelperArgs("sleep", "")...)
	tree, err := newPDFProcessTree(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.close()
	if err := tree.start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-done
	})
	reaper, ok := any(tree).(interface{ markReaped() })
	if !ok {
		t.Fatal("Unix process tree has no reaped guard")
	}
	reaper.markReaped()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := tree.terminate(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	select {
	case <-done:
		t.Fatal("cleanup signalled a group despite the reaped guard")
	case <-time.After(100 * time.Millisecond):
	}
}
