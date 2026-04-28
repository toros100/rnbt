package rnbt

import (
	"reflect"
	"testing"

	"github.com/toros100/easynbt/nbt"
)

var unmarshalerInterface = reflect.TypeFor[nbt.Unmarshaler]()

// looking into which way of checking whether an interface is implemented is faster
// (not claiming this to be conclusive at all, need to investigate further)

func BenchmarkAssertCheck(b *testing.B) {
	for b.Loop() {
		var a int
		assertCheckHelper(reflect.ValueOf(a))
		var b *nbt.ByteArray
		assertCheckHelper(reflect.ValueOf(b))
	}
}

func BenchmarkManualCheck(b *testing.B) {
	for b.Loop() {
		var a int
		manualCheckHelper(reflect.ValueOf(a))
		var b *nbt.ByteArray
		manualCheckHelper(reflect.ValueOf(b))
	}
}

func assertCheckHelper(rv reflect.Value) bool {
	_, ok := reflect.TypeAssert[nbt.Unmarshaler](rv)
	return ok

}
func manualCheckHelper(rv reflect.Value) bool {
	return rv.Type().Implements(unmarshalerInterface)
}
