package analyzer

import (
	"errors"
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

// rowString prints values as "1|Ann|NULL", with the type of every value checked against want.
func rowString(t *testing.T, row []types.Value, want []types.Type) string {
	t.Helper()
	var parts []string
	for i, v := range row {
		if v.Type() != want[i] {
			t.Errorf("value %d has type %s, want %s", i, v.Type(), want[i])
		}
		parts = append(parts, v.String())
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
		{"insert into users (id) values (1.5)", sqlerr.DatatypeMismatch, `column "id" is of type INT but expression is of type FLOAT`, 31},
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
