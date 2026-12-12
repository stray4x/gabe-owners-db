package analyzer

import (
	"math"
	"strings"

	"github.com/stray4x/gabe-owners-db/internal/query/parser"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Deparse prints an expression back as SQL, every operator in parentheses and every cast as ::TYPE, as EXPLAIN shows them.
func Deparse(e Expr) string {
	switch e := e.(type) {
	case *ColumnExpr:
		return parser.QuoteIdent(e.Name)
	case *ConstExpr:
		return literal(e.Value)
	case *CastExpr:
		return Deparse(e.Expr) + "::" + e.T.String()
	case *UnaryExpr:
		return "(" + e.Op + " " + Deparse(e.Expr) + ")"
	case *BinaryExpr:
		return "(" + Deparse(e.Left) + " " + e.Op + " " + Deparse(e.Right) + ")"
	case *IsNullExpr:
		if e.Not {
			return "(" + Deparse(e.Expr) + " IS NOT NULL)"
		}
		return "(" + Deparse(e.Expr) + " IS NULL)"
	case *InExpr:
		items := make([]string, len(e.List))
		for i, x := range e.List {
			items[i] = Deparse(x)
		}
		return "(" + Deparse(e.Expr) + not(e.Not) + " IN (" + strings.Join(items, ", ") + "))"
	case *LikeExpr:
		return "(" + Deparse(e.Expr) + not(e.Not) + " LIKE " + Deparse(e.Pattern) + ")"
	}
	return "?"
}

// literal writes a constant as SQL: NULL, true/false, a number, or text in single quotes with quotes doubled.
func literal(v types.Value) string {
	switch {
	case v.IsNull():
		return "NULL"
	case v.Type() == types.Text:
		return "'" + strings.ReplaceAll(v.Text(), "'", "''") + "'"
	case v.Type() == types.Bool && v.Bool():
		return "true"
	case v.Type() == types.Bool:
		return "false"
	case v.Type() == types.Float && (math.IsNaN(v.Float()) || math.IsInf(v.Float(), 0)):
		// NaN and Infinity have no literal of their own, so they are written as text cast to FLOAT.
		return "'" + v.String() + "'::FLOAT"
	}
	return v.String()
}

func not(yes bool) string {
	if yes {
		return " NOT"
	}
	return ""
}
