// Package tuple encodes table rows to bytes and decodes them back, see docs/format.md.
package tuple

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Column describes one column of the table schema, in column order.
type Column struct {
	Type    types.Type
	Dropped bool        // dropped columns stay in rows but are skipped when reading
	Default types.Value // value for rows written before the column was added; the zero Value means NULL
}

// ErrCorrupt is returned when the bytes of a row do not match the schema.
var ErrCorrupt = errors.New("tuple: corrupt row")

// Sizes of the encoded parts, in bytes.
const (
	countSize   = 2
	intSize     = 8
	floatSize   = 8
	boolSize    = 1
	textLenSize = 4
)

// Encode turns the values of the live (not dropped) columns into the bytes of a row.
func Encode(schema []Column, values []types.Value) ([]byte, error) {
	if len(schema) > math.MaxUint16 {
		return nil, fmt.Errorf("tuple: %d columns, at most %d allowed", len(schema), math.MaxUint16)
	}
	if err := checkSchema(schema); err != nil {
		return nil, err
	}
	row := make([]types.Value, len(schema))
	next := 0
	for i, col := range schema {
		if col.Dropped {
			row[i] = types.Null(col.Type)
			continue
		}
		if next >= len(values) {
			return nil, fmt.Errorf("tuple: got %d values, the schema has more live columns", len(values))
		}
		v := values[next]
		next++
		if v.Type() != col.Type {
			return nil, fmt.Errorf("tuple: column %d is %s, got a %s value", i, col.Type, v.Type())
		}
		row[i] = v
	}
	if next != len(values) {
		return nil, fmt.Errorf("tuple: got %d values, the schema has %d live columns", len(values), next)
	}

	buf := make([]byte, countSize+bitmapSize(len(row)), countSize+bitmapSize(len(row))+dataSize(row))
	binary.LittleEndian.PutUint16(buf, uint16(len(row)))
	bitmap := buf[countSize:]
	for i, v := range row {
		if v.IsNull() {
			bitmap[i/8] |= 1 << (i % 8)
			continue
		}
		buf = appendValue(buf, v)
	}
	return buf, nil
}

// bitmapSize is the number of bytes of the null bitmap: one bit per column.
func bitmapSize(columns int) int {
	return (columns + 7) / 8
}

// dataSize is the number of bytes the non-NULL values take.
func dataSize(row []types.Value) int {
	n := 0
	for _, v := range row {
		if v.IsNull() {
			continue
		}
		switch v.Type() {
		case types.Int:
			n += intSize
		case types.Float:
			n += floatSize
		case types.Bool:
			n += boolSize
		case types.Text:
			n += textLenSize + len(v.Text())
		}
	}
	return n
}

func appendValue(buf []byte, v types.Value) []byte {
	switch v.Type() {
	case types.Int:
		return binary.LittleEndian.AppendUint64(buf, uint64(v.Int()))
	case types.Float:
		return binary.LittleEndian.AppendUint64(buf, math.Float64bits(v.Float()))
	case types.Bool:
		if v.Bool() {
			return append(buf, 1)
		}
		return append(buf, 0)
	case types.Text:
		buf = binary.LittleEndian.AppendUint32(buf, uint32(len(v.Text())))
		return append(buf, v.Text()...)
	}
	panic(fmt.Sprintf("tuple: cannot encode %s", v.Type()))
}
