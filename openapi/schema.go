package openapi

import (
	"encoding"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Type is a JSON Schema type. It encodes as a string when it holds one type
// and as an array when it holds several, which is how JSON Schema 2020-12
// expresses nullable types.
type Type []string

// JSON Schema type names.
const (
	TypeArray   = "array"
	TypeBoolean = "boolean"
	TypeInteger = "integer"
	TypeNull    = "null"
	TypeNumber  = "number"
	TypeObject  = "object"
	TypeString  = "string"
)

// MarshalJSON encodes a single type as a string and multiple types as an
// array. It uses a value receiver so non-addressable Type values still encode
// correctly; UnmarshalJSON must use a pointer receiver because it mutates.
func (t Type) MarshalJSON() ([]byte, error) {
	if len(t) == 1 {
		return json.Marshal(t[0])
	}
	return json.Marshal([]string(t))
}

// UnmarshalJSON accepts both the string and array forms. A null value decodes
// to a nil Type.
func (t *Type) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*t = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*t = Type{s}
		return nil
	}
	var a []string
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*t = Type(a)
	return nil
}

// Schema is a JSON Schema 2020-12 schema, the dialect used by OpenAPI 3.1.
type Schema struct {
	Ref string `json:"$ref,omitempty"`

	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Type        Type   `json:"type,omitempty"`
	Format      string `json:"format,omitempty"`
	Enum        []any  `json:"enum,omitempty"`
	Const       any    `json:"const,omitempty"`
	Default     any    `json:"default,omitempty"`
	Examples    []any  `json:"examples,omitempty"`
	Deprecated  bool   `json:"deprecated,omitempty"`

	Minimum          *float64 `json:"minimum,omitempty"`
	Maximum          *float64 `json:"maximum,omitempty"`
	ExclusiveMinimum *float64 `json:"exclusiveMinimum,omitempty"`
	ExclusiveMaximum *float64 `json:"exclusiveMaximum,omitempty"`
	MultipleOf       *float64 `json:"multipleOf,omitempty"`

	MinLength *int   `json:"minLength,omitempty"`
	MaxLength *int   `json:"maxLength,omitempty"`
	Pattern   string `json:"pattern,omitempty"`

	ContentEncoding  string `json:"contentEncoding,omitempty"`
	ContentMediaType string `json:"contentMediaType,omitempty"`

	Items       *Schema `json:"items,omitempty"`
	MinItems    *int    `json:"minItems,omitempty"`
	MaxItems    *int    `json:"maxItems,omitempty"`
	UniqueItems bool    `json:"uniqueItems,omitempty"`

	Properties           map[string]*Schema `json:"properties,omitempty"`
	Required             []string           `json:"required,omitempty"`
	AdditionalProperties *Schema            `json:"additionalProperties,omitempty"`
	MinProperties        *int               `json:"minProperties,omitempty"`
	MaxProperties        *int               `json:"maxProperties,omitempty"`

	AllOf []*Schema `json:"allOf,omitempty"`
	AnyOf []*Schema `json:"anyOf,omitempty"`
	OneOf []*Schema `json:"oneOf,omitempty"`
	Not   *Schema   `json:"not,omitempty"`
}

var (
	timeType          = reflect.TypeFor[time.Time]()
	durationType      = reflect.TypeFor[time.Duration]()
	rawMessageType    = reflect.TypeFor[json.RawMessage]()
	ipType            = reflect.TypeFor[net.IP]()
	urlType           = reflect.TypeFor[url.URL]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
	stringType        = reflect.TypeFor[string]()
)

// SchemaSet builds JSON Schemas and collects named component schemas.
// It is not safe for concurrent use.
type SchemaSet struct {
	byType  map[reflect.Type]string
	byName  map[string]reflect.Type
	schemas map[string]*Schema
}

// NewSchemaSet returns an empty SchemaSet.
func NewSchemaSet() *SchemaSet {
	return &SchemaSet{
		byType:  make(map[reflect.Type]string),
		byName:  make(map[string]reflect.Type),
		schemas: make(map[string]*Schema),
	}
}

// Schemas returns the component schemas collected so far, keyed by name.
func (s *SchemaSet) Schemas() map[string]*Schema {
	return s.schemas
}

// AddComponent registers a named component schema and returns a reference to
// it. It is intended for shared schemas that are not derived from Go types.
// Registering the same name again replaces the schema.
func (s *SchemaSet) AddComponent(name string, schema *Schema) *Schema {
	s.byName[name] = nil
	s.schemas[name] = schema
	return &Schema{Ref: Ref(name)}
}

// Schema returns the JSON Schema for t. Named struct types are registered as
// components and returned as a $ref; anonymous structs are inlined.
func (s *SchemaSet) Schema(t reflect.Type) (*Schema, error) {
	if t == nil {
		return nil, fmt.Errorf("openapi: nil type")
	}
	return s.schema(t)
}

// SchemaOf is a convenience wrapper around [SchemaSet.Schema] that accepts a
// value instead of a reflect.Type.
func (s *SchemaSet) SchemaOf(v any) (*Schema, error) {
	if v == nil {
		return nil, fmt.Errorf("openapi: nil value")
	}
	return s.schema(reflect.TypeOf(v))
}

func (s *SchemaSet) schema(t reflect.Type) (*Schema, error) {
	switch t {
	case timeType:
		return &Schema{Type: Type{TypeString}, Format: "date-time"}, nil
	case durationType:
		return &Schema{Type: Type{TypeInteger}, Format: "int64"}, nil
	case rawMessageType:
		return &Schema{}, nil
	case ipType:
		return &Schema{Type: Type{TypeString}, Format: "ip"}, nil
	case urlType:
		return &Schema{Type: Type{TypeString}, Format: "uri"}, nil
	}

	// Named non-struct types that implement encoding.TextMarshaler are
	// encoded as strings (for example, a UUID type backed by [16]byte).
	if t.Kind() != reflect.Struct && t.Kind() != reflect.Pointer &&
		(t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType)) {
		return &Schema{Type: Type{TypeString}}, nil
	}

	switch t.Kind() {
	case reflect.Pointer:
		return s.pointerSchema(t)
	case reflect.Bool:
		return &Schema{Type: Type{TypeBoolean}}, nil
	case reflect.String:
		return &Schema{Type: Type{TypeString}}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return integerSchema(t, false), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return integerSchema(t, true), nil
	case reflect.Float32:
		return &Schema{Type: Type{TypeNumber}, Format: "float"}, nil
	case reflect.Float64:
		return &Schema{Type: Type{TypeNumber}, Format: "double"}, nil
	case reflect.Slice:
		return s.sliceSchema(t)
	case reflect.Array:
		return s.arraySchema(t)
	case reflect.Map:
		return s.mapSchema(t)
	case reflect.Interface:
		return &Schema{}, nil
	case reflect.Struct:
		if t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType) {
			return &Schema{Type: Type{TypeString}}, nil
		}
		if t.Name() != "" {
			return s.ref(t)
		}
		return s.structSchema(t)
	default:
		return nil, fmt.Errorf("openapi: unsupported type %s", t)
	}
}

func integerSchema(t reflect.Type, unsigned bool) *Schema {
	schema := &Schema{Type: Type{TypeInteger}}
	switch t.Kind() {
	case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Uint8, reflect.Uint16:
		schema.Format = "int32"
	default:
		schema.Format = "int64"
	}
	if unsigned {
		zero := 0.0
		schema.Minimum = &zero
	}
	return schema
}

func (s *SchemaSet) pointerSchema(t reflect.Type) (*Schema, error) {
	elem, err := s.schema(t.Elem())
	if err != nil {
		return nil, err
	}
	if elem.Ref != "" {
		return &Schema{AnyOf: []*Schema{elem, {Type: Type{TypeNull}}}}, nil
	}
	out := *elem
	if len(out.Type) == 0 {
		// An untyped schema already permits null.
		return &out, nil
	}
	if slices.Contains(out.Type, TypeNull) {
		return &out, nil
	}
	out.Type = append(append(Type{}, out.Type...), TypeNull)
	return &out, nil
}

func (s *SchemaSet) sliceSchema(t reflect.Type) (*Schema, error) {
	if t.Elem().Kind() == reflect.Uint8 {
		return &Schema{Type: Type{TypeString}, Format: "byte"}, nil
	}
	items, err := s.schema(t.Elem())
	if err != nil {
		return nil, err
	}
	return &Schema{Type: Type{TypeArray}, Items: items}, nil
}

func (s *SchemaSet) arraySchema(t reflect.Type) (*Schema, error) {
	items, err := s.schema(t.Elem())
	if err != nil {
		return nil, err
	}
	if t.Elem().Kind() == reflect.Uint8 {
		// [N]byte is encoded as an array of numbers, not as a base64 string.
		zero, m := 0.0, 255.0
		items.Minimum = &zero
		items.Maximum = &m
	}
	n := t.Len()
	minItems, maxItems := n, n
	return &Schema{
		Type:     Type{TypeArray},
		Items:    items,
		MinItems: &minItems,
		MaxItems: &maxItems,
	}, nil
}

func (s *SchemaSet) mapSchema(t reflect.Type) (*Schema, error) {
	if !isJSONKeyType(t.Key()) {
		return nil, fmt.Errorf("openapi: unsupported map key type %s", t.Key())
	}
	value, err := s.schema(t.Elem())
	if err != nil {
		return nil, err
	}
	return &Schema{Type: Type{TypeObject}, AdditionalProperties: value}, nil
}

// isJSONKeyType reports whether encoding/json can use t as a map key.
func isJSONKeyType(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return true
	default:
		return t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType)
	}
}

func (s *SchemaSet) ref(t reflect.Type) (*Schema, error) {
	if name, ok := s.byType[t]; ok {
		return &Schema{Ref: Ref(name)}, nil
	}

	name := s.componentName(t)
	s.byType[t] = name
	// Register a placeholder before building the schema so recursive fields
	// resolve to this component instead of recursing forever.
	s.schemas[name] = &Schema{}

	schema, err := s.structSchema(t)
	if err != nil {
		delete(s.byType, t)
		delete(s.byName, name)
		delete(s.schemas, name)
		return nil, err
	}

	s.schemas[name] = schema
	return &Schema{Ref: Ref(name)}, nil
}

func (s *SchemaSet) componentName(t reflect.Type) string {
	base := sanitizeComponentName(t.Name())
	if base == "" {
		base = "Schema"
	}

	name := base
	prefix := ""
	if existing, ok := s.byName[name]; ok && existing != t {
		if pkg := sanitizeComponentName(packageName(t.PkgPath())); pkg != "" {
			prefix = pkg + "."
			name = prefix + base
		}
	}
	for i := 2; ; i++ {
		existing, ok := s.byName[name]
		if !ok || existing == t {
			break
		}
		name = prefix + base + strconv.Itoa(i)
	}

	s.byName[name] = t
	return name
}

func (s *SchemaSet) structSchema(t reflect.Type) (*Schema, error) {
	schema := &Schema{
		Type:       Type{TypeObject},
		Properties: make(map[string]*Schema),
	}

	required, err := s.addFields(schema, t, map[reflect.Type]bool{t: true})
	if err != nil {
		return nil, err
	}
	if len(required) > 0 {
		schema.Required = required
	}
	if len(schema.Properties) == 0 {
		schema.Properties = nil
	}
	return schema, nil
}

// addFields adds the JSON fields of t to schema, flattening embedded structs
// the same way encoding/json does. visited guards against pointer-embedding
// cycles.
func (s *SchemaSet) addFields(schema *Schema, t reflect.Type, visited map[reflect.Type]bool) ([]string, error) {
	var required []string

	for field := range t.Fields() {
		name, opts := parseJSONTag(field.Tag.Get("json"))
		if name == "-" {
			continue
		}

		ft := field.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		isEmbeddedStruct := field.Anonymous && ft.Kind() == reflect.Struct

		// encoding/json promotes embedded structs even when the embedded type
		// itself is unexported, whether or not the field has a JSON name.
		if field.PkgPath != "" && !isEmbeddedStruct {
			continue
		}

		if isEmbeddedStruct && name == "" {
			if visited[ft] {
				continue
			}
			visited[ft] = true
			embedded, err := s.addFields(schema, ft, visited)
			if err != nil {
				return nil, err
			}
			required = append(required, embedded...)
			continue
		}

		if name == "" {
			name = field.Name
		}

		fieldSchema, err := s.schema(field.Type)
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", field.Name, err)
		}

		validateTag := field.Tag.Get("validate")
		if opts["string"] {
			// The field is encoded as a JSON string regardless of its Go type.
			fieldSchema = &Schema{Type: Type{TypeString}}
			applyValidation(fieldSchema, stringType, validateTag)
		} else {
			applyValidation(fieldSchema, field.Type, validateTag)
		}

		schema.Properties[name] = fieldSchema
		if validationHas(validateTag, "required") {
			required = append(required, name)
		}
	}

	return required, nil
}

// parseJSONTag splits a json struct tag into its name and options.
func parseJSONTag(tag string) (string, map[string]bool) {
	if tag == "" {
		return "", nil
	}
	parts := strings.Split(tag, ",")
	opts := make(map[string]bool, len(parts)-1)
	for _, opt := range parts[1:] {
		opts[opt] = true
	}
	return parts[0], opts
}

func sanitizeComponentName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

func packageName(path string) string {
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}
