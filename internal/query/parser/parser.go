// Package parser turns SQL text into a tree of statements (an AST) by recursive descent.
package parser

import (
	"strconv"
	"strings"

	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// syntaxError returns a SQLSTATE 42601 error at byte offset pos.
func syntaxError(pos int, format string, args ...any) *sqlerr.Error {
	return sqlerr.New(sqlerr.SyntaxError, pos, format, args...)
}

// reserved words cannot be used as names unless quoted, as in PostgreSQL.
var reserved = map[string]bool{
	"and": true, "as": true, "column": true, "create": true, "default": true, "distinct": true, "false": true, "from": true,
	"group": true, "having": true, "in": true, "insert": true, "into": true, "is": true,
	"join": true, "left": true, "like": true, "limit": true, "not": true, "null": true,
	"offset": true, "on": true, "or": true, "order": true, "select": true, "table": true,
	"to": true, "true": true, "values": true, "where": true,
}

// typeNames maps SQL type names to our types; DOUBLE PRECISION is handled separately.
var typeNames = map[string]types.Type{
	"int": types.Int, "integer": types.Int, "bigint": types.Int, "int8": types.Int,
	"float": types.Float, "float8": types.Float,
	"text": types.Text,
	"bool": types.Bool, "boolean": types.Bool,
}

// maxDepth limits how deeply expressions nest, so a hostile query cannot overflow the stack.
const maxDepth = 1000

type parser struct {
	sql   string
	toks  []token
	i     int
	depth int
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
	case p.keyword("drop"):
		if err := p.expectKeyword("table"); err != nil {
			return nil, err
		}
		st := &DropTable{}
		if p.keyword("if") {
			if err := p.expectKeyword("exists"); err != nil {
				return nil, err
			}
			st.IfExists = true
		}
		var err error
		st.Table, err = p.ident()
		return st, err
	case p.keyword("alter"):
		if err := p.expectKeyword("table"); err != nil {
			return nil, err
		}
		return p.alterTable()
	case p.keyword("insert"):
		if err := p.expectKeyword("into"); err != nil {
			return nil, err
		}
		return p.insert()
	case p.keyword("select"):
		return p.selectStmt()
	case p.keyword("explain"):
		pos := p.peek().pos
		if p.isKeyword(p.peek(), "explain") {
			return nil, p.unexpected()
		}
		st, err := p.statement()
		if err != nil {
			return nil, err
		}
		return &Explain{Stmt: st, Pos: pos}, nil
	}
	return nil, p.unexpected()
}

// QuoteIdent writes name for SQL like PostgreSQL's quote_ident: bare only if it is [a-z_][a-z0-9_]* and not reserved.
func QuoteIdent(name string) string {
	bare := name != "" && !reserved[name] && !isDigit(name[0])
	for _, c := range []byte(name) {
		bare = bare && (c == '_' || isDigit(c) || ('a' <= c && c <= 'z'))
	}
	if bare {
		return name
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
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

// alterTable parses the rest of ALTER TABLE name ADD | DROP | RENAME [COLUMN] ...
func (p *parser) alterTable() (*AlterTable, error) {
	table, err := p.ident()
	if err != nil {
		return nil, err
	}
	st := &AlterTable{Table: table}
	switch {
	case p.keyword("add"):
		p.keyword("column")
		col, err := p.columnDef()
		if err != nil {
			return nil, err
		}
		st.Action = &AddColumn{Column: col}
	case p.keyword("drop"):
		p.keyword("column")
		col, err := p.ident()
		if err != nil {
			return nil, err
		}
		st.Action = &DropColumn{Column: col}
	case p.keyword("rename"):
		p.keyword("column")
		col, err := p.ident()
		if err != nil {
			return nil, err
		}
		if err := p.expectKeyword("to"); err != nil {
			return nil, err
		}
		newName, err := p.ident()
		if err != nil {
			return nil, err
		}
		st.Action = &RenameColumn{Column: col, NewName: newName}
	default:
		return nil, p.unexpected()
	}
	return st, nil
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
		case p.keyword("default"):
			if col.Default != nil {
				return ColumnDef{}, syntaxError(pos, "multiple default values specified for column %q", name.Name)
			}
			var err error
			if col.Default, err = p.expr(); err != nil {
				return ColumnDef{}, err
			}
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
	if p.keyword("where") {
		if st.Where, err = p.expr(); err != nil {
			return nil, err
		}
	}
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

// comparisons are the comparison operators; "!=" is another spelling of "<>".
var comparisons = map[string]string{"=": "=", "<>": "<>", "!=": "<>", "<": "<", "<=": "<=", ">": ">", ">=": ">="}

// expr parses an expression with PostgreSQL's precedence, lowest first: OR, AND, NOT, IS, comparison, + -, * / %, unary - +.
func (p *parser) expr() (Expr, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave(1)
	return p.orExpr()
}

// enter counts one more level of nesting and fails past maxDepth, as PostgreSQL's max_stack_depth does.
func (p *parser) enter() error {
	p.depth++
	if p.depth > maxDepth {
		return sqlerr.New(sqlerr.StatementTooComplex, p.peek().pos, "stack depth limit exceeded")
	}
	return nil
}

func (p *parser) leave(levels int) { p.depth -= levels }

func (p *parser) orExpr() (Expr, error) {
	return p.leftAssoc(p.andExpr, func() (string, int, bool) { return p.binaryKeyword("or", "OR") })
}

func (p *parser) andExpr() (Expr, error) {
	return p.leftAssoc(p.notExpr, func() (string, int, bool) { return p.binaryKeyword("and", "AND") })
}

func (p *parser) notExpr() (Expr, error) {
	pos := p.peek().pos
	if !p.keyword("not") {
		return p.isExpr()
	}
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave(1)
	e, err := p.notExpr()
	if err != nil {
		return nil, err
	}
	return &UnaryExpr{Op: "NOT", Expr: e, Pos: pos}, nil
}

func (p *parser) isExpr() (Expr, error) {
	e, err := p.comparison()
	if err != nil {
		return nil, err
	}
	levels := 0
	defer func() { p.leave(levels) }()
	for {
		pos := p.peek().pos
		if !p.keyword("is") {
			return e, nil
		}
		if err := p.enter(); err != nil {
			return nil, err
		}
		levels++
		not := p.keyword("not")
		if err := p.expectKeyword("null"); err != nil {
			return nil, err
		}
		e = &IsNullExpr{Expr: e, Not: not, Pos: pos}
	}
}

// comparison is not associative, as in PostgreSQL: a < b < c is a syntax error.
func (p *parser) comparison() (Expr, error) {
	left, err := p.inOrLike()
	if err != nil {
		return nil, err
	}
	op, pos, ok := p.comparisonOp()
	if !ok {
		return left, nil
	}
	right, err := p.inOrLike()
	if err != nil {
		return nil, err
	}
	if _, _, again := p.comparisonOp(); again {
		p.i--
		return nil, p.unexpected()
	}
	return &BinaryExpr{Op: op, Left: left, Right: right, OpPos: pos}, nil
}

// inOrLike parses x [NOT] IN (list) and x [NOT] LIKE pattern; like comparisons, they do not chain.
func (p *parser) inOrLike() (Expr, error) {
	left, err := p.additive()
	if err != nil {
		return nil, err
	}
	pos := p.peek().pos
	not := false
	// NOT is never the last token here, so the token after it always exists.
	if p.isKeyword(p.peek(), "not") {
		if next := p.toks[p.i+1]; p.isKeyword(next, "in") || p.isKeyword(next, "like") {
			p.i++
			not = true
		}
	}
	switch {
	case p.keyword("in"):
		list, err := p.exprList()
		if err != nil {
			return nil, err
		}
		left = &InExpr{Expr: left, List: list, Not: not, Pos: pos}
	case p.keyword("like"):
		pattern, err := p.additive()
		if err != nil {
			return nil, err
		}
		left = &LikeExpr{Expr: left, Pattern: pattern, Not: not, Pos: pos}
	default:
		return left, nil
	}
	if tok := p.peek(); p.isKeyword(tok, "in") || p.isKeyword(tok, "like") || p.isKeyword(tok, "not") {
		return nil, p.unexpected()
	}
	return left, nil
}

// exprList parses ( expr, expr, ... ) with at least one expression.
func (p *parser) exprList() ([]Expr, error) {
	if err := p.expectSymbol("("); err != nil {
		return nil, err
	}
	var list []Expr
	for {
		e, err := p.expr()
		if err != nil {
			return nil, err
		}
		list = append(list, e)
		if !p.symbol(",") {
			break
		}
	}
	return list, p.expectSymbol(")")
}

func (p *parser) additive() (Expr, error) {
	return p.leftAssoc(p.multiplicative, func() (string, int, bool) { return p.binarySymbol("+", "-") })
}

func (p *parser) multiplicative() (Expr, error) {
	return p.leftAssoc(p.unary, func() (string, int, bool) { return p.binarySymbol("*", "/", "%") })
}

func (p *parser) unary() (Expr, error) {
	tok := p.peek()
	if tok.kind != kSymbol || (tok.text != "-" && tok.text != "+") {
		return p.primary()
	}
	p.i++
	// A sign right before a number belongs to the literal, so -9223372036854775808 fits in INT.
	if n := p.peek(); n.kind == kInt || n.kind == kFloat {
		p.i++
		sign := ""
		if tok.text == "-" {
			sign = "-"
		}
		return p.number(n, sign, tok.pos)
	}
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave(1)
	e, err := p.unary()
	if err != nil {
		return nil, err
	}
	return &UnaryExpr{Op: tok.text, Expr: e, Pos: tok.pos}, nil
}

func (p *parser) primary() (Expr, error) {
	tok := p.peek()
	switch {
	case tok.kind == kInt || tok.kind == kFloat:
		p.i++
		return p.number(tok, "", tok.pos)
	case tok.kind == kString:
		p.i++
		return &Literal{Value: types.NewText(tok.text), Pos: tok.pos}, nil
	case p.symbol("("):
		e, err := p.expr()
		if err != nil {
			return nil, err
		}
		return e, p.expectSymbol(")")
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

// leftAssoc parses operand (op operand)* and groups it from the left: a - b - c is (a - b) - c.
func (p *parser) leftAssoc(operand func() (Expr, error), op func() (string, int, bool)) (Expr, error) {
	left, err := operand()
	if err != nil {
		return nil, err
	}
	// Each operator makes the tree one level deeper on the left, so it counts toward maxDepth too.
	levels := 0
	defer func() { p.leave(levels) }()
	for {
		name, pos, ok := op()
		if !ok {
			return left, nil
		}
		if err := p.enter(); err != nil {
			return nil, err
		}
		levels++
		right, err := operand()
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{Op: name, Left: left, Right: right, OpPos: pos}
	}
}

// binaryKeyword consumes the keyword kw and returns the operator name it stands for.
func (p *parser) binaryKeyword(kw, name string) (string, int, bool) {
	pos := p.peek().pos
	return name, pos, p.keyword(kw)
}

// binarySymbol consumes one of the symbols and returns it.
func (p *parser) binarySymbol(symbols ...string) (string, int, bool) {
	tok := p.peek()
	for _, s := range symbols {
		if p.symbol(s) {
			return s, tok.pos, true
		}
	}
	return "", 0, false
}

func (p *parser) comparisonOp() (string, int, bool) {
	tok := p.peek()
	if op, ok := comparisons[tok.text]; ok && tok.kind == kSymbol {
		p.i++
		return op, tok.pos, true
	}
	return "", 0, false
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
	if p.isKeyword(p.peek(), kw) {
		p.i++
		return true
	}
	return false
}

func (p *parser) isKeyword(tok token, kw string) bool {
	return tok.kind == kIdent && !tok.quoted && tok.text == kw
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
