package openapi

import (
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// validationRule is a single rule parsed from a validate tag.
type validationRule struct {
	name  string
	param string
}

// parseValidateTag mirrors the zerohttp validator's tag parsing: rules are
// comma-separated and parameters use name=value.
func parseValidateTag(tag string) []validationRule {
	var rules []validationRule
	for part := range strings.SplitSeq(tag, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if idx := strings.Index(part, "="); idx > 0 {
			rules = append(rules, validationRule{name: part[:idx], param: part[idx+1:]})
		} else {
			rules = append(rules, validationRule{name: part})
		}
	}
	return rules
}

// validationHas reports whether the tag contains the named rule.
func validationHas(tag, name string) bool {
	for _, rule := range parseValidateTag(tag) {
		if rule.name == name {
			return true
		}
	}
	return false
}

// applyValidation maps validate tags to JSON Schema constraints. Rules without
// a direct schema equivalent are ignored. The each rule redirects subsequent
// rules to the element schema of a slice, array, or map. Rules are applied in
// tag order, so a later rule overwrites the constraint set by an earlier rule
// for the same keyword (min=3,min=5 produces minLength 5).
func applyValidation(schema *Schema, t reflect.Type, tag string) {
	if tag == "" {
		return
	}

	target := schema
	targetType := t
	for _, rule := range parseValidateTag(tag) {
		if rule.name == "each" {
			target = schema.eachTarget()
			targetType = elementType(t)
			continue
		}
		applyRule(target, targetType, rule)
	}
}

// eachTarget returns the schema that each applies to.
func (s *Schema) eachTarget() *Schema {
	if s.Items != nil {
		return s.Items
	}
	if s.AdditionalProperties != nil {
		return s.AdditionalProperties
	}
	return s
}

// elementType returns the element type of a slice, array, or map after
// dereferencing pointers. Other types are returned unchanged.
func elementType(t reflect.Type) reflect.Type {
	t = derefType(t)
	switch t.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return t.Elem()
	default:
		return t
	}
}

func derefType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

type boundKind int

const (
	boundMin boundKind = iota
	boundMax
)

func applyRule(schema *Schema, t reflect.Type, rule validationRule) {
	switch rule.name {
	case "min":
		applyBound(schema, t, rule.param, boundMin)
	case "max":
		applyBound(schema, t, rule.param, boundMax)
	case "len":
		applyBound(schema, t, rule.param, boundMin)
		applyBound(schema, t, rule.param, boundMax)
	case "gt":
		if numericKind(t) {
			if f, ok := parseFloat(rule.param); ok {
				schema.ExclusiveMinimum = &f
			}
		}
	case "gte":
		if numericKind(t) {
			if f, ok := parseFloat(rule.param); ok {
				schema.Minimum = &f
			}
		}
	case "lt":
		if numericKind(t) {
			if f, ok := parseFloat(rule.param); ok {
				schema.ExclusiveMaximum = &f
			}
		}
	case "lte":
		if numericKind(t) {
			if f, ok := parseFloat(rule.param); ok {
				schema.Maximum = &f
			}
		}
	case "oneof":
		if values := parseValues(t, rule.param); len(values) > 0 {
			schema.Enum = values
		}
	case "eq":
		if values := parseValues(t, rule.param); len(values) == 1 {
			schema.Const = values[0]
		}
	case "ne":
		if values := parseValues(t, rule.param); len(values) == 1 {
			schema.Not = &Schema{Const: values[0]}
		}
	case "email":
		schema.Format = "email"
	case "uuid":
		schema.Format = "uuid"
	case "datetime":
		schema.Format = "date-time"
	case "uri", "url":
		schema.Format = "uri"
	case "hostname":
		schema.Format = "hostname"
	case "ip":
		schema.Format = "ip"
	case "ipv4":
		schema.Format = "ipv4"
	case "ipv6":
		schema.Format = "ipv6"
	case "semver":
		schema.Format = "semver"
	case "jwt":
		schema.Format = "jwt"
	case "base64":
		schema.ContentEncoding = "base64"
	case "json":
		schema.ContentMediaType = httpx.MIMEApplicationJSON
	case "unique":
		schema.UniqueItems = true
	case "startswith":
		if rule.param != "" {
			schema.Pattern = "^" + regexp.QuoteMeta(rule.param)
		}
	case "endswith":
		if rule.param != "" {
			schema.Pattern = regexp.QuoteMeta(rule.param) + "$"
		}
	case "contains":
		if rule.param != "" {
			schema.Pattern = regexp.QuoteMeta(rule.param)
		}
	case "hexcolor":
		// The validator accepts #RGB, #RGBA, #RRGGBB, and #RRGGBBAA.
		schema.Pattern = `^#([0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`
	case "e164":
		schema.Pattern = `^\+[1-9]\d{1,14}$`
	}
}

func applyBound(schema *Schema, t reflect.Type, param string, which boundKind) {
	switch derefType(t).Kind() {
	case reflect.String:
		n, ok := parseInt(param)
		if !ok {
			return
		}
		if which == boundMin {
			schema.MinLength = &n
		} else {
			schema.MaxLength = &n
		}
	case reflect.Slice, reflect.Array:
		n, ok := parseInt(param)
		if !ok {
			return
		}
		if which == boundMin {
			schema.MinItems = &n
		} else {
			schema.MaxItems = &n
		}
	case reflect.Map:
		n, ok := parseInt(param)
		if !ok {
			return
		}
		if which == boundMin {
			schema.MinProperties = &n
		} else {
			schema.MaxProperties = &n
		}
	default:
		if !numericKind(t) {
			return
		}
		f, ok := parseFloat(param)
		if !ok {
			return
		}
		if which == boundMin {
			schema.Minimum = &f
		} else {
			schema.Maximum = &f
		}
	}
}

func parseInt(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// parseValues parses space-separated oneof/eq/ne values into Go values that
// match the field type.
func parseValues(t reflect.Type, param string) []any {
	fields := strings.Fields(param)
	values := make([]any, 0, len(fields))
	t = derefType(t)

	for _, field := range fields {
		switch t.Kind() {
		case reflect.String:
			values = append(values, field)
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			if n, err := strconv.ParseInt(field, 10, 64); err == nil {
				values = append(values, n)
			}
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			if n, err := strconv.ParseUint(field, 10, 64); err == nil {
				values = append(values, n)
			}
		case reflect.Bool:
			if b, err := strconv.ParseBool(field); err == nil {
				values = append(values, b)
			}
		case reflect.Float32, reflect.Float64:
			if f, err := strconv.ParseFloat(field, 64); err == nil {
				values = append(values, f)
			}
		default:
			values = append(values, field)
		}
	}

	return values
}

func numericKind(t reflect.Type) bool {
	switch derefType(t).Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return true
	default:
		return false
	}
}

func parseFloat(s string) (float64, bool) {
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}
