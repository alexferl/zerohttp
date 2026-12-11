package zerohttp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func serveRequest(t *testing.T, router Router, method, path string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

// TestRouter_RouteSemantics_Subtree covers trailing-slash subtree patterns
// using the same cases as net/http's ServeMux tests: the subtree matches every
// path below it, other methods receive 405 instead of 404, and the slashless
// form redirects to the subtree pattern.
func TestRouter_RouteSemantics_Subtree(t *testing.T) {
	router := NewRouter()
	router.GET("/sub/", testHandler("subtree"))

	rec := serveRequest(t, router, http.MethodGet, "/sub/a/b")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("subtree")

	rec = serveRequest(t, router, http.MethodGet, "/sub/")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("subtree")

	rec = serveRequest(t, router, http.MethodGet, "/sub")
	zhtest.AssertWith(t, rec).Status(http.StatusTemporaryRedirect)
	zhtest.AssertEqual(t, "/sub/", rec.Header().Get("Location"))

	rec = serveRequest(t, router, http.MethodPost, "/sub/a/b")
	zhtest.AssertWith(t, rec).Status(http.StatusMethodNotAllowed)
	zhtest.AssertEqual(t, "GET, HEAD, OPTIONS", rec.Header().Get(httpx.HeaderAllow))

	rec = serveRequest(t, router, http.MethodOptions, "/sub/a/b")
	zhtest.AssertWith(t, rec).Status(http.StatusNoContent)
	zhtest.AssertEqual(t, "GET, HEAD, OPTIONS", rec.Header().Get(httpx.HeaderAllow))

	pattern, ok := router.RoutePatternPath(http.MethodGet, "/sub/a/b")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/sub/", pattern)

	_, ok = router.RoutePatternPath(http.MethodPost, "/sub/a/b")
	zhtest.AssertFalse(t, ok)

	pattern, ok = router.RoutePatternPath(http.MethodOptions, "/sub/a/b")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/sub/", pattern)
}

// TestRouter_RouteSemantics_EndAnchor covers {$}. It matches only the end of
// the path and is not a parameter or wildcard.
func TestRouter_RouteSemantics_EndAnchor(t *testing.T) {
	router := NewRouter()
	router.GET("/exact/{$}", testHandler("exact"))

	rec := serveRequest(t, router, http.MethodGet, "/exact/")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("exact")

	rec = serveRequest(t, router, http.MethodGet, "/exact")
	zhtest.AssertWith(t, rec).Status(http.StatusTemporaryRedirect)
	zhtest.AssertEqual(t, "/exact/", rec.Header().Get("Location"))

	rec = serveRequest(t, router, http.MethodGet, "/exact/x")
	zhtest.AssertWith(t, rec).Status(http.StatusNotFound)

	rec = serveRequest(t, router, http.MethodPost, "/exact/")
	zhtest.AssertWith(t, rec).Status(http.StatusMethodNotAllowed)
	zhtest.AssertEqual(t, "GET, HEAD, OPTIONS", rec.Header().Get(httpx.HeaderAllow))

	pattern, ok := router.RoutePatternPath(http.MethodGet, "/exact/")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/exact/{$}", pattern)

	_, ok = router.RoutePatternPath(http.MethodGet, "/exact/x")
	zhtest.AssertFalse(t, ok)

	_, ok = router.RoutePatternPath(http.MethodPost, "/exact/")
	zhtest.AssertFalse(t, ok)
}

// TestRouter_RouteSemantics_Root covers the root route, registered internally
// as "METHOD /{$}", and the {$} mapping back to the public "/" pattern.
func TestRouter_RouteSemantics_Root(t *testing.T) {
	router := NewRouter()
	router.GET("/", testHandler("home"))

	rec := serveRequest(t, router, http.MethodGet, "/")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("home")

	rec = serveRequest(t, router, http.MethodGet, "/other")
	zhtest.AssertWith(t, rec).Status(http.StatusNotFound)

	rec = serveRequest(t, router, http.MethodPost, "/")
	zhtest.AssertWith(t, rec).Status(http.StatusMethodNotAllowed)
	zhtest.AssertEqual(t, "GET, HEAD, OPTIONS", rec.Header().Get(httpx.HeaderAllow))

	pattern, ok := router.RoutePatternPath(http.MethodGet, "/")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/", pattern)

	_, ok = router.RoutePatternPath(http.MethodGet, "/other")
	zhtest.AssertFalse(t, ok)
}

// TestRouter_RouteSemantics_Wildcards covers single-segment parameters and
// multi-segment wildcards, including their 404/405 decisions.
func TestRouter_RouteSemantics_Wildcards(t *testing.T) {
	router := NewRouter()
	router.GET("/files/{path...}", testHandler("file"))
	router.GET("/users/{id}", testHandler("user"))

	rec := serveRequest(t, router, http.MethodGet, "/files/")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("file")

	rec = serveRequest(t, router, http.MethodGet, "/files/a/b/c")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("file")

	rec = serveRequest(t, router, http.MethodPost, "/files/a")
	zhtest.AssertWith(t, rec).Status(http.StatusMethodNotAllowed)

	rec = serveRequest(t, router, http.MethodGet, "/users/42")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("user")

	rec = serveRequest(t, router, http.MethodGet, "/users/42/posts")
	zhtest.AssertWith(t, rec).Status(http.StatusNotFound)

	rec = serveRequest(t, router, http.MethodPost, "/users/42")
	zhtest.AssertWith(t, rec).Status(http.StatusMethodNotAllowed)

	pattern, ok := router.RoutePatternPath(http.MethodGet, "/files/a/b")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/files/{path...}", pattern)

	pattern, ok = router.RoutePatternPath(http.MethodGet, "/users/42")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/users/{id}", pattern)

	_, ok = router.RoutePatternPath(http.MethodPost, "/files/a")
	zhtest.AssertFalse(t, ok)
}

// TestRouter_RouteSemantics_CrossMethodOverlap covers R-03: an exact path
// registered for one method must not hide a wildcard route registered for
// another method.
func TestRouter_RouteSemantics_CrossMethodOverlap(t *testing.T) {
	router := NewRouter()
	router.GET("/users/me", testHandler("me"))
	router.GET("/users/{id}", testHandler("get-user"))
	router.POST("/users/{uid}", testHandler("post-user"))

	rec := serveRequest(t, router, http.MethodGet, "/users/me")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("me")

	rec = serveRequest(t, router, http.MethodPost, "/users/me")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("post-user")

	rec = serveRequest(t, router, http.MethodPut, "/users/me")
	zhtest.AssertWith(t, rec).Status(http.StatusMethodNotAllowed)
	zhtest.AssertEqual(t, "GET, HEAD, OPTIONS, POST", rec.Header().Get(httpx.HeaderAllow))

	pattern, ok := router.RoutePatternPath(http.MethodGet, "/users/me")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/users/me", pattern)

	pattern, ok = router.RoutePatternPath(http.MethodPost, "/users/me")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/users/{uid}", pattern)

	_, ok = router.RoutePatternPath(http.MethodPut, "/users/me")
	zhtest.AssertFalse(t, ok)
}

// TestRouter_RoutePattern_Request verifies that RoutePattern prefers the
// pattern ServeMux matched and resolves implicit HEAD and OPTIONS requests.
func TestRouter_RoutePattern_Request(t *testing.T) {
	router := NewRouter()

	var introspected string
	var introspectedOK bool
	router.GET("/users/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		introspected, introspectedOK = router.RoutePattern(r)
		w.WriteHeader(http.StatusOK)
	}))
	router.GET("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	before := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	pattern, ok := router.RoutePattern(before)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/users/{id}", pattern)

	rec := serveRequest(t, router, http.MethodGet, "/users/42")
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertTrue(t, introspectedOK)
	zhtest.AssertEqual(t, "/users/{id}", introspected)

	pattern, ok = router.RoutePattern(httptest.NewRequest(http.MethodHead, "/users/42", nil))
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/users/{id}", pattern)

	pattern, ok = router.RoutePattern(httptest.NewRequest(http.MethodOptions, "/users/42", nil))
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/users/{id}", pattern)

	unmatched := httptest.NewRequest(http.MethodGet, "/missing", nil)
	_, ok = router.RoutePattern(unmatched)
	zhtest.AssertFalse(t, ok)

	// A request handled by the router's catch-all has the bare "/" pattern,
	// which is not a registered route.
	unmatched.Pattern = "/"
	_, ok = router.RoutePattern(unmatched)
	zhtest.AssertFalse(t, ok)
}

// TestRouter_RoutePattern_RequestAfterDispatch covers the root pattern mapping:
// ServeMux reports "GET /{$}" but introspection reports the registered "/".
func TestRouter_RoutePattern_RequestAfterDispatch(t *testing.T) {
	router := NewRouter()

	var introspected string
	var introspectedOK bool
	router.GET("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		introspected, introspectedOK = router.RoutePattern(r)
		w.WriteHeader(http.StatusOK)
	}))

	rec := serveRequest(t, router, http.MethodGet, "/")
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertTrue(t, introspectedOK)
	zhtest.AssertEqual(t, "/", introspected)
}
