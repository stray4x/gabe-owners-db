package types

import (
	"cmp"
	"fmt"
	"math"
	"strings"
)

// Compare returns -1, 0 or +1; both values must be non-NULL and of the same type, or it panics.
func Compare(a, b Value) int {
	if a.typ != b.typ || a.null || b.null {
		panic(fmt.Sprintf("types: cannot compare %s with %s", a.describe(), b.describe()))
	}
	switch a.typ {
	case Int, Bool:
		return cmp.Compare(a.i, b.i)
	case Float:
		return compareFloat(a.Float(), b.Float())
	case Text:
		return strings.Compare(a.s, b.s)
	}
	panic(fmt.Sprintf("types: cannot compare values of %s", a.typ))
}

// compareFloat orders floats as PostgreSQL does: NaN equals NaN and is above everything else.
func compareFloat(a, b float64) int {
	aNaN, bNaN := math.IsNaN(a), math.IsNaN(b)
	switch {
	case aNaN && bNaN:
		return 0
	case aNaN:
		return 1
	case bNaN:
		return -1
	}
	return cmp.Compare(a, b)
}
