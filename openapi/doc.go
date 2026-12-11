// Package openapi generates OpenAPI 3.1 documents from zerohttp routes and
// typed handlers.
//
// JSON only: there is no UI and no YAML output. Serve the generated document
// with [Document.Handler] and point whatever client you prefer at it.
//
// # Typed Handlers
//
// [Handler] registers an endpoint whose request and response types are used
// to build the operation:
//
//	app.POST("/users", openapi.Handler[CreateUserRequest, User](
//	    openapi.Endpoint{Summary: "Create a user", Status: http.StatusCreated},
//	    func(w http.ResponseWriter, r *http.Request, req *CreateUserRequest) (*User, error) {
//	        return createUser(req)
//	    },
//	))
//
// The handler binds path parameters (path tags), query parameters (query
// tags), and a JSON request body (json tags), validates the request, and
// renders the response. Use [NoBody] and [NoContent] when either side has no
// payload.
//
// Endpoint.Status must be zero (200, or 204 for [NoContent]) or a final HTTP
// status code between 200 and 599. [Handler] panics on anything else. Statuses
// that cannot carry a body (204, 205, and 304) produce a response without
// content, both at runtime and in the generated document.
//
// [Collect] walks the registered routes and builds the document:
//
//	doc, err := openapi.Collect(app, openapi.Config{
//	    Info: openapi.Info{Title: "Users API", Version: "1.0.0"},
//	})
//	if err != nil {
//	    return err
//	}
//	app.GET("/openapi.json", doc.Handler())
//
// Routes registered with a plain http.Handler are ignored. Middleware applied
// by manually wrapping a typed handler also hides it unless the wrapping is
// done with [Wrap]; Collect additionally follows handlers that implement
// Unwrap() http.Handler.
//
// # Security
//
// Declare security schemes together with the middleware that implements them.
// Collect infers which operations require a scheme from each route's
// middleware chain:
//
//	auth := jwtauth.New(jwtauth.Config{...})
//	app.Use(auth)
//
//	doc, err := openapi.Collect(app, openapi.Config{
//	    Info: openapi.Info{Title: "Users API", Version: "1.0.0"},
//	    Security: []openapi.Security{
//	        openapi.HTTPBearer("bearerAuth", auth),
//	    },
//	})
//
// Matching compares middleware constructors (code pointers), so wrapping a
// middleware hides it from inference. Middleware added with app.Pre and route
// middleware are part of every route's reported chain and are inferred
// normally. Middleware applied by manually wrapping the server or router in
// your own handler is not visible; set Endpoint.Security for operations
// protected that way.
//
// Because matching uses the constructor, separate middleware values from the
// same constructor are indistinguishable. If they protect different routes
// (for example separate admin and user jwtauth configurations), attach path
// filters to their schemes or set Endpoint.Security explicitly.
//
// If a middleware skips some routes, attach a path filter so those operations
// are not marked as secured. jwtauth.Config.AppliesTo implements the check for
// IncludedPaths and ExcludedPaths:
//
//	openapi.APIKey("cookieAuth", auth, "cookie", "access_token").
//	    WithPathFilter(jwtCfg.AppliesTo)
//
// Path filters receive the registered route pattern, which may contain
// parameters or wildcards, not a concrete request path. Prefix filters that
// cross a parameter need to account for the pattern.
//
// Multiple schemes may use the same middleware; each is inferred as an
// alternative security requirement.
//
// Endpoint.Security names and inferred scheme names must be declared in
// Config.Security. Collect returns an error when an operation references an
// undeclared scheme, and when a scheme name is empty or declared twice. A
// declared scheme with a nil Middleware is emitted in the document but is
// never inferred.
//
// # Document
//
// Build a document directly when you need full control:
//
//	set := openapi.NewSchemaSet()
//	schema, err := set.Schema(reflect.TypeOf(CreateUserRequest{}))
//	if err != nil {
//	    return err
//	}
//
//	doc := openapi.New(openapi.Info{
//	    Title:   "Users API",
//	    Version: "1.0.0",
//	})
//	doc.Paths["/users"] = &openapi.PathItem{
//	    Post: &openapi.Operation{
//	        Summary: "Create a user",
//	        RequestBody: &openapi.RequestBody{
//	            Required: true,
//	            Content: map[string]*openapi.MediaType{
//	                "application/json": {Schema: schema},
//	            },
//	        },
//	        Responses: openapi.Responses{
//	            "201": {Description: "Created"},
//	        },
//	    },
//	}
//	doc.Components.Schemas = set.Schemas()
//
//	app.GET("/openapi.json", doc.Handler())
//
// # Schemas
//
// [SchemaSet] converts Go types into JSON Schema 2020-12 schemas. Named
// struct types are registered as components and referenced with $ref, so
// recursive types work. Anonymous structs are inlined. Component names depend
// only on the Go types, not on the order they are registered: a name collision
// renames both participants with package-qualified names, or with a stable
// hash suffix when two packages share a name.
//
// Struct fields are mapped using their json tags. Validation constraints from
// validate tags are reflected in the schema where a direct JSON Schema
// equivalent exists (min, max, len, gt, gte, lt, lte, oneof, eq, ne, required,
// unique, and several format validators). Custom validators are ignored.
//
// A few common types are special-cased: time.Time is a date-time string,
// time.Duration is an integer, []byte is a base64 string, json.RawMessage is
// unconstrained, net.IP is an IP string, and url.URL is a URI string.
//
// Types that implement json.Marshaler are unconstrained because their JSON
// shape is not visible to reflection. Types that implement
// encoding.TextMarshaler are strings. Nil slices, maps, and pointers encode as
// JSON null, so their schemas allow null as well.
package openapi

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// Version is the OpenAPI version emitted by [New].
const Version = "3.1.0"

// Document is an OpenAPI 3.1 document.
type Document struct {
	OpenAPI           string                 `json:"openapi"`
	Info              Info                   `json:"info"`
	JSONSchemaDialect string                 `json:"jsonSchemaDialect,omitempty"`
	Servers           []Server               `json:"servers,omitempty"`
	Paths             Paths                  `json:"paths"`
	Webhooks          map[string]*PathItem   `json:"webhooks,omitempty"`
	Components        Components             `json:"components,omitzero"`
	Security          []SecurityRequirement  `json:"security,omitempty"`
	Tags              []Tag                  `json:"tags,omitempty"`
	ExternalDocs      *ExternalDocumentation `json:"externalDocs,omitempty"`
}

// New returns a document with the given info and an empty paths object.
func New(info Info) *Document {
	return &Document{
		OpenAPI: Version,
		Info:    info,
		Paths:   Paths{},
	}
}

// JSON encodes the document as JSON.
func (d *Document) JSON() ([]byte, error) {
	return json.Marshal(d)
}

// Handler returns an http.Handler that serves the document as JSON with the
// application/openapi+json content type. The document is encoded once when
// Handler is called; later changes to the Document are not reflected.
func (d *Document) Handler() http.Handler {
	data, err := d.JSON()
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "failed to encode OpenAPI document", http.StatusInternalServerError)
		})
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/openapi+json; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	})
}

// Info describes the API.
type Info struct {
	Title          string   `json:"title"`
	Summary        string   `json:"summary,omitempty"`
	Description    string   `json:"description,omitempty"`
	TermsOfService string   `json:"termsOfService,omitempty"`
	Contact        *Contact `json:"contact,omitempty"`
	License        *License `json:"license,omitempty"`
	Version        string   `json:"version"`
}

// Contact is contact information for the API.
type Contact struct {
	Name  string `json:"name,omitempty"`
	URL   string `json:"url,omitempty"`
	Email string `json:"email,omitempty"`
}

// License is license information for the API.
type License struct {
	Name       string `json:"name"`
	Identifier string `json:"identifier,omitempty"`
	URL        string `json:"url,omitempty"`
}

// Server is a server that hosts the API.
type Server struct {
	URL         string                     `json:"url"`
	Description string                     `json:"description,omitempty"`
	Variables   map[string]*ServerVariable `json:"variables,omitempty"`
}

// ServerVariable is a server URL variable.
type ServerVariable struct {
	Enum        []string `json:"enum,omitempty"`
	Default     string   `json:"default"`
	Description string   `json:"description,omitempty"`
}

// Tag is a tag used to group operations.
type Tag struct {
	Name         string                 `json:"name"`
	Description  string                 `json:"description,omitempty"`
	ExternalDocs *ExternalDocumentation `json:"externalDocs,omitempty"`
}

// ExternalDocumentation points to external documentation.
type ExternalDocumentation struct {
	Description string `json:"description,omitempty"`
	URL         string `json:"url"`
}

// Paths maps path templates to path items.
type Paths map[string]*PathItem

// MarshalJSON ensures an empty paths object is encoded as {} rather than null.
func (p Paths) MarshalJSON() ([]byte, error) {
	if p == nil {
		return []byte("{}"), nil
	}
	type paths Paths
	return json.Marshal(paths(p))
}

// PathItem describes the operations available on a single path.
type PathItem struct {
	Ref         string       `json:"$ref,omitempty"`
	Summary     string       `json:"summary,omitempty"`
	Description string       `json:"description,omitempty"`
	Get         *Operation   `json:"get,omitempty"`
	Put         *Operation   `json:"put,omitempty"`
	Post        *Operation   `json:"post,omitempty"`
	Delete      *Operation   `json:"delete,omitempty"`
	Options     *Operation   `json:"options,omitempty"`
	Head        *Operation   `json:"head,omitempty"`
	Patch       *Operation   `json:"patch,omitempty"`
	Trace       *Operation   `json:"trace,omitempty"`
	Servers     []Server     `json:"servers,omitempty"`
	Parameters  []*Parameter `json:"parameters,omitempty"`
}

// Operation describes a single API operation on a path.
type Operation struct {
	Tags         []string               `json:"tags,omitempty"`
	Summary      string                 `json:"summary,omitempty"`
	Description  string                 `json:"description,omitempty"`
	ExternalDocs *ExternalDocumentation `json:"externalDocs,omitempty"`
	OperationID  string                 `json:"operationId,omitempty"`
	Parameters   []*Parameter           `json:"parameters,omitempty"`
	RequestBody  *RequestBody           `json:"requestBody,omitempty"`
	Responses    Responses              `json:"responses"`
	Deprecated   bool                   `json:"deprecated,omitempty"`
	Security     []SecurityRequirement  `json:"security,omitempty"`
	Servers      []Server               `json:"servers,omitempty"`
}

// Responses maps HTTP status codes to responses. The key "default" is
// allowed.
type Responses map[string]*Response

// Parameter describes a single operation parameter.
type Parameter struct {
	Name            string                `json:"name"`
	In              string                `json:"in"`
	Description     string                `json:"description,omitempty"`
	Required        bool                  `json:"required,omitempty"`
	Deprecated      bool                  `json:"deprecated,omitempty"`
	AllowEmptyValue bool                  `json:"allowEmptyValue,omitempty"`
	Style           string                `json:"style,omitempty"`
	Explode         *bool                 `json:"explode,omitempty"`
	AllowReserved   bool                  `json:"allowReserved,omitempty"`
	Schema          *Schema               `json:"schema,omitempty"`
	Example         any                   `json:"example,omitempty"`
	Examples        map[string]*Example   `json:"examples,omitempty"`
	Content         map[string]*MediaType `json:"content,omitempty"`
}

// RequestBody describes a request body.
type RequestBody struct {
	Description string                `json:"description,omitempty"`
	Content     map[string]*MediaType `json:"content"`
	Required    bool                  `json:"required,omitempty"`
}

// MediaType provides schema and examples for a media type.
type MediaType struct {
	Schema   *Schema              `json:"schema,omitempty"`
	Example  any                  `json:"example,omitempty"`
	Examples map[string]*Example  `json:"examples,omitempty"`
	Encoding map[string]*Encoding `json:"encoding,omitempty"`
}

// Encoding describes a single encoding for a media type.
type Encoding struct {
	ContentType   string             `json:"contentType,omitempty"`
	Headers       map[string]*Header `json:"headers,omitempty"`
	Style         string             `json:"style,omitempty"`
	Explode       *bool              `json:"explode,omitempty"`
	AllowReserved bool               `json:"allowReserved,omitempty"`
}

// Response describes a single response.
type Response struct {
	Description string                `json:"description"`
	Headers     map[string]*Header    `json:"headers,omitempty"`
	Content     map[string]*MediaType `json:"content,omitempty"`
}

// Header describes a response header.
type Header struct {
	Description string  `json:"description,omitempty"`
	Required    bool    `json:"required,omitempty"`
	Deprecated  bool    `json:"deprecated,omitempty"`
	Schema      *Schema `json:"schema,omitempty"`
}

// Example is an example value.
type Example struct {
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"`
	Value       any    `json:"value,omitempty"`
}

// Components holds reusable objects.
type Components struct {
	Schemas         map[string]*Schema         `json:"schemas,omitempty"`
	Responses       map[string]*Response       `json:"responses,omitempty"`
	Parameters      map[string]*Parameter      `json:"parameters,omitempty"`
	Examples        map[string]*Example        `json:"examples,omitempty"`
	RequestBodies   map[string]*RequestBody    `json:"requestBodies,omitempty"`
	Headers         map[string]*Header         `json:"headers,omitempty"`
	SecuritySchemes map[string]*SecurityScheme `json:"securitySchemes,omitempty"`
}

// SecurityScheme describes a security scheme that can be used by operations.
type SecurityScheme struct {
	Type             string `json:"type"`
	Description      string `json:"description,omitempty"`
	Name             string `json:"name,omitempty"`
	In               string `json:"in,omitempty"`
	Scheme           string `json:"scheme,omitempty"`
	BearerFormat     string `json:"bearerFormat,omitempty"`
	OpenIDConnectURL string `json:"openIdConnectUrl,omitempty"`
}

// SecurityRequirement lists the required scopes for named security schemes.
type SecurityRequirement map[string][]string

// Ref returns a reference to the named component schema.
func Ref(name string) string {
	return "#/components/schemas/" + name
}
