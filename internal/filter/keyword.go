// Package filter provides dependency-free keyword matching shared by project services.
package filter

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

type KeywordMode string

const (
	KeywordModeText  KeywordMode = "text"
	KeywordModeRegex KeywordMode = "regex"
	MaxKeywordBytes              = 512
)

// ValidationError identifies a client-correctable filter argument error.
type ValidationError struct {
	Kind  string
	Field string
	Err   error
}

func (e *ValidationError) Error() string {
	if e == nil || e.Err == nil {
		return "invalid keyword filter"
	}
	return e.Err.Error()
}

func (e *ValidationError) Unwrap() error { return e.Err }

func ValidationKind(err error) (kind, field string, ok bool) {
	var validation *ValidationError
	if !errors.As(err, &validation) {
		return "", "", false
	}
	return validation.Kind, validation.Field, true
}

// Matcher matches a source against one or more independent candidate fields.
type Matcher struct {
	mode   KeywordMode
	source string
	re     *regexp.Regexp
	folded string
}

// CompileKeyword validates mode and source then compiles a single reusable matcher.
// An empty source matches every row (no keyword constraint).
func CompileKeyword(mode KeywordMode, source string) (*Matcher, error) {
	if mode == "" {
		mode = KeywordModeText
	}
	if mode != KeywordModeText && mode != KeywordModeRegex {
		return nil, &ValidationError{Kind: "invalid_keyword_mode", Field: "keyword_mode", Err: fmt.Errorf("keyword_mode 仅支持 text 或 regex")}
	}
	if !utf8.ValidString(source) {
		return nil, &ValidationError{Kind: "invalid_regex", Field: "keyword", Err: fmt.Errorf("关键词必须是有效 UTF-8 文本")}
	}
	if mode == KeywordModeRegex && len(source) > MaxKeywordBytes {
		return nil, &ValidationError{Kind: "keyword_too_long", Field: "keyword", Err: fmt.Errorf("正则表达式最多 %d 个 UTF-8 字节", MaxKeywordBytes)}
	}
	m := &Matcher{mode: mode, source: source}
	if mode == KeywordModeRegex {
		if source == "" {
			return m, nil
		}
		re, err := regexp.Compile("(?i)" + source)
		if err != nil {
			return nil, &ValidationError{Kind: "invalid_regex", Field: "keyword", Err: fmt.Errorf("正则表达式有误：%w", err)}
		}
		m.re = re
	} else {
		m.folded = strings.ToLower(source)
	}
	return m, nil
}

// MatchFields returns true when the empty keyword is inactive or any non-empty field matches.
func (m *Matcher) MatchFields(fields ...string) bool {
	if m == nil || m.source == "" {
		return true
	}
	for _, field := range fields {
		if field == "" {
			continue
		}
		if m.mode == KeywordModeRegex {
			if m.re != nil && m.re.MatchString(field) {
				return true
			}
		} else if strings.Contains(strings.ToLower(field), m.folded) {
			return true
		}
	}
	return false
}
