package vfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Permissions as in PostgreSQL: only the owner of the data directory can read the files.
const (
	fileMode = 0o600
	dirMode  = 0o700
)

// osFS is an FS backed by a directory on disk.
type osFS struct {
	root string
}

// NewOS returns an FS whose files live under the directory root.
func NewOS(root string) FS {
	return &osFS{root: root}
}

func (o *osFS) path(op, name string) (string, error) {
	if err := checkName(op, name); err != nil {
		return "", err
	}
	return filepath.Join(o.root, filepath.FromSlash(name)), nil
}

func (o *osFS) Open(name string) (File, error) {
	p, err := o.path("open", name)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	return osFile{f}, nil
}

func (o *osFS) Create(name string) (File, error) {
	p, err := o.path("create", name)
	if err != nil {
		return nil, err
	}
	// O_EXCL makes creation fail if the file already exists.
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return nil, err
	}
	return osFile{f}, nil
}

func (o *osFS) Remove(name string) error {
	p, err := o.path("remove", name)
	if err != nil {
		return err
	}
	// "." is the root itself, which the database must never remove.
	if filepath.Clean(name) == "." {
		return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrInvalid}
	}
	return os.Remove(p)
}

func (o *osFS) Exists(name string) (bool, error) {
	p, err := o.path("stat", name)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (o *osFS) MkdirAll(name string) error {
	p, err := o.path("mkdir", name)
	if err != nil {
		return err
	}
	return os.MkdirAll(p, dirMode)
}

// osFile wraps *os.File, which already has every File method except Size.
type osFile struct {
	*os.File
}

func (f osFile) Size() (int64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
