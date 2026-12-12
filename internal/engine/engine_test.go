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

func TestWhere(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, `
		create table users (id int not null, name text, score float);
		insert into users values (1, 'Ann', 9.5), (2, 'Bob', null), (3, null, 2), (4, 'Dee', 7);
		insert into users values (2 + 3, 'Eve', 1.5 * 2);
	`)
	tests := []struct {
		sql  string
		want string
	}{
		{"select name from users where score > 5", "name\nAnn\nDee"},
		{"select id from users where name is null", "id\n3"},
		{"select id from users where id % 2 = 0 and score is not null", "id\n4"},
		{"select id from users where score < 5 or score is null", "id\n2\n3\n5"},
		{"select id from users where not (score > 5)", "id\n3\n5"},
		{"select id from users where id = '3'", "id\n3"},
		{"select id from users where null", "id"},
		{"select id, id * 10 + 1 as x, score / 2 from users where id <= 2", "id|x|?column?\n1|11|4.75\n2|21|NULL"},
		{"select id from users where id = 5 and score = 3", "id\n5"},
		{"select -id, id - -1 from users where id = 1", "?column?|?column?\n-1|2"},
	}
	for _, tt := range tests {
		if got := query(t, e, tt.sql); got != tt.want {
			t.Errorf("%s\n got:\n%s\nwant:\n%s", tt.sql, got, tt.want)
		}
	}
}

func TestRuntimeErrors(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, "create table t (a int); insert into t values (0), (9223372036854775807)")
	tests := []struct {
		sql  string
		code sqlerr.Code
	}{
		{"select 1 / a from t", sqlerr.DivisionByZero},
		{"select a + 1 from t where a > 0", sqlerr.NumericValueOutOfRange},
		{"insert into t values (1 / 0)", sqlerr.DivisionByZero},
		{"select a from t where a", sqlerr.DatatypeMismatch},
	}
	for _, tt := range tests {
		_, err := e.Exec(tt.sql)
		expectCode(t, err, tt.code)
	}
	if got := query(t, e, "select a from t"); got != "a\n0\n9223372036854775807" {
		t.Errorf("a failed INSERT changed the table:\n%s", got)
	}
}

func TestTypeConversions(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, `
		create table m (n int, s text, b bool);
		insert into m values (2.5, 42, 'yes'), (-2.5, 1.5, 'of'), (0.4999, true, 'TR');
	`)
	if got := query(t, e, "select * from m"); got != "n|s|b\n3|42|t\n-3|1.5|f\n0|true|t" {
		t.Errorf("rows:\n%s", got)
	}
	_, err := e.Exec("insert into m (n) values (9.3e18)")
	expectCode(t, err, sqlerr.NumericValueOutOfRange)
	_, err = e.Exec("insert into m (b) values ('o')")
	expectCode(t, err, sqlerr.InvalidTextRepresentation)
}

func TestInAndLike(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, `
		create table users (id int, name text);
		insert into users values (1, 'Ann'), (2, 'Bob'), (3, 'Anna'), (4, null), (5, '50%');
	`)
	tests := []struct {
		sql  string
		want string
	}{
		{"select id from users where id in (1, 3, 99)", "id\n1\n3"},
		{"select id from users where id not in (1, 3)", "id\n2\n4\n5"},
		{"select id from users where id not in (1, null)", "id"},
		{"select id from users where id in ('2', 4.0)", "id\n2\n4"},
		{"select name from users where name like 'Ann%'", "name\nAnn\nAnna"},
		{"select name from users where name like '_nn_'", "name\nAnna"},
		{"select name from users where name not like 'A%'", "name\nBob\n50%"},
		{"select name from users where name like '%\\%'", "name\n50%"},
	}
	for _, tt := range tests {
		if got := query(t, e, tt.sql); got != tt.want {
			t.Errorf("%s\n got:\n%s\nwant:\n%s", tt.sql, got, tt.want)
		}
	}
}

func TestExplain(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, "create table users (id int, name text, score float); insert into users values (1, 'Ann', 9.5)")
	res := mustExec(t, e, "explain select name, id from users where score > 5 and name like 'A%'")[0]
	if res.Tag != "EXPLAIN" || len(res.Columns) != 1 || res.Columns[0].Name != "QUERY PLAN" {
		t.Errorf("result = tag %q, columns %+v", res.Tag, res.Columns)
	}
	want := "QUERY PLAN\n" +
		"Project (name, id)\n" +
		"  -> Filter ((score > 5) AND (name LIKE 'A%'))\n" +
		"       -> SeqScan users"
	if got := query(t, e, "explain select name, id from users where score > 5 and name like 'A%'"); got != want {
		t.Errorf("EXPLAIN:\n%s\nwant:\n%s", got, want)
	}
	if got := query(t, e, "explain select * from users"); got != "QUERY PLAN\nProject (id, name, score)\n  -> SeqScan users" {
		t.Errorf("EXPLAIN without WHERE:\n%s", got)
	}
	_, err := e.Exec("explain insert into users values (2)")
	expectCode(t, err, sqlerr.FeatureNotSupported)
}

func TestDropTableEngine(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, "create table t (a int); insert into t values (1)")
	tags := mustExec(t, e, "drop table t; drop table if exists t")
	if tags[0].Tag != "DROP TABLE" || tags[1].Tag != "DROP TABLE" {
		t.Errorf("tags = %s, %s", tags[0].Tag, tags[1].Tag)
	}
	_, err := e.Exec("select a from t")
	expectCode(t, err, sqlerr.UndefinedTable)
	mustExec(t, e, "create table t (b text)")
	if got := query(t, e, "select * from t"); got != "b" {
		t.Errorf("recreated table is not empty:\n%s", got)
	}
	_, err = e.Exec("drop table gabe_columns")
	expectCode(t, err, sqlerr.InsufficientPrivilege)
}

// TestAddColumnKeepsOldRows is DM-6: old rows read the new column's default without being rewritten.
func TestAddColumnKeepsOldRows(t *testing.T) {
	fsys := vfs.NewOS(t.TempDir())
	e := newEngine(t, fsys)
	mustExec(t, e, `
		create table users (id int not null, name text);
		insert into users values (1, 'Ann'), (2, 'Bob');
		alter table users add column age int default 18;
		insert into users (id, name, age) values (3, 'Cy', 40);
		insert into users (id) values (4);
		alter table users add column note text;
	`)
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	e = mustOpen(t, fsys)
	defer e.Close()
	want := "id|name|age|note\n1|Ann|18|NULL\n2|Bob|18|NULL\n3|Cy|40|NULL\n4|NULL|18|NULL"
	if got := query(t, e, "select * from users"); got != want {
		t.Errorf("rows:\n%s\nwant:\n%s", got, want)
	}
	if got := query(t, e, "select id from users where age > 20"); got != "id\n3" {
		t.Errorf("WHERE on the added column:\n%s", got)
	}
}

func TestDropAndRenameColumn(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, `
		create table t (a int, b text, c int);
		insert into t values (1, 'x', 10);
		alter table t drop column b;
		alter table t rename c to total;
		insert into t values (2, 20);
		alter table t add b bool default true;
	`)
	if got := query(t, e, "select * from t"); got != "a|total|b\n1|10|t\n2|20|t" {
		t.Errorf("rows:\n%s", got)
	}
	_, err := e.Exec("select c from t")
	expectCode(t, err, sqlerr.UndefinedColumn)
	if got := query(t, e, "explain select total from t where b"); got != "QUERY PLAN\nProject (total)\n  -> Filter b\n       -> SeqScan t" {
		t.Errorf("EXPLAIN:\n%s", got)
	}
}

func TestAddNotNullColumn(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, "create table empty (a int); alter table empty add b int not null")
	mustExec(t, e, "create table full (a int); insert into full values (1)")
	_, err := e.Exec("alter table full add b int not null")
	expectCode(t, err, sqlerr.NotNullViolation)
	if err != nil && err.Error() != `column "b" of relation "full" contains null values` {
		t.Errorf("message = %q", err.Error())
	}
	mustExec(t, e, "alter table full add b int not null default 7")
	if got := query(t, e, "select * from full"); got != "a|b\n1|7" {
		t.Errorf("rows:\n%s", got)
	}
	_, err = e.Exec("insert into full (a) values (2), (3)")
	if err != nil {
		t.Errorf("insert relying on the default of a NOT NULL column: %v", err)
	}
	_, err = e.Exec("insert into empty (a) values (1)")
	expectCode(t, err, sqlerr.NotNullViolation)
}

func TestCreateTableDefaults(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, "create table t (a int, b int default 2 * 21, c text default 'n/a', d float default 1)")
	mustExec(t, e, "insert into t (a) values (1); insert into t values (2, null, 'x', 0.5)")
	if got := query(t, e, "select * from t"); got != "a|b|c|d\n1|42|n/a|1\n2|NULL|x|0.5" {
		t.Errorf("rows:\n%s", got)
	}
}

func TestQueryWithoutColumns(t *testing.T) {
	e := newEngine(t, vfs.NewMem())
	defer e.Close()
	mustExec(t, e, "create table t (a int); insert into t values (1); alter table t drop a")
	res := mustExec(t, e, "select * from t")[0]
	if res.Columns == nil || len(res.Columns) != 0 || len(res.Rows) != 1 || res.Tag != "SELECT 1" {
		t.Errorf("result = %+v; a query keeps a non-nil, empty column list", res)
	}
}
