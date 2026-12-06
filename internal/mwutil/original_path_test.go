package mwutil

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alexferl/zerohttp/zhtest"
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
