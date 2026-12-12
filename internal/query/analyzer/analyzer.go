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
	case *parser.DropTable:
		return analyzeDropTable(cat, st)
	case *parser.AlterTable:
		return analyzeAlterTable(cat, st)
	case *parser.Insert:
		return analyzeInsert(cat, st)
	case *parser.Select:
		return analyzeSelect(cat, st)
	case *parser.Explain:
		inner, ok := st.Stmt.(*parser.Select)
		if !ok {
			return nil, sqlerr.New(sqlerr.FeatureNotSupported, st.Pos, "EXPLAIN is supported only for SELECT")
		}
		query, err := analyzeSelect(cat, inner)
		if err != nil {
			return nil, err
		}
		return &Explain{Query: query.(*Select)}, nil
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
		column := catalog.Column{Name: col.Name.Name, Type: col.Type, NotNull: col.NotNull}
		def, err := defaultExpr(col, column)
		if err != nil {
			return nil, err
		}
		out.Columns = append(out.Columns, column)
		out.Defaults = append(out.Defaults, def)
	}
	return out, nil
}

// defaultExpr analyzes the DEFAULT of a column as a value assigned to it; it may not read any column.
func defaultExpr(def parser.ColumnDef, col catalog.Column) (Expr, error) {
	if def.Default == nil {
		return nil, nil
	}
	if ref := findColumnRef(def.Default); ref != nil {
		return nil, sqlerr.New(sqlerr.FeatureNotSupported, ref.Pos, "cannot use column reference in DEFAULT expression")
	}
	return assignExpr(def.Default, col)
}

// findColumnRef returns the first column reference inside e, or nil.
func findColumnRef(e parser.Expr) *parser.ColumnRef {
	var kids []parser.Expr
	switch e := e.(type) {
	case *parser.ColumnRef:
		return e
	case *parser.BinaryExpr:
		kids = []parser.Expr{e.Left, e.Right}
	case *parser.UnaryExpr:
		kids = []parser.Expr{e.Expr}
	case *parser.IsNullExpr:
		kids = []parser.Expr{e.Expr}
	case *parser.InExpr:
		kids = append([]parser.Expr{e.Expr}, e.List...)
	case *parser.LikeExpr:
		kids = []parser.Expr{e.Expr, e.Pattern}
	}
	for _, k := range kids {
		if ref := findColumnRef(k); ref != nil {
			return ref
		}
	}
	return nil
}

func analyzeDropTable(cat Catalog, st *parser.DropTable) (Statement, error) {
	_, err := alterableTable(cat, st.Table)
	var serr *sqlerr.Error
	if st.IfExists && errors.As(err, &serr) && serr.Code == sqlerr.UndefinedTable {
		return &DropTable{Name: st.Table.Name, Missing: true}, nil
	}
	if err != nil {
		return nil, err
	}
	return &DropTable{Name: st.Table.Name}, nil
}

func analyzeAlterTable(cat Catalog, st *parser.AlterTable) (Statement, error) {
	table, err := alterableTable(cat, st.Table)
	if err != nil {
		return nil, err
	}
	live := table.Live()
	switch a := st.Action.(type) {
	case *parser.AddColumn:
		col := a.Column
		if err := checkName(col.Name); err != nil {
			return nil, err
		}
		if findColumn(live, col.Name.Name) >= 0 {
			return nil, columnExists(col.Name, table)
		}
		column := catalog.Column{Name: col.Name.Name, Type: col.Type, NotNull: col.NotNull}
		def, err := defaultExpr(col, column)
		if err != nil {
			return nil, err
		}
		return &AddColumn{Table: table, Column: column, Default: def}, nil
	case *parser.DropColumn:
		if findColumn(live, a.Column.Name) < 0 {
			return nil, columnMissing(a.Column, table)
		}
		return &DropColumn{Table: table, Column: a.Column.Name}, nil
	case *parser.RenameColumn:
		if findColumn(live, a.Column.Name) < 0 {
			return nil, columnMissing(a.Column, table)
		}
		if err := checkName(a.NewName); err != nil {
			return nil, err
		}
		if findColumn(live, a.NewName.Name) >= 0 {
			return nil, columnExists(a.NewName, table)
		}
		return &RenameColumn{Table: table, Column: a.Column.Name, NewName: a.NewName.Name}, nil
	}
	return nil, sqlerr.New(sqlerr.InternalError, st.Table.Pos, "analyzer: unsupported ALTER TABLE action %T", st.Action)
}

// alterableTable looks a table up for DROP or ALTER, refusing the catalog's own tables as PostgreSQL does.
func alterableTable(cat Catalog, name parser.Ident) (*catalog.Table, error) {
	table, err := lookupTable(cat, name)
	if err != nil {
		return nil, err
	}
	if table.RelNum < catalog.FirstUserRel {
		return nil, sqlerr.New(sqlerr.InsufficientPrivilege, name.Pos, "permission denied: %q is a system catalog", name.Name)
	}
	return table, nil
}

func columnExists(name parser.Ident, table *catalog.Table) error {
	return sqlerr.New(sqlerr.DuplicateColumn, name.Pos, "column %q of relation %q already exists", name.Name, table.Name)
}

func columnMissing(name parser.Ident, table *catalog.Table) error {
	return sqlerr.New(sqlerr.UndefinedColumn, name.Pos, "column %q of relation %q does not exist", name.Name, table.Name)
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
		row := make([]Expr, len(live))
		for i, col := range live {
			row[i] = &ConstExpr{Value: defaultValue(col), Pos: sqlerr.NoPos}
		}
		for i, e := range exprs {
			v, err := assignExpr(e, live[target[i]])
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

// assignExpr analyzes a VALUES expression and makes it of the column's type, as PostgreSQL's assignment casts allow.
func assignExpr(e parser.Expr, col catalog.Column) (Expr, error) {
	v, err := analyzeExpr(e, nil)
	if err != nil {
		return nil, err
	}
	if isUnknown(v) {
		return resolveUnknown(v.(*ConstExpr), col.Type)
	}
	switch from := v.Type(); {
	case from == col.Type:
		return v, nil
	case from == types.Int && col.Type == types.Float:
		return toFloat(v), nil
	case from == types.Float && col.Type == types.Int:
		// A FLOAT literal is a numeric in PostgreSQL and rounds half away from zero; a float8 value rounds half to even.
		rounding := types.HalfAwayFromZero
		if readsFloatColumn(v) {
			rounding = types.HalfToEven
		}
		return cast(v, types.Int, rounding)
	case col.Type == types.Text:
		return cast(v, types.Text, types.HalfAwayFromZero)
	}
	return nil, sqlerr.New(sqlerr.DatatypeMismatch, e.Position(),
		"column %q is of type %s but expression is of type %s", col.Name, col.Type, v.Type())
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
		expr, err := analyzeExpr(item.Expr, live)
		if err != nil {
			return nil, err
		}
		out.Output = append(out.Output, Output{Name: outputName(item), Expr: settle(expr)})
	}
	if st.Where != nil {
		where, err := analyzeExpr(st.Where, live)
		if err != nil {
			return nil, err
		}
		if out.Where, err = boolArg(where, "WHERE", st.Where.Position()); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// outputName is the alias, the column name for a bare column, and "?column?" for anything else, as in PostgreSQL.
func outputName(item parser.SelectItem) string {
	if item.Alias != "" {
		return item.Alias
	}
	if ref, ok := item.Expr.(*parser.ColumnRef); ok {
		return ref.Name
	}
	return "?column?"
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
