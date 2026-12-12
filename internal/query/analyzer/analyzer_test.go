package analyzer

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/query/parser"
	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// newCatalog returns a catalog with users(id INT NOT NULL, old TEXT dropped, name TEXT, score FLOAT DEFAULT 1.5).
func newCatalog(t *testing.T) *catalog.Catalog {
	t.Helper()
	fsys := vfs.NewMem()
	if err := catalog.Init(fsys); err != nil {
		t.Fatal(err)
	}
	c, err := catalog.Open(fsys)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if _, err := c.CreateTable("users", []catalog.Column{
		{Name: "id", Type: types.Int, NotNull: true},
		{Name: "old", Type: types.Text, Dropped: true},
		{Name: "name", Type: types.Text},
		{Name: "score", Type: types.Float, Default: types.NewFloat(1.5)},
	}); err != nil {
		t.Fatal(err)
	}
	return c
}

func analyze(t *testing.T, c *catalog.Catalog, sql string) (Statement, error) {
	t.Helper()
	stmts, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("Parse(%q): %v", sql, err)
	}
	return Analyze(c, stmts[0])
}

func mustAnalyze(t *testing.T, c *catalog.Catalog, sql string) Statement {
	t.Helper()
	st, err := analyze(t, c, sql)
	if err != nil {
		t.Fatalf("Analyze(%q): %v", sql, err)
	}
	return st
}

// rowString prints a row of constants as "1|Ann|NULL", with the type of every value checked against want.
func rowString(t *testing.T, row []Expr, want []types.Type) string {
	t.Helper()
	var parts []string
	for i, e := range row {
		c, ok := e.(*ConstExpr)
		if !ok {
			t.Fatalf("value %d is %T, want a constant", i, e)
		}
		if c.Unknown || c.Value.Type() != want[i] {
			t.Errorf("value %d has type %s (unknown %v), want %s", i, c.Value.Type(), c.Unknown, want[i])
		}
		parts = append(parts, c.Value.String())
	}
	return strings.Join(parts, "|")
}

func TestCreateTable(t *testing.T) {
	c := newCatalog(t)
	st := mustAnalyze(t, c, "create table t (a int not null, b text)").(*CreateTable)
	if st.Name != "t" || len(st.Columns) != 2 || !st.Columns[0].NotNull || st.Columns[1].Type != types.Text {
		t.Errorf("got %+v", st)
	}
}

func TestSelectStar(t *testing.T) {
	c := newCatalog(t)
	st := mustAnalyze(t, c, "select * from users").(*Select)
	var got []string
	for _, out := range st.Output {
		col := out.Expr.(*ColumnExpr)
		got = append(got, out.Name+":"+col.T.String()+":"+string(rune('0'+col.Index)))
	}
	if strings.Join(got, " ") != "id:INT:0 name:TEXT:1 score:FLOAT:2" {
		t.Errorf("SELECT * gave %v; the dropped column must be skipped and indexes count live columns", got)
	}
}

func TestSelectList(t *testing.T) {
	c := newCatalog(t)
	st := mustAnalyze(t, c, `select score, name as "Who", id i, 42, null from users`).(*Select)
	wantNames := []string{"score", "Who", "i", "?column?", "?column?"}
	wantTypes := []types.Type{types.Float, types.Text, types.Int, types.Int, types.Text}
	for i, out := range st.Output {
		if out.Name != wantNames[i] || out.Expr.Type() != wantTypes[i] {
			t.Errorf("output %d = %s %s, want %s %s", i, out.Name, out.Expr.Type(), wantNames[i], wantTypes[i])
		}
	}
	if idx := st.Output[1].Expr.(*ColumnExpr).Index; idx != 1 {
		t.Errorf("name resolved to live index %d, want 1", idx)
	}
}

func TestInsert(t *testing.T) {
	c := newCatalog(t)
	liveTypes := []types.Type{types.Int, types.Text, types.Float}
	tests := []struct {
		sql  string
		rows []string
	}{
		{"insert into users values (1, 'Ann', 9.5)", []string{"1|Ann|9.5"}},
		{"insert into users values (1, 'Ann', 2)", []string{"1|Ann|2"}},
		{"insert into users values (1)", []string{"1|NULL|1.5"}},
		{"insert into users (name, id) values ('Bob', 2), ('Cy', 3)", []string{"2|Bob|1.5", "3|Cy|1.5"}},
		{"insert into users (id, score) values ('7', '2.5')", []string{"7|NULL|2.5"}},
		{"insert into users values (1, null, null)", []string{"1|NULL|NULL"}},
	}
	for _, tt := range tests {
		st := mustAnalyze(t, c, tt.sql).(*Insert)
		var got []string
		for _, row := range st.Rows {
			got = append(got, rowString(t, row, liveTypes))
		}
		if strings.Join(got, ",") != strings.Join(tt.rows, ",") {
			t.Errorf("%s\n got  %v\n want %v", tt.sql, got, tt.rows)
		}
	}
}

func TestErrors(t *testing.T) {
	c := newCatalog(t)
	tests := []struct {
		sql  string
		code sqlerr.Code
		msg  string
		pos  int
	}{
		{"select * from nope", sqlerr.UndefinedTable, `relation "nope" does not exist`, 14},
		{"select agee from users", sqlerr.UndefinedColumn, `column "agee" does not exist`, 7},
		{"select old from users", sqlerr.UndefinedColumn, `column "old" does not exist`, 7},
		{"insert into nope values (1)", sqlerr.UndefinedTable, `relation "nope" does not exist`, 12},
		{"insert into users (id, nope) values (1, 2)", sqlerr.UndefinedColumn, `column "nope" of relation "users" does not exist`, 23},
		{"insert into users (id, id) values (1, 2)", sqlerr.DuplicateColumn, `column "id" specified more than once`, 23},
		{"insert into users values (1, 'a', 1.5, 4)", sqlerr.SyntaxError, "INSERT has more expressions than target columns", 39},
		{"insert into users (id, name) values (1)", sqlerr.SyntaxError, "INSERT has more target columns than expressions", 23},
		{"insert into users (id) values (1, 2)", sqlerr.SyntaxError, "INSERT has more expressions than target columns", 34},
		{"insert into users (id) values (1), (2, 3)", sqlerr.SyntaxError, "VALUES lists must all be the same length", 36},
		{"insert into users (id) values (true)", sqlerr.DatatypeMismatch, `column "id" is of type INT but expression is of type BOOL`, 31},
		{"insert into users (id) values ('abc')", sqlerr.InvalidTextRepresentation, `invalid input syntax for type INT: "abc"`, 31},
		{"insert into users (id) values (id)", sqlerr.UndefinedColumn, `column "id" does not exist`, 31},
		{"create table users (a int)", sqlerr.DuplicateTable, `relation "users" already exists`, 13},
		{"create table t (a int, b text, a bool)", sqlerr.DuplicateColumn, `column "a" specified more than once`, 31},
		{"create table " + strings.Repeat("x", 64) + " (a int)", sqlerr.NameTooLong, `identifier "` + strings.Repeat("x", 64) + `" is too long, at most 63 bytes`, 13},
	}
	for _, tt := range tests {
		_, err := analyze(t, c, tt.sql)
		var serr *sqlerr.Error
		if !errors.As(err, &serr) {
			t.Errorf("%s: err = %v, want a *sqlerr.Error", tt.sql, err)
			continue
		}
		if serr.Code != tt.code || serr.Msg != tt.msg || serr.Pos != tt.pos {
			t.Errorf("%s\n got  %s %q at %d\n want %s %q at %d", tt.sql, serr.Code, serr.Msg, serr.Pos, tt.code, tt.msg, tt.pos)
		}
	}
}

// brokenCatalog fails every lookup the way a corrupt catalog does.
type brokenCatalog struct{}

func (brokenCatalog) Table(string) (*catalog.Table, error) {
	return nil, catalog.ErrCorrupt
}

func TestCorruptCatalog(t *testing.T) {
	stmts, err := parser.Parse("select * from users")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Analyze(brokenCatalog{}, stmts[0])
	var serr *sqlerr.Error
	if !errors.As(err, &serr) || serr.Code != sqlerr.DataCorrupted || !errors.Is(err, catalog.ErrCorrupt) {
		t.Errorf("err = %v, want XX001 wrapping catalog.ErrCorrupt", err)
	}
}

// describe prints an analyzed expression with the type of every node, such as "(id:INT + 1.0:FLOAT):FLOAT".
func describe(e Expr) string {
	switch e := e.(type) {
	case *ColumnExpr:
		return e.Name + ":" + e.T.String()
	case *ConstExpr:
		if e.Value.IsNull() {
			return "NULL:" + e.Value.Type().String()
		}
		return e.Value.String() + ":" + e.Value.Type().String()
	case *CastExpr:
		return "cast(" + describe(e.Expr) + "):" + e.T.String()
	case *BinaryExpr:
		return "(" + describe(e.Left) + " " + e.Op + " " + describe(e.Right) + "):" + e.T.String()
	case *UnaryExpr:
		return "(" + e.Op + " " + describe(e.Expr) + "):" + e.T.String()
	case *IsNullExpr:
		if e.Not {
			return "(" + describe(e.Expr) + " IS NOT NULL)"
		}
		return "(" + describe(e.Expr) + " IS NULL)"
	case *InExpr:
		var items []string
		for _, x := range e.List {
			items = append(items, describe(x))
		}
		op := " IN "
		if e.Not {
			op = " NOT IN "
		}
		return "(" + describe(e.Expr) + op + "[" + strings.Join(items, ", ") + "])"
	case *LikeExpr:
		op := " LIKE "
		if e.Not {
			op = " NOT LIKE "
		}
		return "(" + describe(e.Expr) + op + describe(e.Pattern) + ")"
	}
	return "?"
}

func TestInAndLikeTypes(t *testing.T) {
	c := newCatalog(t)
	tests := map[string]string{
		"id in (1, 2)":       "(id:INT IN [1:INT, 2:INT])",
		"id in (1, 2.5)":     "(cast(id:INT):FLOAT IN [1:FLOAT, 2.5:FLOAT])",
		"id in ('3', null)":  "(id:INT IN [3:INT, NULL:INT])",
		"score not in (1)":   "(score:FLOAT NOT IN [1:FLOAT])",
		"'a' in ('a', 'b')":  "(a:TEXT IN [a:TEXT, b:TEXT])",
		"name like 'A%'":     "(name:TEXT LIKE A%:TEXT)",
		"name not like name": "(name:TEXT NOT LIKE name:TEXT)",
		"null like 'x'":      "(NULL:TEXT LIKE x:TEXT)",
	}
	for expr, want := range tests {
		st := mustAnalyze(t, c, "select "+expr+" from users").(*Select)
		if got := describe(st.Output[0].Expr); got != want {
			t.Errorf("%s\n got  %s\n want %s", expr, got, want)
		}
	}
	errs := []struct {
		sql  string
		code sqlerr.Code
		msg  string
	}{
		{"select name in (1, 2) from users", sqlerr.UndefinedFunction, "operator does not exist: TEXT = INT"},
		{"select id in ('a') from users", sqlerr.InvalidTextRepresentation, `invalid input syntax for type INT: "a"`},
		{"select id like '1%' from users", sqlerr.UndefinedFunction, "operator does not exist: INT LIKE TEXT"},
		{"select name like 1 from users", sqlerr.UndefinedFunction, "operator does not exist: TEXT LIKE INT"},
	}
	for _, tt := range errs {
		_, err := analyze(t, c, tt.sql)
		var serr *sqlerr.Error
		if !errors.As(err, &serr) || serr.Code != tt.code || serr.Msg != tt.msg {
			t.Errorf("%s\n got  %s\n want %s %q", tt.sql, describeErr(err), tt.code, tt.msg)
		}
	}
}

func TestExpressionTypes(t *testing.T) {
	c := newCatalog(t)
	tests := map[string]string{
		"id + 1":                  "(id:INT + 1:INT):INT",
		"id + 1.5":                "(cast(id:INT):FLOAT + 1.5:FLOAT):FLOAT",
		"score * 2":               "(score:FLOAT * 2:FLOAT):FLOAT",
		"id / 2":                  "(id:INT / 2:INT):INT",
		"id % 2":                  "(id:INT % 2:INT):INT",
		"-id":                     "(- id:INT):INT",
		"+score":                  "score:FLOAT",
		"name = 'x'":              "(name:TEXT = x:TEXT):BOOL",
		"id = '5'":                "(id:INT = 5:INT):BOOL",
		"'5' < id":                "(5:INT < id:INT):BOOL",
		"id > score":              "(cast(id:INT):FLOAT > score:FLOAT):BOOL",
		"id = null":               "(id:INT = NULL:INT):BOOL",
		"null = null":             "(NULL:TEXT = NULL:TEXT):BOOL",
		"name is null":            "(name:TEXT IS NULL)",
		"null is not null":        "(NULL:TEXT IS NOT NULL)",
		"not (id = 1)":            "(NOT (id:INT = 1:INT):BOOL):BOOL",
		"id = 1 and 't'":          "((id:INT = 1:INT):BOOL AND t:BOOL):BOOL",
		"id = 1 or null":          "((id:INT = 1:INT):BOOL OR NULL:BOOL):BOOL",
		"true <> false":           "(t:BOOL <> f:BOOL):BOOL",
		"'abc'":                   "abc:TEXT",
		"null":                    "NULL:TEXT",
		"id * 2 + score / 4 >= 1": "((cast((id:INT * 2:INT):INT):FLOAT + (score:FLOAT / 4:FLOAT):FLOAT):FLOAT >= 1:FLOAT):BOOL",
	}
	for expr, want := range tests {
		st := mustAnalyze(t, c, "select "+expr+" from users").(*Select)
		if got := describe(st.Output[0].Expr); got != want {
			t.Errorf("%s\n got  %s\n want %s", expr, got, want)
		}
	}
}

func TestOutputNames(t *testing.T) {
	c := newCatalog(t)
	st := mustAnalyze(t, c, "select id, id + 1, -id, id + 1 as next from users").(*Select)
	var names []string
	for _, out := range st.Output {
		names = append(names, out.Name)
	}
	if got := strings.Join(names, ","); got != "id,?column?,?column?,next" {
		t.Errorf("output names = %s", got)
	}
}

func TestWhere(t *testing.T) {
	c := newCatalog(t)
	st := mustAnalyze(t, c, "select id from users where score > 1 and name is not null").(*Select)
	if got := describe(st.Where); got != "((score:FLOAT > 1:FLOAT):BOOL AND (name:TEXT IS NOT NULL)):BOOL" {
		t.Errorf("WHERE = %s", got)
	}
	for _, where := range []string{"null", "'yes'", "true"} {
		st := mustAnalyze(t, c, "select id from users where "+where).(*Select)
		if st.Where.Type() != types.Bool {
			t.Errorf("WHERE %s has type %s", where, st.Where.Type())
		}
	}
	if st := mustAnalyze(t, c, "select id from users").(*Select); st.Where != nil {
		t.Error("no WHERE, but Where is set")
	}
}

func TestInsertExpressions(t *testing.T) {
	c := newCatalog(t)
	st := mustAnalyze(t, c, "insert into users values (2 * 3, 'x', 1 + 1)").(*Insert)
	got := describe(st.Rows[0][0]) + " | " + describe(st.Rows[0][2])
	if want := "(2:INT * 3:INT):INT | cast((1:INT + 1:INT):INT):FLOAT"; got != want {
		t.Errorf("row = %s, want %s", got, want)
	}
}

func TestExpressionErrors(t *testing.T) {
	c := newCatalog(t)
	tests := []struct {
		sql  string
		code sqlerr.Code
		msg  string
		pos  int
	}{
		{"select name + 1 from users", sqlerr.UndefinedFunction, "operator does not exist: TEXT + INT", 12},
		{"select score % 2 from users", sqlerr.UndefinedFunction, "operator does not exist: FLOAT % INT", 13},
		{"select name < 5 from users", sqlerr.UndefinedFunction, "operator does not exist: TEXT < INT", 12},
		{"select true + 1 from users", sqlerr.UndefinedFunction, "operator does not exist: BOOL + INT", 12},
		{"select -name from users", sqlerr.UndefinedFunction, "operator does not exist: - TEXT", 7},
		{"select 'a' + 'b' from users", sqlerr.UndefinedFunction, "operator does not exist: TEXT + TEXT", 11},
		{"select id and true from users", sqlerr.DatatypeMismatch, "argument of AND must be type BOOL, not type INT", 7},
		{"select not 5 from users", sqlerr.DatatypeMismatch, "argument of NOT must be type BOOL, not type INT", 11},
		{"select id from users where id", sqlerr.DatatypeMismatch, "argument of WHERE must be type BOOL, not type INT", 27},
		{"select id from users where id = 'abc'", sqlerr.InvalidTextRepresentation, `invalid input syntax for type INT: "abc"`, 32},
		{"select id from users where nope > 1", sqlerr.UndefinedColumn, `column "nope" does not exist`, 27},
	}
	for _, tt := range tests {
		_, err := analyze(t, c, tt.sql)
		var serr *sqlerr.Error
		if !errors.As(err, &serr) || serr.Code != tt.code || serr.Msg != tt.msg || serr.Pos != tt.pos {
			t.Errorf("%s\n got  %v\n want %s %q at %d", tt.sql, describeErr(err), tt.code, tt.msg, tt.pos)
		}
	}
}

func describeErr(err error) string {
	var serr *sqlerr.Error
	if errors.As(err, &serr) {
		return fmt.Sprintf("%s %q at %d", serr.Code, serr.Msg, serr.Pos)
	}
	return fmt.Sprintf("non-SQL error: %v", err)
}

func TestAssignmentCasts(t *testing.T) {
	c := newCatalog(t)
	if _, err := c.CreateTable("m", []catalog.Column{{Name: "n", Type: types.Int}, {Name: "s", Type: types.Text}}); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		sql  string
		want string
	}{
		{"insert into m values (2.5, 42)", "3:INT | 42:TEXT"},
		{"insert into m values (-2.5, 1.5)", "-3:INT | 1.5:TEXT"},
		{"insert into m values (3.49, true)", "3:INT | true:TEXT"},
		{"insert into m values (1e3, false)", "1000:INT | false:TEXT"},
		{"insert into m values (1 + 1.5, 2 * 3)", "cast((1:FLOAT + 1.5:FLOAT):FLOAT):INT | cast((2:INT * 3:INT):INT):TEXT"},
		{"insert into m values (null, null)", "NULL:INT | NULL:TEXT"},
	}
	for _, tt := range tests {
		st := mustAnalyze(t, c, tt.sql).(*Insert)
		got := describe(st.Rows[0][0]) + " | " + describe(st.Rows[0][1])
		if got != tt.want {
			t.Errorf("%s\n got  %s\n want %s", tt.sql, got, tt.want)
		}
	}
	cast := mustAnalyze(t, c, "insert into m values (1 + 1.5, 'x')").(*Insert).Rows[0][0].(*CastExpr)
	if cast.Rounding != types.HalfAwayFromZero {
		t.Error("an expression of FLOAT literals must round like a numeric, half away from zero")
	}
}

func TestReadsFloatColumn(t *testing.T) {
	score := &ColumnExpr{Name: "score", T: types.Float}
	id := &ColumnExpr{Name: "id", T: types.Int}
	if !readsFloatColumn(&BinaryExpr{Op: "*", Left: score, Right: &ConstExpr{Value: types.NewFloat(2)}, T: types.Float}) {
		t.Error("score * 2 reads a FLOAT column")
	}
	if readsFloatColumn(&BinaryExpr{Op: "+", Left: &CastExpr{Expr: id, T: types.Float}, Right: &ConstExpr{Value: types.NewFloat(0.5)}, T: types.Float}) {
		t.Error("id + 0.5 reads no FLOAT column: it is a numeric in PostgreSQL")
	}
}

func TestAssignmentCastErrors(t *testing.T) {
	c := newCatalog(t)
	tests := []struct {
		sql  string
		code sqlerr.Code
		msg  string
	}{
		{"insert into users (id) values (1e19)", sqlerr.NumericValueOutOfRange, "INT out of range"},
		{"insert into users (id) values ('99999999999999999999')", sqlerr.NumericValueOutOfRange, `value "99999999999999999999" is out of range for type INT`},
		{"insert into users (score) values ('1e-400')", sqlerr.NumericValueOutOfRange, `"1e-400" is out of range for type FLOAT`},
		{"insert into users (score) values ('1_000')", sqlerr.InvalidTextRepresentation, `invalid input syntax for type FLOAT: "1_000"`},
		{"insert into users (id) values (true)", sqlerr.DatatypeMismatch, `column "id" is of type INT but expression is of type BOOL`},
	}
	for _, tt := range tests {
		_, err := analyze(t, c, tt.sql)
		var serr *sqlerr.Error
		if !errors.As(err, &serr) || serr.Code != tt.code || serr.Msg != tt.msg {
			t.Errorf("%s\n got  %s\n want %s %q", tt.sql, describeErr(err), tt.code, tt.msg)
		}
	}
}

func TestDeparse(t *testing.T) {
	c := newCatalog(t)
	if _, err := c.CreateTable("q", []catalog.Column{{Name: "Mixed Case", Type: types.Text}, {Name: "n", Type: types.Int}}); err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		`select n + 1.5 from q`:                    "(n::FLOAT + 1.5)",
		`select -n * 2 from q`:                     "((- n) * 2)",
		`select "Mixed Case" like 'it''s%' from q`: `("Mixed Case" LIKE 'it''s%')`,
		`select n not in (1, null) from q`:         "(n NOT IN (1, NULL))",
		`select not (n is not null) from q`:        "(NOT (n IS NOT NULL))",
		`select n = 1 or true and false from q`:    "((n = 1) OR (true AND false))",
		`select 'x' from q`:                        "'x'",
		`select null from q`:                       "NULL",
	}
	for sql, want := range tests {
		st := mustAnalyze(t, c, sql).(*Select)
		if got := Deparse(st.Output[0].Expr); got != want {
			t.Errorf("%s\n got  %s\n want %s", sql, got, want)
		}
	}
}

func TestExplainOnlySelect(t *testing.T) {
	c := newCatalog(t)
	if st, ok := mustAnalyze(t, c, "explain select id from users").(*Explain); !ok || st.Query.Table.Name != "users" {
		t.Errorf("EXPLAIN SELECT analyzed as %#v", st)
	}
	_, err := analyze(t, c, "explain insert into users values (1)")
	var serr *sqlerr.Error
	if !errors.As(err, &serr) || serr.Code != sqlerr.FeatureNotSupported || serr.Pos != 8 {
		t.Errorf("EXPLAIN INSERT: %s, want 0A000 at 8", describeErr(err))
	}
	if _, err := analyze(t, c, "explain select nope from users"); err == nil {
		t.Error("EXPLAIN of a query with an unknown column: no error")
	}
}

func TestDeparseSpecialFloats(t *testing.T) {
	tests := map[float64]string{
		math.Inf(1):  "'Infinity'::FLOAT",
		math.Inf(-1): "'-Infinity'::FLOAT",
		-2.5:         "-2.5",
	}
	for f, want := range tests {
		if got := Deparse(&ConstExpr{Value: types.NewFloat(f)}); got != want {
			t.Errorf("Deparse(%v) = %s, want %s", f, got, want)
		}
	}
	if got := Deparse(&ConstExpr{Value: types.NewFloat(math.NaN())}); got != "'NaN'::FLOAT" {
		t.Errorf("Deparse(NaN) = %s", got)
	}
}

func TestAlterErrors(t *testing.T) {
	c := newCatalog(t)
	tests := []struct {
		sql  string
		code sqlerr.Code
		msg  string
	}{
		{"drop table nope", sqlerr.UndefinedTable, `relation "nope" does not exist`},
		{"drop table gabe_tables", sqlerr.InsufficientPrivilege, `permission denied: "gabe_tables" is a system catalog`},
		{"alter table gabe_columns drop name", sqlerr.InsufficientPrivilege, `permission denied: "gabe_columns" is a system catalog`},
		{"alter table users add name text", sqlerr.DuplicateColumn, `column "name" of relation "users" already exists`},
		{"alter table users drop old", sqlerr.UndefinedColumn, `column "old" of relation "users" does not exist`},
		{"alter table users rename nope to x", sqlerr.UndefinedColumn, `column "nope" of relation "users" does not exist`},
		{"alter table users rename id to name", sqlerr.DuplicateColumn, `column "name" of relation "users" already exists`},
		{"alter table users add x int default 'abc'", sqlerr.InvalidTextRepresentation, `invalid input syntax for type INT: "abc"`},
		{"alter table users add x int default id", sqlerr.FeatureNotSupported, "cannot use column reference in DEFAULT expression"},
		{"create table d (a int, b int default 1 + -a)", sqlerr.FeatureNotSupported, "cannot use column reference in DEFAULT expression"},
		{"create table d (a int, b bool default 1 in (2, a))", sqlerr.FeatureNotSupported, "cannot use column reference in DEFAULT expression"},
		{"create table t (a bool default 1)", sqlerr.DatatypeMismatch, `column "a" is of type BOOL but expression is of type INT`},
	}
	for _, tt := range tests {
		_, err := analyze(t, c, tt.sql)
		var serr *sqlerr.Error
		if !errors.As(err, &serr) || serr.Code != tt.code || serr.Msg != tt.msg {
			t.Errorf("%s\n got  %s\n want %s %q", tt.sql, describeErr(err), tt.code, tt.msg)
		}
	}
	if st := mustAnalyze(t, c, "drop table if exists nope").(*DropTable); !st.Missing {
		t.Error("DROP TABLE IF EXISTS of a missing table is not marked Missing")
	}
	if _, err := analyze(t, c, "drop table if exists gabe_tables"); err == nil {
		t.Error("DROP TABLE IF EXISTS gabe_tables: no error")
	}
}
