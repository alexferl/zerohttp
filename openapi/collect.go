package openapi

import (
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	zh "github.com/alexferl/zerohttp"
)

// Config configures [Collect].
type Config struct {
	Info         Info
	Servers      []Server
	Tags         []Tag
	ExternalDocs *ExternalDocumentation

	// Security declares security schemes and the middleware that implements
	// each one. Collect adds the schemes to the document and marks operations
	// whose routes use the middleware as requiring them.
	Security []Security
}

// Collect builds an OpenAPI document from the typed handlers registered on r.
// Routes registered with a plain http.Handler are ignored.
//
// Example:
//
//	doc, err := openapi.Collect(app, openapi.Config{
//	    Info: openapi.Info{Title: "Users API", Version: "1.0.0"},
//	})
//	if err != nil {
//	    return err
//	}
//	app.GET("/openapi.json", doc.Handler())
func Collect(r zh.Router, cfg Config) (*Document, error) {
	doc := New(cfg.Info)
	doc.Servers = cfg.Servers
	doc.Tags = cfg.Tags
	doc.ExternalDocs = cfg.ExternalDocs

	b := &builder{set: NewSchemaSet()}
	security := newSecurityIndex(cfg.Security)

	if len(cfg.Security) > 0 {
		doc.Components.SecuritySchemes = make(map[string]*SecurityScheme, len(cfg.Security))
		for _, s := range cfg.Security {
			scheme := s.Scheme
			doc.Components.SecuritySchemes[s.Name] = &scheme
		}
	}

	for _, route := range r.Routes() {
		handler, ok := r.RouteHandler(route.Method, route.Pattern)
		if !ok {
			continue
		}
		provider, ok := handler.(operationProvider)
		if !ok {
			continue
		}
		info := provider.openAPIOperation()

		path := pathTemplate(route.Pattern)
		item := doc.Paths[path]
		if item == nil {
			item = &PathItem{}
			doc.Paths[path] = item
		}

		op, err := b.operation(info, route.Method, route.Pattern)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", route.Method, route.Pattern, err)
		}
		op.Security = security.requirements(
			info.Endpoint.Security,
			r.RouteMiddleware(route.Method, route.Pattern),
			route.Pattern,
		)
		setPathOperation(item, route.Method, op)
	}

	if schemas := b.set.Schemas(); len(schemas) > 0 {
		doc.Components.Schemas = schemas
	}
	return doc, nil
}

type builder struct {
	set     *SchemaSet
	problem bool
}

func (b *builder) operation(info operationInfo, method, pattern string) (*Operation, error) {
	op := &Operation{
		OperationID: info.Endpoint.OperationID,
		Summary:     info.Endpoint.Summary,
		Description: info.Endpoint.Description,
		Tags:        info.Endpoint.Tags,
		Deprecated:  info.Endpoint.Deprecated,
	}

	params, err := b.parameters(info.Req, pattern)
	if err != nil {
		return nil, err
	}
	op.Parameters = params

	if hasRequestBody(method, info.Req) {
		schema, err := b.set.Schema(info.Req)
		if err != nil {
			return nil, err
		}
		op.RequestBody = &RequestBody{
			Required: true,
			Content: map[string]*MediaType{
				"application/json": {Schema: schema},
			},
		}
	}

	status := info.Endpoint.Status
	if info.Resp == noContentType {
		status = http.StatusNoContent
	}
	if status == 0 {
		status = http.StatusOK
	}

	responses := Responses{}
	success := &Response{Description: statusText(status)}
	if status != http.StatusNoContent {
		schema, err := b.set.Schema(info.Resp)
		if err != nil {
			return nil, err
		}
		success.Content = map[string]*MediaType{
			"application/json": {Schema: schema},
		}
	}
	responses[strconv.Itoa(status)] = success

	for _, code := range []int{
		http.StatusBadRequest,
		http.StatusUnprocessableEntity,
		http.StatusInternalServerError,
	} {
		if code == status {
			continue
		}
		responses[strconv.Itoa(code)] = &Response{
			Description: statusText(code),
			Content: map[string]*MediaType{
				"application/problem+json": {Schema: b.problemRef()},
			},
		}
	}
	op.Responses = responses

	return op, nil
}

// problemRef registers the shared Problem Details schema and returns a
// reference to it.
func (b *builder) problemRef() *Schema {
	if !b.problem {
		b.set.AddComponent("ProblemDetail", problemDetailSchema())
		b.problem = true
	}
	return &Schema{Ref: Ref("ProblemDetail")}
}

func problemDetailSchema() *Schema {
	return &Schema{
		Type: Type{TypeObject},
		Properties: map[string]*Schema{
			"type":     {Type: Type{TypeString}, Format: "uri"},
			"title":    {Type: Type{TypeString}},
			"status":   {Type: Type{TypeInteger}, Format: "int32"},
			"detail":   {Type: Type{TypeString}},
			"instance": {Type: Type{TypeString}, Format: "uri"},
		},
	}
}

func statusText(code int) string {
	if text := http.StatusText(code); text != "" {
		return text
	}
	return "Response"
}

type requestField struct {
	name     string
	typ      reflect.Type
	validate string
	pathTag  string
	queryTag string
}

func (b *builder) parameters(reqType reflect.Type, pattern string) ([]*Parameter, error) {
	fields := requestFields(reqType)

	byPath := make(map[string]requestField)
	bySnake := make(map[string]requestField)
	var queryFields []requestField
	for _, field := range fields {
		if field.pathTag != "" {
			byPath[field.pathTag] = field
		}
		bySnake[snakeCase(field.name)] = field
		if field.queryTag != "" {
			queryFields = append(queryFields, field)
		}
	}

	var params []*Parameter
	seen := make(map[string]bool)

	for _, name := range pathParams(pattern) {
		param := &Parameter{Name: name, In: "path", Required: true}

		field, ok := byPath[name]
		if !ok {
			field, ok = bySnake[name]
		}
		if ok {
			schema, err := b.fieldSchema(field)
			if err != nil {
				return nil, err
			}
			param.Schema = schema
		} else {
			param.Schema = &Schema{Type: Type{TypeString}}
		}

		params = append(params, param)
		seen[name] = true
	}

	for _, field := range queryFields {
		if seen[field.queryTag] {
			continue
		}
		param := &Parameter{
			Name:     field.queryTag,
			In:       "query",
			Required: validationHas(field.validate, "required"),
		}
		schema, err := b.fieldSchema(field)
		if err != nil {
			return nil, err
		}
		param.Schema = schema

		params = append(params, param)
		seen[field.queryTag] = true
	}

	return params, nil
}

func (b *builder) fieldSchema(field requestField) (*Schema, error) {
	schema, err := b.set.Schema(field.typ)
	if err != nil {
		return nil, err
	}
	applyValidation(schema, field.typ, field.validate)
	return schema, nil
}

// requestFields flattens the fields of a request struct, including embedded
// structs, in declaration order.
func requestFields(t reflect.Type) []requestField {
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}

	var fields []requestField
	visited := map[reflect.Type]bool{t: true}

	var walk func(reflect.Type)
	walk = func(rt reflect.Type) {
		for field := range rt.Fields() {
			ft := field.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if field.Anonymous && ft.Kind() == reflect.Struct {
				if !visited[ft] {
					visited[ft] = true
					walk(ft)
				}
				continue
			}
			if field.PkgPath != "" {
				continue
			}

			fields = append(fields, requestField{
				name:     field.Name,
				typ:      field.Type,
				validate: field.Tag.Get("validate"),
				pathTag:  tagName(field.Tag.Get("path")),
				queryTag: tagName(field.Tag.Get("query")),
			})
		}
	}
	walk(t)

	return fields
}

// tagName returns the name part of a struct tag, or "" when the tag is absent
// or explicitly skipped.
func tagName(tag string) string {
	if tag == "" {
		return ""
	}
	if idx := strings.Index(tag, ","); idx >= 0 {
		tag = tag[:idx]
	}
	if tag == "-" {
		return ""
	}
	return tag
}

// pathTemplate converts a zerohttp route pattern into an OpenAPI path
// template. The trailing wildcard is not part of OpenAPI, so {name...}
// becomes {name}.
func pathTemplate(pattern string) string {
	pattern = strings.ReplaceAll(pattern, "...}", "}")
	if pattern == "/{$}" {
		return "/"
	}
	return pattern
}

// pathParams returns the parameter names in a route pattern, in order.
func pathParams(pattern string) []string {
	var params []string
	for segment := range strings.SplitSeq(pattern, "/") {
		if !strings.HasPrefix(segment, "{") || !strings.HasSuffix(segment, "}") {
			continue
		}
		name := strings.TrimSuffix(segment[1:len(segment)-1], "...")
		if name == "" || name == "$" {
			continue
		}
		params = append(params, name)
	}
	return params
}

func setPathOperation(item *PathItem, method string, op *Operation) {
	switch method {
	case http.MethodGet:
		item.Get = op
	case http.MethodPut:
		item.Put = op
	case http.MethodPost:
		item.Post = op
	case http.MethodDelete:
		item.Delete = op
	case http.MethodOptions:
		item.Options = op
	case http.MethodHead:
		item.Head = op
	case http.MethodPatch:
		item.Patch = op
	case http.MethodTrace:
		item.Trace = op
	}
}

// snakeCase mirrors the binder's default field name conversion.
func snakeCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}
