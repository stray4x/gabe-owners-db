package analyzer

import (
	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Statement is an analyzed statement: *CreateTable, *Insert or *Select.
type Statement interface {
	analyzed()
}

// CreateTable is a checked CREATE TABLE, ready for the catalog.
type CreateTable struct {
	Name    string
	Columns []catalog.Column
}

// Insert holds complete rows: one value per live column of Table, in column order, defaults filled in.
type Insert struct {
	Table *catalog.Table
	Rows  [][]types.Value
}

// Select reads Table and returns one column per Output.
type Select struct {
	Table  *catalog.Table
	Output []Output
}

// Output is one result column: its name in the result header and how to compute it.
type Output struct {
	Name string
	Expr Expr
}

// Expr is a resolved expression whose type is known: *ColumnExpr or *ConstExpr for now.
type Expr interface {
	Type() types.Type
}

// ColumnExpr reads a column; Index counts live columns, the same order tuple.Decode returns them in.
type ColumnExpr struct {
	Index int
	Name  string
	T     types.Type
}

// ConstExpr is a constant.
type ConstExpr struct {
	Value types.Value
}

func (*CreateTable) analyzed() {}
func (*Insert) analyzed()      {}
func (*Select) analyzed()      {}

func (e *ColumnExpr) Type() types.Type { return e.T }
func (e *ConstExpr) Type() types.Type  { return e.Value.Type() }
