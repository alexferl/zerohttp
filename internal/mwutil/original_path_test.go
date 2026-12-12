package mwutil

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestOriginalPath(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	zhtest.AssertEqual(t, "/users", OriginalPath(req))

	ctx := WithOriginalPath(req.Context(), "/public/users")
	req = req.WithContext(ctx)
	zhtest.AssertEqual(t, "/public/users", OriginalPath(req))
}

func TestOriginalPathNilURL(t *testing.T) {
	req := &http.Request{}
	zhtest.AssertEqual(t, "/", OriginalPath(req))
}

func TestOriginalPathAfterURLRewrite(t *testing.T) {
	// httptest.NewRequest sets RequestURI, which keeps the client-facing path
	// even when a middleware mutates URL.Path.
	req := httptest.NewRequest(http.MethodGet, "/users?limit=10", nil)
	req.URL.Path = "/v2/users"

	zhtest.AssertEqual(t, "/users", OriginalPath(req))
}

func TestOriginalPathContextWinsOverRequestURI(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req = req.WithContext(WithOriginalPath(req.Context(), "/public/users"))
	req.URL.Path = "/v2/users"

	zhtest.AssertEqual(t, "/public/users", OriginalPath(req))
}

func TestOriginalPathAbsoluteRequestURI(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RequestURI = "http://example.com/users?limit=10"
	req.URL.Path = "/v2/users"

	zhtest.AssertEqual(t, "/users", OriginalPath(req))
}

func TestOriginalPathUnparseableRequestURI(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RequestURI = "://bad"
	req.URL.Path = "/rewritten"

	zhtest.AssertEqual(t, "/rewritten", OriginalPath(req))
}

func TestOriginalPathEncodedRequestURI(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RequestURI = "/public%2Fusers?limit=10"
	req.URL.Path = "/rewritten"

	zhtest.AssertEqual(t, "/public/users", OriginalPath(req))
}

func TestOriginalPathInvalidEscapeFallsBackToURL(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RequestURI = "/bad%zz?limit=10"
	req.URL.Path = "/rewritten"

	zhtest.AssertEqual(t, "/rewritten", OriginalPath(req))
}

func BenchmarkOriginalPathRequestURI(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/users?limit=10", nil)
	req.URL.Path = "/users"

	b.ReportAllocs()
	for b.Loop() {
		_ = OriginalPath(req)
	}
}

func TestEscapedPath(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/public%2Fsecret", nil)
	zhtest.AssertEqual(t, "/public%2Fsecret", EscapedPath(req))

	req = httptest.NewRequest(http.MethodGet, "/users", nil)
	zhtest.AssertEqual(t, "/users", EscapedPath(req))
}

func TestEscapedPathContextWinsOverURLRewrite(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/public%2Fsecret", nil)
	req = req.WithContext(WithEscapedPath(req.Context(), req.URL.EscapedPath()))
	req.URL.Path = "/rewritten"
	req.URL.RawPath = ""

	zhtest.AssertEqual(t, "/public%2Fsecret", EscapedPath(req))
}

func TestEscapedPathNilURL(t *testing.T) {
	req := &http.Request{}
	zhtest.AssertEqual(t, "/", EscapedPath(req))
}

func TestEscapedPathRequestURIFallback(t *testing.T) {
	req := &http.Request{RequestURI: "/public%2Fsecret"}
	zhtest.AssertEqual(t, "/public%2Fsecret", EscapedPath(req))
}
