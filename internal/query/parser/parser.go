// Package parser turns SQL text into a tree of statements (an AST) by recursive descent.
package parser

import (
	"strconv"

	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// syntaxError returns a SQLSTATE 42601 error at byte offset pos.
func syntaxError(pos int, format string, args ...any) *sqlerr.Error {
	return sqlerr.New(sqlerr.SyntaxError, pos, format, args...)
}

// reserved words cannot be used as names unless quoted, as in PostgreSQL.
var reserved = map[string]bool{
	"and": true, "as": true, "create": true, "distinct": true, "false": true, "from": true,
	"group": true, "having": true, "in": true, "insert": true, "into": true, "is": true,
	"join": true, "left": true, "like": true, "limit": true, "not": true, "null": true,
	"offset": true, "on": true, "or": true, "order": true, "select": true, "table": true,
	"true": true, "values": true, "where": true,
}

// typeNames maps SQL type names to our types; DOUBLE PRECISION is handled separately.
var typeNames = map[string]types.Type{
	"int": types.Int, "integer": types.Int, "bigint": types.Int, "int8": types.Int,
	"float": types.Float, "float8": types.Float,
	"text": types.Text,
	"bool": types.Bool, "boolean": types.Bool,
}

type parser struct {
	sql  string
	toks []token
	i    int
}

// Parse parses one or more statements separated by semicolons.
func Parse(sql string) ([]Statement, error) {
	toks, err := lex(sql)
	if err != nil {
		return nil, err
	}
	p := &parser{sql: sql, toks: toks}
	var stmts []Statement
	for {
		for p.symbol(";") {
		}
		if p.peek().kind == kEOF {
			return stmts, nil
		}
		st, err := p.statement()
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, st)
		if !p.symbol(";") && p.peek().kind != kEOF {
			return nil, p.unexpected()
		}
	}
}

func (p *parser) statement() (Statement, error) {
	switch {
	case p.keyword("create"):
		if err := p.expectKeyword("table"); err != nil {
			return nil, err
		}
		return p.createTable()
	case p.keyword("insert"):
		if err := p.expectKeyword("into"); err != nil {
			return nil, err
		}
		return p.insert()
	case p.keyword("select"):
		return p.selectStmt()
	}
	return nil, p.unexpected()
}

func (p *parser) createTable() (*CreateTable, error) {
	name, err := p.ident()
	if err != nil {
		return nil, err
	}
	if err := p.expectSymbol("("); err != nil {
		return nil, err
	}
	st := &CreateTable{Table: name}
	for {
		col, err := p.columnDef()
		if err != nil {
			return nil, err
		}
		st.Columns = append(st.Columns, col)
		if !p.symbol(",") {
			break
		}
	}
	return st, p.expectSymbol(")")
}

func (p *parser) columnDef() (ColumnDef, error) {
	name, err := p.ident()
	if err != nil {
		return ColumnDef{}, err
	}
	typ, err := p.typeName()
	if err != nil {
		return ColumnDef{}, err
	}
	col := ColumnDef{Name: name, Type: typ}
	nullable := false
	for {
		pos := p.peek().pos
		switch {
		case p.keyword("not"):
			if err := p.expectKeyword("null"); err != nil {
				return ColumnDef{}, err
			}
			col.NotNull = true
		case p.keyword("null"):
			nullable = true
		default:
			return col, nil
		}
		if col.NotNull && nullable {
			return ColumnDef{}, syntaxError(pos, "conflicting NULL/NOT NULL declarations for column %q", name.Name)
		}
	}
}

func (p *parser) typeName() (types.Type, error) {
	tok := p.peek()
	if tok.kind != kIdent {
		return 0, p.unexpected()
	}
	p.i++
	if tok.text == "double" && !tok.quoted {
		if err := p.expectKeyword("precision"); err != nil {
			return 0, err
		}
		return types.Float, nil
	}
	if t, ok := typeNames[tok.text]; ok {
		return t, nil
	}
	return 0, sqlerr.New(sqlerr.UndefinedObject, tok.pos, "type %q does not exist", tok.text)
}

func (p *parser) insert() (*Insert, error) {
	table, err := p.ident()
	if err != nil {
		return nil, err
	}
	st := &Insert{Table: table}
	if p.symbol("(") {
		for {
			col, err := p.ident()
			if err != nil {
				return nil, err
			}
			st.Columns = append(st.Columns, col)
			if !p.symbol(",") {
				break
			}
		}
		if err := p.expectSymbol(")"); err != nil {
			return nil, err
		}
	}
	if err := p.expectKeyword("values"); err != nil {
		return nil, err
	}
	for {
		row, err := p.valuesRow()
		if err != nil {
			return nil, err
		}
		st.Rows = append(st.Rows, row)
		if !p.symbol(",") {
			return st, nil
		}
	}
}

func (p *parser) valuesRow() ([]Expr, error) {
	if err := p.expectSymbol("("); err != nil {
		return nil, err
	}
	var row []Expr
	for {
		e, err := p.expr()
		if err != nil {
			return nil, err
		}
		row = append(row, e)
		if !p.symbol(",") {
			break
		}
	}
	return row, p.expectSymbol(")")
}

func (p *parser) selectStmt() (*Select, error) {
	st := &Select{}
	for {
		item, err := p.selectItem()
		if err != nil {
			return nil, err
		}
		st.Items = append(st.Items, item)
		if !p.symbol(",") {
			break
		}
	}
	if err := p.expectKeyword("from"); err != nil {
		return nil, err
	}
	from, err := p.ident()
	if err != nil {
		return nil, err
	}
	st.From = from
	return st, nil
}

func (p *parser) selectItem() (SelectItem, error) {
	pos := p.peek().pos
	if p.symbol("*") {
		return SelectItem{Star: true, Pos: pos}, nil
	}
	e, err := p.expr()
	if err != nil {
		return SelectItem{}, err
	}
	item := SelectItem{Pos: pos, Expr: e}
	switch {
	case p.keyword("as"):
		alias, err := p.ident()
		if err != nil {
			return SelectItem{}, err
		}
		item.Alias = alias.Name
	case p.isName(p.peek()):
		item.Alias = p.next().text
	}
	return item, nil
}

// expr parses an expression; for now only literals, NULL and column names.
func (p *parser) expr() (Expr, error) {
	tok := p.peek()
	switch {
	case tok.kind == kInt || tok.kind == kFloat:
		p.i++
		return p.number(tok, "", tok.pos)
	case tok.kind == kSymbol && (tok.text == "-" || tok.text == "+"):
		if n := p.toks[p.i+1]; n.kind == kInt || n.kind == kFloat {
			p.i += 2
			sign := ""
			if tok.text == "-" {
				sign = "-"
			}
			return p.number(n, sign, tok.pos)
		}
	case tok.kind == kString:
		p.i++
		return &Literal{Value: types.NewText(tok.text), Pos: tok.pos}, nil
	case p.keyword("true"):
		return &Literal{Value: types.NewBool(true), Pos: tok.pos}, nil
	case p.keyword("false"):
		return &Literal{Value: types.NewBool(false), Pos: tok.pos}, nil
	case p.keyword("null"):
		return &NullLiteral{Pos: tok.pos}, nil
	case p.isName(tok):
		p.i++
		return &ColumnRef{Name: tok.text, Pos: tok.pos}, nil
	}
	return nil, p.unexpected()
}

// number turns a numeric token into an INT or FLOAT literal starting at pos; sign is "" or "-".
func (p *parser) number(tok token, sign string, pos int) (Expr, error) {
	if tok.kind == kInt {
		v, err := strconv.ParseInt(sign+tok.text, 10, 64)
		if err != nil {
			return nil, sqlerr.New(sqlerr.NumericValueOutOfRange, pos, "integer out of range: %s%s", sign, tok.text)
		}
		return &Literal{Value: types.NewInt(v), Pos: pos}, nil
	}
	v, err := strconv.ParseFloat(sign+tok.text, 64)
	if err != nil {
		return nil, sqlerr.New(sqlerr.NumericValueOutOfRange, pos, "%s%s is out of range for type FLOAT", sign, tok.text)
	}
	return &Literal{Value: types.NewFloat(v), Pos: pos}, nil
}

// ident reads a name: an unreserved word or a quoted identifier.
func (p *parser) ident() (Ident, error) {
	tok := p.peek()
	if !p.isName(tok) {
		return Ident{}, p.unexpected()
	}
	p.i++
	return Ident{Name: tok.text, Pos: tok.pos}, nil
}

func (p *parser) isName(tok token) bool {
	return tok.kind == kIdent && (tok.quoted || !reserved[tok.text])
}

func (p *parser) peek() token { return p.toks[p.i] }

func (p *parser) next() token {
	tok := p.toks[p.i]
	p.i++
	return tok
}

// keyword consumes the next token if it is the unquoted word kw.
func (p *parser) keyword(kw string) bool {
	tok := p.peek()
	if tok.kind == kIdent && !tok.quoted && tok.text == kw {
		p.i++
		return true
	}
	return false
}

func (p *parser) expectKeyword(kw string) error {
	if !p.keyword(kw) {
		return p.unexpected()
	}
	return nil
}

// symbol consumes the next token if it is the symbol s.
func (p *parser) symbol(s string) bool {
	tok := p.peek()
	if tok.kind == kSymbol && tok.text == s {
		p.i++
		return true
	}
	return false
}

func (p *parser) expectSymbol(s string) error {
	if !p.symbol(s) {
		return p.unexpected()
	}
	return nil
}

// unexpected reports the next token the way PostgreSQL does.
func (p *parser) unexpected() *sqlerr.Error {
	tok := p.peek()
	if tok.kind == kEOF {
		return syntaxError(tok.pos, "syntax error at end of input")
	}
	return syntaxError(tok.pos, "syntax error at or near %q", p.sql[tok.pos:tok.end])
}
