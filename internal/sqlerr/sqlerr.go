// Package sqlerr defines the error type every SQL-facing layer returns: a message with a PostgreSQL SQLSTATE code.
package sqlerr

import (
	"errors"
	"fmt"

	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Code is a five-character SQLSTATE code, as listed in PostgreSQL's errcodes.txt.
type Code string

// The codes used so far.
const (
	FeatureNotSupported       Code = "0A000"
	NumericValueOutOfRange    Code = "22003"
	DivisionByZero            Code = "22012"
	InvalidEscapeSequence     Code = "22025"
	InvalidTextRepresentation Code = "22P02"
	NotNullViolation          Code = "23502"
	InsufficientPrivilege     Code = "42501"
	SyntaxError               Code = "42601"
	NameTooLong               Code = "42622"
	DuplicateColumn           Code = "42701"
	UndefinedColumn           Code = "42703"
	UndefinedObject           Code = "42704"
	DatatypeMismatch          Code = "42804"
	UndefinedFunction         Code = "42883"
	UndefinedTable            Code = "42P01"
	DuplicateTable            Code = "42P07"
	InvalidTableDefinition    Code = "42P16"
	ProgramLimitExceeded      Code = "54000"
	StatementTooComplex       Code = "54001"
	InternalError             Code = "XX000"
	DataCorrupted             Code = "XX001"
)

// NoPos marks an error that is not tied to a place in the SQL text.
const NoPos = -1

// Error is an error with its SQLSTATE code and the byte offset in the SQL text it refers to.
type Error struct {
	Code Code
	Msg  string
	Pos  int
	Err  error
}

func (e *Error) Error() string { return e.Msg }

func (e *Error) Unwrap() error { return e.Err }

// New returns an error with code at byte offset pos (or NoPos).
func New(code Code, pos int, format string, args ...any) *Error {
	return &Error{Code: code, Pos: pos, Msg: fmt.Sprintf(format, args...)}
}

// Wrap returns an error with code that keeps err as its cause.
func Wrap(code Code, pos int, err error) *Error {
	return &Error{Code: code, Pos: pos, Msg: err.Error(), Err: err}
}

// FromValue gives an error of Parse or Cast its SQLSTATE: 22003 when out of range, 22P02 for bad input, other errors unchanged.
func FromValue(err error, pos int) error {
	switch {
	case errors.Is(err, types.ErrOutOfRange):
		return &Error{Code: NumericValueOutOfRange, Pos: pos, Msg: err.Error(), Err: err}
	case errors.Is(err, types.ErrInvalidSyntax):
		return &Error{Code: InvalidTextRepresentation, Pos: pos, Msg: err.Error(), Err: err}
	}
	return err
}

// From returns err as an *Error, turning any other error into an internal error.
func From(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Wrap(InternalError, NoPos, err)
}
