package analyzer

import (
	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Statement is an analyzed statement: *CreateTable, *DropTable, *AddColumn, *DropColumn, *RenameColumn, *Insert, *Select or *Explain.
type Statement interface {
	analyzed()
}

// CreateTable is a checked CREATE TABLE; Defaults has one entry per column, nil where there is no DEFAULT.
type CreateTable struct {
	Name     string
	Columns  []catalog.Column
	Defaults []Expr
}

// DropTable is a checked DROP TABLE; Missing means IF EXISTS found no such table, so nothing is to be done.
type DropTable struct {
	Name    string
	Missing bool
}

// AddColumn adds Column to Table; Default, if not nil, is already of the column's type.
type AddColumn struct {
	Table   *catalog.Table
	Column  catalog.Column
	Default Expr
}

// DropColumn drops a live column of Table.
type DropColumn struct {
	Table  *catalog.Table
	Column string
}

// RenameColumn renames a live column of Table.
type RenameColumn struct {
	Table   *catalog.Table
	Column  string
	NewName string
}

// Insert holds complete rows: one expression per live column of Table, already of that column's type.
type Insert struct {
	Table *catalog.Table
	Rows  [][]Expr
}

// Select reads Table, keeps the rows where Where is true (all rows if Where is nil) and returns one column per Output.
type Select struct {
	Table  *catalog.Table
	Where  Expr
	Output []Output
}

// Output is one result column: its name in the result header and how to compute it.
type Output struct {
	Name string
	Expr Expr
}

// Expr is a resolved expression whose type is known.
type Expr interface {
	Type() types.Type
}

// ColumnExpr reads a column; Index counts live columns, the same order tuple.Decode returns them in.
type ColumnExpr struct {
	Index int
	Name  string
	T     types.Type
}

// ConstExpr is a constant; Unknown marks a string literal or NULL whose type is still to be taken from context.
type ConstExpr struct {
	Value   types.Value
	Unknown bool
	Pos     int
}

// BinaryExpr is Left Op Right, with both sides already of the types the operator needs.
type BinaryExpr struct {
	Op          string
	Left, Right Expr
	T           types.Type
}

// UnaryExpr is Op Expr, where Op is "-" or "NOT".
type UnaryExpr struct {
	Op   string
	Expr Expr
	T    types.Type
}

// IsNullExpr is Expr IS [NOT] NULL.
type IsNullExpr struct {
	Expr Expr
	Not  bool
}

// CastExpr converts Expr to type T with types.Cast; Rounding matters only from FLOAT to INT.
type CastExpr struct {
	Expr     Expr
	T        types.Type
	Rounding types.Rounding
}

// InExpr is Expr [NOT] IN (List), with Expr and every item of one type.
type InExpr struct {
	Expr Expr
	List []Expr
	Not  bool
}

// LikeExpr is Expr [NOT] LIKE Pattern, both TEXT.
type LikeExpr struct {
	Expr    Expr
	Pattern Expr
	Not     bool
}

// Explain asks for the plan of Query instead of its rows.
type Explain struct {
	Query *Select
}

func (*CreateTable) analyzed()  {}
func (*DropTable) analyzed()    {}
func (*AddColumn) analyzed()    {}
func (*DropColumn) analyzed()   {}
func (*RenameColumn) analyzed() {}
func (*Explain) analyzed()      {}
func (*Insert) analyzed()       {}
func (*Select) analyzed()       {}

func (e *ColumnExpr) Type() types.Type { return e.T }
func (e *ConstExpr) Type() types.Type  { return e.Value.Type() }
func (e *BinaryExpr) Type() types.Type { return e.T }
func (e *UnaryExpr) Type() types.Type  { return e.T }
func (e *IsNullExpr) Type() types.Type { return types.Bool }
func (e *CastExpr) Type() types.Type   { return e.T }
func (e *InExpr) Type() types.Type     { return types.Bool }
func (e *LikeExpr) Type() types.Type   { return types.Bool }
