package executor

import (
	"strings"

	"github.com/stray4x/gabe-owners-db/internal/query/analyzer"
	"github.com/stray4x/gabe-owners-db/internal/query/parser"
)

// Node is how EXPLAIN sees an operator: a one-line description and the operators it reads from.
type Node interface {
	Describe() string
	Children() []Operator
}

// Explain prints a plan as lines, children under their parent with an arrow, as PostgreSQL lays out its plans.
func Explain(op Operator) []string {
	var lines []string
	var walk func(op Operator, depth int)
	walk = func(op Operator, depth int) {
		node, ok := op.(Node)
		if !ok {
			lines = append(lines, indent(depth)+"?")
			return
		}
		lines = append(lines, indent(depth)+node.Describe())
		for _, child := range node.Children() {
			walk(child, depth+1)
		}
	}
	walk(op, 0)
	return lines
}

// indent puts the arrow of a child two columns right of where its parent's text starts.
func indent(depth int) string {
	if depth == 0 {
		return ""
	}
	return strings.Repeat(" ", 2+5*(depth-1)) + "-> "
}

func (s *SeqScan) Describe() string     { return "SeqScan " + parser.QuoteIdent(s.Table.Name) }
func (s *SeqScan) Children() []Operator { return nil }

func (f *Filter) Describe() string     { return "Filter " + analyzer.Deparse(f.Cond) }
func (f *Filter) Children() []Operator { return []Operator{f.Child} }

// Describe lists the output columns: a bare column by name, anything else as its expression with AS for an alias.
func (p *Project) Describe() string {
	cols := make([]string, len(p.Exprs))
	for i, e := range p.Exprs {
		cols[i] = analyzer.Deparse(e)
		if i < len(p.Names) && p.Names[i] != "?column?" && !isColumnNamed(e, p.Names[i]) {
			cols[i] += " AS " + parser.QuoteIdent(p.Names[i])
		}
	}
	return "Project (" + strings.Join(cols, ", ") + ")"
}

func (p *Project) Children() []Operator { return []Operator{p.Child} }

func isColumnNamed(e analyzer.Expr, name string) bool {
	col, ok := e.(*analyzer.ColumnExpr)
	return ok && col.Name == name
}
