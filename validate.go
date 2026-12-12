package zerohttp

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/validator"
)

// Validate is the default [Validator] instance used by the package.
// Use it to validate structs using struct tags:
//
//	type CreateUserRequest struct {
//	    Name  string `json:"name" validate:"required,min=2"`
//	    Email string `json:"email" validate:"required,email"`
//	}
//
//	if err := zh.Validate.Struct(&req); err != nil {
//	    // Returns 422 Unprocessable Entity with field errors
//	    return err
//	}
//
// For convenience, use the [V] alias or [BindAndValidate] for combined binding and validation.
var Validate = validator.New()

// V is a short alias for [Validate].
//
//	if err := zh.V.Struct(&req); err != nil {
//	    return err
//	}
var V = Validate

// Ensure the built-in validator satisfies the public Validator interface.
var _ Validator = validator.Validator(nil)

// validatorContextKey is the request context key used by a server to expose
// its configured validator to package-level binding helpers.
type validatorContextKey struct{}

// ValidatorForRequest returns the struct validator configured on the server
// handling r. When no custom validator is configured, or the request did not
// pass through a zerohttp server, it returns the package-level [Validate].
// BindAndValidate and the OpenAPI typed handler use this validator.
func ValidatorForRequest(r *http.Request) Validator {
	if r != nil {
		if v, ok := r.Context().Value(validatorContextKey{}).(Validator); ok && v != nil {
			return v
		}
	}
	return Validate
}

// DefaultMultipartMaxMemory is the default max memory for multipart form
// parsing in BindAndValidate. It is a constant so no package-level state can
// change upload behavior for the whole process; pass [WithMaxMemory] to set a
// per-call limit. Default is 32MB.
const DefaultMultipartMaxMemory int64 = 32 << 20

// BindAndValidate binds request data based on Content-Type and validates the result.
// It returns appropriate errors:
//   - 400 Bad Request for binding failures (malformed JSON, type mismatches)
//   - 415 Unsupported Media Type for an unsupported or malformed Content-Type
//   - 422 Unprocessable Entity for unknown fields or validation failures
//
// Supported Content-Types:
//   - application/json, and any vendor type ending in +json (case-insensitive)
//   - application/x-www-form-urlencoded
//   - multipart/form-data
//   - (no content-type) - parses query parameters for GET and HEAD, JSON otherwise
//
// Options are forwarded to the matching [Binder] method. Use
// [WithUnknownFields] to change the unknown-key policy, and multipart options
// such as [WithMaxMemory] and [WithMaxFiles] for uploads.
//
// Example:
//
//	func handler(w http.ResponseWriter, r *http.Request) error {
//	    var req CreateUserRequest
//	    if err := zh.BindAndValidate(r, &req); err != nil {
//	        return err  // 400, 415, or 422 auto-detected
//	    }
//	    // ...
//	}
func BindAndValidate(r *http.Request, dst any, opts ...BindOption) error {
	contentType := r.Header.Get(httpx.HeaderContentType)

	var bindErr error
	if strings.TrimSpace(contentType) == "" {
		// No content-type: query parameters for bodyless methods, JSON otherwise.
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			bindErr = Bind.Query(r, dst, opts...)
		} else if !requestBodyEmpty(r) {
			bindErr = Bind.JSON(r.Body, dst, opts...)
		}
	} else {
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil {
			return &validator.UnsupportedMediaTypeError{ContentType: contentType}
		}

		switch {
		case mediaType == httpx.MIMEApplicationJSON || strings.HasSuffix(mediaType, "+json"):
			// An empty body is an empty value, not a binding failure. This covers
			// bodyless DELETE and GET requests that still send a JSON content type.
			if !requestBodyEmpty(r) {
				bindErr = Bind.JSON(r.Body, dst, opts...)
			}
		case mediaType == httpx.MIMEApplicationFormURLEncoded:
			bindErr = Bind.Form(r, dst, opts...)
		case mediaType == httpx.MIMEMultipartFormData:
			bindErr = Bind.Multipart(r, dst, opts...)
		default:
			return &validator.UnsupportedMediaTypeError{ContentType: mediaType}
		}
	}

	// A JSON decoder reports io.EOF for an empty stream. Treat that as an empty
	// value even when the request has an unknown ContentLength.
	if errors.Is(bindErr, io.EOF) {
		bindErr = nil
	}

	if bindErr != nil {
		// Unknown fields are returned as 422, not 400.
		if validator.IsUnknownFieldError(bindErr) {
			return bindErr
		}
		if validator.IsUnsupportedMediaTypeError(bindErr) {
			return bindErr
		}
		// Wrap as binding error (400)
		return &validator.BindError{Err: bindErr}
	}

	if valErr := ValidatorForRequest(r).Struct(dst); valErr != nil {
		return valErr // Already ValidationErrors (422)
	}

	return nil
}

// requestBodyEmpty reports whether the request has no body to bind. A known
// zero length or http.NoBody is empty; unknown lengths are left to the binder,
// which treats io.EOF as an empty value.
func requestBodyEmpty(r *http.Request) bool {
	return r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0
}

// IsBindError checks if an error is a binding error (should return 400).
func IsBindError(err error) bool {
	return validator.IsBindError(err)
}

// IsUnknownFieldError checks if an error is an unknown field error (should return 422).
func IsUnknownFieldError(err error) bool {
	return validator.IsUnknownFieldError(err)
}

// IsUnsupportedMediaTypeError checks if an error is an unsupported media type
// error (should return 415).
func IsUnsupportedMediaTypeError(err error) bool {
	return validator.IsUnsupportedMediaTypeError(err)
}

// RegisterOption configures [Validator.Register].
type RegisterOption = validator.RegisterOption

// WithOverride allows [Validator.Register] to replace an existing rule,
// including a built-in one. Without it, registering a duplicate name panics.
func WithOverride() RegisterOption {
	return validator.WithOverride()
}

// IsValidationError checks if an error is a validation error (should return 422).
func IsValidationError(err error) bool {
	var validationErrorer validator.ValidationErrorer
	ok := errors.As(err, &validationErrorer)
	return ok
}

// RenderAndValidate renders JSON response after validating the data.
// This catches server-side bugs like missing required fields before sending responses.
//
// Structs and slices or arrays of structs are validated. Nil values, nil
// pointers, scalars, maps, and collections of non-struct values are rendered
// without validation because there is nothing to validate. If validation
// fails, it returns an error that the router renders as a 500 Internal Server
// Error (a server bug).
//
// Example:
//
//	func handler(w http.ResponseWriter, r *http.Request) error {
//	    user := User{ID: "...", Name: "John"}
//	    return zh.RenderAndValidate(w, http.StatusOK, user)
//	}
func RenderAndValidate(w http.ResponseWriter, status int, data any) error {
	if err := validateResponseData(data); err != nil {
		// Log error for developers - this is a server-side bug
		// Use %v (not %w) to prevent errors.As from matching ValidationErrorer
		return fmt.Errorf("invalid response data: %v", err)
	}
	return R.JSON(w, status, data)
}

// validateResponseData validates the struct values in data. Nil values,
// scalars, maps, and slices of non-struct values are skipped.
func validateResponseData(data any) error {
	v := reflect.ValueOf(data)
	if !v.IsValid() {
		return nil
	}

	v = derefValue(v)
	if !v.IsValid() {
		return nil
	}

	switch v.Kind() {
	case reflect.Struct:
		return V.Struct(v.Interface())

	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			elem := derefValue(v.Index(i))
			if !elem.IsValid() || elem.Kind() != reflect.Struct {
				continue
			}
			if err := V.Struct(elem.Interface()); err != nil {
				return err
			}
		}
	}

	return nil
}

// derefValue follows pointers and interfaces and returns the concrete value.
// It returns an invalid value for nil pointers and nil interfaces.
func derefValue(v reflect.Value) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}
