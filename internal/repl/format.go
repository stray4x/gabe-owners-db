package repl

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/stray4x/gabe-owners-db/internal/engine"
	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// printResult prints a query as an aligned table like psql, or the command tag for other statements.
func printResult(w io.Writer, res *engine.Result) {
	if res.Columns == nil {
		fmt.Fprintln(w, res.Tag)
		return
	}
	widths := make([]int, len(res.Columns))
	cells := make([][]string, len(res.Rows))
	for i, col := range res.Columns {
		widths[i] = width(col.Name)
	}
	for r, row := range res.Rows {
		cells[r] = make([]string, len(row))
		for i, v := range row {
			if !v.IsNull() {
				cells[r][i] = v.String()
			}
			widths[i] = max(widths[i], width(cells[r][i]))
		}
	}

	header := make([]string, len(res.Columns))
	rule := make([]string, len(res.Columns))
	for i, col := range res.Columns {
		header[i] = center(col.Name, widths[i])
		rule[i] = strings.Repeat("-", widths[i]+2)
	}
	printLine(w, header)
	fmt.Fprintln(w, strings.Join(rule, "+"))
	for _, row := range cells {
		line := make([]string, len(row))
		for i, cell := range row {
			if isNumeric(res.Columns[i].Type) {
				line[i] = strings.Repeat(" ", widths[i]-width(cell)) + cell
			} else {
				line[i] = cell + strings.Repeat(" ", widths[i]-width(cell))
			}
		}
		printLine(w, line)
	}
	if len(res.Rows) == 1 {
		fmt.Fprintln(w, "(1 row)")
	} else {
		fmt.Fprintf(w, "(%d rows)\n", len(res.Rows))
	}
	fmt.Fprintln(w)
}

// printLine joins padded cells with " | ", with one space at the start and none at the end.
func printLine(w io.Writer, cells []string) {
	fmt.Fprintln(w, strings.TrimRight(" "+strings.Join(cells, " | "), " "))
}

func center(s string, w int) string {
	left := (w - width(s)) / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", w-width(s)-left)
}

func width(s string) int { return utf8.RuneCountInString(s) }

// isNumeric types are right-aligned, as psql does.
func isNumeric(t types.Type) bool { return t == types.Int || t == types.Float }

// printError prints an error like psql: the message and, if it has a position, the line with a caret under it.
func printError(w io.Writer, sql string, err error) {
	var serr *sqlerr.Error
	if !errors.As(err, &serr) {
		fmt.Fprintf(w, "ERROR:  %v\n", err)
		return
	}
	fmt.Fprintf(w, "ERROR:  %s\n", serr.Msg)
	if serr.Pos < 0 {
		return
	}
	// An error at the end of input may point past trailing whitespace that was trimmed off.
	pos := min(serr.Pos, len(sql))
	lineStart := strings.LastIndexByte(sql[:pos], '\n') + 1
	lineEnd := strings.IndexByte(sql[pos:], '\n')
	if lineEnd < 0 {
		lineEnd = len(sql)
	} else {
		lineEnd += pos
	}
	prefix := fmt.Sprintf("LINE %d: ", strings.Count(sql[:pos], "\n")+1)
	fmt.Fprintln(w, prefix+sql[lineStart:lineEnd])
	fmt.Fprintln(w, strings.Repeat(" ", width(prefix)+width(sql[lineStart:pos]))+"^")
}
