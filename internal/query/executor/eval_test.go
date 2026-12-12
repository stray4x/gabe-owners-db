package executor

import (
	"errors"
	"math"
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/query/analyzer"
	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

func c(v types.Value) analyzer.Expr { return &analyzer.ConstExpr{Value: v} }

func i64(n int64) analyzer.Expr    { return c(types.NewInt(n)) }
func f64(f float64) analyzer.Expr  { return c(types.NewFloat(f)) }
func boolean(b bool) analyzer.Expr { return c(types.NewBool(b)) }
func null(t types.Type) analyzer.Expr {
	return c(types.Null(t))
}

func bin(op string, l, r analyzer.Expr, t types.Type) analyzer.Expr {
	return &analyzer.BinaryExpr{Op: op, Left: l, Right: r, T: t}
}

func TestIntArithmetic(t *testing.T) {
	tests := []struct {
		op   string
		a, b int64
		want string
		code sqlerr.Code
	}{
		{"+", 2, 3, "5", ""},
		{"-", 2, 3, "-1", ""},
		{"*", -4, 3, "-12", ""},
		{"/", 7, 2, "3", ""},
		{"/", -7, 2, "-3", ""},
		{"%", -7, 3, "-1", ""},
		{"%", 7, -3, "1", ""},
		{"%", math.MinInt64, -1, "0", ""},
		{"+", math.MaxInt64, 1, "", sqlerr.NumericValueOutOfRange},
		{"-", math.MinInt64, 1, "", sqlerr.NumericValueOutOfRange},
		{"-", 0, math.MinInt64, "", sqlerr.NumericValueOutOfRange},
		{"-", -1, math.MaxInt64, "-9223372036854775808", ""},
		{"*", math.MaxInt64, 2, "", sqlerr.NumericValueOutOfRange},
		{"*", -1, math.MinInt64, "", sqlerr.NumericValueOutOfRange},
		{"*", math.MinInt64, -1, "", sqlerr.NumericValueOutOfRange},
		{"/", math.MinInt64, -1, "", sqlerr.NumericValueOutOfRange},
		{"/", 1, 0, "", sqlerr.DivisionByZero},
		{"%", 1, 0, "", sqlerr.DivisionByZero},
	}
	for _, tt := range tests {
		check(t, bin(tt.op, i64(tt.a), i64(tt.b), types.Int), tt.want, tt.code)
	}
}

func TestFloatArithmetic(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	tests := []struct {
		op   string
		a, b float64
		want string
		code sqlerr.Code
	}{
		{"*", 1.5, 2, "3", ""},
		{"/", 1, 4, "0.25", ""},
		{"/", 1, 0, "", sqlerr.DivisionByZero},
		{"/", nan, 0, "NaN", ""},
		{"*", 1e308, 10, "", sqlerr.NumericValueOutOfRange},
		{"*", 1e-308, 1e-308, "", sqlerr.NumericValueOutOfRange},
		{"/", 1e-308, 1e308, "", sqlerr.NumericValueOutOfRange},
		{"+", inf, 1, "Infinity", ""},
		{"/", 1, inf, "0", ""},
		{"-", inf, inf, "NaN", ""},
	}
	for _, tt := range tests {
		check(t, bin(tt.op, f64(tt.a), f64(tt.b), types.Float), tt.want, tt.code)
	}
}

func TestUnaryMinus(t *testing.T) {
	check(t, &analyzer.UnaryExpr{Op: "-", Expr: i64(5), T: types.Int}, "-5", "")
	check(t, &analyzer.UnaryExpr{Op: "-", Expr: i64(math.MinInt64), T: types.Int}, "", sqlerr.NumericValueOutOfRange)
	check(t, &analyzer.UnaryExpr{Op: "-", Expr: f64(2.5), T: types.Float}, "-2.5", "")
	check(t, &analyzer.UnaryExpr{Op: "-", Expr: null(types.Int), T: types.Int}, "NULL", "")
}

func TestNullPropagation(t *testing.T) {
	check(t, bin("+", i64(1), null(types.Int), types.Int), "NULL", "")
	check(t, bin("=", null(types.Text), null(types.Text), types.Bool), "NULL", "")
	check(t, bin("<", f64(1), null(types.Float), types.Bool), "NULL", "")
}

func TestComparisons(t *testing.T) {
	nan := math.NaN()
	check(t, bin("=", f64(nan), f64(nan), types.Bool), "t", "")
	check(t, bin(">", f64(nan), f64(math.Inf(1)), types.Bool), "t", "")
	check(t, bin("<", c(types.NewText("B")), c(types.NewText("a")), types.Bool), "t", "")
	check(t, bin("<>", i64(1), i64(1), types.Bool), "f", "")
	check(t, bin(">=", i64(2), i64(1), types.Bool), "t", "")
	check(t, bin("<=", boolean(false), boolean(true), types.Bool), "t", "")
}

// TestThreeValuedLogic checks the full truth tables of AND, OR and NOT with NULL.
func TestThreeValuedLogic(t *testing.T) {
	vals := map[string]analyzer.Expr{"t": boolean(true), "f": boolean(false), "NULL": null(types.Bool)}
	and := map[[2]string]string{
		{"t", "t"}: "t", {"t", "f"}: "f", {"t", "NULL"}: "NULL",
		{"f", "t"}: "f", {"f", "f"}: "f", {"f", "NULL"}: "f",
		{"NULL", "t"}: "NULL", {"NULL", "f"}: "f", {"NULL", "NULL"}: "NULL",
	}
	or := map[[2]string]string{
		{"t", "t"}: "t", {"t", "f"}: "t", {"t", "NULL"}: "t",
		{"f", "t"}: "t", {"f", "f"}: "f", {"f", "NULL"}: "NULL",
		{"NULL", "t"}: "t", {"NULL", "f"}: "NULL", {"NULL", "NULL"}: "NULL",
	}
	for in, want := range and {
		check(t, bin("AND", vals[in[0]], vals[in[1]], types.Bool), want, "")
	}
	for in, want := range or {
		check(t, bin("OR", vals[in[0]], vals[in[1]], types.Bool), want, "")
	}
	for in, want := range map[string]string{"t": "f", "f": "t", "NULL": "NULL"} {
		check(t, &analyzer.UnaryExpr{Op: "NOT", Expr: vals[in], T: types.Bool}, want, "")
	}
}

func TestShortCircuit(t *testing.T) {
	boom := bin("=", bin("/", i64(1), i64(0), types.Int), i64(1), types.Bool)
	check(t, bin("AND", boolean(false), boom, types.Bool), "f", "")
	check(t, bin("OR", boolean(true), boom, types.Bool), "t", "")
	check(t, bin("AND", boolean(true), boom, types.Bool), "", sqlerr.DivisionByZero)
}

func TestIsNullAndCast(t *testing.T) {
	check(t, &analyzer.IsNullExpr{Expr: null(types.Int)}, "t", "")
	check(t, &analyzer.IsNullExpr{Expr: i64(1), Not: true}, "t", "")
	check(t, &analyzer.CastExpr{Expr: i64(3), T: types.Float}, "3", "")
	cast := &analyzer.CastExpr{Expr: null(types.Int), T: types.Float}
	if v, err := Eval(cast, nil); err != nil || !v.IsNull() || v.Type() != types.Float {
		t.Errorf("cast of a NULL INT = %v (%s), %v; want a NULL FLOAT", v, v.Type(), err)
	}
}

func TestFilter(t *testing.T) {
	child := &values{rows: []Row{
		{types.NewInt(1), types.NewBool(true)},
		{types.NewInt(2), types.NewBool(false)},
		{types.NewInt(3), types.Null(types.Bool)},
		{types.NewInt(4), types.NewBool(true)},
	}}
	f := &Filter{Child: child, Cond: &analyzer.ColumnExpr{Index: 1, Name: "ok", T: types.Bool}}
	if got := drain(t, f); got != "1|t\n4|t" {
		t.Errorf("Filter kept\n%s\nwant only the rows where the condition is true", got)
	}
}

// check evaluates e and compares the printed value, or the SQLSTATE when code is set.
func check(t *testing.T, e analyzer.Expr, want string, code sqlerr.Code) {
	t.Helper()
	v, err := Eval(e, nil)
	if code != "" {
		var serr *sqlerr.Error
		if !errors.As(err, &serr) || serr.Code != code {
			t.Errorf("Eval = %v, %v; want SQLSTATE %s", v, err, code)
		}
		return
	}
	if err != nil {
		t.Errorf("Eval: %v; want %s", err, want)
		return
	}
	if v.String() != want {
		t.Errorf("Eval = %s, want %s", v, want)
	}
}

func TestCastRounding(t *testing.T) {
	cast := func(f float64, r types.Rounding) analyzer.Expr {
		return &analyzer.CastExpr{Expr: f64(f), T: types.Int, Rounding: r}
	}
	check(t, cast(2.5, types.HalfToEven), "2", "")
	check(t, cast(3.5, types.HalfToEven), "4", "")
	check(t, cast(2.5, types.HalfAwayFromZero), "3", "")
	check(t, cast(math.NaN(), types.HalfToEven), "", sqlerr.NumericValueOutOfRange)
	check(t, &analyzer.CastExpr{Expr: boolean(true), T: types.Text}, "true", "")
	check(t, &analyzer.CastExpr{Expr: c(types.NewText("x")), T: types.Int}, "", sqlerr.InvalidTextRepresentation)
}

func TestIn(t *testing.T) {
	in := func(x analyzer.Expr, not bool, list ...analyzer.Expr) analyzer.Expr {
		return &analyzer.InExpr{Expr: x, List: list, Not: not}
	}
	n := null(types.Int)
	check(t, in(i64(1), false, i64(1), i64(2)), "t", "")
	check(t, in(i64(3), false, i64(1), i64(2)), "f", "")
	check(t, in(i64(1), false, i64(2), n), "NULL", "")
	check(t, in(i64(2), false, i64(2), n), "t", "")
	check(t, in(n, false, i64(1)), "NULL", "")
	check(t, in(i64(3), true, i64(1), i64(2)), "t", "")
	check(t, in(i64(1), true, i64(1), i64(2)), "f", "")
	check(t, in(i64(1), true, i64(2), n), "NULL", "")
	check(t, in(f64(math.NaN()), false, f64(1), f64(math.NaN())), "t", "")
}

func TestLikeExpr(t *testing.T) {
	like := func(s, p analyzer.Expr, not bool) analyzer.Expr {
		return &analyzer.LikeExpr{Expr: s, Pattern: p, Not: not}
	}
	text := func(s string) analyzer.Expr { return c(types.NewText(s)) }
	check(t, like(text("Ann"), text("A%"), false), "t", "")
	check(t, like(text("Ann"), text("A%"), true), "f", "")
	check(t, like(null(types.Text), text("%"), false), "NULL", "")
	check(t, like(text("x"), null(types.Text), true), "NULL", "")
	check(t, like(text("x"), text("x\\"), false), "", sqlerr.InvalidEscapeSequence)
}
