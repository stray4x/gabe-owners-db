package heap

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/stray4x/gabe-owners-db/internal/storage/page"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
)

// stored is one row of the model: what was inserted and where the heap put it.
type stored struct {
	tid  page.TID
	item []byte
}

func mustCreate(t *testing.T, fsys vfs.FS) *Heap {
	t.Helper()
	h, err := Create(fsys, "16384")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return h
}

func mustReopen(t *testing.T, fsys vfs.FS, h *Heap) *Heap {
	t.Helper()
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	h, err := Open(fsys, "16384")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return h
}

// checkAgainstModel checks Get for every row and that Scan returns exactly the model, in order.
func checkAgainstModel(t *testing.T, h *Heap, model []stored) {
	t.Helper()
	for _, row := range model {
		got, err := h.Get(row.tid)
		if err != nil {
			t.Fatalf("Get(%s): %v", row.tid, err)
		}
		if !bytes.Equal(got, row.item) {
			t.Fatalf("Get(%s) returned %d bytes, want the %d inserted", row.tid, len(got), len(row.item))
		}
	}
	s := h.Scan()
	i := 0
	for s.Next() {
		if i >= len(model) {
			t.Fatalf("Scan returned more than the %d inserted rows", len(model))
		}
		if s.TID() != model[i].tid || !bytes.Equal(s.Item(), model[i].item) {
			t.Fatalf("Scan row %d is %s, want %s", i, s.TID(), model[i].tid)
		}
		i++
	}
	if err := s.Err(); err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if i != len(model) {
		t.Fatalf("Scan returned %d rows, want %d", i, len(model))
	}
}

// TestModel inserts random items and compares the heap with a plain slice, before and after reopening.
func TestModel(t *testing.T) {
	seed := uint64(time.Now().UnixNano())
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("random seed: %d", seed)
		}
	})
	rng := rand.New(rand.NewPCG(seed, 0))
	inserts := 3000
	if testing.Short() {
		inserts = 500
	}

	for _, fsys := range []vfs.FS{vfs.NewMem(), vfs.NewOS(t.TempDir())} {
		h := mustCreate(t, fsys)
		var model []stored
		for i := range inserts {
			size := 1 + rng.IntN(300)
			if rng.IntN(50) == 0 {
				size = 1 + rng.IntN(page.MaxItemSize)
			}
			item := bytes.Repeat([]byte{byte(i)}, size)
			tid, err := h.Insert(item)
			if err != nil {
				t.Fatalf("Insert %d (%d bytes): %v", i, size, err)
			}
			if n := len(model); n > 0 && !tidLess(model[n-1].tid, tid) {
				t.Fatalf("Insert %d got %s, not after the previous %s", i, tid, model[n-1].tid)
			}
			model = append(model, stored{tid, item})
		}
		checkAgainstModel(t, h, model)
		h = mustReopen(t, fsys, h)
		checkAgainstModel(t, h, model)
		if err := h.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func tidLess(a, b page.TID) bool {
	return a.Page < b.Page || (a.Page == b.Page && a.Slot < b.Slot)
}

func TestFillsPagesInOrder(t *testing.T) {
	h := mustCreate(t, vfs.NewMem())
	item := make([]byte, 1000)
	var tids []string
	for range 10 {
		tid, err := h.Insert(item)
		if err != nil {
			t.Fatal(err)
		}
		tids = append(tids, tid.String())
	}
	got := fmt.Sprint(tids)
	want := "[(0,0) (0,1) (0,2) (0,3) (0,4) (0,5) (0,6) (0,7) (1,0) (1,1)]"
	if got != want {
		t.Errorf("TIDs = %s\nwant   %s", got, want)
	}
	if h.NumPages() != 2 {
		t.Errorf("NumPages = %d, want 2", h.NumPages())
	}
}

func TestEmptyHeap(t *testing.T) {
	h := mustCreate(t, vfs.NewMem())
	s := h.Scan()
	if s.Next() {
		t.Errorf("Scan of an empty heap returned %s", s.TID())
	}
	if s.Err() != nil {
		t.Errorf("Scan: %v", s.Err())
	}
}

func TestItemSizeLimit(t *testing.T) {
	h := mustCreate(t, vfs.NewMem())
	if _, err := h.Insert(make([]byte, page.MaxItemSize+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("Insert of %d bytes: err = %v, want ErrTooLarge", page.MaxItemSize+1, err)
	}
	if _, err := h.Insert([]byte("small")); err != nil {
		t.Fatal(err)
	}
	tid, err := h.Insert(make([]byte, page.MaxItemSize))
	if err != nil {
		t.Fatalf("Insert of exactly MaxItemSize: %v", err)
	}
	if tid != (page.TID{Page: 1, Slot: 0}) {
		t.Errorf("full-page item went to %s, want (1,0)", tid)
	}
}

func TestGetInvalidTID(t *testing.T) {
	h := mustCreate(t, vfs.NewMem())
	if _, err := h.Insert([]byte("a")); err != nil {
		t.Fatal(err)
	}
	for _, tid := range []page.TID{{Page: 1, Slot: 0}, {Page: 0, Slot: 1}} {
		if _, err := h.Get(tid); !errors.Is(err, ErrInvalidTID) {
			t.Errorf("Get(%s): err = %v, want ErrInvalidTID", tid, err)
		}
	}
}

func TestGetReturnsACopy(t *testing.T) {
	h := mustCreate(t, vfs.NewMem())
	tid, err := h.Insert([]byte("abc"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.Get(tid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Insert([]byte("xyz")); err != nil {
		t.Fatal(err)
	}
	if string(got) != "abc" {
		t.Errorf("item returned by Get changed to %q after another Insert", got)
	}
}

func TestOpenPartialPage(t *testing.T) {
	fsys := vfs.NewMem()
	f, err := fsys.Create("16384")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(make([]byte, page.Size+100), 0); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := Open(fsys, "16384"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Open of a file with a partial page: err = %v, want ErrCorrupt", err)
	}
}

func TestDelete(t *testing.T) {
	fsys := vfs.NewMem()
	h := mustCreate(t, fsys)
	var tids []page.TID
	for _, s := range []string{"a", "b", "c"} {
		tid, err := h.Insert([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		tids = append(tids, tid)
	}
	if err := h.Delete(tids[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Get(tids[1]); !errors.Is(err, ErrInvalidTID) {
		t.Errorf("Get of a deleted row: err = %v, want ErrInvalidTID", err)
	}
	if err := h.Delete(tids[1]); !errors.Is(err, ErrInvalidTID) {
		t.Errorf("second Delete: err = %v, want ErrInvalidTID", err)
	}
	if err := h.Delete(page.TID{Page: 9}); !errors.Is(err, ErrInvalidTID) {
		t.Errorf("Delete past the end: err = %v, want ErrInvalidTID", err)
	}
	h = mustReopen(t, fsys, h)
	defer h.Close()
	checkAgainstModel(t, h, []stored{{tids[0], []byte("a")}, {tids[2], []byte("c")}})
}
