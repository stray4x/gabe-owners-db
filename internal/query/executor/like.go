package executor

import "github.com/stray4x/gabe-owners-db/internal/sqlerr"

// likeToken is one piece of a compiled LIKE pattern: any run of characters, any one character, or a literal.
type likeToken struct {
	kind byte // '%', '_' or 'c'
	r    rune
}

// compileLike splits a pattern into tokens; a backslash makes the next character literal, as in PostgreSQL.
func compileLike(pattern string) ([]likeToken, error) {
	var toks []likeToken
	runes := []rune(pattern)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; r {
		case '\\':
			i++
			if i == len(runes) {
				return nil, sqlerr.New(sqlerr.InvalidEscapeSequence, sqlerr.NoPos, "LIKE pattern must not end with escape character")
			}
			toks = append(toks, likeToken{kind: 'c', r: runes[i]})
		case '%':
			if len(toks) == 0 || toks[len(toks)-1].kind != '%' {
				toks = append(toks, likeToken{kind: '%'})
			}
		case '_':
			toks = append(toks, likeToken{kind: '_'})
		default:
			toks = append(toks, likeToken{kind: 'c', r: r})
		}
	}
	return toks, nil
}

// likeMatch reports whether s matches the pattern, character by character and case-sensitively.
func likeMatch(s string, toks []likeToken) bool {
	str := []rune(s)
	si, ti := 0, 0
	// After a mismatch, go back to the last % and let it swallow one more character.
	star, resume := -1, 0
	for si < len(str) {
		switch {
		case ti < len(toks) && (toks[ti].kind == '_' || (toks[ti].kind == 'c' && toks[ti].r == str[si])):
			si++
			ti++
		case ti < len(toks) && toks[ti].kind == '%':
			star, resume = ti, si
			ti++
		case star >= 0:
			resume++
			si, ti = resume, star+1
		default:
			return false
		}
	}
	for ti < len(toks) && toks[ti].kind == '%' {
		ti++
	}
	return ti == len(toks)
}
