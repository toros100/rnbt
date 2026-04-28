package rnbt

import (
	"reflect"
	"testing"
)

// this is not testing any behavior of my code
// just some oddly formatted notes

func TestTypeName(t *testing.T) {

	type someNamedType int
	if reflect.TypeFor[someNamedType]().Name() == "" {
		t.Fatal("named types have non-empty .Name()")
	}
	// but this is not sufficient for detecting named types, because...

	if reflect.TypeFor[int]().Name() == "" {
		t.Fatal("defined but non-named types have non-empty .Name()")
	}

	if reflect.TypeFor[struct{ x int }]().Name() != "" {
		t.Fatal("anonymous struct types have empty .Name()")
	}

	if reflect.TypeFor[int]().PkgPath() != "" {
		t.Fatal("defined, non-named types have empty .PktPath()")
	}

	if reflect.TypeFor[*someNamedType]().Name() != "" {
		t.Fatal("pointer types have empty .Name()")
		// so do slice and map types
	}

	type someNamedPointer *int

	typ := reflect.TypeFor[someNamedPointer]()
	if typ.PkgPath() == "" || typ.Kind() != reflect.Pointer {
		// taking typ.PkgPath() != "" to mean that typ is a named type,
		// types from the reflect package do not behave exactly like types from the types package
		// there, the underlying type of someNamedType (*int) "is" a pointer (*types.Pointer), but someNamedType
		// is not (it would be *types.Named)

		t.FailNow()
	}

}
