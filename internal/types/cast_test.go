package types

import (
	"errors"
	"math"
	"testing"
)

func TestFloatToInt(t *testing.T) {
	tests := []struct {
		f          float64
		away, even string
	}{
		{2.5, "3", "2"},
		{3.5, "4", "4"},
		{-2.5, "-3", "-2"},
		{0.5, "1", "0"},
		{-0.5, "-1", "-0"},
		{2.4, "2", "2"},
		{-2.6, "-3", "-3"},
		{9.2233720368547748e18, "9223372036854774784", "9223372036854774784"},
		{-9223372036854775808, "-9223372036854775808", "-9223372036854775808"},
	}
	for _, tt := range tests {
		for _, c := range []struct {
			r    Rounding
			want string
		}{{HalfAwayFromZero, tt.away}, {HalfToEven, tt.even}} {
			v, err := Cast(NewFloat(tt.f), Int, c.r)
			want := c.want
			if want == "-0" {
				want = "0"
			}
			if err != nil || v.String() != want {
				t.Errorf("Cast(%v, INT, rounding %d) = %v, %v; want %s", tt.f, c.r, v, err, want)
			}
		}
	}
}

func TestFloatToIntOutOfRange(t *testing.T) {
	for _, f := range []float64{9223372036854775808, -9223372036854777856, 1e19, math.Inf(1), math.Inf(-1), math.NaN()} {
		_, err := Cast(NewFloat(f), Int, HalfAwayFromZero)
		if !errors.Is(err, ErrOutOfRange) || err.Error() != "INT out of range" {
			t.Errorf("Cast(%v, INT): err = %v, want INT out of range", f, err)
		}
	}
}

func TestCastToText(t *testing.T) {
	tests := []struct {
		v    Value
		want string
	}{
		{NewInt(42), "42"},
		{NewFloat(1.5), "1.5"},
		{NewFloat(1e20), "1e+20"},
		{NewBool(true), "true"},
		{NewBool(false), "false"},
		{NewText("x"), "x"},
	}
	for _, tt := range tests {
		v, err := Cast(tt.v, Text, HalfAwayFromZero)
		if err != nil || v.Type() != Text || v.Text() != tt.want {
			t.Errorf("Cast(%v, TEXT) = %q, %v; want %q", tt.v, v, err, tt.want)
		}
	}
}

func TestCastNullAndOthers(t *testing.T) {
	if v, err := Cast(Null(Float), Int, HalfToEven); err != nil || !v.IsNull() || v.Type() != Int {
		t.Errorf("Cast(NULL FLOAT, INT) = %v (%s), %v; want NULL INT", v, v.Type(), err)
	}
	if v, err := Cast(NewInt(3), Float, HalfAwayFromZero); err != nil || v.Float() != 3 {
		t.Errorf("Cast(3, FLOAT) = %v, %v", v, err)
	}
	if v, err := Cast(NewText(" 7 "), Int, HalfAwayFromZero); err != nil || v.Int() != 7 {
		t.Errorf("Cast(' 7 ', INT) = %v, %v", v, err)
	}
	if _, err := Cast(NewBool(true), Int, HalfAwayFromZero); err == nil {
		t.Error("Cast(true, INT): no error")
	}
}
