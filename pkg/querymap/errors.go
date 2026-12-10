package querymap

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/go-viper/mapstructure/v2"
)

// FieldError describes a query parameter that could not be decoded into its field.
type FieldError struct {
	// Field is the parameter path in dot notation, e.g. "pagination.limit" or "filter.genres[0]".
	Field string
	// Expected is the type the value had to be converted to, nil when the decoder did not report it.
	Expected reflect.Type
	// Value is the raw value from the query, nil when the decoder did not report it.
	Value any
	// Err is the cause, e.g. a *strconv.NumError for numbers, so errors.Is(err, strconv.ErrRange) works.
	Err error
}

func (e *FieldError) Error() string {
	if e.Expected != nil {
		return fmt.Sprintf("%s must be %s, got %#v", e.Field, e.Expected, e.Value)
	}

	return fmt.Sprintf("%s: %s", e.Field, e.Err)
}

func (e *FieldError) Unwrap() error {
	return e.Err
}

// DecodeError is returned by ToStruct and its wrappers when some query parameters
// could not be decoded, one FieldError per parameter.
type DecodeError struct {
	Fields []*FieldError
}

func (e *DecodeError) Error() string {
	messages := make([]string, len(e.Fields))
	for i, field := range e.Fields {
		messages[i] = field.Error()
	}

	return strings.Join(messages, "; ")
}

func (e *DecodeError) Unwrap() []error {
	errs := make([]error, len(e.Fields))
	for i, field := range e.Fields {
		errs[i] = field
	}

	return errs
}

// newDecodeError converts a mapstructure error into a DecodeError,
// errors that do not point to a field are returned as is.
func newDecodeError(err error) error {
	fields := collectFieldErrors(err, "", nil)
	if len(fields) == 0 {
		return err
	}

	return &DecodeError{Fields: fields}
}

// collectFieldErrors walks the mapstructure error tree (errors.Join and %w wraps)
// and turns every innermost mapstructure.DecodeError into a FieldError.
// A DecodeError can wrap more of them when a type decodes itself with UnmarshalMapstructure,
// their names are relative to it, so they get its path as a prefix.
func collectFieldErrors(err error, prefix string, fields []*FieldError) []*FieldError {
	switch typedErr := err.(type) {
	case *mapstructure.DecodeError:
		field := joinFieldPath(prefix, typedErr.Name())
		if nested := collectFieldErrors(typedErr.Unwrap(), field, nil); len(nested) > 0 {
			return append(fields, nested...)
		}

		return append(fields, newFieldError(field, typedErr.Unwrap()))
	case interface{ Unwrap() []error }:
		for _, inner := range typedErr.Unwrap() {
			fields = collectFieldErrors(inner, prefix, fields)
		}
	case interface{ Unwrap() error }:
		return collectFieldErrors(typedErr.Unwrap(), prefix, fields)
	}

	return fields
}

func joinFieldPath(prefix, name string) string {
	switch {
	case prefix == "":
		return name
	case name == "":
		return prefix
	case strings.HasPrefix(name, "["):
		return prefix + name
	default:
		return prefix + "." + name
	}
}

func newFieldError(field string, err error) *FieldError {
	fieldErr := &FieldError{Field: field, Err: err}

	var parseErr *mapstructure.ParseError
	var typeErr *mapstructure.UnconvertibleTypeError

	switch {
	case errors.As(err, &parseErr) && parseErr.Expected.IsValid():
		fieldErr.Expected, fieldErr.Value = parseErr.Expected.Type(), parseErr.Value
		if parseErr.Err != nil {
			fieldErr.Err = parseErr.Err
		}
	case errors.As(err, &typeErr) && typeErr.Expected.IsValid():
		fieldErr.Expected, fieldErr.Value = typeErr.Expected.Type(), typeErr.Value
	}

	return fieldErr
}
