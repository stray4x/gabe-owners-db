package analyzer

import (
	"errors"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/query/parser"
	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// analyzeExpr resolves e against the columns in scope; string literals and NULL come back as Unknown constants.
func analyzeExpr(e parser.Expr, scope []catalog.Column) (Expr, error) {
	switch e := e.(type) {
	case *parser.Literal:
		return &ConstExpr{Value: e.Value, Unknown: e.Value.Type() == types.Text, Pos: e.Pos}, nil
	case *parser.NullLiteral:
		return &ConstExpr{Value: types.Null(types.Text), Unknown: true, Pos: e.Pos}, nil
	case *parser.ColumnRef:
		idx := findColumn(scope, e.Name)
		if idx < 0 {
			return nil, sqlerr.New(sqlerr.UndefinedColumn, e.Pos, "column %q does not exist", e.Name)
		}
		return &ColumnExpr{Index: idx, Name: e.Name, T: scope[idx].Type}, nil
	case *parser.UnaryExpr:
		return analyzeUnary(e, scope)
	case *parser.BinaryExpr:
		return analyzeBinary(e, scope)
	case *parser.IsNullExpr:
		inner, err := analyzeExpr(e.Expr, scope)
		if err != nil {
			return nil, err
		}
		return &IsNullExpr{Expr: settle(inner), Not: e.Not}, nil
	case *parser.InExpr:
		return analyzeIn(e, scope)
	case *parser.LikeExpr:
		return analyzeLike(e, scope)
	}
	return nil, sqlerr.New(sqlerr.InternalError, e.Position(), "analyzer: unsupported expression %T", e)
}

func analyzeUnary(e *parser.UnaryExpr, scope []catalog.Column) (Expr, error) {
	inner, err := analyzeExpr(e.Expr, scope)
	if err != nil {
		return nil, err
	}
	if e.Op == "NOT" {
		arg, err := boolArg(inner, "NOT", e.Expr.Position())
		if err != nil {
			return nil, err
		}
		return &UnaryExpr{Op: "NOT", Expr: arg, T: types.Bool}, nil
	}
	inner = settle(inner)
	if !isNumeric(inner.Type()) {
		return nil, sqlerr.New(sqlerr.UndefinedFunction, e.Pos, "operator does not exist: %s %s", e.Op, inner.Type())
	}
	if e.Op == "+" {
		return inner, nil
	}
	return &UnaryExpr{Op: e.Op, Expr: inner, T: inner.Type()}, nil
}

func analyzeBinary(e *parser.BinaryExpr, scope []catalog.Column) (Expr, error) {
	left, err := analyzeExpr(e.Left, scope)
	if err != nil {
		return nil, err
	}
	right, err := analyzeExpr(e.Right, scope)
	if err != nil {
		return nil, err
	}
	if e.Op == "AND" || e.Op == "OR" {
		if left, err = boolArg(left, e.Op, e.Left.Position()); err != nil {
			return nil, err
		}
		if right, err = boolArg(right, e.Op, e.Right.Position()); err != nil {
			return nil, err
		}
		return &BinaryExpr{Op: e.Op, Left: left, Right: right, T: types.Bool}, nil
	}
	if left, right, err = unify(left, right); err != nil {
		return nil, err
	}
	lt, rt := left.Type(), right.Type()
	switch e.Op {
	case "+", "-", "*", "/":
		if isNumeric(lt) && isNumeric(rt) {
			left, right = promote(left, right)
			return &BinaryExpr{Op: e.Op, Left: left, Right: right, T: left.Type()}, nil
		}
	case "%":
		if lt == types.Int && rt == types.Int {
			return &BinaryExpr{Op: e.Op, Left: left, Right: right, T: types.Int}, nil
		}
	default:
		if lt == rt || (isNumeric(lt) && isNumeric(rt)) {
			left, right = promote(left, right)
			return &BinaryExpr{Op: e.Op, Left: left, Right: right, T: types.Bool}, nil
		}
	}
	return nil, sqlerr.New(sqlerr.UndefinedFunction, e.OpPos, "operator does not exist: %s %s %s", lt, e.Op, rt)
}

// analyzeIn brings the tested value and every list item to one type, as PostgreSQL does for x = ANY (list).
func analyzeIn(e *parser.InExpr, scope []catalog.Column) (Expr, error) {
	all := make([]Expr, 0, len(e.List)+1)
	for _, pe := range append([]parser.Expr{e.Expr}, e.List...) {
		x, err := analyzeExpr(pe, scope)
		if err != nil {
			return nil, err
		}
		all = append(all, x)
	}
	target, err := commonType(all, e.Pos)
	if err != nil {
		return nil, err
	}
	for i, x := range all {
		switch {
		case isUnknown(x):
			if all[i], err = resolveUnknown(x.(*ConstExpr), target); err != nil {
				return nil, err
			}
		case target == types.Float:
			all[i] = toFloat(x)
		}
	}
	return &InExpr{Expr: all[0], List: all[1:], Not: e.Not}, nil
}

// commonType is the type every expression can take: their shared type, FLOAT for a mix of numbers, TEXT if all are Unknown.
func commonType(exprs []Expr, pos int) (types.Type, error) {
	var target types.Type
	for _, x := range exprs {
		if isUnknown(x) {
			continue
		}
		t := x.Type()
		switch {
		case target == 0 || target == t:
			target = t
		case isNumeric(target) && isNumeric(t):
			target = types.Float
		default:
			return 0, sqlerr.New(sqlerr.UndefinedFunction, pos, "operator does not exist: %s = %s", target, t)
		}
	}
	if target == 0 {
		return types.Text, nil
	}
	return target, nil
}

func analyzeLike(e *parser.LikeExpr, scope []catalog.Column) (Expr, error) {
	x, err := analyzeExpr(e.Expr, scope)
	if err != nil {
		return nil, err
	}
	pattern, err := analyzeExpr(e.Pattern, scope)
	if err != nil {
		return nil, err
	}
	x, pattern = settle(x), settle(pattern)
	if x.Type() != types.Text || pattern.Type() != types.Text {
		return nil, sqlerr.New(sqlerr.UndefinedFunction, e.Pos, "operator does not exist: %s LIKE %s", x.Type(), pattern.Type())
	}
	return &LikeExpr{Expr: x, Pattern: pattern, Not: e.Not}, nil
}

// unify gives an Unknown side the type of the other side; when both are Unknown they become TEXT, as in PostgreSQL.
func unify(left, right Expr) (Expr, Expr, error) {
	lu, ru := isUnknown(left), isUnknown(right)
	switch {
	case lu && !ru:
		l, err := resolveUnknown(left.(*ConstExpr), right.Type())
		return l, right, err
	case ru && !lu:
		r, err := resolveUnknown(right.(*ConstExpr), left.Type())
		return left, r, err
	}
	return settle(left), settle(right), nil
}

// boolArg checks that an argument of AND, OR, NOT or WHERE is BOOL; an Unknown one is read as BOOL.
func boolArg(e Expr, what string, pos int) (Expr, error) {
	if isUnknown(e) {
		return resolveUnknown(e.(*ConstExpr), types.Bool)
	}
	if e.Type() != types.Bool {
		return nil, sqlerr.New(sqlerr.DatatypeMismatch, pos, "argument of %s must be type BOOL, not type %s", what, e.Type())
	}
	return e, nil
}

// resolveUnknown turns a string literal or NULL into a constant of type t, parsing the string as PostgreSQL would.
func resolveUnknown(c *ConstExpr, t types.Type) (Expr, error) {
	if c.Value.IsNull() {
		return &ConstExpr{Value: types.Null(t), Pos: c.Pos}, nil
	}
	v, err := types.Parse(t, c.Value.Text())
	if err != nil {
		return nil, typesError(err, c.Pos)
	}
	return &ConstExpr{Value: v, Pos: c.Pos}, nil
}

// cast converts e to type t, folding a constant right away so that its errors show up before anything runs.
func cast(e Expr, t types.Type, r types.Rounding) (Expr, error) {
	c, ok := e.(*ConstExpr)
	if !ok {
		return &CastExpr{Expr: e, T: t, Rounding: r}, nil
	}
	v, err := types.Cast(c.Value, t, r)
	if err != nil {
		return nil, typesError(err, c.Pos)
	}
	return &ConstExpr{Value: v, Pos: c.Pos}, nil
}

// typesError gives an error of the types package its SQLSTATE: 22003 when out of range, otherwise 22P02.
func typesError(err error, pos int) error {
	if errors.Is(err, types.ErrOutOfRange) {
		return sqlerr.New(sqlerr.NumericValueOutOfRange, pos, "%v", err)
	}
	return sqlerr.New(sqlerr.InvalidTextRepresentation, pos, "%v", err)
}

// readsFloatColumn reports whether e reads a FLOAT column, which makes it a float8 value in PostgreSQL rather than a numeric.
func readsFloatColumn(e Expr) bool {
	switch e := e.(type) {
	case *ColumnExpr:
		return e.T == types.Float
	case *CastExpr:
		return readsFloatColumn(e.Expr)
	case *UnaryExpr:
		return readsFloatColumn(e.Expr)
	case *BinaryExpr:
		return readsFloatColumn(e.Left) || readsFloatColumn(e.Right)
	}
	return false
}

// settle gives an Unknown constant that no context typed the type TEXT.
func settle(e Expr) Expr {
	if c, ok := e.(*ConstExpr); ok && c.Unknown {
		return &ConstExpr{Value: c.Value, Pos: c.Pos}
	}
	return e
}

// promote turns the INT side of an INT and FLOAT pair into FLOAT.
func promote(left, right Expr) (Expr, Expr) {
	if left.Type() == types.Float || right.Type() == types.Float {
		return toFloat(left), toFloat(right)
	}
	return left, right
}

// toFloat casts an INT expression to FLOAT, folding a constant right away.
func toFloat(e Expr) Expr {
	if e.Type() != types.Int {
		return e
	}
	if c, ok := e.(*ConstExpr); ok {
		if c.Value.IsNull() {
			return &ConstExpr{Value: types.Null(types.Float), Pos: c.Pos}
		}
		return &ConstExpr{Value: types.NewFloat(float64(c.Value.Int())), Pos: c.Pos}
	}
	return &CastExpr{Expr: e, T: types.Float}
}

func isUnknown(e Expr) bool {
	c, ok := e.(*ConstExpr)
	return ok && c.Unknown
}

func isNumeric(t types.Type) bool { return t == types.Int || t == types.Float }
