package parser

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// kind is the kind of a token.
type kind int

const (
	kEOF kind = iota
	kIdent
	kInt
	kFloat
	kString
	kSymbol
)

// token is one lexical unit; text is the folded name, the literal's content or the symbol.
type token struct {
	kind     kind
	text     string
	quoted   bool
	pos, end int
}

// Symbols of two characters are listed first so that "<=" wins over "<".
var symbols = []string{"<=", ">=", "<>", "!=", "(", ")", ",", ";", "*", ".", "=", "<", ">", "+", "-", "/", "%"}

// lex splits sql into tokens, ending with a kEOF token.
func lex(sql string) ([]token, error) {
	var toks []token
	i := 0
	for {
		i = skipSpaceAndComments(sql, i)
		if i >= len(sql) {
			return append(toks, token{kind: kEOF, pos: i, end: i}), nil
		}
		tok, err := lexToken(sql, i)
		if err != nil {
			return nil, err
		}
		toks = append(toks, tok)
		i = tok.end
	}
}

func skipSpaceAndComments(sql string, i int) int {
	for i < len(sql) {
		switch {
		case strings.IndexByte(" \t\n\r\f", sql[i]) >= 0:
			i++
		case strings.HasPrefix(sql[i:], "--"):
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
		default:
			return i
		}
	}
	return i
}

func lexToken(sql string, i int) (token, error) {
	r, _ := utf8.DecodeRuneInString(sql[i:])
	switch {
	case isIdentStart(r):
		end := identEnd(sql, i)
		return token{kind: kIdent, text: foldASCII(sql[i:end]), pos: i, end: end}, nil
	case r == '"':
		return lexQuoted(sql, i, '"', kIdent)
	case r == '\'':
		return lexQuoted(sql, i, '\'', kString)
	case isDigit(sql[i]) || (sql[i] == '.' && i+1 < len(sql) && isDigit(sql[i+1])):
		return lexNumber(sql, i)
	}
	for _, s := range symbols {
		if strings.HasPrefix(sql[i:], s) {
			return token{kind: kSymbol, text: s, pos: i, end: i + len(s)}, nil
		}
	}
	return token{}, syntaxError(i, "syntax error at or near %q", string(r))
}

// lexQuoted reads a quoted identifier or string, where a doubled quote stands for the quote itself.
func lexQuoted(sql string, i int, quote byte, k kind) (token, error) {
	var b strings.Builder
	j := i + 1
	for {
		if j >= len(sql) {
			if k == kString {
				return token{}, syntaxError(i, "unterminated quoted string at or near %q", sql[i:])
			}
			return token{}, syntaxError(i, "unterminated quoted identifier at or near %q", sql[i:])
		}
		if sql[j] == quote {
			if j+1 < len(sql) && sql[j+1] == quote {
				b.WriteByte(quote)
				j += 2
				continue
			}
			break
		}
		b.WriteByte(sql[j])
		j++
	}
	if k == kIdent && b.Len() == 0 {
		return token{}, syntaxError(i, "zero-length delimited identifier at or near %q", sql[i:j+1])
	}
	return token{kind: k, text: b.String(), quoted: k == kIdent, pos: i, end: j + 1}, nil
}

// lexNumber reads 12, 1.5, .5, 1e10 or 2.5E-3; a number glued to letters is an error, as in PostgreSQL.
func lexNumber(sql string, i int) (token, error) {
	j := digitsEnd(sql, i)
	k := kInt
	if j < len(sql) && sql[j] == '.' {
		k = kFloat
		j = digitsEnd(sql, j+1)
	}
	if j < len(sql) && (sql[j] == 'e' || sql[j] == 'E') {
		e := j + 1
		if e < len(sql) && (sql[e] == '+' || sql[e] == '-') {
			e++
		}
		if e < len(sql) && isDigit(sql[e]) {
			k = kFloat
			j = digitsEnd(sql, e)
		}
	}
	if j < len(sql) {
		if r, _ := utf8.DecodeRuneInString(sql[j:]); isIdentStart(r) {
			return token{}, syntaxError(i, "trailing junk after numeric literal at or near %q", sql[i:identEnd(sql, j)])
		}
	}
	return token{kind: k, text: sql[i:j], pos: i, end: j}, nil
}

func digitsEnd(sql string, i int) int {
	for i < len(sql) && isDigit(sql[i]) {
		i++
	}
	return i
}

func identEnd(sql string, i int) int {
	for i < len(sql) {
		r, size := utf8.DecodeRuneInString(sql[i:])
		if !isIdentStart(r) && !unicode.IsDigit(r) && r != '$' {
			break
		}
		i += size
	}
	return i
}

func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

// foldASCII lower-cases only A-Z, as PostgreSQL does for unquoted names.
func foldASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
