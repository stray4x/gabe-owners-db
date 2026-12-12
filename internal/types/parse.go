package types

import (
	"errors"
	"fmt"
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

func parseInt(s string) (Value, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if errors.Is(err, strconv.ErrRange) {
		return Value{}, outOfRange("value %q is out of range for type INT", s)
	}
	if err != nil {
		return Value{}, invalidSyntax("invalid input syntax for type INT: %q", s)
	}
	return NewInt(v), nil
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
