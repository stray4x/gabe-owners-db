package sqlerr

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/types"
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

func TestFromValue(t *testing.T) {
	_, rangeErr := types.Parse(types.Int, "99999999999999999999")
	_, syntaxErr := types.Parse(types.Int, "abc")
	other := errors.New("something else")
	tests := []struct {
		err  error
		code Code
	}{
		{rangeErr, NumericValueOutOfRange},
		{syntaxErr, InvalidTextRepresentation},
	}
	for _, tt := range tests {
		var serr *Error
		if got := FromValue(tt.err, 7); !errors.As(got, &serr) || serr.Code != tt.code || serr.Pos != 7 || !errors.Is(got, tt.err) {
			t.Errorf("FromValue(%v) = %v, want code %s at 7 wrapping the cause", tt.err, got, tt.code)
		}
	}
	if got := FromValue(other, 7); got != other {
		t.Errorf("FromValue of an unrelated error = %v, want it unchanged", got)
	}
}
