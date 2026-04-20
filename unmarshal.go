package rnbt

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"reflect"
	"unicode/utf8"

	"github.com/toros100/easynbt/nbt"
)

var ErrUnexpectedType = errors.New("unexpected type")
var ErrDuplicateValue = errors.New("duplicate value for field")
var ErrMissingValue = errors.New("missing value for field")
var ErrUnexportedField = errors.New("unexported field")

const unmarshalPayloadMethod = "UnmarshalPayload"
const tagTypeMethod = "TagType"

var unmarshalerInterface = reflect.TypeFor[nbt.Unmarshaler]()

func callUnmarshalPayload(rv reflect.Value, data []byte) (k int, err error) {
	up := rv.MethodByName(unmarshalPayloadMethod)
	if !up.IsValid() {
		panic(fmt.Sprintf("unexpected value: method %s not found on type %s", unmarshalPayloadMethod, rv.Type().String()))
	}

	ret := up.Call([]reflect.Value{reflect.ValueOf(data)})

	k = int(ret[0].Int())
	if ret[1].IsNil() {
		err = nil
	} else {
		err = ret[1].Interface().(error)
	}
	return k, err
}

func callTagType(rv reflect.Value) byte {
	tt := rv.MethodByName(tagTypeMethod)
	if !tt.IsValid() {
		panic(fmt.Sprintf("unexpected value: method %s not found on type %s", tagTypeMethod, rv.Type().String()))
	}

	ret := tt.Call([]reflect.Value{})
	return ret[0].Interface().(byte)
}

func implementsUnmarshaler(t reflect.Type) bool {
	return t.Implements(unmarshalerInterface)
}

func isNamed(t reflect.Type) bool {
	return t.PkgPath() != ""
}

func unmarshalPayload(rv reflect.Value, data []byte) (int, error) {

	if !rv.CanAddr() {
		return 0, fmt.Errorf("%w: %v not addressable", ErrUnexpectedType, rv.Type().String())
	}

	typ := rv.Type()

	if typ.Kind() == reflect.Pointer && implementsUnmarshaler(rv.Type()) {
		if rv.IsNil() {
			rv.Set(reflect.New(typ.Elem()))
		}
		return callUnmarshalPayload(rv, data)
	}

	if typ.Kind() != reflect.Pointer && implementsUnmarshaler(reflect.PointerTo(typ)) {
		return callUnmarshalPayload(rv.Addr(), data)
	}

	if isKnownPrimitive(rv) {
		return unmarshalPrimitive(rv, data)
	}

	switch rv.Kind() {
	case reflect.Struct:
		return unmarshalStruct(rv, data)
	case reflect.Slice:
		return unmarshalList(rv, data)
	default:
		return 0, fmt.Errorf("%w: %s", ErrUnexpectedType, rv.Type().String())
	}
}

type field struct {
	val      reflect.Value
	tagType  byte
	found    bool
	name     string
	optional bool
	okField  reflect.Value
}

func unmarshalList(rv reflect.Value, data []byte) (int, error) {
	if rv.Kind() != reflect.Slice {
		panic("expected slice")
	}
	elemTyp := rv.Type().Elem()

	if len(data) < 5 {
		return 0, nbt.ErrUnexpectedEOF
	}

	elemTag := data[0]

	l := binary.BigEndian.Uint32(data[1:])
	if l > math.MaxInt32 {
		return 0, nbt.ErrInvalidLength
	}

	tg, err := expectedTagType(elemTyp)
	if err != nil {
		return 0, err
	}

	if elemTag != tg && !(elemTag == nbt.TagEnd && l == 0) {
		return 0, nbt.ErrUnexpectedTag
	}

	off := 5
	// TODO: maybe make it behave exactly like easynbt? (reuse slice if possible)
	sl := reflect.MakeSlice(rv.Type(), int(l), int(l))
	rv.Set(sl)

	for i := range int(l) {

		k, err := unmarshalPayload(sl.Index(i), data[off:])

		if err != nil {
			return 0, err
		}

		off += k
	}

	return off, nil

}

func unmarshalStruct(rv reflect.Value, data []byte) (int, error) {
	if rv.Kind() != reflect.Struct {
		panic("expected struct")
	}
	t := rv.Type()
	fields := make(map[string]*field, 0)

	for i := range rv.NumField() {
		f := rv.Field(i)
		ft := t.Field(i)
		tag := ft.Tag
		name := ft.Name

		if _, ignore := tag.Lookup("nbtignore"); ignore || name == "_" {
			continue
		}

		if ft.Anonymous {
			return 0, fmt.Errorf("%w: anonymous field", ErrUnexpectedType)
		}

		if !ft.IsExported() {
			// TODO: option to ignore unexported fields
			return 0, fmt.Errorf("%w: unexported field", ErrUnexpectedType)
		}

		if nbtName, ok := tag.Lookup("nbt"); ok {
			if !utf8.ValidString(nbtName) {
				return 0, fmt.Errorf("%w: invalid UTF-8 name", ErrUnexpectedType)
			}
			name = nbtName
		}

		_, optionalTag := tag.Lookup("nbtoptional")

		var targetVal reflect.Value
		var okField reflect.Value
		var expTag byte

		isOptionType := nbt.IsOptionType(f.Type())

		if isOptionType {
			v := f.FieldByName("Value")
			okField = f.FieldByName("Ok")
			if !v.IsValid() || !okField.IsValid() {
				// unreachable unless nbt.Option changes
				panic("internal error (unexpected nbt.Option shape)")
			}
			targetVal = v

			if nbt.IsOptionType(v.Type()) {
				return 0, fmt.Errorf("%w: nested nbt.Option", ErrUnexpectedType)
			}

			t, err := expectedTagType(v.Type())
			if err != nil {
				return 0, err
			}
			expTag = t
		} else {
			targetVal = f
			t, err := expectedTagType(f.Type())
			if err != nil {
				return 0, err
			}
			expTag = t
		}

		_, ok := fields[name]
		if ok {
			return 0, fmt.Errorf("%w: duplicate field name %q in struct", ErrUnexpectedType, name)
		}

		fields[name] = &field{
			val:      targetVal,
			tagType:  expTag,
			name:     name,
			optional: optionalTag || isOptionType,
			okField:  okField,
		}
	}

	off := 0
	for {
		if off >= len(data) {
			return 0, nbt.ErrUnexpectedEOF
		}

		tag := data[off]
		off++

		if tag == nbt.TagEnd {
			break
		}

		if off+2 > len(data) {
			return 0, nbt.ErrUnexpectedEOF
		}

		l := int(binary.BigEndian.Uint16(data[off:]))
		off += 2

		if off+l > len(data) {
			return 0, nbt.ErrUnexpectedEOF
		}

		f, ok := fields[string(data[off:off+l])]
		off += l
		if !ok {
			k, err := nbt.SkipPayload(tag, data[off:])
			if err != nil {
				return 0, fmt.Errorf("while skipping payload: %w", err)
			}
			off += k
			continue
		}

		if f.found {
			return 0, fmt.Errorf("%w: %s", ErrDuplicateValue, f.name)
		}

		if f.tagType != tag {
			return 0, fmt.Errorf("in field %s of %s: %w (expected %v but got %v)", f.name, t.String(), nbt.ErrUnexpectedTag, f.tagType, tag)
		}

		k, err := unmarshalPayload(f.val, data[off:])
		if err != nil {
			return 0, err
		}
		off += k
		f.found = true

		if f.okField.IsValid() {
			f.okField.SetBool(true)
		}

	}

	for _, f := range fields {
		if !f.found && !f.optional {
			return 0, fmt.Errorf("%w: %v", ErrMissingValue, f.name)
		}
	}
	return off, nil
}

func expectedTagType(t reflect.Type) (byte, error) {
	if isNamed(t) {
		if implementsUnmarshaler(reflect.PointerTo(t)) {
			return callTagType(reflect.Zero(reflect.PointerTo(t))), nil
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
		if implementsUnmarshaler(t) {
			return callTagType(reflect.Zero(t)), nil
		} else {
			return 0, fmt.Errorf("%w: unexpected pointer type %s", ErrUnexpectedType, t.String())
		}
	default:
		return 0, fmt.Errorf("%w: %s", ErrUnexpectedType, t.String())
	}
}

func isKnownPrimitive(rv reflect.Value) bool {
	switch rv.Kind() {
	case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Float32, reflect.Float64, reflect.String:
		return true
	default:
		return false
	}
}

func unmarshalPrimitive(rv reflect.Value, data []byte) (int, error) {
	// may only be called if isKnownPrimitive(rv) == true
	switch rv.Kind() {
	case reflect.Int8:
		if len(data) < 1 {
			return 0, nbt.ErrUnexpectedEOF
		}
		rv.SetInt(int64(int8(data[0])))
		return 1, nil
	case reflect.Int16:
		if len(data) < 2 {
			return 0, nbt.ErrUnexpectedEOF
		}
		rv.SetInt(int64(int16(binary.BigEndian.Uint16(data))))
		return 2, nil
	case reflect.Int32:
		if len(data) < 4 {
			return 0, nbt.ErrUnexpectedEOF
		}
		rv.SetInt(int64(int32(binary.BigEndian.Uint32(data))))
		return 4, nil
	case reflect.Int64:
		if len(data) < 8 {
			return 0, nbt.ErrUnexpectedEOF
		}
		rv.SetInt(int64(binary.BigEndian.Uint64(data)))
		return 8, nil
	case reflect.Float32:
		if len(data) < 4 {
			return 0, nbt.ErrUnexpectedEOF
		}
		rv.SetFloat(float64(math.Float32frombits(binary.BigEndian.Uint32(data))))
		return 4, nil
	case reflect.Float64:
		if len(data) < 8 {
			return 0, nbt.ErrUnexpectedEOF
		}
		rv.SetFloat(math.Float64frombits(binary.BigEndian.Uint64(data)))
		return 8, nil
	case reflect.String:
		if len(data) < 2 {
			return 0, nbt.ErrUnexpectedEOF
		}
		l := int(binary.BigEndian.Uint16(data))
		if len(data) < 2+l {
			return 0, nbt.ErrUnexpectedEOF
		}

		if !utf8.Valid(data[2 : 2+l]) {
			return 0, nbt.ErrInvalidUTF8
		}

		rv.SetString(string(data[2 : 2+l]))
		return 2 + l, nil
	default:
		// should be unreachable
		panic("programmer error: type is not a known primitive")
	}
}

func UnmarshalNBT(a any, data []byte) (string, int, error) {

	typ := reflect.TypeOf(a)
	if typ.Kind() != reflect.Pointer {
		return "", 0, fmt.Errorf("%w: %s is not a pointer type", ErrUnexpectedType, typ.String())
	}

	if len(data) == 0 {
		return "", 0, nbt.ErrUnexpectedEOF
	}

	t := data[0]

	tag, err := expectedTagType(typ.Elem())
	if err != nil {
		return "", 0, err
	}

	if tag != t || t == nbt.TagEnd {
		return "", 0, nbt.ErrUnexpectedTag
	}

	if len(data) < 3 {
		return "", 0, nbt.ErrUnexpectedEOF
	}

	l := int(binary.BigEndian.Uint16(data[1:]))
	if len(data) < l+3 {
		return "", 0, nbt.ErrUnexpectedEOF
	}

	if !utf8.Valid(data[3 : 3+l]) {
		return "", 0, nbt.ErrInvalidUTF8
	}

	name := string(data[3 : 3+l])

	k, err := unmarshalPayload(reflect.ValueOf(a).Elem(), data[3+l:])
	return name, k + 3 + l, err
}
