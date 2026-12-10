package types

import (
	"fmt"
	"strconv"
	"strings"
)

// Parse reads a value of type t from the text String prints; it is not yet as strict as PostgreSQL's input functions.
func Parse(t Type, s string) (Value, error) {
	switch t {
	case Text:
		return NewText(s), nil
	case Int:
		v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil {
			return Value{}, invalidInput(t, s)
		}
		return NewInt(v), nil
	case Float:
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return Value{}, invalidInput(t, s)
		}
		return NewFloat(v), nil
	case Bool:
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "t", "true", "y", "yes", "on", "1":
			return NewBool(true), nil
		case "f", "false", "n", "no", "off", "0":
			return NewBool(false), nil
		}
		return Value{}, invalidInput(t, s)
	}
	return Value{}, fmt.Errorf("types: cannot parse values of %s", t)
}

func invalidInput(t Type, s string) error {
	return fmt.Errorf("invalid input syntax for type %s: %q", t, s)
}
