package types

import (
	"math"
	"strconv"
	"testing"
)

func TestTypes(t *testing.T) {
	tests := []struct {
		typ  Type
		oid  uint32
		name string
	}{
		{Bool, 16, "BOOL"},
		{Int, 20, "INT"},
		{Text, 25, "TEXT"},
		{Float, 701, "FLOAT"},
	}
	for _, tt := range tests {
		if uint32(tt.typ) != tt.oid || tt.typ.String() != tt.name || !tt.typ.Valid() {
			t.Errorf("%s: oid %d, valid %v; want oid %d", tt.typ, uint32(tt.typ), tt.typ.Valid(), tt.oid)
		}
	}
	if Type(0).Valid() || Type(23).Valid() {
		t.Error("unsupported type reported as valid")
	}
	if got := Type(23).String(); got != "type(23)" {
		t.Errorf("String of unsupported type = %q", got)
	}
}

func TestValues(t *testing.T) {
	if v := NewInt(-42); v.Type() != Int || v.IsNull() || v.Int() != -42 {
		t.Errorf("NewInt(-42) = %v", v)
	}
	if v := NewFloat(1.5); v.Type() != Float || v.Float() != 1.5 {
		t.Errorf("NewFloat(1.5) = %v", v)
	}
	if v := NewText("Ann"); v.Type() != Text || v.Text() != "Ann" {
		t.Errorf("NewText(Ann) = %v", v)
	}
	if v := NewBool(true); v.Type() != Bool || !v.Bool() {
		t.Errorf("NewBool(true) = %v", v)
	}
	if v := NewBool(false); v.Bool() {
		t.Errorf("NewBool(false) = %v", v)
	}
	if v := Null(Text); v.Type() != Text || !v.IsNull() {
		t.Errorf("Null(Text) = %v", v)
	}
	if v := NewFloat(math.Copysign(0, -1)); !math.Signbit(v.Float()) {
		t.Error("NewFloat lost the sign of -0")
	}
}

func mustPanic(t *testing.T, what string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s: no panic", what)
		}
	}()
	f()
}

func TestAccessorsPanicOnWrongValue(t *testing.T) {
	mustPanic(t, "Int of a TEXT", func() { NewText("1").Int() })
	mustPanic(t, "Int of a NULL INT", func() { Null(Int).Int() })
	mustPanic(t, "Bool of an INT", func() { NewInt(1).Bool() })
}

func TestCompare(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	tests := []struct {
		a, b Value
		want int
	}{
		{NewInt(1), NewInt(2), -1},
		{NewInt(5), NewInt(5), 0},
		{NewInt(math.MaxInt64), NewInt(math.MinInt64), 1},
		{NewFloat(1.5), NewFloat(2), -1},
		{NewFloat(0), NewFloat(math.Copysign(0, -1)), 0},
		{NewFloat(-inf), NewFloat(inf), -1},
		{NewFloat(nan), NewFloat(inf), 1},
		{NewFloat(inf), NewFloat(nan), -1},
		{NewFloat(nan), NewFloat(nan), 0},
		{NewText("B"), NewText("a"), -1},
		{NewText(""), NewText("a"), -1},
		{NewText("ab"), NewText("a"), 1},
		{NewText("é"), NewText("z"), 1},
		{NewBool(false), NewBool(true), -1},
		{NewBool(true), NewBool(true), 0},
	}
	for _, tt := range tests {
		if got := Compare(tt.a, tt.b); got != tt.want {
			t.Errorf("Compare(%v, %v) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestComparePanics(t *testing.T) {
	mustPanic(t, "INT with FLOAT", func() { Compare(NewInt(1), NewFloat(1)) })
	mustPanic(t, "NULL with INT", func() { Compare(Null(Int), NewInt(1)) })
	mustPanic(t, "INT with NULL", func() { Compare(NewInt(1), Null(Int)) })
}

func TestString(t *testing.T) {
	// Go adds constants exactly, so 0.1 + 0.2 must be computed at run time to see the float rounding.
	tenth, fifth := 0.1, 0.2
	tests := []struct {
		v    Value
		want string
	}{
		{NewInt(42), "42"},
		{NewInt(-9223372036854775808), "-9223372036854775808"},
		{NewBool(true), "t"},
		{NewBool(false), "f"},
		{NewText("hello world"), "hello world"},
		{NewText(""), ""},
		{Null(Int), "NULL"},
		{NewFloat(1.5), "1.5"},
		{NewFloat(100), "100"},
		{NewFloat(0.1), "0.1"},
		{NewFloat(tenth + fifth), "0.30000000000000004"},
		{NewFloat(123456789012), "123456789012"},
		{NewFloat(123456789012345), "123456789012345"},
		{NewFloat(1e15), "1e+15"},
		{NewFloat(1.5e300), "1.5e+300"},
		{NewFloat(0.0001), "0.0001"},
		{NewFloat(0.00001), "1e-05"},
		{NewFloat(-2.5e-7), "-2.5e-07"},
		{NewFloat(0), "0"},
		{NewFloat(math.Copysign(0, -1)), "-0"},
		{NewFloat(math.NaN()), "NaN"},
		{NewFloat(math.Inf(1)), "Infinity"},
		{NewFloat(math.Inf(-1)), "-Infinity"},
	}
	for _, tt := range tests {
		if got := tt.v.String(); got != tt.want {
			t.Errorf("String() = %q, want %q", got, tt.want)
		}
	}
}

// FuzzFloat checks that printing keeps every float exact and that the float order is consistent.
func FuzzFloat(f *testing.F) {
	for _, seed := range [][2]float64{{1.5, 2}, {1e15, 1e-5}, {math.NaN(), 0}, {math.Inf(-1), math.Copysign(0, -1)}} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, a, b float64) {
		s := NewFloat(a).String()
		if !math.IsNaN(a) && !math.IsInf(a, 0) {
			back, err := strconv.ParseFloat(s, 64)
			if err != nil || back != a {
				t.Fatalf("%v printed as %q, which parses back as %v (%v)", a, s, back, err)
			}
		}
		ab, ba := Compare(NewFloat(a), NewFloat(b)), Compare(NewFloat(b), NewFloat(a))
		if ab != -ba {
			t.Fatalf("Compare(%v, %v) = %d but Compare(%v, %v) = %d", a, b, ab, b, a, ba)
		}
	})
}
