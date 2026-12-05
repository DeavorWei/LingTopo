package filter

import (
	"strings"
	"testing"
)

func TestKeywordMatcher(t *testing.T) {
	cases := []struct {
		name   string
		source string
		fields []string
		want   bool
	}{
		{"case insensitive", "^SW-", []string{"sw-core"}, true},
		{"local case override", "(?-i:^SW-)", []string{"sw-core", "SW-core"}, true},
		{"separate fields", "^SW-$", []string{"SW", "-"}, false},
		{"skip empty", "^$", []string{"", ""}, false},
		{"unicode", "核心", []string{"交换机核心"}, true},
		{"raw escapes", `^\D+$`, []string{"核心SW+&#"}, true},
		{"raw uppercase escape", `^\D+$`, []string{"123"}, false},
		{"raw not trim", "^ SW $", []string{" SW "}, true},
		{"raw leading space", " SW ", []string{"SW"}, false},
		{"raw URL characters", `^SW\+&#中文$`, []string{"sw+&#中文"}, true},
		{"local case rejects", "(?-i:^SW-)", []string{"sw-core"}, false},
		{"no tag joining", "^LAN PROD$", []string{"LAN", "PROD"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, err := CompileKeyword(KeywordModeRegex, tc.source)
			if err != nil {
				t.Fatal(err)
			}
			if got := m.MatchFields(tc.fields...); got != tc.want {
				t.Fatalf("MatchFields()=%v want %v", got, tc.want)
			}
		})
	}
}

func TestCompileKeywordValidation(t *testing.T) {
	for _, tc := range []struct {
		mode         KeywordMode
		source, kind string
	}{
		{KeywordMode("bad"), "x", "invalid_keyword_mode"},
		{KeywordModeRegex, "(", "invalid_regex"},
		{KeywordModeRegex, `(?=SW)`, "invalid_regex"},
		{KeywordModeRegex, `(a)\1`, "invalid_regex"},
		{KeywordMode("REGEX"), "", "invalid_keyword_mode"},
		{KeywordModeRegex, string([]byte{0xff}), "invalid_regex"},
		{KeywordModeRegex, strings.Repeat("中", 171), "keyword_too_long"},
	} {
		_, err := CompileKeyword(tc.mode, tc.source)
		if err == nil {
			t.Fatalf("CompileKeyword(%q) succeeded", tc.source)
		}
		kind, field, ok := ValidationKind(err)
		if !ok || kind != tc.kind || field == "" {
			t.Fatalf("ValidationKind()=(%q,%q,%v), want %q and field", kind, field, ok, tc.kind)
		}
	}
}

func TestKeywordUTF8ByteBoundary(t *testing.T) {
	for _, source := range []string{strings.Repeat("中", 170) + "ab", strings.Repeat("a", MaxKeywordBytes)} {
		if len(source) != MaxKeywordBytes {
			t.Fatal("invalid boundary fixture")
		}
		if _, err := CompileKeyword(KeywordModeRegex, source); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := CompileKeyword(KeywordModeText, strings.Repeat("中", 1000)); err != nil {
		t.Fatal("ordinary text unexpectedly capped:", err)
	}
}

func TestEmptyKeywordAndTextMode(t *testing.T) {
	m, err := CompileKeyword("", "")
	if err != nil || !m.MatchFields() {
		t.Fatalf("empty keyword should be inactive: matcher=%v err=%v", m, err)
	}
	m, err = CompileKeyword(KeywordModeText, "rack")
	if err != nil || !m.MatchFields("ServerRack") {
		t.Fatalf("case-insensitive text match failed: %v", err)
	}
}
