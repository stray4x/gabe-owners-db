package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

func newEngine(t *testing.T, fsys vfs.FS) *Engine {
	t.Helper()
	if err := catalog.Init(fsys); err != nil {
		t.Fatal(err)
	}
	return mustOpen(t, fsys)
}

func mustOpen(t *testing.T, fsys vfs.FS) *Engine {
	t.Helper()
	e, err := Open(fsys)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func mustExec(t *testing.T, e *Engine, sql string) []*Result {
	t.Helper()
	results, err := e.Exec(sql)
	if err != nil {
		t.Fatalf("Exec(%q): %v", sql, err)
	}
	return results
}

// query runs one SELECT and prints its header and rows as "a|b" lines.
func query(t *testing.T, e *Engine, sql string) string {
	t.Helper()
	results := mustExec(t, e, sql)
	if len(results) != 1 {
		t.Fatalf("Exec(%q) gave %d results, want 1", sql, len(results))
	}
	res := results[0]
	var header []string
	for _, c := range res.Columns {
		header = append(header, c.Name)
	}
	lines := []string{strings.Join(header, "|")}
	for _, row := range res.Rows {
		var parts []string
		for _, v := range row {
			parts = append(parts, v.String())
		}
		lines = append(lines, strings.Join(parts, "|"))
	}
	return strings.Join(lines, "\n")
}

func expectCode(t *testing.T, err error, code sqlerr.Code) {
	t.Helper()
	var serr *sqlerr.Error
	if !errors.As(err, &serr) || serr.Code != code {
		t.Errorf("err = %v, want SQLSTATE %s", err, code)
	}
}

func TestCreateInsertSelect(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()

	results := mustExec(t, e, `
		CREATE TABLE users (id INT NOT NULL, name TEXT, score FLOAT);
		INSERT INTO users VALUES (1, 'Ann', 9.5), (2, 'Bob', NULL);
		INSERT INTO users (name, id) VALUES ('Cy', 3);
	`)
	var tags []string
	for _, r := range results {
		tags = append(tags, r.Tag)
	}
	if got := strings.Join(tags, ", "); got != "CREATE TABLE, INSERT 0 2, INSERT 0 1" {
		t.Errorf("tags = %s", got)
	}

	want := "id|name|score\n1|Ann|9.5\n2|Bob|NULL\n3|Cy|NULL"
	if got := query(t, e, "SELECT * FROM users"); got != want {
		t.Errorf("SELECT *:\n%s\nwant:\n%s", got, want)
	}
	want = "who|id|?column?\nAnn|1|t\nBob|2|t\nCy|3|t"
	if got := query(t, e, "select name as who, id, true from users"); got != want {
		t.Errorf("SELECT list:\n%s\nwant:\n%s", got, want)
	}

	res := mustExec(t, e, "select score from users")[0]
	if res.Tag != "SELECT 3" || res.Columns[0].Type != types.Float {
		t.Errorf("result = tag %q, columns %+v", res.Tag, res.Columns)
	}
}

func TestDataSurvivesReopen(t *testing.T) {
	fsys := vfs.NewOS(t.TempDir())
	e := newEngine(t, fsys)
	mustExec(t, e, "create table t (a int, b text); insert into t values (1, 'x'), (2, 'y')")
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}

	e = mustOpen(t, fsys)
	defer e.Close()
	if got := query(t, e, "select b, a from t"); got != "b|a\nx|1\ny|2" {
		t.Errorf("after reopening:\n%s", got)
	}
}

func TestCatalogTablesAreQueryable(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, "create table t (a int)")
	want := "relnum|name\n1|gabe_tables\n2|gabe_columns\n16384|t"
	if got := query(t, e, "select * from gabe_tables"); got != want {
		t.Errorf("gabe_tables:\n%s\nwant:\n%s", got, want)
	}
}

func TestNotNull(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, "create table t (id int not null, name text)")

	_, err := e.Exec("insert into t values (1, 'a'), (null, 'b')")
	expectCode(t, err, sqlerr.NotNullViolation)
	if err != nil && err.Error() != `null value in column "id" of relation "t" violates not-null constraint` {
		t.Errorf("message = %q", err.Error())
	}
	_, err = e.Exec("insert into t (name) values ('c')")
	expectCode(t, err, sqlerr.NotNullViolation)
	if got := query(t, e, "select * from t"); got != "id|name" {
		t.Errorf("a failed INSERT left rows behind:\n%s", got)
	}
}

func TestRowTooBig(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, "create table t (a text)")
	_, err := e.Exec("insert into t values ('" + strings.Repeat("x", 9000) + "')")
	expectCode(t, err, sqlerr.ProgramLimitExceeded)
	mustExec(t, e, "insert into t values ('"+strings.Repeat("x", 8000)+"')")
}

func TestErrorsHaveCodes(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, "create table t (a int)")
	tests := []struct {
		sql  string
		code sqlerr.Code
	}{
		{"selec 1", sqlerr.SyntaxError},
		{"select * from nope", sqlerr.UndefinedTable},
		{"create table t (b int)", sqlerr.DuplicateTable},
		{"insert into t values ('x')", sqlerr.InvalidTextRepresentation},
	}
	for _, tt := range tests {
		_, err := e.Exec(tt.sql)
		expectCode(t, err, tt.code)
	}
}

func TestStopsAtFirstError(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	results, err := e.Exec("create table t (a int); insert into nope values (1); insert into t values (1)")
	expectCode(t, err, sqlerr.UndefinedTable)
	if len(results) != 1 || results[0].Tag != "CREATE TABLE" {
		t.Errorf("results before the error = %d", len(results))
	}
	if got := query(t, e, "select * from t"); got != "a" {
		t.Errorf("the statement after the error ran:\n%s", got)
	}
}

func TestCorruptTableIsXX001(t *testing.T) {
	fsys := vfs.NewMem()
	e := newEngine(t, fsys)
	defer e.Close()
	mustExec(t, e, "create table t (a int); insert into t values (1)")
	f, err := fsys.Open("base/16384")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteAt([]byte{9}, 20); err != nil {
		t.Fatal(err)
	}
	_, err = e.Exec("select * from t")
	expectCode(t, err, sqlerr.DataCorrupted)
}
