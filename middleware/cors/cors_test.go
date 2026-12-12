package cors

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCORSSimpleRequest(t *testing.T) {
	tests := []struct {
		origin       string
		method       string
		expectOrigin string
		expectNext   bool
	}{
		{"https://example.com", http.MethodGet, "*", true},
		{"", http.MethodGet, "", true},
		{"https://api.example.com", http.MethodPost, "*", true},
	}
	mw := New()
	for _, tt := range tests {
		t.Run(tt.origin+"-"+tt.method, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/test", nil)
			if tt.origin != "" {
				req.Header.Set(httpx.HeaderOrigin, tt.origin)
			}
			rr := httptest.NewRecorder()
			called := false
			mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, called)
			zhtest.AssertWith(t, rr).Header(httpx.HeaderAccessControlAllowOrigin, tt.expectOrigin)
		})
	}
}

func TestCORSPreflightRequest(t *testing.T) {
	tests := []struct {
		name, origin, method, headers string
		expectCode                    int
		expectNext                    bool
		checkProblemDetail            bool
		checkAllowHeader              bool
	}{
		{"valid", "https://example.com", http.MethodPost, httpx.HeaderContentType, http.StatusNoContent, false, false, false},
		{"multiple headers", "https://example.com", http.MethodPut, "Content-Type, Authorization", http.StatusNoContent, false, false, false},
		{"bad method", "https://example.com", http.MethodTrace, "", http.StatusMethodNotAllowed, false, true, true},
		{"bad header", "https://example.com", http.MethodPost, "X-Custom-Header", http.StatusForbidden, false, true, false},
		{"no origin", "", http.MethodPost, httpx.HeaderContentType, http.StatusOK, true, false, false},
	}
	mw := New()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodOptions, "/test", nil)
			if tt.origin != "" {
				req.Header.Set(httpx.HeaderOrigin, tt.origin)
			}
			if tt.method != "" {
				req.Header.Set(httpx.HeaderAccessControlRequestMethod, tt.method)
			}
			if tt.headers != "" {
				req.Header.Set(httpx.HeaderAccessControlRequestHeaders, tt.headers)
			}
			rr := httptest.NewRecorder()
			called := false
			mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
			})).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, called)
			zhtest.AssertWith(t, rr).Status(tt.expectCode)

			if tt.checkProblemDetail {
				// Test JSON response with Accept header
				req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
				rr = httptest.NewRecorder()
				mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)
				zhtest.AssertWith(t, rr).IsProblemDetail()

				// Test plain text response without Accept header
				req = httptest.NewRequest(http.MethodOptions, "/test", nil)
				if tt.origin != "" {
					req.Header.Set(httpx.HeaderOrigin, tt.origin)
				}
				if tt.method != "" {
					req.Header.Set(httpx.HeaderAccessControlRequestMethod, tt.method)
				}
				if tt.headers != "" {
					req.Header.Set(httpx.HeaderAccessControlRequestHeaders, tt.headers)
				}
				rr = httptest.NewRecorder()
				mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)
				zhtest.AssertWith(t, rr).Header(httpx.HeaderContentType, "application/problem+json")
			}
			if tt.checkAllowHeader {
				zhtest.AssertWith(t, rr).HeaderExists("Allow")
			}
		})
	}
}

func TestCORSCustomOrigins(t *testing.T) {
	tests := []struct {
		origin, expectOrigin string
	}{
		{"https://example.com", "https://example.com"},
		{"https://api.example.com", "https://api.example.com"},
		{"https://evil.com", ""},
		{"HTTPS://EXAMPLE.COM", "HTTPS://EXAMPLE.COM"},
	}
	mw := New(Config{AllowedOrigins: []string{"https://example.com", "https://api.example.com"}})
	for _, tt := range tests {
		t.Run(tt.origin, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderOrigin, tt.origin)
			rr := httptest.NewRecorder()
			mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Header(httpx.HeaderAccessControlAllowOrigin, tt.expectOrigin)
		})
	}
}

func TestCORSOriginNormalization(t *testing.T) {
	mw := New(Config{AllowedOrigins: []string{
		"https://example.com:443",
		"http://api.example.com:80/",
		"https://[::1]:443",
		"null",
	}})

	tests := []struct {
		origin  string
		allowed bool
	}{
		{"https://example.com", true},
		{"https://example.com:443", true},
		{"HTTPS://EXAMPLE.COM", true},
		{"http://api.example.com", true},
		{"http://api.example.com:80", true},
		{"https://[::1]", true},
		{"https://[::1]:443", true},
		{"null", true},
		{"https://example.com.evil.com", false},
		{"https://example.com/path", false},
		{"not-an-origin", false},
	}

	for _, tt := range tests {
		t.Run(tt.origin, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderOrigin, tt.origin)
			rr := httptest.NewRecorder()
			mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			got := rr.Header().Get(httpx.HeaderAccessControlAllowOrigin)
			if tt.allowed {
				zhtest.AssertEqual(t, tt.origin, got)
			} else {
				zhtest.AssertEqual(t, "", got)
			}
		})
	}
}

func TestCORSRejectsInvalidAllowedOrigin(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{AllowedOrigins: []string{"not-an-origin"}})
	})
	zhtest.AssertPanic(t, func() {
		_ = New(Config{AllowedOrigins: []string{"https://example.com/path"}})
	})
}

func TestCORSNoOriginOptionsAlwaysPassesThrough(t *testing.T) {
	mw := New()
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	rr := httptest.NewRecorder()
	called := false
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	zhtest.AssertTrue(t, called)
	zhtest.AssertWith(t, rr).Status(http.StatusOK)
	zhtest.AssertEqual(t, "", rr.Header().Get(httpx.HeaderAccessControlAllowOrigin))
}

func TestCORSCredentials(t *testing.T) {
	mw := New(Config{
		AllowedOrigins:   []string{"https://example.com"},
		AllowCredentials: true,
	})
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://example.com")
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).
		Header(httpx.HeaderAccessControlAllowOrigin, "https://example.com").
		Header(httpx.HeaderAccessControlAllowCredentials, "true")
}

func TestCORSCredentialsWithWildcard(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		_ = New(Config{
			AllowedOrigins:   []string{"*"},
			AllowCredentials: true,
		})
	}, "AllowCredentials cannot be used with wildcard AllowedOrigins")
}

func TestCORSExposedHeaders(t *testing.T) {
	mw := New(Config{ExposedHeaders: []string{"X-Total-Count", "X-Page-Count"}})
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://example.com")
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Header(httpx.HeaderAccessControlExposeHeaders, "X-Total-Count, X-Page-Count")
}

func TestCORSOptionsPassthrough(t *testing.T) {
	mw := New(Config{OptionsPassthrough: true})
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://example.com")
	req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodPost)
	rr := httptest.NewRecorder()
	called := false
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	zhtest.AssertTrue(t, called)
	zhtest.AssertWith(t, rr).Status(http.StatusOK)
}

func TestCORSExcludedPaths(t *testing.T) {
	tests := []struct {
		path       string
		expectCORS bool
	}{
		{"/skip-cors", false},
		{"/no-cors", false},
		{"/api/users", true},
	}
	mw := New(Config{ExcludedPaths: []string{"/skip-cors", "/no-cors"}})
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set(httpx.HeaderOrigin, "https://example.com")
			rr := httptest.NewRecorder()
			mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			corsOrigin := rr.Header().Get(httpx.HeaderAccessControlAllowOrigin)
			if tt.expectCORS {
				zhtest.AssertNotEmpty(t, corsOrigin)
			} else {
				zhtest.AssertEmpty(t, corsOrigin)
			}
		})
	}
}

func TestCORSCustomConfig(t *testing.T) {
	mw := New(Config{
		AllowedOrigins: []string{"https://myapp.com"},
		AllowedMethods: []string{http.MethodGet, http.MethodPost},
		AllowedHeaders: []string{httpx.HeaderContentType},
		MaxAge:         new(3600),
	})
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://myapp.com")
	req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodPost)
	req.Header.Set(httpx.HeaderAccessControlRequestHeaders, httpx.HeaderContentType)
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).
		Status(http.StatusNoContent).
		Header(httpx.HeaderAccessControlAllowOrigin, "https://myapp.com").
		Header(httpx.HeaderAccessControlAllowMethods, "GET, POST").
		Header(httpx.HeaderAccessControlMaxAge, "3600")
}

func TestCORSNilConfig(t *testing.T) {
	mw := New(Config{
		AllowedOrigins: nil,
		AllowedMethods: nil,
		AllowedHeaders: nil,
	})
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://example.com")
	req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodGet)
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).
		Status(http.StatusNoContent).
		Header(httpx.HeaderAccessControlAllowOrigin, "*")

	zhtest.AssertContains(t, rr.Header().Get(httpx.HeaderAccessControlAllowMethods), http.MethodGet)
}

func TestCORSNilExcludedPathsFallback(t *testing.T) {
	mw := New(Config{ExcludedPaths: nil})
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://example.com")
	rr := httptest.NewRecorder()
	called := false
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	zhtest.AssertTrue(t, called)
	zhtest.AssertWith(t, rr).Header(httpx.HeaderAccessControlAllowOrigin, "*")
}

func TestCORSZeroMaxAgeDisablesCaching(t *testing.T) {
	mw := New(Config{MaxAge: new(0)})
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://example.com")
	req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodGet)
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Header(httpx.HeaderAccessControlMaxAge, "0")
}

func TestCORSNoOriginOptionsPassthrough(t *testing.T) {
	mw := New(Config{OptionsPassthrough: true})
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	rr := httptest.NewRecorder()
	called := false
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	zhtest.AssertTrue(t, called)
	zhtest.AssertWith(t, rr).Status(http.StatusOK)
}

func TestCORSDisallowedOriginOptionsPassthrough(t *testing.T) {
	mw := New(Config{
		AllowedOrigins:     []string{"https://allowed.com"},
		OptionsPassthrough: true,
	})
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://notallowed.com")
	req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodPost)
	rr := httptest.NewRecorder()
	called := false
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	zhtest.AssertTrue(t, called)
	zhtest.AssertWith(t, rr).Status(http.StatusOK)
}

func TestCORSDisallowedOriginNoPassthrough(t *testing.T) {
	mw := New(Config{AllowedOrigins: []string{"https://allowed.com"}})
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://notallowed.com")
	req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodPost)
	rr := httptest.NewRecorder()
	called := false
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	})).ServeHTTP(rr, req)

	zhtest.AssertFalse(t, called)
	zhtest.AssertWith(t, rr).Status(http.StatusNoContent)
}

func TestCORS_Metrics(t *testing.T) {
	reg := metrics.NewRegistry()
	mw := New(Config{
		AllowedOrigins: []string{"https://allowed.com"},
	})

	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	wrapped := metricsMw(handler)

	// Test preflight request
	req1 := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req1.Header.Set(httpx.HeaderOrigin, "https://allowed.com")
	req1.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodPost)
	rr1 := httptest.NewRecorder()
	wrapped.ServeHTTP(rr1, req1)

	zhtest.AssertEqual(t, http.StatusNoContent, rr1.Code)

	// Test allowed origin
	req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req2.Header.Set(httpx.HeaderOrigin, "https://allowed.com")
	rr2 := httptest.NewRecorder()
	wrapped.ServeHTTP(rr2, req2)

	zhtest.AssertEqual(t, http.StatusOK, rr2.Code)

	// Test rejected origin
	req3 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req3.Header.Set(httpx.HeaderOrigin, "https://rejected.com")
	rr3 := httptest.NewRecorder()
	wrapped.ServeHTTP(rr3, req3)

	zhtest.AssertEqual(t, http.StatusOK, rr3.Code)

	// Check metrics
	families := reg.Gather()

	var preflightCounter *metrics.MetricFamily
	var originCounter *metrics.MetricFamily
	for _, f := range families {
		switch f.Name {
		case "cors_preflight_requests_total":
			preflightCounter = &f
		case "cors_requests_total":
			originCounter = &f
		}
	}

	zhtest.AssertNotNil(t, preflightCounter)
	zhtest.AssertNotNil(t, originCounter)

	// Should have 1 preflight
	preflightTotal := 0
	for _, m := range preflightCounter.Metrics {
		preflightTotal = int(m.Counter)
	}
	zhtest.AssertEqual(t, 1, preflightTotal)

	// Should have 1 allowed and 1 rejected
	allowed, rejected := 0, 0
	for _, m := range originCounter.Metrics {
		switch m.Labels["origin"] {
		case "allowed":
			allowed = int(m.Counter)
		case "rejected":
			rejected = int(m.Counter)
		}
	}
	zhtest.AssertEqual(t, 1, allowed)
	zhtest.AssertEqual(t, 1, rejected)
}

func TestCORSAllowOriginFunc(t *testing.T) {
	tests := []struct {
		name          string
		origin        string
		validator     OriginValidator
		expectAllowed bool
		expectVary    bool
	}{
		{
			name:   "allowed by function",
			origin: "https://app.example.com",
			validator: func(origin string) bool {
				return strings.HasSuffix(origin, ".example.com")
			},
			expectAllowed: true,
			expectVary:    true,
		},
		{
			name:   "rejected by function",
			origin: "https://evil.com",
			validator: func(origin string) bool {
				return strings.HasSuffix(origin, ".example.com")
			},
			expectAllowed: false,
			expectVary:    true,
		},
		{
			name:   "function takes precedence over allowed origins",
			origin: "https://other.com",
			validator: func(origin string) bool {
				return origin == "https://other.com"
			},
			expectAllowed: true,
			expectVary:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mw := New(Config{
				AllowedOrigins:  []string{"https://example.com"}, // Should be ignored when AllowOriginFunc is set
				AllowOriginFunc: tt.validator,
			})

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderOrigin, tt.origin)
			rr := httptest.NewRecorder()

			mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			varyHeader := rr.Header().Get(httpx.HeaderVary)
			if tt.expectVary {
				zhtest.AssertEqual(t, httpx.HeaderOrigin, varyHeader)
			} else {
				zhtest.AssertNotEqual(t, httpx.HeaderOrigin, varyHeader)
			}

			allowOrigin := rr.Header().Get(httpx.HeaderAccessControlAllowOrigin)
			if tt.expectAllowed {
				zhtest.AssertNotEmpty(t, allowOrigin)
			} else {
				zhtest.AssertEmpty(t, allowOrigin)
			}
		})
	}
}

func TestCORSCustomOriginFuncWithCredentials(t *testing.T) {
	mw := New(Config{
		AllowCredentials: true,
		AllowOriginFunc: func(origin string) bool {
			return strings.HasPrefix(origin, "https://")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://app.example.com")
	rr := httptest.NewRecorder()

	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	// When credentials are allowed and using custom validator, should echo origin
	zhtest.AssertEqual(t, "https://app.example.com", rr.Header().Get(httpx.HeaderAccessControlAllowOrigin))
	zhtest.AssertEqual(t, "true", rr.Header().Get(httpx.HeaderAccessControlAllowCredentials))
	zhtest.AssertEqual(t, httpx.HeaderOrigin, rr.Header().Get(httpx.HeaderVary))
}

func TestCORSIncludedPaths(t *testing.T) {
	tests := []struct {
		path       string
		expectCORS bool
	}{
		{"/api/users", true},
		{"/api/data", true},
		{"/admin", true},
		{"/health", false},
		{"/metrics", false},
	}
	mw := New(Config{
		IncludedPaths: []string{"/api/", "/admin"},
	})
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set(httpx.HeaderOrigin, "https://example.com")
			rr := httptest.NewRecorder()
			mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			corsOrigin := rr.Header().Get(httpx.HeaderAccessControlAllowOrigin)
			if tt.expectCORS {
				zhtest.AssertNotEmpty(t, corsOrigin)
			} else {
				zhtest.AssertEmpty(t, corsOrigin)
			}
		})
	}
}

func TestCORSBothExcludedAndIncludedPathsPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}

func TestCORS_VaryOrigin(t *testing.T) {
	tests := []struct {
		name           string
		cfg            Config
		expectVary     bool
		expectWildcard bool
	}{
		{
			name:       "specific allowed origin sets Vary",
			cfg:        Config{AllowedOrigins: []string{"https://app.example.com"}},
			expectVary: true,
		},
		{
			name:           "wildcard without credentials does not set Vary",
			cfg:            Config{AllowedOrigins: []string{"*"}},
			expectVary:     false,
			expectWildcard: true,
		},
		{
			name:           "specific origin with credentials echoes origin and sets Vary",
			cfg:            Config{AllowedOrigins: []string{"https://app.example.com"}, AllowCredentials: true},
			expectVary:     true,
			expectWildcard: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mw := New(tt.cfg)
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderOrigin, "https://app.example.com")
			rr := httptest.NewRecorder()

			mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			vary := rr.Header().Get(httpx.HeaderVary)
			if tt.expectVary {
				zhtest.AssertEqual(t, httpx.HeaderOrigin, vary)
			} else {
				zhtest.AssertNotEqual(t, httpx.HeaderOrigin, vary)
			}

			allowOrigin := rr.Header().Get(httpx.HeaderAccessControlAllowOrigin)
			if tt.expectWildcard {
				zhtest.AssertEqual(t, "*", allowOrigin)
			} else {
				zhtest.AssertEqual(t, "https://app.example.com", allowOrigin)
			}
		})
	}
}

func TestCORS_VaryOriginDoesNotDuplicate(t *testing.T) {
	mw := New(Config{AllowedOrigins: []string{"https://app.example.com"}})
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://app.example.com")
	rr := httptest.NewRecorder()

	// An outer middleware sets Vary before CORS runs; CORS must not add a
	// duplicate Origin token.
	outer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add(httpx.HeaderVary, httpx.HeaderOrigin)
		w.Header().Add(httpx.HeaderVary, "Accept-Encoding")
		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(w, r)
	})
	outer.ServeHTTP(rr, req)

	values := rr.Header().Values(httpx.HeaderVary)
	count := 0
	for _, value := range values {
		for token := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), httpx.HeaderOrigin) {
				count++
			}
		}
	}
	zhtest.AssertEqual(t, 1, count)
}

func corsVaryTokens(header http.Header) map[string]bool {
	tokens := make(map[string]bool)
	for _, value := range header.Values(httpx.HeaderVary) {
		for token := range strings.SplitSeq(value, ",") {
			tokens[strings.ToLower(strings.TrimSpace(token))] = true
		}
	}
	return tokens
}

func TestCORS_VaryPreventsSharedCachePoisoning(t *testing.T) {
	mw := New(Config{
		AllowedOrigins: []string{"https://a.example", "https://b.example"},
	})

	for _, origin := range []string{"https://a.example", "https://b.example"} {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderOrigin, origin)
		rr := httptest.NewRecorder()
		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(rr, req)

		zhtest.AssertEqual(t, origin, rr.Header().Get(httpx.HeaderAccessControlAllowOrigin))
		zhtest.AssertTrue(t, corsVaryTokens(rr.Header())[strings.ToLower(httpx.HeaderOrigin)])
	}
}

func TestCORS_AllowOriginFuncWithDefaultWildcardVariesByOrigin(t *testing.T) {
	mw := New(Config{
		AllowOriginFunc: func(origin string) bool {
			return strings.HasSuffix(origin, ".example.com")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://app.example.com")
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	zhtest.AssertTrue(t, corsVaryTokens(rr.Header())[strings.ToLower(httpx.HeaderOrigin)])
	zhtest.AssertEqual(t, "*", rr.Header().Get(httpx.HeaderAccessControlAllowOrigin))
}

func TestCORS_PreflightVaryTokens(t *testing.T) {
	mw := New()
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://example.com")
	req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodPost)
	req.Header.Set(httpx.HeaderAccessControlRequestHeaders, httpx.HeaderContentType)
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)

	tokens := corsVaryTokens(rr.Header())
	for _, token := range []string{
		httpx.HeaderOrigin,
		httpx.HeaderAccessControlRequestMethod,
		httpx.HeaderAccessControlRequestHeaders,
	} {
		zhtest.AssertTrue(t, tokens[strings.ToLower(token)])
	}
}

func TestCORS_WildcardMethods(t *testing.T) {
	mw := New(Config{
		AllowedOrigins: []string{"https://app.example.com"},
		AllowedMethods: []string{"*"},
	})
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://app.example.com")
	req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodTrace)
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).
		Status(http.StatusNoContent).
		Header(httpx.HeaderAccessControlAllowMethods, http.MethodTrace)
	zhtest.AssertTrue(t, corsVaryTokens(rr.Header())[strings.ToLower(httpx.HeaderAccessControlRequestMethod)])
}

func TestCORS_WildcardHeaders(t *testing.T) {
	mw := New(Config{
		AllowedOrigins: []string{"https://app.example.com"},
		AllowedHeaders: []string{"*"},
	})
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://app.example.com")
	req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodPost)
	req.Header.Set(httpx.HeaderAccessControlRequestHeaders, "X-Custom-Header, X-Other-Header")
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).
		Status(http.StatusNoContent).
		Header(httpx.HeaderAccessControlAllowHeaders, "X-Custom-Header, X-Other-Header")
	zhtest.AssertTrue(t, corsVaryTokens(rr.Header())[strings.ToLower(httpx.HeaderAccessControlRequestHeaders)])
}

func TestCORS_WildcardMethodsAndHeadersAllowPreflight(t *testing.T) {
	mw := New(Config{
		AllowedOrigins:   []string{"https://app.example.com"},
		AllowedMethods:   []string{"*"},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
	})
	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set(httpx.HeaderOrigin, "https://app.example.com")
	req.Header.Set(httpx.HeaderAccessControlRequestMethod, http.MethodDelete)
	req.Header.Set(httpx.HeaderAccessControlRequestHeaders, "X-Anything")
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).
		Status(http.StatusNoContent).
		Header(httpx.HeaderAccessControlAllowOrigin, "https://app.example.com").
		Header(httpx.HeaderAccessControlAllowMethods, http.MethodDelete).
		Header(httpx.HeaderAccessControlAllowHeaders, "X-Anything")
}
