// Package page implements the slotted page, the 8 KB unit of every table and index file.
package page

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	// Size is the size of every page in bytes.
	Size = 8192
	// HeaderSize is the size of the page header in bytes.
	HeaderSize = 24
	// SlotSize is the size of one slot in bytes.
	SlotSize = 4
	// Version is the page layout version written by Init.
	Version = 1
	// MaxItemSize is the largest item that fits in an empty page.
	MaxItemSize = Size - HeaderSize - SlotSize
)

// Header field offsets, see docs/format.md.
const (
	offLSN      = 0
	offChecksum = 8
	offFlags    = 12
	offLower    = 14
	offUpper    = 16
	offSpecial  = 18
	offVersion  = 20
)

// Errors returned by page operations.
var (
	ErrNoSpace     = errors.New("page: not enough free space")
	ErrEmptyItem   = errors.New("page: empty item")
	ErrInvalidSlot = errors.New("page: invalid slot number")
	ErrUnusedSlot  = errors.New("page: unused slot")
	ErrCorrupt     = errors.New("page: corrupt")
)

// Page is one page of exactly Size bytes; its methods read and change those bytes in place.
type Page []byte

// New returns an empty page.
func New() Page {
	p := make(Page, Size)
	p.Init()
	return p
}

// Init turns p into an empty page.
func (p Page) Init() {
	clear(p)
	p.put16(offLower, HeaderSize)
	p.put16(offUpper, Size)
	p.put16(offSpecial, Size)
	p.put16(offVersion, Version)
}

// NumSlots returns the number of slots, used or not.
func (p Page) NumSlots() int {
	return max((min(p.lower(), Size)-HeaderSize)/SlotSize, 0)
}

// FreeSpace returns the size of the largest item that can still be added.
func (p Page) FreeSpace() int {
	return max(p.upper()-p.lower()-SlotSize, 0)
}

// AddItem copies item into the page and returns its slot number.
func (p Page) AddItem(item []byte) (int, error) {
	if len(item) == 0 {
		return 0, ErrEmptyItem
	}
	if err := p.checkBounds(); err != nil {
		return 0, err
	}
	if len(item) > p.FreeSpace() {
		return 0, ErrNoSpace
	}
	slot := p.NumSlots()
	upper := p.upper() - len(item)
	copy(p[upper:], item)
	p.setSlot(slot, upper, len(item))
	p.put16(offLower, p.lower()+SlotSize)
	p.put16(offUpper, upper)
	return slot, nil
}

// Item returns the item in slot; the slice points into the page and is not a copy.
func (p Page) Item(slot int) ([]byte, error) {
	if slot < 0 || slot >= p.NumSlots() {
		return nil, ErrInvalidSlot
	}
	off, n := p.slot(slot)
	if off == 0 {
		return nil, ErrUnusedSlot
	}
	if n == 0 || off < HeaderSize || off+n > Size {
		return nil, fmt.Errorf("%w: slot %d points to offset %d, length %d", ErrCorrupt, slot, off, n)
	}
	return p[off : off+n : off+n], nil
}

// DeleteItem marks slot as unused; the bytes stay until the page is compacted (VACUUM, M4), and the slot number is not reused.
func (p Page) DeleteItem(slot int) error {
	if _, err := p.Item(slot); err != nil {
		return err
	}
	p.setSlot(slot, 0, 0)
	return nil
}

// Validate checks the header and every slot; call it on pages read from disk.
func (p Page) Validate() error {
	if len(p) != Size {
		return fmt.Errorf("%w: size %d", ErrCorrupt, len(p))
	}
	if v := p.get16(offVersion); v != Version {
		return fmt.Errorf("%w: version %d", ErrCorrupt, v)
	}
	if err := p.checkBounds(); err != nil {
		return err
	}
	for i := range p.NumSlots() {
		off, n := p.slot(i)
		if off == 0 && n == 0 {
			continue
		}
		if off == 0 || n == 0 || off < p.upper() || off+n > p.special() {
			return fmt.Errorf("%w: slot %d points to offset %d, length %d", ErrCorrupt, i, off, n)
		}
	}
	return nil
}

// checkBounds checks that lower, upper and special are in order and inside the page.
func (p Page) checkBounds() error {
	lower, upper, special := p.lower(), p.upper(), p.special()
	if lower < HeaderSize || lower > upper || upper > special || special > Size || (lower-HeaderSize)%SlotSize != 0 {
		return fmt.Errorf("%w: lower %d, upper %d, special %d", ErrCorrupt, lower, upper, special)
	}
	return nil
}

func (p Page) lower() int   { return p.get16(offLower) }
func (p Page) upper() int   { return p.get16(offUpper) }
func (p Page) special() int { return p.get16(offSpecial) }

// slot returns the item offset and length stored in slot i; offset 0 means unused.
func (p Page) slot(i int) (off, n int) {
	pos := HeaderSize + i*SlotSize
	return p.get16(pos), p.get16(pos + 2)
}

func (p Page) setSlot(i, off, n int) {
	pos := HeaderSize + i*SlotSize
	p.put16(pos, off)
	p.put16(pos+2, n)
}

func (p Page) get16(off int) int    { return int(binary.LittleEndian.Uint16(p[off:])) }
func (p Page) put16(off int, v int) { binary.LittleEndian.PutUint16(p[off:], uint16(v)) }
