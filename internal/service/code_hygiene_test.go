package service

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestNoInternalTaskCodesExposed enforces zero user-facing internal development task codes (e.g. C1, B6, F2, A5..A12)
// across frontend templates/scripts, README.md, and Go backend user-facing strings.
func TestNoInternalTaskCodesExposed(t *testing.T) {
	// Matches uppercase B..G + 1..99 or A + 5..99 not bounded by identifier/hex chars,
	// avoiding A01/B01 rack names (leading 0), #f8fafc colors, and lowercase keys.
	codeRe := regexp.MustCompile(`(?:^|[^#A-Za-z0-9_-])((?:[B-G][1-9]\d?|A(?:[5-9]|[1-9]\d)))(?:$|[^A-Za-z0-9_-])`)

	repoRoot := filepath.Clean(filepath.Join("..", ".."))

	// 1. Scan web/src/**/*.{vue,ts} and README.md
	var targets []string
	targets = append(targets, filepath.Join(repoRoot, "README.md"))
	webSrc := filepath.Join(repoRoot, "web", "src")
	if err := filepath.WalkDir(webSrc, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.HasSuffix(path, ".vue") || strings.HasSuffix(path, ".ts") {
			targets = append(targets, path)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk web/src failed: %v", err)
	}

	for _, fpath := range targets {
		data, err := os.ReadFile(fpath)
		if err != nil {
			t.Fatalf("read %s failed: %v", fpath, err)
		}
		rel, _ := filepath.Rel(repoRoot, fpath)
		lines := strings.Split(string(data), "\n")
		for idx, rawLine := range lines {
			trimmed := strings.TrimSpace(rawLine)
			if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "<!--") || strings.HasPrefix(trimmed, "*") {
				continue
			}
			// Strip inline // comments in TS/JS
			checkPart := rawLine
			if strings.HasSuffix(fpath, ".ts") {
				if cIdx := strings.Index(checkPart, "//"); cIdx >= 0 {
					checkPart = checkPart[:cIdx]
				}
			}
			if matches := codeRe.FindAllStringSubmatch(checkPart, -1); len(matches) > 0 {
				t.Errorf("exposed internal task code %q in %s:%d -> %s", matches[0][1], rel, idx+1, trimmed)
			}
		}
	}

	// 2. Scan Go user-facing string literals in internal/service (excluding tests & cell coordinates)
	svcDir := filepath.Join(repoRoot, "internal", "service")
	stringLitRe := regexp.MustCompile(`"([^"\\]*(?:\\.[^"\\]*)*)"`)
	cellRangeRe := regexp.MustCompile(`^[A-Z]+\d+(?::[A-Z]+\d+)?$`)
	if err := filepath.WalkDir(svcDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repoRoot, path)
		lines := strings.Split(string(data), "\n")
		for idx, rawLine := range lines {
			trimmed := strings.TrimSpace(rawLine)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			if cIdx := strings.Index(rawLine, "//"); cIdx >= 0 {
				rawLine = rawLine[:cIdx]
			}
			for _, sm := range stringLitRe.FindAllStringSubmatch(rawLine, -1) {
				lit := sm[1]
				if cellRangeRe.MatchString(lit) {
					continue
				}
				// Only inspect strings containing non-ASCII user-facing text or explicit parenthesized codes
				if strings.Contains(lit, "(") || hasNonASCII(lit) {
					if matches := codeRe.FindAllStringSubmatch(lit, -1); len(matches) > 0 {
						t.Errorf("exposed internal task code %q in Go string %s:%d -> %q", matches[0][1], rel, idx+1, lit)
					}
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("walk internal/service failed: %v", err)
	}
}

func hasNonASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return true
		}
	}
	return false
}
