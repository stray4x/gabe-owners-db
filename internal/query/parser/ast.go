package parser

import "github.com/stray4x/gabe-owners-db/internal/types"

// Statement is one parsed SQL statement: *CreateTable, *Insert or *Select.
type Statement interface {
	statement()
}

// Expr is an expression: *Literal, *NullLiteral or *ColumnRef for now.
type Expr interface {
	// Position returns the byte offset in the SQL text where the expression starts.
	Position() int
}

// Ident is a name with the byte offset where it appears; unquoted names are already lower-cased.
type Ident struct {
	Name string
	Pos  int
}

// CreateTable is CREATE TABLE name (column, ...).
type CreateTable struct {
	Table   Ident
	Columns []ColumnDef
}

// ColumnDef is one column of CREATE TABLE.
type ColumnDef struct {
	Name    Ident
	Type    types.Type
	NotNull bool
}

// Insert is INSERT INTO table [(columns)] VALUES (row), ...; Columns is nil when no list was given.
type Insert struct {
	Table   Ident
	Columns []Ident
	Rows    [][]Expr
}

// Select is SELECT items FROM table.
type Select struct {
	Items []SelectItem
	From  Ident
}

// SelectItem is * or an expression with an optional alias.
type SelectItem struct {
	Star  bool
	Pos   int
	Expr  Expr
	Alias string
}

// Literal is a constant of a known type: a number, a string, TRUE or FALSE.
type Literal struct {
	Value types.Value
	Pos   int
}

// NullLiteral is NULL, whose type is decided later by where it is used.
type NullLiteral struct {
	Pos int
}

// ColumnRef is a reference to a column by name.
type ColumnRef struct {
	Name string
	Pos  int
}

func (*CreateTable) statement() {}
func (*Insert) statement()      {}
func (*Select) statement()      {}

func (e *Literal) Position() int     { return e.Pos }
func (e *NullLiteral) Position() int { return e.Pos }
func (e *ColumnRef) Position() int   { return e.Pos }
