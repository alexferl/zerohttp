package validator

import (
	"reflect"
	"sync"
	"time"
)

// validatedFieldInfo stores cached reflection information for a single struct field.
type validatedFieldInfo struct {
	index       int
	name        string           // resolved JSON name (via getJSONFieldName)
	rules       []validationRule // pre-parsed; never call parseTag at validation time
	omitempty   bool
	hasRequired bool
	eachIndex   int // index of the "each" rule in rules; -1 if absent

	isEmbedded bool
	isPtr      bool
	isStruct   bool
	isTimeTime bool
	isSlice    bool
	isArray    bool
	isMap      bool

	// nestedType is the struct type reached by recursing into this field, or
	// nil when the field cannot contain struct values.
	nestedType reflect.Type
}

// typeInfo stores cached reflection information for a struct type.
type typeInfo struct {
	typ               reflect.Type
	fields            []validatedFieldInfo
	hasCustomValidate bool

	needsValidationOnce  sync.Once
	needsValidationValue bool
}

// typeRegistry caches reflection information for struct types using sync.Map.
// This avoids repeated reflection overhead during struct validation.
type typeRegistry struct {
	cache sync.Map // map[reflect.Type]*typeInfo
}

// Registry is the package-level type registry instance.
var Registry = &typeRegistry{}

// GetTypeInfo retrieves cached type information for the given type.
// If the type hasn't been analyzed yet, it analyzes and caches it.
func (tr *typeRegistry) GetTypeInfo(t reflect.Type) *typeInfo {
	// Fast path: sync.Map Load
	if info, ok := tr.cache.Load(t); ok {
		return info.(*typeInfo)
	}

	// Slow path: create type info
	info := tr.analyzeType(t)

	// Store in cache (if another goroutine stored first, use that)
	if existing, loaded := tr.cache.LoadOrStore(t, info); loaded {
		return existing.(*typeInfo)
	}
	return info
}

// validateInterface is the interface for structs with custom Validate methods.
var validateInterface = reflect.TypeFor[interface{ Validate() error }]()

// timeType is the cached reflect.Type for time.Time.
var timeType = reflect.TypeFor[time.Time]()

// analyzeType analyzes a struct type and extracts all field information.
func (tr *typeRegistry) analyzeType(t reflect.Type) *typeInfo {
	info := &typeInfo{
		typ:    t,
		fields: make([]validatedFieldInfo, 0, t.NumField()),
	}

	// Check if the struct implements Validate() error
	// We check reflect.PointerTo(t) because Validate() is typically defined on the pointer receiver
	info.hasCustomValidate = reflect.PointerTo(t).Implements(validateInterface)

	// Loop over all fields
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)

		// Unwrap pointer if needed.
		fieldType := field.Type
		isPtr := false
		if fieldType.Kind() == reflect.Pointer {
			isPtr = true
			fieldType = fieldType.Elem()
		}

		// Unexported embedded structs and pointer-to-structs are traversed so
		// their exported fields are validated, matching encoding/json. Other
		// unexported fields stay hidden.
		isEmbedded := field.Anonymous && fieldType.Kind() == reflect.Struct
		if !field.IsExported() && !isEmbedded {
			continue
		}

		fi := validatedFieldInfo{
			index:      i,
			eachIndex:  -1,
			isEmbedded: isEmbedded,
			isPtr:      isPtr,
		}

		// Set type flags after unwrapping pointer.
		// Only set these for non-embedded fields; embedded fields have separate handling.
		if fi.isEmbedded {
			fi.nestedType = fieldType
		} else {
			switch fieldType.Kind() {
			case reflect.Struct:
				fi.isStruct = true
				fi.isTimeTime = fieldType == timeType
				fi.nestedType = fieldType
			case reflect.Slice:
				fi.isSlice = true
				fi.nestedType = structElemType(fieldType.Elem())
			case reflect.Array:
				fi.isArray = true
				fi.nestedType = structElemType(fieldType.Elem())
			case reflect.Map:
				fi.isMap = true
				fi.nestedType = structElemType(fieldType.Elem())
			}
		}

		// Parse validate tag
		tag := field.Tag.Get("validate")
		if tag == "-" {
			continue // Skip fields with "-" tag
		}

		// Get JSON field name
		fi.name = getJSONFieldName(field)

		// Parse validation rules
		if tag != "" {
			fi.rules = parseTag(tag)

			// Scan rules once to set omitempty, hasRequired, and eachIndex
			for j, rule := range fi.rules {
				switch rule.Name {
				case "omitempty":
					fi.omitempty = true
				case "required":
					fi.hasRequired = true
				case "each":
					fi.eachIndex = j
				}
			}
		}

		info.fields = append(info.fields, fi)
	}

	return info
}

// structElemType returns t without pointer indirection when it is a struct,
// or nil when it is not.
func structElemType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	return t
}

// needsValidation reports whether validating this type can produce any error.
// A type needs validation when it or any reachable nested struct has a rule or
// a custom Validate method. Types with nothing to validate are skipped during
// recursion, which bounds traversal cost for large object graphs.
func (ti *typeInfo) needsValidation() bool {
	ti.needsValidationOnce.Do(func() {
		ti.needsValidationValue = typeNeedsValidation(ti.typ, make(map[reflect.Type]bool))
	})
	return ti.needsValidationValue
}

// typeNeedsValidation walks the reachable struct graph. A type already on the
// current path contributes no new rules, so cycles terminate without forcing
// validation of a rules-free recursive model.
func typeNeedsValidation(t reflect.Type, visiting map[reflect.Type]bool) bool {
	if visiting[t] {
		return false
	}
	visiting[t] = true
	defer delete(visiting, t)

	info := Registry.GetTypeInfo(t)
	if info.hasCustomValidate {
		return true
	}
	for i := range info.fields {
		fi := &info.fields[i]
		if len(fi.rules) > 0 {
			return true
		}
		if fi.nestedType != nil && typeNeedsValidation(fi.nestedType, visiting) {
			return true
		}
	}
	return false
}
