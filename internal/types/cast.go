package types

import (
	"errors"
	"fmt"
	"math"
)

// Errors of Parse and Cast; the SQL layers turn them into SQLSTATE 22P02 and 22003.
var (
	ErrInvalidSyntax = errors.New("invalid input syntax")
	ErrOutOfRange    = errors.New("value out of range")
)

// kindError has a PostgreSQL-style message and matches ErrInvalidSyntax or ErrOutOfRange through errors.Is.
type kindError struct {
	kind error
	msg  string
}

func (e *kindError) Error() string { return e.msg }
func (e *kindError) Unwrap() error { return e.kind }

func outOfRange(format string, args ...any) error {
	return &kindError{kind: ErrOutOfRange, msg: fmt.Sprintf(format, args...)}
}

func invalidSyntax(format string, args ...any) error {
	return &kindError{kind: ErrInvalidSyntax, msg: fmt.Sprintf(format, args...)}
}

// Rounding says how a FLOAT becomes an INT.
type Rounding int

const (
	// HalfAwayFromZero is how PostgreSQL rounds a numeric, such as the literal 2.5: 2.5 → 3, -2.5 → -3.
	HalfAwayFromZero Rounding = iota
	// HalfToEven is how PostgreSQL rounds a float8 value: 2.5 → 2, 3.5 → 4.
	HalfToEven
)

// Cast converts v to type t the way PostgreSQL's casts do; NULL stays NULL.
func Cast(v Value, t Type, r Rounding) (Value, error) {
	switch {
	case v.typ == t:
		return v, nil
	case v.null:
		return Null(t), nil
	case t == Text:
		return NewText(v.textForm()), nil
	case v.typ == Text:
		return Parse(t, v.s)
	case v.typ == Int && t == Float:
		return NewFloat(float64(v.i)), nil
	case v.typ == Float && t == Int:
		n, err := floatToInt(v.Float(), r)
		return NewInt(n), err
	}
	return Value{}, fmt.Errorf("types: cannot cast %s to %s", v.typ, t)
}

// textForm is the value as text when cast to TEXT; unlike String, BOOL becomes "true" or "false", as in PostgreSQL.
func (v Value) textForm() string {
	if v.typ == Bool {
		if v.i != 0 {
			return "true"
		}
		return "false"
	}
	return v.String()
}

// floatToInt rounds f and fails if the result does not fit in INT or f is NaN.
func floatToInt(f float64, r Rounding) (int64, error) {
	if r == HalfToEven {
		f = math.RoundToEven(f)
	} else {
		f = math.Round(f)
	}
	// 2^63 is exactly representable as a float, and the valid range is [-2^63, 2^63); NaN fails both tests.
	if !(f >= -9223372036854775808.0 && f < 9223372036854775808.0) {
		return 0, outOfRange("INT out of range")
	}
	return int64(f), nil
}
