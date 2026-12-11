package openapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
)

func TestNew(t *testing.T) {
	doc := New(Info{Title: "Test API", Version: "1.0.0"})
	if doc.OpenAPI != Version {
		t.Fatalf("OpenAPI = %q, want %q", doc.OpenAPI, Version)
	}
	if doc.Paths == nil {
		t.Fatal("Paths should be initialized")
	}
	if doc.Info.Title != "Test API" || doc.Info.Version != "1.0.0" {
		t.Fatalf("Info = %+v", doc.Info)
	}
}

func TestDocument_JSON(t *testing.T) {
	doc := New(Info{Title: "Test API", Version: "1.0.0"})
	doc.Paths["/users"] = &PathItem{
		Get: &Operation{
			Summary:   "List users",
			Responses: Responses{"200": {Description: "OK"}},
		},
	}

	data, err := doc.JSON()
	if err != nil {
		t.Fatalf("JSON() error = %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal error = %v", err)
	}
	if got["openapi"] != Version {
		t.Fatalf("openapi = %v", got["openapi"])
	}
	if _, ok := got["paths"].(map[string]any); !ok {
		t.Fatalf("paths = %T", got["paths"])
	}
	if _, ok := got["components"]; ok {
		t.Fatal("empty components should be omitted")
	}
}

func TestDocument_JSON_Components(t *testing.T) {
	doc := New(Info{Title: "Test API", Version: "1.0.0"})
	doc.Components.Schemas = map[string]*Schema{
		"User": {Type: Type{TypeObject}},
	}

	data, err := doc.JSON()
	if err != nil {
		t.Fatalf("JSON() error = %v", err)
	}

	var got struct {
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal error = %v", err)
	}
	if _, ok := got.Components.Schemas["User"]; !ok {
		t.Fatalf("User component missing: %+v", got.Components.Schemas)
	}
}

func TestPaths_MarshalJSON_Nil(t *testing.T) {
	data, err := json.Marshal(Paths(nil))
	if err != nil {
		t.Fatalf("Marshal error = %v", err)
	}
	if string(data) != "{}" {
		t.Fatalf("nil Paths = %s, want {}", data)
	}
}

func TestDocument_Handler(t *testing.T) {
	doc := New(Info{Title: "Test API", Version: "1.0.0"})

	req := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
	rec := httptest.NewRecorder()
	doc.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/openapi+json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}

	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal error = %v", err)
	}
	if got["openapi"] != Version {
		t.Fatalf("openapi = %v", got["openapi"])
	}
}

func TestType_JSON(t *testing.T) {
	tests := []struct {
		name string
		typ  Type
		want string
	}{
		{"single", Type{TypeString}, `"string"`},
		{"multiple", Type{TypeString, TypeNull}, `["string","null"]`},
		{"empty", nil, `null`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.typ)
			if err != nil {
				t.Fatalf("Marshal error = %v", err)
			}
			if string(data) != tt.want {
				t.Fatalf("Marshal = %s, want %s", data, tt.want)
			}

			var got Type
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("Unmarshal error = %v", err)
			}
			if !slices.Equal(got, tt.typ) {
				t.Fatalf("Unmarshal = %v, want %v", got, tt.typ)
			}
		})
	}
}

func TestType_UnmarshalJSON_Invalid(t *testing.T) {
	var typ Type
	if err := json.Unmarshal([]byte(`123`), &typ); err == nil {
		t.Fatal("expected error unmarshaling a number")
	}
}

func TestType_MarshalJSON_NonAddressable(t *testing.T) {
	// A Schema value passed to json.Marshal is not addressable. The value
	// receiver on Type ensures the field still encodes as a string.
	data, err := json.Marshal(Schema{Type: Type{TypeString}})
	if err != nil {
		t.Fatalf("Marshal error = %v", err)
	}
	if string(data) != `{"type":"string"}` {
		t.Fatalf("Marshal = %s, want {\"type\":\"string\"}", data)
	}
}

func TestDocument_JSON_AllFields(t *testing.T) {
	doc := New(Info{
		Title:          "T",
		Summary:        "S",
		Description:    "D",
		TermsOfService: "https://example.com/tos",
		Contact:        &Contact{Name: "n", URL: "u", Email: "e"},
		License:        &License{Name: "MIT", Identifier: "MIT", URL: "u"},
		Version:        "1.0.0",
	})
	doc.Servers = []Server{{
		URL:         "https://api.example.com",
		Description: "prod",
		Variables: map[string]*ServerVariable{
			"env": {Enum: []string{"prod"}, Default: "prod", Description: "d"},
		},
	}}
	doc.Tags = []Tag{{Name: "users", Description: "d", ExternalDocs: &ExternalDocumentation{Description: "d", URL: "u"}}}
	doc.ExternalDocs = &ExternalDocumentation{Description: "d", URL: "u"}
	doc.Security = []SecurityRequirement{{"bearer": {"read"}}}
	doc.Components.SecuritySchemes = map[string]*SecurityScheme{
		"bearer": {Type: "http", Description: "d", Scheme: "bearer", BearerFormat: "JWT"},
		"key":    {Type: "apiKey", Name: "X-Key", In: "header"},
		"oidc":   {Type: "openIdConnect", OpenIDConnectURL: "https://example.com/.well-known/openid-configuration"},
	}
	doc.Components.Headers = map[string]*Header{
		"X": {Description: "d", Required: true, Deprecated: true, Schema: &Schema{Type: Type{TypeString}}},
	}
	doc.Components.Examples = map[string]*Example{"e": {Summary: "s", Description: "d", Value: "v"}}
	doc.Components.RequestBodies = map[string]*RequestBody{
		"b": {Description: "d", Required: true, Content: map[string]*MediaType{"application/json": {Schema: &Schema{}}}},
	}
	doc.Components.Parameters = map[string]*Parameter{"p": {Name: "p", In: "query", Schema: &Schema{}}}
	doc.Components.Responses = map[string]*Response{"r": {Description: "d"}}

	op := &Operation{
		Tags:         []string{"users"},
		Summary:      "s",
		Description:  "d",
		OperationID:  "op",
		Deprecated:   true,
		ExternalDocs: &ExternalDocumentation{URL: "u"},
		Parameters: []*Parameter{{
			Name: "id", In: "path", Description: "d", Required: true, Deprecated: true,
			AllowEmptyValue: true, Style: "simple", Explode: new(true), AllowReserved: true,
			Schema:   &Schema{Type: Type{TypeString}},
			Example:  "x",
			Examples: map[string]*Example{"e": {Value: "v"}},
			Content:  map[string]*MediaType{"application/json": {Schema: &Schema{}}},
		}},
		RequestBody: &RequestBody{
			Description: "d",
			Required:    true,
			Content: map[string]*MediaType{"application/json": {
				Schema:   &Schema{},
				Example:  "x",
				Examples: map[string]*Example{"e": {Value: "v"}},
				Encoding: map[string]*Encoding{"field": {
					ContentType:   "text/plain",
					Headers:       map[string]*Header{"X": {Description: "d"}},
					Style:         "form",
					Explode:       new(false),
					AllowReserved: true,
				}},
			}},
		},
		Responses: Responses{"200": {
			Description: "OK",
			Headers:     map[string]*Header{"X": {Schema: &Schema{}}},
			Content:     map[string]*MediaType{"application/json": {Schema: &Schema{}}},
		}},
		Security: []SecurityRequirement{{"bearer": {"read"}}},
		Servers:  []Server{{URL: "u"}},
	}

	doc.Paths["/users/{id}"] = &PathItem{
		Summary:     "s",
		Description: "d",
		Get:         op,
		Put:         op,
		Post:        op,
		Delete:      op,
		Options:     op,
		Head:        op,
		Patch:       op,
		Trace:       op,
		Servers:     []Server{{URL: "u"}},
		Parameters:  []*Parameter{{Name: "p", In: "query", Schema: &Schema{}}},
	}

	data, err := doc.JSON()
	if err != nil {
		t.Fatalf("JSON() error = %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal error = %v", err)
	}

	for _, key := range []string{
		"openapi", "info", "servers", "paths", "components",
		"security", "tags", "externalDocs",
	} {
		if _, ok := got[key]; !ok {
			t.Errorf("missing top-level key %q", key)
		}
	}

	paths, ok := got["paths"].(map[string]any)
	if !ok {
		t.Fatalf("paths = %T", got["paths"])
	}
	pathItem, ok := paths["/users/{id}"].(map[string]any)
	if !ok {
		t.Fatalf("path item = %T", paths["/users/{id}"])
	}
	for _, method := range []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"} {
		if _, ok := pathItem[method]; !ok {
			t.Errorf("missing path item method %q", method)
		}
	}
}

func TestDocument_Handler_CachesEncoding(t *testing.T) {
	doc := New(Info{Title: "Test API", Version: "1.0.0"})
	handler := doc.Handler()

	// Changes made after Handler is called do not reach the served document.
	doc.Paths["/late"] = &PathItem{
		Get: &Operation{Responses: Responses{"200": {Description: "OK"}}},
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got, want := rec.Header().Get("Content-Length"), strconv.Itoa(rec.Body.Len()); got != want {
		t.Fatalf("Content-Length = %q, want %q", got, want)
	}

	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal error = %v", err)
	}
	paths, _ := got["paths"].(map[string]any)
	if _, ok := paths["/late"]; ok {
		t.Fatal("document was re-encoded after Handler was called")
	}
}

func TestDocument_Handler_MarshalError(t *testing.T) {
	doc := New(Info{Title: "T", Version: "1.0.0"})
	doc.Paths["/x"] = &PathItem{
		Get: &Operation{
			Responses: Responses{"200": {
				Content: map[string]*MediaType{
					"application/json": {Example: func() {}},
				},
			}},
		},
	}

	rec := httptest.NewRecorder()
	doc.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}
