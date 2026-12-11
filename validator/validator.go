package validator

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
)

var (
	uuidRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// RFC 1123 hostname regex
	hostnameRegex = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?)*$`)
	hexRegex      = regexp.MustCompile(`^[0-9a-fA-F]+$`)
	// Support #RGB, #RGBA, #RRGGBB, #RRGGBBAA
	hexColorRegex = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	// E.164: + followed by 1-15 digits
	e164Regex = regexp.MustCompile(`^\+[1-9]\d{1,14}$`)
	// Semver regex (simplified)
	semverRegex = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)
)

// ValidationFunc is a custom validation function.
// It receives the field value and returns an error if validation fails.
//
// It is an alias, not a distinct type, so the built-in validator satisfies
// interfaces that declare Register with the same function signature.
type ValidationFunc = func(value reflect.Value, param string) error

// RegisterOption configures [Validator.Register].
type RegisterOption func(*registerOptions)

type registerOptions struct {
	override bool
}

// WithOverride allows Register to replace an existing rule, including a
// built-in one. Without it, Register panics when the name is already
// registered.
func WithOverride() RegisterOption {
	return func(opts *registerOptions) {
		opts.override = true
	}
}

// Validator handles struct validation using reflection and struct tags.
type Validator interface {
	// Struct validates a struct using `validate` struct tags.
	// It returns a ValidationErrors containing all validation failures,
	// or nil if the struct is valid. A nil, nil pointer, or non-struct
	// destination returns a plain error instead of ValidationErrors.
	Struct(dst any) error

	// Register adds a custom validation function with the given name.
	// The name can be used in struct tags like `validate:"customName"`.
	// Register panics if the name is already registered, including a
	// built-in name. Pass [WithOverride] to replace an existing rule.
	Register(name string, fn ValidationFunc, opts ...RegisterOption)
}

// Ensure defaultValidator implements Validator
var _ Validator = (*defaultValidator)(nil)

// defaultValidator implements the Validator interface
type defaultValidator struct {
	validators atomic.Value // stores map[string]ValidationFunc
	registerMu sync.Mutex   // serializes copy-on-write registration
}

// New creates a new validator instance with built-in validation rules.
func New() Validator {
	v := &defaultValidator{}
	v.validators.Store(make(map[string]ValidationFunc))
	v.registerBuiltins()
	return v
}

// Struct validates a struct using `validate` struct tags.
func (v *defaultValidator) Struct(dst any) error {
	if dst == nil {
		return errors.New("validator: nil value")
	}

	val := reflect.ValueOf(dst)
	if val.Kind() == reflect.Pointer {
		if val.IsNil() {
			return errors.New("validator: nil pointer")
		}
		val = val.Elem()
	}

	if val.Kind() != reflect.Struct {
		return fmt.Errorf("validator: expected struct, got %s", val.Kind())
	}

	errs := make(ValidationErrors)
	v.validateStruct(val, "", errs)

	if len(errs) > 0 {
		return errs
	}
	return nil
}

// validateStruct recursively validates a struct and its fields.
func (v *defaultValidator) validateStruct(val reflect.Value, prefix string, errors ValidationErrors) {
	// Get cached type info
	info := Registry.GetTypeInfo(val.Type())

	// Check if the struct itself implements Validate() error
	// This allows custom validation methods on the struct type.
	// Values passed by value or reached through maps are not addressable, so
	// make an addressable copy to run pointer-receiver methods.
	if info.hasCustomValidate && val.CanInterface() {
		target := val
		if !target.CanAddr() {
			target = reflect.New(val.Type()).Elem()
			target.Set(val)
		}
		if err := target.Addr().Interface().(interface{ Validate() error }).Validate(); err != nil {
			// Use the prefix if available, otherwise use the struct type name
			key := prefix
			if key == "" {
				key = val.Type().Name()
			}
			errors.Add(key, err.Error())
		}
	}

	for i := range info.fields {
		fi := &info.fields[i]

		// Get the field value using the cached index
		field := val.Field(fi.index)

		// Handle embedded structs, including pointer embeds, by validating
		// their fields in the parent's namespace. A nil pointer embed
		// contributes no fields.
		if fi.isEmbedded {
			if fi.isPtr {
				if field.IsNil() {
					continue
				}
				field = field.Elem()
			}
			v.validateStruct(field, prefix, errors)
			continue
		}

		// Use cached JSON field name
		fieldName := fi.name
		if prefix != "" {
			fieldName = prefix + "." + fieldName
		}

		// Handle pointer fields
		if fi.isPtr {
			if field.IsNil() {
				// Check if this is a required pointer field using cached info
				if fi.hasRequired {
					errors.Add(fieldName, "required")
				}
				continue
			}
			// Dereference and validate the pointed-to value
			field = field.Elem()
		}

		// Validate field if it has rules
		if len(fi.rules) > 0 {
			// For pointer fields, required was already handled above (nil check).
			// Don't re-run required on the dereferenced value.
			skipRequired := fi.isPtr && fi.hasRequired
			v.validateFieldWithInfo(field, fieldName, fi, errors, skipRequired)
		}

		// Recursively validate nested structs
		// Skip zero-value structs when they have no validation rules or have omitempty.
		// If a struct is populated (non-zero), always validate it to check its fields.
		switch {
		case (fi.isStruct || field.Kind() == reflect.Struct) && !fi.isTimeTime:
			isZero := isZeroValue(field)
			hasRules := len(fi.rules) > 0
			if !isZero {
				// Non-zero structs are always validated to check their internal fields
				v.validateStruct(field, fieldName, errors)
			} else if hasRules && !fi.omitempty {
				// Zero-value structs with validation rules (but not omitempty) are validated
				v.validateStruct(field, fieldName, errors)
			}
			// Zero-value structs with omitempty or no rules are skipped
		case fi.isSlice, fi.isArray:
			for j := 0; j < field.Len(); j++ {
				elem := field.Index(j)
				elemName := fmt.Sprintf("%s[%d]", fieldName, j)
				if elem.Kind() == reflect.Struct {
					v.validateStruct(elem, elemName, errors)
				} else if elem.Kind() == reflect.Pointer && !elem.IsNil() && elem.Elem().Kind() == reflect.Struct {
					v.validateStruct(elem.Elem(), elemName, errors)
				}
			}
		case fi.isMap:
			// Recursively validate struct values in maps
			for _, key := range field.MapKeys() {
				elem := field.MapIndex(key)
				elemName := fmt.Sprintf("%s[%v]", fieldName, key)
				if elem.Kind() == reflect.Struct {
					v.validateStruct(elem, elemName, errors)
				} else if elem.Kind() == reflect.Pointer && !elem.IsNil() && elem.Elem().Kind() == reflect.Struct {
					v.validateStruct(elem.Elem(), elemName, errors)
				}
			}
		default:
			// No recursive validation for other kinds
		}
	}
}

// validateFieldWithInfo validates a single field using pre-parsed field info.
// skipRequired is true when the field was originally a pointer and required
// was already handled at the pointer level (nil check); in that case, required
// should not be re-run on the dereferenced value.
func (v *defaultValidator) validateFieldWithInfo(field reflect.Value, fieldName string, fi *validatedFieldInfo, errors ValidationErrors, skipRequired bool) {
	// Check for omitempty first using cached value
	if fi.omitempty && isZeroValue(field) {
		return // Skip all other validators
	}

	// Run validators before each on the field itself
	endIndex := len(fi.rules)
	if fi.eachIndex >= 0 {
		endIndex = fi.eachIndex
	}

	validators := v.validators.Load().(map[string]ValidationFunc)

	for i := 0; i < endIndex; i++ {
		rule := fi.rules[i]
		if rule.Name == "omitempty" {
			continue // Already handled above
		}
		if skipRequired && rule.Name == "required" {
			continue // Already handled at pointer level
		}

		fn, exists := validators[rule.Name]

		if !exists {
			errors.Add(fieldName, fmt.Sprintf("unknown validator: %s", rule.Name))
			continue
		}

		if err := fn(field, rule.Param); err != nil {
			errors.Add(fieldName, err.Error())
		}
	}

	// If each is present, validate each element with remaining validators
	if fi.eachIndex >= 0 && fi.eachIndex < len(fi.rules)-1 {
		elementRules := fi.rules[fi.eachIndex+1:]
		v.validateElements(field, fieldName, elementRules, errors)
	}
}

// validateElements validates each element in a slice/array with the given rules.
func (v *defaultValidator) validateElements(field reflect.Value, fieldName string, rules []validationRule, errors ValidationErrors) {
	validators := v.validators.Load().(map[string]ValidationFunc)

	switch field.Kind() {
	case reflect.Slice, reflect.Array:
		for j := 0; j < field.Len(); j++ {
			elem := field.Index(j)
			elemName := fmt.Sprintf("%s[%d]", fieldName, j)

			// Handle pointer elements
			if elem.Kind() == reflect.Pointer && !elem.IsNil() {
				elem = elem.Elem()
			}

			// For struct elements, validate their fields
			if elem.Kind() == reflect.Struct {
				v.validateStruct(elem, elemName, errors)
			} else {
				// For primitive elements, apply the validation rules
				for _, rule := range rules {
					fn, exists := validators[rule.Name]

					if !exists {
						errors.Add(elemName, fmt.Sprintf("unknown validator: %s", rule.Name))
						continue
					}

					if err := fn(elem, rule.Param); err != nil {
						errors.Add(elemName, err.Error())
					}
				}
			}
		}
	case reflect.Map:
		// For maps, iterate over values
		for _, key := range field.MapKeys() {
			elem := field.MapIndex(key)
			elemName := fmt.Sprintf("%s[%v]", fieldName, key)

			if elem.Kind() == reflect.Struct {
				v.validateStruct(elem, elemName, errors)
			} else {
				for _, rule := range rules {
					fn, exists := validators[rule.Name]

					if !exists {
						errors.Add(elemName, fmt.Sprintf("unknown validator: %s", rule.Name))
						continue
					}

					if err := fn(elem, rule.Param); err != nil {
						errors.Add(elemName, err.Error())
					}
				}
			}
		}
	default:
		// Not a collection type, nothing to validate
	}
}

// validationRule represents a single validation rule parsed from a tag.
type validationRule struct {
	Name  string
	Param string
}

// parseTag parses a validate tag into individual rules.
// Example: "required,min=3,max=10" -> [{required ""} {min "3"} {max "10"}]
func parseTag(tag string) []validationRule {
	var rules []validationRule

	parts := strings.SplitSeq(tag, ",")
	for part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		// Check for parameter (e.g., "min=3")
		if idx := strings.Index(part, "="); idx > 0 {
			rules = append(rules, validationRule{
				Name:  part[:idx],
				Param: part[idx+1:],
			})
		} else {
			rules = append(rules, validationRule{Name: part})
		}
	}

	return rules
}

// Register adds a custom validation function.
func (v *defaultValidator) Register(name string, fn ValidationFunc, opts ...RegisterOption) {
	if fn == nil {
		panic("validator: nil validation function for " + name)
	}

	var cfg registerOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	v.registerMu.Lock()
	defer v.registerMu.Unlock()

	old := v.validators.Load().(map[string]ValidationFunc)
	if _, exists := old[name]; exists && !cfg.override {
		panic(fmt.Sprintf("validator: %q is already registered; use WithOverride to replace it", name))
	}

	newMap := make(map[string]ValidationFunc, len(old)+1)
	maps.Copy(newMap, old)
	newMap[name] = fn
	v.validators.Store(newMap)
}

// isZeroValue checks if a value is its zero value.
func isZeroValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.String:
		return v.String() == ""
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Slice, reflect.Map, reflect.Array:
		return v.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return v.IsNil()
	case reflect.Struct:
		// Check if struct is zero by comparing with a new instance
		return reflect.DeepEqual(v.Interface(), reflect.Zero(v.Type()).Interface())
	default:
		return false
	}
}

// getJSONFieldName returns the json tag name if available, otherwise the struct field name.
// It handles json tags with options like `json:"name,omitempty"` by stripping the options.
func getJSONFieldName(field reflect.StructField) string {
	jsonTag := field.Tag.Get("json")
	if jsonTag == "" || jsonTag == "-" {
		return field.Name
	}

	// Handle json tags with options (e.g., "name,omitempty")
	if idx := strings.Index(jsonTag, ","); idx >= 0 {
		jsonTag = jsonTag[:idx]
	}

	// If the json tag is empty after stripping options, use field name
	if jsonTag == "" {
		return field.Name
	}

	return jsonTag
}
