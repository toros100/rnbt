package rnbt

import (
	"testing"

	"github.com/toros100/easynbt/nbt"
)

// marshal val to bytes, then uses testUnmarshalHelper to unmarshal into a new T
// and expects the result to be equal to val
func testRoundtripHelper[T any](t *testing.T, name string, val T) {
	t.Helper()

	data, err := MarshalNBT(name, val)

	if err != nil {
		t.Fatalf("expected err nil, but found %v", err)
	}

	testUnmarshalHelper(t, data, name, val)
}

func TestRoundtripPrimitive(t *testing.T) {
	testRoundtripHelper(t, "byte", int8(7))
	testRoundtripHelper(t, "short", int16(100))
	testRoundtripHelper(t, "int", int32(302903))
	testRoundtripHelper(t, "long", int64(-293234))
	testRoundtripHelper(t, "float", float32(1.5))
	testRoundtripHelper(t, "double", float64(-30.5))
	testRoundtripHelper(t, "string", "hello world")
}

func TestRoundtripStruct(t *testing.T) {
	testRoundtripHelper(t, "struct", Data{X: -14})
}

func TestRoundtripOption(t *testing.T) {
	testRoundtripHelper(t, "opt1", Opt1{X: 7})
	testRoundtripHelper(t, "opt2", Opt1{X: 7, Y: nbt.Some[int8](3)})
	testRoundtripHelper(t, "opt3", Opt1{X: 7, Y: nbt.None[int8]()})
}

func TestRoundtripList(t *testing.T) {
	testRoundtripHelper(t, "list1", []int32{1, 2, 3})
	testRoundtripHelper(t, "list2", []int8{1, 2, 3})
	testRoundtripHelper(t, "list3", []Data{{X: 3}, {X: -232}, {X: 234989834}})
	testRoundtripHelper(t, "list4", [][]string{{"ee", "3333"}, {"cool"}, {}})
}
