package page

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
)

func TestReadWrite(t *testing.T) {
	f, err := vfs.NewMem().Create("t")
	if err != nil {
		t.Fatal(err)
	}
	p0, p2 := New(), New()
	mustAdd(t, p0, []byte("page zero"))
	mustAdd(t, p2, []byte("page two"))
	if err := Write(f, 0, p0); err != nil {
		t.Fatalf("Write page 0: %v", err)
	}
	if err := Write(f, 2, p2); err != nil {
		t.Fatalf("Write page 2: %v", err)
	}
	if size, _ := f.Size(); size != 3*Size {
		t.Errorf("file size = %d, want %d", size, 3*Size)
	}

	got := make(Page, Size)
	if err := Read(f, 2, got); err != nil {
		t.Fatalf("Read page 2: %v", err)
	}
	if !bytes.Equal(got, p2) {
		t.Error("page 2 read back differs from what was written")
	}
	if err := Read(f, 1, got); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Read of never-written page 1: err = %v, want ErrCorrupt", err)
	}
	if err := Read(f, 3, got); !errors.Is(err, io.EOF) {
		t.Errorf("Read past the end: err = %v, want io.EOF", err)
	}
}

func TestReadPartialPage(t *testing.T) {
	f, err := vfs.NewMem().Create("t")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(make([]byte, 100), 0); err != nil {
		t.Fatal(err)
	}
	if err := Read(f, 0, make(Page, Size)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("Read of a 100-byte file: err = %v, want io.ErrUnexpectedEOF", err)
	}
}

func TestWrongBufferSize(t *testing.T) {
	f, err := vfs.NewMem().Create("t")
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(f, 0, make(Page, 10)); err == nil {
		t.Error("Write of a 10-byte page: no error")
	}
	if err := Read(f, 0, make(Page, 10)); err == nil {
		t.Error("Read into a 10-byte buffer: no error")
	}
}

// TestPageSurvivesReopen is the result of part 1: a page written to a real file reads back after reopening.
func TestPageSurvivesReopen(t *testing.T) {
	fsys := vfs.NewOS(t.TempDir())
	f, err := fsys.Create("16385")
	if err != nil {
		t.Fatal(err)
	}
	p := New()
	mustAdd(t, p, []byte("hello"))
	mustAdd(t, p, []byte("world!"))
	if err := Write(f, 0, p); err != nil {
		t.Fatal(err)
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	f, err = fsys.Open("16385")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got := make(Page, Size)
	if err := Read(f, 0, got); err != nil {
		t.Fatalf("Read after reopening: %v", err)
	}
	for slot, want := range []string{"hello", "world!"} {
		if item := mustItem(t, got, slot); string(item) != want {
			t.Errorf("Item(%d) = %q, want %q", slot, item, want)
		}
	}
}
