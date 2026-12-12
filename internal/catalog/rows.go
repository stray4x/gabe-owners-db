package catalog

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/stray4x/gabe-owners-db/internal/storage/heap"
	"github.com/stray4x/gabe-owners-db/internal/storage/page"
	"github.com/stray4x/gabe-owners-db/internal/storage/tuple"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Table returns the table with this name and all its columns.
func (c *Catalog) Table(name string) (*Table, error) {
	rel, err := c.findRelNum(name)
	if err != nil {
		return nil, err
	}
	cols, err := c.readColumns(rel)
	if err != nil {
		return nil, err
	}
	return &Table{RelNum: rel, Name: name, Columns: cols}, nil
}

// Tables returns every table, the catalog tables included, in the order they were created.
func (c *Catalog) Tables() ([]*Table, error) {
	var tables []*Table
	err := scanRows(c.tables, tablesTable, func(_ page.TID, row []types.Value) error {
		rel, err := relNum(row[0])
		if err != nil {
			return err
		}
		cols, err := c.readColumns(rel)
		if err != nil {
			return err
		}
		tables = append(tables, &Table{RelNum: rel, Name: row[1].Text(), Columns: cols})
		return nil
	})
	return tables, err
}

// insertTable writes the rows that describe t into gabe_tables and gabe_columns.
func (c *Catalog) insertTable(t *Table) error {
	if err := insertRow(c.tables, tablesTable, []types.Value{
		types.NewInt(int64(t.RelNum)),
		types.NewText(t.Name),
	}); err != nil {
		return err
	}
	for i, col := range t.Columns {
		if err := insertRow(c.columns, columnsTable, columnRow(t.RelNum, i+1, col)); err != nil {
			return err
		}
	}
	return nil
}

// columnRow is the gabe_columns row of column col at position pos (from 1) of relation rel.
func columnRow(rel uint32, pos int, col Column) []types.Value {
	def := types.Null(types.Text)
	if col.Default.Type() == col.Type && !col.Default.IsNull() {
		def = types.NewText(col.Default.String())
	}
	return []types.Value{
		types.NewInt(int64(rel)),
		types.NewInt(int64(pos)),
		types.NewText(col.Name),
		types.NewInt(int64(col.Type)),
		types.NewBool(col.NotNull),
		types.NewBool(col.Dropped),
		def,
	}
}

// columnFromRow turns a gabe_columns row back into a Column.
func columnFromRow(row []types.Value) (Column, error) {
	n := row[3].Int()
	typ := types.Type(n)
	if n < 0 || n > math.MaxUint32 || !typ.Valid() {
		return Column{}, fmt.Errorf("%w: column %q of relation %d has type %d", ErrCorrupt, row[2].Text(), row[0].Int(), n)
	}
	col := Column{Name: row[2].Text(), Type: typ, NotNull: row[4].Bool(), Dropped: row[5].Bool()}
	if !row[6].IsNull() {
		def, err := types.Parse(typ, row[6].Text())
		if err != nil {
			return Column{}, fmt.Errorf("%w: default of column %q: %v", ErrCorrupt, col.Name, err)
		}
		col.Default = def
	}
	return col, nil
}

// findRelNum returns the relation number of the table with this name.
func (c *Catalog) findRelNum(name string) (uint32, error) {
	var found uint32
	err := scanRows(c.tables, tablesTable, func(_ page.TID, row []types.Value) error {
		if found == 0 && row[1].Text() == name {
			rel, err := relNum(row[0])
			found = rel
			return err
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if found == 0 {
		return 0, fmt.Errorf("%w: %q", ErrTableNotFound, name)
	}
	return found, nil
}

// readColumns returns the columns of relation rel ordered by position.
func (c *Catalog) readColumns(rel uint32) ([]Column, error) {
	type positioned struct {
		pos int64
		col Column
	}
	var found []positioned
	err := scanRows(c.columns, columnsTable, func(_ page.TID, row []types.Value) error {
		if row[0].Int() != int64(rel) {
			return nil
		}
		col, err := columnFromRow(row)
		if err != nil {
			return err
		}
		found = append(found, positioned{row[1].Int(), col})
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(found, func(a, b positioned) int { return cmp.Compare(a.pos, b.pos) })
	cols := make([]Column, len(found))
	for i, f := range found {
		if f.pos != int64(i+1) {
			return nil, fmt.Errorf("%w: relation %d has a gap or duplicate at column position %d", ErrCorrupt, rel, f.pos)
		}
		cols[i] = f.col
	}
	if len(cols) == 0 {
		return nil, fmt.Errorf("%w: relation %d has no columns", ErrCorrupt, rel)
	}
	return cols, nil
}

func insertRow(h *heap.Heap, t *Table, values []types.Value) error {
	data, err := tuple.Encode(t.Schema(), values)
	if err != nil {
		return err
	}
	_, err = h.Insert(data)
	return err
}

// scanRows decodes every row of a catalog table and calls f with its TID; catalog rows never hold NULL where NOT NULL is declared.
func scanRows(h *heap.Heap, t *Table, f func(tid page.TID, row []types.Value) error) error {
	schema := t.Schema()
	s := h.Scan()
	for s.Next() {
		row, err := tuple.Decode(schema, s.Item())
		if err != nil {
			return fmt.Errorf("%w: %s row %s: %v", ErrCorrupt, t.Name, s.TID(), err)
		}
		for i, col := range t.Columns {
			if col.NotNull && row[i].IsNull() {
				return fmt.Errorf("%w: %s row %s has NULL in %s", ErrCorrupt, t.Name, s.TID(), col.Name)
			}
		}
		if err := f(s.TID(), row); err != nil {
			return err
		}
	}
	return corrupt(s.Err(), t.Name)
}

// corrupt marks a corrupt page or heap file of a catalog table as catalog corruption too; other errors pass unchanged.
func corrupt(err error, table string) error {
	if errors.Is(err, page.ErrCorrupt) || errors.Is(err, heap.ErrCorrupt) {
		return fmt.Errorf("%w: %s: %w", ErrCorrupt, table, err)
	}
	return err
}

func relNum(v types.Value) (uint32, error) {
	n := v.Int()
	if n <= 0 || n > int64(^uint32(0)) {
		return 0, fmt.Errorf("%w: relation number %d", ErrCorrupt, n)
	}
	return uint32(n), nil
}
