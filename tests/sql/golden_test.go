package sqltest

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// result is what one statement gives, in the form kept in golden files.
type result struct {
	SQL     string
	Tag     string     // command tag of a statement that returns no rows
	Error   string     // SQLSTATE of a failed statement
	Query   bool       // the statement returned rows, maybe with zero columns
	Columns []column   // names and PostgreSQL type names
	Rows    [][]string // cells as text, NULL as nullCell
}

type column struct {
	Name, Type string
}

// nullCell stands for SQL NULL in memory; in a golden file it is written NULL, and the text "NULL" as \NULL.
const nullCell = "\x00NULL"

// Golden file lines: "> " statement, "= " columns of a query, "- " one row, "ERROR " a SQLSTATE, anything else a tag.
func formatGolden(results []result) string {
	var b strings.Builder
	for _, r := range results {
		b.WriteString("> " + r.SQL + "\n")
		switch {
		case r.Error != "":
			b.WriteString("ERROR " + r.Error + "\n")
		case r.Query:
			cols := make([]string, len(r.Columns))
			for i, c := range r.Columns {
				cols[i] = escape(c.Name) + ":" + c.Type
			}
			b.WriteString(strings.TrimRight("= "+strings.Join(cols, " | "), " ") + "\n")
			for _, row := range r.Rows {
				cells := make([]string, len(row))
				for i, cell := range row {
					cells[i] = escape(cell)
				}
				b.WriteString(strings.TrimRight("- "+strings.Join(cells, " | "), " ") + "\n")
			}
		default:
			b.WriteString(r.Tag + "\n")
		}
	}
	return b.String()
}

func parseGolden(text string) ([]result, error) {
	var results []result
	for n, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "> ") {
			results = append(results, result{SQL: line[2:]})
			continue
		}
		if len(results) == 0 {
			return nil, fmt.Errorf("line %d: %q comes before any statement", n+1, line)
		}
		r := &results[len(results)-1]
		switch {
		case strings.HasPrefix(line, "ERROR "):
			r.Error = line[len("ERROR "):]
		case line == "=" || strings.HasPrefix(line, "= "):
			r.Query = true
			for _, c := range splitCells(strings.TrimPrefix(line, "=")) {
				name, typ, _ := strings.Cut(c, ":")
				r.Columns = append(r.Columns, column{Name: name, Type: typ})
			}
		case line == "-" || strings.HasPrefix(line, "- "):
			r.Rows = append(r.Rows, splitCells(strings.TrimPrefix(line, "-")))
		default:
			r.Tag = line
		}
	}
	return results, nil
}

// splitCells splits " a | b" into cells; a "|" inside a cell is escaped, so " | " only ever separates cells.
func splitCells(s string) []string {
	s = strings.TrimPrefix(s, " ")
	if s == "" {
		return nil
	}
	parts := strings.Split(s, " | ")
	for i, p := range parts {
		parts[i] = unescape(p)
	}
	return parts
}

// escape keeps a cell on one line: backslash, newline and "|" are escaped, and the text NULL is told apart from a NULL.
func escape(s string) string {
	if s == nullCell {
		return "NULL"
	}
	s = strings.NewReplacer(`\`, `\\`, "\n", `\n`, "|", `\|`).Replace(s)
	if s == "NULL" {
		return `\NULL`
	}
	return s
}

func unescape(s string) string {
	if s == "NULL" {
		return nullCell
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			if s[i] == 'n' {
				b.WriteByte('\n')
			} else {
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// sameResult compares a result of ours with PostgreSQL's: the same error code, tag, column names and rows in any order.
func sameResult(want, got result) string {
	switch {
	case want.Error != "" || got.Error != "":
		if want.Error != got.Error {
			return fmt.Sprintf("error %q, PostgreSQL gives %q", got.Error, want.Error)
		}
		return ""
	case want.Query != got.Query:
		return fmt.Sprintf("query %v (tag %q), PostgreSQL gives query %v (tag %q)", got.Query, got.Tag, want.Query, want.Tag)
	case !want.Query:
		if want.Tag != got.Tag {
			return fmt.Sprintf("tag %q, PostgreSQL gives %q", got.Tag, want.Tag)
		}
		return ""
	}
	if len(want.Columns) != len(got.Columns) {
		return fmt.Sprintf("%d columns, PostgreSQL gives %d", len(got.Columns), len(want.Columns))
	}
	for i := range want.Columns {
		if want.Columns[i].Name != got.Columns[i].Name {
			return fmt.Sprintf("column %d is %q, PostgreSQL calls it %q", i+1, got.Columns[i].Name, want.Columns[i].Name)
		}
	}
	wantRows, gotRows := normalize(want.Rows, want.Columns), normalize(got.Rows, want.Columns)
	if !slices.Equal(wantRows, gotRows) {
		return fmt.Sprintf("rows\n    %s\n  PostgreSQL gives\n    %s", strings.Join(gotRows, "\n    "), strings.Join(wantRows, "\n    "))
	}
	return ""
}

// normalize prints rows in a sorted, comparable form; numeric columns, which are FLOAT in our database, compare as numbers.
func normalize(rows [][]string, cols []column) []string {
	lines := make([]string, len(rows))
	for r, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			if i < len(cols) && cols[i].Type == "numeric" && cell != nullCell {
				if f, err := strconv.ParseFloat(cell, 64); err == nil && !math.IsInf(f, 0) {
					cell = strconv.FormatFloat(f, 'g', -1, 64)
				}
			}
			cells[i] = escape(cell)
		}
		lines[r] = strings.Join(cells, " | ")
	}
	slices.Sort(lines)
	return lines
}
