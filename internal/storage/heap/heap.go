// Package heap stores the rows of a table as items in an unordered file of pages.
package heap

import (
	"errors"
	"fmt"
	"math"

	"github.com/stray4x/gabe-owners-db/internal/storage/page"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
)

// Errors returned by heap operations.
var (
	ErrTooLarge   = errors.New("heap: item does not fit in a page")
	ErrInvalidTID = errors.New("heap: no item at this TID")
	ErrCorrupt    = errors.New("heap: corrupt file")
)

// Heap is one open table file; it is not safe for concurrent use until M6.
type Heap struct {
	name  string
	f     vfs.File
	pages uint32
	buf   page.Page
}

// Create creates a new, empty heap file.
func Create(fsys vfs.FS, name string) (*Heap, error) {
	f, err := fsys.Create(name)
	if err != nil {
		return nil, err
	}
	return &Heap{name: name, f: f, buf: make(page.Page, page.Size)}, nil
}

// Open opens an existing heap file.
func Open(fsys vfs.FS, name string) (*Heap, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	size, err := f.Size()
	if err != nil {
		f.Close()
		return nil, err
	}
	if size%page.Size != 0 || size/page.Size > math.MaxUint32 {
		f.Close()
		return nil, fmt.Errorf("%w: %s is %d bytes, not a whole number of pages", ErrCorrupt, name, size)
	}
	return &Heap{name: name, f: f, pages: uint32(size / page.Size), buf: make(page.Page, page.Size)}, nil
}

// NumPages returns the number of pages in the file.
func (h *Heap) NumPages() uint32 { return h.pages }

// Insert stores item in the last page, or in a new page if it does not fit, and returns its TID.
func (h *Heap) Insert(item []byte) (page.TID, error) {
	if len(item) > page.MaxItemSize {
		return page.TID{}, fmt.Errorf("%w: %d bytes, at most %d", ErrTooLarge, len(item), page.MaxItemSize)
	}
	if h.pages > 0 {
		last := h.pages - 1
		if err := page.Read(h.f, last, h.buf); err != nil {
			return page.TID{}, err
		}
		slot, err := h.buf.AddItem(item)
		if err == nil {
			return h.write(last, slot)
		}
		if !errors.Is(err, page.ErrNoSpace) {
			return page.TID{}, err
		}
	}
	h.buf.Init()
	slot, err := h.buf.AddItem(item)
	if err != nil {
		return page.TID{}, err
	}
	tid, err := h.write(h.pages, slot)
	if err != nil {
		return page.TID{}, err
	}
	h.pages++
	return tid, nil
}

// write writes the page in h.buf as page n and returns the TID of slot in it.
func (h *Heap) write(n uint32, slot int) (page.TID, error) {
	if err := page.Write(h.f, n, h.buf); err != nil {
		return page.TID{}, err
	}
	return page.TID{Page: n, Slot: uint16(slot)}, nil
}

// Get returns a copy of the item at tid.
func (h *Heap) Get(tid page.TID) ([]byte, error) {
	if tid.Page >= h.pages {
		return nil, fmt.Errorf("%w: %s, the file has %d pages", ErrInvalidTID, tid, h.pages)
	}
	if err := page.Read(h.f, tid.Page, h.buf); err != nil {
		return nil, err
	}
	item, err := h.buf.Item(int(tid.Slot))
	if errors.Is(err, page.ErrInvalidSlot) || errors.Is(err, page.ErrUnusedSlot) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidTID, tid)
	}
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), item...), nil
}

// Delete removes the item at tid; Get and Scan no longer see it.
func (h *Heap) Delete(tid page.TID) error {
	if tid.Page >= h.pages {
		return fmt.Errorf("%w: %s, the file has %d pages", ErrInvalidTID, tid, h.pages)
	}
	if err := page.Read(h.f, tid.Page, h.buf); err != nil {
		return err
	}
	err := h.buf.DeleteItem(int(tid.Slot))
	if errors.Is(err, page.ErrInvalidSlot) || errors.Is(err, page.ErrUnusedSlot) {
		return fmt.Errorf("%w: %s", ErrInvalidTID, tid)
	}
	if err != nil {
		return err
	}
	return page.Write(h.f, tid.Page, h.buf)
}

// Sync makes every written page durable.
func (h *Heap) Sync() error {
	return h.f.Sync()
}

// Close syncs and closes the file.
func (h *Heap) Close() error {
	return errors.Join(h.f.Sync(), h.f.Close())
}
