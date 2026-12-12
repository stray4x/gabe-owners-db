// Package executor runs query plans in the iterator (Volcano) model: each operator pulls rows from its children.
package executor

import (
	"github.com/stray4x/gabe-owners-db/internal/catalog"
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
