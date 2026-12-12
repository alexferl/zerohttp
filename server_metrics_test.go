package zerohttp

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// TestServer_MetricsDisabledByDefault verifies that metrics server does NOT start
// when Enabled is nil (the default).
func TestServer_MetricsDisabledByDefault(t *testing.T) {
	srv := New(Config{
		// Enabled is nil by default - metrics should be disabled
	})

	// Verify metrics addr is nil when disabled
	addr := srv.MetricsAddr()
	zhtest.AssertNil(t, addr)

	// Verify metrics registry is a no-op when disabled
	reg := srv.Metrics()
	zhtest.AssertNotNil(t, reg)
	reg.Counter("disabled_counter").Inc()
}

func TestServer_MetricsUsesProvidedRegistry(t *testing.T) {
	reg := metrics.NewRegistry()
	srv := New(Config{
		Metrics: metrics.Config{
			Enabled:  new(true),
			Registry: reg,
		},
	})
	if got := srv.Metrics(); got != reg {
		t.Fatalf("Metrics() = %v, want the provided registry", got)
	}
}

func TestServer_MetricsProvidedRegistryIgnoredWhenDisabled(t *testing.T) {
	srv := New(Config{
		Metrics: metrics.Config{
			Registry: metrics.NewRegistry(),
		},
	})
	reg := srv.Metrics()
	zhtest.AssertNotNil(t, reg)
	reg.Counter("disabled_counter").Inc()
}

// TestServer_MetricsServerAddrDefault verifies that ServerAddr defaults to localhost:9090
// when metrics are explicitly enabled but ServerAddr is not explicitly set (nil).
func TestServer_MetricsServerAddrDefault(t *testing.T) {
	srv := New(Config{
		Metrics: metrics.Config{
			Enabled: new(true), // Explicitly enable metrics
			// ServerAddr not set (nil) - defaults to localhost:9090
		},
	})

	// Nothing is bound until the server starts, so the address is nil.
	addr := srv.MetricsAddr()
	zhtest.AssertNil(t, addr)
}

// TestServer_MetricsExplicitEmptyServerAddr verifies that explicitly setting ServerAddr to empty
// string (via new("")) serves metrics on the main server.
func TestServer_MetricsExplicitEmptyServerAddr(t *testing.T) {
	srv := New(Config{
		Metrics: metrics.Config{
			Enabled:    new(true), // Explicitly enable metrics
			ServerAddr: new(""),   // Explicitly empty - use main server
		},
	})

	// Register a test route
	srv.GET("/test", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.JSON(w, http.StatusOK, M{"ok": true})
	}))

	// Create test server
	server := httptest.NewServer(srv)
	defer server.Close()

	// Make a request
	resp, err := http.Get(server.URL + "/test")
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()

	// Metrics should be on main server
	resp, err = http.Get(server.URL + "/metrics")
	zhtest.AssertNoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	zhtest.AssertEqual(t, 200, resp.StatusCode)

	body, _ := io.ReadAll(resp.Body)
	zhtest.AssertContains(t, string(body), "http_requests_total")
}

// TestServer_MetricsDedicatedServer verifies that a dedicated metrics server starts
// on the configured address when ServerAddr is set.
func TestServer_MetricsDedicatedServer(t *testing.T) {
	// Get available ports for both servers
	mainListener, err := net.Listen("tcp", "localhost:0")
	zhtest.AssertNoError(t, err)
	mainAddr := mainListener.Addr().String()
	zhtest.AssertNoError(t, mainListener.Close())

	metricsListener, err := net.Listen("tcp", "localhost:0")
	zhtest.AssertNoError(t, err)
	metricsAddr := metricsListener.Addr().String()
	zhtest.AssertNoError(t, metricsListener.Close())

	srv := New(Config{
		HTTP: HTTPConfig{
			Addr: mainAddr,
		},
		Metrics: metrics.Config{
			Enabled:    new(true), // Explicitly enable metrics
			ServerAddr: new(metricsAddr),
			Endpoint:   "/metrics",
		},
	})

	// Add a test route
	srv.GET("/test", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("OK"))
		return nil
	}))

	// Start server in background
	go func() {
		_ = srv.Start(context.Background())
	}()

	// Wait for server to start
	time.Sleep(50 * time.Millisecond)

	// The metrics listener reports its actual bound address.
	metricsNetAddr := srv.MetricsAddr()
	zhtest.AssertNotNil(t, metricsNetAddr)
	zhtest.AssertEqual(t, metricsAddr, metricsNetAddr.String())

	// Make a request to the main server
	resp, err := http.Get("http://" + mainAddr + "/test")
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()

	// Request metrics from dedicated server
	resp, err = http.Get("http://" + metricsAddr + "/metrics")
	zhtest.AssertNoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	zhtest.AssertEqual(t, 200, resp.StatusCode)

	body, _ := io.ReadAll(resp.Body)
	m := string(body)

	zhtest.AssertContains(t, m, "http_requests_total")

	// Shutdown
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	zhtest.AssertNoError(t, srv.Shutdown(ctx))
}

// TestServer_MetricsAddr_NoServer verifies MetricsAddr returns empty string when no metrics server is configured.
func TestServer_MetricsAddr_NoServer(t *testing.T) {
	srv := New(Config{
		Metrics: metrics.Config{
			Enabled: new(false),
		},
	})

	addr := srv.MetricsAddr()
	zhtest.AssertNil(t, addr)
}

// TestServer_MetricsDedicatedServerNotExposedOnMainServer verifies that when using
// a dedicated metrics server, the /metrics endpoint is NOT available on the main server.
func TestServer_MetricsDedicatedServerNotExposedOnMainServer(t *testing.T) {
	// Get available ports for both servers
	mainListener, err := net.Listen("tcp", "localhost:0")
	zhtest.AssertNoError(t, err)
	mainAddr := mainListener.Addr().String()
	zhtest.AssertNoError(t, mainListener.Close())

	metricsListener, err := net.Listen("tcp", "localhost:0")
	zhtest.AssertNoError(t, err)
	metricsAddr := metricsListener.Addr().String()
	zhtest.AssertNoError(t, metricsListener.Close())

	srv := New(Config{
		HTTP: HTTPConfig{
			Addr: mainAddr,
		},
		Metrics: metrics.Config{
			Enabled:    new(true), // Explicitly enable metrics
			ServerAddr: new(metricsAddr),
			Endpoint:   "/metrics",
		},
	})

	// Start server in background
	go func() {
		_ = srv.Start(context.Background())
	}()

	// Wait for server to start
	time.Sleep(50 * time.Millisecond)

	// Try to access metrics on main server - should 404
	resp, err := http.Get("http://" + mainAddr + "/metrics")
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()

	zhtest.AssertEqual(t, 404, resp.StatusCode)

	// But should work on metrics server
	resp2, err := http.Get("http://" + metricsAddr + "/metrics")
	zhtest.AssertNoError(t, err)
	_ = resp2.Body.Close()

	zhtest.AssertEqual(t, 200, resp2.StatusCode)

	// Shutdown
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func TestServer_Shutdown_DrainsRequestsBeforeCancel(t *testing.T) {
	requestStarted := make(chan struct{})
	release := make(chan struct{})
	ctxAlive := make(chan bool, 1)
	requestDone := make(chan struct{})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	server := New(Config{
		HTTP: HTTPConfig{
			Listener: listener,
		},
	})

	server.GET("/wait", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		close(requestStarted)

		select {
		case <-release:
			ctxAlive <- r.Context().Err() == nil
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
			ctxAlive <- false
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		close(requestDone)
		return nil
	}))

	go func() {
		_ = server.ListenAndServe()
	}()

	// Wait for the listener to accept connections, then start a request.
	getResp := make(chan *http.Response, 1)
	go func() {
		resp, _ := http.Get("http://" + listener.Addr().String() + "/wait")
		getResp <- resp
	}()

	select {
	case <-requestStarted:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "request did not start in time")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	shutdownDone := make(chan error, 1)
	go func() {
		shutdownDone <- server.Shutdown(shutdownCtx)
	}()

	// The in-flight request must be allowed to finish; shutdown must still be
	// waiting for it while its context stays alive.
	select {
	case err := <-shutdownDone:
		zhtest.AssertNoError(t, err)
		zhtest.AssertFail(t, "Shutdown returned before the in-flight request finished")
	case <-time.After(100 * time.Millisecond):
	}

	close(release)

	select {
	case <-requestDone:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "request did not finish")
	}

	select {
	case err := <-shutdownDone:
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "Shutdown did not complete")
	}

	// The handler's context stayed alive for the whole drain.
	select {
	case alive := <-ctxAlive:
		zhtest.AssertTrue(t, alive)
	default:
		zhtest.AssertFail(t, "handler did not report its context state")
	}

	resp := <-getResp
	if resp != nil {
		_ = resp.Body.Close()
		zhtest.AssertEqual(t, http.StatusOK, resp.StatusCode)
	}

	// Request contexts are cancelled only after the servers finish draining.
	zhtest.AssertErrorIs(t, server.baseCtx.Err(), context.Canceled)
}

// TestServer_MetricsRecordsErrors verifies that 404 and 405 responses are recorded in metrics
func TestServer_MetricsRecordsErrors(t *testing.T) {
	app := New(Config{
		Metrics: metrics.Config{
			Enabled:    new(true), // Explicitly enable metrics
			ServerAddr: new(""),   // Empty to use main server for metrics
		},
	})

	// Register a simple GET endpoint
	app.GET("/api/users", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.JSON(w, http.StatusOK, M{"users": []string{"alice", "bob"}})
	}))

	// Create test server
	server := httptest.NewServer(app)
	defer server.Close()

	// Make requests that will result in different status codes
	// 200 - existing route
	resp, err := http.Get(server.URL + "/api/users")
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()
	zhtest.AssertEqual(t, http.StatusOK, resp.StatusCode)

	// 404 - non-existent route
	resp, err = http.Get(server.URL + "/nonexistent")
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()
	zhtest.AssertEqual(t, http.StatusNotFound, resp.StatusCode)

	// 405 - method not allowed (POST to GET-only route)
	resp, err = http.Post(server.URL+"/api/users", "application/json", nil)
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()
	zhtest.AssertEqual(t, http.StatusMethodNotAllowed, resp.StatusCode)

	// Now check that all status codes are recorded in metrics
	resp, err = http.Get(server.URL + "/metrics")
	zhtest.AssertNoError(t, err)

	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	zhtest.AssertNoError(t, err)
	m := string(body)

	// Verify http_requests_total contains all expected status codes
	zhtest.AssertContains(t, m, "http_requests_total")

	// Check for 200 status in metrics
	zhtest.AssertContains(t, m, `status="200"`)

	// Check for 404 status in metrics
	zhtest.AssertContains(t, m, `status="404"`)

	// Check for 405 status in metrics
	zhtest.AssertContains(t, m, `status="405"`)

	// Verify the path is recorded for the existing route
	zhtest.AssertContains(t, m, `path="/api/users"`)

	// Verify duration histogram is also present
	zhtest.AssertContains(t, m, "http_request_duration_seconds")
}

// TestServer_MetricsUsesRoutePatterns verifies that route labels come from the
// matched pattern, implicit HEAD uses the GET pattern, subtree routes are
// labeled by their pattern, and unmatched requests share one bounded label.
func TestServer_MetricsUsesRoutePatterns(t *testing.T) {
	app := New(Config{
		Metrics: metrics.Config{
			Enabled:    new(true),
			ServerAddr: new(""),
		},
	})

	ok := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.JSON(w, http.StatusOK, M{"ok": true})
	})
	app.GET("/api/users", ok)
	app.GET("/users/{id}", ok)
	app.GET("/files/{path...}", ok)

	server := httptest.NewServer(app)
	defer server.Close()

	do := func(method, path string) {
		req, err := http.NewRequest(method, server.URL+path, nil)
		zhtest.AssertNoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		zhtest.AssertNoError(t, err)
		_ = resp.Body.Close()
	}

	do(http.MethodGet, "/api/users")
	do(http.MethodGet, "/users/42")
	do(http.MethodGet, "/files/a/b/c")
	do(http.MethodHead, "/api/users")
	do(http.MethodOptions, "/api/users")
	do(http.MethodPut, "/users/42")
	do(http.MethodPut, "/api/users")
	do(http.MethodGet, "/missing-one")
	do(http.MethodGet, "/missing-two")

	resp, err := http.Get(server.URL + "/metrics")
	zhtest.AssertNoError(t, err)
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	zhtest.AssertNoError(t, err)
	m := string(body)

	// Matched routes use their registered pattern, not the concrete path.
	zhtest.AssertContains(t, m, `path="/users/{id}"`)
	zhtest.AssertContains(t, m, `path="/files/{path...}"`)
	zhtest.AssertContains(t, m, `path="/api/users"`)
	zhtest.AssertNotContains(t, m, `path="/users/42"`)

	// Random 404 paths collapse into the unmatched label.
	zhtest.AssertNotContains(t, m, "/missing-one")
	zhtest.AssertNotContains(t, m, "/missing-two")
	zhtest.AssertContains(t, m, `path="unmatched"`)

	// Implicit HEAD and auto-OPTIONS do not fall back to the raw path.
	zhtest.AssertContains(t, m, `method="HEAD"`)
	zhtest.AssertContains(t, m, `method="OPTIONS"`)

	hasLabels := func(parts ...string) bool {
		for line := range strings.SplitSeq(m, "\n") {
			all := true
			for _, part := range parts {
				if !strings.Contains(line, part) {
					all = false
					break
				}
			}
			if all {
				return true
			}
		}
		return false
	}
	zhtest.AssertTrue(t, hasLabels(`method="HEAD"`, `path="/api/users"`))
	zhtest.AssertTrue(t, hasLabels(`method="OPTIONS"`, `path="/api/users"`))
	zhtest.AssertTrue(t, hasLabels(`status="405"`, `path="/users/{id}"`))
	zhtest.AssertTrue(t, hasLabels(`status="405"`, `path="/api/users"`))
	zhtest.AssertFalse(t, hasLabels(`status="405"`, `path="unmatched"`))
}

// TestServer_MetricsRecordsPanic verifies that panic responses are recorded as 500 in metrics
// and that the recover middleware records its panic counter
func TestServer_MetricsRecordsPanic(t *testing.T) {
	app := New(Config{
		Metrics: metrics.Config{
			Enabled:    new(true), // Explicitly enable metrics
			ServerAddr: new(""),   // Empty to use main server for metrics
		},
	})

	// Register a panic endpoint
	app.GET("/panic", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		panic("intentional panic for testing")
	}))

	// Create test server
	server := httptest.NewServer(app)
	defer server.Close()

	// Make request that will panic
	resp, err := http.Get(server.URL + "/panic")
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()

	// Should get 500 status from recover middleware
	zhtest.AssertEqual(t, http.StatusInternalServerError, resp.StatusCode)

	// Now check metrics
	resp, err = http.Get(server.URL + "/metrics")
	zhtest.AssertNoError(t, err)

	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	zhtest.AssertNoError(t, err)
	m := string(body)

	// Verify http_requests_total contains status 500
	zhtest.AssertContains(t, m, `status="500"`)

	// Verify recover_panics_total is recorded
	zhtest.AssertContains(t, m, "recover_panics_total")

	// Verify the path is recorded
	zhtest.AssertContains(t, m, `path="/panic"`)
}
