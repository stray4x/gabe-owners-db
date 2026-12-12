package parser

import "github.com/stray4x/gabe-owners-db/internal/types"

// Statement is one parsed SQL statement: *CreateTable, *DropTable, *AlterTable, *Insert, *Select or *Explain.
type Statement interface {
	statement()
}

// Expr is an expression: *Literal, *NullLiteral, *ColumnRef, *BinaryExpr, *UnaryExpr, *IsNullExpr, *InExpr or *LikeExpr.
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

// ColumnDef is one column of CREATE TABLE or ALTER TABLE ADD COLUMN; Default is nil when there is no DEFAULT.
type ColumnDef struct {
	Name    Ident
	Type    types.Type
	NotNull bool
	Default Expr
}

// DropTable is DROP TABLE [IF EXISTS] name.
type DropTable struct {
	Table    Ident
	IfExists bool
}

// AlterTable is ALTER TABLE name with one action: *AddColumn, *DropColumn or *RenameColumn.
type AlterTable struct {
	Table  Ident
	Action AlterAction
}

// AlterAction is what ALTER TABLE does.
type AlterAction interface {
	alterAction()
}

// AddColumn is ADD [COLUMN] column definition.
type AddColumn struct {
	Column ColumnDef
}

// DropColumn is DROP [COLUMN] name.
type DropColumn struct {
	Column Ident
}

// RenameColumn is RENAME [COLUMN] name TO new name.
type RenameColumn struct {
	Column  Ident
	NewName Ident
}

// Insert is INSERT INTO table [(columns)] VALUES (row), ...; Columns is nil when no list was given.
type Insert struct {
	Table   Ident
	Columns []Ident
	Rows    [][]Expr
}

// Select is SELECT items FROM table [WHERE condition]; Where is nil when there is no WHERE.
type Select struct {
	Items []SelectItem
	From  Ident
	Where Expr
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

// BinaryExpr is left op right; Op is + - * / % = <> < <= > >= AND or OR, and OpPos is where the operator is.
type BinaryExpr struct {
	Op          string
	Left, Right Expr
	OpPos       int
}

// UnaryExpr is op expr; Op is "-", "+" or "NOT".
type UnaryExpr struct {
	Op   string
	Expr Expr
	Pos  int
}

// IsNullExpr is expr IS [NOT] NULL; Pos is where IS is.
type IsNullExpr struct {
	Expr Expr
	Not  bool
	Pos  int
}

// InExpr is expr [NOT] IN (list); Pos is where NOT or IN is.
type InExpr struct {
	Expr Expr
	List []Expr
	Not  bool
	Pos  int
}

// LikeExpr is expr [NOT] LIKE pattern; Pos is where NOT or LIKE is.
type LikeExpr struct {
	Expr    Expr
	Pattern Expr
	Not     bool
	Pos     int
}

// Explain is EXPLAIN statement; Pos is where the explained statement starts.
type Explain struct {
	Stmt Statement
	Pos  int
}

func (*AddColumn) alterAction()    {}
func (*DropColumn) alterAction()   {}
func (*RenameColumn) alterAction() {}

func (*CreateTable) statement() {}
func (*DropTable) statement()   {}
func (*AlterTable) statement()  {}
func (*Explain) statement()     {}
func (*Insert) statement()      {}
func (*Select) statement()      {}

func (e *Literal) Position() int     { return e.Pos }
func (e *NullLiteral) Position() int { return e.Pos }
func (e *ColumnRef) Position() int   { return e.Pos }
func (e *BinaryExpr) Position() int  { return e.Left.Position() }
func (e *UnaryExpr) Position() int   { return e.Pos }
func (e *IsNullExpr) Position() int  { return e.Expr.Position() }
func (e *InExpr) Position() int      { return e.Expr.Position() }
func (e *LikeExpr) Position() int    { return e.Expr.Position() }
