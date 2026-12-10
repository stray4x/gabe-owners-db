package heap

import (
	"errors"

	"github.com/stray4x/gabe-owners-db/internal/storage/page"
)

// Scanner walks every item of a heap in TID order: page by page, slot by slot.
type Scanner struct {
	h      *Heap
	pages  uint32
	buf    page.Page
	loaded bool
	tid    page.TID
	item   []byte
	err    error
}

// Scan returns a scanner over the pages the heap has now; rows inserted later may be missed.
func (h *Heap) Scan() *Scanner {
	return &Scanner{h: h, pages: h.pages, buf: make(page.Page, page.Size)}
}

// Next moves to the next item and reports whether there is one.
func (s *Scanner) Next() bool {
	if s.err != nil {
		return false
	}
	for {
		if !s.loaded {
			if s.tid.Page >= s.pages {
				return false
			}
			if err := page.Read(s.h.f, s.tid.Page, s.buf); err != nil {
				s.err = err
				return false
			}
			s.loaded = true
			s.tid.Slot = 0
		} else {
			s.tid.Slot++
		}
		if int(s.tid.Slot) >= s.buf.NumSlots() {
			s.loaded = false
			s.tid.Page++
			continue
		}
		item, err := s.buf.Item(int(s.tid.Slot))
		if errors.Is(err, page.ErrUnusedSlot) {
			continue
		}
		if err != nil {
			s.err = err
			return false
		}
		s.item = item
		return true
	}
}

// TID returns the address of the current item.
func (s *Scanner) TID() page.TID { return s.tid }

// Item returns the current item; it points into the scanner's buffer and is valid until the next call to Next.
func (s *Scanner) Item() []byte { return s.item }

// Err returns the error that stopped the scan, if any.
func (s *Scanner) Err() error { return s.err }
