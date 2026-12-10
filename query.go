// This file provides query parameter extraction with type conversion.
//
// The Query extractor provides type-safe access to URL query parameters:
//
//	// String value
//	q := zh.QueryParam(r, "search")
//
//	// Typed extraction
//	page, err := zh.QueryParamAs[int](r, "page")
//	if err != nil {
//	    return err
//	}
//
//	// With default
//	limit := zh.QueryParamAsOrDefault(r, "limit", 20)
//
//	// Struct binding
//	var req struct {
//	    Search string `query:"search"`
//	    Page   int    `query:"page"`
//	}
//	if err := zh.Bind.Query(r, &req); err != nil {
//	    return err
//	}

package zerohttp

import (
	"fmt"
	"net/http"
)

// Query is the default query extractor instance used by the package
var Query = &defaultQueryExtractor{}

// QueryExtractor defines the interface for query parameter extraction
type QueryExtractor interface {
	// QueryParam gets a query parameter by name as a string.
	// Returns empty string if parameter is not found.
	QueryParam(r *http.Request, name string) string

	// QueryParamOrDefault gets a query parameter with a fallback default value.
	QueryParamOrDefault(r *http.Request, name, defaultVal string) string
}

// Ensure defaultQueryExtractor implements QueryExtractor
var _ QueryExtractor = (*defaultQueryExtractor)(nil)

// defaultQueryExtractor implements the QueryExtractor interface
type defaultQueryExtractor struct{}

// QueryParam gets a query parameter by name as a string.
// Returns empty string if parameter is not found.
func (q *defaultQueryExtractor) QueryParam(r *http.Request, name string) string {
	return r.URL.Query().Get(name)
}

// QueryParamOrDefault gets a query parameter with a fallback default value.
func (q *defaultQueryExtractor) QueryParamOrDefault(r *http.Request, name, defaultVal string) string {
	val := r.URL.Query().Get(name)
	if val == "" {
		return defaultVal
	}
	return val
}

// QueryParamAs extracts and converts a query parameter to type T.
// Returns an error if conversion fails.
// For missing parameters, returns the zero value and no error (use pointer types for optional params).
// Supported types: string, int, int8, int16, int32, int64,
// uint, uint8, uint16, uint32, uint64, float32, float64, bool
func QueryParamAs[T ParamType](r *http.Request, name string) (T, error) {
	var zero T
	val := Query.QueryParam(r, name)
	if val == "" {
		return zero, nil
	}

	n, err := convertParamValue[T](val)
	if err != nil {
		return zero, fmt.Errorf("query param %q: %w", name, err)
	}
	return n, nil
}

// QueryParamAsOrDefault extracts and converts a query parameter to type T,
// returning a default value if the parameter is missing or conversion fails.
func QueryParamAsOrDefault[T ParamType](r *http.Request, name string, defaultVal T) T {
	val, err := QueryParamAs[T](r, name)
	if err != nil {
		return defaultVal
	}
	// Check for zero value (missing param) and return default
	var zero T
	if any(val) == any(zero) {
		// Check if param actually exists
		if Query.QueryParam(r, name) == "" {
			return defaultVal
		}
	}
	return val
}

// QueryParam is a convenience function that calls Query.QueryParam
func QueryParam(r *http.Request, name string) string {
	return Query.QueryParam(r, name)
}

// QueryParamOrDefault is a convenience function that calls Query.QueryParamOrDefault
func QueryParamOrDefault(r *http.Request, name, defaultVal string) string {
	return Query.QueryParamOrDefault(r, name, defaultVal)
}
