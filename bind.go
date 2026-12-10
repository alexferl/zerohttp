package zerohttp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/alexferl/zerohttp/internal/bind"
	"github.com/alexferl/zerohttp/validator"
)

// FileHeader represents an uploaded file in a multipart form.
// It provides access to the file's metadata and content.
// This is an alias to internal/bind.FileHeader.
type FileHeader = bind.FileHeader

// Bind is the default [Binder] instance used by the package.
// Use it to decode request bodies into structs:
//
//	var req CreateUserRequest
//	if err := zh.Bind.JSON(r.Body, &req); err != nil {
//	    return err
//	}
//
// For convenience, use the [B] alias.
var Bind Binder = &defaultBinder{}

// B is a short alias for [Bind].
//
//	if err := zh.B.JSON(r.Body, &req); err != nil {
//	    return err
//	}
var B = Bind

// Binder handles request binding and parsing for various content types.
// It provides methods to decode request data into Go structs.
type Binder interface {
	// JSON decodes JSON request body into the destination struct.
	// It uses json.NewDecoder with DisallowUnknownFields enabled
	// for safer JSON parsing that rejects unknown fields.
	JSON(r io.Reader, dst any) error

	// Form parses form data from the request body (application/x-www-form-urlencoded)
	// and binds it to the destination struct using `form` tags.
	// It also parses the query string and includes those values.
	Form(r *http.Request, dst any) error

	// MultipartForm parses multipart/form-data from the request,
	// including file uploads, and binds values to the destination struct.
	// The maxMemory parameter controls how much of the form data is stored in memory
	// before being written to temp files (similar to http.Request.ParseMultipartForm).
	// File uploads are bound to fields of type FileHeader or []FileHeader.
	MultipartForm(r *http.Request, dst any, maxMemory int64) error

	// Query binds query parameters from the request URL to a destination struct.
	// Uses `query` struct tags for field mapping. Fields without tags are mapped
	// using snake_case conversion of the field name.
	// Returns an error if binding fails due to type mismatch.
	Query(r *http.Request, dst any) error
}

// Ensure defaultBinder implements Binder
var _ Binder = (*defaultBinder)(nil)

// defaultBinder implements the Binder interface with standard decoding
type defaultBinder struct{}

// errUnexpectedTrailingData is returned when a JSON body contains more than one
// value. Trailing whitespace is allowed; any other byte is not.
var errUnexpectedTrailingData = errors.New("unexpected data after JSON value")

// JSON decodes JSON request body into the destination struct.
// It configures the decoder to disallow unknown fields for stricter validation.
// Returns an error if the JSON is malformed, contains unknown fields, or has
// non-whitespace data after the first value.
func (b *defaultBinder) JSON(r io.Reader, dst any) error {
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(dst)
	if err == nil {
		// The decoder may have read past the value. Those bytes are already
		// buffered, so inspect them without another Read that could block on a
		// streaming body.
		ok, err := onlyJSONWhitespace(decoder.Buffered())
		if err != nil {
			return err
		}
		if !ok {
			return errUnexpectedTrailingData
		}

		// In-memory readers can report how many bytes remain. Consume exactly
		// that many so trailing data beyond the decoder's read-ahead window is
		// rejected and trailing whitespace of any length is accepted. Reading a
		// reader with a known remaining length cannot block waiting for EOF.
		if lr, ok := r.(interface{ Len() int }); ok {
			if n := lr.Len(); n > 0 {
				ok, err := onlyJSONWhitespace(io.LimitReader(r, int64(n)))
				if err != nil {
					return err
				}
				if !ok {
					return errUnexpectedTrailingData
				}
			}
		}
		return nil
	}

	// Detect unknown field errors from encoding/json and wrap them
	// so the router can return 422 instead of 400.
	msg := err.Error()
	const unknownFieldPrefix = `json: unknown field "`
	if field, ok := strings.CutPrefix(msg, unknownFieldPrefix); ok {
		field = strings.TrimSuffix(field, `"`)
		return &validator.UnknownFieldError{Field: field}
	}

	return err
}

// onlyJSONWhitespace reports whether r contains only the whitespace characters
// that JSON permits around a value: space, tab, carriage return, and newline.
func onlyJSONWhitespace(r io.Reader) (bool, error) {
	var buf [512]byte
	for {
		n, err := r.Read(buf[:])
		for _, c := range buf[:n] {
			switch c {
			case ' ', '\t', '\r', '\n':
			default:
				return false, nil
			}
		}
		if errors.Is(err, io.EOF) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
	}
}

// Form binds form data from a url.Values to a destination struct.
func (b *defaultBinder) Form(r *http.Request, dst any) error {
	if err := r.ParseForm(); err != nil {
		return fmt.Errorf("parse form: %w", err)
	}
	return bindValues(r.Form, dst, "form", false)
}

// MultipartForm parses multipart form data including file uploads.
func (b *defaultBinder) MultipartForm(r *http.Request, dst any, maxMemory int64) error {
	if err := r.ParseMultipartForm(maxMemory); err != nil {
		return fmt.Errorf("parse multipart form: %w", err)
	}

	if r.MultipartForm == nil {
		return fmt.Errorf("no multipart form data")
	}

	// Bind form values first
	if err := bindValues(r.MultipartForm.Value, dst, "form", true); err != nil {
		return err
	}

	// Bind files to struct fields
	return BindMultipartFormFiles(r, dst)
}

// Query binds query parameters from the request URL to a destination struct.
// Uses `query` struct tags for field mapping. Fields without tags are mapped
// using snake_case conversion of the field name.
// Returns an error if binding fails due to type mismatch.
func (b *defaultBinder) Query(r *http.Request, dst any) error {
	return bindValues(r.URL.Query(), dst, "query", false)
}

// PathBinder is an optional interface for binders that can bind path
// parameters. It is separate from [Binder] so existing custom binders keep
// working without changes.
type PathBinder interface {
	// Path binds path parameters from the request to the destination struct
	// using `path` tags.
	Path(r *http.Request, dst any) error
}

// Ensure defaultBinder implements PathBinder
var _ PathBinder = (*defaultBinder)(nil)

// BindPath binds path parameters from the request's matched route pattern to
// the destination struct using `path` struct tags:
//
//	var params struct {
//	    ID int `path:"id"`
//	}
//	if err := zh.BindPath(r, &params); err != nil {
//	    return err
//	}
//
// Fields without a `path` tag are matched using the snake_case conversion of
// the field name. If [Bind] implements [PathBinder], its Path method is used.
func BindPath(r *http.Request, dst any) error {
	if pb, ok := Bind.(PathBinder); ok {
		return pb.Path(r, dst)
	}
	return bindPath(r, dst)
}

// Path binds path parameters from the request to a destination struct.
// Uses `path` struct tags for field mapping.
func (b *defaultBinder) Path(r *http.Request, dst any) error {
	return bindPath(r, dst)
}

func bindPath(r *http.Request, dst any) error {
	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return fmt.Errorf("destination must be a non-nil pointer")
	}

	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return fmt.Errorf("destination must be a pointer to a struct")
	}

	t := v.Type()
	info, err := bind.TypeRegistry.GetTypeInfo(t)
	if err != nil {
		return err
	}

	for _, bf := range info.GetBindableFields("path", false) {
		value := r.PathValue(bf.Tag)
		if value == "" {
			continue
		}

		field := v.FieldByIndex(bf.Path.ToSlice())
		if !field.IsValid() {
			continue
		}

		if err := setFieldValue(field, []string{value}); err != nil {
			return fmt.Errorf("field %s: %w", bf.Name, err)
		}
	}

	return nil
}

// bindValues binds url.Values to a struct using the specified tag name.
// The tagName parameter specifies which struct tag to use (e.g., "form", "query").
// Uses the type registry to cache reflection information for improved performance.
func bindValues(values url.Values, dst any, tagName string, allowFiles bool) error {
	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return fmt.Errorf("destination must be a non-nil pointer")
	}

	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return fmt.Errorf("destination must be a pointer to a struct")
	}

	t := v.Type()

	// Get cached type information from the registry
	info, err := bind.TypeRegistry.GetTypeInfo(t)
	if err != nil {
		return err
	}

	// Get pre-computed bindable fields for this tag
	bindableFields := info.GetBindableFields(tagName, allowFiles)

	// Bind each field using the pre-computed path
	for _, bf := range bindableFields {
		// Get the field value using the cached path
		field := v.FieldByIndex(bf.Path.ToSlice())
		if !field.IsValid() {
			continue // Skip invalid fields (shouldn't happen with correct paths)
		}

		// Get value(s) from url.Values
		fieldValues, exists := values[bf.Tag]
		if !exists || len(fieldValues) == 0 {
			continue
		}

		if err := setFieldValue(field, fieldValues); err != nil {
			return fmt.Errorf("field %s: %w", bf.Name, err)
		}
	}

	return nil
}

// setFieldValue sets a field's value from form string values.
func setFieldValue(field reflect.Value, values []string) error {
	switch field.Kind() {
	case reflect.String:
		field.SetString(values[0])

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		bitSize := field.Type().Bits()
		val, err := strconv.ParseInt(values[0], 10, bitSize)
		if err != nil {
			return fmt.Errorf("invalid integer: %s", values[0])
		}
		field.SetInt(val)

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		bitSize := field.Type().Bits()
		val, err := strconv.ParseUint(values[0], 10, bitSize)
		if err != nil {
			return fmt.Errorf("invalid unsigned integer: %s", values[0])
		}
		field.SetUint(val)

	case reflect.Float32, reflect.Float64:
		bitSize := field.Type().Bits()
		val, err := strconv.ParseFloat(values[0], bitSize)
		if err != nil || math.IsInf(val, 0) || math.IsNaN(val) {
			return fmt.Errorf("invalid float: %s", values[0])
		}
		field.SetFloat(val)

	case reflect.Bool:
		val, err := strconv.ParseBool(values[0])
		if err != nil {
			return fmt.Errorf("invalid boolean: %s", values[0])
		}
		field.SetBool(val)

	case reflect.Slice:
		return setSliceValue(field, values)

	case reflect.Pointer:
		// If value is empty, leave pointer as nil (optional parameter)
		if values[0] == "" {
			return nil
		}
		if field.IsNil() {
			field.Set(reflect.New(field.Type().Elem()))
		}
		return setFieldValue(field.Elem(), values)

	default:
		return fmt.Errorf("unsupported field type: %s", field.Kind())
	}

	return nil
}

// setSliceValue sets a slice field's value.
func setSliceValue(field reflect.Value, values []string) error {
	slice := reflect.MakeSlice(field.Type(), len(values), len(values))

	for i, v := range values {
		elem := slice.Index(i)
		if err := setFieldValue(elem, []string{v}); err != nil {
			return fmt.Errorf("slice element %d: %w", i, err)
		}
	}

	field.Set(slice)
	return nil
}

// BindMultipartFormFiles binds file uploads to struct fields after the main form binding.
// This is called internally by handler logic when processing multipart forms.
// Exported for advanced use cases.
func BindMultipartFormFiles(r *http.Request, dst any) error {
	if r.MultipartForm == nil {
		return nil
	}

	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return fmt.Errorf("destination must be a non-nil pointer")
	}

	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return fmt.Errorf("destination must be a pointer to a struct")
	}

	return bindFilesToStruct(v, r.MultipartForm.File)
}

// bindFilesToStruct binds multipart files to struct fields using cached type information.
func bindFilesToStruct(v reflect.Value, files map[string][]*multipart.FileHeader) error {
	t := v.Type()

	// Get cached type information from the registry
	info, err := bind.TypeRegistry.GetTypeInfo(t)
	if err != nil {
		return err
	}

	// Use pre-computed file bindable fields
	for _, fbf := range info.FileBindableFields {
		// Check for files with this field tag
		fileHeaders, exists := files[fbf.Tag]
		if !exists {
			continue
		}

		// Get the field using the cached path
		field := v.FieldByIndex(fbf.Path.ToSlice())
		if !field.IsValid() {
			continue
		}

		// Bind based on field type (single file or slice)
		if fbf.IsSlice {
			// Slice of files
			fileList := make([]*FileHeader, len(fileHeaders))
			for j, fh := range fileHeaders {
				file, err := fh.Open()
				if err != nil {
					return fmt.Errorf("open file %s: %w", fh.Filename, err)
				}
				fileList[j] = &FileHeader{
					Filename: fh.Filename,
					Size:     fh.Size,
					Header:   fh.Header,
					File:     file,
				}
			}
			field.Set(reflect.ValueOf(fileList))
		} else {
			// Single file
			if len(fileHeaders) > 0 {
				fh := fileHeaders[0]
				file, err := fh.Open()
				if err != nil {
					return fmt.Errorf("open file %s: %w", fh.Filename, err)
				}
				field.Set(reflect.ValueOf(&FileHeader{
					Filename: fh.Filename,
					Size:     fh.Size,
					Header:   fh.Header,
					File:     file,
				}))
			}
		}
	}

	return nil
}
