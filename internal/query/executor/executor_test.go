package executor

import (
	"strings"
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/query/analyzer"
	"github.com/stray4x/gabe-owners-db/internal/storage/tuple"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// values is an operator that returns fixed rows and records how it was driven.
type values struct {
	rows           []Row
	next           int
	opened, closed bool
}

func (v *values) Open() error { v.opened = true; return nil }

func (v *values) Next() (Row, bool, error) {
	if v.next >= len(v.rows) {
		return nil, false, nil
	}
	v.next++
	return v.rows[v.next-1], true, nil
}

func (v *values) Close() error { v.closed = true; return nil }

// drain runs op to the end and prints its rows as "a|b" lines.
func drain(t *testing.T, op Operator) string {
	t.Helper()
	if err := op.Open(); err != nil {
		t.Fatalf("Open: %v", err)
	}
	var lines []string
	for {
		row, ok, err := op.Next()
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		if !ok {
			break
		}
		var parts []string
		for _, v := range row {
			parts = append(parts, v.String())
		}
		lines = append(lines, strings.Join(parts, "|"))
	}
	if err := op.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return strings.Join(lines, "\n")
}

func TestProject(t *testing.T) {
	child := &values{rows: []Row{
		{types.NewInt(1), types.NewText("Ann")},
		{types.NewInt(2), types.Null(types.Text)},
	}}
	p := &Project{Child: child, Exprs: []analyzer.Expr{
		&analyzer.ColumnExpr{Index: 1, Name: "name", T: types.Text},
		&analyzer.ConstExpr{Value: types.NewBool(true)},
		&analyzer.ColumnExpr{Index: 0, Name: "id", T: types.Int},
	}}
	if got := drain(t, p); got != "Ann|t|1\nNULL|t|2" {
		t.Errorf("Project gave\n%s", got)
	}
	if !child.opened || !child.closed {
		t.Error("Project did not open and close its child")
	}
}

func TestSeqScan(t *testing.T) {
	fsys := vfs.NewMem()
	if err := catalog.Init(fsys); err != nil {
		t.Fatal(err)
	}
	cat, err := catalog.Open(fsys)
	if err != nil {
		t.Fatal(err)
	}
	defer cat.Close()
	table, err := cat.CreateTable("t", []catalog.Column{
		{Name: "id", Type: types.Int},
		{Name: "gone", Type: types.Text, Dropped: true},
		{Name: "name", Type: types.Text},
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := cat.OpenHeap(table)
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"Ann", "Bob", "Cy"} {
		data, err := tuple.Encode(table.Schema(), []types.Value{types.NewInt(int64(i + 1)), types.NewText(name)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Insert(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}

	if got := drain(t, &SeqScan{Table: table, Heaps: cat}); got != "1|Ann\n2|Bob\n3|Cy" {
		t.Errorf("SeqScan gave\n%s", got)
	}
}

func TestSeqScanNotOpened(t *testing.T) {
	s := &SeqScan{}
	if _, _, err := s.Next(); err == nil {
		t.Error("Next before Open: no error")
	}
	if err := s.Close(); err != nil {
		t.Errorf("Close before Open: %v", err)
	}
}

func TestEvalBadIndex(t *testing.T) {
	if _, err := Eval(&analyzer.ColumnExpr{Index: 3, Name: "x", T: types.Int}, Row{types.NewInt(1)}); err == nil {
		t.Error("Eval of a column past the row: no error")
	}
}

func TestExplain(t *testing.T) {
	table := &catalog.Table{Name: "users"}
	score := &analyzer.ColumnExpr{Index: 2, Name: "score", T: types.Float}
	plan := &Project{
		Child: &Filter{
			Child: &SeqScan{Table: table},
			Cond:  &analyzer.BinaryExpr{Op: ">", Left: score, Right: &analyzer.ConstExpr{Value: types.NewFloat(5)}, T: types.Bool},
		},
		Exprs: []analyzer.Expr{
			&analyzer.ColumnExpr{Index: 1, Name: "name", T: types.Text},
			&analyzer.BinaryExpr{Op: "*", Left: score, Right: &analyzer.ConstExpr{Value: types.NewFloat(2)}, T: types.Float},
			&analyzer.ColumnExpr{Index: 0, Name: "id", T: types.Int},
			&analyzer.ConstExpr{Value: types.NewInt(1)},
		},
		Names: []string{"name", "double", "Id", "?column?"},
	}
	want := "Project (name, (score * 2) AS double, id AS \"Id\", 1)\n" +
		"  -> Filter (score > 5)\n" +
		"       -> SeqScan users"
	if got := strings.Join(Explain(plan), "\n"); got != want {
		t.Errorf("plan:\n%s\nwant:\n%s", got, want)
	}
}
