package metrics

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alexferl/zerohttp/zhtest"
)

func TestMiddleware_RoutePattern(t *testing.T) {
	reg := NewRegistry()
	cfg := Config{
		DurationBuckets: []float64{0.001},
		SizeBuckets:     []float64{100},
		// PathLabelFunc is the fallback when RoutePattern has no match.
		PathLabelFunc: func(string) string { return "fallback" },
		RoutePattern: func(method, path string) (string, bool) {
			if method == http.MethodGet && path == "/users/42" {
				return "/users/{id}", true
			}
			return "", false
		},
	}

	middleware := NewMiddleware(reg, cfg)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	wrapped := middleware(handler)

	wrapped.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/users/42", nil))
	wrapped.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/other", nil))

	families := reg.Gather()

	var requestCounter *MetricFamily
	for _, f := range families {
		if f.Name == "http_requests_total" {
			requestCounter = &f
			break
		}
	}
	zhtest.AssertNotNil(t, requestCounter)

	paths := make(map[string]bool)
	for _, m := range requestCounter.Metrics {
		paths[m.Labels["path"]] = true
	}

	zhtest.AssertTrue(t, paths["/users/{id}"])
	zhtest.AssertTrue(t, paths["fallback"])
	zhtest.AssertFalse(t, paths["/users/42"])
}
