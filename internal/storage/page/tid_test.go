package page

import "testing"

func TestTIDString(t *testing.T) {
	if got := (TID{Page: 5, Slot: 17}).String(); got != "(5,17)" {
		t.Errorf("String = %q, want %q", got, "(5,17)")
	}
}
