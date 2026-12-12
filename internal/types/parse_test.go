package types

import (
	"errors"
	"math"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		typ  Type
		in   string
		want Value
	}{
		{Int, "42", NewInt(42)},
		{Int, " -7 ", NewInt(-7)},
		{Int, "9223372036854775807", NewInt(math.MaxInt64)},
		{Float, "1.5", NewFloat(1.5)},
		{Float, "1e+15", NewFloat(1e15)},
		{Float, "NaN", NewFloat(math.NaN())},
		{Float, "Infinity", NewFloat(math.Inf(1))},
		{Float, "-Infinity", NewFloat(math.Inf(-1))},
		{Bool, "t", NewBool(true)},
		{Bool, "TRUE", NewBool(true)},
		{Bool, "yes", NewBool(true)},
		{Bool, "on", NewBool(true)},
		{Bool, "f", NewBool(false)},
		{Bool, "0", NewBool(false)},
		{Text, " keeps spaces ", NewText(" keeps spaces ")},
	}
	for _, tt := range tests {
		got, err := Parse(tt.typ, tt.in)
		if err != nil {
			t.Errorf("Parse(%s, %q): %v", tt.typ, tt.in, err)
			continue
		}
		if got.Type() != tt.want.Type() || Compare(got, tt.want) != 0 {
			t.Errorf("Parse(%s, %q) = %v, want %v", tt.typ, tt.in, got, tt.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		typ Type
		in  string
	}{
		{Int, "1.5"},
		{Int, "9223372036854775808"},
		{Int, ""},
		{Float, "abc"},
		{Float, "1e400"},
		{Bool, "maybe"},
		{Type(23), "1"},
	}
	for _, tt := range tests {
		if v, err := Parse(tt.typ, tt.in); err == nil {
			t.Errorf("Parse(%s, %q) = %v, want an error", tt.typ, tt.in, v)
		}
	}
}

func TestParseReadsWhatStringPrints(t *testing.T) {
	values := []Value{
		NewInt(math.MinInt64), NewFloat(0.1), NewFloat(1e-300), NewFloat(math.Inf(-1)),
		NewText("Ann"), NewBool(true), NewBool(false),
	}
	for _, v := range values {
		got, err := Parse(v.Type(), v.String())
		if err != nil || Compare(got, v) != 0 {
			t.Errorf("Parse(%s, %q) = %v, %v; want %v", v.Type(), v.String(), got, err, v)
		}
	}
}

func TestParseLikePostgres(t *testing.T) {
	valid := []struct {
		typ  Type
		in   string
		want string
	}{
		{Float, "0x1p-2", "0.25"},
		{Float, "4.9e-324", "5e-324"},
		{Float, " -inf ", "-Infinity"},
		{Float, "0e-400", "0"},
		{Bool, "tr", "t"},
		{Bool, "FA", "f"},
		{Bool, "y", "t"},
		{Bool, "n", "f"},
		{Bool, "of", "f"},
		{Bool, "on", "t"},
		{Bool, " 1 ", "t"},
	}
	for _, tt := range valid {
		v, err := Parse(tt.typ, tt.in)
		if err != nil || v.String() != tt.want {
			t.Errorf("Parse(%s, %q) = %v, %v; want %s", tt.typ, tt.in, v, err, tt.want)
		}
	}
	invalid := []struct {
		typ  Type
		in   string
		kind error
	}{
		{Float, "1_000", ErrInvalidSyntax},
		{Float, "1e-400", ErrOutOfRange},
		{Float, "1e400", ErrOutOfRange},
		{Float, "0x1p-2000", ErrOutOfRange},
		{Int, "9223372036854775808", ErrOutOfRange},
		{Int, "1__000", ErrInvalidSyntax},
		{Int, "_1", ErrInvalidSyntax},
		{Int, "1_", ErrInvalidSyntax},
		{Int, "0x", ErrInvalidSyntax},
		{Int, "0x1G", ErrInvalidSyntax},
		{Int, "- 1", ErrInvalidSyntax},
		{Int, "0x8000000000000000", ErrOutOfRange},
		{Int, "-9223372036854775809", ErrOutOfRange},
		{Int, "abc", ErrInvalidSyntax},
		{Bool, "o", ErrInvalidSyntax},
		{Bool, "", ErrInvalidSyntax},
		{Bool, "truee", ErrInvalidSyntax},
		{Bool, "10", ErrInvalidSyntax},
	}
	for _, tt := range invalid {
		if _, err := Parse(tt.typ, tt.in); !errors.Is(err, tt.kind) {
			t.Errorf("Parse(%s, %q): err = %v, want %v", tt.typ, tt.in, err, tt.kind)
		}
	}
}

func TestParseIntLikePostgres16(t *testing.T) {
	tests := map[string]int64{
		"1_000":                 1000,
		"1_000_000":             1000000,
		"007":                   7,
		"0x10":                  16,
		"0X1f":                  31,
		"0x_1F":                 31,
		"-0x10":                 -16,
		"0o17":                  15,
		"0b101":                 5,
		"0b_1_0_1":              5,
		"-9223372036854775808":  math.MinInt64,
		"0x7FFF_FFFF_FFFF_FFFF": math.MaxInt64,
		"-0x8000000000000000":   math.MinInt64,
		" +42 ":                 42,
	}
	for in, want := range tests {
		v, err := Parse(Int, in)
		if err != nil || v.Int() != want {
			t.Errorf("Parse(INT, %q) = %v, %v; want %d", in, v, err, want)
		}
	}
}
