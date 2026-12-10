// This file provides path parameter extraction with type conversion.
//
// Path parameters are extracted from URL patterns like /users/{id}:
//
//	app.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
//	    // String value
//	    id := zh.Param(r, "id")
//
//	    // Typed extraction
//	    userID, err := zh.ParamAs[int](r, "id")
//	    if err != nil {
//	        return zh.NewProblemDetail(http.StatusBadRequest, "Invalid ID")
//	    }
//
//	    // With default
//	    category := zh.ParamOrDefault(r, "category", "all")
//
//	    // ...
//	}))
//
// Supported types: string, all int/uint types, float32, float64, bool.

package zerohttp

import (
	"fmt"
	"net/http"
	"reflect"
	"strconv"
)

// Params is the default params extractor instance used by the package
var Params = &defaultParamsExtractor{}

// ParamType is a type constraint for supported path parameter types.
// Supported types: string, int, int8, int16, int32, int64,
// uint, uint8, uint16, uint32, uint64, float32, float64, bool
type ParamType interface {
	~string | ~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 |
		~float32 | ~float64 |
		~bool
}

// ParamExtractor defines the interface for path parameter extraction
type ParamExtractor interface {
	// Param gets a path parameter by name as a string.
	// Returns empty string if parameter is not found.
	Param(r *http.Request, name string) string

	// ParamOrDefault gets a path parameter with a fallback default value.
	ParamOrDefault(r *http.Request, name, defaultVal string) string
}

// Ensure defaultParamsExtractor implements ParamExtractor
var _ ParamExtractor = (*defaultParamsExtractor)(nil)

// defaultParamsExtractor implements the ParamExtractor interface
type defaultParamsExtractor struct{}

// Param gets a path parameter by name as a string.
// Returns empty string if parameter is not found.
func (p *defaultParamsExtractor) Param(r *http.Request, name string) string {
	return r.PathValue(name)
}

// ParamOrDefault gets a path parameter with a fallback default value.
func (p *defaultParamsExtractor) ParamOrDefault(r *http.Request, name, defaultVal string) string {
	val := r.PathValue(name)
	if val == "" {
		return defaultVal
	}
	return val
}

// ParamAs extracts and converts a path parameter to type T.
// Returns an error if the parameter is missing or conversion fails.
// Supported types: string, int, int8, int16, int32, int64,
// uint, uint8, uint16, uint32, uint64, float32, float64, bool
func ParamAs[T ParamType](r *http.Request, name string) (T, error) {
	var zero T
	val := Params.Param(r, name)
	if val == "" {
		return zero, fmt.Errorf("parameter %q not found", name)
	}

	n, err := convertParamValue[T](val)
	if err != nil {
		return zero, fmt.Errorf("parameter %q: %w", name, err)
	}
	return n, nil
}

// convertParamValue converts a string parameter to T. It switches on the
// underlying kind so named types satisfy the ParamType constraint, and parses
// numbers at T's bit width so overflow is rejected.
func convertParamValue[T ParamType](val string) (T, error) {
	var zero T
	t := reflect.TypeFor[T]()
	v := reflect.New(t).Elem()

	switch t.Kind() {
	case reflect.String:
		v.SetString(val)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(val, 10, t.Bits())
		if err != nil {
			return zero, fmt.Errorf("invalid %s: %w", t.Kind(), err)
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(val, 10, t.Bits())
		if err != nil {
			return zero, fmt.Errorf("invalid %s: %w", t.Kind(), err)
		}
		v.SetUint(n)
	case reflect.Float32, reflect.Float64:
		n, err := strconv.ParseFloat(val, t.Bits())
		if err != nil {
			return zero, fmt.Errorf("invalid %s: %w", t.Kind(), err)
		}
		v.SetFloat(n)
	case reflect.Bool:
		n, err := strconv.ParseBool(val)
		if err != nil {
			return zero, fmt.Errorf("invalid %s: %w", t.Kind(), err)
		}
		v.SetBool(n)
	default:
		return zero, fmt.Errorf("unsupported type %s", t.Kind())
	}

	return v.Interface().(T), nil
}

// ParamAsOrDefault extracts and converts a path parameter to type T,
// returning a default value if the parameter is missing or conversion fails.
func ParamAsOrDefault[T ParamType](r *http.Request, name string, defaultVal T) T {
	val, err := ParamAs[T](r, name)
	if err != nil {
		return defaultVal
	}
	return val
}

// Param is a convenience function that calls Params.Param
func Param(r *http.Request, name string) string {
	return Params.Param(r, name)
}

// ParamOrDefault is a convenience function that calls Params.ParamOrDefault
func ParamOrDefault(r *http.Request, name, defaultVal string) string {
	return Params.ParamOrDefault(r, name, defaultVal)
}
