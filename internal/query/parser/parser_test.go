package parser

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

func mustParse(t *testing.T, sql string) []Statement {
	t.Helper()
	stmts, err := Parse(sql)
	if err != nil {
		t.Fatalf("Parse(%q): %v", sql, err)
	}
	return stmts
}

func mustParseOne(t *testing.T, sql string) Statement {
	t.Helper()
	stmts := mustParse(t, sql)
	if len(stmts) != 1 {
		t.Fatalf("Parse(%q) gave %d statements, want 1", sql, len(stmts))
	}
	return stmts[0]
}

func check(t *testing.T, sql string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse(%q)\n got  %#v\n want %#v", sql, got, want)
	}
}

func TestCreateTable(t *testing.T) {
	sql := `CREATE TABLE Users (id INT NOT NULL, "Name" text, score double precision NULL, ok BOOLEAN)`
	check(t, sql, mustParseOne(t, sql), &CreateTable{
		Table: Ident{"users", 13},
		Columns: []ColumnDef{
			{Name: Ident{"id", 20}, Type: types.Int, NotNull: true},
			{Name: Ident{"Name", 37}, Type: types.Text},
			{Name: Ident{"score", 50}, Type: types.Float},
			{Name: Ident{"ok", 79}, Type: types.Bool},
		},
	})
}

func TestTypeNames(t *testing.T) {
	tests := map[string]types.Type{
		"int": types.Int, "INTEGER": types.Int, "bigint": types.Int, "int8": types.Int,
		"float": types.Float, "float8": types.Float, "double precision": types.Float,
		"text": types.Text, "bool": types.Bool, "boolean": types.Bool,
	}
	for name, want := range tests {
		st := mustParseOne(t, "create table t (a "+name+")").(*CreateTable)
		if got := st.Columns[0].Type; got != want {
			t.Errorf("type %q parsed as %s, want %s", name, got, want)
		}
	}
}

func TestInsert(t *testing.T) {
	sql := `insert into t (a, b) values (1, 'it''s'), (-2.5, NULL), (true, -9223372036854775808)`
	check(t, sql, mustParseOne(t, sql), &Insert{
		Table:   Ident{"t", 12},
		Columns: []Ident{{"a", 15}, {"b", 18}},
		Rows: [][]Expr{
			{&Literal{types.NewInt(1), 29}, &Literal{types.NewText("it's"), 32}},
			{&Literal{types.NewFloat(-2.5), 43}, &NullLiteral{49}},
			{&Literal{types.NewBool(true), 57}, &Literal{types.NewInt(math.MinInt64), 63}},
		},
	})
}

func TestInsertWithoutColumnList(t *testing.T) {
	st := mustParseOne(t, "INSERT INTO t VALUES (1)").(*Insert)
	if st.Columns != nil || len(st.Rows) != 1 {
		t.Errorf("got %#v", st)
	}
}

func TestSelect(t *testing.T) {
	sql := `SELECT *, a, b AS "Bee", c cee, 1 FROM t`
	check(t, sql, mustParseOne(t, sql), &Select{
		Items: []SelectItem{
			{Star: true, Pos: 7},
			{Pos: 10, Expr: &ColumnRef{"a", 10}},
			{Pos: 13, Expr: &ColumnRef{"b", 13}, Alias: "Bee"},
			{Pos: 25, Expr: &ColumnRef{"c", 25}, Alias: "cee"},
			{Pos: 32, Expr: &Literal{types.NewInt(1), 32}},
		},
		From: Ident{"t", 39},
	})
}

func TestSeveralStatements(t *testing.T) {
	stmts := mustParse(t, "create table t (a int); ; insert into t values (1);\n-- a comment\nselect a from t;")
	if len(stmts) != 3 {
		t.Fatalf("got %d statements, want 3", len(stmts))
	}
	if _, ok := stmts[2].(*Select); !ok {
		t.Errorf("third statement is %T, want *Select", stmts[2])
	}
	if stmts := mustParse(t, "  -- only a comment\n ;; "); len(stmts) != 0 {
		t.Errorf("empty input gave %d statements", len(stmts))
	}
}

func TestQuotedNames(t *testing.T) {
	st := mustParseOne(t, `select "select", "a""b", "Ünïcode", ünïcode from "Table"`).(*Select)
	var names []string
	for _, item := range st.Items {
		names = append(names, item.Expr.(*ColumnRef).Name)
	}
	if got := strings.Join(names, "|"); got != `select|a"b|Ünïcode|ünïcode` {
		t.Errorf("names = %s", got)
	}
	if st.From.Name != "Table" {
		t.Errorf("table = %q, want Table", st.From.Name)
	}
}

func TestNumbers(t *testing.T) {
	tests := []struct {
		sql  string
		want types.Value
	}{
		{"42", types.NewInt(42)},
		{"+7", types.NewInt(7)},
		{"1.5", types.NewFloat(1.5)},
		{".5", types.NewFloat(0.5)},
		{"1.", types.NewFloat(1)},
		{"1e3", types.NewFloat(1000)},
		{"2.5E-3", types.NewFloat(0.0025)},
	}
	for _, tt := range tests {
		st := mustParseOne(t, "insert into t values ("+tt.sql+")").(*Insert)
		lit, ok := st.Rows[0][0].(*Literal)
		if !ok || lit.Value.Type() != tt.want.Type() || types.Compare(lit.Value, tt.want) != 0 {
			t.Errorf("%s parsed as %#v, want %v", tt.sql, st.Rows[0][0], tt.want)
		}
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		sql string
		msg string
		pos int
	}{
		// FORM is taken as an alias of a, so the error is at t; PostgreSQL reports the same.
		{"SELECT a FORM t", `syntax error at or near "t"`, 14},
		{"SELECT a FROM", "syntax error at end of input", 13},
		{"select a from", "syntax error at end of input", 13},
		{"select from t", `syntax error at or near "from"`, 7},
		{"create table t (select int)", `syntax error at or near "select"`, 16},
		{"create table t (a varchar)", `type "varchar" does not exist`, 18},
		{"create table t (a int not null null)", `conflicting NULL/NOT NULL declarations for column "a"`, 31},
		{"create table t ()", `syntax error at or near ")"`, 16},
		{"insert into t values (1", "syntax error at end of input", 23},
		{"insert into t values (9223372036854775808)", "integer out of range: 9223372036854775808", 22},
		{"select 'abc from t", `unterminated quoted string at or near "'abc from t"`, 7},
		{`select "" from t`, `zero-length delimited identifier at or near "\"\""`, 7},
		{"select 12abc from t", `trailing junk after numeric literal at or near "12abc"`, 7},
		{"select a from t t2", `syntax error at or near "t2"`, 16},
		{"select # from t", `syntax error at or near "#"`, 7},
		{"drop table t", `syntax error at or near "drop"`, 0},
	}
	for _, tt := range tests {
		_, err := Parse(tt.sql)
		var perr *sqlerr.Error
		if !errors.As(err, &perr) {
			t.Errorf("Parse(%q): err = %v, want a *sqlerr.Error", tt.sql, err)
			continue
		}
		if perr.Msg != tt.msg || perr.Pos != tt.pos {
			t.Errorf("Parse(%q): error %q at %d, want %q at %d", tt.sql, perr.Msg, perr.Pos, tt.msg, tt.pos)
		}
		if want := codeFor(tt.msg); perr.Code != want {
			t.Errorf("Parse(%q): code %s, want %s", tt.sql, perr.Code, want)
		}
	}
}

// codeFor gives the SQLSTATE expected for an error message in TestErrors.
func codeFor(msg string) sqlerr.Code {
	switch {
	case strings.HasPrefix(msg, "type "):
		return sqlerr.UndefinedObject
	case strings.HasPrefix(msg, "integer out of range"):
		return sqlerr.NumericValueOutOfRange
	}
	return sqlerr.SyntaxError
}

// FuzzParse feeds arbitrary text: Parse must never panic and errors must point inside the text.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"create table t (a int not null, b text)",
		"insert into t (a, b) values (1, 'x'), (-2.5, null)",
		`select *, a as "A", b c from t; select 1 from t`,
		"select 'unterminated",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, sql string) {
		_, err := Parse(sql)
		var perr *sqlerr.Error
		if errors.As(err, &perr) && (perr.Pos < 0 || perr.Pos > len(sql)) {
			t.Fatalf("error %q at position %d, outside the %d-byte input", perr.Msg, perr.Pos, len(sql))
		}
	})
}
