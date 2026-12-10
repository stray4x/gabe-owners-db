package types

import (
	"math"
	"strconv"
	"strings"
)

// String returns v in PostgreSQL's text output format, or "NULL" for a NULL.
func (v Value) String() string {
	if v.null {
		return "NULL"
	}
	switch v.typ {
	case Int:
		return strconv.FormatInt(v.i, 10)
	case Float:
		return formatFloat(v.Float())
	case Text:
		return v.s
	case Bool:
		if v.i != 0 {
			return "t"
		}
		return "f"
	}
	return v.describe()
}

// formatFloat prints the shortest exact digits, in exponent form when the exponent is below -4 or above 14, like float8out.
func formatFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	sci := strconv.FormatFloat(f, 'e', -1, 64)
	exp, err := strconv.Atoi(sci[strings.IndexByte(sci, 'e')+1:])
	if err == nil && (exp < -4 || exp >= 15) {
		return sci
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}
