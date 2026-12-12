package versioning

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func newTestVersioning() *Versioning {
	return New(Config{
		Current: "v2",
		Versions: []Version{
			{Name: "v1"},
			{Name: "v2"},
		},
	})
}

func versionMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/users", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		_, _ = w.Write([]byte("v1:" + r.URL.Path + ":" + OriginalPath(r)))
	})
	mux.HandleFunc("GET /v2/users", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		_, _ = w.Write([]byte("v2:" + r.URL.Path + ":" + OriginalPath(r)))
	})
	return mux
}

func newMediaTypeVersioning() *Versioning {
	return New(Config{
		Current:   "v2",
		Versions:  []Version{{Name: "v1"}, {Name: "v2"}},
		MediaType: "application/vnd.example.{version}+json",
	})
}

func TestMiddleware_HeaderSelectsVersion(t *testing.T) {
	v := newTestVersioning()
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(DefaultHeader, "1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "v1:/v1/users:/users", rec.Body.String())
	zhtest.AssertEqual(t, DefaultHeader, rec.Header().Get(httpx.HeaderVary))
}

func TestMiddleware_DefaultCurrent(t *testing.T) {
	v := newTestVersioning()
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "v2:/v2/users:/users", rec.Body.String())
}

func TestMiddleware_DoesNotMutateSharedURL(t *testing.T) {
	v := newTestVersioning()

	var innerPath string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		innerPath = r.URL.Path
	})
	handler := v.Middleware()(inner)

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	originalURL := req.URL

	handler.ServeHTTP(httptest.NewRecorder(), req)

	zhtest.AssertEqual(t, "/v2/users", innerPath)
	zhtest.AssertEqual(t, "/users", req.URL.Path)
	zhtest.AssertEqual(t, originalURL, req.URL)
}

func TestMiddleware_ExcludedPaths(t *testing.T) {
	v := New(Config{
		Current:       "v2",
		Versions:      []Version{{Name: "v1"}, {Name: "v2"}},
		ExcludedPaths: []string{"/health", "/metrics/", "/debug*"},
	})

	mux := http.NewServeMux()
	unversioned := func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("unversioned:" + r.URL.Path))
	}
	mux.HandleFunc("GET /health", unversioned)
	mux.HandleFunc("GET /metrics", unversioned)
	mux.HandleFunc("GET /metrics/extra", unversioned)
	mux.HandleFunc("GET /debug/pprof", unversioned)
	mux.HandleFunc("GET /v2/users", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("v2"))
	})

	handler := v.Middleware()(mux)

	tests := []struct {
		name string
		path string
	}{
		{"exact", "/health"},
		{"prefix with trailing slash", "/metrics/extra"},
		{"prefix without trailing slash", "/metrics"},
		{"wildcard", "/debug/pprof"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			// Even an explicit version must not rewrite an excluded path.
			req.Header.Set(DefaultHeader, "v1")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			zhtest.AssertEqual(t, http.StatusOK, rec.Code)
			zhtest.AssertEqual(t, "unversioned:"+tt.path, rec.Body.String())
			zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderVary))
		})
	}

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "v2", rec.Body.String())
	zhtest.AssertEqual(t, DefaultHeader, rec.Header().Get(httpx.HeaderVary))
}

func TestMiddleware_NormalizesPathVersion(t *testing.T) {
	v := newTestVersioning()
	handler := v.Middleware()(versionMux())

	for _, path := range []string{"/V1/users", "/1/users"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		zhtest.AssertEqual(t, "v1:/v1/users:"+path, rec.Body.String())
	}
}

func TestMiddleware_NormalizesPathVersionPreservingEscapedPath(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/items/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("id:" + r.PathValue("id")))
	})

	v := newTestVersioning()
	handler := v.Middleware()(mux)

	req := httptest.NewRequest(http.MethodGet, "/V1/items/a%2Fb", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "id:a/b", rec.Body.String())
}

func TestMiddleware_PathWins(t *testing.T) {
	v := newTestVersioning()
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/v1/users", nil)
	req.Header.Set(DefaultHeader, "2")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "v1:/v1/users:/v1/users", rec.Body.String())
}

func TestMiddleware_UnsupportedVersion(t *testing.T) {
	v := newTestVersioning()
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(DefaultHeader, "3")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusBadRequest, rec.Code)
	body := rec.Body.String()
	zhtest.AssertTrue(t, strings.Contains(body, "Unsupported API version"))
	zhtest.AssertTrue(t, strings.Contains(body, "supported_versions"))
	zhtest.AssertTrue(t, strings.Contains(body, "v1"))
	zhtest.AssertTrue(t, strings.Contains(body, "v2"))
}

func TestMiddleware_RootPath(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("root-v1"))
	})

	v := newTestVersioning()
	handler := v.Middleware()(mux)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(DefaultHeader, "1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "root-v1", rec.Body.String())
}

func TestGroup_PrefixesPathsAndAddsDeprecation(t *testing.T) {
	sunset := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	v := New(Config{
		Current: "v2",
		Versions: []Version{
			{
				Name: "v1",
				Deprecation: Deprecation{
					Since:  time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
					Sunset: sunset,
					Link:   "https://example.com/migrate",
				},
			},
			{Name: "v2"},
		},
	})

	app := zerohttp.New()
	v1 := v.Group(app, "v1")
	v1.GET("/users", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("v1"))
	}))
	v2 := v.Group(app, "v2")
	v2.GET("/users", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("v2"))
	}))

	handler := v.Middleware()(app)

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(DefaultHeader, "1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "v1", rec.Body.String())
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderDeprecation))
	zhtest.AssertEqual(t, sunset.UTC().Format(http.TimeFormat), rec.Header().Get(httpx.HeaderSunset))
	zhtest.AssertTrue(t, strings.Contains(rec.Header().Get(httpx.HeaderLink), `rel="deprecation"`))
}

func TestMiddleware_DeprecationHeadersOnUnmatchedResponses(t *testing.T) {
	sunset := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	v := New(Config{
		Current: "v2",
		Versions: []Version{
			{
				Name: "v1",
				Deprecation: Deprecation{
					Since:  time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
					Sunset: sunset,
					Link:   "https://example.com/migrate",
				},
				Successor: "/v2/users",
			},
			{Name: "v2"},
		},
	})

	app := zerohttp.New()
	v1 := v.Group(app, "v1")
	v1.GET("/users", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("v1"))
	}))

	handler := v.Middleware()(app)

	tests := []struct {
		name       string
		method     string
		path       string
		version    string
		wantStatus int
	}{
		{"auto OPTIONS", http.MethodOptions, "/v1/users", "", http.StatusNoContent},
		{"method not allowed", http.MethodDelete, "/v1/users", "", http.StatusMethodNotAllowed},
		{"not found", http.MethodGet, "/v1/missing", "", http.StatusNotFound},
		{"header negotiation method not allowed", http.MethodDelete, "/users", "v1", http.StatusMethodNotAllowed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.version != "" {
				req.Header.Set(DefaultHeader, tt.version)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			zhtest.AssertEqual(t, tt.wantStatus, rec.Code)
			zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderDeprecation))
			zhtest.AssertEqual(t, sunset.UTC().Format(http.TimeFormat), rec.Header().Get(httpx.HeaderSunset))
			links := strings.Join(rec.Header().Values(httpx.HeaderLink), ",")
			zhtest.AssertTrue(t, strings.Contains(links, `rel="deprecation"`))
			zhtest.AssertTrue(t, strings.Contains(links, `rel="successor-version"`))
		})
	}
}

func TestGroup_RootPath(t *testing.T) {
	v := newTestVersioning()
	app := zerohttp.New()

	v1 := v.Group(app, "v1")
	v1.GET("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("root"))
	}))

	handler := v.Middleware()(app)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(DefaultHeader, "1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "root", rec.Body.String())
}

func TestNew_Panics(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{name: "missing current", cfg: Config{Versions: []Version{{Name: "v1"}}}},
		{name: "no versions", cfg: Config{Current: "v1"}},
		{name: "current not registered", cfg: Config{Current: "v2", Versions: []Version{{Name: "v1"}}}},
		{name: "duplicate version", cfg: Config{Current: "v1", Versions: []Version{{Name: "v1"}, {Name: "1"}}}},
		{name: "invalid version name", cfg: Config{Current: "v1", Versions: []Version{{Name: "v/1"}}}},
		{name: "space in version name", cfg: Config{Current: "v1", Versions: []Version{{Name: "v1 beta"}}}},
		{name: "query in version name", cfg: Config{Current: "v1", Versions: []Version{{Name: "v1?x"}}}},
		{name: "fragment in version name", cfg: Config{Current: "v1", Versions: []Version{{Name: "v1#x"}}}},
		{name: "percent in version name", cfg: Config{Current: "v1", Versions: []Version{{Name: "v1%20"}}}},
		{name: "wildcard in version name", cfg: Config{Current: "v1", Versions: []Version{{Name: "v1*"}}}},
		{name: "brace in version name", cfg: Config{Current: "v1", Versions: []Version{{Name: "v{1}"}}}},
		{name: "dot only", cfg: Config{Current: "v1", Versions: []Version{{Name: "."}}}},
		{name: "double dot only", cfg: Config{Current: "v1", Versions: []Version{{Name: ".."}}}},
		{name: "bare v", cfg: Config{Current: "v1", Versions: []Version{{Name: "v"}}}},
		{name: "unicode version name", cfg: Config{Current: "v1", Versions: []Version{{Name: "v1é"}}}},
		{name: "version name too long", cfg: Config{Current: "v1", Versions: []Version{{Name: "v" + strings.Repeat("1", maxVersionNameLength)}}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertPanic(t, func() {
				New(tt.cfg)
			})
		})
	}
}

func TestNormalizeName(t *testing.T) {
	tests := map[string]string{
		"v1":   "v1",
		"V1":   "v1",
		"1":    "v1",
		" 2 ":  "v2",
		"":     "",
		"beta": "vbeta",
	}
	for input, expected := range tests {
		zhtest.AssertEqual(t, expected, normalizeName(input))
	}
}

func TestMiddleware_AcceptSelectsVersion(t *testing.T) {
	v := newMediaTypeVersioning()
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v1+json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "v1:/v1/users:/users", rec.Body.String())
	zhtest.AssertEqual(t, "application/vnd.example.v1+json", rec.Header().Get(httpx.HeaderContentType))
}

func TestMiddleware_AcceptQuality(t *testing.T) {
	v := newMediaTypeVersioning()
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(httpx.HeaderAccept,
		"application/vnd.example.v1+json;q=0.5, application/vnd.example.v2+json;q=0.9")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "v2:/v2/users:/users", rec.Body.String())
	zhtest.AssertEqual(t, "application/vnd.example.v2+json", rec.Header().Get(httpx.HeaderContentType))
}

func TestMiddleware_AcceptPlainJSONFallsBack(t *testing.T) {
	v := newMediaTypeVersioning()
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "v2:/v2/users:/users", rec.Body.String())
	zhtest.AssertEqual(t, httpx.MIMEApplicationJSON, rec.Header().Get(httpx.HeaderContentType))
}

func TestMiddleware_HeaderWinsOverAccept(t *testing.T) {
	v := newMediaTypeVersioning()
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(DefaultHeader, "1")
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v2+json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "v1:/v1/users:/users", rec.Body.String())
	zhtest.AssertEqual(t, httpx.MIMEApplicationJSON, rec.Header().Get(httpx.HeaderContentType))
}

func TestMiddleware_UnsupportedAccept(t *testing.T) {
	v := newMediaTypeVersioning()
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v3+json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusNotAcceptable, rec.Code)
	body := rec.Body.String()
	zhtest.AssertTrue(t, strings.Contains(body, "Unsupported API media type"))
	zhtest.AssertTrue(t, strings.Contains(body, "supported_media_types"))
	zhtest.AssertTrue(t, strings.Contains(body, "application/vnd.example.v1+json"))
	zhtest.AssertTrue(t, strings.Contains(body, "application/vnd.example.v2+json"))
}

func TestMiddleware_AcceptPreservesContentTypeParameters(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/data", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{}`))
	})

	v := newMediaTypeVersioning()
	handler := v.Middleware()(mux)

	req := httptest.NewRequest(http.MethodGet, "/data", nil)
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v2+json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "application/vnd.example.v2+json; charset=utf-8", rec.Header().Get(httpx.HeaderContentType))
}

func TestMiddleware_AcceptDoesNotRewriteBodylessResponses(t *testing.T) {
	for _, code := range []int{
		http.StatusNoContent,
		http.StatusResetContent,
		http.StatusNotModified,
	} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /v2/status", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, "application/json; charset=utf-8")
				w.WriteHeader(code)
			})

			v := newMediaTypeVersioning()
			handler := v.Middleware()(mux)

			req := httptest.NewRequest(http.MethodGet, "/status", nil)
			req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v2+json")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			zhtest.AssertEqual(t, code, rec.Code)
			zhtest.AssertEqual(t, "application/json; charset=utf-8", rec.Header().Get(httpx.HeaderContentType))
		})
	}
}

func TestMiddleware_AcceptRewritesErrorJSON(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/fail", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	})

	v := newMediaTypeVersioning()
	handler := v.Middleware()(mux)

	req := httptest.NewRequest(http.MethodGet, "/fail", nil)
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v2+json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rec.Code)
	zhtest.AssertEqual(t, "application/vnd.example.v2+json", rec.Header().Get(httpx.HeaderContentType))
}

func TestMiddleware_DefaultErrorStatuses(t *testing.T) {
	tests := []struct {
		name    string
		request func(*http.Request)
		want    int
	}{
		{
			name: "unsupported version header",
			request: func(r *http.Request) {
				r.Header.Set(DefaultHeader, "v9")
			},
			want: http.StatusBadRequest,
		},
		{
			name: "unsupported media type",
			request: func(r *http.Request) {
				r.Header.Set(httpx.HeaderAccept, "application/vnd.example.v9+json")
			},
			want: http.StatusNotAcceptable,
		},
		{
			name: "retired version",
			request: func(r *http.Request) {
				r.Header.Set(DefaultHeader, "v1")
			},
			want: http.StatusGone,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := New(Config{
				Current: "v2",
				Versions: []Version{
					{Name: "v1", Retired: tt.want == http.StatusGone},
					{Name: "v2"},
				},
				MediaType: "application/vnd.example.{version}+json",
			})
			handler := v.Middleware()(versionMux())

			req := httptest.NewRequest(http.MethodGet, "/users", nil)
			tt.request(req)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			zhtest.AssertEqual(t, tt.want, rec.Code)
		})
	}
}

func TestMiddleware_AcceptPreservesProblemContentType(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/errors", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
		_, _ = w.Write([]byte(`{"status":400}`))
	})

	v := newMediaTypeVersioning()
	handler := v.Middleware()(mux)

	req := httptest.NewRequest(http.MethodGet, "/errors", nil)
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v2+json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, httpx.MIMEApplicationProblemJSON, rec.Header().Get(httpx.HeaderContentType))
}

func TestMiddleware_VaryIncludesAccept(t *testing.T) {
	v := newMediaTypeVersioning()
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v1+json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	vary := strings.Join(rec.Header().Values(httpx.HeaderVary), ", ")
	zhtest.AssertTrue(t, strings.Contains(vary, DefaultHeader))
	zhtest.AssertTrue(t, strings.Contains(vary, httpx.HeaderAccept))
}

func TestNew_MediaTypePanics(t *testing.T) {
	tests := []struct {
		name      string
		mediaType string
	}{
		{name: "missing placeholder", mediaType: "application/vnd.example+json"},
		{name: "duplicate placeholder", mediaType: "application/{version}.vnd.{version}+json"},
		{name: "parameters", mediaType: "application/vnd.example.{version}+json; charset=utf-8"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertPanic(t, func() {
				New(Config{
					Current:   "v1",
					Versions:  []Version{{Name: "v1"}},
					MediaType: tt.mediaType,
				})
			})
		})
	}
}

func TestMiddleware_AcceptWithoutContentTypeDoesNotSetVendorType(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/plain", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("plain"))
	})

	v := newMediaTypeVersioning()
	handler := v.Middleware()(mux)

	req := httptest.NewRequest(http.MethodGet, "/plain", nil)
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v2+json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderContentType))
}

func TestMiddleware_RedirectLocationIsRewritten(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/users/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("users"))
	})

	v := newTestVersioning()
	handler := v.Middleware()(mux)

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(DefaultHeader, "2")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusTemporaryRedirect, rec.Code)
	zhtest.AssertEqual(t, "/users/", rec.Header().Get(httpx.HeaderLocation))
}

func TestMiddleware_RetiredPath(t *testing.T) {
	v := New(Config{
		Current: "v2",
		Versions: []Version{
			{Name: "v1", Retired: true, Successor: "/v2"},
			{Name: "v2"},
		},
	})
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/v1/users", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusGone, rec.Code)
	zhtest.AssertTrue(t, strings.Contains(rec.Body.String(), "no longer available"))
	link := rec.Header().Get(httpx.HeaderLink)
	zhtest.AssertTrue(t, strings.Contains(link, `rel="successor-version"`))
}

func TestMiddleware_RetiredHeader(t *testing.T) {
	v := New(Config{
		Current: "v2",
		Versions: []Version{
			{Name: "v1", Retired: true},
			{Name: "v2"},
		},
	})
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(DefaultHeader, "1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusGone, rec.Code)
}

func TestMiddleware_SuccessorLink(t *testing.T) {
	v := New(Config{
		Current: "v2",
		Versions: []Version{
			{Name: "v1", Successor: "/v2"},
			{Name: "v2"},
		},
	})

	app := zerohttp.New()
	v1 := v.Group(app, "v1")
	v1.GET("/users", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("v1"))
	}))

	handler := v.Middleware()(app)
	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(DefaultHeader, "1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertTrue(t, strings.Contains(rec.Header().Get(httpx.HeaderLink), `rel="successor-version"`))
}

func TestMiddleware_DisableHeader(t *testing.T) {
	v := New(Config{
		Current:       "v2",
		Versions:      []Version{{Name: "v1"}, {Name: "v2"}},
		DisableHeader: true,
		MediaType:     "application/vnd.example.{version}+json",
	})
	handler := v.Middleware()(versionMux())

	// API-Version is ignored when header negotiation is disabled.
	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(DefaultHeader, "1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertEqual(t, "v2:/v2/users:/users", rec.Body.String())

	// Accept still negotiates.
	req = httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v1+json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertEqual(t, "v1:/v1/users:/users", rec.Body.String())
}

func TestNew_CurrentRetiredPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{
			Current:  "v1",
			Versions: []Version{{Name: "v1", Retired: true}},
		})
	})
}

func TestGroup_StaticServesAtRoot(t *testing.T) {
	v := newTestVersioning()
	app := zerohttp.New()
	v1 := v.Group(app, "v1")

	fsys := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("index")},
		"app.js":     &fstest.MapFile{Data: []byte("js")},
	}
	v1.Static(fsys, "", zerohttp.StaticConfig{Fallback: true})

	tests := map[string]string{
		"/":           "index",
		"/app.js":     "js",
		"/client/run": "index",
	}
	for path, want := range tests {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		zhtest.AssertEqual(t, want, rec.Body.String())
	}
}

func TestGroup_StaticDirServesAtRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("dir-index"), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}

	v := newTestVersioning()
	app := zerohttp.New()
	v1 := v.Group(app, "v1")
	v1.StaticDir(dir, zerohttp.StaticConfig{})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "dir-index", rec.Body.String())
}

func TestMiddleware_CustomErrorHandler(t *testing.T) {
	var got *Error

	v := New(Config{
		Current:  "v2",
		Versions: []Version{{Name: "v1"}, {Name: "v2"}},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err *Error) {
			got = err
			w.WriteHeader(http.StatusTeapot)
		},
	})
	handler := v.Middleware()(versionMux())

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(DefaultHeader, "3")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusTeapot, rec.Code)
	zhtest.AssertNotNil(t, got)
	zhtest.AssertEqual(t, http.StatusBadRequest, got.Status)
	zhtest.AssertEqual(t, "3", got.RequestedVersion)
}
