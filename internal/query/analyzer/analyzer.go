// Package analyzer checks a parsed statement against the catalog and resolves its names and types.
package analyzer

import (
	"errors"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/query/parser"
	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Catalog is the part of the catalog the analyzer reads.
type Catalog interface {
	Table(name string) (*catalog.Table, error)
}

// Analyze checks st and returns it with every name resolved; errors are *sqlerr.Error.
func Analyze(cat Catalog, st parser.Statement) (Statement, error) {
	switch st := st.(type) {
	case *parser.CreateTable:
		return analyzeCreateTable(cat, st)
	case *parser.Insert:
		return analyzeInsert(cat, st)
	case *parser.Select:
		return analyzeSelect(cat, st)
	}
	return nil, sqlerr.New(sqlerr.InternalError, sqlerr.NoPos, "analyzer: unsupported statement %T", st)
}

func analyzeCreateTable(cat Catalog, st *parser.CreateTable) (Statement, error) {
	if err := checkName(st.Table); err != nil {
		return nil, err
	}
	if _, err := cat.Table(st.Table.Name); err == nil {
		return nil, sqlerr.New(sqlerr.DuplicateTable, st.Table.Pos, "relation %q already exists", st.Table.Name)
	} else if !errors.Is(err, catalog.ErrTableNotFound) {
		return nil, catalogError(err)
	}
	out := &CreateTable{Name: st.Table.Name}
	seen := make(map[string]bool)
	for _, col := range st.Columns {
		if err := checkName(col.Name); err != nil {
			return nil, err
		}
		if seen[col.Name.Name] {
			return nil, sqlerr.New(sqlerr.DuplicateColumn, col.Name.Pos, "column %q specified more than once", col.Name.Name)
		}
		seen[col.Name.Name] = true
		out.Columns = append(out.Columns, catalog.Column{Name: col.Name.Name, Type: col.Type, NotNull: col.NotNull})
	}
	return out, nil
}

func analyzeInsert(cat Catalog, st *parser.Insert) (Statement, error) {
	table, err := lookupTable(cat, st.Table)
	if err != nil {
		return nil, err
	}
	live := table.Live()
	n := len(st.Rows[0])
	for _, row := range st.Rows[1:] {
		if len(row) != n {
			return nil, sqlerr.New(sqlerr.SyntaxError, row[0].Position(), "VALUES lists must all be the same length")
		}
	}
	target, err := targetColumns(table, live, st, n)
	if err != nil {
		return nil, err
	}

	out := &Insert{Table: table}
	for _, exprs := range st.Rows {
		row := make([]types.Value, len(live))
		for i, col := range live {
			row[i] = defaultValue(col)
		}
		for i, e := range exprs {
			v, err := coerce(e, live[target[i]])
			if err != nil {
				return nil, err
			}
			row[target[i]] = v
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// targetColumns returns the live-column index each of the n values goes to; without a list, values fill columns from the left.
func targetColumns(table *catalog.Table, live []catalog.Column, st *parser.Insert, n int) ([]int, error) {
	if st.Columns == nil {
		if n > len(live) {
			return nil, sqlerr.New(sqlerr.SyntaxError, st.Rows[0][len(live)].Position(), "INSERT has more expressions than target columns")
		}
		target := make([]int, n)
		for i := range target {
			target[i] = i
		}
		return target, nil
	}
	var target []int
	seen := make(map[int]bool)
	for _, c := range st.Columns {
		idx := findColumn(live, c.Name)
		if idx < 0 {
			return nil, sqlerr.New(sqlerr.UndefinedColumn, c.Pos, "column %q of relation %q does not exist", c.Name, table.Name)
		}
		if seen[idx] {
			return nil, sqlerr.New(sqlerr.DuplicateColumn, c.Pos, "column %q specified more than once", c.Name)
		}
		seen[idx] = true
		target = append(target, idx)
	}
	switch {
	case n > len(target):
		return nil, sqlerr.New(sqlerr.SyntaxError, st.Rows[0][len(target)].Position(), "INSERT has more expressions than target columns")
	case n < len(target):
		return nil, sqlerr.New(sqlerr.SyntaxError, st.Columns[n].Pos, "INSERT has more target columns than expressions")
	}
	return target, nil
}

// coerce turns a VALUES expression into a value of the column's type, as PostgreSQL's assignment rules allow.
func coerce(e parser.Expr, col catalog.Column) (types.Value, error) {
	switch e := e.(type) {
	case *parser.NullLiteral:
		return types.Null(col.Type), nil
	case *parser.Literal:
		v := e.Value
		switch {
		case v.Type() == col.Type:
			return v, nil
		case v.Type() == types.Int && col.Type == types.Float:
			return types.NewFloat(float64(v.Int())), nil
		case v.Type() == types.Text:
			parsed, err := types.Parse(col.Type, v.Text())
			if err != nil {
				return types.Value{}, sqlerr.New(sqlerr.InvalidTextRepresentation, e.Pos, "%v", err)
			}
			return parsed, nil
		}
		return types.Value{}, sqlerr.New(sqlerr.DatatypeMismatch, e.Pos,
			"column %q is of type %s but expression is of type %s", col.Name, col.Type, v.Type())
	case *parser.ColumnRef:
		return types.Value{}, sqlerr.New(sqlerr.UndefinedColumn, e.Pos, "column %q does not exist", e.Name)
	}
	return types.Value{}, sqlerr.New(sqlerr.InternalError, e.Position(), "analyzer: unsupported expression %T", e)
}

func analyzeSelect(cat Catalog, st *parser.Select) (Statement, error) {
	table, err := lookupTable(cat, st.From)
	if err != nil {
		return nil, err
	}
	live := table.Live()
	out := &Select{Table: table}
	for _, item := range st.Items {
		if item.Star {
			for i, col := range live {
				out.Output = append(out.Output, Output{Name: col.Name, Expr: &ColumnExpr{Index: i, Name: col.Name, T: col.Type}})
			}
			continue
		}
		expr, name, err := resolve(item.Expr, live)
		if err != nil {
			return nil, err
		}
		if item.Alias != "" {
			name = item.Alias
		}
		out.Output = append(out.Output, Output{Name: name, Expr: expr})
	}
	return out, nil
}

// resolve turns an expression of a SELECT list into an Expr and the name its result column gets.
func resolve(e parser.Expr, live []catalog.Column) (Expr, string, error) {
	switch e := e.(type) {
	case *parser.ColumnRef:
		idx := findColumn(live, e.Name)
		if idx < 0 {
			return nil, "", sqlerr.New(sqlerr.UndefinedColumn, e.Pos, "column %q does not exist", e.Name)
		}
		return &ColumnExpr{Index: idx, Name: e.Name, T: live[idx].Type}, e.Name, nil
	case *parser.Literal:
		return &ConstExpr{Value: e.Value}, "?column?", nil
	case *parser.NullLiteral:
		return &ConstExpr{Value: types.Null(types.Text)}, "?column?", nil
	}
	return nil, "", sqlerr.New(sqlerr.InternalError, e.Position(), "analyzer: unsupported expression %T", e)
}

func lookupTable(cat Catalog, name parser.Ident) (*catalog.Table, error) {
	table, err := cat.Table(name.Name)
	if errors.Is(err, catalog.ErrTableNotFound) {
		return nil, sqlerr.New(sqlerr.UndefinedTable, name.Pos, "relation %q does not exist", name.Name)
	}
	if err != nil {
		return nil, catalogError(err)
	}
	return table, nil
}

// catalogError reports an unexpected catalog failure: corruption as XX001, anything else as XX000.
func catalogError(err error) error {
	if errors.Is(err, catalog.ErrCorrupt) {
		return sqlerr.Wrap(sqlerr.DataCorrupted, sqlerr.NoPos, err)
	}
	return sqlerr.Wrap(sqlerr.InternalError, sqlerr.NoPos, err)
}

func checkName(id parser.Ident) error {
	if len(id.Name) > catalog.MaxNameLen {
		return sqlerr.New(sqlerr.NameTooLong, id.Pos, "identifier %q is too long, at most %d bytes", id.Name, catalog.MaxNameLen)
	}
	return nil
}

func findColumn(live []catalog.Column, name string) int {
	for i, col := range live {
		if col.Name == name {
			return i
		}
	}
	return -1
}

// defaultValue is what a column gets when INSERT does not name it.
func defaultValue(col catalog.Column) types.Value {
	if col.Default.Type() == col.Type {
		return col.Default
	}
	return types.Null(col.Type)
}
