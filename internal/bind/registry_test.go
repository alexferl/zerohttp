package bind

import (
	"reflect"
	"sync"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestFieldPathIndependentCopies(t *testing.T) {
	type Inner struct {
		Name string `form:"name"`
	}
	type Outer struct {
		Inner // anonymous/embedded field (field.Anonymous = true), NOT a named field with tag
	}

	typ := reflect.TypeFor[Outer]()

	first, err := computeValueFields(typ, "form")
	zhtest.AssertNoError(t, err)
	second, err := computeValueFields(typ, "form")
	zhtest.AssertNoError(t, err)
	zhtest.AssertGreater(t, len(first), 0)
	zhtest.AssertEqual(t, []int{0, 0}, first[0].Path)

	// Paths are copied on every append, so mutating one result cannot change
	// another result built from the same struct.
	first[0].Path[0] = 99
	zhtest.AssertEqual(t, 0, second[0].Path[0])
}

func TestEmbeddedStructFieldOrdering(t *testing.T) {
	type Embedded struct {
		FieldB string `form:"field_b"`
		FieldA string `form:"field_a"`
	}
	type Outer struct {
		Embedded // anonymous/embedded field, no tag needed for recursion
	}

	typ := reflect.TypeFor[Outer]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	fields := info.GetBindableFields("form")
	zhtest.AssertEqual(t, 2, len(fields))

	// Verify we can access fields by their computed paths
	outerVal := Outer{
		FieldA: "value_a",
		FieldB: "value_b",
	}
	v := reflect.ValueOf(outerVal)

	// Both fields should be accessible via FieldByIndex
	for _, f := range fields {
		fieldVal := v.FieldByIndex(f.Path)
		zhtest.AssertTrue(t, fieldVal.IsValid())
	}
}

func TestTagLookupConsolidation(t *testing.T) {
	type TestStruct struct {
		Name     string `form:"name"`
		Skipped  string `form:"-"`
		Default  string // no tag
		Internal string `form:"_"`
	}

	typ := reflect.TypeFor[TestStruct]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	fields := info.GetBindableFields("form")

	// Should have Name, Default, Internal (3 fields)
	// Skipped should be excluded
	zhtest.AssertEqual(t, 3, len(fields))

	// Verify correct fields are included
	fieldNames := make(map[string]bool)
	for _, f := range fields {
		fieldNames[f.Tag] = true
	}

	zhtest.AssertTrue(t, fieldNames["name"])
	zhtest.AssertFalse(t, fieldNames["-"])
	zhtest.AssertTrue(t, fieldNames["default"])
	zhtest.AssertTrue(t, fieldNames["_"])
}

func TestFileBindableFieldsAccess(t *testing.T) {
	type TestStruct struct {
		File  *FileHeader   `form:"file"`
		Files []*FileHeader `form:"files"`
		Name  string        `form:"name"`
	}

	typ := reflect.TypeFor[TestStruct]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	fileFields := info.FileBindableFields

	zhtest.AssertEqual(t, 2, len(fileFields))

	v := reflect.ValueOf(TestStruct{})
	for _, ff := range fileFields {
		fieldVal := v.FieldByIndex(ff.Path)
		zhtest.AssertTrue(t, fieldVal.IsValid())
	}
}

func TestThreeLevelEmbedding(t *testing.T) {
	type A struct {
		X string `form:"x"`
	}
	type B struct {
		A // embedded
	}
	type C struct {
		B // embedded
	}

	typ := reflect.TypeFor[C]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	fields := info.GetBindableFields("form")
	zhtest.AssertEqual(t, 1, len(fields))

	// Path should be [0, 0, 0]: C.B.A.X (B at index 0 in C, A at index 0 in B, X at index 0 in A)
	zhtest.AssertEqual(t, []int{0, 0, 0}, fields[0].Path)

	// Verify FieldByIndex works correctly
	c := C{
		X: "value_x",
	}
	v := reflect.ValueOf(c)
	fieldVal := v.FieldByIndex(fields[0].Path)
	zhtest.AssertTrue(t, fieldVal.IsValid())
	zhtest.AssertEqual(t, "value_x", fieldVal.String())
}

// TestUnexportedEmbeddedWithExportedFields verifies exported fields within
// unexported embedded structs are still bindable. While the embedded struct
// field itself is not settable, its exported fields are accessible via
// FieldByIndex and can be bound correctly.
func TestUnexportedEmbeddedWithExportedFields(t *testing.T) {
	type inner struct { // unexported
		Name string `form:"name"`
		_    int
	}
	type Outer struct {
		inner // unexported embedded
	}

	typ := reflect.TypeFor[Outer]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	fields := info.GetBindableFields("form")

	// The exported field "Name" should be bindable, even within unexported embedded struct
	zhtest.AssertEqual(t, 1, len(fields))

	// Verify the path works with FieldByIndex
	outer := Outer{Name: "test_value"}
	v := reflect.ValueOf(outer)
	fieldVal := v.FieldByIndex(fields[0].Path)
	zhtest.AssertTrue(t, fieldVal.IsValid())
	zhtest.AssertEqual(t, "test_value", fieldVal.String())
}

func TestFileFieldsExcludedFromNonFileBinding(t *testing.T) {
	type TestStruct struct {
		Name  string        `form:"name"`
		File  *FileHeader   `form:"file"`
		Files []*FileHeader `form:"files"`
	}

	typ := reflect.TypeFor[TestStruct]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	// formBindableFields (allowFiles=false) should NOT include file fields
	formFields := info.formBindableFields
	for _, f := range formFields {
		zhtest.AssertNotEqual(t, "file", f.Tag)
		zhtest.AssertNotEqual(t, "files", f.Tag)
	}

	// queryBindableFields should NOT include file fields
	queryFields := info.queryBindableFields
	for _, f := range queryFields {
		zhtest.AssertNotEqual(t, "file", f.Tag)
		zhtest.AssertNotEqual(t, "files", f.Tag)
	}

	// Verify counts
	zhtest.AssertEqual(t, 1, len(formFields))
	zhtest.AssertEqual(t, "name", formFields[0].Tag)
	zhtest.AssertEqual(t, 1, len(queryFields))
	zhtest.AssertEqual(t, "name", queryFields[0].Tag)

	// File fields are bound only from file parts, never from string values.
	zhtest.AssertEqual(t, 2, len(info.FileBindableFields))
}

// TestConcurrentRegistration verifies LoadOrStore works correctly under concurrency.
// NOTE: This test must be run with `go test -race` to validate the sync.Map guarantee.
// Without -race, it only tests pointer equality under cooperative scheduling.
func TestConcurrentRegistration(t *testing.T) {
	type TestStruct struct {
		Field string `form:"field"`
	}

	typ := reflect.TypeFor[TestStruct]()

	// Clear cache first (create fresh registry)
	freshRegistry := &typeRegistry{}

	const numGoroutines = 100
	var wg sync.WaitGroup
	results := make([]*typeInfo, numGoroutines)
	errChan := make(chan error, numGoroutines)

	wg.Add(numGoroutines)
	for i := range numGoroutines {
		go func(idx int) {
			defer wg.Done()
			info, err := freshRegistry.GetTypeInfo(typ)
			if err != nil {
				errChan <- err
				return
			}
			results[idx] = info
		}(i)
	}
	wg.Wait()
	close(errChan)

	for err := range errChan {
		zhtest.AssertNoError(t, err)
	}

	// All results should be identical (same pointer)
	first := results[0]
	zhtest.AssertNotNil(t, first)

	for i, result := range results {
		zhtest.AssertEqual(t, first, result)
		_ = i // Use i to avoid unused variable warning
	}
}

// TestPointerToStructEmbedded verifies pointer-to-struct embeds are excluded.
// Pointer-to-struct fields are not bindable primitives and pointer embeds
// are not expanded (Kind() == Ptr bypasses isEmbedded check), so they are skipped.
func TestPointerToStructEmbedded(t *testing.T) {
	type Inner struct {
		Name string `form:"name"`
	}
	type Outer struct {
		*Inner // pointer to struct: flattened and allocated on demand
	}

	typ := reflect.TypeFor[Outer]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	fields := info.GetBindableFields("form")
	zhtest.AssertEqual(t, 1, len(fields))
	zhtest.AssertEqual(t, "name", fields[0].Tag)
	zhtest.AssertEqual(t, []int{0, 0}, fields[0].Path)
}

func TestTagWithOptionsSuffix(t *testing.T) {
	type TestStruct struct {
		WithOptions string `form:"name,omitempty"`
	}

	typ := reflect.TypeFor[TestStruct]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	fields := info.GetBindableFields("form")
	zhtest.AssertEqual(t, 1, len(fields))

	// Tag options should be stripped: "name,omitempty" -> "name"
	zhtest.AssertEqual(t, "name", fields[0].Tag)
}

func TestQueryTagIndependentFromFormTag(t *testing.T) {
	type TestStruct struct {
		OnlyForm  string `form:"form_field"`
		OnlyQuery string `query:"query_field"`
		Both      string `form:"form_both" query:"query_both"`
		Neither   string // should get snake_case for both
	}

	typ := reflect.TypeFor[TestStruct]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	// Form binding
	formFields := info.GetBindableFields("form")
	formTags := make(map[string]bool)
	for _, f := range formFields {
		formTags[f.Tag] = true
	}

	// Query binding
	queryFields := info.GetBindableFields("query")
	queryTags := make(map[string]bool)
	for _, f := range queryFields {
		queryTags[f.Tag] = true
	}

	// Form tags should use form tag or snake_case
	zhtest.AssertTrue(t, formTags["form_field"])
	zhtest.AssertTrue(t, formTags["form_both"])
	zhtest.AssertTrue(t, formTags["neither"]) // snake_case

	// Query tags should use query tag or snake_case
	zhtest.AssertTrue(t, queryTags["query_field"])
	zhtest.AssertTrue(t, queryTags["query_both"])
	zhtest.AssertTrue(t, queryTags["neither"]) // snake_case

	// Verify form-only field uses snake_case for query (no query tag)
	zhtest.AssertFalse(t, queryTags["form_field"])
}

func TestAnalyzeTypeDeterministic(t *testing.T) {
	type TestStruct struct {
		A string      `form:"a"`
		B string      `form:"b"`
		C *FileHeader `form:"c"`
	}

	typ := reflect.TypeFor[TestStruct]()

	// Call analyzeType multiple times
	var results []*typeInfo
	for range 10 {
		// Create fresh registry to force re-analysis
		reg := &typeRegistry{}
		info, err := reg.GetTypeInfo(typ)
		zhtest.AssertNoError(t, err)
		results = append(results, info)
	}

	// All should have identical field content
	first := results[0]
	for i, info := range results {
		zhtest.AssertEqual(t, len(first.formBindableFields), len(info.formBindableFields))
		zhtest.AssertEqual(t, len(first.FileBindableFields), len(info.FileBindableFields))

		// Check field tags are identical
		for j, f := range info.formBindableFields {
			if j >= len(first.formBindableFields) {
				break
			}
			zhtest.AssertEqual(t, first.formBindableFields[j].Tag, f.Tag)
		}
		_ = i // Use i to avoid unused variable warning
	}
}

func TestEmptyStruct(t *testing.T) {
	type Empty struct{}

	typ := reflect.TypeFor[Empty]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	zhtest.AssertEqual(t, 0, len(info.formBindableFields))
	zhtest.AssertEqual(t, 0, len(info.FileBindableFields))
}

func TestAllSkippedFields(t *testing.T) {
	type AllSkipped struct {
		A string `form:"-"`
		B string `form:"-"`
	}

	typ := reflect.TypeFor[AllSkipped]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	zhtest.AssertEqual(t, 0, len(info.formBindableFields))
}

// TestSnakeCaseConversion verifies camelToSnake behavior.
// NOTE: Current implementation doesn't handle consecutive capitals well.
func TestSnakeCaseConversion(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"UserName", "user_name"},
		{"Simple", "simple"},
		{"A", "a"},
		{"", ""},
		// These demonstrate the current behavior with consecutive capitals:
		{"UserID", "user_i_d"},           // NOT "user_id" - known limitation
		{"HTTPServer", "h_t_t_p_server"}, // NOT "http_server" - known limitation
		{"XMLData", "x_m_l_data"},        // NOT "xml_data" - known limitation
	}

	for _, tc := range tests {
		result := camelToSnake(tc.input)
		zhtest.AssertEqual(t, tc.expected, result)
	}
}

func TestEmbeddedWithFormTag(t *testing.T) {
	type Inner struct {
		Field string `form:"inner_field"`
	}
	type Outer struct {
		Inner `form:"inner_tag"` // embedded with a name tag
	}

	typ := reflect.TypeFor[Outer]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	// A tag on an anonymous struct names it instead of flattening it, matching
	// encoding/json. Struct values are not string-bindable, so the embedded
	// struct contributes no fields.
	fields := info.GetBindableFields("form")
	zhtest.AssertEqual(t, 0, len(fields))
}

func TestUnknownTagFallback(t *testing.T) {
	type TestStruct struct {
		A string `custom:"custom_a"`
		B string `custom:"-"`
		C string // no custom tag
	}

	typ := reflect.TypeFor[TestStruct]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	// Unknown tag triggers computeBindableFields on the fly
	fields := info.GetBindableFields("custom")

	// Should find A and C (B is skipped with "-")
	zhtest.AssertEqual(t, 2, len(fields))

	tags := make(map[string]bool)
	for _, f := range fields {
		tags[f.Tag] = true
	}
	zhtest.AssertTrue(t, tags["custom_a"])
	zhtest.AssertTrue(t, tags["c"]) // snake_case default
	zhtest.AssertFalse(t, tags["-"])
}

func TestMixedEmbeddedAndRegular(t *testing.T) {
	type Inner struct {
		A string `form:"a"`
	}
	type Outer struct {
		Inner        // embedded - provides A
		B     string `form:"b"`
	}

	typ := reflect.TypeFor[Outer]()
	info, err := TypeRegistry.GetTypeInfo(typ)
	zhtest.AssertNoError(t, err)

	fields := info.GetBindableFields("form")
	zhtest.AssertEqual(t, 2, len(fields))

	tags := make(map[string]bool)
	for _, f := range fields {
		tags[f.Tag] = true
	}
	zhtest.AssertTrue(t, tags["a"])
	zhtest.AssertTrue(t, tags["b"])
}

func TestGetTypeInfo_FileHeaderValueError(t *testing.T) {
	type Bad struct {
		File FileHeader
	}

	_, err := TypeRegistry.GetTypeInfo(reflect.TypeFor[Bad]())
	zhtest.AssertError(t, err)
	zhtest.AssertContains(t, err.Error(), "must be a pointer")
}

func TestGetTypeInfo_EmbeddedFileHeaderValueError(t *testing.T) {
	type Bad struct {
		File FileHeader
	}
	type Outer struct {
		Bad
	}

	_, err := TypeRegistry.GetTypeInfo(reflect.TypeFor[Outer]())
	zhtest.AssertError(t, err)
}

func TestGetTypeInfo_DeepEmbedding(t *testing.T) {
	type L1 struct {
		V string `form:"v"`
	}
	type L2 struct{ L1 }
	type L3 struct{ L2 }
	type L4 struct{ L3 }
	type L5 struct{ L4 }
	type L6 struct{ L5 }
	type L7 struct{ L6 }
	type L8 struct{ L7 }
	type L9 struct{ L8 }
	type L10 struct{ L9 }
	type L11 struct{ L10 }
	type L12 struct{ L11 }

	info, err := TypeRegistry.GetTypeInfo(reflect.TypeFor[L12]())
	zhtest.AssertNoError(t, err)

	fields := info.GetBindableFields("form")
	zhtest.AssertEqual(t, 1, len(fields))
	// Eleven embedded structs plus the value field.
	zhtest.AssertEqual(t, 12, len(fields[0].Path))
}

func TestGetTypeInfo_EmbeddingCycle(t *testing.T) {
	// An anonymous pointer to the same type must not recurse forever.
	type Node struct {
		*Node
		Value string `form:"value"`
	}

	info, err := TypeRegistry.GetTypeInfo(reflect.TypeFor[Node]())
	zhtest.AssertNoError(t, err)

	fields := info.GetBindableFields("form")
	zhtest.AssertEqual(t, 1, len(fields))
	zhtest.AssertEqual(t, []int{1}, fields[0].Path)
}

func TestEmbeddedFieldShadowing(t *testing.T) {
	type Inner struct {
		Name string `form:"name"`
	}
	type Outer struct {
		Inner
		Name string `form:"name"`
	}

	info, err := TypeRegistry.GetTypeInfo(reflect.TypeFor[Outer]())
	zhtest.AssertNoError(t, err)

	fields := info.GetBindableFields("form")
	// The shallower field at the top level dominates the embedded one.
	zhtest.AssertEqual(t, 1, len(fields))
	zhtest.AssertEqual(t, []int{1}, fields[0].Path)
}

func TestEmbeddedFieldConflictDropped(t *testing.T) {
	type A struct {
		Name string `form:"name"`
	}
	type B struct {
		Name string `form:"name"`
	}
	type Outer struct {
		A
		B
	}

	info, err := TypeRegistry.GetTypeInfo(reflect.TypeFor[Outer]())
	zhtest.AssertNoError(t, err)

	// Two same-depth fields with the same name cancel out, matching
	// encoding/json's dominance rules.
	fields := info.GetBindableFields("form")
	zhtest.AssertEqual(t, 0, len(fields))
}

func TestFileBindableField_FormTagDash(t *testing.T) {
	type S struct {
		File *FileHeader `form:"-"`
	}

	info, err := TypeRegistry.GetTypeInfo(reflect.TypeFor[S]())
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 0, len(info.FileBindableFields))
}

func TestFileBindableField_DefaultTag(t *testing.T) {
	type S struct {
		MyFile *FileHeader
	}

	info, err := TypeRegistry.GetTypeInfo(reflect.TypeFor[S]())
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 1, len(info.FileBindableFields))
	zhtest.AssertEqual(t, "my_file", info.FileBindableFields[0].Tag)
}

func TestCamelToSnake(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Name", "name"},
		{"UserName", "user_name"},
		{"EmailAddress", "email_address"},
		{"ID", "i_d"},
		{"Simple", "simple"},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := camelToSnake(tt.input)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}
