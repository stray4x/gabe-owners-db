// Package catalog keeps the schema of the database in its own heap tables and owns the data directory layout.
package catalog

import (
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/stray4x/gabe-owners-db/internal/storage/heap"
	"github.com/stray4x/gabe-owners-db/internal/storage/tuple"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Relation numbers: catalog tables have fixed small numbers, user tables start at FirstUserRel as in PostgreSQL.
const (
	TablesRel    uint32 = 1
	ColumnsRel   uint32 = 2
	FirstUserRel uint32 = 16384
)

// lockName is the file whose lock marks the data directory as in use, like PostgreSQL's postmaster.pid.
const lockName = "lock"

// MaxNameLen is the longest table or column name in bytes, as PostgreSQL's NAMEDATALEN - 1.
const MaxNameLen = 63

// Errors returned by catalog operations.
var (
	ErrCorrupt            = errors.New("catalog: corrupt")
	ErrNotInitialized     = errors.New("catalog: not a gabedb data directory")
	ErrInUse              = errors.New("catalog: database is in use by another process")
	ErrAlreadyInitialized = errors.New("catalog: data directory is already initialized")
	ErrTableExists        = errors.New("catalog: table already exists")
	ErrTableNotFound      = errors.New("catalog: table does not exist")
	ErrInvalidDefinition  = errors.New("catalog: invalid table definition")
)

// Column is one column of a table.
type Column struct {
	Name    string
	Type    types.Type
	NotNull bool
	Dropped bool
	Default types.Value // the zero Value means no default
}

// Table is a table and all its columns in order, dropped ones included.
type Table struct {
	RelNum  uint32
	Name    string
	Columns []Column
}

// Schema returns the columns in the form the tuple package encodes and decodes rows with.
func (t *Table) Schema() []tuple.Column {
	schema := make([]tuple.Column, len(t.Columns))
	for i, c := range t.Columns {
		schema[i] = tuple.Column{Type: c.Type, Dropped: c.Dropped, Default: c.Default}
	}
	return schema
}

// Live returns the columns that are not dropped, in order.
func (t *Table) Live() []Column {
	var live []Column
	for _, c := range t.Columns {
		if !c.Dropped {
			live = append(live, c)
		}
	}
	return live
}

// FileName returns the name of the file of relation rel inside the data directory.
func FileName(rel uint32) string {
	return fmt.Sprintf("base/%d", rel)
}

// The catalog tables describe themselves: their rows are in gabe_tables and gabe_columns too.
var (
	tablesTable = &Table{RelNum: TablesRel, Name: "gabe_tables", Columns: []Column{
		{Name: "relnum", Type: types.Int, NotNull: true},
		{Name: "name", Type: types.Text, NotNull: true},
	}}
	columnsTable = &Table{RelNum: ColumnsRel, Name: "gabe_columns", Columns: []Column{
		{Name: "table_relnum", Type: types.Int, NotNull: true},
		{Name: "position", Type: types.Int, NotNull: true},
		{Name: "name", Type: types.Text, NotNull: true},
		{Name: "type", Type: types.Int, NotNull: true},
		{Name: "not_null", Type: types.Bool, NotNull: true},
		{Name: "dropped", Type: types.Bool, NotNull: true},
		{Name: "default_value", Type: types.Text},
	}}
)

// Catalog is an open data directory; it is not safe for concurrent use until M6.
type Catalog struct {
	fsys    vfs.FS
	lock    io.Closer
	ctlFile vfs.File
	ctl     control
	tables  *heap.Heap
	columns *heap.Heap
}

// Init creates a new database in fsys: the catalog tables, then the control file that marks it as ready.
func Init(fsys vfs.FS) (err error) {
	if ok, err := fsys.Exists(controlName); err != nil {
		return err
	} else if ok {
		return ErrAlreadyInitialized
	}
	if err := fsys.MkdirAll("base"); err != nil {
		return err
	}
	c := &Catalog{fsys: fsys}
	if c.tables, err = heap.Create(fsys, FileName(TablesRel)); err != nil {
		return err
	}
	if c.columns, err = heap.Create(fsys, FileName(ColumnsRel)); err != nil {
		return errors.Join(err, c.tables.Close())
	}
	for _, t := range []*Table{tablesTable, columnsTable} {
		if err := c.insertTable(t); err != nil {
			return errors.Join(err, c.tables.Close(), c.columns.Close())
		}
	}
	if err := errors.Join(c.tables.Close(), c.columns.Close()); err != nil {
		return err
	}
	f, err := fsys.Create(controlName)
	if err != nil {
		return err
	}
	return errors.Join(writeControl(f, control{nextRel: FirstUserRel}), f.Close())
}

// Open opens the catalog of an initialized data directory and locks it, so only one process uses it at a time.
func Open(fsys vfs.FS) (*Catalog, error) {
	if ok, err := fsys.Exists(controlName); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrNotInitialized
	}
	lock, err := fsys.Lock(lockName)
	if errors.Is(err, vfs.ErrLocked) {
		return nil, ErrInUse
	}
	if err != nil {
		return nil, err
	}
	f, err := fsys.Open(controlName)
	if err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	c := &Catalog{fsys: fsys, lock: lock, ctlFile: f}
	if c.ctl, err = readControl(f); err != nil {
		return nil, errors.Join(err, f.Close(), lock.Close())
	}
	if c.tables, err = heap.Open(fsys, FileName(TablesRel)); err != nil {
		return nil, errors.Join(corrupt(err, tablesTable.Name), f.Close(), lock.Close())
	}
	if c.columns, err = heap.Open(fsys, FileName(ColumnsRel)); err != nil {
		return nil, errors.Join(corrupt(err, columnsTable.Name), c.tables.Close(), f.Close(), lock.Close())
	}
	return c, nil
}

// Close closes the catalog files and releases the lock last.
func (c *Catalog) Close() error {
	return errors.Join(c.tables.Close(), c.columns.Close(), c.ctlFile.Close(), c.lock.Close())
}

// CreateTable records a new table and creates its empty file.
func (c *Catalog) CreateTable(name string, cols []Column) (*Table, error) {
	if err := validate(name, cols); err != nil {
		return nil, err
	}
	if _, err := c.findRelNum(name); err == nil {
		return nil, fmt.Errorf("%w: %q", ErrTableExists, name)
	} else if !errors.Is(err, ErrTableNotFound) {
		return nil, err
	}
	if c.ctl.nextRel == math.MaxUint32 {
		return nil, fmt.Errorf("catalog: out of relation numbers")
	}
	rel := c.ctl.nextRel
	c.ctl.nextRel++
	if err := writeControl(c.ctlFile, c.ctl); err != nil {
		return nil, err
	}
	h, err := heap.Create(c.fsys, FileName(rel))
	if err != nil {
		return nil, err
	}
	if err := h.Close(); err != nil {
		return nil, err
	}
	t := &Table{RelNum: rel, Name: name, Columns: append([]Column(nil), cols...)}
	if err := c.insertTable(t); err != nil {
		return nil, err
	}
	if err := errors.Join(c.tables.Sync(), c.columns.Sync()); err != nil {
		return nil, err
	}
	return t, nil
}

// OpenHeap opens the file that holds the rows of t.
func (c *Catalog) OpenHeap(t *Table) (*heap.Heap, error) {
	return heap.Open(c.fsys, FileName(t.RelNum))
}

// validate checks the names, types and defaults of a new table.
func validate(name string, cols []Column) error {
	if err := validateName("table", name); err != nil {
		return err
	}
	if len(cols) == 0 {
		return fmt.Errorf("%w: table %q has no columns", ErrInvalidDefinition, name)
	}
	seen := make(map[string]bool)
	for _, col := range cols {
		if err := validateColumn(col); err != nil {
			return err
		}
		if col.Dropped {
			continue
		}
		if seen[col.Name] {
			return fmt.Errorf("%w: column %q specified more than once", ErrInvalidDefinition, col.Name)
		}
		seen[col.Name] = true
	}
	return nil
}

// validateColumn checks the name, type and default of one column; names only need to be unique among live columns.
func validateColumn(col Column) error {
	if err := validateName("column", col.Name); err != nil {
		return err
	}
	if !col.Type.Valid() {
		return fmt.Errorf("%w: column %q has unsupported type %s", ErrInvalidDefinition, col.Name, col.Type)
	}
	if d := col.Default.Type(); d != 0 && d != col.Type {
		return fmt.Errorf("%w: default of column %q is %s, the column is %s", ErrInvalidDefinition, col.Name, d, col.Type)
	}
	return nil
}

func validateName(kind, name string) error {
	if name == "" || len(name) > MaxNameLen {
		return fmt.Errorf("%w: %s name %q must be 1 to %d bytes", ErrInvalidDefinition, kind, name, MaxNameLen)
	}
	return nil
}
