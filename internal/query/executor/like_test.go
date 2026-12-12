package executor

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
)

func TestLike(t *testing.T) {
	tests := []struct {
		s, pattern string
		want       bool
	}{
		{"", "", true},
		{"", "%", true},
		{"", "_", false},
		{"abc", "abc", true},
		{"abc", "ABC", false},
		{"abc", "a%", true},
		{"abc", "%c", true},
		{"abc", "%b%", true},
		{"abc", "a_c", true},
		{"abc", "a_", false},
		{"abc", "___", true},
		{"abc", "%%%", true},
		{"aXbYbZc", "a%b%c", true},
		{"aXbYbZ", "a%b%c", false},
		{"mississippi", "%iss%ppi", true},
		{"50%", "50\\%", true},
		{"500", "50\\%", false},
		{"a_b", "a\\_b", true},
		{"axb", "a\\_b", false},
		{"a\\b", "a\\\\b", true},
		{"ab", "a\\b", true},
		{"ї", "_", true},
		{"привіт", "п%т", true},
		{"привіт", "п____т", true},
		{"line1\nline2", "line1%", true},
	}
	for _, tt := range tests {
		toks, err := compileLike(tt.pattern)
		if err != nil {
			t.Errorf("compileLike(%q): %v", tt.pattern, err)
			continue
		}
		if got := likeMatch(tt.s, toks); got != tt.want {
			t.Errorf("%q LIKE %q = %v, want %v", tt.s, tt.pattern, got, tt.want)
		}
	}
}

func TestLikeTrailingEscape(t *testing.T) {
	_, err := compileLike("abc\\")
	var serr *sqlerr.Error
	if !errors.As(err, &serr) || serr.Code != sqlerr.InvalidEscapeSequence {
		t.Errorf("err = %v, want 22025", err)
	}
}

// likeRegexp translates a LIKE pattern to a regular expression, the trusted model for FuzzLike.
func likeRegexp(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString(`(?s)\A`)
	runes := []rune(pattern)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; r {
		case '\\':
			i++
			b.WriteString(regexp.QuoteMeta(string(runes[i])))
		case '%':
			b.WriteString(".*")
		case '_':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString(`\z`)
	return regexp.MustCompile(b.String())
}

// FuzzLike checks the matcher against Go's regexp package on random strings and patterns.
func FuzzLike(f *testing.F) {
	for _, seed := range [][2]string{{"aXbYbZc", "a%b%c"}, {"50%", "50\\%"}, {"привіт", "п%т"}, {"", "%"}, {"ab", "%_%_"}} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, s, pattern string) {
		if !utf8.ValidString(s) || !utf8.ValidString(pattern) {
			return
		}
		toks, err := compileLike(pattern)
		if err != nil {
			return
		}
		if got, want := likeMatch(s, toks), likeRegexp(pattern).MatchString(s); got != want {
			t.Fatalf("%q LIKE %q = %v, regexp says %v", s, pattern, got, want)
		}
	})
}
