package rnbt

import (
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"unicode/utf8"

	"github.com/toros100/easynbt/nbt"
)

type field struct {
	val      reflect.Value
	tagType  byte
	found    bool
	name     string
	optional bool
	okField  reflect.Value
}

func isNamed(t reflect.Type) bool {
	// t.Name() != "" is not appropriate for detecting named types:
	// it is non-empty for "defined" types, but string or int count as such
	return t.PkgPath() != ""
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

// TODO: decoder struct (cf. marshal.go)
func unmarshalPayload(rv reflect.Value, data []byte) (int, error) {
	if !rv.CanAddr() {
		// TODO: maybe panic is appropriate here
		return 0, fmt.Errorf("%w: %v not addressable", ErrUnexpectedType, rv.Type().String())
	}

	// assumption: rv.CanSet() == true
	// because unmarshalPayload is not called with rv obtained from an unexported
	// struct field, rv.CanAddr() is sufficient to guarantee rv.CanSet()

	typ := rv.Type()

	if typ.Kind() == reflect.Pointer {

		elem := typ.Elem()

		if !isNamed(elem) {
			// matching easynbt
			return 0, fmt.Errorf("%w: pointer to non-named type", ErrUnexpectedType)
		}

		if rv.IsNil() {
			rv.Set(reflect.New(typ.Elem()))
		}

		if unm, ok := reflect.TypeAssert[nbt.Unmarshaler](rv); ok {
			return unm.UnmarshalPayload(data)
		} else {
			return unmarshalPayload(rv.Elem(), data)
		}
	}

	if typ.Kind() != reflect.Pointer {
		if unm, ok := reflect.TypeAssert[nbt.Unmarshaler](rv.Addr()); ok {
			return unm.UnmarshalPayload(data)
		}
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
	// struct info should be cached, only needs to be checked once per struct type
	// e.g. map[reflect.Type]map[string]*field
	// (assuming exit on first error)

	for i := range rv.NumField() {
		f := rv.Field(i)
		ft := t.Field(i)
		tag := ft.Tag
		name := ft.Name

		if _, ignore := tag.Lookup("nbtignore"); ignore || name == "_" {
			continue
		}

		if ft.Anonymous {
			// maybe panic instead
			return 0, fmt.Errorf("%w: anonymous field", ErrUnexpectedType)
		}

		if !ft.IsExported() {
			// TODO: option to just ignore unexported fields?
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
		// should do this via the reflect.Value, or at least cache results
		ptr := reflect.Zero(reflect.PointerTo(t))
		if unm, ok := reflect.TypeAssert[nbt.Unmarshaler](ptr); ok {
			return unm.TagType(), nil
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
		if unm, ok := reflect.TypeAssert[nbt.Unmarshaler](ptr); ok {
			return unm.TagType(), nil
		} else {
			return 0, fmt.Errorf("%w: unexpected pointer type %s", ErrUnexpectedType, t.String())
		}
	default:
		return 0, fmt.Errorf("%w: %s", ErrUnexpectedType, t.String())
	}
}

// isKnownPrimitive returns true iff rv represents a primitive NBT payload
func isKnownPrimitive(rv reflect.Value) bool {
	// WARN: checking whether rv implements nbt.Unmarshaler (and then dispatching the method call)
	// needs to be done BEFORE this check, because this one does not technically exclude the type being "named"
	// (as in PktPath != "")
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
		// must have isKnownPrimitive(rv) == false
		panic("expected known primitive")
	}
}
