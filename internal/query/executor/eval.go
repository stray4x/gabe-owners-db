package executor

import (
	"errors"
	"fmt"
	"math"

	"github.com/stray4x/gabe-owners-db/internal/query/analyzer"
	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Eval computes an expression for one input row; runtime errors such as division by zero are *sqlerr.Error.
func Eval(e analyzer.Expr, row Row) (types.Value, error) {
	switch e := e.(type) {
	case *analyzer.ColumnExpr:
		if e.Index >= len(row) {
			return types.Value{}, fmt.Errorf("executor: column %q is #%d, the row has %d values", e.Name, e.Index, len(row))
		}
		return row[e.Index], nil
	case *analyzer.ConstExpr:
		return e.Value, nil
	case *analyzer.CastExpr:
		v, err := Eval(e.Expr, row)
		if err != nil {
			return types.Value{}, err
		}
		out, err := types.Cast(v, e.T, e.Rounding)
		if errors.Is(err, types.ErrOutOfRange) {
			return types.Value{}, sqlerr.New(sqlerr.NumericValueOutOfRange, sqlerr.NoPos, "%v", err)
		}
		if errors.Is(err, types.ErrInvalidSyntax) {
			return types.Value{}, sqlerr.New(sqlerr.InvalidTextRepresentation, sqlerr.NoPos, "%v", err)
		}
		return out, err
	case *analyzer.IsNullExpr:
		v, err := Eval(e.Expr, row)
		if err != nil {
			return types.Value{}, err
		}
		return types.NewBool(v.IsNull() != e.Not), nil
	case *analyzer.UnaryExpr:
		return evalUnary(e, row)
	case *analyzer.InExpr:
		return evalIn(e, row)
	case *analyzer.LikeExpr:
		return evalLike(e, row)
	case *analyzer.BinaryExpr:
		if e.Op == "AND" || e.Op == "OR" {
			return evalLogic(e, row)
		}
		left, err := Eval(e.Left, row)
		if err != nil {
			return types.Value{}, err
		}
		right, err := Eval(e.Right, row)
		if err != nil {
			return types.Value{}, err
		}
		if left.IsNull() || right.IsNull() {
			return types.Null(e.T), nil
		}
		if e.T == types.Bool {
			return compare(e.Op, left, right)
		}
		if e.T == types.Int {
			return intArith(e.Op, left.Int(), right.Int())
		}
		return floatArith(e.Op, left.Float(), right.Float())
	}
	return types.Value{}, fmt.Errorf("executor: cannot evaluate %T", e)
}

func evalUnary(e *analyzer.UnaryExpr, row Row) (types.Value, error) {
	v, err := Eval(e.Expr, row)
	if err != nil || v.IsNull() {
		return types.Null(e.T), err
	}
	switch {
	case e.Op == "NOT":
		return types.NewBool(!v.Bool()), nil
	case v.Type() == types.Int:
		if v.Int() == math.MinInt64 {
			return types.Value{}, intOutOfRange()
		}
		return types.NewInt(-v.Int()), nil
	}
	return types.NewFloat(-v.Float()), nil
}

// evalIn is true if a list item equals the value, else NULL if the value or an item is NULL, else false; NOT IN negates it.
func evalIn(e *analyzer.InExpr, row Row) (types.Value, error) {
	v, err := Eval(e.Expr, row)
	if err != nil || v.IsNull() {
		return types.Null(types.Bool), err
	}
	sawNull := false
	for _, item := range e.List {
		x, err := Eval(item, row)
		if err != nil {
			return types.Value{}, err
		}
		if x.IsNull() {
			sawNull = true
			continue
		}
		if types.Compare(v, x) == 0 {
			return types.NewBool(!e.Not), nil
		}
	}
	if sawNull {
		return types.Null(types.Bool), nil
	}
	return types.NewBool(e.Not), nil
}

func evalLike(e *analyzer.LikeExpr, row Row) (types.Value, error) {
	v, err := Eval(e.Expr, row)
	if err != nil {
		return types.Value{}, err
	}
	pattern, err := Eval(e.Pattern, row)
	if err != nil {
		return types.Value{}, err
	}
	if v.IsNull() || pattern.IsNull() {
		return types.Null(types.Bool), nil
	}
	toks, err := compileLike(pattern.Text())
	if err != nil {
		return types.Value{}, err
	}
	return types.NewBool(likeMatch(v.Text(), toks) != e.Not), nil
}

// evalLogic is SQL's three-valued AND and OR: false AND NULL is false, true OR NULL is true, other NULLs give NULL.
func evalLogic(e *analyzer.BinaryExpr, row Row) (types.Value, error) {
	decisive := e.Op == "OR"
	left, err := Eval(e.Left, row)
	if err != nil {
		return types.Value{}, err
	}
	if !left.IsNull() && left.Bool() == decisive {
		return left, nil
	}
	right, err := Eval(e.Right, row)
	if err != nil {
		return types.Value{}, err
	}
	switch {
	case !right.IsNull() && right.Bool() == decisive:
		return right, nil
	case left.IsNull() || right.IsNull():
		return types.Null(types.Bool), nil
	}
	return types.NewBool(!decisive), nil
}

func compare(op string, left, right types.Value) (types.Value, error) {
	c := types.Compare(left, right)
	switch op {
	case "=":
		return types.NewBool(c == 0), nil
	case "<>":
		return types.NewBool(c != 0), nil
	case "<":
		return types.NewBool(c < 0), nil
	case "<=":
		return types.NewBool(c <= 0), nil
	case ">":
		return types.NewBool(c > 0), nil
	case ">=":
		return types.NewBool(c >= 0), nil
	}
	return types.Value{}, fmt.Errorf("executor: unknown comparison %q", op)
}

// intArith does 64-bit arithmetic and reports overflow instead of wrapping around, as PostgreSQL does.
func intArith(op string, a, b int64) (types.Value, error) {
	switch op {
	case "+":
		r := a + b
		if (a > 0 && b > 0 && r < 0) || (a < 0 && b < 0 && r >= 0) {
			return types.Value{}, intOutOfRange()
		}
		return types.NewInt(r), nil
	case "-":
		r := a - b
		if (a >= 0 && b < 0 && r < 0) || (a < 0 && b > 0 && r >= 0) {
			return types.Value{}, intOutOfRange()
		}
		return types.NewInt(r), nil
	case "*":
		r := a * b
		if a != 0 && (r/a != b || (a == -1 && b == math.MinInt64)) {
			return types.Value{}, intOutOfRange()
		}
		return types.NewInt(r), nil
	case "/":
		if b == 0 {
			return types.Value{}, divisionByZero()
		}
		if a == math.MinInt64 && b == -1 {
			return types.Value{}, intOutOfRange()
		}
		return types.NewInt(a / b), nil
	case "%":
		if b == 0 {
			return types.Value{}, divisionByZero()
		}
		if b == -1 {
			return types.NewInt(0), nil
		}
		return types.NewInt(a % b), nil
	}
	return types.Value{}, fmt.Errorf("executor: unknown INT operator %q", op)
}

// floatArith reports division by zero and results that overflow to infinity or underflow to zero, as PostgreSQL does.
func floatArith(op string, a, b float64) (types.Value, error) {
	var r float64
	switch op {
	case "+":
		r = a + b
	case "-":
		r = a - b
	case "*":
		r = a * b
		if r == 0 && a != 0 && b != 0 {
			return types.Value{}, floatOutOfRange("underflow")
		}
	case "/":
		if b == 0 && !math.IsNaN(a) {
			return types.Value{}, divisionByZero()
		}
		r = a / b
		if r == 0 && a != 0 && !math.IsInf(b, 0) {
			return types.Value{}, floatOutOfRange("underflow")
		}
	default:
		return types.Value{}, fmt.Errorf("executor: unknown FLOAT operator %q", op)
	}
	if math.IsInf(r, 0) && !math.IsInf(a, 0) && !math.IsInf(b, 0) {
		return types.Value{}, floatOutOfRange("overflow")
	}
	return types.NewFloat(r), nil
}

func intOutOfRange() error {
	return sqlerr.New(sqlerr.NumericValueOutOfRange, sqlerr.NoPos, "INT out of range")
}

func floatOutOfRange(what string) error {
	return sqlerr.New(sqlerr.NumericValueOutOfRange, sqlerr.NoPos, "value out of range: %s", what)
}

func divisionByZero() error {
	return sqlerr.New(sqlerr.DivisionByZero, sqlerr.NoPos, "division by zero")
}
