package catalog

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/storage/tuple"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

func newDB(t *testing.T, fsys vfs.FS) *Catalog {
	t.Helper()
	if err := Init(fsys); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return mustOpen(t, fsys)
}

func mustOpen(t *testing.T, fsys vfs.FS) *Catalog {
	t.Helper()
	c, err := Open(fsys)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return c
}

func mustClose(t *testing.T, c *Catalog) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func mustCreateTable(t *testing.T, c *Catalog, name string, cols ...Column) *Table {
	t.Helper()
	tbl, err := c.CreateTable(name, cols)
	if err != nil {
		t.Fatalf("CreateTable(%q): %v", name, err)
	}
	return tbl
}

func usersColumns() []Column {
	return []Column{
		{Name: "id", Type: types.Int, NotNull: true},
		{Name: "name", Type: types.Text},
		{Name: "active", Type: types.Bool},
		{Name: "score", Type: types.Float},
	}
}

func TestInitCreatesCatalogTables(t *testing.T) {
	c := newDB(t, vfs.NewMem())
	defer mustClose(t, c)

	tables, err := c.Tables()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tbl := range tables {
		names = append(names, tbl.Name)
	}
	if got := strings.Join(names, ","); got != "gabe_tables,gabe_columns" {
		t.Errorf("tables after init = %s, want gabe_tables,gabe_columns", got)
	}
	cols, err := c.Table("gabe_columns")
	if err != nil {
		t.Fatal(err)
	}
	if cols.RelNum != ColumnsRel || len(cols.Columns) != 7 || cols.Columns[6].Name != "default_value" {
		t.Errorf("gabe_columns as read from the catalog = %+v", cols)
	}
}

func TestInitTwice(t *testing.T) {
	fsys := vfs.NewMem()
	if err := Init(fsys); err != nil {
		t.Fatal(err)
	}
	if err := Init(fsys); !errors.Is(err, ErrAlreadyInitialized) {
		t.Errorf("second Init: err = %v, want ErrAlreadyInitialized", err)
	}
}

func TestOpenUninitialized(t *testing.T) {
	if _, err := Open(vfs.NewMem()); !errors.Is(err, ErrNotInitialized) {
		t.Errorf("Open of an empty directory: err = %v, want ErrNotInitialized", err)
	}
}

func TestCreateAndFindTable(t *testing.T) {
	fsys := vfs.NewMem()
	c := newDB(t, fsys)
	defer mustClose(t, c)

	users := mustCreateTable(t, c, "users", usersColumns()...)
	orders := mustCreateTable(t, c, "orders", Column{Name: "id", Type: types.Int})
	if users.RelNum != FirstUserRel || orders.RelNum != FirstUserRel+1 {
		t.Errorf("relation numbers = %d, %d; want %d, %d", users.RelNum, orders.RelNum, FirstUserRel, FirstUserRel+1)
	}
	if ok, _ := fsys.Exists("base/16384"); !ok {
		t.Error("file base/16384 was not created")
	}

	got, err := c.Table("users")
	if err != nil {
		t.Fatal(err)
	}
	if got.RelNum != users.RelNum || len(got.Columns) != 4 {
		t.Fatalf("Table(users) = %+v", got)
	}
	for i, want := range usersColumns() {
		if g := got.Columns[i]; g.Name != want.Name || g.Type != want.Type || g.NotNull != want.NotNull {
			t.Errorf("column %d = %+v, want %+v", i, g, want)
		}
	}

	if _, err := c.CreateTable("users", usersColumns()); !errors.Is(err, ErrTableExists) {
		t.Errorf("second CreateTable(users): err = %v, want ErrTableExists", err)
	}
	if _, err := c.CreateTable("gabe_tables", usersColumns()); !errors.Is(err, ErrTableExists) {
		t.Errorf("CreateTable(gabe_tables): err = %v, want ErrTableExists", err)
	}
	if _, err := c.Table("missing"); !errors.Is(err, ErrTableNotFound) {
		t.Errorf("Table(missing): err = %v, want ErrTableNotFound", err)
	}
}

func TestInvalidDefinitions(t *testing.T) {
	c := newDB(t, vfs.NewMem())
	defer mustClose(t, c)

	tests := []struct {
		name  string
		table string
		cols  []Column
	}{
		{"empty table name", "", usersColumns()},
		{"table name too long", strings.Repeat("t", MaxNameLen+1), usersColumns()},
		{"no columns", "t", nil},
		{"empty column name", "t", []Column{{Name: "", Type: types.Int}}},
		{"duplicate column", "t", []Column{{Name: "a", Type: types.Int}, {Name: "a", Type: types.Text}}},
		{"unsupported type", "t", []Column{{Name: "a", Type: 23}}},
		{"default of another type", "t", []Column{{Name: "a", Type: types.Int, Default: types.NewText("1")}}},
	}
	for _, tt := range tests {
		if _, err := c.CreateTable(tt.table, tt.cols); !errors.Is(err, ErrInvalidDefinition) {
			t.Errorf("%s: err = %v, want ErrInvalidDefinition", tt.name, err)
		}
	}
	if tables, _ := c.Tables(); len(tables) != 2 {
		t.Errorf("invalid definitions left %d tables, want only the 2 catalog tables", len(tables))
	}
}

func TestDefaultsAndFlagsSurvive(t *testing.T) {
	fsys := vfs.NewMem()
	c := newDB(t, fsys)
	mustCreateTable(t, c, "t",
		Column{Name: "age", Type: types.Int, Default: types.NewInt(18)},
		Column{Name: "ratio", Type: types.Float, Default: types.NewFloat(math.NaN())},
		Column{Name: "old", Type: types.Text, Dropped: true},
		Column{Name: "note", Type: types.Text, Default: types.NewText("")},
	)
	mustClose(t, c)

	c = mustOpen(t, fsys)
	defer mustClose(t, c)
	tbl, err := c.Table("t")
	if err != nil {
		t.Fatal(err)
	}
	cols := tbl.Columns
	if cols[0].Default.Int() != 18 || !math.IsNaN(cols[1].Default.Float()) || !cols[2].Dropped || cols[3].Default.Text() != "" {
		t.Errorf("columns after reopening = %+v", cols)
	}
	if cols[2].Default.Type() != 0 {
		t.Errorf("column without a default reads back with default %v", cols[2].Default)
	}
	if live := tbl.Live(); len(live) != 3 || live[2].Name != "note" {
		t.Errorf("Live() = %+v", live)
	}
}

func TestRelationNumbersSurviveReopen(t *testing.T) {
	fsys := vfs.NewMem()
	c := newDB(t, fsys)
	mustCreateTable(t, c, "a", Column{Name: "x", Type: types.Int})
	mustClose(t, c)

	c = mustOpen(t, fsys)
	defer mustClose(t, c)
	if b := mustCreateTable(t, c, "b", Column{Name: "x", Type: types.Int}); b.RelNum != FirstUserRel+1 {
		t.Errorf("relation number after reopening = %d, want %d", b.RelNum, FirstUserRel+1)
	}
}

func TestCorruptControlFile(t *testing.T) {
	tests := []struct {
		name    string
		corrupt func(f vfs.File) error
	}{
		{"flipped byte", func(f vfs.File) error { _, err := f.WriteAt([]byte{0xff}, offNextRel); return err }},
		{"wrong magic", func(f vfs.File) error { _, err := f.WriteAt([]byte("x"), 0); return err }},
		{"truncated", func(f vfs.File) error { return f.Truncate(100) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := vfs.NewMem()
			if err := Init(fsys); err != nil {
				t.Fatal(err)
			}
			f, err := fsys.Open(controlName)
			if err != nil {
				t.Fatal(err)
			}
			if err := tt.corrupt(f); err != nil {
				t.Fatal(err)
			}
			f.Close()
			if _, err := Open(fsys); !errors.Is(err, ErrCorrupt) {
				t.Errorf("Open: err = %v, want ErrCorrupt", err)
			}
		})
	}
}

func TestCorruptCatalogPage(t *testing.T) {
	fsys := vfs.NewMem()
	c := newDB(t, fsys)
	defer mustClose(t, c)
	f, err := fsys.Open(FileName(TablesRel))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteAt([]byte{9}, 20); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Tables(); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Tables with a corrupt page: err = %v, want ErrCorrupt", err)
	}
	if _, err := c.Table("users"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Table with a corrupt page: err = %v, want ErrCorrupt", err)
	}
}

func TestCorruptCatalogFileSize(t *testing.T) {
	fsys := vfs.NewMem()
	if err := Init(fsys); err != nil {
		t.Fatal(err)
	}
	f, err := fsys.Open(FileName(ColumnsRel))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(100); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := Open(fsys); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Open with a partial gabe_columns page: err = %v, want ErrCorrupt", err)
	}
}

func TestColumnTypeOutOfRange(t *testing.T) {
	c := newDB(t, vfs.NewMem())
	defer mustClose(t, c)
	tbl := mustCreateTable(t, c, "t", Column{Name: "a", Type: types.Int})
	// 2^32 + 16 would wrap around to 16 (BOOL) if it were cut to 32 bits.
	if err := insertRow(c.columns, columnsTable, []types.Value{
		types.NewInt(int64(tbl.RelNum)), types.NewInt(2), types.NewText("b"),
		types.NewInt(1<<32 + 16), types.NewBool(false), types.NewBool(false), types.Null(types.Text),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Table("t"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Table with type 2^32+16: err = %v, want ErrCorrupt", err)
	}
}

// TestTableSurvivesRestart is the result of part 2: without SQL, create a table, write rows, reopen and read them.
func TestTableSurvivesRestart(t *testing.T) {
	fsys := vfs.NewOS(t.TempDir())
	c := newDB(t, fsys)
	users := mustCreateTable(t, c, "users", usersColumns()...)
	rows := [][]types.Value{
		{types.NewInt(1), types.NewText("Ann"), types.NewBool(true), types.NewFloat(9.5)},
		{types.NewInt(2), types.NewText("Bob"), types.NewBool(false), types.Null(types.Float)},
		{types.NewInt(3), types.Null(types.Text), types.Null(types.Bool), types.NewFloat(-1)},
	}
	h, err := c.OpenHeap(users)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		data, err := tuple.Encode(users.Schema(), row)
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
	mustClose(t, c)

	c = mustOpen(t, fsys)
	defer mustClose(t, c)
	users, err = c.Table("users")
	if err != nil {
		t.Fatal(err)
	}
	h, err = c.OpenHeap(users)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	var got []string
	s := h.Scan()
	for s.Next() {
		row, err := tuple.Decode(users.Schema(), s.Item())
		if err != nil {
			t.Fatal(err)
		}
		var fields []string
		for _, v := range row {
			fields = append(fields, v.String())
		}
		got = append(got, strings.Join(fields, "|"))
	}
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	want := []string{"1|Ann|t|9.5", "2|Bob|f|NULL", "3|NULL|NULL|-1"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("rows after restart:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestOnlyOneOpen(t *testing.T) {
	for name, fsys := range map[string]vfs.FS{"mem": vfs.NewMem(), "os": vfs.NewOS(t.TempDir())} {
		t.Run(name, func(t *testing.T) {
			c := newDB(t, fsys)
			if _, err := Open(fsys); !errors.Is(err, ErrInUse) {
				t.Errorf("second Open while the first is open: err = %v, want ErrInUse", err)
			}
			mustClose(t, c)
			mustClose(t, mustOpen(t, fsys))
		})
	}
}

func TestDropTable(t *testing.T) {
	fsys := vfs.NewMem()
	c := newDB(t, fsys)
	mustCreateTable(t, c, "a", Column{Name: "x", Type: types.Int})
	mustCreateTable(t, c, "b", Column{Name: "y", Type: types.Int})
	if err := c.DropTable("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Table("a"); !errors.Is(err, ErrTableNotFound) {
		t.Errorf("Table after DropTable: err = %v", err)
	}
	if ok, _ := fsys.Exists(FileName(FirstUserRel)); ok {
		t.Error("the table file is still there")
	}
	if err := c.DropTable("a"); !errors.Is(err, ErrTableNotFound) {
		t.Errorf("second DropTable: err = %v", err)
	}
	if err := c.DropTable("gabe_tables"); !errors.Is(err, ErrSystemTable) {
		t.Errorf("DropTable(gabe_tables): err = %v, want ErrSystemTable", err)
	}
	again := mustCreateTable(t, c, "a", Column{Name: "z", Type: types.Text})
	if again.RelNum != FirstUserRel+2 {
		t.Errorf("recreated table got relation number %d, want %d: numbers are never reused", again.RelNum, FirstUserRel+2)
	}
	mustClose(t, c)
	c = mustOpen(t, fsys)
	defer mustClose(t, c)
	tables, err := c.Tables()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tbl := range tables {
		names = append(names, tbl.Name)
	}
	if got := strings.Join(names, ","); got != "gabe_tables,gabe_columns,b,a" {
		t.Errorf("tables after reopening = %s", got)
	}
}

func TestAlterColumns(t *testing.T) {
	fsys := vfs.NewMem()
	c := newDB(t, fsys)
	mustCreateTable(t, c, "t", Column{Name: "a", Type: types.Int}, Column{Name: "b", Type: types.Text})

	if _, err := c.AddColumn("t", Column{Name: "c", Type: types.Int, Default: types.NewInt(18)}); err != nil {
		t.Fatal(err)
	}
	if err := c.DropColumn("t", "b"); err != nil {
		t.Fatal(err)
	}
	if err := c.RenameColumn("t", "a", "id"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddColumn("t", Column{Name: "b", Type: types.Bool}); err != nil {
		t.Fatalf("adding a column with the name of a dropped one: %v", err)
	}
	mustClose(t, c)

	c = mustOpen(t, fsys)
	defer mustClose(t, c)
	tbl, err := c.Table("t")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, col := range tbl.Columns {
		s := col.Name + ":" + col.Type.String()
		if col.Dropped {
			s += ":dropped"
		}
		if col.Default.Type() != 0 {
			s += "=" + col.Default.String()
		}
		got = append(got, s)
	}
	if want := "id:INT b:TEXT:dropped c:INT=18 b:BOOL"; strings.Join(got, " ") != want {
		t.Errorf("columns = %s, want %s", strings.Join(got, " "), want)
	}

	tests := []struct {
		name string
		err  error
		want error
	}{
		{"add existing", func() error { _, err := c.AddColumn("t", Column{Name: "c", Type: types.Int}); return err }(), ErrColumnExists},
		{"drop missing", c.DropColumn("t", "nope"), ErrColumnNotFound},
		{"drop dropped", c.DropColumn("t", "x"), ErrColumnNotFound},
		{"rename to existing", c.RenameColumn("t", "id", "c"), ErrColumnExists},
		{"rename missing", c.RenameColumn("t", "nope", "x"), ErrColumnNotFound},
		{"rename too long", c.RenameColumn("t", "id", strings.Repeat("x", MaxNameLen+1)), ErrInvalidDefinition},
		{"alter catalog", c.DropColumn("gabe_columns", "name"), ErrSystemTable},
		{"alter missing table", c.DropColumn("nope", "a"), ErrTableNotFound},
	}
	for _, tt := range tests {
		if !errors.Is(tt.err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.name, tt.err, tt.want)
		}
	}
}
