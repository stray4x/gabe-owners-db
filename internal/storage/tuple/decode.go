package tuple

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Decode turns the bytes of a row back into the values of the live columns of schema.
func Decode(schema []Column, data []byte) ([]types.Value, error) {
	if err := checkSchema(schema); err != nil {
		return nil, err
	}
	if len(data) < countSize {
		return nil, fmt.Errorf("%w: %d bytes, too short for a header", ErrCorrupt, len(data))
	}
	stored := int(binary.LittleEndian.Uint16(data))
	if stored > len(schema) {
		return nil, fmt.Errorf("%w: row has %d columns, schema has %d", ErrCorrupt, stored, len(schema))
	}
	pos := countSize + bitmapSize(stored)
	if pos > len(data) {
		return nil, fmt.Errorf("%w: null bitmap runs past the end", ErrCorrupt)
	}
	bitmap := data[countSize:pos]

	values := make([]types.Value, 0, len(schema))
	for i, col := range schema {
		var v types.Value
		switch {
		case i >= stored:
			v = missing(col)
		case bitmap[i/8]&(1<<(i%8)) != 0:
			v = types.Null(col.Type)
		default:
			var err error
			if v, pos, err = decodeValue(col.Type, data, pos); err != nil {
				return nil, fmt.Errorf("%w: column %d: %v", ErrCorrupt, i, err)
			}
		}
		if !col.Dropped {
			values = append(values, v)
		}
	}
	if pos != len(data) {
		return nil, fmt.Errorf("%w: %d bytes left after the last column", ErrCorrupt, len(data)-pos)
	}
	return values, nil
}

// missing returns the value of a column added after the row was written.
func missing(col Column) types.Value {
	if col.Default.Type() == col.Type {
		return col.Default
	}
	return types.Null(col.Type)
}

// decodeValue reads one non-NULL value of type t at pos and returns the position after it.
func decodeValue(t types.Type, data []byte, pos int) (types.Value, int, error) {
	need := func(n int) error {
		if n > len(data)-pos {
			return fmt.Errorf("%s needs %d bytes, %d left", t, n, len(data)-pos)
		}
		return nil
	}
	switch t {
	case types.Int:
		if err := need(intSize); err != nil {
			return types.Value{}, 0, err
		}
		return types.NewInt(int64(binary.LittleEndian.Uint64(data[pos:]))), pos + intSize, nil
	case types.Float:
		if err := need(floatSize); err != nil {
			return types.Value{}, 0, err
		}
		bits := binary.LittleEndian.Uint64(data[pos:])
		return types.NewFloat(math.Float64frombits(bits)), pos + floatSize, nil
	case types.Bool:
		if err := need(boolSize); err != nil {
			return types.Value{}, 0, err
		}
		if b := data[pos]; b > 1 {
			return types.Value{}, 0, fmt.Errorf("BOOL byte is %d, want 0 or 1", b)
		}
		return types.NewBool(data[pos] == 1), pos + boolSize, nil
	case types.Text:
		if err := need(textLenSize); err != nil {
			return types.Value{}, 0, err
		}
		n := binary.LittleEndian.Uint32(data[pos:])
		pos += textLenSize
		if uint64(n) > uint64(len(data)-pos) {
			return types.Value{}, 0, fmt.Errorf("TEXT of %d bytes, %d left", n, len(data)-pos)
		}
		return types.NewText(string(data[pos : pos+int(n)])), pos + int(n), nil
	}
	return types.Value{}, 0, fmt.Errorf("unsupported type %s", t)
}

// checkSchema rejects schemas with unsupported column types.
func checkSchema(schema []Column) error {
	for i, col := range schema {
		if !col.Type.Valid() {
			return fmt.Errorf("tuple: column %d has unsupported type %s", i, col.Type)
		}
	}
	return nil
}
