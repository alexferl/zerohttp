package validator

import (
	"errors"
	"fmt"
	"strings"
)

// ValidationErrors holds all validation errors for a struct.
// The key is the field path (e.g., "Name", "Address.City", "Items[0].Name").
type ValidationErrors map[string][]string

// Error implements the error interface.
func (ve ValidationErrors) Error() string {
	if len(ve) == 0 {
		return "validation failed"
	}

	var parts []string
	for field, errs := range ve {
		if field == "" {
			parts = append(parts, strings.Join(errs, ", "))
		} else {
			parts = append(parts, fmt.Sprintf("%s: %s", field, strings.Join(errs, ", ")))
		}
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// HasErrors returns true if there are any validation errors.
func (ve ValidationErrors) HasErrors() bool {
	return len(ve) > 0
}

// FieldErrors returns all errors for a specific field.
func (ve ValidationErrors) FieldErrors(field string) []string {
	return ve[field]
}

// Add adds an error for a specific field.
func (ve ValidationErrors) Add(field, err string) {
	ve[field] = append(ve[field], err)
}

// ValidationErrors returns the errors map (implements ValidationErrorer interface).
func (ve ValidationErrors) ValidationErrors() map[string][]string {
	return ve
}

// ValidationErrorer is implemented by validation error types.
// The default error handler uses this to detect validation errors
// and return 422 Unprocessable Entity with proper formatting.
type ValidationErrorer interface {
	error
	ValidationErrors() map[string][]string
}

// Ensure ValidationErrors implements ValidationErrorer
var _ ValidationErrorer = ValidationErrors(nil)

// BindError wraps binding errors to distinguish them from validation errors.
// The default error handler uses this to return 400 instead of 422.
type BindError struct {
	Err error
}

func (e *BindError) Error() string {
	return "bind error: " + e.Err.Error()
}

func (e *BindError) Unwrap() error {
	return e.Err
}

// IsBindError checks if an error is a binding error.
func IsBindError(err error) bool {
	if err == nil {
		return false
	}
	var be *BindError
	return errors.As(err, &be)
}

// UnknownFieldError indicates a JSON payload contained a field not present
// in the target struct. The default error handler uses this to return
// 422 Unprocessable Entity instead of 400 Bad Request.
type UnknownFieldError struct {
	Field string
}

func (e *UnknownFieldError) Error() string {
	return "unknown field: " + e.Field
}

// IsUnknownFieldError checks if an error is an unknown field error.
func IsUnknownFieldError(err error) bool {
	if err == nil {
		return false
	}
	var ufe *UnknownFieldError
	return errors.As(err, &ufe)
}

// UnsupportedMediaTypeError indicates the request Content-Type is not
// supported for binding. The default error handler uses this to return
// 415 Unsupported Media Type.
type UnsupportedMediaTypeError struct {
	ContentType string
}

func (e *UnsupportedMediaTypeError) Error() string {
	if e == nil || e.ContentType == "" {
		return "unsupported media type"
	}
	return "unsupported media type: " + e.ContentType
}

// IsUnsupportedMediaTypeError checks if an error is an unsupported media type
// error.
func IsUnsupportedMediaTypeError(err error) bool {
	if err == nil {
		return false
	}
	var ute *UnsupportedMediaTypeError
	return errors.As(err, &ute)
}
