// Package executor runs query plans in the iterator (Volcano) model: each operator pulls rows from its children.
package executor

import (
	"fmt"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/query/analyzer"
	"github.com/stray4x/gabe-owners-db/internal/storage/heap"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Row is one row flowing between operators.
type Row []types.Value

// Operator is a node of a plan: Open it, call Next until it reports no more rows, then Close it.
type Operator interface {
	Open() error
	// Next returns the next row, or ok == false when there are no more rows.
	Next() (row Row, ok bool, err error)
	Close() error
}

// HeapOpener opens the file of a table; the catalog implements it.
type HeapOpener interface {
	OpenHeap(t *catalog.Table) (*heap.Heap, error)
}

// Eval computes an expression for one input row.
func Eval(e analyzer.Expr, row Row) (types.Value, error) {
	switch e := e.(type) {
	case *analyzer.ColumnExpr:
		if e.Index >= len(row) {
			return types.Value{}, fmt.Errorf("executor: column %q is #%d, the row has %d values", e.Name, e.Index, len(row))
		}
		return row[e.Index], nil
	case *analyzer.ConstExpr:
		return e.Value, nil
	}
	return types.Value{}, fmt.Errorf("executor: cannot evaluate %T", e)
}
