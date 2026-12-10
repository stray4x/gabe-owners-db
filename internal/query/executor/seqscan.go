package executor

import (
	"errors"
	"fmt"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/storage/heap"
	"github.com/stray4x/gabe-owners-db/internal/storage/tuple"
)

// SeqScan reads every row of a table in storage order and returns the values of its live columns.
type SeqScan struct {
	Table  *catalog.Table
	Heaps  HeapOpener
	heap   *heap.Heap
	scan   *heap.Scanner
	schema []tuple.Column
}

func (s *SeqScan) Open() error {
	h, err := s.Heaps.OpenHeap(s.Table)
	if err != nil {
		return err
	}
	s.heap, s.scan, s.schema = h, h.Scan(), s.Table.Schema()
	return nil
}

func (s *SeqScan) Next() (Row, bool, error) {
	if s.scan == nil {
		return nil, false, errors.New("executor: SeqScan.Next before Open")
	}
	if !s.scan.Next() {
		return nil, false, s.scan.Err()
	}
	values, err := tuple.Decode(s.schema, s.scan.Item())
	if err != nil {
		return nil, false, fmt.Errorf("table %q row %s: %w", s.Table.Name, s.scan.TID(), err)
	}
	return values, true, nil
}

func (s *SeqScan) Close() error {
	if s.heap == nil {
		return nil
	}
	err := s.heap.Close()
	s.heap, s.scan = nil, nil
	return err
}
