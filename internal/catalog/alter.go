package catalog

import (
	"errors"
	"fmt"

	"github.com/stray4x/gabe-owners-db/internal/storage/heap"
	"github.com/stray4x/gabe-owners-db/internal/storage/page"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Errors of schema changes.
var (
	ErrSystemTable    = errors.New("catalog: catalog tables cannot be changed")
	ErrColumnNotFound = errors.New("catalog: column does not exist")
	ErrColumnExists   = errors.New("catalog: column already exists")
)

// DropTable removes a table's catalog rows first and its file last, so a crash in between leaves only an unused file.
func (c *Catalog) DropTable(name string) error {
	rel, err := c.userRelNum(name)
	if err != nil {
		return err
	}
	ofTable := func(row []types.Value) bool { return row[0].Int() == int64(rel) }
	if err := deleteRows(c.tables, tablesTable, ofTable); err != nil {
		return err
	}
	if err := deleteRows(c.columns, columnsTable, ofTable); err != nil {
		return err
	}
	if err := errors.Join(c.tables.Sync(), c.columns.Sync()); err != nil {
		return err
	}
	return c.fsys.Remove(FileName(rel))
}

// AddColumn appends a column to a table; only the catalog changes, old rows read the default or NULL for it.
func (c *Catalog) AddColumn(table string, col Column) (*Table, error) {
	t, err := c.userTable(table)
	if err != nil {
		return nil, err
	}
	if err := validateColumn(col); err != nil {
		return nil, err
	}
	if t.liveIndex(col.Name) >= 0 {
		return nil, fmt.Errorf("%w: %q of %q", ErrColumnExists, col.Name, table)
	}
	if err := insertRow(c.columns, columnsTable, columnRow(t.RelNum, len(t.Columns)+1, col)); err != nil {
		return nil, err
	}
	if err := c.columns.Sync(); err != nil {
		return nil, err
	}
	t.Columns = append(t.Columns, col)
	return t, nil
}

// DropColumn marks a column as dropped; it keeps its place in the rows, which still hold its old values.
func (c *Catalog) DropColumn(table, column string) error {
	return c.changeColumn(table, column, func(col *Column) error {
		col.Dropped = true
		return nil
	})
}

// RenameColumn gives a live column a new name.
func (c *Catalog) RenameColumn(table, column, newName string) error {
	return c.changeColumn(table, column, func(col *Column) error {
		col.Name = newName
		return validateName("column", newName)
	})
}

// changeColumn applies change to a live column and stores it by replacing its gabe_columns row.
func (c *Catalog) changeColumn(table, column string, change func(*Column) error) error {
	t, err := c.userTable(table)
	if err != nil {
		return err
	}
	idx := t.liveIndex(column)
	if idx < 0 {
		return fmt.Errorf("%w: %q of %q", ErrColumnNotFound, column, table)
	}
	col := t.Columns[idx]
	if err := change(&col); err != nil {
		return err
	}
	if !col.Dropped && col.Name != column && t.liveIndex(col.Name) >= 0 {
		return fmt.Errorf("%w: %q of %q", ErrColumnExists, col.Name, table)
	}
	pos := int64(idx + 1)
	if err := deleteRows(c.columns, columnsTable, func(row []types.Value) bool {
		return row[0].Int() == int64(t.RelNum) && row[1].Int() == pos
	}); err != nil {
		return err
	}
	if err := insertRow(c.columns, columnsTable, columnRow(t.RelNum, idx+1, col)); err != nil {
		return err
	}
	return c.columns.Sync()
}

// userTable returns a table that schema changes may touch: any table but the catalog's own.
func (c *Catalog) userTable(name string) (*Table, error) {
	if _, err := c.userRelNum(name); err != nil {
		return nil, err
	}
	return c.Table(name)
}

func (c *Catalog) userRelNum(name string) (uint32, error) {
	rel, err := c.findRelNum(name)
	if err != nil {
		return 0, err
	}
	if rel < FirstUserRel {
		return 0, fmt.Errorf("%w: %q", ErrSystemTable, name)
	}
	return rel, nil
}

// liveIndex is the position in Columns of the live column with this name, or -1.
func (t *Table) liveIndex(name string) int {
	for i, col := range t.Columns {
		if !col.Dropped && col.Name == name {
			return i
		}
	}
	return -1
}

// deleteRows deletes every row of a catalog table for which match is true; it collects them first, then deletes.
func deleteRows(h *heap.Heap, t *Table, match func(row []types.Value) bool) error {
	var tids []page.TID
	if err := scanRows(h, t, func(tid page.TID, row []types.Value) error {
		if match(row) {
			tids = append(tids, tid)
		}
		return nil
	}); err != nil {
		return err
	}
	for _, tid := range tids {
		if err := h.Delete(tid); err != nil {
			return err
		}
	}
	return nil
}
