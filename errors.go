package rnbt

import "errors"

// TODO: interop easynbt errors

var ErrUnexpectedType = errors.New("unexpected type")
var ErrDuplicateValue = errors.New("duplicate value for field")
var ErrMissingValue = errors.New("missing value for field")
var ErrUnexportedField = errors.New("unexported field")
var ErrStringLength = errors.New("string too long")
var ErrDuplicateName = errors.New("duplicate field name")
