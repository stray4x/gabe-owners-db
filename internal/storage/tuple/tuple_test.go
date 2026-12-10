package tuple

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/types"
)

func cols(ts ...types.Type) []Column {
	schema := make([]Column, len(ts))
	for i, t := range ts {
		schema[i] = Column{Type: t}
	}
	return schema
}

// equal compares values including NULLs; NaN equals NaN, as in types.Compare.
func equal(a, b types.Value) bool {
	if a.Type() != b.Type() || a.IsNull() != b.IsNull() {
		return false
	}
	return a.IsNull() || types.Compare(a, b) == 0
}

func checkValues(t *testing.T, got, want []types.Value) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d values %v, want %d values %v", len(got), got, len(want), want)
	}
	for i := range want {
		if !equal(got[i], want[i]) {
			t.Errorf("value %d = %v (%s), want %v (%s)", i, got[i], got[i].Type(), want[i], want[i].Type())
		}
	}
}

func roundTrip(t *testing.T, schema []Column, values []types.Value) []byte {
	t.Helper()
	data, err := Encode(schema, values)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	got, err := Decode(schema, data)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	checkValues(t, got, values)
	return data
}

func TestRoundTrip(t *testing.T) {
	schema := cols(types.Int, types.Float, types.Text, types.Bool, types.Text)
	rows := [][]types.Value{
		{types.NewInt(1), types.NewFloat(1.5), types.NewText("Ann"), types.NewBool(true), types.NewText("")},
		{types.NewInt(math.MinInt64), types.NewFloat(math.NaN()), types.NewText("привіт"), types.NewBool(false), types.NewText(strings.Repeat("x", 1000))},
		{types.Null(types.Int), types.Null(types.Float), types.Null(types.Text), types.Null(types.Bool), types.Null(types.Text)},
		{types.NewInt(-7), types.Null(types.Float), types.NewText("a"), types.Null(types.Bool), types.NewText("b")},
	}
	for _, row := range rows {
		roundTrip(t, schema, row)
	}
}

// TestLayout pins the byte layout described in docs/format.md.
func TestLayout(t *testing.T) {
	data, err := Encode(cols(types.Int, types.Text), []types.Value{types.NewInt(1), types.NewText("Ann")})
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{
		0x02, 0x00, // 2 columns
		0x00,                                           // null bitmap: no NULLs
		0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // id = 1
		0x03, 0x00, 0x00, 0x00, // name length = 3
		'A', 'n', 'n',
	}
	if !bytes.Equal(data, want) {
		t.Errorf("Encode = % x\nwant     % x", data, want)
	}
}

func TestNullsAreNotStored(t *testing.T) {
	schema := cols(types.Int, types.Text)
	data := roundTrip(t, schema, []types.Value{types.Null(types.Int), types.NewText("x")})
	want := []byte{0x02, 0x00, 0b01, 0x01, 0x00, 0x00, 0x00, 'x'}
	if !bytes.Equal(data, want) {
		t.Errorf("Encode = % x, want % x", data, want)
	}
}

func TestWideBitmap(t *testing.T) {
	schema := make([]Column, 10)
	values := make([]types.Value, 10)
	for i := range schema {
		schema[i] = Column{Type: types.Int}
		values[i] = types.NewInt(int64(i))
	}
	values[9] = types.Null(types.Int)
	data := roundTrip(t, schema, values)
	if data[2] != 0 || data[3] != 0b10 {
		t.Errorf("bitmap = %08b %08b, want column 9 marked in the second byte", data[2], data[3])
	}
}

func TestRowsWrittenBeforeAddColumn(t *testing.T) {
	old := cols(types.Int, types.Text)
	data, err := Encode(old, []types.Value{types.NewInt(1), types.NewText("Ann")})
	if err != nil {
		t.Fatal(err)
	}
	now := append(cols(types.Int, types.Text),
		Column{Type: types.Int, Default: types.NewInt(18)},
		Column{Type: types.Bool},
	)
	got, err := Decode(now, data)
	if err != nil {
		t.Fatal(err)
	}
	checkValues(t, got, []types.Value{types.NewInt(1), types.NewText("Ann"), types.NewInt(18), types.Null(types.Bool)})
}

func TestDroppedColumns(t *testing.T) {
	schema := []Column{{Type: types.Int}, {Type: types.Text, Dropped: true}, {Type: types.Bool}}
	data := roundTrip(t, schema, []types.Value{types.NewInt(1), types.NewBool(true)})
	if data[2] != 0b010 {
		t.Errorf("bitmap = %03b, want the dropped column stored as NULL", data[2])
	}

	// A row written before the drop still holds the value, which must be skipped.
	before := cols(types.Int, types.Text, types.Bool)
	old, err := Encode(before, []types.Value{types.NewInt(2), types.NewText("gone"), types.NewBool(false)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(schema, old)
	if err != nil {
		t.Fatal(err)
	}
	checkValues(t, got, []types.Value{types.NewInt(2), types.NewBool(false)})
}

func TestEncodeErrors(t *testing.T) {
	schema := cols(types.Int, types.Text)
	tests := []struct {
		name   string
		schema []Column
		values []types.Value
	}{
		{"too few values", schema, []types.Value{types.NewInt(1)}},
		{"too many values", schema, []types.Value{types.NewInt(1), types.NewText("a"), types.NewInt(2)}},
		{"wrong type", schema, []types.Value{types.NewText("1"), types.NewText("a")}},
		{"NULL of the wrong type", schema, []types.Value{types.Null(types.Text), types.NewText("a")}},
		{"unsupported column type", []Column{{Type: 23}}, []types.Value{types.NewInt(1)}},
	}
	for _, tt := range tests {
		if _, err := Encode(tt.schema, tt.values); err == nil {
			t.Errorf("%s: no error", tt.name)
		}
	}
}

func TestDecodeCorrupt(t *testing.T) {
	schema := cols(types.Int, types.Bool)
	good, err := Encode(schema, []types.Value{types.NewInt(1), types.NewBool(true)})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"header only half", good[:1]},
		{"more columns than schema", []byte{0x03, 0x00, 0x00}},
		{"cut in the middle of an INT", good[:6]},
		{"extra bytes at the end", append(bytes.Clone(good), 0)},
		{"BOOL byte is 2", append(bytes.Clone(good[:len(good)-1]), 2)},
		{"TEXT longer than the row", []byte{0x01, 0x00, 0x00, 0xff, 0x00, 0x00, 0x00}},
	}
	textSchema := cols(types.Text)
	for _, tt := range tests {
		s := schema
		if strings.HasPrefix(tt.name, "TEXT") {
			s = textSchema
		}
		if _, err := Decode(s, tt.data); !errors.Is(err, ErrCorrupt) {
			t.Errorf("%s: err = %v, want ErrCorrupt", tt.name, err)
		}
	}
}

// FuzzDecode feeds arbitrary bytes as a row: nothing may panic, and what decodes must re-encode to the same values.
func FuzzDecode(f *testing.F) {
	schema := []Column{
		{Type: types.Int},
		{Type: types.Text},
		{Type: types.Bool, Dropped: true},
		{Type: types.Float},
		{Type: types.Int, Default: types.NewInt(18)},
	}
	seed, err := Encode(schema, []types.Value{types.NewInt(1), types.NewText("Ann"), types.NewFloat(2.5), types.Null(types.Int)})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(seed)
	f.Add([]byte{0x02, 0x00, 0x00, 1, 0, 0, 0, 0, 0, 0, 0, 3, 0, 0, 0, 'A', 'n', 'n'})
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		values, err := Decode(schema, data)
		if err != nil {
			return
		}
		again, err := Encode(schema, values)
		if err != nil {
			t.Fatalf("decoded values do not encode: %v", err)
		}
		back, err := Decode(schema, again)
		if err != nil {
			t.Fatalf("re-encoded row does not decode: %v", err)
		}
		checkValues(t, back, values)
	})
}
