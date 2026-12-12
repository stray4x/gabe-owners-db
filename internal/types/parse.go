package types

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Parse reads a value of type t from text the way PostgreSQL's input functions do; errors match ErrInvalidSyntax or ErrOutOfRange.
func Parse(t Type, s string) (Value, error) {
	switch t {
	case Text:
		return NewText(s), nil
	case Int:
		return parseInt(s)
	case Float:
		return parseFloat(s)
	case Bool:
		return parseBool(s)
	}
	return Value{}, fmt.Errorf("types: cannot parse values of %s", t)
}

// parseInt accepts what PostgreSQL 16+ does: a sign, decimal or 0x/0o/0b digits, and single underscores between digits.
func parseInt(s string) (Value, error) {
	digits := strings.TrimSpace(s)
	neg := strings.HasPrefix(digits, "-")
	if neg || strings.HasPrefix(digits, "+") {
		digits = digits[1:]
	}
	base := 10
	if len(digits) > 1 && digits[0] == '0' {
		switch digits[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 10 {
			digits = digits[2:]
		}
	}
	clean, ok := stripUnderscores(digits, base != 10)
	if !ok {
		return Value{}, invalidSyntax("invalid input syntax for type INT: %q", s)
	}
	u, err := strconv.ParseUint(clean, base, 64)
	switch {
	case errors.Is(err, strconv.ErrRange), !neg && u > math.MaxInt64, neg && u > 1<<63:
		return Value{}, outOfRange("value %q is out of range for type INT", s)
	case err != nil:
		return Value{}, invalidSyntax("invalid input syntax for type INT: %q", s)
	case neg:
		return NewInt(int64(-u)), nil
	}
	return NewInt(int64(u)), nil
}

// stripUnderscores removes underscores that stand between two digits; after a 0x, 0o or 0b prefix one may also come first.
func stripUnderscores(s string, afterPrefix bool) (string, bool) {
	if !strings.Contains(s, "_") {
		return s, true
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '_' {
			b = append(b, s[i])
			continue
		}
		afterDigit := i > 0 && s[i-1] != '_'
		beforeDigit := i+1 < len(s) && s[i+1] != '_'
		if !beforeDigit || !(afterDigit || (afterPrefix && i == 0)) {
			return "", false
		}
	}
	return string(b), true
}

// parseFloat accepts what C's strtod does, as PostgreSQL's float8in, but not Go's digit separators.
func parseFloat(s string) (Value, error) {
	trimmed := strings.TrimSpace(s)
	if strings.Contains(trimmed, "_") {
		return Value{}, invalidSyntax("invalid input syntax for type FLOAT: %q", s)
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if errors.Is(err, strconv.ErrRange) {
		return Value{}, outOfRange("%q is out of range for type FLOAT", s)
	}
	if err != nil {
		return Value{}, invalidSyntax("invalid input syntax for type FLOAT: %q", s)
	}
	// Go rounds a too-small number to zero without an error, PostgreSQL reports it.
	if v == 0 && hasNonZeroDigit(trimmed) {
		return Value{}, outOfRange("%q is out of range for type FLOAT", s)
	}
	return NewFloat(v), nil
}

// hasNonZeroDigit reports whether the mantissa of a decimal or hex number has a digit other than 0.
func hasNonZeroDigit(s string) bool {
	lower := strings.ToLower(s)
	hex := strings.HasPrefix(strings.TrimLeft(lower, "+-"), "0x")
	if hex {
		lower = strings.TrimLeft(lower, "+-")[2:]
	}
	for _, c := range lower {
		switch {
		case !hex && c == 'e', hex && c == 'p':
			return false
		case c >= '1' && c <= '9', hex && c >= 'a' && c <= 'f':
			return true
		}
	}
	return false
}

// parseBool accepts true/false, yes/no, on/off, 1/0 and any unambiguous prefix of the words, in any case.
func parseBool(s string) (Value, error) {
	in := strings.ToLower(strings.TrimSpace(s))
	switch {
	case in == "1":
		return NewBool(true), nil
	case in == "0":
		return NewBool(false), nil
	case in == "o":
	case isPrefix(in, "true"), isPrefix(in, "yes"), isPrefix(in, "on"):
		return NewBool(true), nil
	case isPrefix(in, "false"), isPrefix(in, "no"), isPrefix(in, "off"):
		return NewBool(false), nil
	}
	return Value{}, invalidSyntax("invalid input syntax for type BOOL: %q", s)
}

func isPrefix(in, word string) bool { return in != "" && strings.HasPrefix(word, in) }
