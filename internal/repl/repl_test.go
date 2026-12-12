package repl

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/engine"
	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

func TestSplitter(t *testing.T) {
	var s splitter
	var got []string
	for _, line := range []string{
		"select 1 from t; select 'a;b'",
		` from "x;y"; -- comment; still comment`,
		"insert into t",
		"values ('it''s;');",
		"select",
	} {
		got = append(got, s.add(line+"\n")...)
	}
	want := []string{
		"select 1 from t;",
		" select 'a;b'\n from \"x;y\";",
		" -- comment; still comment\ninsert into t\nvalues ('it''s;');",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("statements:\n%q\nwant:\n%q", got, want)
	}
	if s.rest() != "\nselect\n" || s.empty() {
		t.Errorf("rest = %q", s.rest())
	}
}

func TestPrintResult(t *testing.T) {
	res := &engine.Result{
		Tag:     "SELECT 2",
		Columns: []engine.Column{{Name: "id", Type: types.Int}, {Name: "name", Type: types.Text}, {Name: "score", Type: types.Float}, {Name: "ok", Type: types.Bool}},
		Rows: [][]types.Value{
			{types.NewInt(1), types.NewText("Ann"), types.NewFloat(9.5), types.NewBool(true)},
			{types.NewInt(1000), types.Null(types.Text), types.Null(types.Float), types.NewBool(false)},
		},
	}
	var out strings.Builder
	printResult(&out, res)
	want := "" +
		"  id  | name | score | ok\n" +
		"------+------+-------+----\n" +
		"    1 | Ann  |   9.5 | t\n" +
		" 1000 |      |       | f\n" +
		"(2 rows)\n\n"
	if out.String() != want {
		t.Errorf("printed:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestPrintOneRowAndTags(t *testing.T) {
	var out strings.Builder
	printResult(&out, &engine.Result{Tag: "SELECT 1", Columns: []engine.Column{{Name: "a", Type: types.Text}}, Rows: [][]types.Value{{types.NewText("x")}}})
	printResult(&out, &engine.Result{Tag: "SELECT 0", Columns: []engine.Column{{Name: "a", Type: types.Text}}})
	printResult(&out, &engine.Result{Tag: "INSERT 0 3"})
	want := " a\n---\n x\n(1 row)\n\n a\n---\n(0 rows)\n\nINSERT 0 3\n"
	if out.String() != want {
		t.Errorf("printed:\n%q\nwant:\n%q", out.String(), want)
	}
}

func TestPrintError(t *testing.T) {
	var out strings.Builder
	sql := "select id,\n       nmae from users;"
	printError(&out, sql, sqlerr.New(sqlerr.UndefinedColumn, strings.Index(sql, "nmae"), `column "nmae" does not exist`))
	want := "" +
		"ERROR:  column \"nmae\" does not exist\n" +
		"LINE 2:        nmae from users;\n" +
		"               ^\n"
	if out.String() != want {
		t.Errorf("printed:\n%s\nwant:\n%s", out.String(), want)
	}

	out.Reset()
	printError(&out, "x", sqlerr.New(sqlerr.NotNullViolation, sqlerr.NoPos, "no position"))
	if out.String() != "ERROR:  no position\n" {
		t.Errorf("error without a position printed as %q", out.String())
	}
}

func newEngine(t *testing.T) *engine.Engine {
	t.Helper()
	fsys := vfs.NewMem()
	if err := catalog.Init(fsys); err != nil {
		t.Fatal(err)
	}
	e, err := engine.Open(fsys)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func runScript(t *testing.T, e Executor, script string, interactive bool) (string, string) {
	t.Helper()
	var out, errOut strings.Builder
	if err := Run(e, strings.NewReader(script), &out, &errOut, interactive); err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.String(), errOut.String()
}

func TestRun(t *testing.T) {
	e := newEngine(t)
	out, errOut := runScript(t, e, `
create table t (id int, name text);
insert into t values (1, 'Ann'),
                     (2, 'Bob');
select * from t;
select nmae from t;
\x
select id from t`, false)

	wantOut := "CREATE TABLE\nINSERT 0 2\n" +
		" id | name\n----+------\n  1 | Ann\n  2 | Bob\n(2 rows)\n\n" +
		" id\n----\n  1\n  2\n(2 rows)\n\n"
	if out != wantOut {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, wantOut)
	}
	wantErr := "ERROR:  column \"nmae\" does not exist\nLINE 1: select nmae from t;\n               ^\ninvalid command \\x\nTry \\? for help.\n"
	if errOut != wantErr {
		t.Errorf("stderr:\n%s\nwant:\n%s", errOut, wantErr)
	}
}

func TestQuit(t *testing.T) {
	e := newEngine(t)
	out, _ := runScript(t, e, "create table t (a int);\n\\q\ncreate table u (a int);\n", false)
	if out != "CREATE TABLE\n" {
		t.Errorf("stdout = %q; nothing after \\q may run", out)
	}
}

func TestPrompts(t *testing.T) {
	e := newEngine(t)
	out, _ := runScript(t, e, "create table t\n(a int);\n", true)
	want := "gabedb shell. End statements with \";\", type \\q to quit.\n" +
		"gabedb=> gabedb-> CREATE TABLE\ngabedb=> \n"
	if out != want {
		t.Errorf("stdout:\n%q\nwant:\n%q", out, want)
	}
}

func TestQuitAfterComment(t *testing.T) {
	e := newEngine(t)
	out, errOut := runScript(t, e, "create table t (a int); -- a note\n\\q\ncreate table u (a int);\n", false)
	if out != "CREATE TABLE\n" || errOut != "" {
		t.Errorf("stdout %q, stderr %q; \\q after a comment must quit", out, errOut)
	}
}

func TestPromptAfterComment(t *testing.T) {
	e := newEngine(t)
	out, _ := runScript(t, e, "create table t (a int); -- a note\n", true)
	if !strings.HasSuffix(out, "CREATE TABLE\ngabedb=> \n") {
		t.Errorf("stdout %q; a comment alone must not show the continuation prompt", out)
	}
}

func TestBackslashInsideStatement(t *testing.T) {
	e := newEngine(t)
	out, errOut := runScript(t, e, "create table t\n\\x\n(a int);\nselect a from t\n\\q\n", false)
	if out != "CREATE TABLE\n" || errOut != "invalid command \\x\nTry \\? for help.\n" {
		t.Errorf("stdout %q, stderr %q", out, errOut)
	}
}

func TestCaretAtEndOfInput(t *testing.T) {
	e := newEngine(t)
	_, errOut := runScript(t, e, "select a from\n", false)
	want := "ERROR:  syntax error at end of input\nLINE 1: select a from\n                     ^\n"
	if errOut != want {
		t.Errorf("stderr:\n%s\nwant:\n%s", errOut, want)
	}
}

func TestListTables(t *testing.T) {
	e := newEngine(t)
	_, errOut := runScript(t, e, "\\dt\n", false)
	if errOut != "Did not find any tables.\n" {
		t.Errorf("\\dt on an empty database: stderr %q", errOut)
	}
	out, _ := runScript(t, e, "create table users (a int);\ncreate table orders (a int);\n\\dt\n\\d\n", false)
	list := "List of tables\n  Name\n--------\n orders\n users\n(2 rows)\n\n"
	if want := "CREATE TABLE\nCREATE TABLE\n" + list + list; out != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
	}
}

func TestDescribeTable(t *testing.T) {
	e := newEngine(t)
	out, errOut := runScript(t, e, `create table "My Users" (id int not null, name text default 'n/a', gone bool, score float default 1.5);
alter table "My Users" drop column gone;
\d "My Users"
\d nope
\d gabe_tables
`, false)
	want := "CREATE TABLE\nALTER TABLE\n" +
		`          Table "My Users"` + "\n" +
		" Column | Type  | Nullable | Default\n" +
		"--------+-------+----------+---------\n" +
		" id     | INT   | not null |\n" +
		" name   | TEXT  |          | 'n/a'\n" +
		" score  | FLOAT |          | 1.5\n" +
		"(3 rows)\n\n" +
		`        Table "gabe_tables"` + "\n" +
		" Column | Type | Nullable | Default\n" +
		"--------+------+----------+---------\n" +
		" relnum | INT  | not null |\n" +
		" name   | TEXT | not null |\n" +
		"(2 rows)\n\n"
	if out != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
	}
	if errOut != "Did not find any table named \"nope\".\n" {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestHelp(t *testing.T) {
	out, _ := runScript(t, newEngine(t), "\\?\n", false)
	if !strings.Contains(out, `\d NAME`) || !strings.Contains(out, `\q`) {
		t.Errorf("help = %q", out)
	}
}

func TestMultiLineCell(t *testing.T) {
	var out strings.Builder
	printResult(&out, &engine.Result{
		Columns: []engine.Column{{Name: "a", Type: types.Text}, {Name: "b", Type: types.Int}, {Name: "c", Type: types.Text}},
		Rows:    [][]types.Value{{types.NewText("line1\nline2"), types.NewInt(1), types.NewText("x\ny\nz")}},
	})
	want := "" +
		"   a   | b | c\n" +
		"-------+---+---\n" +
		" line1+| 1 | x+\n" +
		" line2 |   | y+\n" +
		"       |   | z\n" +
		"(1 row)\n\n"
	if out.String() != want {
		t.Errorf("printed:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestZeroColumns(t *testing.T) {
	e := newEngine(t)
	out, _ := runScript(t, e, "create table t (a int);\ninsert into t values (1), (2);\nalter table t drop a;\nselect * from t;\n", false)
	if !strings.HasSuffix(out, "--\n(2 rows)\n\n") {
		t.Errorf("stdout %q; a query with no columns prints -- and the row count, as psql does", out)
	}
}
