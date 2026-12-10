package page

import "fmt"

// TID is the address of an item in a file of pages: page number and slot number.
type TID struct {
	Page uint32
	Slot uint16
}

// String prints the TID as PostgreSQL prints ctid, for example "(5,17)".
func (t TID) String() string {
	return fmt.Sprintf("(%d,%d)", t.Page, t.Slot)
}
