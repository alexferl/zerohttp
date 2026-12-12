package bind

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"go.zerohttp.dev/zerohttp/v2/internal/naming"
)

var (
	fileHeaderType      = reflect.TypeFor[FileHeader]()
	fileHeaderPtrType   = reflect.TypeFor[*FileHeader]()
	fileHeaderSliceType = reflect.TypeFor[[]*FileHeader]()
)

// bindableField represents a field that can be bound from form/query values.
type bindableField struct {
	Path []int // index sequence for reflect.Value.FieldByIndex
	Name string
	Tag  string
	// Tagged reports whether Tag came from an explicit struct tag rather than
	// the snake_case fallback for the field name.
	Tagged bool
}

// fileBindableField represents a field that can be bound from multipart file uploads.
type fileBindableField struct {
	Path    []int
	Tag     string
	IsSlice bool // true for []*FileHeader, false for *FileHeader
}

// typeInfo stores cached reflection information for a struct type.
// All bindable fields are pre-computed during analysis to avoid lazy writes.
type typeInfo struct {
	typ reflect.Type
	// Pre-computed bindable fields. Populated once during analyzeType and
	// read-only after that.
	formBindableFields  []bindableField
	queryBindableFields []bindableField
	pathBindableFields  []bindableField
	FileBindableFields  []fileBindableField
}

// typeRegistry caches reflection information for struct types using sync.Map.
// This avoids repeated reflection overhead during request binding.
type typeRegistry struct {
	cache sync.Map // map[reflect.Type]*typeInfo
}

// TypeRegistry is the package-level type registry instance.
var TypeRegistry = &typeRegistry{}

// GetTypeInfo retrieves cached type information for the given type.
// If the type hasn't been analyzed yet, it analyzes and caches it.
func (tr *typeRegistry) GetTypeInfo(t reflect.Type) (*typeInfo, error) {
	// Fast path: sync.Map Load
	if info, ok := tr.cache.Load(t); ok {
		return info.(*typeInfo), nil
	}

	// Slow path: create type info
	info, err := tr.analyzeType(t)
	if err != nil {
		return nil, err
	}

	// Store in cache (if another goroutine stored first, use that)
	if existing, loaded := tr.cache.LoadOrStore(t, info); loaded {
		return existing.(*typeInfo), nil
	}
	return info, nil
}

// analyzeType analyzes a struct type and extracts all field information.
// All bindable field slices are pre-computed here to avoid data races.
func (tr *typeRegistry) analyzeType(t reflect.Type) (*typeInfo, error) {
	info := &typeInfo{
		typ: t,
	}

	var err error
	info.formBindableFields, err = computeValueFields(t, "form")
	if err != nil {
		return nil, err
	}
	info.queryBindableFields, err = computeValueFields(t, "query")
	if err != nil {
		return nil, err
	}
	info.pathBindableFields, err = computeValueFields(t, "path")
	if err != nil {
		return nil, err
	}
	info.FileBindableFields, err = computeFileFields(t)
	if err != nil {
		return nil, err
	}

	return info, nil
}

// GetBindableFields returns all bindable fields for a given tag name.
// Uses pre-computed slices - no lazy initialization.
func (ti *typeInfo) GetBindableFields(tagName string) []bindableField {
	switch tagName {
	case "form":
		return ti.formBindableFields
	case "query":
		return ti.queryBindableFields
	case "path":
		return ti.pathBindableFields
	default:
		// Fallback for unknown tags - compute on the fly. The type was
		// already validated by analyzeType, so an error cannot occur here.
		fields, _ := computeValueFields(ti.typ, tagName)
		return fields
	}
}

// GetTaggedBindableFields returns the bindable fields that have an explicit
// tag for the namespace, excluding fields matched only by the snake_case
// fallback. The returned slice is a copy and may be modified by the caller.
func (ti *typeInfo) GetTaggedBindableFields(tagName string) []bindableField {
	return slices.DeleteFunc(slices.Clone(ti.GetBindableFields(tagName)),
		func(bf bindableField) bool { return !bf.Tagged })
}

type fieldClass int

const (
	valueFields fieldClass = iota
	fileFields
)

// fieldCandidate is a field found during the embedding-aware traversal.
type fieldCandidate struct {
	path    []int
	name    string
	tag     string
	tagged  bool
	isSlice bool
}

// computeValueFields computes value-bindable fields for a tag name.
func computeValueFields(t reflect.Type, tagName string) ([]bindableField, error) {
	candidates, err := collectCandidates(t, tagName, valueFields)
	if err != nil {
		return nil, err
	}
	candidates = resolveCandidates(candidates)

	fields := make([]bindableField, len(candidates))
	for i, c := range candidates {
		fields[i] = bindableField{
			Path:   c.path,
			Name:   c.name,
			Tag:    c.tag,
			Tagged: c.tagged,
		}
	}
	return fields, nil
}

// computeFileFields computes file-bindable fields from the form tag namespace.
func computeFileFields(t reflect.Type) ([]fileBindableField, error) {
	candidates, err := collectCandidates(t, "form", fileFields)
	if err != nil {
		return nil, err
	}
	candidates = resolveCandidates(candidates)

	fields := make([]fileBindableField, len(candidates))
	for i, c := range candidates {
		fields[i] = fileBindableField{
			Path:    c.path,
			Tag:     c.tag,
			IsSlice: c.isSlice,
		}
	}
	return fields, nil
}

// collectCandidates walks a struct type breadth-first, following the field
// selection rules of encoding/json:
//
//   - Anonymous struct and pointer-to-struct fields are flattened unless the
//     tag gives them a name.
//   - Unexported non-anonymous fields are skipped.
//   - Unexported anonymous structs are traversed because they may contain
//     exported fields.
//   - Name conflicts are resolved by depth first, then by an explicit tag,
//     matching encoding/json's dominance rules.
//
// The traversal is breadth-first so that shallower fields dominate deeper
// ones regardless of declaration order, and a visited set prevents cycles
// such as an anonymous self-embedding pointer.
func collectCandidates(root reflect.Type, tagName string, class fieldClass) ([]fieldCandidate, error) {
	type queued struct {
		typ  reflect.Type
		path []int
	}

	var current []queued
	next := []queued{{typ: root}}
	var count, nextCount map[reflect.Type]int
	visited := make(map[reflect.Type]bool)
	var candidates []fieldCandidate

	for len(next) > 0 {
		current, next = next, current[:0]
		count, nextCount = nextCount, map[reflect.Type]int{}

		for _, q := range current {
			if visited[q.typ] {
				continue
			}
			visited[q.typ] = true

			for i := range q.typ.NumField() {
				sf := q.typ.Field(i)
				if sf.Anonymous {
					t := sf.Type
					if t.Kind() == reflect.Pointer {
						t = t.Elem()
					}
					if !sf.IsExported() && t.Kind() != reflect.Struct {
						// Ignore embedded fields of unexported non-struct types.
						continue
					}
					// Unexported embedded structs may contain exported fields.
				} else if !sf.IsExported() {
					continue
				}

				tag := sf.Tag.Get(tagName)
				if tag == "-" {
					// A field excluded from this namespace does not have to
					// satisfy its type rules, so a value FileHeader that is
					// only ignored by multipart binding is not an error.
					continue
				}

				if sf.Type == fileHeaderType {
					return nil, fmt.Errorf("field %s: FileHeader must be a pointer (*FileHeader)", sf.Name)
				}
				name, _ := parseTag(tag)
				path := appendPath(q.path, i)

				fieldType := sf.Type
				if fieldType.Name() == "" && fieldType.Kind() == reflect.Pointer {
					fieldType = fieldType.Elem()
				}

				if sf.Anonymous && name == "" && fieldType.Kind() == reflect.Struct {
					// Record a new anonymous struct to explore at the next level.
					nextCount[fieldType]++
					if nextCount[fieldType] == 1 {
						next = append(next, queued{typ: fieldType, path: path})
					}
					continue
				}

				// Named or non-anonymous fields are candidates. Struct values
				// cannot be bound from string values; a tag on an anonymous
				// struct names it instead of flattening it, matching
				// encoding/json.
				if isFileFieldType(sf.Type) {
					if class != fileFields {
						continue
					}
				} else {
					if class == fileFields {
						continue
					}
					if isStructOrPointerToStruct(sf.Type) {
						continue
					}
				}

				tagged := name != ""
				if name == "" {
					name = naming.SnakeCase(sf.Name)
				}

				candidates = append(candidates, fieldCandidate{
					path:    path,
					name:    sf.Name,
					tag:     name,
					tagged:  tagged,
					isSlice: sf.Type == fileHeaderSliceType,
				})
				// If the same embedded type appeared more than once at
				// this level, record the field twice so the dominance
				// rules see a conflict, matching encoding/json.
				if count[q.typ] > 1 {
					candidates = append(candidates, candidates[len(candidates)-1])
				}
			}
		}
	}

	return candidates, nil
}

// resolveCandidates applies encoding/json's dominance rules to fields that
// share a tag name. A shallower field wins. At the same depth, a field with
// an explicit tag wins over a defaulted name. Two fields at the same depth
// with the same precedence cancel each other out and are dropped.
func resolveCandidates(candidates []fieldCandidate) []fieldCandidate {
	slices.SortFunc(candidates, func(a, b fieldCandidate) int {
		if c := strings.Compare(a.tag, b.tag); c != 0 {
			return c
		}
		if c := cmp.Compare(len(a.path), len(b.path)); c != 0 {
			return c
		}
		if a.tagged != b.tagged {
			if a.tagged {
				return -1
			}
			return 1
		}
		return slices.Compare(a.path, b.path)
	})

	resolved := candidates[:0]
	for i := 0; i < len(candidates); {
		j := i + 1
		for j < len(candidates) && candidates[j].tag == candidates[i].tag {
			j++
		}
		group := candidates[i:j]
		switch {
		case len(group) == 1:
			resolved = append(resolved, group[0])
		case len(group[0].path) != len(group[1].path) || group[0].tagged != group[1].tagged:
			resolved = append(resolved, group[0])
			// Otherwise the fields are ambiguous and all are dropped.
		}
		i = j
	}

	slices.SortFunc(resolved, func(a, b fieldCandidate) int {
		return slices.Compare(a.path, b.path)
	})
	return resolved
}

// parseTag splits a struct tag into its name and options.
func parseTag(tag string) (name, opts string) {
	if before, after, ok := strings.Cut(tag, ","); ok {
		return before, after
	}
	return tag, ""
}

// appendPath returns a new path with idx appended. Paths are never mutated in
// place, so cached field information cannot be changed by a later traversal.
func appendPath(path []int, idx int) []int {
	next := make([]int, len(path)+1)
	copy(next, path)
	next[len(path)] = idx
	return next
}

// isFileFieldType reports whether t is a supported multipart file field type.
func isFileFieldType(t reflect.Type) bool {
	return t == fileHeaderPtrType || t == fileHeaderSliceType
}

// isStructOrPointerToStruct reports whether t is a struct or a pointer to one.
func isStructOrPointerToStruct(t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		return t.Elem().Kind() == reflect.Struct
	}
	return t.Kind() == reflect.Struct
}
