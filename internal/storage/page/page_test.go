package page

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func mustAdd(t *testing.T, p Page, item []byte) int {
	t.Helper()
	slot, err := p.AddItem(item)
	if err != nil {
		t.Fatalf("AddItem(%d bytes): %v", len(item), err)
	}
	return slot
}

func mustItem(t *testing.T, p Page, slot int) []byte {
	t.Helper()
	item, err := p.Item(slot)
	if err != nil {
		t.Fatalf("Item(%d): %v", slot, err)
	}
	return item
}

func TestNewPage(t *testing.T) {
	p := New()
	if err := p.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if n := p.NumSlots(); n != 0 {
		t.Errorf("NumSlots = %d, want 0", n)
	}
	if free := p.FreeSpace(); free != MaxItemSize {
		t.Errorf("FreeSpace = %d, want %d", free, MaxItemSize)
	}
}

func TestAddAndReadItems(t *testing.T) {
	p := New()
	items := [][]byte{[]byte("hello"), []byte("world!"), bytes.Repeat([]byte{7}, 300)}
	for i, item := range items {
		if slot := mustAdd(t, p, item); slot != i {
			t.Errorf("item %d went to slot %d", i, slot)
		}
	}
	for i, item := range items {
		if got := mustItem(t, p, i); !bytes.Equal(got, item) {
			t.Errorf("Item(%d) = %q, want %q", i, got, item)
		}
	}
	used := HeaderSize + len(items)*SlotSize + 5 + 6 + 300
	if free := p.FreeSpace(); free != Size-used-SlotSize {
		t.Errorf("FreeSpace = %d, want %d", free, Size-used-SlotSize)
	}
	if err := p.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

// TestLayout pins the byte layout described in docs/format.md.
func TestLayout(t *testing.T) {
	p := New()
	mustAdd(t, p, []byte("hello"))
	mustAdd(t, p, []byte("world!"))

	u16 := func(off int) int { return int(binary.LittleEndian.Uint16(p[off:])) }
	checks := []struct {
		name      string
		got, want int
	}{
		{"LSN", int(binary.LittleEndian.Uint64(p[offLSN:])), 0},
		{"checksum", int(binary.LittleEndian.Uint32(p[offChecksum:])), 0},
		{"flags", u16(offFlags), 0},
		{"lower", u16(offLower), HeaderSize + 2*SlotSize},
		{"upper", u16(offUpper), Size - 5 - 6},
		{"special", u16(offSpecial), Size},
		{"version", u16(offVersion), Version},
		{"slot 0 offset", u16(HeaderSize), Size - 5},
		{"slot 0 length", u16(HeaderSize + 2), 5},
		{"slot 1 offset", u16(HeaderSize + SlotSize), Size - 5 - 6},
		{"slot 1 length", u16(HeaderSize + SlotSize + 2), 6},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
	if got := string(p[Size-11:]); got != "world!hello" {
		t.Errorf("end of page = %q, want items stored from the end", got)
	}
}

func TestFillPage(t *testing.T) {
	p := New()
	item := bytes.Repeat([]byte{1}, 100)
	count := 0
	for {
		if _, err := p.AddItem(item); err != nil {
			if !errors.Is(err, ErrNoSpace) {
				t.Fatalf("AddItem: %v", err)
			}
			break
		}
		count++
	}
	if want := (Size - HeaderSize) / (100 + SlotSize); count != want {
		t.Errorf("fitted %d items, want %d", count, want)
	}
	if err := p.Validate(); err != nil {
		t.Errorf("full page fails Validate: %v", err)
	}
}

func TestExactFit(t *testing.T) {
	p := New()
	mustAdd(t, p, []byte("abc"))
	mustAdd(t, p, bytes.Repeat([]byte{2}, p.FreeSpace()))
	if free := p.FreeSpace(); free != 0 {
		t.Errorf("FreeSpace after exact fit = %d, want 0", free)
	}
	if _, err := p.AddItem([]byte("x")); !errors.Is(err, ErrNoSpace) {
		t.Errorf("AddItem on full page: err = %v, want ErrNoSpace", err)
	}
}

func TestAddItemErrors(t *testing.T) {
	p := New()
	if _, err := p.AddItem(nil); !errors.Is(err, ErrEmptyItem) {
		t.Errorf("empty item: err = %v, want ErrEmptyItem", err)
	}
	if _, err := p.AddItem(make([]byte, MaxItemSize+1)); !errors.Is(err, ErrNoSpace) {
		t.Errorf("item larger than a page: err = %v, want ErrNoSpace", err)
	}
	mustAdd(t, p, make([]byte, MaxItemSize))
}

func TestItemErrors(t *testing.T) {
	p := New()
	mustAdd(t, p, []byte("a"))
	for _, slot := range []int{-1, 1, 100} {
		if _, err := p.Item(slot); !errors.Is(err, ErrInvalidSlot) {
			t.Errorf("Item(%d): err = %v, want ErrInvalidSlot", slot, err)
		}
	}
	p.setSlot(0, 0, 0)
	if _, err := p.Item(0); !errors.Is(err, ErrUnusedSlot) {
		t.Errorf("Item on unused slot: err = %v, want ErrUnusedSlot", err)
	}
}

func TestItemCannotGrowIntoNeighbour(t *testing.T) {
	p := New()
	mustAdd(t, p, []byte("first"))
	mustAdd(t, p, []byte("second"))
	_ = append(mustItem(t, p, 1), "XXXX"...)
	if got := mustItem(t, p, 0); string(got) != "first" {
		t.Errorf("appending to item 1 changed item 0 to %q", got)
	}
}

func TestValidateFindsCorruption(t *testing.T) {
	tests := []struct {
		name    string
		corrupt func(p Page)
	}{
		{"zero page", func(p Page) { clear(p) }},
		{"wrong version", func(p Page) { p.put16(offVersion, 2) }},
		{"lower below header", func(p Page) { p.put16(offLower, HeaderSize-SlotSize) }},
		{"lower above upper", func(p Page) { p.put16(offLower, p.upper()+SlotSize) }},
		{"lower between slots", func(p Page) { p.put16(offLower, p.lower()+1) }},
		{"upper above special", func(p Page) { p.put16(offUpper, Size+1) }},
		{"special past the page", func(p Page) { p.put16(offSpecial, Size+8) }},
		{"slot points into free space", func(p Page) { p.setSlot(0, p.upper()-10, 5) }},
		{"slot runs past the page", func(p Page) { p.setSlot(0, Size-2, 5) }},
		{"slot with zero length", func(p Page) { p.setSlot(0, p.upper(), 0) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New()
			mustAdd(t, p, []byte("hello"))
			tt.corrupt(p)
			if err := p.Validate(); !errors.Is(err, ErrCorrupt) {
				t.Errorf("Validate: err = %v, want ErrCorrupt", err)
			}
		})
	}
}

// FuzzPage feeds arbitrary bytes as a page: nothing may panic, and a valid page must stay valid.
func FuzzPage(f *testing.F) {
	f.Add([]byte(New()))
	withItems := New()
	withItems.AddItem([]byte("hello"))
	withItems.AddItem([]byte("world!"))
	f.Add([]byte(withItems))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		p := make(Page, Size)
		copy(p, data)
		valid := p.Validate() == nil
		_ = p.FreeSpace()
		for i := -1; i <= p.NumSlots(); i++ {
			_, err := p.Item(i)
			if valid && i >= 0 && i < p.NumSlots() && err != nil && !errors.Is(err, ErrUnusedSlot) {
				t.Fatalf("valid page, Item(%d): %v", i, err)
			}
		}
		before := p.NumSlots()
		slot, err := p.AddItem([]byte("x"))
		if !valid || err != nil {
			return
		}
		if slot != before {
			t.Fatalf("AddItem returned slot %d, want %d", slot, before)
		}
		if err := p.Validate(); err != nil {
			t.Fatalf("page invalid after AddItem: %v", err)
		}
		if got, err := p.Item(slot); err != nil || string(got) != "x" {
			t.Fatalf("Item(%d) after AddItem = %q, %v", slot, got, err)
		}
	})
}

func TestDeleteItem(t *testing.T) {
	p := New()
	mustAdd(t, p, []byte("a"))
	mustAdd(t, p, []byte("b"))
	free := p.FreeSpace()
	if err := p.DeleteItem(0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Item(0); !errors.Is(err, ErrUnusedSlot) {
		t.Errorf("Item of a deleted slot: err = %v, want ErrUnusedSlot", err)
	}
	if got := mustItem(t, p, 1); string(got) != "b" {
		t.Errorf("the other item changed to %q", got)
	}
	if err := p.Validate(); err != nil {
		t.Errorf("page with a deleted item fails Validate: %v", err)
	}
	if p.FreeSpace() != free || p.NumSlots() != 2 {
		t.Error("deleting must not move items or reuse the slot before compaction")
	}
	if err := p.DeleteItem(0); !errors.Is(err, ErrUnusedSlot) {
		t.Errorf("second delete: err = %v, want ErrUnusedSlot", err)
	}
	if err := p.DeleteItem(5); !errors.Is(err, ErrInvalidSlot) {
		t.Errorf("delete of a missing slot: err = %v, want ErrInvalidSlot", err)
	}
}
