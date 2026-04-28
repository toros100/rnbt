package rnbt

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"reflect"
	"unicode/utf8"

	"github.com/toros100/easynbt/nbt"
)

type encoder struct {
	// TODO: options
	buf *bytes.Buffer
}

// TODO: define in easynbt/nbt? (if/when easynbt supports marshaling)
type Marshaler interface {
	TagType() byte
	MarshalPayload(w io.Writer) // maybe change signature to allow error returns?
	// encoding/json uses signature MarshalJSON() ([]byte, error)
	// have to think about this
}

func MarshalNBT(name string, a any) ([]byte, error) {
	if !utf8.ValidString(name) {
		return nil, nbt.ErrInvalidUTF8
	}

	e := &encoder{
		buf: bytes.NewBuffer(nil),
	}

	rv := reflect.ValueOf(a)
	t, err := e.expectedTagType(rv.Type())
	if err != nil {
		return nil, err
	}

	_ = e.buf.WriteByte(t)

	err = e.writeNbtString(name)

	if err != nil {
		return nil, err
	}

	if err := e.marshalPayload(rv); err != nil {
		return nil, err
	}

	return e.buf.Bytes(), nil
}

func (e *encoder) marshalPayload(rv reflect.Value) error {

	if m, ok := reflect.TypeAssert[Marshaler](rv); ok {
		m.MarshalPayload(e.buf)
		return nil
	}

	// TODO: nil handling
	if rv.CanAddr() {
		if m, ok := reflect.TypeAssert[Marshaler](rv.Addr()); ok {
			m.MarshalPayload(e.buf)
			return nil
		}
	}

	if isKnownPrimitive(rv) {
		return e.marshalPrimitive(rv)
	}

	switch rv.Kind() {
	case reflect.Struct:
		return e.marshalStruct(rv)
	case reflect.Slice:
		return e.marshalList(rv)
	case reflect.Pointer:
		if m, ok := reflect.TypeAssert[Marshaler](rv); ok {
			m.MarshalPayload(e.buf)
			return nil
		} else {
			return fmt.Errorf("%w: unexpected pointer type", ErrUnexpectedType)
		}
	default:
		return ErrUnexpectedType
	}
}

func (e *encoder) marshalList(rv reflect.Value) error {
	if rv.Kind() != reflect.Slice {
		panic("expected slice")
	}

	t, err := e.expectedTagType(rv.Type().Elem())
	if err != nil {
		return err
	}

	if rv.Len() > math.MaxInt32 {
		return nbt.ErrInvalidLength
	}

	l := int32(rv.Len())

	if l == 0 {
		e.buf.WriteByte(nbt.TagEnd)
	} else {
		e.buf.WriteByte(t)
	}

	_ = binary.Write(e.buf, binary.BigEndian, l)

	for i := range rv.Len() {
		if err := e.marshalPayload(rv.Index(i)); err != nil {
			return err
		}
	}

	return nil
}

func (e *encoder) marshalPrimitive(rv reflect.Value) error {
	if !isKnownPrimitive(rv) {
		panic("expected known primitive")
	}
	if rv.Kind() == reflect.String {
		return e.writeNbtString(rv.Interface().(string))
	}

	return binary.Write(e.buf, binary.BigEndian, rv.Interface())
}

func (e *encoder) marshalStruct(rv reflect.Value) error {
	if rv.Kind() != reflect.Struct {
		panic("expected struct")
	}
	names := make(map[string]struct{})

	// TODO: this could be improved
	// (cache struct info, only need to check field names once)

	for f, fv := range rv.Fields() {

		if f.Anonymous {
			return fmt.Errorf("%w: embedded field", ErrUnexpectedType)
		}

		if !f.IsExported() {
			return fmt.Errorf("%w: unexported field", ErrUnexpectedType)
		}

		name := f.Name

		_, ignore := f.Tag.Lookup("nbtignore")

		if name == "_" || ignore {
			continue
		}

		if nbtName, ok := f.Tag.Lookup("nbt"); ok {
			if !utf8.ValidString(nbtName) {
				return nbt.ErrInvalidUTF8
			}
			name = nbtName
		}

		if _, ok := names[name]; ok {
			return ErrDuplicateName
		}

		names[name] = struct{}{}

		val := fv
		var isOptionType bool

		if optionVal, ok := isOptionOf(fv); ok {
			isOptionType = true
			val = optionVal
		}

		t, err := e.expectedTagType(val.Type())
		if err != nil {
			return err
		}

		if isOptionType && !getOptionOk(fv) {
			continue
		}

		_ = e.buf.WriteByte(t)

		if err := e.writeNbtString(name); err != nil {
			return err
		}

		if err := e.marshalPayload(val); err != nil {
			return err
		}
	}
	e.buf.WriteByte(nbt.TagEnd)
	return nil
}

func isOptionOf(rv reflect.Value) (inner reflect.Value, ok bool) {
	if !nbt.IsOptionType(rv.Type()) {
		return reflect.Value{}, false
	}
	inner = rv.FieldByName("Value")
	if !inner.IsValid() {
		// impossible unless nbt.Option changes
		panic("internal error")
	}
	return inner, true
}

func getOptionOk(rv reflect.Value) bool {
	if !nbt.IsOptionType(rv.Type()) {
		panic("expected nbt.Option type")
	}

	okVal := rv.FieldByName("Ok")
	if !okVal.IsValid() {
		// impossible unless nbt.Option changes
		panic("internal error")
	}
	return okVal.Interface().(bool)
}

func (e *encoder) writeNbtString(s string) error {
	d := []byte(s)

	if len(d) > math.MaxUint16 {
		return ErrStringLength
	}

	if !utf8.Valid(d) {
		return nbt.ErrInvalidUTF8

	}

	// err always nil
	_ = binary.Write(e.buf, binary.BigEndian, uint16(len(d)))
	_, _ = e.buf.Write(d)

	return nil
}

func (e *encoder) expectedTagType(t reflect.Type) (byte, error) {
	if isNamed(t) {
		ptr := reflect.Zero(reflect.PointerTo(t))
		if ma, ok := reflect.TypeAssert[Marshaler](ptr); ok {
			return ma.TagType(), nil
		}
	}
	switch t.Kind() {
	case reflect.Int8:
		return nbt.TagByte, nil
	case reflect.Int16:
		return nbt.TagShort, nil
	case reflect.Int32:
		return nbt.TagInt, nil
	case reflect.Int64:
		return nbt.TagLong, nil
	case reflect.Float32:
		return nbt.TagFloat, nil
	case reflect.Float64:
		return nbt.TagDouble, nil
	case reflect.String:
		return nbt.TagString, nil
	case reflect.Struct:
		return nbt.TagCompound, nil
	case reflect.Slice:
		return nbt.TagList, nil
	case reflect.Pointer:
		ptr := reflect.Zero(t)
		if ma, ok := reflect.TypeAssert[Marshaler](ptr); ok {
			return ma.TagType(), nil
		} else {
			return 0, fmt.Errorf("%w: unexpected pointer type %s", ErrUnexpectedType, t.String())
		}
	default:
		return 0, fmt.Errorf("%w: %s", ErrUnexpectedType, t.String())
	}
}
