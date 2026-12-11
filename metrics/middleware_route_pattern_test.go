package metrics

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestMiddleware_RoutePattern(t *testing.T) {
	reg := NewRegistry()
	cfg := Config{
		DurationBuckets: []float64{0.001},
		SizeBuckets:     []float64{100},
		// PathLabelFunc is the fallback when RoutePattern has no match.
		PathLabelFunc: func(string) string { return "fallback" },
		RoutePattern: func(r *http.Request) (string, bool) {
			if r.Method == http.MethodGet && r.URL.Path == "/users/42" {
				return "/users/{id}", true
			}
			return "", false
		},
	}

	middleware := newTestMiddleware(reg, cfg)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	wrapped := middleware(handler)

	wrapped.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/users/42", nil))
	wrapped.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/other", nil))

	paths := requestPathLabels(reg)

	zhtest.AssertTrue(t, paths["/users/{id}"])
	zhtest.AssertTrue(t, paths[UnmatchedPathLabel])
	zhtest.AssertFalse(t, paths["/users/42"])
	zhtest.AssertFalse(t, paths["fallback"])
}

func TestMiddleware_UnmatchedPathsUseConstant(t *testing.T) {
	reg := NewRegistry()
	cfg := Config{
		DurationBuckets: []float64{0.001},
		SizeBuckets:     []float64{100},
		PathLabelFunc:   func(p string) string { return p },
		RoutePattern: func(r *http.Request) (string, bool) {
			return "", false
		},
	}

	wrapped := newTestMiddleware(reg, cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))

	for _, path := range []string{"/missing-one", "/missing-two", "/random/abc/123"} {
		wrapped.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	paths := requestPathLabels(reg)
	zhtest.AssertLen(t, paths, 1)
	zhtest.AssertTrue(t, paths[UnmatchedPathLabel])
}

func TestMiddleware_HeadUsesGetRoutePattern(t *testing.T) {
	reg := NewRegistry()
	cfg := Config{
		DurationBuckets: []float64{0.001},
		SizeBuckets:     []float64{100},
		PathLabelFunc:   func(p string) string { return p },
		RoutePattern: func(r *http.Request) (string, bool) {
			if r.Method == http.MethodGet && r.URL.Path == "/users/42" {
				return "/users/{id}", true
			}
			return "", false
		},
	}

	wrapped := newTestMiddleware(reg, cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	wrapped.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodHead, "/users/42", nil))

	paths := requestPathLabels(reg)
	zhtest.AssertTrue(t, paths["/users/{id}"])
	zhtest.AssertFalse(t, paths[UnmatchedPathLabel])
	zhtest.AssertFalse(t, paths["/users/42"])
}

func TestMiddleware_UsesRequestPattern(t *testing.T) {
	reg := NewRegistry()
	cfg := Config{
		DurationBuckets: []float64{0.001},
		SizeBuckets:     []float64{100},
		PathLabelFunc:   func(p string) string { return p },
	}

	wrapped := newTestMiddleware(reg, cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ServeMux sets Pattern before invoking the handler.
		r.Pattern = r.Header.Get("X-Test-Pattern")
		w.WriteHeader(http.StatusOK)
	}))

	requests := map[string]string{
		"/users/42":       "GET /users/{id}",
		"/":               "GET /{$}",
		"/not-registered": "GET /not-registered",
	}
	for path, pattern := range requests {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Test-Pattern", pattern)
		wrapped.ServeHTTP(httptest.NewRecorder(), req)
	}

	paths := requestPathLabels(reg)
	zhtest.AssertTrue(t, paths["/users/{id}"])
	zhtest.AssertTrue(t, paths["/"])
	zhtest.AssertTrue(t, paths["/not-registered"])
	zhtest.AssertFalse(t, paths["/users/42"])
}

func requestPathLabels(reg Registry) map[string]bool {
	paths := make(map[string]bool)
	for _, f := range reg.Gather() {
		if f.Name != "http_requests_total" {
			continue
		}
		for _, m := range f.Metrics {
			paths[m.Labels["path"]] = true
		}
	}
	return paths
}
