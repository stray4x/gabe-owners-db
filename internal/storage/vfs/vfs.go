// Package vfs is the file layer: the only code that touches files, so tests can swap it.
package vfs

import (
	"errors"
	"io"
	"io/fs"
	"path/filepath"
)

// ErrLocked is returned by Lock when someone else holds the lock.
var ErrLocked = errors.New("vfs: file is locked by someone else")

// FS is a tree of files; names are relative to its root and use forward slashes.
type FS interface {
	// Open opens an existing file for reading and writing; fs.ErrNotExist if it is missing.
	Open(name string) (File, error)

	// Create makes a new empty file; fs.ErrExist if it exists, fs.ErrNotExist if its dir is missing.
	Create(name string) (File, error)

	// Remove deletes a file or an empty directory; fs.ErrNotExist if it is missing.
	Remove(name string) error

	// Exists reports whether a file or directory with this name exists.
	Exists(name string) (bool, error)

	// MkdirAll creates a directory and any missing parents; existing ones are fine.
	MkdirAll(name string) error

	// Lock takes an exclusive lock on the named file, creating it if needed; ErrLocked if it is held.
	Lock(name string) (io.Closer, error)
}

// File is an open file; offsets are explicit, so it can be shared between goroutines.
type File interface {
	// ReadAt follows io.ReaderAt: a short read returns io.EOF or another error.
	ReadAt(p []byte, off int64) (n int, err error)

	// WriteAt follows io.WriterAt; writing past the end extends the file with zeros.
	WriteAt(p []byte, off int64) (n int, err error)

	// Sync makes everything written so far durable (fsync).
	Sync() error

	// Truncate changes the file size; growing adds zero bytes.
	Truncate(size int64) error

	// Size returns the current file size in bytes.
	Size() (int64, error)

	// Close closes the file; later calls fail with fs.ErrClosed.
	Close() error
}

// checkName rejects names that are empty, absolute or leave the root (such as "../x").
func checkName(op, name string) error {
	if !filepath.IsLocal(name) {
		return &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	return nil
}
