package repl

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/engine"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

const help = `General
  \q          quit
  \?          show this help

Informational
  \dt         list tables
  \d          list tables
  \d NAME     describe table NAME
`

// metaCommand handles a backslash command and reports whether the shell should quit.
func metaCommand(db Executor, cmd string, out, errOut io.Writer) bool {
	name, arg, _ := strings.Cut(cmd, " ")
	arg = strings.TrimSpace(arg)
	switch {
	case name == `\q`:
		return true
	case name == `\?`:
		fmt.Fprint(out, help)
	case name == `\dt`, name == `\d` && arg == "":
		listTables(db, out, errOut)
	case name == `\d`:
		describeTable(db, tableName(arg), out, errOut)
	default:
		fmt.Fprintf(errOut, "invalid command %s\nTry \\? for help.\n", name)
	}
	return false
}

// listTables runs a query on gabe_tables, the way psql's \dt queries pg_catalog; catalog tables are left out.
func listTables(db Executor, out, errOut io.Writer) {
	sql := fmt.Sprintf("SELECT name FROM gabe_tables WHERE relnum >= %d", catalog.FirstUserRel)
	res, ok := query(db, sql, errOut)
	if !ok {
		return
	}
	if len(res.Rows) == 0 {
		fmt.Fprintln(errOut, "Did not find any tables.")
		return
	}
	slices.SortFunc(res.Rows, func(a, b []types.Value) int { return strings.Compare(a[0].Text(), b[0].Text()) })
	res.Columns[0].Name = "Name"
	printTable(out, "List of tables", res)
}

// describeTable shows the live columns of a table from two queries: its number in gabe_tables, its rows in gabe_columns.
func describeTable(db Executor, name string, out, errOut io.Writer) {
	res, ok := query(db, "SELECT relnum FROM gabe_tables WHERE name = "+quoteText(name), errOut)
	if !ok {
		return
	}
	if len(res.Rows) == 0 {
		fmt.Fprintf(errOut, "Did not find any table named %q.\n", name)
		return
	}
	sql := fmt.Sprintf("SELECT position, name, type, not_null, default_value FROM gabe_columns WHERE table_relnum = %d AND NOT dropped", res.Rows[0][0].Int())
	cols, ok := query(db, sql, errOut)
	if !ok {
		return
	}
	slices.SortFunc(cols.Rows, func(a, b []types.Value) int { return cmp.Compare(a[0].Int(), b[0].Int()) })
	table := &engine.Result{Columns: []engine.Column{
		{Name: "Column", Type: types.Text}, {Name: "Type", Type: types.Text},
		{Name: "Nullable", Type: types.Text}, {Name: "Default", Type: types.Text},
	}}
	for _, row := range cols.Rows {
		typ := types.Type(row[2].Int())
		nullable := ""
		if row[3].Bool() {
			nullable = "not null"
		}
		def := ""
		if !row[4].IsNull() {
			def = row[4].Text()
			if typ == types.Text {
				def = quoteText(def)
			}
		}
		table.Rows = append(table.Rows, []types.Value{
			row[1], types.NewText(typ.String()), types.NewText(nullable), types.NewText(def),
		})
	}
	printTable(out, fmt.Sprintf("Table %q", name), table)
}

// query runs one SELECT and prints its error, if any, as the shell does for typed statements.
func query(db Executor, sql string, errOut io.Writer) (*engine.Result, bool) {
	results, err := db.Exec(sql)
	if err != nil {
		printError(errOut, sql, err)
		return nil, false
	}
	return results[0], true
}

// tableName reads a name as SQL would: in double quotes it is taken as is, otherwise it is lower-cased.
func tableName(arg string) string {
	if len(arg) >= 2 && strings.HasPrefix(arg, `"`) && strings.HasSuffix(arg, `"`) {
		return strings.ReplaceAll(arg[1:len(arg)-1], `""`, `"`)
	}
	return strings.ToLower(arg)
}

// quoteText writes s as an SQL string literal.
func quoteText(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
