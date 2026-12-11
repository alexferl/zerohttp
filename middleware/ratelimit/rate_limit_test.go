package ratelimit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestRateLimit_DefaultConfigFallbacks(t *testing.T) {
	tests := []struct {
		name   string
		option func() func(http.Handler) http.Handler
	}{
		{"rate", func() func(http.Handler) http.Handler { return New(Config{Rate: 0}) }},
		{"window", func() func(http.Handler) http.Handler { return New(Config{Window: 0}) }},
		{"algorithm", func() func(http.Handler) http.Handler { return New(Config{Algorithm: ""}) }},
		{"key extractor", func() func(http.Handler) http.Handler { return New(Config{KeyExtractor: nil}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := tt.option()
			req := zhtest.NewRequest(http.MethodGet, "/test").Build()
			w := zhtest.TestMiddleware(m, req)

			zhtest.AssertWith(t, w).Status(http.StatusOK)
		})
	}
}

func TestRateLimitStatusCodeAndMessageDefaults(t *testing.T) {
	m := New(Config{StatusCode: 0, Rate: 1, Window: time.Minute})
	handler := m(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	zhtest.Serve(handler, req)
	// Test JSON response
	req = zhtest.NewRequest(http.MethodGet, "/test").WithHeader("Accept", "application/json").Build()
	w := zhtest.Serve(handler, req)
	zhtest.AssertWith(t, w).Status(http.StatusTooManyRequests).IsProblemDetail().ProblemDetailDetail("Rate limit exceeded")

	// Test plain text response
	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	w = zhtest.Serve(handler, req)
	zhtest.AssertWith(t, w).Status(http.StatusTooManyRequests).Header(httpx.HeaderContentType, "application/problem+json")
}

func TestRateLimitMessageDefaults(t *testing.T) {
	m := New(Config{Message: "", Rate: 1, Window: time.Minute})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	handler := m(next)
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	zhtest.Serve(handler, req) // 1st OK

	// Test JSON response
	req = zhtest.NewRequest(http.MethodGet, "/test").WithHeader("Accept", "application/json").Build()
	w := zhtest.Serve(handler, req)
	zhtest.AssertWith(t, w).IsProblemDetail().ProblemDetailDetail("Rate limit exceeded")

	// Test plain text response
	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	w = zhtest.Serve(handler, req)
	zhtest.AssertWith(t, w).Header(httpx.HeaderContentType, "application/problem+json")
}

func TestRateLimitTokenBucket(t *testing.T) {
	middleware := New(Config{
		Rate:      2,
		Window:    time.Second,
		Algorithm: TokenBucket,
	})
	count := 0
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		w.WriteHeader(http.StatusOK)
	}))
	for i := range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		req.RemoteAddr = "127.0.0.1:12345"
		w := zhtest.Serve(handler, req)

		zhtest.AssertEqual(t, http.StatusOK, w.Code)
		_ = i
	}
	// Test JSON response
	req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("Accept", "application/json").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)
	zhtest.AssertWith(t, w).Status(http.StatusTooManyRequests).IsProblemDetail().ProblemDetailDetail("Rate limit exceeded")

	// Test plain text response
	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w = zhtest.Serve(handler, req)
	zhtest.AssertWith(t, w).Status(http.StatusTooManyRequests).Header(httpx.HeaderContentType, "application/problem+json")

	zhtest.AssertEqual(t, 2, count)
}

func TestRateLimitFixedWindow(t *testing.T) {
	middleware := New(Config{
		Rate:      3,
		Window:    time.Second,
		Algorithm: FixedWindow,
	})
	count := 0
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		w.WriteHeader(http.StatusOK)
	}))
	for i := range 3 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		req.RemoteAddr = "127.0.0.1:12345"
		w := zhtest.Serve(handler, req)

		zhtest.AssertEqual(t, http.StatusOK, w.Code)
		_ = i
	}
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusTooManyRequests)
	zhtest.AssertEqual(t, 3, count)
}

func TestRateLimitSlidingWindow(t *testing.T) {
	m := New(Config{
		Rate:      2,
		Window:    100 * time.Millisecond,
		Algorithm: SlidingWindow,
	})
	handler := m(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	for i := range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").Build()
		req.RemoteAddr = "127.0.0.1:12345"
		w := zhtest.Serve(handler, req)

		zhtest.AssertEqual(t, http.StatusOK, w.Code)
		_ = i
	}
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusTooManyRequests)

	time.Sleep(110 * time.Millisecond)
	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w = zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
}

func TestRateLimitHeaders(t *testing.T) {
	middleware := New(Config{
		Rate:           5,
		Window:         time.Minute,
		Algorithm:      TokenBucket,
		IncludeHeaders: new(true),
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusOK).
		Header("RateLimit-Limit", "5").
		HeaderExists("RateLimit-Remaining").
		HeaderExists("RateLimit-Reset").
		Header("RateLimit-Policy", `"default";q=5;w=60`).
		HeaderNotExists("X-RateLimit-Limit")
}

func TestRateLimitLegacyHeaders(t *testing.T) {
	middleware := New(Config{
		Rate:           5,
		Window:         time.Minute,
		Algorithm:      TokenBucket,
		IncludeHeaders: new(true),
		HeaderStyle:    HeaderStyleLegacy,
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusOK).
		Header("X-RateLimit-Limit", "5").
		HeaderExists("X-RateLimit-Remaining").
		HeaderExists("X-RateLimit-Reset").
		Header("X-RateLimit-Window", "1m0s").
		HeaderNotExists("RateLimit-Limit")
}

func TestRateLimitNoHeaders(t *testing.T) {
	middleware := New(Config{
		Rate:           2,
		Window:         time.Second,
		Algorithm:      TokenBucket,
		IncludeHeaders: new(false),
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	for _, hdr := range []string{
		"X-RateLimit-Limit",
		"X-RateLimit-Remaining",
		"X-RateLimit-Reset",
		"RateLimit-Limit",
		"RateLimit-Remaining",
		"RateLimit-Reset",
		"RateLimit-Policy",
	} {
		zhtest.AssertWith(t, w).HeaderNotExists(hdr)
	}
}

func TestRateLimitCustomKeyExtractor(t *testing.T) {
	middleware := New(Config{
		Rate:      2,
		Window:    time.Second,
		Algorithm: TokenBucket,
		KeyExtractor: func(r *http.Request) string {
			return r.Header.Get("User-ID")
		},
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	// User 1 allowed first two
	for i := range 2 {
		req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("User-ID", "user1").Build()
		w := zhtest.Serve(handler, req)
		zhtest.AssertEqual(t, http.StatusOK, w.Code)
		_ = i
	}
	req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("User-ID", "user1").Build()
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusTooManyRequests)

	req = zhtest.NewRequest(http.MethodGet, "/test").WithHeader("User-ID", "user2").Build()
	w = zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
}

func TestRateLimitExcludedPaths(t *testing.T) {
	middleware := New(Config{
		Rate:          1,
		Window:        time.Second,
		Algorithm:     TokenBucket,
		ExcludedPaths: []string{"/health", "/metrics"},
	})
	count := 0
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		w.WriteHeader(http.StatusOK)
	}))
	for i := range 3 {
		req := zhtest.NewRequest(http.MethodGet, "/health").Build()
		req.RemoteAddr = "127.0.0.1:12345"
		w := zhtest.Serve(handler, req)

		zhtest.AssertEqual(t, http.StatusOK, w.Code)
		_ = i
	}
	zhtest.AssertEqual(t, 3, count)
	req := zhtest.NewRequest(http.MethodGet, "/api").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)

	req = zhtest.NewRequest(http.MethodGet, "/api").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w = zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusTooManyRequests)
}

func TestRateLimitCustomMessage(t *testing.T) {
	middleware := New(Config{
		Rate:       1,
		Window:     time.Second,
		Algorithm:  TokenBucket,
		Message:    "Too many requests, please slow down",
		StatusCode: http.StatusServiceUnavailable,
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	zhtest.Serve(handler, req)

	// Test JSON response
	req = zhtest.NewRequest(http.MethodGet, "/test").WithHeader("Accept", "application/json").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)
	zhtest.AssertWith(t, w).
		Status(http.StatusServiceUnavailable).
		IsProblemDetail().
		ProblemDetailDetail("Too many requests, please slow down").
		HeaderExists("Retry-After")

	// Test plain text response
	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w = zhtest.Serve(handler, req)
	zhtest.AssertWith(t, w).
		Status(http.StatusServiceUnavailable).
		Header(httpx.HeaderContentType, "application/problem+json")
}

func TestIPKeyExtractor(t *testing.T) {
	// X-Forwarded-For is ignored because clients can forge it. Use the realip
	// middleware to rewrite RemoteAddr behind a trusted proxy.
	req := zhtest.NewRequest(http.MethodGet, "/test").WithHeader("X-Forwarded-For", "192.168.1.1").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	key := IPKeyExtractor()(req)
	zhtest.AssertEqual(t, "127.0.0.1", key)
	req = zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	key = IPKeyExtractor()(req)
	zhtest.AssertEqual(t, "127.0.0.1", key)
}

func TestRateLimit_Metrics(t *testing.T) {
	reg := metrics.NewRegistry()
	mw := New(Config{
		Rate:      1,
		Window:    time.Second,
		Algorithm: TokenBucket,
	})

	// Wrap with metrics middleware to provide registry in context
	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})
	wrapped := metricsMw(mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	// First request allowed
	req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req1.RemoteAddr = "127.0.0.1:12345"
	w1 := httptest.NewRecorder()
	wrapped.ServeHTTP(w1, req1)
	zhtest.AssertEqual(t, http.StatusOK, w1.Code)

	// Second request rejected
	req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req2.RemoteAddr = "127.0.0.1:12345"
	w2 := httptest.NewRecorder()
	wrapped.ServeHTTP(w2, req2)
	zhtest.AssertEqual(t, http.StatusTooManyRequests, w2.Code)

	// Check metrics
	families := reg.Gather()
	var counter *metrics.MetricFamily
	for _, f := range families {
		if f.Name == "ratelimit_allowed_total" || f.Name == "ratelimit_rejected_total" {
			counter = &f
			break
		}
	}
	zhtest.AssertNotNil(t, counter)
}

func TestHeaderKeyExtractor(t *testing.T) {
	tests := []struct {
		name        string
		headerName  string
		headerValue string
		expected    string
	}{
		{
			name:        "X-API-Key header present",
			headerName:  "X-API-Key",
			headerValue: "api-key-123",
			expected:    "api-key-123",
		},
		{
			name:        "header missing",
			headerName:  "X-User-ID",
			headerValue: "",
			expected:    "",
		},
		{
			name:        "empty header value",
			headerName:  "X-Auth",
			headerValue: "",
			expected:    "",
		},
		{
			name:        "custom header",
			headerName:  "X-Custom-Key",
			headerValue: "custom-value",
			expected:    "custom-value",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extractor := HeaderKeyExtractor(tt.headerName)
			req := zhtest.NewRequest(http.MethodGet, "/test").Build()
			if tt.headerValue != "" {
				req.Header.Set(tt.headerName, tt.headerValue)
			}

			result := extractor(req)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestContextKeyExtractor(t *testing.T) {
	tests := []struct {
		name         string
		contextKey   string
		contextValue any
		expected     string
	}{
		{
			name:         "string value in context",
			contextKey:   "user_id",
			contextValue: "user123",
			expected:     "user123",
		},
		{
			name:         "integer value in context",
			contextKey:   "user_id",
			contextValue: 456,
			expected:     "",
		},
		{
			name:         "missing key",
			contextKey:   "user_id",
			contextValue: nil,
			expected:     "",
		},
		{
			name:         "different key",
			contextKey:   "tenant_id",
			contextValue: "tenant-abc",
			expected:     "tenant-abc",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extractor := ContextKeyExtractor(tt.contextKey)
			ctx := context.Background()
			if tt.contextValue != nil {
				//nolint:staticcheck // Using string key is acceptable in tests
				ctx = context.WithValue(ctx, tt.contextKey, tt.contextValue)
			}
			req := zhtest.NewRequest(http.MethodGet, "/test").Build().WithContext(ctx)

			result := extractor(req)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestJWTSubjectKeyExtractor(t *testing.T) {
	tests := []struct {
		name     string
		claims   jwtauth.JWTClaims
		expected string
	}{
		{
			name:     "has subject claim",
			claims:   jwtauth.HS256Claims{"sub": "user123"},
			expected: "user123",
		},
		{
			name:     "missing subject claim",
			claims:   jwtauth.HS256Claims{"iss": "my-issuer"},
			expected: "",
		},
		{
			name:     "empty claims",
			claims:   jwtauth.HS256Claims{},
			expected: "",
		},
		{
			name:     "nil claims",
			claims:   nil,
			expected: "",
		},
		{
			name:     "subject as map",
			claims:   map[string]any{"sub": "map-user"},
			expected: "map-user",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extractor := JWTSubjectKeyExtractor()
			ctx := context.WithValue(context.Background(), jwtauth.ClaimsContextKey, tt.claims)
			req := zhtest.NewRequest(http.MethodGet, "/test").Build().WithContext(ctx)

			result := extractor(req)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestCompositeKeyExtractor(t *testing.T) {
	tests := []struct {
		name       string
		extractors []KeyExtractor
		setupReq   func(*http.Request)
		expected   string
	}{
		{
			name: "first extractor returns value",
			extractors: []KeyExtractor{
				func(r *http.Request) string { return "first" },
				func(r *http.Request) string { return "second" },
			},
			setupReq: func(r *http.Request) {},
			expected: "first",
		},
		{
			name: "first empty, second returns value",
			extractors: []KeyExtractor{
				func(r *http.Request) string { return "" },
				func(r *http.Request) string { return "second" },
			},
			setupReq: func(r *http.Request) {},
			expected: "second",
		},
		{
			name: "all empty",
			extractors: []KeyExtractor{
				func(r *http.Request) string { return "" },
				func(r *http.Request) string { return "" },
			},
			setupReq: func(r *http.Request) {},
			expected: "",
		},
		{
			name:       "empty extractors list",
			extractors: []KeyExtractor{},
			setupReq:   func(r *http.Request) {},
			expected:   "",
		},
		{
			name: "realistic: JWT subject then header then IP",
			extractors: []KeyExtractor{
				JWTSubjectKeyExtractor(),
				HeaderKeyExtractor("X-API-Key"),
				IPKeyExtractor(),
			},
			setupReq: func(r *http.Request) {
				r.Header.Set("X-API-Key", "api-123")
				r.RemoteAddr = "192.168.1.1:8080"
			},
			expected: "api-123",
		},
		{
			name: "realistic: JWT empty, falls back to IP",
			extractors: []KeyExtractor{
				JWTSubjectKeyExtractor(),
				IPKeyExtractor(),
			},
			setupReq: func(r *http.Request) {
				r.RemoteAddr = "10.0.0.1:9090"
			},
			expected: "10.0.0.1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extractor := CompositeKeyExtractor(tt.extractors...)
			req := zhtest.NewRequest(http.MethodGet, "/test").Build()
			tt.setupReq(req)

			result := extractor(req)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestIPKeyExtractor_IPv6(t *testing.T) {
	tests := []struct {
		name          string
		remoteAddr    string
		xForwardedFor string
		expected      string
	}{
		{
			name:       "IPv6 localhost",
			remoteAddr: "[::1]:8080",
			expected:   "::1",
		},
		{
			name:       "IPv6 full address",
			remoteAddr: "[2001:db8::1]:443",
			expected:   "2001:db8::1",
		},
		{
			name:          "IPv6 with forged forwarded header",
			remoteAddr:    "[::1]:8080",
			xForwardedFor: "2001:db8::42",
			expected:      "::1",
		},
		{
			name:       "no port",
			remoteAddr: "192.168.1.1",
			expected:   "192.168.1.1",
		},
		{
			name:          "forwarded with multiple IPs is ignored",
			remoteAddr:    "10.0.0.1:1234",
			xForwardedFor: "203.0.113.1, 198.51.100.1, 192.168.1.1",
			expected:      "10.0.0.1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := zhtest.NewRequest(http.MethodGet, "/test").Build()
			req.RemoteAddr = tt.remoteAddr
			if tt.xForwardedFor != "" {
				req.Header.Set(httpx.HeaderXForwardedFor, tt.xForwardedFor)
			}

			extractor := IPKeyExtractor()
			result := extractor(req)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestRateLimit_IncludedPaths(t *testing.T) {
	middleware := New(Config{
		Rate:          1,
		Window:        time.Second,
		Algorithm:     TokenBucket,
		IncludedPaths: []string{"/api/", "/admin"},
	})
	count := 0
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		name       string
		path       string
		wantStatus int
	}{
		{"allowed path - first request", "/api/users", http.StatusOK},
		{"allowed path - rate limited", "/api/users", http.StatusTooManyRequests},
		// Note: /admin shares the same rate limit (same IP), so it's also rate limited
		{"allowed exact path - also rate limited", "/admin", http.StatusTooManyRequests},
		{"non-allowed path - not rate limited 1", "/health", http.StatusOK},
		{"non-allowed path - not rate limited 2", "/health", http.StatusOK},
		{"non-allowed path - not rate limited 3", "/metrics", http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := zhtest.NewRequest(http.MethodGet, tt.path).Build()
			req.RemoteAddr = "127.0.0.1:12345"
			w := zhtest.Serve(handler, req)

			zhtest.AssertEqual(t, tt.wantStatus, w.Code)
		})
	}
}

func TestRateLimit_BothExcludedAndIncludedPathsPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{
			Rate:          1,
			Window:        time.Second,
			Algorithm:     TokenBucket,
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}

func TestRateLimitStandardHeaders(t *testing.T) {
	middleware := New(Config{
		Rate:           5,
		Window:         time.Minute,
		IncludeHeaders: new(true),
		HeaderStyle:    HeaderStyleStandard,
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusOK).
		Header(httpx.HeaderRateLimitLimit, "5").
		HeaderExists(httpx.HeaderRateLimitRemaining).
		HeaderExists(httpx.HeaderRateLimitReset).
		Header(httpx.HeaderRateLimitPolicy, `"default";q=5;w=60`).
		HeaderNotExists(httpx.HeaderXRateLimitLimit)

	reset, err := strconv.Atoi(w.Header().Get(httpx.HeaderRateLimitReset))
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, reset >= 0 && reset <= 60)
}

func TestRateLimitBothHeaderStyles(t *testing.T) {
	middleware := New(Config{
		Rate:           5,
		Window:         time.Minute,
		IncludeHeaders: new(true),
		HeaderStyle:    HeaderStyleBoth,
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).
		Header(httpx.HeaderXRateLimitLimit, "5").
		Header(httpx.HeaderRateLimitLimit, "5").
		Header(httpx.HeaderRateLimitPolicy, `"default";q=5;w=60`)
}

func TestRateLimitStandardHeadersDisabled(t *testing.T) {
	middleware := New(Config{
		Rate:           5,
		Window:         time.Minute,
		IncludeHeaders: new(false),
		HeaderStyle:    HeaderStyleStandard,
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)

	for _, header := range []string{
		httpx.HeaderRateLimitLimit,
		httpx.HeaderRateLimitRemaining,
		httpx.HeaderRateLimitReset,
		httpx.HeaderRateLimitPolicy,
		httpx.HeaderXRateLimitLimit,
	} {
		zhtest.AssertWith(t, w).HeaderNotExists(header)
	}
}

func TestRateLimitUnknownHeaderStyleFallsBackToStandard(t *testing.T) {
	middleware := New(Config{
		Rate:           5,
		Window:         time.Minute,
		IncludeHeaders: new(true),
		HeaderStyle:    "unknown",
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	req.RemoteAddr = "127.0.0.1:12345"
	w := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, w).
		HeaderExists(httpx.HeaderRateLimitLimit).
		HeaderNotExists(httpx.HeaderXRateLimitLimit)
}

func TestPolicyValue(t *testing.T) {
	zhtest.AssertEqual(t, `"default";q=100;w=60`, policyValue("", 100, time.Minute))
	zhtest.AssertEqual(t, `"api";q=10;w=1`, policyValue("api", 10, 0))
	zhtest.AssertEqual(t, `"my \"policy\"";q=1;w=60`, policyValue(`my "policy"`, 1, time.Minute))
}

func TestResetSeconds(t *testing.T) {
	zhtest.AssertEqual(t, int64(0), resetSeconds(time.Now().Add(-time.Second)))
	zhtest.AssertTrue(t, resetSeconds(time.Now().Add(time.Minute)) > 0)
}
