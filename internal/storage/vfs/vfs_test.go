package vfs

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"sync"
	"testing"
)

// Every test runs on both implementations: the mem FS is only useful if it acts like real files.
var implementations = []struct {
	name  string
	newFS func(t *testing.T) FS
}{
	{"os", func(t *testing.T) FS { return NewOS(t.TempDir()) }},
	{"mem", func(t *testing.T) FS { return NewMem() }},
}

func forEachFS(t *testing.T, test func(t *testing.T, fsys FS)) {
	t.Helper()
	for _, impl := range implementations {
		t.Run(impl.name, func(t *testing.T) {
			test(t, impl.newFS(t))
		})
	}
}

func mustCreate(t *testing.T, fsys FS, name string) File {
	t.Helper()
	f, err := fsys.Create(name)
	if err != nil {
		t.Fatalf("Create(%q): %v", name, err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func mustOpen(t *testing.T, fsys FS, name string) File {
	t.Helper()
	f, err := fsys.Open(name)
	if err != nil {
		t.Fatalf("Open(%q): %v", name, err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func mustWriteAt(t *testing.T, f File, p []byte, off int64) {
	t.Helper()
	n, err := f.WriteAt(p, off)
	if err != nil || n != len(p) {
		t.Fatalf("WriteAt(%q, %d) = %d, %v", p, off, n, err)
	}
}

// readAll reads the whole file through ReadAt.
func readAll(t *testing.T, f File) []byte {
	t.Helper()
	size := mustSize(t, f)
	buf := make([]byte, size)
	n, err := f.ReadAt(buf, 0)
	if n != len(buf) || (err != nil && !errors.Is(err, io.EOF)) {
		t.Fatalf("ReadAt whole file = %d, %v; size is %d", n, err, size)
	}
	return buf
}

func mustSize(t *testing.T, f File) int64 {
	t.Helper()
	size, err := f.Size()
	if err != nil {
		t.Fatalf("Size: %v", err)
	}
	return size
}

func TestWriteAndRead(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		f := mustCreate(t, fsys, "t")
		mustWriteAt(t, f, []byte("hello"), 0)
		mustWriteAt(t, f, []byte("J"), 0)

		if got := readAll(t, f); string(got) != "Jello" {
			t.Errorf("content = %q, want %q", got, "Jello")
		}
		if err := f.Sync(); err != nil {
			t.Errorf("Sync: %v", err)
		}
	})
}

func TestWritePastEndFillsWithZeros(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		f := mustCreate(t, fsys, "t")
		mustWriteAt(t, f, []byte("x"), 10)

		want := append(make([]byte, 10), 'x')
		if got := readAll(t, f); !bytes.Equal(got, want) {
			t.Errorf("content = %q, want %q", got, want)
		}
	})
}

func TestReadPastEnd(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		f := mustCreate(t, fsys, "t")
		mustWriteAt(t, f, []byte("abc"), 0)

		buf := make([]byte, 5)
		n, err := f.ReadAt(buf, 1)
		if n != 2 || !errors.Is(err, io.EOF) || string(buf[:n]) != "bc" {
			t.Errorf("ReadAt across the end = %d %q, %v; want 2 \"bc\", EOF", n, buf[:n], err)
		}
		n, err = f.ReadAt(buf, 3)
		if n != 0 || !errors.Is(err, io.EOF) {
			t.Errorf("ReadAt at the end = %d, %v; want 0, EOF", n, err)
		}
	})
}

func TestTruncate(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		f := mustCreate(t, fsys, "t")
		mustWriteAt(t, f, []byte("abcdef"), 0)

		if err := f.Truncate(2); err != nil {
			t.Fatalf("Truncate(2): %v", err)
		}
		if got := readAll(t, f); string(got) != "ab" {
			t.Errorf("after shrinking: content = %q, want %q", got, "ab")
		}
		// Growing again must give zeros, not the old "cdef".
		if err := f.Truncate(6); err != nil {
			t.Fatalf("Truncate(6): %v", err)
		}
		if got := readAll(t, f); string(got) != "ab\x00\x00\x00\x00" {
			t.Errorf("after growing: content = %q, want %q", got, "ab\x00\x00\x00\x00")
		}
	})
}

func TestOpenAndCreateErrors(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		if _, err := fsys.Open("missing"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Open missing file: err = %v, want ErrNotExist", err)
		}
		mustCreate(t, fsys, "t")
		if _, err := fsys.Create("t"); !errors.Is(err, fs.ErrExist) {
			t.Errorf("Create existing file: err = %v, want ErrExist", err)
		}
		if _, err := fsys.Create("nodir/t"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Create in missing directory: err = %v, want ErrNotExist", err)
		}
	})
}

func TestHandlesShareContent(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		w := mustCreate(t, fsys, "t")
		r := mustOpen(t, fsys, "t")
		mustWriteAt(t, w, []byte("shared"), 0)

		if got := readAll(t, r); string(got) != "shared" {
			t.Errorf("read through second handle = %q, want %q", got, "shared")
		}
	})
}

func TestContentSurvivesClose(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		f, err := fsys.Create("t")
		if err != nil {
			t.Fatal(err)
		}
		mustWriteAt(t, f, []byte("kept"), 0)
		if err := f.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}

		if got := readAll(t, mustOpen(t, fsys, "t")); string(got) != "kept" {
			t.Errorf("content after reopening = %q, want %q", got, "kept")
		}
	})
}

func TestClosedFile(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		f, err := fsys.Create("t")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}

		buf := make([]byte, 1)
		if _, err := f.ReadAt(buf, 0); !errors.Is(err, fs.ErrClosed) {
			t.Errorf("ReadAt after Close: err = %v, want ErrClosed", err)
		}
		if _, err := f.WriteAt(buf, 0); !errors.Is(err, fs.ErrClosed) {
			t.Errorf("WriteAt after Close: err = %v, want ErrClosed", err)
		}
		if err := f.Close(); !errors.Is(err, fs.ErrClosed) {
			t.Errorf("second Close: err = %v, want ErrClosed", err)
		}
	})
}

func TestNegativeOffsetAndSize(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		f := mustCreate(t, fsys, "t")
		buf := make([]byte, 1)
		if _, err := f.ReadAt(buf, -1); err == nil {
			t.Error("ReadAt with negative offset: no error")
		}
		if _, err := f.WriteAt(buf, -1); err == nil {
			t.Error("WriteAt with negative offset: no error")
		}
		if err := f.Truncate(-1); err == nil {
			t.Error("Truncate to negative size: no error")
		}
	})
}

func TestRemove(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		f, err := fsys.Create("t")
		if err != nil {
			t.Fatal(err)
		}
		f.Close()

		if err := fsys.Remove("t"); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		if ok, err := fsys.Exists("t"); ok || err != nil {
			t.Errorf("Exists after Remove = %v, %v; want false, nil", ok, err)
		}
		if err := fsys.Remove("t"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("second Remove: err = %v, want ErrNotExist", err)
		}
	})
}

func TestDirectories(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		if err := fsys.MkdirAll("base/1"); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := fsys.MkdirAll("base/1"); err != nil {
			t.Errorf("MkdirAll on existing directory: %v", err)
		}
		mustCreate(t, fsys, "base/1/16385")

		for _, name := range []string{"base", "base/1", "base/1/16385"} {
			if ok, err := fsys.Exists(name); !ok || err != nil {
				t.Errorf("Exists(%q) = %v, %v; want true, nil", name, ok, err)
			}
		}
		if err := fsys.Remove("base/1"); err == nil {
			t.Error("Remove of a non-empty directory: no error")
		}
		if err := fsys.Remove("base/1/16385"); err != nil {
			t.Fatalf("Remove file: %v", err)
		}
		if err := fsys.Remove("base/1"); err != nil {
			t.Errorf("Remove of an empty directory: %v", err)
		}
	})
}

func TestInvalidNames(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		for _, name := range []string{"", "/etc/passwd", "../outside", "a/../../outside"} {
			if _, err := fsys.Create(name); !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("Create(%q): err = %v, want ErrInvalid", name, err)
			}
			if _, err := fsys.Open(name); !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("Open(%q): err = %v, want ErrInvalid", name, err)
			}
		}
		if err := fsys.Remove("."); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("Remove(\".\"): err = %v, want ErrInvalid", err)
		}
	})
}

func TestConcurrentWrites(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		mustCreate(t, fsys, "t")
		const writers, chunk = 8, 512

		var wg sync.WaitGroup
		for i := range writers {
			f := mustOpen(t, fsys, "t")
			wg.Go(func() {
				data := bytes.Repeat([]byte{byte('a' + i)}, chunk)
				if _, err := f.WriteAt(data, int64(i*chunk)); err != nil {
					t.Errorf("writer %d: %v", i, err)
				}
			})
		}
		wg.Wait()

		got := readAll(t, mustOpen(t, fsys, "t"))
		for i := range writers {
			want := bytes.Repeat([]byte{byte('a' + i)}, chunk)
			if !bytes.Equal(got[i*chunk:(i+1)*chunk], want) {
				t.Errorf("chunk %d was overwritten", i)
			}
		}
	})
}

func TestLock(t *testing.T) {
	forEachFS(t, func(t *testing.T, fsys FS) {
		first, err := fsys.Lock("lock")
		if err != nil {
			t.Fatalf("Lock: %v", err)
		}
		if ok, _ := fsys.Exists("lock"); !ok {
			t.Error("Lock did not create the file")
		}
		if _, err := fsys.Lock("lock"); !errors.Is(err, ErrLocked) {
			t.Errorf("second Lock: err = %v, want ErrLocked", err)
		}
		if err := first.Close(); err != nil {
			t.Fatalf("releasing the lock: %v", err)
		}
		again, err := fsys.Lock("lock")
		if err != nil {
			t.Fatalf("Lock after release: %v", err)
		}
		again.Close()
		if _, err := fsys.Lock("../lock"); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("Lock(../lock): err = %v, want ErrInvalid", err)
		}
	})
}
