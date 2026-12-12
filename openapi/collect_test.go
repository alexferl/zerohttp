package openapi

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
)

type testFileReq struct {
	Path string `path:"path" json:"-"`
}

type testFileResp struct {
	Content string `json:"content"`
}

func newTestRouter() zh.Router {
	router := zh.NewRouter()

	router.POST("/users/{id}", Handler[testUserReq, testUserResp](
		Endpoint{
			OperationID: "createUser",
			Summary:     "Create a user",
			Description: "Creates a user.",
			Tags:        []string{"users"},
			Status:      http.StatusCreated,
			Security:    []string{"bearer"},
		},
		func(w http.ResponseWriter, r *http.Request, req *testUserReq) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))
	router.GET("/users/{id}", Handler[testUserReq, testUserResp](
		Endpoint{Summary: "Get a user"},
		func(w http.ResponseWriter, r *http.Request, req *testUserReq) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))
	router.GET("/files/{path...}", Handler[testFileReq, testFileResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testFileReq) (*testFileResp, error) {
			return &testFileResp{}, nil
		},
	))
	router.GET("/plain", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return nil
	}))
	router.HEAD("/heads/{id}", Handler[testUserReq, testUserResp](
		Endpoint{OperationID: "headUser"},
		func(w http.ResponseWriter, r *http.Request, req *testUserReq) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))
	router.POST("/optional/{id}", Handler[testOptionalReq, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testOptionalReq) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	return router
}

func TestCollect(t *testing.T) {
	doc, err := Collect(newTestRouter(), Config{
		Info:         Info{Title: "Users API", Version: "1.0.0"},
		Servers:      []Server{{URL: "https://api.example.com"}},
		Tags:         []Tag{{Name: "users"}},
		ExternalDocs: &ExternalDocumentation{URL: "https://example.com"},
		Security: []Security{{
			Name:   "bearer",
			Scheme: SecurityScheme{Type: "http", Scheme: "bearer"},
		}},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if doc.Info.Title != "Users API" {
		t.Fatalf("title = %q", doc.Info.Title)
	}
	if len(doc.Servers) != 1 || len(doc.Tags) != 1 || doc.ExternalDocs == nil {
		t.Fatalf("config not applied: %+v", doc)
	}

	users := doc.Paths["/users/{id}"]
	if users == nil || users.Post == nil || users.Get == nil {
		t.Fatalf("users path = %+v", users)
	}
	// Implicit HEAD routes must not duplicate the GET operation.
	if users.Head != nil {
		t.Fatalf("implicit HEAD operation was documented: %+v", users.Head)
	}

	// An explicitly registered HEAD route is documented.
	heads := doc.Paths["/heads/{id}"]
	if heads == nil || heads.Head == nil || heads.Head.OperationID != "headUser" {
		t.Fatalf("explicit HEAD operation missing: %+v", heads)
	}

	post := users.Post
	if post.OperationID != "createUser" || post.Summary != "Create a user" ||
		post.Description != "Creates a user." || len(post.Tags) != 1 || post.Tags[0] != "users" {
		t.Fatalf("post operation = %+v", post)
	}
	if post.RequestBody == nil {
		t.Fatal("post request body missing")
	}
	if !post.RequestBody.Required {
		t.Fatal("request body with required fields must be marked required")
	}

	optional := doc.Paths["/optional/{id}"]
	if optional == nil || optional.Post == nil || optional.Post.RequestBody == nil {
		t.Fatalf("optional path = %+v", optional)
	}
	if optional.Post.RequestBody.Required {
		t.Fatal("request body without required fields must be optional")
	}
	bodySchema := post.RequestBody.Content["application/json"].Schema
	if bodySchema.Ref != Ref("testUserReq") {
		t.Fatalf("request body schema = %+v", bodySchema)
	}
	if post.Responses["201"] == nil || post.Responses["201"].Content["application/json"].Schema.Ref != Ref("testUserResp") {
		t.Fatalf("201 response = %+v", post.Responses["201"])
	}
	for _, code := range []string{"400", "422", "500"} {
		resp := post.Responses[code]
		if resp == nil {
			t.Fatalf("response %s missing", code)
		}
		schema := resp.Content["application/problem+json"].Schema
		if schema == nil || schema.Ref != Ref("ProblemDetail") {
			t.Fatalf("response %s schema = %+v", code, schema)
		}
	}
	if len(post.Security) != 1 {
		t.Fatalf("security = %+v", post.Security)
	}
	if _, ok := post.Security[0]["bearer"]; !ok {
		t.Fatalf("bearer security missing: %+v", post.Security)
	}

	if len(post.Parameters) != 2 {
		t.Fatalf("parameters = %+v", post.Parameters)
	}
	id := post.Parameters[0]
	if id.Name != "id" || id.In != "path" || !id.Required {
		t.Fatalf("id parameter = %+v", id)
	}
	if !reflect.DeepEqual(Type{TypeInteger}, id.Schema.Type) {
		t.Fatalf("id schema = %+v", id.Schema)
	}
	if id.Schema.Minimum == nil || *id.Schema.Minimum != 1 {
		t.Fatalf("id minimum = %+v", id.Schema.Minimum)
	}
	verbose := post.Parameters[1]
	if verbose.Name != "verbose" || verbose.In != "query" || verbose.Required {
		t.Fatalf("verbose parameter = %+v", verbose)
	}
	if !reflect.DeepEqual(Type{TypeBoolean}, verbose.Schema.Type) {
		t.Fatalf("verbose schema = %+v", verbose.Schema)
	}

	get := users.Get
	if get.RequestBody != nil {
		t.Fatal("GET should not have a request body")
	}
	if get.Responses["200"] == nil {
		t.Fatal("GET 200 response missing")
	}

	files := doc.Paths["/files/{path}"]
	if files == nil || files.Get == nil {
		t.Fatalf("files path = %+v", files)
	}
	if len(files.Get.Parameters) != 1 || files.Get.Parameters[0].Name != "path" {
		t.Fatalf("files parameters = %+v", files.Get.Parameters)
	}

	if _, ok := doc.Paths["/plain"]; ok {
		t.Fatal("untyped route should be skipped")
	}

	for _, name := range []string{"testUserReq", "testUserResp", "testFileResp", "ProblemDetail"} {
		if _, ok := doc.Components.Schemas[name]; !ok {
			t.Errorf("component %q missing", name)
		}
	}

	problem := doc.Components.Schemas["ProblemDetail"]
	if problem == nil || problem.Properties["errors"] == nil || problem.AdditionalProperties == nil {
		t.Fatalf("ProblemDetail schema incomplete: %+v", problem)
	}
}

func TestCollect_NoContent(t *testing.T) {
	router := zh.NewRouter()
	router.DELETE("/users/{id}", Handler[testIDReq, NoContent](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testIDReq) (*NoContent, error) {
			return &NoContent{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/users/{id}"].Delete
	if op == nil {
		t.Fatal("DELETE operation missing")
	}
	if op.RequestBody != nil {
		t.Fatal("DELETE with only path fields should not have a request body")
	}
	resp := op.Responses["204"]
	if resp == nil {
		t.Fatalf("204 response missing: %+v", op.Responses)
	}
	if resp.Content != nil {
		t.Fatalf("204 response should not have content: %+v", resp.Content)
	}
}

func TestCollect_NoBody(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/ping", Handler[NoBody, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if op := doc.Paths["/ping"].Get; op == nil || op.RequestBody != nil {
		t.Fatalf("ping operation = %+v", op)
	}
}

func TestCollect_Error(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/bad", Handler[testBadField, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testBadField) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	if _, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}}); err == nil {
		t.Fatal("expected error for unsupported field type")
	}
}

func TestCollect_WrappedHandler(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter()
	router.GET("/wrapped", Wrap(testEndpointHandler(Endpoint{OperationID: "wrapped"}), auth))

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/wrapped"].Get
	if op == nil || op.OperationID != "wrapped" {
		t.Fatalf("wrapped operation = %+v", op)
	}
	if len(op.Security) != 1 {
		t.Fatalf("security = %+v", op.Security)
	}
	if _, ok := op.Security[0]["bearerAuth"]; !ok {
		t.Fatalf("bearerAuth missing: %+v", op.Security)
	}
}

type testUnwrappingHandler struct {
	next http.Handler
}

func (h testUnwrappingHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.next.ServeHTTP(w, r)
}

func (h testUnwrappingHandler) Unwrap() http.Handler {
	return h.next
}

func TestCollect_UnwrappedHandler(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/unwrapped", testUnwrappingHandler{
		next: testEndpointHandler(Endpoint{OperationID: "unwrapped"}),
	})

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if op := doc.Paths["/unwrapped"].Get; op == nil || op.OperationID != "unwrapped" {
		t.Fatalf("unwrapped operation = %+v", op)
	}
}

type testLoopingUnwrapper struct{}

func (testLoopingUnwrapper) ServeHTTP(w http.ResponseWriter, r *http.Request) {}

func (h testLoopingUnwrapper) Unwrap() http.Handler { return h }

func TestCollect_UnwrapLoopTerminates(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/loop", testLoopingUnwrapper{})

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if _, ok := doc.Paths["/loop"]; ok {
		t.Fatal("handler without operation metadata should be skipped")
	}
}

func TestWrap_MiddlewareOrder(t *testing.T) {
	var order []string
	middleware := func(name string) zh.MiddlewareFunc {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}

	h := Wrap(testEndpointHandler(Endpoint{}), middleware("first"), middleware("second"))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if want := []string{"first", "second"}; !reflect.DeepEqual(want, order) {
		t.Fatalf("middleware order = %v, want %v", order, want)
	}
}

func TestCollect_Empty(t *testing.T) {
	doc, err := Collect(zh.NewRouter(), Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if len(doc.Paths) != 0 {
		t.Fatalf("paths = %+v", doc.Paths)
	}
	if doc.Components.Schemas != nil {
		t.Fatalf("schemas = %+v", doc.Components.Schemas)
	}
}

func TestPathTemplate(t *testing.T) {
	tests := map[string]string{
		"/":                "/",
		"/users/{id}":      "/users/{id}",
		"/files/{path...}": "/files/{path}",
		"/{$}":             "/",
	}
	for pattern, want := range tests {
		if got := pathTemplate(pattern); got != want {
			t.Errorf("pathTemplate(%q) = %q, want %q", pattern, got, want)
		}
	}
}

func TestPathParams(t *testing.T) {
	got := pathParams("/users/{id}/files/{path...}")
	want := []string{"id", "path"}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("pathParams = %v, want %v", got, want)
	}

	if got := pathParams("/"); len(got) != 0 {
		t.Fatalf("pathParams(/) = %v", got)
	}
	if got := pathParams("/{$}"); len(got) != 0 {
		t.Fatalf("pathParams(/{$}) = %v", got)
	}
}

func TestTagName(t *testing.T) {
	tests := map[string]string{
		"":             "",
		"id":           "id",
		"id,omitempty": "id",
		"-":            "",
	}
	for tag, want := range tests {
		if got := tagName(tag); got != want {
			t.Errorf("tagName(%q) = %q, want %q", tag, got, want)
		}
	}
}

func TestSchemaSet_AddComponent(t *testing.T) {
	set := NewSchemaSet()
	ref := set.AddComponent("Shared", &Schema{Type: Type{TypeString}})
	if ref.Ref != Ref("Shared") {
		t.Fatalf("ref = %q", ref.Ref)
	}
	if set.Schemas()["Shared"] == nil {
		t.Fatal("component missing")
	}
}

func TestSetPathOperation(t *testing.T) {
	item := &PathItem{}
	op := &Operation{}
	for _, method := range []string{
		http.MethodGet, http.MethodPut, http.MethodPost, http.MethodDelete,
		http.MethodOptions, http.MethodHead, http.MethodPatch, http.MethodTrace,
	} {
		setPathOperation(item, method, op)
	}

	if item.Get != op || item.Put != op || item.Post != op || item.Delete != op ||
		item.Options != op || item.Head != op || item.Patch != op || item.Trace != op {
		t.Fatalf("not all methods set: %+v", item)
	}

	other := &PathItem{}
	setPathOperation(other, http.MethodConnect, op)
	if other.Get != nil || other.Put != nil || other.Post != nil || other.Delete != nil ||
		other.Options != nil || other.Head != nil || other.Patch != nil || other.Trace != nil {
		t.Fatal("CONNECT should not set an operation")
	}
}

func TestCollect_PathParamFallback(t *testing.T) {
	type req struct {
		Name string `json:"name"`
	}

	router := zh.NewRouter()
	router.GET("/things/{id}", Handler[req, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *req) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	param := doc.Paths["/things/{id}"].Get.Parameters[0]
	if param.Name != "id" || param.In != "path" || !param.Required {
		t.Fatalf("parameter = %+v", param)
	}
	if !reflect.DeepEqual(Type{TypeString}, param.Schema.Type) {
		t.Fatalf("fallback schema = %+v", param.Schema)
	}
}

func TestCollect_QueryDedupe(t *testing.T) {
	type req struct {
		ID int `path:"id" query:"id" json:"-"`
	}

	router := zh.NewRouter()
	router.GET("/things/{id}", Handler[req, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *req) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	params := doc.Paths["/things/{id}"].Get.Parameters
	if len(params) != 1 || params[0].In != "path" {
		t.Fatalf("parameters = %+v", params)
	}
}

func TestCollect_BadQueryField(t *testing.T) {
	type req struct {
		F func() `query:"f" json:"-"`
	}

	router := zh.NewRouter()
	router.GET("/bad-query", Handler[req, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *req) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	if _, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}}); err == nil {
		t.Fatal("expected error for unsupported query parameter type")
	}
}

func TestCollect_EmbeddedRequest(t *testing.T) {
	type embedded struct {
		ID      int  `path:"id" json:"-"`
		Verbose bool `query:"verbose" json:"-"`
	}
	type req struct {
		embedded
		Name string `json:"name"`
	}

	router := zh.NewRouter()
	router.POST("/things/{id}", Handler[req, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *req) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/things/{id}"].Post
	params := op.Parameters
	if len(params) != 2 {
		t.Fatalf("parameters = %+v", params)
	}
	if params[0].Name != "id" || params[0].In != "path" {
		t.Fatalf("path parameter = %+v", params[0])
	}
	if params[1].Name != "verbose" || params[1].In != "query" {
		t.Fatalf("query parameter = %+v", params[1])
	}
	if op.RequestBody == nil {
		t.Fatal("request body missing")
	}
}

func TestCollect_StatusTextFallback(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/teapot", Handler[NoBody, testUserResp](
		Endpoint{Status: 599},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	resp := doc.Paths["/teapot"].Get.Responses["599"]
	if resp == nil || resp.Description != "Response" {
		t.Fatalf("response = %+v", resp)
	}
}

func TestCollect_StatusNoContent(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/nc", Handler[NoBody, testUserResp](
		Endpoint{Status: http.StatusNoContent},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	resp := doc.Paths["/nc"].Get.Responses["204"]
	if resp == nil || resp.Content != nil {
		t.Fatalf("204 response = %+v", resp)
	}
}

func TestCollect_BodylessStatus(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/reset", Handler[NoBody, testUserResp](
		Endpoint{Status: http.StatusResetContent},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	resp := doc.Paths["/reset"].Get.Responses["205"]
	if resp == nil || resp.Content != nil {
		t.Fatalf("205 response = %+v", resp)
	}
}

func TestCollect_NonStructRequest(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/map", Handler[map[string]any, map[string]any](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *map[string]any) (*map[string]any, error) {
			return req, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/map"].Post
	if op.RequestBody == nil {
		t.Fatal("request body missing")
	}
	if len(op.Parameters) != 0 {
		t.Fatalf("parameters = %+v", op.Parameters)
	}
}

func TestCollect_JSONFields(t *testing.T) {
	type inner struct {
		Name string `json:"name"`
	}
	type req struct {
		Skip   string `json:"-"`
		hidden string
		inner
		Extra string `json:"extra"`
	}

	router := zh.NewRouter()
	_ = req{hidden: "x"}.hidden
	router.POST("/json-fields", Handler[req, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *req) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if doc.Paths["/json-fields"].Post.RequestBody == nil {
		t.Fatal("request body missing")
	}
}

func TestCollect_ResponseSchemaError(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/bad-response", Handler[NoBody, func()](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*func(), error) {
			return nil, nil
		},
	))

	if _, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}}); err == nil {
		t.Fatal("expected error for unsupported response type")
	}
}

func TestCollect_PathFieldError(t *testing.T) {
	type req struct {
		F func() `path:"id" json:"-"`
	}

	router := zh.NewRouter()
	router.GET("/bad-path/{id}", Handler[req, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *req) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	if _, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}}); err == nil {
		t.Fatal("expected error for unsupported path parameter type")
	}
}

func TestCollect_EmbeddedCycle(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/cycle", Handler[testCycleA, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testCycleA) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if doc.Paths["/cycle"].Post.RequestBody == nil {
		t.Fatal("request body missing")
	}
}

func TestCollect_SecurityEmpty(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/public", Handler[NoBody, testUserResp](
		Endpoint{Security: []string{}},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/public"].Get
	if op.Security == nil || len(op.Security) != 0 {
		t.Fatalf("security = %+v", op.Security)
	}
}
