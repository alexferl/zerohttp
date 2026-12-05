package openapi

import (
	"encoding/json"
	"net"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/openapi/testdata/alpha"
	"github.com/alexferl/zerohttp/openapi/testdata/beta"
	xalpha "github.com/alexferl/zerohttp/openapi/testdata/x/alpha"
	yalpha "github.com/alexferl/zerohttp/openapi/testdata/y/alpha"
)

type testAddress struct {
	Street string `json:"street" validate:"required"`
	City   string `json:"city,omitempty"`
}

type testUser struct {
	ID       int            `json:"id" validate:"required,gte=1"`
	Name     string         `json:"name" validate:"required,min=2,max=50"`
	Email    string         `json:"email" validate:"required,email"`
	Age      int            `json:"age,omitempty" validate:"gte=0,lte=120"`
	Tags     []string       `json:"tags,omitempty" validate:"max=10,each,min=1"`
	Address  testAddress    `json:"address"`
	Aliases  []string       `json:"aliases,omitempty"`
	Ignored  string         `json:"-"`
	Internal string         `json:"internal,omitempty"`
	Meta     map[string]any `json:"meta,omitempty"`
}

type testNode struct {
	Value    int         `json:"value"`
	Children []*testNode `json:"children,omitempty"`
}

type testPagination struct {
	Page  int `json:"page"`
	Limit int `json:"limit"`
}

type testListRequest struct {
	testPagination
	Query string `json:"q"`
}

type testValidation struct {
	Choice   string   `json:"choice" validate:"oneof=a b c"`
	Count    int      `json:"count" validate:"oneof=1 2 3"`
	Fixed    string   `json:"fixed" validate:"eq=x"`
	NotFixed string   `json:"not_fixed" validate:"ne=y"`
	Uniq     []string `json:"uniq" validate:"unique"`
	Len      string   `json:"len" validate:"len=5"`
	Starts   string   `json:"starts" validate:"startswith=pre"`
	Ends     string   `json:"ends" validate:"endswith=suf"`
	Has      string   `json:"has" validate:"contains=mid"`
	B64      string   `json:"b64" validate:"base64"`
	JSON     string   `json:"json" validate:"json"`
	GT       int      `json:"gt" validate:"gt=0"`
	LT       int      `json:"lt" validate:"lt=10"`
	Ptr      *string  `json:"ptr" validate:"min=2"`
}

type testEmpty struct{}

type testBadField struct {
	F func() `json:"f"`
}

type testEmbedded struct {
	A string `json:"a"`
}

type testEmbeddedPtr struct {
	*testEmbedded
	B string `json:"b"`
}

type testNamedEmbed struct {
	testEmbedded `json:"meta"`
}

type testStringTag struct {
	Count int `json:"count,string" validate:"min=1"`
}

type testTextKey string

func (k testTextKey) MarshalText() ([]byte, error) { return []byte(k), nil }

type testTextValue struct{ Value string }

func (v testTextValue) MarshalText() ([]byte, error) { return []byte(v.Value), nil }

type testTextID [16]byte

func (id testTextID) MarshalText() ([]byte, error) { return id[:], nil }

type testBox[T any] struct {
	Value T `json:"value"`
}

type testFormats struct {
	UUID   string `json:"uuid" validate:"uuid"`
	DT     string `json:"dt" validate:"datetime"`
	URI    string `json:"uri" validate:"uri"`
	URL    string `json:"url" validate:"url"`
	Host   string `json:"host" validate:"hostname"`
	IP     string `json:"ip" validate:"ip"`
	IPv4   string `json:"ipv4" validate:"ipv4"`
	IPv6   string `json:"ipv6" validate:"ipv6"`
	Semver string `json:"semver" validate:"semver"`
	JWT    string `json:"jwt" validate:"jwt"`
	Color  string `json:"color" validate:"hexcolor"`
	Phone  string `json:"phone" validate:"e164"`
}

type testBounds struct {
	Items      []int             `json:"items" validate:"min=2,max=5"`
	LenItems   []int             `json:"len_items" validate:"len=3"`
	Map        map[string]int    `json:"map" validate:"min=1,max=4"`
	EachMap    map[string]string `json:"each_map" validate:"each,min=2"`
	EachArray  [2]string         `json:"each_array" validate:"each,max=3"`
	EachString string            `json:"each_string" validate:"each,min=2"`
	Float      float64           `json:"float" validate:"min=0.5,max=9.5"`
	Uint       uint              `json:"uint" validate:"gt=0,lt=10"`
	Choice     uint              `json:"choice" validate:"oneof=1 2"`
	Flag       bool              `json:"flag" validate:"oneof=true false"`
	FixedInt   int               `json:"fixed_int" validate:"eq=7"`
	NotInt     int               `json:"not_int" validate:"ne=3"`
	BoolMin    bool              `json:"bool_min" validate:"min=1"`
}

type testCycleA struct {
	*testCycleB
	A string `json:"a"`
}

type testCycleB struct {
	*testCycleA
	B string `json:"b"`
}

type testInvalidParams struct {
	String string         `json:"string" validate:"min=abc"`
	Int    int            `json:"int" validate:"min=abc"`
	Map    map[string]int `json:"map" validate:"max=abc"`
	Items  []int          `json:"items" validate:"min=abc"`
	Choice int            `json:"choice" validate:"oneof=abc def"`
	Uint   uint           `json:"uint" validate:"oneof=abc"`
	Flag   bool           `json:"flag" validate:"oneof=maybe"`
	Float  float64        `json:"float" validate:"oneof=1.5 2.5"`
}

type testUnexported struct {
	Exported string `json:"exported"`
	hidden   string
}

type testBadEmbedded struct {
	testBadField
}

func schemaOf(t *testing.T, set *SchemaSet, v any) *Schema {
	t.Helper()
	schema, err := set.SchemaOf(v)
	if err != nil {
		t.Fatalf("SchemaOf(%T) error = %v", v, err)
	}
	return schema
}

func TestSchema_Primitives(t *testing.T) {
	tests := []struct {
		name string
		v    any
		want Schema
	}{
		{"string", "", Schema{Type: Type{TypeString}}},
		{"bool", false, Schema{Type: Type{TypeBoolean}}},
		{"int", 0, Schema{Type: Type{TypeInteger}, Format: "int64"}},
		{"int8", int8(0), Schema{Type: Type{TypeInteger}, Format: "int32"}},
		{"int32", int32(0), Schema{Type: Type{TypeInteger}, Format: "int32"}},
		{"uint", uint(0), Schema{Type: Type{TypeInteger}, Format: "int64", Minimum: new(float64(0))}},
		{"uint8", uint8(0), Schema{Type: Type{TypeInteger}, Format: "int32", Minimum: new(float64(0))}},
		{"float32", float32(0), Schema{Type: Type{TypeNumber}, Format: "float"}},
		{"float64", float64(0), Schema{Type: Type{TypeNumber}, Format: "double"}},
		{"any", nil, Schema{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.name == "any" {
				got, err := NewSchemaSet().Schema(reflect.TypeFor[any]())
				if err != nil {
					t.Fatalf("Schema() error = %v", err)
				}
				if !reflect.DeepEqual(tt.want, *got) {
					t.Fatalf("got %+v, want %+v", *got, tt.want)
				}
				return
			}
			got := schemaOf(t, NewSchemaSet(), tt.v)
			if !reflect.DeepEqual(tt.want, *got) {
				t.Fatalf("got %+v, want %+v", *got, tt.want)
			}
		})
	}
}

func TestSchema_Collections(t *testing.T) {
	set := NewSchemaSet()

	slice := schemaOf(t, set, []string{})
	if !reflect.DeepEqual(Schema{Type: Type{TypeArray}, Items: &Schema{Type: Type{TypeString}}}, *slice) {
		t.Fatalf("slice schema = %+v", *slice)
	}

	bytes := schemaOf(t, set, []byte{})
	if !reflect.DeepEqual(Schema{Type: Type{TypeString}, Format: "byte"}, *bytes) {
		t.Fatalf("[]byte schema = %+v", *bytes)
	}

	array := schemaOf(t, set, [3]int{})
	wantArray := Schema{
		Type:     Type{TypeArray},
		Items:    &Schema{Type: Type{TypeInteger}, Format: "int64"},
		MinItems: new(3),
		MaxItems: new(3),
	}
	if !reflect.DeepEqual(wantArray, *array) {
		t.Fatalf("array schema = %+v", *array)
	}

	m := schemaOf(t, set, map[string]int{})
	wantMap := Schema{
		Type:                 Type{TypeObject},
		AdditionalProperties: &Schema{Type: Type{TypeInteger}, Format: "int64"},
	}
	if !reflect.DeepEqual(wantMap, *m) {
		t.Fatalf("map schema = %+v", *m)
	}
}

func TestSchema_Pointer(t *testing.T) {
	set := NewSchemaSet()

	ptr := schemaOf(t, set, (*string)(nil))
	want := Schema{Type: Type{TypeString, TypeNull}}
	if !reflect.DeepEqual(want, *ptr) {
		t.Fatalf("pointer schema = %+v", *ptr)
	}

	userPtr := schemaOf(t, set, (*testUser)(nil))
	wantUser := Schema{AnyOf: []*Schema{
		{Ref: Ref("testUser")},
		{Type: Type{TypeNull}},
	}}
	if !reflect.DeepEqual(wantUser, *userPtr) {
		t.Fatalf("pointer to struct schema = %+v", *userPtr)
	}
}

func TestSchema_Struct(t *testing.T) {
	set := NewSchemaSet()
	root := schemaOf(t, set, testUser{})
	if root.Ref != Ref("testUser") {
		t.Fatalf("root ref = %q", root.Ref)
	}

	user := set.Schemas()["testUser"]
	if user == nil {
		t.Fatal("testUser component missing")
	}
	if !reflect.DeepEqual([]string{"id", "name", "email"}, user.Required) {
		t.Fatalf("required = %v", user.Required)
	}

	props := user.Properties
	if _, ok := props["Ignored"]; ok {
		t.Fatal("json:\"-\" field should be omitted")
	}
	if _, ok := props["internal"]; !ok {
		t.Fatal("internal field missing")
	}

	if got := props["name"]; got.MinLength == nil || *got.MinLength != 2 ||
		got.MaxLength == nil || *got.MaxLength != 50 {
		t.Fatalf("name constraints = %+v", got)
	}
	if got := props["email"]; got.Format != "email" {
		t.Fatalf("email format = %q", got.Format)
	}
	if got := props["id"]; got.Minimum == nil || *got.Minimum != 1 {
		t.Fatalf("id minimum = %+v", got.Minimum)
	}
	if got := props["age"]; got.Minimum == nil || *got.Minimum != 0 ||
		got.Maximum == nil || *got.Maximum != 120 {
		t.Fatalf("age constraints = %+v", got)
	}
	if got := props["tags"]; got.MaxItems == nil || *got.MaxItems != 10 ||
		got.Items == nil || got.Items.MinLength == nil || *got.Items.MinLength != 1 {
		t.Fatalf("tags constraints = %+v", got)
	}
	if got := props["address"]; got.Ref != Ref("testAddress") {
		t.Fatalf("address ref = %q", got.Ref)
	}
	if got := set.Schemas()["testAddress"]; got == nil || !reflect.DeepEqual([]string{"street"}, got.Required) {
		t.Fatalf("testAddress component = %+v", got)
	}
}

func TestSchema_Recursive(t *testing.T) {
	set := NewSchemaSet()
	root := schemaOf(t, set, testNode{})
	if root.Ref != Ref("testNode") {
		t.Fatalf("root ref = %q", root.Ref)
	}

	node := set.Schemas()["testNode"]
	if node == nil {
		t.Fatal("testNode component missing")
	}
	children := node.Properties["children"]
	if children == nil || children.Items == nil {
		t.Fatalf("children schema = %+v", children)
	}
	want := Schema{AnyOf: []*Schema{
		{Ref: Ref("testNode")},
		{Type: Type{TypeNull}},
	}}
	if !reflect.DeepEqual(want, *children.Items) {
		t.Fatalf("children items = %+v", *children.Items)
	}
}

func TestSchema_Embedded(t *testing.T) {
	set := NewSchemaSet()
	schemaOf(t, set, testListRequest{})

	got := set.Schemas()["testListRequest"]
	if got == nil {
		t.Fatal("testListRequest component missing")
	}
	for _, name := range []string{"page", "limit", "q"} {
		if _, ok := got.Properties[name]; !ok {
			t.Fatalf("property %q missing from %v", name, got.Properties)
		}
	}
}

func TestSchema_SpecialTypes(t *testing.T) {
	set := NewSchemaSet()
	schema := schemaOf(t, set, struct {
		When time.Time       `json:"when"`
		Dur  time.Duration   `json:"dur"`
		Raw  json.RawMessage `json:"raw"`
		IP   net.IP          `json:"ip"`
		URL  url.URL         `json:"url"`
		Data []byte          `json:"data"`
	}{})

	tests := map[string]Schema{
		"when": {Type: Type{TypeString}, Format: "date-time"},
		"dur":  {Type: Type{TypeInteger}, Format: "int64"},
		"raw":  {},
		"ip":   {Type: Type{TypeString}, Format: "ip"},
		"url":  {Type: Type{TypeString}, Format: "uri"},
		"data": {Type: Type{TypeString}, Format: "byte"},
	}
	for name, want := range tests {
		if got := schema.Properties[name]; !reflect.DeepEqual(want, *got) {
			t.Fatalf("%s schema = %+v, want %+v", name, *got, want)
		}
	}
}

func TestSchema_Validation(t *testing.T) {
	set := NewSchemaSet()
	schemaOf(t, set, testValidation{})
	props := set.Schemas()["testValidation"].Properties

	if got := props["choice"]; !reflect.DeepEqual([]any{"a", "b", "c"}, got.Enum) {
		t.Fatalf("choice enum = %v", got.Enum)
	}
	if got := props["count"]; !reflect.DeepEqual([]any{int64(1), int64(2), int64(3)}, got.Enum) {
		t.Fatalf("count enum = %v", got.Enum)
	}
	if got := props["fixed"]; got.Const != "x" {
		t.Fatalf("fixed const = %v", got.Const)
	}
	if got := props["not_fixed"]; got.Not == nil || got.Not.Const != "y" {
		t.Fatalf("not_fixed = %+v", got.Not)
	}
	if got := props["uniq"]; !got.UniqueItems {
		t.Fatal("uniq should have uniqueItems")
	}
	if got := props["len"]; got.MinLength == nil || *got.MinLength != 5 ||
		got.MaxLength == nil || *got.MaxLength != 5 {
		t.Fatalf("len constraints = %+v", got)
	}
	if got := props["starts"]; got.Pattern != "^pre" {
		t.Fatalf("starts pattern = %q", got.Pattern)
	}
	if got := props["ends"]; got.Pattern != "suf$" {
		t.Fatalf("ends pattern = %q", got.Pattern)
	}
	if got := props["has"]; got.Pattern != "mid" {
		t.Fatalf("has pattern = %q", got.Pattern)
	}
	if got := props["b64"]; got.ContentEncoding != "base64" {
		t.Fatalf("b64 encoding = %q", got.ContentEncoding)
	}
	if got := props["json"]; got.ContentMediaType != "application/json" {
		t.Fatalf("json media type = %q", got.ContentMediaType)
	}
	if got := props["gt"]; got.ExclusiveMinimum == nil || *got.ExclusiveMinimum != 0 {
		t.Fatalf("gt constraint = %+v", got.ExclusiveMinimum)
	}
	if got := props["lt"]; got.ExclusiveMaximum == nil || *got.ExclusiveMaximum != 10 {
		t.Fatalf("lt constraint = %+v", got.ExclusiveMaximum)
	}
	if got := props["ptr"]; !reflect.DeepEqual(Type{TypeString, TypeNull}, got.Type) ||
		got.MinLength == nil || *got.MinLength != 2 {
		t.Fatalf("ptr schema = %+v", got)
	}
}

func TestSchema_Unsupported(t *testing.T) {
	set := NewSchemaSet()
	for _, v := range []any{func() {}, make(chan int)} {
		if _, err := set.SchemaOf(v); err == nil {
			t.Fatalf("SchemaOf(%T) expected error", v)
		}
	}
}

func TestSchema_ComponentNameSanitization(t *testing.T) {
	if got := sanitizeComponentName("List[int]"); got != "List_int_" {
		t.Fatalf("sanitizeComponentName = %q", got)
	}
}

func TestSchema_Nil(t *testing.T) {
	set := NewSchemaSet()
	if _, err := set.Schema(nil); err == nil {
		t.Fatal("Schema(nil) expected error")
	}
	if _, err := set.SchemaOf(nil); err == nil {
		t.Fatal("SchemaOf(nil) expected error")
	}
}

func TestSchema_TextMarshaler(t *testing.T) {
	set := NewSchemaSet()
	wantString := Schema{Type: Type{TypeString}}

	if got := schemaOf(t, set, testTextID{}); !reflect.DeepEqual(wantString, *got) {
		t.Fatalf("text ID schema = %+v", *got)
	}
	if got := schemaOf(t, set, testTextValue{}); !reflect.DeepEqual(wantString, *got) {
		t.Fatalf("text value schema = %+v", *got)
	}

	m := schemaOf(t, set, map[testTextKey]int{})
	wantMap := Schema{
		Type:                 Type{TypeObject},
		AdditionalProperties: &Schema{Type: Type{TypeInteger}, Format: "int64"},
	}
	if !reflect.DeepEqual(wantMap, *m) {
		t.Fatalf("text key map schema = %+v", *m)
	}
}

func TestSchema_ArrayByte(t *testing.T) {
	got := schemaOf(t, NewSchemaSet(), [4]byte{})
	want := Schema{
		Type: Type{TypeArray},
		Items: &Schema{
			Type:    Type{TypeInteger},
			Format:  "int32",
			Minimum: new(0.0),
			Maximum: new(255.0),
		},
		MinItems: new(4),
		MaxItems: new(4),
	}
	if !reflect.DeepEqual(want, *got) {
		t.Fatalf("byte array schema = %+v", *got)
	}
}

func TestSchema_MapKeyTypes(t *testing.T) {
	set := NewSchemaSet()

	if _, err := set.SchemaOf(map[struct{ X int }]int{}); err == nil {
		t.Fatal("unsupported key type should error")
	}
	if _, err := set.SchemaOf(map[string]func(){}); err == nil {
		t.Fatal("unsupported value type should error")
	}

	got := schemaOf(t, set, map[int]string{})
	want := Schema{Type: Type{TypeObject}, AdditionalProperties: &Schema{Type: Type{TypeString}}}
	if !reflect.DeepEqual(want, *got) {
		t.Fatalf("int key map schema = %+v", *got)
	}
}

func TestSchema_PointerUntyped(t *testing.T) {
	got := schemaOf(t, NewSchemaSet(), (*any)(nil))
	if !reflect.DeepEqual(Schema{}, *got) {
		t.Fatalf("pointer to any schema = %+v", *got)
	}
}

func TestSchema_PointerToSlice(t *testing.T) {
	got := schemaOf(t, NewSchemaSet(), (*[]string)(nil))
	want := Schema{
		Type:  Type{TypeArray, TypeNull},
		Items: &Schema{Type: Type{TypeString}},
	}
	if !reflect.DeepEqual(want, *got) {
		t.Fatalf("pointer to slice schema = %+v", *got)
	}
}

func TestSchema_JSONTagOptions(t *testing.T) {
	set := NewSchemaSet()
	schemaOf(t, set, testStringTag{})

	got := set.Schemas()["testStringTag"].Properties["count"]
	if !reflect.DeepEqual(Type{TypeString}, got.Type) {
		t.Fatalf("count type = %v", got.Type)
	}
	if got.MinLength == nil || *got.MinLength != 1 {
		t.Fatalf("count minLength = %v", got.MinLength)
	}
}

func TestSchema_EmbeddedPointer(t *testing.T) {
	set := NewSchemaSet()
	schemaOf(t, set, testEmbeddedPtr{})

	props := set.Schemas()["testEmbeddedPtr"].Properties
	for _, name := range []string{"a", "b"} {
		if _, ok := props[name]; !ok {
			t.Fatalf("property %q missing from %v", name, props)
		}
	}
}

func TestSchema_AnonymousWithJSONName(t *testing.T) {
	set := NewSchemaSet()
	schemaOf(t, set, testNamedEmbed{})

	got := set.Schemas()["testNamedEmbed"].Properties["meta"]
	if got == nil || got.Ref != Ref("testEmbedded") {
		t.Fatalf("meta schema = %+v", got)
	}
}

func TestSchema_EmptyStruct(t *testing.T) {
	set := NewSchemaSet()
	schemaOf(t, set, testEmpty{})

	got := set.Schemas()["testEmpty"]
	if got == nil {
		t.Fatal("testEmpty component missing")
	}
	if got.Properties != nil || got.Required != nil {
		t.Fatalf("empty struct schema = %+v", got)
	}
}

func TestSchema_FieldErrorCleansUp(t *testing.T) {
	set := NewSchemaSet()
	if _, err := set.SchemaOf(testBadField{}); err == nil {
		t.Fatal("unsupported field type should error")
	}
	if _, ok := set.Schemas()["testBadField"]; ok {
		t.Fatal("component should be removed after an error")
	}
	if _, ok := set.byType[reflect.TypeFor[testBadField]()]; ok {
		t.Fatal("type should be unregistered after an error")
	}
}

func TestSchema_ComponentNameCollision(t *testing.T) {
	set := NewSchemaSet()

	first := schemaOf(t, set, alpha.Thing{})
	second := schemaOf(t, set, beta.Thing{})

	if first.Ref != Ref("Thing") {
		t.Fatalf("first ref = %q", first.Ref)
	}
	if second.Ref != Ref("beta.Thing") {
		t.Fatalf("second ref = %q", second.Ref)
	}
	for _, name := range []string{"Thing", "beta.Thing"} {
		if _, ok := set.Schemas()[name]; !ok {
			t.Fatalf("component %q missing", name)
		}
	}
}

func TestSchema_GenericComponentName(t *testing.T) {
	set := NewSchemaSet()
	got := schemaOf(t, set, testBox[string]{})

	if got.Ref != Ref("testBox_string_") {
		t.Fatalf("generic ref = %q", got.Ref)
	}
	if _, ok := set.Schemas()["testBox_string_"]; !ok {
		t.Fatal("generic component missing")
	}
}

func TestSchema_Validation_Formats(t *testing.T) {
	set := NewSchemaSet()
	schemaOf(t, set, testFormats{})
	props := set.Schemas()["testFormats"].Properties

	formats := map[string]string{
		"uuid":   "uuid",
		"dt":     "date-time",
		"uri":    "uri",
		"url":    "uri",
		"host":   "hostname",
		"ip":     "ip",
		"ipv4":   "ipv4",
		"ipv6":   "ipv6",
		"semver": "semver",
		"jwt":    "jwt",
	}
	for name, want := range formats {
		if got := props[name]; got.Format != want {
			t.Errorf("%s format = %q, want %q", name, got.Format, want)
		}
	}

	if got := props["color"]; got.Pattern != `^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$` {
		t.Fatalf("color pattern = %q", got.Pattern)
	}
	if got := props["phone"]; got.Pattern != `^\+[1-9]\d{1,14}$` {
		t.Fatalf("phone pattern = %q", got.Pattern)
	}
}

func TestSchema_Validation_Bounds(t *testing.T) {
	set := NewSchemaSet()
	schemaOf(t, set, testBounds{})
	props := set.Schemas()["testBounds"].Properties

	if got := props["items"]; got.MinItems == nil || *got.MinItems != 2 ||
		got.MaxItems == nil || *got.MaxItems != 5 {
		t.Fatalf("items bounds = %+v", got)
	}
	if got := props["len_items"]; got.MinItems == nil || *got.MinItems != 3 ||
		got.MaxItems == nil || *got.MaxItems != 3 {
		t.Fatalf("len_items bounds = %+v", got)
	}
	if got := props["map"]; got.MinProperties == nil || *got.MinProperties != 1 ||
		got.MaxProperties == nil || *got.MaxProperties != 4 {
		t.Fatalf("map bounds = %+v", got)
	}
	if got := props["each_map"]; got.AdditionalProperties == nil ||
		got.AdditionalProperties.MinLength == nil || *got.AdditionalProperties.MinLength != 2 {
		t.Fatalf("each_map = %+v", got)
	}
	if got := props["each_array"]; got.Items == nil ||
		got.Items.MaxLength == nil || *got.Items.MaxLength != 3 {
		t.Fatalf("each_array = %+v", got)
	}
	if got := props["each_string"]; got.MinLength == nil || *got.MinLength != 2 {
		t.Fatalf("each_string = %+v", got)
	}
	if got := props["float"]; got.Minimum == nil || *got.Minimum != 0.5 ||
		got.Maximum == nil || *got.Maximum != 9.5 {
		t.Fatalf("float bounds = %+v", got)
	}
	if got := props["uint"]; got.ExclusiveMinimum == nil || *got.ExclusiveMinimum != 0 ||
		got.ExclusiveMaximum == nil || *got.ExclusiveMaximum != 10 {
		t.Fatalf("uint bounds = %+v", got)
	}
	if got := props["choice"]; !reflect.DeepEqual([]any{uint64(1), uint64(2)}, got.Enum) {
		t.Fatalf("choice enum = %v", got.Enum)
	}
	if got := props["flag"]; !reflect.DeepEqual([]any{true, false}, got.Enum) {
		t.Fatalf("flag enum = %v", got.Enum)
	}
	if got := props["fixed_int"]; got.Const != int64(7) {
		t.Fatalf("fixed_int const = %v", got.Const)
	}
	if got := props["not_int"]; got.Not == nil || got.Not.Const != int64(3) {
		t.Fatalf("not_int = %+v", got.Not)
	}
	if got := props["bool_min"]; got.Minimum != nil {
		t.Fatalf("bool min should be ignored, got %+v", got.Minimum)
	}
}

func TestSchema_PointerToPointer(t *testing.T) {
	got := schemaOf(t, NewSchemaSet(), (**string)(nil))
	want := Schema{Type: Type{TypeString, TypeNull}}
	if !reflect.DeepEqual(want, *got) {
		t.Fatalf("pointer to pointer schema = %+v", *got)
	}
}

func TestSchema_SliceAndArrayErrors(t *testing.T) {
	set := NewSchemaSet()
	if _, err := set.SchemaOf([]func(){}); err == nil {
		t.Fatal("slice of funcs should error")
	}
	if _, err := set.SchemaOf([2]func(){}); err == nil {
		t.Fatal("array of funcs should error")
	}
}

func TestSchema_EmbeddedCycle(t *testing.T) {
	set := NewSchemaSet()
	root := schemaOf(t, set, testCycleA{})
	if root.Ref != Ref("testCycleA") {
		t.Fatalf("root ref = %q", root.Ref)
	}

	props := set.Schemas()["testCycleA"].Properties
	for _, name := range []string{"a", "b"} {
		if _, ok := props[name]; !ok {
			t.Fatalf("property %q missing from %v", name, props)
		}
	}
}

func TestSchema_PackageName(t *testing.T) {
	if got := packageName("alpha"); got != "alpha" {
		t.Fatalf("packageName = %q", got)
	}
	if got := packageName("example.com/x/alpha"); got != "alpha" {
		t.Fatalf("packageName = %q", got)
	}
}

func TestSchema_Validation_InvalidParams(t *testing.T) {
	set := NewSchemaSet()
	schemaOf(t, set, testInvalidParams{})
	props := set.Schemas()["testInvalidParams"].Properties

	if got := props["string"]; got.MinLength != nil {
		t.Fatalf("invalid min should be ignored, got %+v", got.MinLength)
	}
	if got := props["int"]; got.Minimum != nil {
		t.Fatalf("invalid min should be ignored, got %+v", got.Minimum)
	}
	if got := props["map"]; got.MaxProperties != nil {
		t.Fatalf("invalid max should be ignored, got %+v", got.MaxProperties)
	}
	if got := props["choice"]; got.Enum != nil {
		t.Fatalf("invalid oneof should be ignored, got %v", got.Enum)
	}
	if got := props["flag"]; got.Enum != nil {
		t.Fatalf("invalid oneof should be ignored, got %v", got.Enum)
	}
	if got := props["float"]; !reflect.DeepEqual([]any{1.5, 2.5}, got.Enum) {
		t.Fatalf("float enum = %v", got.Enum)
	}
	if got := props["items"]; got.MinItems != nil {
		t.Fatalf("invalid min should be ignored, got %+v", got.MinItems)
	}
	if got := props["uint"]; got.Enum != nil {
		t.Fatalf("invalid oneof should be ignored, got %v", got.Enum)
	}
}

func TestSchema_PointerError(t *testing.T) {
	if _, err := NewSchemaSet().SchemaOf((*func())(nil)); err == nil {
		t.Fatal("pointer to func should error")
	}
}

func TestSchema_UnexportedField(t *testing.T) {
	_ = testUnexported{hidden: "x"}.hidden

	set := NewSchemaSet()
	schemaOf(t, set, testUnexported{})

	props := set.Schemas()["testUnexported"].Properties
	if _, ok := props["exported"]; !ok {
		t.Fatal("exported field missing")
	}
	if len(props) != 1 {
		t.Fatalf("unexpected properties: %v", props)
	}
}

func TestSchema_EmbeddedError(t *testing.T) {
	if _, err := NewSchemaSet().SchemaOf(testBadEmbedded{}); err == nil {
		t.Fatal("embedded unsupported field should error")
	}
}

func TestSchema_ComponentNameCounter(t *testing.T) {
	set := NewSchemaSet()

	refs := []string{
		schemaOf(t, set, alpha.Thing{}).Ref,
		schemaOf(t, set, beta.Thing{}).Ref,
		schemaOf(t, set, xalpha.Thing{}).Ref,
		schemaOf(t, set, yalpha.Thing{}).Ref,
	}
	want := []string{
		Ref("Thing"),
		Ref("beta.Thing"),
		Ref("alpha.Thing"),
		Ref("alpha.Thing2"),
	}
	if !reflect.DeepEqual(want, refs) {
		t.Fatalf("refs = %v, want %v", refs, want)
	}
}
