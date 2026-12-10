package types

import (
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
