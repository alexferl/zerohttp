package reverseproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// newTestMiddleware creates a proxy and returns its middleware with a cleanup
// function for tests and benchmarks.
func newTestMiddleware(cfg Config) (func(http.Handler) http.Handler, func()) {
	proxy := NewProxy(cfg)
	return proxy.Handler, func() { _ = proxy.Close() }
}

func TestReverseProxy_SingleTarget(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("upstream response: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
	})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zhtest.AssertFail(t, "next handler should not be called")
	})

	mw(next).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("upstream response: /test")
}

func TestReverseProxy_StripPrefix(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("path: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target:      upstream.URL,
		StripPrefix: "/api",
	})

	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("path: /users")
}

func TestReverseProxy_StripPrefixRoot(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("path: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target:      upstream.URL,
		StripPrefix: "/api",
	})

	req := httptest.NewRequest(http.MethodGet, "/api", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("path: /")
}

func TestReverseProxy_AddPrefix(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("path: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target:    upstream.URL,
		AddPrefix: "/v2",
	})

	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("path: /v2/users")
}

func TestReverseProxy_StripAndAddPrefix(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("path: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target:      upstream.URL,
		StripPrefix: "/api",
		AddPrefix:   "/v2",
	})

	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("path: /v2/users")
}

func TestReverseProxy_Rewrite(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("path: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
		Rewrites: []RewriteRule{
			{Pattern: "/old/*", Replacement: "/new/path"},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/old/users", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("path: /new/path")
}

func TestReverseProxy_RewriteCaptures(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("path: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
		Rewrites: []RewriteRule{
			{Pattern: "/old/*/details", Replacement: "/new/$1/info"},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/old/users/details", nil)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("path: /new/users/info")
}

func TestReverseProxy_RewriteCapturesAcrossSegments(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("path: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
		Rewrites: []RewriteRule{
			{Pattern: "/api/v1/*", Replacement: "/api/v2/$1"},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/users/42/details", nil)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("path: /api/v2/users/42/details")
}

func TestReverseProxy_RewriteNonASCIIPattern(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("path: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
		Rewrites: []RewriteRule{
			{Pattern: "/café/*", Replacement: "/new/$1"},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/café/users", nil)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("path: /new/users")
}

func TestReverseProxy_RewriteCaptureWithSuffix(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("path: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
		Rewrites: []RewriteRule{
			{Pattern: "/assets/*", Replacement: "/static/$1_cache"},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/assets/logo.png", nil)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("path: /static/logo.png_cache")
}

func TestHealthCheckURLPreservesTargetPrefix(t *testing.T) {
	target, err := url.Parse("http://example.com/api/v1?token=x")
	zhtest.AssertNoError(t, err)

	got, err := healthCheckURL(target, "/health?deep=true")
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "http://example.com/api/v1/health?deep=true", got)
}

func TestReverseProxy_SetHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Header.Get("X-Custom")))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
		SetHeaders: map[string]string{
			"X-Custom": "custom-value",
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("custom-value")
}

func TestReverseProxy_RemoveHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Remove") == "" {
			_, _ = w.Write([]byte("removed"))
		} else {
			_, _ = w.Write([]byte("present"))
		}
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target:        upstream.URL,
		RemoveHeaders: []string{"X-Remove"},
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Remove", "value")
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("removed")
}

func TestReverseProxy_ForwardHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		xff := r.Header.Get("X-Forwarded-For")
		xfp := r.Header.Get("X-Forwarded-Proto")
		xfh := r.Header.Get("X-Forwarded-Host")
		_, _ = w.Write([]byte(xff + "|" + xfp + "|" + xfh))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target:         upstream.URL,
		ForwardHeaders: new(true),
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "example.com"
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	body := rec.Body.String()
	zhtest.AssertTrue(t, strings.Contains(body, "http"))
	zhtest.AssertTrue(t, strings.Contains(body, "example.com"))
}

func TestReverseProxy_ExcludedPaths(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("upstream"))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target:        upstream.URL,
		ExcludedPaths: []string{"/health", "/metrics"},
	})

	// Test excluded path - should call next handler
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		_, _ = w.Write([]byte("excluded"))
	})

	mw(next).ServeHTTP(rec, req)

	zhtest.AssertTrue(t, nextCalled)
	zhtest.AssertWith(t, rec).Body("excluded")

	// Test non-excluded path - should go to upstream
	req2 := httptest.NewRequest(http.MethodGet, "/api", nil)
	rec2 := httptest.NewRecorder()

	mw(next).ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Body("upstream")
}

func TestReverseProxy_ModifyRequest(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Header.Get("X-Modified")))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
		ModifyRequest: func(r *http.Request) {
			r.Header.Set("X-Modified", "modified-value")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("modified-value")
}

func TestReverseProxy_ModifyResponse(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Original", "original")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("body"))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
		ModifyResponse: func(r *http.Response) error {
			r.Header.Set("X-Modified", "modified")
			return nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Header("X-Modified", "modified")
}

func TestReverseProxy_ErrorHandler(t *testing.T) {
	mw, _ := newTestMiddleware(Config{
		Target: "http://localhost:1",
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("custom error"))
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusServiceUnavailable).Body("custom error")
}

func TestReverseProxy_FallbackHandler(t *testing.T) {
	mw, _ := newTestMiddleware(Config{
		Targets: []Backend{
			{Target: "http://localhost:1", Healthy: new(false)},
		},
		HealthCheckInterval: 0,
		FallbackHandler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("fallback response"))
		}),
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusServiceUnavailable).Body("fallback response")
}

func TestReverseProxy_LoadBalancer_RoundRobin(t *testing.T) {
	upstream1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("backend1"))
	}))
	defer upstream1.Close()

	upstream2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("backend2"))
	}))
	defer upstream2.Close()

	mw, _ := newTestMiddleware(Config{
		Targets: []Backend{
			{Target: upstream1.URL, Healthy: new(true)},
			{Target: upstream2.URL, Healthy: new(true)},
		},
		LoadBalancer: RoundRobin,
	})

	handler := mw(nil)

	// First request
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	// Second request
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	// Both should get responses (we don't know which order due to round-robin)
	body1 := rec1.Body.String()
	body2 := rec2.Body.String()
	zhtest.AssertTrue(t, body1 == "backend1" || body1 == "backend2")
	zhtest.AssertTrue(t, body2 == "backend1" || body2 == "backend2")
}

func TestReverseProxy_LoadBalancer_Random(t *testing.T) {
	upstream1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("backend1"))
	}))
	defer upstream1.Close()

	upstream2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("backend2"))
	}))
	defer upstream2.Close()

	mw, _ := newTestMiddleware(Config{
		Targets: []Backend{
			{Target: upstream1.URL, Healthy: new(true)},
			{Target: upstream2.URL, Healthy: new(true)},
		},
		LoadBalancer: Random,
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	body := rec.Body.String()
	zhtest.AssertTrue(t, body == "backend1" || body == "backend2")
}

func TestReverseProxy_LoadBalancer_LeastConnections(t *testing.T) {
	upstream1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(10 * time.Millisecond)
		_, _ = w.Write([]byte("backend1"))
	}))
	defer upstream1.Close()

	upstream2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("backend2"))
	}))
	defer upstream2.Close()

	mw, _ := newTestMiddleware(Config{
		Targets: []Backend{
			{Target: upstream1.URL, Healthy: new(true)},
			{Target: upstream2.URL, Healthy: new(true)},
		},
		LoadBalancer: LeastConnections,
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestReverseProxy_PanicOnMissingTarget(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{
			Target: "",
		})
	})
}

func TestReverseProxy_PanicOnInvalidURL(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{
			Target: "://invalid-url",
		})
	})
}

func TestReverseProxy_HealthCheck(t *testing.T) {
	var healthy atomic.Bool
	healthy.Store(true)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			if healthy.Load() {
				w.WriteHeader(http.StatusOK)
			} else {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Targets: []Backend{
			{Target: upstream.URL, Healthy: new(true)},
		},
		HealthCheckInterval: 100 * time.Millisecond,
		HealthCheckPath:     "/health",
		HealthCheckTimeout:  1 * time.Second,
	})

	handler := mw(nil)

	// First request should work
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	zhtest.AssertWith(t, rec1).Status(http.StatusOK).Body("ok")

	// Mark backend as unhealthy
	healthy.Store(false)

	// Wait for health check to run
	time.Sleep(200 * time.Millisecond)

	// Now request should fail
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusServiceUnavailable)
}

func TestReverseProxy_HealthCheckDefaultTimeout(t *testing.T) {
	var healthChecks atomic.Int32
	var healthy atomic.Bool
	healthy.Store(true)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			healthChecks.Add(1)
			if healthy.Load() {
				w.WriteHeader(http.StatusOK)
			} else {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	mw, cleanup := newTestMiddleware(Config{
		Targets: []Backend{
			{Target: upstream.URL, Healthy: new(true)},
		},
		HealthCheckInterval: 10 * time.Millisecond,
		HealthCheckPath:     "/health",
		// HealthCheckTimeout keeps its zero default, which must not create an
		// already-expired context for the check.
		FallbackHandler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}),
	})
	defer cleanup()
	handler := mw(nil)

	waitForHealthChecks(t, &healthChecks, 2)

	// At least one check completed, so a zero timeout must have kept the live
	// backend healthy.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("ok")

	// Fail the health endpoint and wait for the backend to be marked unhealthy.
	healthy.Store(false)
	deadline := time.Now().Add(2 * time.Second)
	for {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code == http.StatusServiceUnavailable {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("backend was not marked unhealthy, last status %d", rec.Code)
		}
		time.Sleep(5 * time.Millisecond)
	}

	// The documented fallback handler must answer once no backend is healthy.
	zhtest.AssertEqual(t, http.StatusServiceUnavailable, rec.Code)
}

func waitForHealthChecks(t *testing.T, checks *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if checks.Load() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected at least %d health checks, got %d", want, checks.Load())
}

func TestReverseProxy_FlushInterval(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("response"))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target:        upstream.URL,
		FlushInterval: 100 * time.Millisecond,
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestReverseProxy_CustomTransport(t *testing.T) {
	customTransport := &customTestTransport{
		onRoundTrip: func(r *http.Request) (*http.Response, error) {
			return http.DefaultTransport.RoundTrip(r)
		},
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target:    upstream.URL,
		Transport: customTransport,
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

type customTestTransport struct {
	onRoundTrip func(*http.Request) (*http.Response, error)
}

func (t *customTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.onRoundTrip(r)
}

func TestReverseProxy_WithNextHandler(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("upstream"))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		_, _ = w.Write([]byte("next"))
	})

	mw(next).ServeHTTP(rec, req)

	zhtest.AssertFalse(t, nextCalled)
	zhtest.AssertWith(t, rec).Body("upstream")
}

func TestReverseProxy_NoHealthyBackends(t *testing.T) {
	mw, _ := newTestMiddleware(Config{
		Targets: []Backend{
			{Target: "http://localhost:1", Healthy: new(false)},
		},
		HealthCheckInterval: 0,
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusServiceUnavailable)
}

func TestReverseProxy_ResponseHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Upstream", "value")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusCreated).Header("X-Upstream", "value")
}

func TestReverseProxy_PostBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, _ = w.Write(body)
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
	})

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("request body"))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMETextPlain)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("request body")
}

func TestReverseProxy_QueryParams(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.URL.RawQuery))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target: upstream.URL,
	})

	req := httptest.NewRequest(http.MethodGet, "/?foo=bar&baz=qux", nil)
	rec := httptest.NewRecorder()
	mw(nil).ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("foo=bar&baz=qux")
}

func TestReverseProxy_HealthCheckCleanup(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	// Create reverse proxy with health checks
	mw, cleanup := newTestMiddleware(Config{
		Targets: []Backend{
			{Target: upstream.URL, Healthy: new(true)},
		},
		HealthCheckInterval: 50 * time.Millisecond,
		HealthCheckPath:     "/health",
		HealthCheckTimeout:  100 * time.Millisecond,
	})

	handler := mw(nil)

	// Make a request to ensure handler is working
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)

	// Wait for a health check cycle
	time.Sleep(75 * time.Millisecond)

	// Call cleanup - this should stop health checks
	cleanup()

	// Wait a bit and verify no panic occurs
	time.Sleep(100 * time.Millisecond)

	// Handler should still work after cleanup
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertEqual(t, http.StatusOK, rec2.Code)
}

type flusherRecorder struct {
	*httptest.ResponseRecorder
	flushed bool
}

func (f *flusherRecorder) Flush() {
	f.flushed = true
}

func TestReverseProxy_proxyResponseRecorder_Flush(t *testing.T) {
	tests := []struct {
		name              string
		underlyingFlusher bool
		expectFlushCalled bool
	}{
		{
			name:              "flush passes through to underlying Flusher",
			underlyingFlusher: true,
			expectFlushCalled: true,
		},
		{
			name:              "flush no-op when underlying doesn't implement Flusher",
			underlyingFlusher: false,
			expectFlushCalled: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var base http.ResponseWriter
			var flushCalled *bool

			if tt.underlyingFlusher {
				rec := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}
				base = rec
				flushCalled = &rec.flushed
			} else {
				rec := httptest.NewRecorder()
				base = rec
				flushCalled = new(bool)
			}

			// Wrap with proxyResponseRecorder
			prr := &proxyResponseRecorder{
				ResponseWriter: rwutil.NewResponseWriter(base),
			}

			// Call Flush
			prr.Flush()

			zhtest.AssertEqual(t, tt.expectFlushCalled, *flushCalled)
		})
	}
}

func TestReverseProxy_IncludedPaths(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("upstream response: " + r.URL.Path))
	}))
	defer upstream.Close()

	mw, _ := newTestMiddleware(Config{
		Target:        upstream.URL,
		IncludedPaths: []string{"/api/", "/admin"},
	})

	tests := []struct {
		name           string
		path           string
		expectUpstream bool
		expectBody     string
	}{
		{"allowed path - goes to upstream", "/api/users", true, "upstream response: /api/users"},
		{"allowed exact path", "/admin", true, "upstream response: /admin"},
		{"non-allowed path - calls next", "/health", false, "next handler"},
		{"non-allowed path 2", "/metrics", false, "next handler"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()

			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				_, _ = w.Write([]byte("next handler"))
			})

			mw(next).ServeHTTP(rec, req)

			if tt.expectUpstream {
				zhtest.AssertFalse(t, nextCalled)
			} else {
				zhtest.AssertTrue(t, nextCalled)
			}
			zhtest.AssertWith(t, rec).Body(tt.expectBody)
		})
	}
}

func TestReverseProxy_ClonesCallerConfig(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zhtest.AssertEqual(t, "", r.Header.Get("X-Added"))
		zhtest.AssertEqual(t, "one", r.Header.Get("X-Original"))
		_, _ = w.Write([]byte("upstream"))
	}))
	defer upstream.Close()

	excluded := []string{"/health"}
	headers := map[string]string{"X-Original": "one"}
	mw, _ := newTestMiddleware(Config{
		Target:        upstream.URL,
		ExcludedPaths: excluded,
		SetHeaders:    headers,
	})
	excluded[0] = "/changed"
	headers["X-Added"] = "two"

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("next"))
	})

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	mw(next).ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Body("next")

	req = httptest.NewRequest(http.MethodGet, "/other", nil)
	rec = httptest.NewRecorder()
	mw(next).ServeHTTP(rec, req)
	zhtest.AssertEqual(t, "upstream", rec.Body.String())
}

func TestReverseProxy_BothExcludedAndIncludedPathsPanics(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	zhtest.AssertPanic(t, func() {
		_, _ = newTestMiddleware(Config{
			Target:        upstream.URL,
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}

func TestReverseProxy_ForwardHeadersDoesNotDuplicateClientIP(t *testing.T) {
	tests := []struct {
		name       string
		inboundXFF string
		expected   string
	}{
		{name: "no inbound header", inboundXFF: "", expected: "192.0.2.1"},
		{
			name:       "client-supplied header is stripped",
			inboundXFF: "203.0.113.1",
			expected:   "192.0.2.1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(r.Header.Get(httpx.HeaderXForwardedFor)))
			}))
			defer upstream.Close()

			mw, _ := newTestMiddleware(Config{
				Target:         upstream.URL,
				ForwardHeaders: new(true),
			})

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.inboundXFF != "" {
				req.Header.Set(httpx.HeaderXForwardedFor, tt.inboundXFF)
			}
			rec := httptest.NewRecorder()

			mw(nil).ServeHTTP(rec, req)

			zhtest.AssertWith(t, rec).Status(http.StatusOK).Body(tt.expected)
		})
	}
}

func TestReverseProxy_WeightedRoundRobin(t *testing.T) {
	p := NewProxy(Config{
		Targets: []Backend{
			{Target: "http://a.example", Weight: 3},
			{Target: "http://b.example", Weight: 1},
		},
	})
	defer func() { _ = p.Close() }()

	counts := map[string]int{}
	for range 8 {
		b := p.selectBackend()
		zhtest.AssertNotNil(t, b)
		counts[b.Target]++
	}
	zhtest.AssertEqual(t, 6, counts["http://a.example"])
	zhtest.AssertEqual(t, 2, counts["http://b.example"])
}

func TestReverseProxy_WeightedRandom(t *testing.T) {
	p := NewProxy(Config{
		Targets: []Backend{
			{Target: "http://a.example", Weight: 1},
			{Target: "http://b.example", Weight: 3},
		},
		LoadBalancer: Random,
	})
	defer func() { _ = p.Close() }()

	// Total weight is 4. Draws 1..3 select the weight-3 backend.
	for _, draw := range []int{1, 2, 3} {
		p.randIntN = func(n int) int {
			zhtest.AssertEqual(t, 4, n)
			return draw
		}
		zhtest.AssertEqual(t, "http://b.example", p.selectBackend().Target)
	}

	p.randIntN = func(int) int { return 0 }
	zhtest.AssertEqual(t, "http://a.example", p.selectBackend().Target)
}

func TestReverseProxy_LeastConnectionsWeighted(t *testing.T) {
	p := NewProxy(Config{
		Targets: []Backend{
			{Target: "http://a.example", Weight: 2},
			{Target: "http://b.example", Weight: 1},
			{Target: "http://c.example", Weight: 3},
		},
		LoadBalancer: LeastConnections,
	})
	defer func() { _ = p.Close() }()

	p.backends[0].activeConns.Store(2) // score 1
	p.backends[1].activeConns.Store(2) // score 2
	p.backends[2].activeConns.Store(1) // score 0.33
	zhtest.AssertEqual(t, "http://c.example", p.selectBackend().Target)

	p.backends[0].activeConns.Store(0)
	p.backends[2].activeConns.Store(6) // score 2
	zhtest.AssertEqual(t, "http://a.example", p.selectBackend().Target)
}

func TestReverseProxy_UnhealthyBackendsSkipped(t *testing.T) {
	p := NewProxy(Config{
		Targets: []Backend{
			{Target: "http://a.example", Healthy: new(false)},
			{Target: "http://b.example"},
		},
	})
	defer func() { _ = p.Close() }()

	for range 10 {
		zhtest.AssertEqual(t, "http://b.example", p.selectBackend().Target)
	}

	p.backends[1].healthy.Store(0)
	zhtest.AssertNil(t, p.selectBackend())
}

func TestReverseProxy_TargetMetricSanitized(t *testing.T) {
	u, err := url.Parse("http://user:secret@example.com:8080/base")
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "http://example.com:8080/base", metricTarget(u))
}

func TestNewProxy_RejectsInvalidConfig(t *testing.T) {
	tests := []Config{
		{},
		{Target: "ftp://example.com"},
		{Target: "http://"},
		{Target: "http://example.com/#fragment"},
		{Target: "http://a.example", Targets: []Backend{{Target: "http://b.example"}}},
		{Targets: []Backend{{Target: ""}}},
		{Targets: []Backend{{Target: "http://a.example", Weight: -1}}},
		{Target: "http://a.example", LoadBalancer: LoadBalancerAlgorithm("ip_hash")},
		{Target: "http://a.example", HealthCheckInterval: -time.Second},
		{Target: "http://a.example", HealthCheckPath: "%GG"},
	}
	for _, cfg := range tests {
		zhtest.AssertPanic(t, func() { _ = NewProxy(cfg) })
	}
}

func TestReverseProxy_DefaultErrorResponses(t *testing.T) {
	t.Run("no healthy backend", func(t *testing.T) {
		p := NewProxy(Config{
			Targets: []Backend{
				{Target: "http://a.example", Healthy: new(false)},
			},
		})
		defer func() { _ = p.Close() }()

		rec := httptest.NewRecorder()
		p.Handler(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		zhtest.AssertWith(t, rec).
			Status(http.StatusServiceUnavailable).
			IsProblemDetail()
	})

	t.Run("upstream failure", func(t *testing.T) {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		target := upstream.URL
		upstream.Close()

		p := NewProxy(Config{Target: target})
		defer func() { _ = p.Close() }()

		rec := httptest.NewRecorder()
		p.Handler(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		zhtest.AssertWith(t, rec).
			Status(http.StatusBadGateway).
			IsProblemDetail()
	})
}

type countingTransport struct {
	count atomic.Int32
	base  http.RoundTripper
}

func (t *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.count.Add(1)
	return t.base.RoundTrip(r)
}

func TestReverseProxy_HealthChecksUseConfiguredTransport(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	transport := &countingTransport{base: http.DefaultTransport}
	p := NewProxy(Config{
		Target:              upstream.URL,
		Transport:           transport,
		HealthCheckInterval: 10 * time.Millisecond,
		HealthCheckPath:     "/health",
	})

	deadline := time.Now().Add(2 * time.Second)
	for transport.count.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	zhtest.AssertTrue(t, transport.count.Load() >= 2)

	// Close waits for the health check loop, so no further checks run.
	zhtest.AssertNoError(t, p.Close())
	after := transport.count.Load()
	time.Sleep(40 * time.Millisecond)
	zhtest.AssertEqual(t, after, transport.count.Load())
}
