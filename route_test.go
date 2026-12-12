package zerohttp

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func noopMiddleware(next http.Handler) http.Handler { return next }

// tagMiddleware adds its name to the X-Trace header before calling next.
func tagMiddleware(name string) MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("X-Trace", name)
			next.ServeHTTP(w, r)
		})
	}
}

func TestRouter_Routes(t *testing.T) {
	router := NewRouter(noopMiddleware)
	router.GET("/users/{id}", testHandler("user"))
	router.POST("/users", testHandler("create"), noopMiddleware)
	router.GET("/files/{path...}", testHandler("file"))
	router.GET("/", testHandler("home"))

	router.Group(func(g Router) {
		g.Use(noopMiddleware)
		g.DELETE("/users/{id}", testHandler("delete"))
	})

	want := []Route{
		{Method: http.MethodGet, Pattern: "/", Middleware: 1},
		{Method: http.MethodHead, Pattern: "/", Middleware: 1, Implicit: true},
		{Method: http.MethodGet, Pattern: "/files/{path...}", Middleware: 1},
		{Method: http.MethodHead, Pattern: "/files/{path...}", Middleware: 1, Implicit: true},
		{Method: http.MethodPost, Pattern: "/users", Middleware: 2},
		{Method: http.MethodDelete, Pattern: "/users/{id}", Middleware: 2},
		{Method: http.MethodGet, Pattern: "/users/{id}", Middleware: 1},
		{Method: http.MethodHead, Pattern: "/users/{id}", Middleware: 1, Implicit: true},
	}

	got := router.Routes()
	zhtest.AssertEqual(t, len(want), len(got))
	for i := range want {
		zhtest.AssertEqual(t, want[i], got[i])
	}
}

func TestRouter_Routes_Empty(t *testing.T) {
	router := NewRouter()

	zhtest.AssertEqual(t, 0, len(router.Routes()))

	_, ok := router.RoutePatternPath(http.MethodGet, "/")
	zhtest.AssertFalse(t, ok)
}

func TestRouter_RoutePattern(t *testing.T) {
	router := NewRouter()
	router.GET("/", testHandler("home"))
	router.GET("/users/me", testHandler("me"))
	router.GET("/users/{id}", testHandler("user"))
	router.POST("/users", testHandler("create"))
	router.GET("/files/{path...}", testHandler("file"))

	tests := []struct {
		name   string
		method string
		path   string
		want   string
		wantOK bool
	}{
		{"root", http.MethodGet, "/", "/", true},
		{"static exact", http.MethodGet, "/users/me", "/users/me", true},
		{"static collection", http.MethodPost, "/users", "/users", true},
		{"parameterized", http.MethodGet, "/users/42", "/users/{id}", true},
		{"wildcard", http.MethodGet, "/files/a/b/c", "/files/{path...}", true},
		{"wrong method", http.MethodDelete, "/users/42", "", false},
		{"unknown path", http.MethodGet, "/missing", "", false},
		{"method not registered on static path", http.MethodGet, "/users", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := router.RoutePatternPath(tt.method, tt.path)
			zhtest.AssertEqual(t, tt.wantOK, ok)
			zhtest.AssertEqual(t, tt.want, got)
		})
	}
}

func TestRouter_RoutePattern_MostSpecific(t *testing.T) {
	router := NewRouter()
	router.GET("/users/{id...}", testHandler("wildcard"))
	router.GET("/users/{id}", testHandler("parameter"))

	got, ok := router.RoutePatternPath(http.MethodGet, "/users/42")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/users/{id}", got)
}

func TestRouter_RoutePattern_Group(t *testing.T) {
	router := NewRouter()
	router.Group(func(g Router) {
		g.GET("/admin/{section}", testHandler("admin"))
	})

	got, ok := router.RoutePatternPath(http.MethodGet, "/admin/users")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/admin/{section}", got)
}

func TestRouter_Routes_Static(t *testing.T) {
	dir := t.TempDir()

	router := NewRouter()
	router.FilesDir("/static", dir)
	router.StaticDir(dir, StaticConfig{Fallback: true})

	want := []Route{
		{Method: http.MethodGet, Pattern: "/", Middleware: 0},
		{Method: http.MethodHead, Pattern: "/", Middleware: 0, Implicit: true},
		{Method: http.MethodGet, Pattern: "/static/{path...}", Middleware: 0},
		{Method: http.MethodHead, Pattern: "/static/{path...}", Middleware: 0, Implicit: true},
		{Method: http.MethodGet, Pattern: "/{path...}", Middleware: 0},
		{Method: http.MethodHead, Pattern: "/{path...}", Middleware: 0, Implicit: true},
	}

	got := router.Routes()
	zhtest.AssertEqual(t, len(want), len(got))
	for i := range want {
		zhtest.AssertEqual(t, want[i], got[i])
	}

	pattern, ok := router.RoutePatternPath(http.MethodGet, "/static/app.js")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/static/{path...}", pattern)

	pattern, ok = router.RoutePatternPath(http.MethodGet, "/index.html")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/{path...}", pattern)

	h, ok := router.RouteHandler(http.MethodGet, "/static/{path...}")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, h != nil)

	h, ok = router.RouteHandler(http.MethodGet, "/")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, h != nil)

	h, ok = router.RouteHandler(http.MethodGet, "/{path...}")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, h != nil)
}

func TestRouter_RouteHandler(t *testing.T) {
	router := NewRouter()
	h := testHandler("user")
	router.GET("/users/{id}", h)

	got, ok := router.RouteHandler(http.MethodGet, "/users/{id}")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, reflect.ValueOf(h).Pointer(), reflect.ValueOf(got).Pointer())

	_, ok = router.RouteHandler(http.MethodGet, "/missing")
	zhtest.AssertFalse(t, ok)

	_, ok = router.RouteHandler(http.MethodPost, "/users/{id}")
	zhtest.AssertFalse(t, ok)
}

func TestRouter_RouteMiddleware(t *testing.T) {
	router := NewRouter(tagMiddleware("global"))
	router.GET("/users/{id}", testHandler("user"), tagMiddleware("route"))

	chain := router.RouteMiddleware(http.MethodGet, "/users/{id}")
	zhtest.AssertEqual(t, 2, len(chain))

	// Apply the chain the same way the router does: reverse, then wrap.
	var h http.Handler = testHandler("handler")
	for _, m := range slices.Backward(chain) {
		h = m(h)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/users/42", nil))
	zhtest.AssertEqual(t, []string{"global", "route"}, w.Header().Values("X-Trace"))

	router.Group(func(g Router) {
		g.Use(tagMiddleware("group"))
		g.GET("/admin", testHandler("admin"))
	})

	groupChain := router.RouteMiddleware(http.MethodGet, "/admin")
	zhtest.AssertEqual(t, 2, len(groupChain))

	zhtest.AssertEqual(t, 0, len(router.RouteMiddleware(http.MethodGet, "/missing")))
}

// TestRouter_IntrospectionPatternConsistency verifies that the patterns
// reported by Routes and RoutePattern agree for every route kind, including
// root, parameters, wildcards, and implicit HEAD.
func TestRouter_IntrospectionPatternConsistency(t *testing.T) {
	router := NewRouter()
	router.GET("/", testHandler("home"))
	router.GET("/users/{id}", testHandler("user"))
	router.GET("/files/{path...}", testHandler("file"))

	concrete := map[string]string{
		"/":                "/",
		"/users/{id}":      "/users/42",
		"/files/{path...}": "/files/a/b",
	}

	for _, route := range router.Routes() {
		path, ok := concrete[route.Pattern]
		zhtest.AssertTrue(t, ok)

		pattern, ok := router.RoutePatternPath(route.Method, path)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, route.Pattern, pattern)

		req := httptest.NewRequest(route.Method, path, nil)
		pattern, ok = router.RoutePattern(req)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, route.Pattern, pattern)
	}
}

func TestRouter_RouteMiddleware_UnregisteredWithDefaults(t *testing.T) {
	router := NewRouter()
	router.(*defaultRouter).setDefaultMiddleware([]MiddlewareFunc{tagMiddleware("default")})
	router.GET("/users", testHandler("users"))

	zhtest.AssertNil(t, router.RouteMiddleware(http.MethodGet, "/missing"))
	zhtest.AssertNil(t, router.RouteMiddleware(http.MethodPost, "/users"))
	zhtest.AssertEqual(t, 1, len(router.RouteMiddleware(http.MethodGet, "/users")))
}

func TestRouter_ImplicitHEADIntrospection(t *testing.T) {
	router := NewRouter(tagMiddleware("global"))
	getHandler := testHandler("get")
	router.GET("/users/{id}", getHandler, tagMiddleware("route"))

	h, ok := router.RouteHandler(http.MethodHead, "/users/{id}")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, reflect.ValueOf(getHandler).Pointer(), reflect.ValueOf(h).Pointer())

	chain := router.RouteMiddleware(http.MethodHead, "/users/{id}")
	zhtest.AssertEqual(t, 2, len(chain))

	// An explicitly registered HEAD route replaces the implicit GET fallback.
	headHandler := testHandler("head")
	router.HEAD("/explicit", headHandler)

	h, ok = router.RouteHandler(http.MethodHead, "/explicit")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, reflect.ValueOf(headHandler).Pointer(), reflect.ValueOf(h).Pointer())

	var heads int
	for _, route := range router.Routes() {
		if route.Pattern == "/explicit" && route.Method == http.MethodHead {
			heads++
			zhtest.AssertFalse(t, route.Implicit)
		}
		if route.Pattern == "/users/{id}" && route.Method == http.MethodHead {
			zhtest.AssertTrue(t, route.Implicit)
		}
	}
	zhtest.AssertEqual(t, 1, heads)
}

func TestServer_MetricsUsesRoutePattern(t *testing.T) {
	app := New(Config{
		Metrics: metrics.Config{
			Enabled:    new(true),
			ServerAddr: new(""),
		},
	})

	app.GET("/users/{id}", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.JSON(w, http.StatusOK, M{"id": Param(r, "id")})
	}))

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/users/42", nil))
	zhtest.AssertEqual(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	body := w.Body.String()
	zhtest.AssertContains(t, body, `path="/users/{id}"`)
	zhtest.AssertNotContains(t, body, `path="/users/42"`)
}
