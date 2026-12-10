// Package types defines the column types and the values the database works with.
package types

import (
	"fmt"
	"math"
)

// Type is a column type; its number is the PostgreSQL type OID, used later by the wire protocol.
type Type uint32

const (
	Bool  Type = 16  // PostgreSQL bool
	Int   Type = 20  // PostgreSQL int8 (bigint)
	Text  Type = 25  // PostgreSQL text
	Float Type = 701 // PostgreSQL float8 (double precision)
)

// Valid reports whether t is one of the supported types.
func (t Type) Valid() bool {
	switch t {
	case Bool, Int, Text, Float:
		return true
	}
	return false
}

// String returns the SQL name of the type.
func (t Type) String() string {
	switch t {
	case Bool:
		return "BOOL"
	case Int:
		return "INT"
	case Text:
		return "TEXT"
	case Float:
		return "FLOAT"
	}
	return fmt.Sprintf("type(%d)", uint32(t))
}

// Value is one SQL value of a known type, possibly NULL; it is small and copied by value.
type Value struct {
	typ  Type
	null bool
	i    int64  // Int, the bits of a Float, or 0/1 for Bool
	s    string // Text
}

// NewInt returns an INT value.
func NewInt(v int64) Value { return Value{typ: Int, i: v} }

// NewFloat returns a FLOAT value.
func NewFloat(v float64) Value { return Value{typ: Float, i: int64(math.Float64bits(v))} }

// NewText returns a TEXT value.
func NewText(v string) Value { return Value{typ: Text, s: v} }

// NewBool returns a BOOL value.
func NewBool(v bool) Value {
	if v {
		return Value{typ: Bool, i: 1}
	}
	return Value{typ: Bool}
}

// Null returns the NULL of type t.
func Null(t Type) Value { return Value{typ: t, null: true} }

// Type returns the type of v.
func (v Value) Type() Type { return v.typ }

// IsNull reports whether v is NULL.
func (v Value) IsNull() bool { return v.null }

// Int returns the value of a non-NULL INT; it panics on any other value.
func (v Value) Int() int64 {
	v.mustBe(Int)
	return v.i
}

// Float returns the value of a non-NULL FLOAT; it panics on any other value.
func (v Value) Float() float64 {
	v.mustBe(Float)
	return math.Float64frombits(uint64(v.i))
}

// Text returns the value of a non-NULL TEXT; it panics on any other value.
func (v Value) Text() string {
	v.mustBe(Text)
	return v.s
}

// Bool returns the value of a non-NULL BOOL; it panics on any other value.
func (v Value) Bool() bool {
	v.mustBe(Bool)
	return v.i != 0
}

func (v Value) mustBe(t Type) {
	if v.typ != t || v.null {
		panic(fmt.Sprintf("types: %s used as non-NULL %s", v.describe(), t))
	}
}

// describe names v for error messages, such as "NULL INT" or "TEXT".
func (v Value) describe() string {
	if v.null {
		return "NULL " + v.typ.String()
	}
	return v.typ.String()
}
