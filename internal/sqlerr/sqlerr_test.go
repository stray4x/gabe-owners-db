package sqlerr

import (
	"errors"
	"fmt"
	"testing"
)

func TestNew(t *testing.T) {
	err := New(UndefinedTable, 14, "relation %q does not exist", "users")
	if err.Code != "42P01" || err.Pos != 14 || err.Error() != `relation "users" does not exist` {
		t.Errorf("New = %+v", err)
	}
}

func TestWrapKeepsCause(t *testing.T) {
	cause := errors.New("disk on fire")
	err := Wrap(DataCorrupted, NoPos, cause)
	if !errors.Is(err, cause) || err.Error() != "disk on fire" {
		t.Errorf("Wrap = %+v", err)
	}
}

func TestFrom(t *testing.T) {
	if From(nil) != nil {
		t.Error("From(nil) is not nil")
	}
	orig := New(SyntaxError, 3, "x")
	if got := From(fmt.Errorf("context: %w", orig)); got != orig {
		t.Errorf("From of a wrapped *Error = %+v, want the original", got)
	}
	if got := From(errors.New("plain")); got.Code != InternalError || got.Pos != NoPos {
		t.Errorf("From of a plain error = %+v, want an internal error", got)
	}
}
