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
	printTable(w, "", res)
}

// printTable prints rows as psql's aligned format: an optional centered title, the header, a rule, the rows and a count.
func printTable(w io.Writer, title string, res *engine.Result) {
	widths := make([]int, len(res.Columns))
	for i, col := range res.Columns {
		widths[i] = width(col.Name)
	}
	// Each cell is split into its lines, so a value with newlines takes several lines of the table.
	cells := make([][][]string, len(res.Rows))
	for r, row := range res.Rows {
		cells[r] = make([][]string, len(row))
		for i, v := range row {
			text := ""
			if !v.IsNull() {
				text = v.String()
			}
			cells[r][i] = strings.Split(text, "\n")
			for _, line := range cells[r][i] {
				widths[i] = max(widths[i], width(line))
			}
		}
	}

	if title != "" {
		total := 0
		for _, wd := range widths {
			total += wd + 3
		}
		fmt.Fprintln(w, strings.TrimRight(center(title, max(total-1, width(title))), " "))
	}
	if len(res.Columns) == 0 {
		fmt.Fprintln(w, "--")
	} else {
		header := make([]string, len(res.Columns))
		rule := make([]string, len(res.Columns))
		for i, col := range res.Columns {
			header[i] = center(col.Name, widths[i])
			rule[i] = strings.Repeat("-", widths[i]+2)
		}
		printLine(w, header, nil)
		fmt.Fprintln(w, strings.Join(rule, "+"))
	}
	for _, row := range cells {
		if len(row) == 0 {
			continue
		}
		height := 1
		for _, lines := range row {
			height = max(height, len(lines))
		}
		for k := range height {
			line := make([]string, len(row))
			more := make([]bool, len(row))
			for i, lines := range row {
				text := ""
				if k < len(lines) {
					text = lines[k]
				}
				more[i] = k < len(lines)-1
				pad := strings.Repeat(" ", widths[i]-width(text))
				if isNumeric(res.Columns[i].Type) {
					line[i] = pad + text
				} else {
					line[i] = text + pad
				}
			}
			printLine(w, line, more)
		}
	}
	if len(res.Rows) == 1 {
		fmt.Fprintln(w, "(1 row)")
	} else {
		fmt.Fprintf(w, "(%d rows)\n", len(res.Rows))
	}
	fmt.Fprintln(w)
}

// printLine writes " cell | cell"; a cell that continues on the next line ends with "+" instead of a space, as in psql.
func printLine(w io.Writer, cells []string, more []bool) {
	var b strings.Builder
	for i, cell := range cells {
		if i > 0 {
			b.WriteString("|")
		}
		b.WriteString(" " + cell)
		if i < len(more) && more[i] {
			b.WriteString("+")
		} else {
			b.WriteString(" ")
		}
	}
	fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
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
