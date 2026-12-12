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
	"slices"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/internal/bind"
	"go.zerohttp.dev/zerohttp/v2/validator"
)

// FileHeader represents an uploaded file in a multipart form.
// It provides access to the file's metadata and opens the content lazily.
// Call [FileHeader.Open] or [FileHeader.ReadAll] to read the file and
// [FileHeader.Close] to release open handles early.
// This is an alias to internal/bind.FileHeader.
type FileHeader = bind.FileHeader

// ErrFileClosed is returned when opening or reading a [FileHeader] that has
// been closed.
var ErrFileClosed = bind.ErrFileClosed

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
//
// Each method accepts [BindOption] values. JSON rejects unknown fields by
// default. Form, query, and multipart binding ignore unknown keys by default;
// pass [WithUnknownFields] to change the policy.
type Binder interface {
	// JSON decodes a JSON request body into the destination struct.
	// It uses json.NewDecoder with DisallowUnknownFields enabled by default
	// for safer JSON parsing that rejects unknown fields.
	JSON(r io.Reader, dst any, opts ...BindOption) error

	// Form parses form data from the request body (application/x-www-form-urlencoded)
	// and binds it to the destination struct using `form` tags.
	// It also parses the query string and includes those values. Unknown keys
	// are ignored by default.
	Form(r *http.Request, dst any, opts ...BindOption) error

	// Multipart parses multipart/form-data from the request, including file
	// uploads, and binds values to the destination struct. File uploads are
	// bound to fields of type FileHeader or []FileHeader. Files are opened
	// lazily and can be closed with FileHeader.Close.
	Multipart(r *http.Request, dst any, opts ...BindOption) error

	// Query binds query parameters from the request URL to a destination struct.
	// Uses `query` struct tags for field mapping. Fields without tags are mapped
	// using snake_case conversion of the field name.
	// Unknown keys are ignored by default.
	Query(r *http.Request, dst any, opts ...BindOption) error

	// Path binds path parameters from the request's matched route pattern to
	// the destination struct using `path` struct tags. Fields without tags are
	// mapped using snake_case conversion of the field name.
	Path(r *http.Request, dst any) error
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
func (b *defaultBinder) JSON(r io.Reader, dst any, opts ...BindOption) error {
	cfg := applyBindOptions(bindConfig{unknownFields: UnknownFieldsReject}, opts)

	decoder := json.NewDecoder(r)
	if cfg.unknownFields != UnknownFieldsIgnore {
		decoder.DisallowUnknownFields()
	}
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

// Form binds form data from the request body and query string to a
// destination struct.
func (b *defaultBinder) Form(r *http.Request, dst any, opts ...BindOption) error {
	cfg := applyBindOptions(bindConfig{unknownFields: UnknownFieldsIgnore}, opts)

	if err := r.ParseForm(); err != nil {
		return fmt.Errorf("parse form: %w", err)
	}
	return bindValues(r.Form, dst, "form", cfg)
}

// Multipart parses multipart form data including file uploads.
func (b *defaultBinder) Multipart(r *http.Request, dst any, opts ...BindOption) error {
	cfg := applyBindOptions(bindConfig{
		unknownFields: UnknownFieldsIgnore,
		maxMemory:     DefaultMultipartMaxMemory,
	}, opts)

	if err := r.ParseMultipartForm(cfg.maxMemory); err != nil {
		return fmt.Errorf("parse multipart form: %w", err)
	}

	if r.MultipartForm == nil {
		return fmt.Errorf("no multipart form data")
	}

	if cfg.unknownFields == UnknownFieldsReject {
		if err := checkUnknownMultipartKeys(r.MultipartForm, dst); err != nil {
			return err
		}
	}

	// Unknown keys were validated against both value and file fields above.
	valueCfg := cfg
	valueCfg.unknownFields = UnknownFieldsIgnore
	if err := bindValues(r.MultipartForm.Value, dst, "form", valueCfg); err != nil {
		return err
	}

	return bindMultipartFiles(r, dst, cfg)
}

// Query binds query parameters from the request URL to a destination struct.
// Uses `query` struct tags for field mapping. Fields without tags are mapped
// using snake_case conversion of the field name.
// Returns an error if binding fails due to type mismatch.
func (b *defaultBinder) Query(r *http.Request, dst any, opts ...BindOption) error {
	cfg := applyBindOptions(bindConfig{unknownFields: UnknownFieldsIgnore}, opts)
	return bindValues(r.URL.Query(), dst, "query", cfg)
}

// Path binds path parameters from the request to a destination struct.
// Uses `path` struct tags for field mapping.
func (b *defaultBinder) Path(r *http.Request, dst any) error {
	return bindPath(r, dst)
}

func bindPath(r *http.Request, dst any) error {
	v, err := structValue(dst)
	if err != nil {
		return err
	}

	info, err := bind.TypeRegistry.GetTypeInfo(v.Type())
	if err != nil {
		return err
	}

	for _, bf := range info.GetBindableFields("path") {
		value := r.PathValue(bf.Tag)
		if value == "" {
			continue
		}

		field, err := fieldByIndex(v, bf.Path, true)
		if err != nil {
			return fmt.Errorf("field %s: %w", bf.Name, err)
		}
		if !field.IsValid() {
			continue
		}
		if !field.CanSet() {
			return fmt.Errorf("field %s: cannot set value", bf.Name)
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
func bindValues(values url.Values, dst any, tagName string, cfg bindConfig) error {
	v, err := structValue(dst)
	if err != nil {
		return err
	}

	info, err := bind.TypeRegistry.GetTypeInfo(v.Type())
	if err != nil {
		return err
	}

	fields := info.GetBindableFields(tagName)
	if cfg.taggedOnly {
		fields = info.GetTaggedBindableFields(tagName)
	}

	if cfg.unknownFields == UnknownFieldsReject {
		known := make(map[string]struct{}, len(fields))
		for _, bf := range fields {
			known[bf.Tag] = struct{}{}
		}
		for _, key := range sortedKeys(values) {
			if _, ok := known[key]; !ok {
				return &validator.UnknownFieldError{Field: key}
			}
		}
	}

	// Bind each field using the pre-computed path.
	for _, bf := range fields {
		fieldValues, exists := values[bf.Tag]
		if !exists || len(fieldValues) == 0 {
			continue
		}

		field, err := fieldByIndex(v, bf.Path, true)
		if err != nil {
			return fmt.Errorf("field %s: %w", bf.Name, err)
		}
		if !field.IsValid() {
			continue
		}
		if !field.CanSet() {
			return fmt.Errorf("field %s: cannot set value", bf.Name)
		}

		if err := setFieldValue(field, fieldValues); err != nil {
			return fmt.Errorf("field %s: %w", bf.Name, err)
		}
	}

	return nil
}

// checkUnknownMultipartKeys rejects multipart parts that match neither a form
// value field nor a file field.
func checkUnknownMultipartKeys(form *multipart.Form, dst any) error {
	v, err := structValue(dst)
	if err != nil {
		return err
	}

	info, err := bind.TypeRegistry.GetTypeInfo(v.Type())
	if err != nil {
		return err
	}

	valueFields := info.GetBindableFields("form")
	known := make(map[string]struct{}, len(valueFields)+len(info.FileBindableFields))
	for _, bf := range valueFields {
		known[bf.Tag] = struct{}{}
	}
	for _, fbf := range info.FileBindableFields {
		known[fbf.Tag] = struct{}{}
	}

	keys := make([]string, 0, len(form.Value)+len(form.File))
	for key := range form.Value {
		keys = append(keys, key)
	}
	for key := range form.File {
		if _, ok := form.Value[key]; ok {
			continue
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)

	for _, key := range keys {
		if _, ok := known[key]; !ok {
			return &validator.UnknownFieldError{Field: key}
		}
	}

	return nil
}

// sortedKeys returns the keys of values in sorted order so error reporting is
// deterministic.
func sortedKeys(values url.Values) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// structValue validates dst and returns the addressable struct value.
func structValue(dst any) (reflect.Value, error) {
	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return reflect.Value{}, fmt.Errorf("destination must be a non-nil pointer")
	}

	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return reflect.Value{}, fmt.Errorf("destination must be a pointer to a struct")
	}

	return v, nil
}

// fieldByIndex returns the field at path. When allocate is true, nil pointers
// along an embedded path are allocated, matching encoding/json's handling of
// embedded pointer structs during unmarshaling.
func fieldByIndex(v reflect.Value, path []int, allocate bool) (reflect.Value, error) {
	for depth, index := range path {
		if depth > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				if !allocate {
					return reflect.Value{}, fmt.Errorf("embedded pointer is nil")
				}
				if !v.CanSet() {
					return reflect.Value{}, fmt.Errorf("cannot allocate embedded pointer")
				}
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}

		if v.Kind() != reflect.Struct {
			return reflect.Value{}, fmt.Errorf("invalid field path")
		}
		if index < 0 || index >= v.NumField() {
			return reflect.Value{}, fmt.Errorf("invalid field path")
		}
		v = v.Field(index)
	}

	return v, nil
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
	return bindMultipartFiles(r, dst, bindConfig{})
}

// bindMultipartFiles binds the request's file parts to dst.
func bindMultipartFiles(r *http.Request, dst any, cfg bindConfig) error {
	v, err := structValue(dst)
	if err != nil {
		return err
	}
	return bindFilesToStruct(v, r.MultipartForm.File, cfg)
}

// bindFilesToStruct binds multipart files to struct fields using cached type information.
func bindFilesToStruct(v reflect.Value, files map[string][]*multipart.FileHeader, cfg bindConfig) error {
	if cfg.maxFiles > 0 {
		total := 0
		for _, fileHeaders := range files {
			total += len(fileHeaders)
		}
		if total > cfg.maxFiles {
			return fmt.Errorf("multipart form contains %d files, limit is %d", total, cfg.maxFiles)
		}
	}

	info, err := bind.TypeRegistry.GetTypeInfo(v.Type())
	if err != nil {
		return err
	}

	for _, fbf := range info.FileBindableFields {
		fileHeaders, exists := files[fbf.Tag]
		if !exists || len(fileHeaders) == 0 {
			continue
		}

		field, err := fieldByIndex(v, fbf.Path, true)
		if err != nil {
			return fmt.Errorf("field %s: %w", fbf.Tag, err)
		}
		if !field.IsValid() {
			continue
		}
		if !field.CanSet() {
			return fmt.Errorf("field %s: cannot set value", fbf.Tag)
		}

		if fbf.IsSlice {
			fileList := make([]*FileHeader, len(fileHeaders))
			for i, fh := range fileHeaders {
				fileList[i] = bind.NewFileHeader(fh)
			}
			field.Set(reflect.ValueOf(fileList))
			continue
		}

		field.Set(reflect.ValueOf(bind.NewFileHeader(fileHeaders[0])))
	}

	return nil
}
