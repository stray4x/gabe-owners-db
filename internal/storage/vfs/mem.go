package vfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"sync"
	"sync/atomic"
)

var (
	errNegativeOffset = errors.New("negative offset")
	errNegativeSize   = errors.New("negative size")
	errIsDir          = errors.New("is a directory")
	errNotDir         = errors.New("not a directory")
	errDirNotEmpty    = errors.New("directory not empty")
)

// memFS keeps files in memory for tests; Sync does nothing since nothing is on disk.
type memFS struct {
	mu     sync.Mutex
	files  map[string]*memData
	dirs   map[string]bool
	locked map[string]bool
}

// memData is a file's content, shared by all its open handles as with real files.
type memData struct {
	mu   sync.Mutex
	data []byte
}

// NewMem returns an empty in-memory FS.
func NewMem() FS {
	return &memFS{
		files:  make(map[string]*memData),
		dirs:   map[string]bool{".": true},
		locked: make(map[string]bool),
	}
}

// clean checks a name and brings it to one canonical form ("a/b", no "./").
func clean(op, name string) (string, error) {
	if err := checkName(op, name); err != nil {
		return "", err
	}
	return path.Clean(name), nil
}

func (m *memFS) Open(name string) (File, error) {
	name, err := clean("open", name)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.files[name]
	if !ok {
		if m.dirs[name] {
			return nil, &fs.PathError{Op: "open", Path: name, Err: errIsDir}
		}
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return &memFile{name: name, d: d}, nil
}

func (m *memFS) Create(name string) (File, error) {
	name, err := clean("create", name)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.files[name] != nil || m.dirs[name] {
		return nil, &fs.PathError{Op: "create", Path: name, Err: fs.ErrExist}
	}
	if !m.dirs[path.Dir(name)] {
		return nil, &fs.PathError{Op: "create", Path: name, Err: fs.ErrNotExist}
	}
	d := &memData{}
	m.files[name] = d
	return &memFile{name: name, d: d}, nil
}

func (m *memFS) Remove(name string) error {
	name, err := clean("remove", name)
	if err != nil {
		return err
	}
	if name == "." {
		return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrInvalid}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.files[name]; ok {
		// Open handles keep their memData, like an unlinked file on Unix.
		delete(m.files, name)
		return nil
	}
	if !m.dirs[name] {
		return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrNotExist}
	}
	prefix := name + "/"
	for f := range m.files {
		if strings.HasPrefix(f, prefix) {
			return &fs.PathError{Op: "remove", Path: name, Err: errDirNotEmpty}
		}
	}
	for d := range m.dirs {
		if strings.HasPrefix(d, prefix) {
			return &fs.PathError{Op: "remove", Path: name, Err: errDirNotEmpty}
		}
	}
	delete(m.dirs, name)
	return nil
}

func (m *memFS) Exists(name string) (bool, error) {
	name, err := clean("stat", name)
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.files[name] != nil || m.dirs[name], nil
}

func (m *memFS) MkdirAll(name string) error {
	name, err := clean("mkdir", name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Walk from the top: "a", "a/b", "a/b/c".
	parts := strings.Split(name, "/")
	for i := range parts {
		dir := strings.Join(parts[:i+1], "/")
		if m.files[dir] != nil {
			return &fs.PathError{Op: "mkdir", Path: dir, Err: errNotDir}
		}
		m.dirs[dir] = true
	}
	return nil
}

func (m *memFS) Lock(name string) (io.Closer, error) {
	f, err := m.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		f, err = m.Create(name)
	}
	if err != nil {
		return nil, err
	}
	f.Close()
	name, _ = clean("lock", name)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locked[name] {
		return nil, fmt.Errorf("%s: %w", name, ErrLocked)
	}
	m.locked[name] = true
	return &memLock{fs: m, name: name}, nil
}

// memLock releases an in-memory lock once.
type memLock struct {
	fs   *memFS
	name string
	once sync.Once
}

func (l *memLock) Close() error {
	l.once.Do(func() {
		l.fs.mu.Lock()
		delete(l.fs.locked, l.name)
		l.fs.mu.Unlock()
	})
	return nil
}

// memFile is one open handle of an in-memory file.
type memFile struct {
	name   string
	d      *memData
	closed atomic.Bool
}

func (f *memFile) check(op string) error {
	if f.closed.Load() {
		return &fs.PathError{Op: op, Path: f.name, Err: fs.ErrClosed}
	}
	return nil
}

func (f *memFile) ReadAt(p []byte, off int64) (int, error) {
	if err := f.check("read"); err != nil {
		return 0, err
	}
	if off < 0 {
		return 0, &fs.PathError{Op: "readat", Path: f.name, Err: errNegativeOffset}
	}
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if off >= int64(len(f.d.data)) {
		return 0, io.EOF
	}
	n := copy(p, f.d.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (f *memFile) WriteAt(p []byte, off int64) (int, error) {
	if err := f.check("write"); err != nil {
		return 0, err
	}
	if off < 0 {
		return 0, &fs.PathError{Op: "writeat", Path: f.name, Err: errNegativeOffset}
	}
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	f.d.grow(off + int64(len(p)))
	return copy(f.d.data[off:], p), nil
}

func (f *memFile) Sync() error {
	return f.check("sync")
}

func (f *memFile) Truncate(size int64) error {
	if err := f.check("truncate"); err != nil {
		return err
	}
	if size < 0 {
		return &fs.PathError{Op: "truncate", Path: f.name, Err: errNegativeSize}
	}
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if size < int64(len(f.d.data)) {
		f.d.data = f.d.data[:size]
	} else {
		f.d.grow(size)
	}
	return nil
}

func (f *memFile) Size() (int64, error) {
	if err := f.check("stat"); err != nil {
		return 0, err
	}
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	return int64(len(f.d.data)), nil
}

func (f *memFile) Close() error {
	if f.closed.Swap(true) {
		return &fs.PathError{Op: "close", Path: f.name, Err: fs.ErrClosed}
	}
	return nil
}

// grow zero-extends to size via append, so truncated bytes never reappear; caller holds d.mu.
func (d *memData) grow(size int64) {
	if size > int64(len(d.data)) {
		d.data = append(d.data, make([]byte, size-int64(len(d.data)))...)
	}
}
