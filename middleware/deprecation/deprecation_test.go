package deprecation

import (
	"net/http"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/zhtest"
)

func TestDeprecation_Headers(t *testing.T) {
	deprecated := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sunset := time.Date(2026, 6, 1, 12, 30, 0, 0, time.UTC)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("OK"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/v1/users").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		Deprecation: deprecated,
		Sunset:      sunset,
		Link:        "https://example.com/deprecations/v1-users",
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK).Body("OK")
	zhtest.AssertWith(t, w).Header(httpx.HeaderDeprecation, "@1767225600")
	zhtest.AssertWith(t, w).Header(httpx.HeaderSunset, "Mon, 01 Jun 2026 12:30:00 GMT")
	zhtest.AssertWith(t, w).Header(httpx.HeaderLink, `<https://example.com/deprecations/v1-users>; rel="deprecation"`)
}

func TestDeprecation_EmptyConfig(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("OK"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderDeprecation)
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderSunset)
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderLink)
}

func TestDeprecation_OnlyDeprecation(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		Deprecation: time.Unix(1000, 0),
	}), handler, req)

	zhtest.AssertWith(t, w).Header(httpx.HeaderDeprecation, "@1000")
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderSunset)
}

func TestDeprecation_OnlySunset(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		Sunset: time.Unix(1000, 0),
	}), handler, req)

	zhtest.AssertWith(t, w).Header(httpx.HeaderSunset, "Thu, 01 Jan 1970 00:16:40 GMT")
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderDeprecation)
}

func TestDeprecation_PreservesExistingLink(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add(httpx.HeaderLink, `</next>; rel="next"`)
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		Link: "https://example.com/deprecated",
	}), handler, req)

	links := w.Header().Values(httpx.HeaderLink)
	zhtest.AssertEqual(t, 2, len(links))
	zhtest.AssertEqual(t, `<https://example.com/deprecated>; rel="deprecation"`, links[0])
	zhtest.AssertEqual(t, `</next>; rel="next"`, links[1])
}

func TestDeprecation_ExcludedPaths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	req := zhtest.NewRequest(http.MethodGet, "/health").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		Deprecation:   time.Unix(1000, 0),
		ExcludedPaths: []string{"/health"},
	}), handler, req)

	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderDeprecation)
}

func TestDeprecation_IncludedPaths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

	req := zhtest.NewRequest(http.MethodGet, "/api/users").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		Deprecation:   time.Unix(1000, 0),
		IncludedPaths: []string{"/api/"},
	}), handler, req)
	zhtest.AssertWith(t, w).HeaderExists(httpx.HeaderDeprecation)

	req = zhtest.NewRequest(http.MethodGet, "/other").Build()
	w = zhtest.TestMiddlewareWithHandler(New(Config{
		Deprecation:   time.Unix(1000, 0),
		IncludedPaths: []string{"/api/"},
	}), handler, req)
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderDeprecation)
}

func TestDeprecation_ExcludedFunc(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	req := zhtest.NewRequest(http.MethodGet, "/").WithHeader("X-Skip", "1").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		Deprecation:  time.Unix(1000, 0),
		ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip") == "1" },
	}), handler, req)

	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderDeprecation)
}

func TestDeprecation_PathConfigConflict(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{
			ExcludedPaths: []string{"/a"},
			IncludedPaths: []string{"/b"},
		})
	})
}

func TestFormatDeprecation(t *testing.T) {
	zhtest.AssertEqual(t, "@0", FormatDeprecation(time.Unix(0, 0)))
	zhtest.AssertEqual(t, "@1767225600", FormatDeprecation(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
}

func TestFormatSunset(t *testing.T) {
	zhtest.AssertEqual(t, "Thu, 01 Jan 1970 00:00:00 GMT", FormatSunset(time.Unix(0, 0)))
}
