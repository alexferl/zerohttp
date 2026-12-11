package openapi

import (
	"net/http"
	"strings"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
)

func testAuthA(next http.Handler) http.Handler { return next }
func testAuthB(next http.Handler) http.Handler { return next }

func testEndpointHandler(ep Endpoint) http.Handler {
	return Handler[NoBody, testUserResp](ep,
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	)
}

func TestCollect_SecurityUndeclared(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/private", testEndpointHandler(Endpoint{Security: []string{"missing"}}))

	_, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err == nil {
		t.Fatal("expected an error for an undeclared security scheme")
	}
	if !strings.Contains(err.Error(), `security scheme "missing" is not declared`) {
		t.Fatalf("error = %v", err)
	}
}

func TestCollect_SecurityInvalidDeclarations(t *testing.T) {
	tests := []struct {
		name     string
		security []Security
		want     string
	}{
		{
			name:     "empty name",
			security: []Security{{Scheme: SecurityScheme{Type: "http", Scheme: "bearer"}}},
			want:     "must not be empty",
		},
		{
			name: "duplicate name",
			security: []Security{
				HTTPBearer("auth", nil),
				HTTPBasic("auth", nil),
			},
			want: `security scheme "auth" is declared more than once`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Collect(zh.NewRouter(), Config{
				Info:     Info{Title: "T", Version: "1"},
				Security: tt.security,
			})
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestSecurityHelpers(t *testing.T) {
	mw := zh.MiddlewareFunc(testAuthA)

	basic := HTTPBasic("basicAuth", mw)
	if basic.Name != "basicAuth" || basic.Scheme.Type != "http" ||
		basic.Scheme.Scheme != "basic" || basic.Middleware == nil {
		t.Fatalf("HTTPBasic = %+v", basic)
	}

	bearer := HTTPBearer("bearerAuth", mw)
	if bearer.Name != "bearerAuth" || bearer.Scheme.Type != "http" ||
		bearer.Scheme.Scheme != "bearer" {
		t.Fatalf("HTTPBearer = %+v", bearer)
	}

	apiKey := APIKey("keyAuth", mw, "header", "X-API-Key")
	if apiKey.Name != "keyAuth" || apiKey.Scheme.Type != "apiKey" ||
		apiKey.Scheme.In != "header" || apiKey.Scheme.Name != "X-API-Key" {
		t.Fatalf("APIKey = %+v", apiKey)
	}

	mtls := MutualTLS("mtls", mw)
	if mtls.Name != "mtls" || mtls.Scheme.Type != "mutualTLS" {
		t.Fatalf("MutualTLS = %+v", mtls)
	}
}

func TestCollect_SecurityInference(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter()
	router.Group(func(g zh.Router) {
		g.Use(auth)
		g.GET("/private", testEndpointHandler(Endpoint{}))
	})
	router.GET("/public", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	scheme := doc.Components.SecuritySchemes["bearerAuth"]
	if scheme == nil || scheme.Type != "http" || scheme.Scheme != "bearer" {
		t.Fatalf("scheme = %+v", scheme)
	}

	private := doc.Paths["/private"].Get
	if len(private.Security) != 1 {
		t.Fatalf("private security = %+v", private.Security)
	}
	if _, ok := private.Security[0]["bearerAuth"]; !ok {
		t.Fatalf("bearerAuth missing: %+v", private.Security)
	}

	public := doc.Paths["/public"].Get
	if public.Security != nil {
		t.Fatalf("public security = %+v", public.Security)
	}
}

func TestCollect_SecurityGlobalUse(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter(auth)
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBasic("basicAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/private"].Get
	if len(op.Security) != 1 {
		t.Fatalf("security = %+v", op.Security)
	}
	if _, ok := op.Security[0]["basicAuth"]; !ok {
		t.Fatalf("basicAuth missing: %+v", op.Security)
	}
}

func TestCollect_SecurityServerMiddleware(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	app := zh.New()
	app.Pre(auth)
	app.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(app, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/private"].Get
	if len(op.Security) != 1 {
		t.Fatalf("security = %+v", op.Security)
	}
	if _, ok := op.Security[0]["bearerAuth"]; !ok {
		t.Fatalf("bearerAuth missing: %+v", op.Security)
	}
}

func TestCollect_SecurityRouteLevel(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter()
	router.GET("/private", testEndpointHandler(Endpoint{}), auth)

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if len(doc.Paths["/private"].Get.Security) != 1 {
		t.Fatalf("security = %+v", doc.Paths["/private"].Get.Security)
	}
}

func TestCollect_SecurityExplicitOverride(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter()
	router.GET("/private", testEndpointHandler(Endpoint{Security: []string{"other"}}), auth)

	doc, err := Collect(router, Config{
		Info: Info{Title: "T", Version: "1"},
		Security: []Security{
			HTTPBearer("bearerAuth", auth),
			{Name: "other", Scheme: SecurityScheme{Type: "http", Scheme: "bearer"}},
		},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/private"].Get
	if len(op.Security) != 1 {
		t.Fatalf("security = %+v", op.Security)
	}
	if _, ok := op.Security[0]["other"]; !ok {
		t.Fatalf("explicit security should win: %+v", op.Security)
	}
	if _, ok := op.Security[0]["bearerAuth"]; ok {
		t.Fatalf("inferred security should not be present: %+v", op.Security)
	}
}

func TestCollect_SecurityExplicitEmpty(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter()
	router.GET("/private", testEndpointHandler(Endpoint{Security: []string{}}), auth)

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/private"].Get
	if op.Security == nil || len(op.Security) != 0 {
		t.Fatalf("security = %+v", op.Security)
	}
}

func TestCollect_SecurityNoMatch(t *testing.T) {
	used := zh.MiddlewareFunc(testAuthA)
	declared := zh.MiddlewareFunc(testAuthB)

	router := zh.NewRouter(used)
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", declared)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if op := doc.Paths["/private"].Get; op.Security != nil {
		t.Fatalf("security = %+v", op.Security)
	}
}

func TestCollect_SecurityNilMiddleware(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info: Info{Title: "T", Version: "1"},
		Security: []Security{{
			Name:   "declared",
			Scheme: SecurityScheme{Type: "http", Scheme: "bearer"},
		}},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if doc.Components.SecuritySchemes["declared"] == nil {
		t.Fatal("declared scheme missing")
	}
	if op := doc.Paths["/private"].Get; op.Security != nil {
		t.Fatalf("security = %+v", op.Security)
	}
}

func TestCollect_SecurityMultiple(t *testing.T) {
	authA := zh.MiddlewareFunc(testAuthA)
	authB := zh.MiddlewareFunc(testAuthB)

	router := zh.NewRouter(authA, authB)
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info: Info{Title: "T", Version: "1"},
		Security: []Security{
			HTTPBasic("basicAuth", authA),
			HTTPBearer("bearerAuth", authB),
		},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/private"].Get
	if len(op.Security) != 2 {
		t.Fatalf("security = %+v", op.Security)
	}
	if _, ok := op.Security[0]["basicAuth"]; !ok {
		t.Fatalf("basicAuth missing: %+v", op.Security)
	}
	if _, ok := op.Security[1]["bearerAuth"]; !ok {
		t.Fatalf("bearerAuth missing: %+v", op.Security)
	}
}

func TestCollect_SecurityDedupe(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter(auth)
	router.GET("/private", testEndpointHandler(Endpoint{}), auth)

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if got := doc.Paths["/private"].Get.Security; len(got) != 1 {
		t.Fatalf("security = %+v", got)
	}
}

func TestCollect_SecurityWrappedMiddleware(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)
	wrapped := func(next http.Handler) http.Handler { return auth(next) }

	router := zh.NewRouter(wrapped)
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if op := doc.Paths["/private"].Get; op.Security != nil {
		t.Fatalf("wrapped middleware should not be inferred: %+v", op.Security)
	}
}

func TestMiddlewarePointer(t *testing.T) {
	if got := middlewarePointer(nil); got != 0 {
		t.Fatalf("middlewarePointer(nil) = %d", got)
	}
	if got := middlewarePointer(testAuthA); got == 0 {
		t.Fatal("middlewarePointer should be non-zero")
	}
}

func TestSecurityIndex_Nil(t *testing.T) {
	var index *securityIndex
	if got := index.requirements(nil, []zh.MiddlewareFunc{testAuthA}, "/private"); got != nil {
		t.Fatalf("requirements = %+v", got)
	}
}

func TestCollect_SecurityPathFilter(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter()
	router.Group(func(g zh.Router) {
		g.Use(auth)
		g.GET("/public/login", testEndpointHandler(Endpoint{}))
		g.GET("/private/notes", testEndpointHandler(Endpoint{}))
	})

	doc, err := Collect(router, Config{
		Info: Info{Title: "T", Version: "1"},
		Security: []Security{
			HTTPBearer("bearerAuth", auth).WithPathFilter(func(path string) bool {
				return !strings.HasPrefix(path, "/public/")
			}),
		},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if got := doc.Paths["/public/login"].Get.Security; len(got) != 0 {
		t.Fatalf("public security = %+v, want none", got)
	}
	private := doc.Paths["/private/notes"].Get
	if len(private.Security) != 1 {
		t.Fatalf("private security = %+v", private.Security)
	}
	if _, ok := private.Security[0]["bearerAuth"]; !ok {
		t.Fatalf("bearerAuth missing: %+v", private.Security)
	}
}

// testAuthConstructor returns distinct middleware values that share one code
// pointer, like repeated jwtauth.New calls.
func testAuthConstructor() zh.MiddlewareFunc {
	return func(next http.Handler) http.Handler { return next }
}

func TestCollect_SecuritySameConstructorDisambiguatedByPathFilters(t *testing.T) {
	adminAuth := testAuthConstructor()
	userAuth := testAuthConstructor()
	if middlewarePointer(adminAuth) != middlewarePointer(userAuth) {
		t.Fatal("expected constructor values to share a code pointer")
	}

	router := zh.NewRouter()
	router.Group(func(g zh.Router) {
		g.Use(adminAuth)
		g.GET("/admin/notes", testEndpointHandler(Endpoint{}))
	})
	router.Group(func(g zh.Router) {
		g.Use(userAuth)
		g.GET("/user/notes", testEndpointHandler(Endpoint{}))
	})

	doc, err := Collect(router, Config{
		Info: Info{Title: "T", Version: "1"},
		Security: []Security{
			HTTPBearer("adminAuth", adminAuth).WithPathFilter(func(path string) bool {
				return strings.HasPrefix(path, "/admin/")
			}),
			HTTPBearer("userAuth", userAuth).WithPathFilter(func(path string) bool {
				return strings.HasPrefix(path, "/user/")
			}),
		},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	assertOnlyScheme := func(path, scheme string) {
		t.Helper()
		op := doc.Paths[path].Get
		if len(op.Security) != 1 {
			t.Fatalf("%s security = %+v", path, op.Security)
		}
		if _, ok := op.Security[0][scheme]; !ok {
			t.Fatalf("%s security = %+v, want %s", path, op.Security, scheme)
		}
	}
	assertOnlyScheme("/admin/notes", "adminAuth")
	assertOnlyScheme("/user/notes", "userAuth")
}

func TestCollect_SecurityPathFilterReceivesRoutePattern(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)
	router := zh.NewRouter(auth)
	router.GET("/users/{id}", testEndpointHandler(Endpoint{}))

	var seen string
	_, err := Collect(router, Config{
		Info: Info{Title: "T", Version: "1"},
		Security: []Security{
			HTTPBearer("bearerAuth", auth).WithPathFilter(func(path string) bool {
				seen = path
				return true
			}),
		},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if seen != "/users/{id}" {
		t.Fatalf("path filter received %q, want route pattern %q", seen, "/users/{id}")
	}
}

func TestCollect_SecurityMultipleSchemesSameMiddleware(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter(auth)
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info: Info{Title: "T", Version: "1"},
		Security: []Security{
			HTTPBearer("bearerAuth", auth),
			APIKey("cookieAuth", auth, "cookie", "access_token"),
		},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if len(doc.Components.SecuritySchemes) != 2 {
		t.Fatalf("schemes = %+v", doc.Components.SecuritySchemes)
	}
	op := doc.Paths["/private"].Get
	if len(op.Security) != 2 {
		t.Fatalf("security = %+v, want both schemes", op.Security)
	}
	names := map[string]bool{}
	for _, requirement := range op.Security {
		for name := range requirement {
			names[name] = true
		}
	}
	if !names["bearerAuth"] || !names["cookieAuth"] {
		t.Fatalf("security names = %+v", names)
	}
}
