package page

import (
	"errors"
	"fmt"
	"io"

	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
)

// Read reads page n of f into p and validates it; a page past the end of f gives io.EOF.
func Read(f vfs.File, n uint32, p Page) error {
	if len(p) != Size {
		return fmt.Errorf("read page %d: buffer is %d bytes, want %d", n, len(p), Size)
	}
	read, err := f.ReadAt(p, offset(n))
	if read < Size {
		switch {
		case read == 0 && errors.Is(err, io.EOF):
			return fmt.Errorf("read page %d: %w", n, io.EOF)
		case errors.Is(err, io.EOF):
			return fmt.Errorf("read page %d: %w", n, io.ErrUnexpectedEOF)
		default:
			return fmt.Errorf("read page %d: %w", n, err)
		}
	}
	if err := p.Validate(); err != nil {
		return fmt.Errorf("read page %d: %w", n, err)
	}
	return nil
}

// Write writes p as page n of f; it does not fsync.
func Write(f vfs.File, n uint32, p Page) error {
	if len(p) != Size {
		return fmt.Errorf("write page %d: buffer is %d bytes, want %d", n, len(p), Size)
	}
	if _, err := f.WriteAt(p, offset(n)); err != nil {
		return fmt.Errorf("write page %d: %w", n, err)
	}
	return nil
}

// offset returns the byte position of page n in its file.
func offset(n uint32) int64 {
	return int64(n) * Size
}
