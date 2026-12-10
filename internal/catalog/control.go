package catalog

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"

	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
)

// Control file layout, see docs/format.md.
const (
	controlName    = "control"
	controlSize    = 512
	controlVersion = 1
	controlMagic   = "gabedb\x00\x00"
	offVersion     = 8
	offNextRel     = 12
	offCRC         = 16
)

// crcTable is CRC-32C (Castagnoli), the checksum PostgreSQL uses too.
var crcTable = crc32.MakeTable(crc32.Castagnoli)

// control is the content of the control file.
type control struct {
	nextRel uint32 // number of the next relation file to create
}

func (c control) encode() []byte {
	buf := make([]byte, controlSize)
	copy(buf, controlMagic)
	binary.LittleEndian.PutUint32(buf[offVersion:], controlVersion)
	binary.LittleEndian.PutUint32(buf[offNextRel:], c.nextRel)
	binary.LittleEndian.PutUint32(buf[offCRC:], crc32.Checksum(buf[:offCRC], crcTable))
	return buf
}

func decodeControl(buf []byte) (control, error) {
	if len(buf) != controlSize {
		return control{}, fmt.Errorf("%w: control file is %d bytes, want %d", ErrCorrupt, len(buf), controlSize)
	}
	if !bytes.Equal(buf[:len(controlMagic)], []byte(controlMagic)) {
		return control{}, fmt.Errorf("%w: control file does not start with the gabedb magic", ErrCorrupt)
	}
	if crc := crc32.Checksum(buf[:offCRC], crcTable); crc != binary.LittleEndian.Uint32(buf[offCRC:]) {
		return control{}, fmt.Errorf("%w: control file checksum mismatch", ErrCorrupt)
	}
	if v := binary.LittleEndian.Uint32(buf[offVersion:]); v != controlVersion {
		return control{}, fmt.Errorf("%w: control file version %d, this build reads %d", ErrCorrupt, v, controlVersion)
	}
	return control{nextRel: binary.LittleEndian.Uint32(buf[offNextRel:])}, nil
}

// writeControl overwrites the control file in place and syncs it; 512 bytes fit one disk sector.
func writeControl(f vfs.File, c control) error {
	if _, err := f.WriteAt(c.encode(), 0); err != nil {
		return fmt.Errorf("write control file: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("sync control file: %w", err)
	}
	return nil
}

func readControl(f vfs.File) (control, error) {
	size, err := f.Size()
	if err != nil {
		return control{}, err
	}
	if size != controlSize {
		return control{}, fmt.Errorf("%w: control file is %d bytes, want %d", ErrCorrupt, size, controlSize)
	}
	buf := make([]byte, controlSize)
	if n, err := f.ReadAt(buf, 0); n != controlSize {
		return control{}, fmt.Errorf("read control file: %w", err)
	}
	return decodeControl(buf)
}
