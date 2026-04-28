package rnbt

import (
	"encoding/binary"
	"errors"
	"math"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/toros100/easynbt/nbt"
)

// testUnmarshalHelper unmarshals data into a fresh *H with UnmarshalNBT and checks that:
// 1. returned err is nil
// 2. number of bytes consumed is len(data)
// 3. unmarshaled name is expectedName
// 4. resulting value is expectedVal (according to cmp.Equal)
func testUnmarshalHelper[H any](t *testing.T, data []byte, expectedName string, expectedVal H) {

	t.Helper()

	dst := new(H)

	name, k, err := UnmarshalNBT(dst, data)

	if err != nil {
		t.Fatalf("expected err nil, but found %v", err)
	}

	if name != expectedName {
		t.Fatalf("expected name %q, but found %q", expectedName, name)
	}

	if k != len(data) {
		t.Fatalf("expected to consume %v bytes, but consumed %v", len(data), k)
	}

	if !cmp.Equal(*dst, expectedVal) {
		t.Fatalf("unmarshaling did not produce expected value: %v", cmp.Diff(*dst, expectedVal))
	}
}

// TODO:
// unmarshals data into a fresh *H with UnmarshalNBT and expects the given error (w.r.t. errors.Is)
// the tags name is ignored (but must be present in data)
func testUnmarshalExpectErrHelper[H any](t *testing.T, data []byte, expectedErr error) {
	t.Helper()

	dst := new(H)

	_, _, err := UnmarshalNBT(dst, data)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected err %v, but found %v", expectedErr, err)
	}

}

func TestPrimitive(t *testing.T) {

	data0 := []byte{nbt.TagByte, 0, 4, 'b', 'y', 't', 'e', 99}
	testUnmarshalHelper(t, data0, "byte", int8(99))

	data1 := []byte{nbt.TagShort, 0, 5, 's', 'h', 'o', 'r', 't', 0, 200}
	testUnmarshalHelper(t, data1, "short", int16(200))

	data2 := []byte{nbt.TagInt, 0, 3, 'i', 'n', 't', 0, 0, 0, 9}
	testUnmarshalHelper(t, data2, "int", int32(9))

	data3 := []byte{nbt.TagLong, 0, 4, 'l', 'o', 'n', 'g', 0, 0, 0, 0, 0, 0, 0, 50}
	testUnmarshalHelper(t, data3, "long", int64(50))

	data4 := append([]byte{nbt.TagFloat, 0, 5, 'f', 'l', 'o', 'a', 't'}, beFloat32Bytes(math.Pi)...)
	testUnmarshalHelper(t, data4, "float", float32(math.Pi))

	data5 := append([]byte{nbt.TagDouble, 0, 6, 'd', 'o', 'u', 'b', 'l', 'e'}, beFloat64Bytes(math.Pi)...)
	testUnmarshalHelper(t, data5, "double", float64(math.Pi))

	data6 := []byte{nbt.TagString, 0, 6, 's', 't', 'r', 'i', 'n', 'g',
		0, 11, 'h', 'e', 'l', 'l', 'o', ' ', 'w', 'o', 'r', 'l', 'd'}
	testUnmarshalHelper(t, data6, "string", "hello world")
}

type NamedByte int8

func (n *NamedByte) TagType() byte {
	return nbt.TagByte
}

func (n *NamedByte) UnmarshalPayload(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nbt.ErrUnexpectedEOF
	}
	*n = NamedByte(data[0])
	return 1, nil
}

func TestNamed(t *testing.T) {

	data := []byte{nbt.TagByte, 0, 0, 7}

	exp := NamedByte(7)
	testUnmarshalHelper(t, data, "", exp)

	data2 := []byte{nbt.TagCompound, 0, 0, nbt.TagByte, 0, 1, 'X', 3, nbt.TagEnd}

	exp2 := struct{ X NamedByte }{X: NamedByte(3)}

	testUnmarshalHelper(t, data2, "", exp2)

	nb := NamedByte(3)
	exp3 := struct{ X *NamedByte }{X: &nb}

	testUnmarshalHelper(t, data2, "", exp3)

}

func TestList(t *testing.T) {

	data := []byte{nbt.TagList, 0, 4, 'l', 'i', 's', 't', nbt.TagByte, 0, 0, 0, 3, 1, 2, 3}

	testUnmarshalHelper(t, data, "list", []int8{1, 2, 3})
}

type Data struct {
	X int32
}

func TestCompound(t *testing.T) {

	data := []byte{nbt.TagCompound, 0, 4, 'r', 'o', 'o', 't', nbt.TagInt, 0, 1, 'X', 0, 0, 0, 7, nbt.TagEnd}

	testUnmarshalHelper(t, data, "root", Data{X: 7})
}

type NamedInt int32
type NamedCompound struct {
	BB string
	CC []string
}
type Data2 struct {
	A NamedInt
	B NamedCompound
	C struct {
		D int8
	}
}

func TestNested(t *testing.T) {

	data := []byte{nbt.TagCompound, 0, 0,
		nbt.TagInt, 0, 1, 'A', 0, 0, 0, 7,
		nbt.TagCompound, 0, 1, 'B',
		nbt.TagString, 0, 2, 'B', 'B', 0, 5, 'h', 'e', 'l', 'l', 'o',
		nbt.TagList, 0, 2, 'C', 'C', nbt.TagString, 0, 0, 0, 3, 0, 1, 'x', 0, 1, 'y', 0, 1, 'z',
		nbt.TagEnd,
		nbt.TagCompound, 0, 1, 'C', nbt.TagByte, 0, 1, 'D', 9, nbt.TagEnd,
		nbt.TagEnd}

	exp := Data2{
		A: NamedInt(7),
		B: NamedCompound{
			BB: "hello",
			CC: []string{"x", "y", "z"},
		},
		C: struct{ D int8 }{D: 9},
	}

	testUnmarshalHelper(t, data, "", exp)

}

type Arrs struct {
	ValArr nbt.IntArray
	PtrArr *nbt.ByteArray
}

func TestNbtArray(t *testing.T) {
	data := []byte{
		nbt.TagCompound, 0, 0,
		nbt.TagIntArray, 0, 6, 'V', 'a', 'l', 'A', 'r', 'r', 0, 0, 0, 2, 0, 0, 0, 1, 0, 0, 0, 2,
		nbt.TagByteArray, 0, 6, 'P', 't', 'r', 'A', 'r', 'r', 0, 0, 0, 3, 3, 4, 5,
		nbt.TagEnd,
	}

	exp := Arrs{
		ValArr: nbt.IntArray{1, 2},
		PtrArr: &nbt.ByteArray{3, 4, 5},
	}

	testUnmarshalHelper(t, data, "", exp)
}

type Opt1 struct {
	X int8
	Y nbt.Option[int8]
}

type Opt2 struct {
	X int8
	Y int8 `nbtoptional:""`
}

func TestOptional(t *testing.T) {

	data0 := []byte{nbt.TagCompound, 0, 0,
		nbt.TagByte, 0, 1, 'X', 7,
		nbt.TagByte, 0, 1, 'Y', 4,
		nbt.TagEnd,
	}

	exp0 := Opt1{
		X: 7,
		Y: nbt.Some[int8](4),
	}

	testUnmarshalHelper(t, data0, "", exp0)

	data1 := []byte{nbt.TagCompound, 0, 0,
		nbt.TagByte, 0, 1, 'X', 7,
		nbt.TagEnd,
	}

	exp1 := Opt1{
		X: 7,
		Y: nbt.None[int8](),
	}

	testUnmarshalHelper(t, data1, "", exp1)

	exp2 := Opt2{
		X: 7,
		Y: 0,
	}

	testUnmarshalHelper(t, data1, "", exp2)

	data2 := []byte{nbt.TagCompound, 0, 0,
		nbt.TagByte, 0, 1, 'Y', 4,
		nbt.TagEnd,
	}

	v := new(Opt1)
	_, _, err := UnmarshalNBT(v, data2)
	if !errors.Is(err, ErrMissingValue) {
		t.Fatalf("expected err %v but found %v", ErrMissingValue, err)
	}

	w := new(Opt2)
	_, _, err = UnmarshalNBT(w, data2)
	if !errors.Is(err, ErrMissingValue) {
		t.Fatalf("expected err %v but found %v", ErrMissingValue, err)
	}

}

func beFloat32Bytes(t float32) []byte {
	return binary.BigEndian.AppendUint32(nil, math.Float32bits(t))
}
func beFloat64Bytes(t float64) []byte {
	return binary.BigEndian.AppendUint64(nil, math.Float64bits(t))
}
