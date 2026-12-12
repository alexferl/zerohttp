package pprof

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// setupPProf creates a test server with pprof endpoints and returns the server and pprof instance.
// By default, auth is disabled for tests. Use setupPProfWithAuth to test auth scenarios.
func setupPProf(t *testing.T, cfg *Config) (*zh.Server, *PProf) {
	t.Helper()
	app := zh.New()

	var c Config
	if cfg != nil {
		c = *cfg
		// Disable auth for tests unless explicitly set
		if cfg.Auth == nil {
			c.Auth = &AuthConfig{}
		}
	} else {
		c = DefaultConfig()
		c.Auth = &AuthConfig{} // disable auth by default for tests
	}

	pp := New(app, c)
	return app, pp
}

// setupPProfWithAuth creates a test server with pprof endpoints and specific auth credentials.
func setupPProfWithAuth(t *testing.T, username, password string) (*zh.Server, *PProf) {
	t.Helper()
	app := zh.New()
	cfg := DefaultConfig()
	cfg.Auth = &AuthConfig{
		Username: username,
		Password: password,
	}
	pp := New(app, cfg)
	return app, pp
}

// makeRequest makes an HTTP request to the test server and returns the response.
// Requests come from localhost (127.0.0.1) by default to pass IP allowlist checks.
func makeRequest(t *testing.T, app *zh.Server, method, path string, username, password string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	// Set RemoteAddr to localhost to pass default IP allowlist
	req.RemoteAddr = "127.0.0.1:1234"
	if username != "" || password != "" {
		req.SetBasicAuth(username, password)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

// makeRequestFromIP makes an HTTP request from a specific IP address.
// For IPv6 addresses, use the bracket notation like "[::1]".
func makeRequestFromIP(t *testing.T, app *zh.Server, method, path, clientIP, username, password string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	// Format RemoteAddr properly for IPv4 and IPv6
	if strings.Contains(clientIP, ":") {
		// IPv6 - needs brackets
		req.RemoteAddr = "[" + clientIP + "]:1234"
	} else {
		// IPv4
		req.RemoteAddr = clientIP + ":1234"
	}
	if username != "" || password != "" {
		req.SetBasicAuth(username, password)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestNewWithNoConfig(t *testing.T) {
	// Test calling New without any config (uses defaults)
	app := zh.New()
	pp := New(app)

	zhtest.AssertNotNil(t, pp)
	zhtest.AssertEqual(t, "/debug/pprof", pp.Config.Prefix)
	zhtest.AssertNotNil(t, pp.Auth)
	zhtest.AssertEqual(t, "pprof", pp.Auth.Username)
}

func TestNewWithPartialConfig(t *testing.T) {
	// Test partial config merging with defaults
	app := zh.New()

	// Only override prefix, rest should use defaults
	pp := New(app, Config{
		Prefix: "/custom/pprof",
	})

	zhtest.AssertEqual(t, "/custom/pprof", pp.Config.Prefix)
	// Auth should still be auto-generated (nil in partial config = use default behavior)
	zhtest.AssertNotNil(t, pp.Auth)
	// Other fields should use defaults
	zhtest.AssertTrue(t, *pp.Config.EnableIndex)
	zhtest.AssertTrue(t, *pp.Config.EnableHeap)
	zhtest.AssertTrue(t, *pp.Config.EnableAllocs)
	zhtest.AssertEqual(t, 2, len(pp.Config.AllowedIPs))
}

func TestDefaultConfig(t *testing.T) {
	zhtest.AssertEqual(t, "/debug/pprof", DefaultConfig().Prefix)
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableIndex, false))
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableCmdline, false))
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableProfile, false))
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableSymbol, false))
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableTrace, false))
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableHeap, false))
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableAllocs, false))
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableGoroutine, false))
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableThreadCreate, false))
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableBlock, false))
	zhtest.AssertTrue(t, zconfig.OrDefault(DefaultConfig().EnableMutex, false))
	zhtest.AssertNil(t, DefaultConfig().Auth)
	zhtest.AssertEqual(t, 2, len(DefaultConfig().AllowedIPs))
}

func TestNewWithDefaultConfig(t *testing.T) {
	app, _ := setupPProf(t, nil)

	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestNewWithCustomPrefix(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Prefix = "/admin/pprof"
	app, _ := setupPProf(t, &cfg)

	// Test index endpoint at custom prefix
	rec := makeRequest(t, app, http.MethodGet, "/admin/pprof/", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)

	// Test that default prefix doesn't work
	rec = makeRequest(t, app, http.MethodGet, "/debug/pprof/", "", "")
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
}

func TestNewWithAuth(t *testing.T) {
	app, _ := setupPProfWithAuth(t, "admin", "secret")

	// Test without auth
	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/", "", "")
	zhtest.AssertEqual(t, http.StatusUnauthorized, rec.Code)

	// Test with wrong credentials
	rec = makeRequest(t, app, http.MethodGet, "/debug/pprof/", "wrong", "wrong")
	zhtest.AssertEqual(t, http.StatusUnauthorized, rec.Code)

	// Test with correct credentials
	rec = makeRequest(t, app, http.MethodGet, "/debug/pprof/", "admin", "secret")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestNewWithDisabledEndpoints(t *testing.T) {
	cfg := DefaultConfig()
	cfg.EnableIndex = new(false)
	cfg.EnableCmdline = new(false)
	app, _ := setupPProf(t, &cfg)

	// Test disabled index endpoint
	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/", "", "")
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
}

func TestCmdlineEndpoint(t *testing.T) {
	app, _ := setupPProf(t, nil)

	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/cmdline", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestSymbolEndpoint(t *testing.T) {
	app, _ := setupPProf(t, nil)

	// Test GET
	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/symbol", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)

	// Test POST
	rec = makeRequest(t, app, http.MethodPost, "/debug/pprof/symbol", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestHeapEndpoint(t *testing.T) {
	app, _ := setupPProf(t, nil)

	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/heap", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestGoroutineEndpoint(t *testing.T) {
	app, _ := setupPProf(t, nil)

	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/goroutine", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestThreadCreateEndpoint(t *testing.T) {
	app, _ := setupPProf(t, nil)

	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/threadcreate", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestBlockEndpoint(t *testing.T) {
	app, _ := setupPProf(t, nil)

	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/block", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestMutexEndpoint(t *testing.T) {
	app, _ := setupPProf(t, nil)

	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/mutex", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestAllEndpointsWithAuth(t *testing.T) {
	app, pp := setupPProfWithAuth(t, "test", "test")

	zhtest.AssertNotNil(t, pp.Auth)
	zhtest.AssertEqual(t, "test", pp.Auth.Username)
	zhtest.AssertEqual(t, "test", pp.Auth.Password)

	endpoints := []string{
		"/debug/pprof/",
		"/debug/pprof/cmdline",
		"/debug/pprof/symbol",
		"/debug/pprof/heap",
		"/debug/pprof/goroutine",
		"/debug/pprof/threadcreate",
		"/debug/pprof/block",
		"/debug/pprof/mutex",
	}

	for _, endpoint := range endpoints {
		// Without auth
		rec := makeRequest(t, app, http.MethodGet, endpoint, "", "")
		zhtest.AssertEqual(t, http.StatusUnauthorized, rec.Code)

		// With auth
		rec = makeRequest(t, app, http.MethodGet, endpoint, "test", "test")
		zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	}
}

func TestAutoGeneratedAuth(t *testing.T) {
	app := zh.New()
	cfg := DefaultConfig() // Auth is nil, so auto-generate
	pp := New(app, cfg)

	zhtest.AssertNotNil(t, pp.Auth)
	zhtest.AssertEqual(t, "pprof", pp.Auth.Username)
	zhtest.AssertNotEmpty(t, pp.Auth.Password)

	// Test that auth is required
	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/", "", "")
	zhtest.AssertEqual(t, http.StatusUnauthorized, rec.Code)

	// Test with auto-generated credentials
	rec = makeRequest(t, app, http.MethodGet, "/debug/pprof/", pp.Auth.Username, pp.Auth.Password)
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestDisabledAuth(t *testing.T) {
	app := zh.New()
	cfg := DefaultConfig()
	cfg.Auth = &AuthConfig{} // empty = disabled
	pp := New(app, cfg)

	zhtest.AssertNil(t, pp.Auth)

	// Test without auth - should succeed (from localhost)
	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestIPAllowlistDefault(t *testing.T) {
	// Default config should only allow localhost
	app := zh.New()
	cfg := DefaultConfig()
	cfg.Auth = &AuthConfig{} // disable auth for this test
	New(app, cfg)

	// Request from localhost should succeed
	rec := makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "127.0.0.1", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)

	// Request from external IP should be forbidden
	rec = makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "192.168.1.100", "", "")
	zhtest.AssertEqual(t, http.StatusForbidden, rec.Code)
}

func TestIPAllowlistCustom(t *testing.T) {
	app := zh.New()
	cfg := DefaultConfig()
	cfg.Auth = &AuthConfig{} // disable auth for this test
	cfg.AllowedIPs = []string{"192.168.1.0/24", "10.0.0.100"}
	New(app, cfg)

	// Request from allowed CIDR should succeed
	rec := makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "192.168.1.50", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)

	// Request from allowed single IP should succeed
	rec = makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "10.0.0.100", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)

	// Request from disallowed IP should be forbidden
	rec = makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "192.168.2.1", "", "")
	zhtest.AssertEqual(t, http.StatusForbidden, rec.Code)
}

func TestIPAllowlistDisabled(t *testing.T) {
	// Empty slice disables IP checking
	app := zh.New()
	cfg := DefaultConfig()
	cfg.Auth = &AuthConfig{}    // disable auth for this test
	cfg.AllowedIPs = []string{} // empty = allow any IP
	New(app, cfg)

	// Request from any IP should succeed
	rec := makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "8.8.8.8", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestIPAllowlistWithAuth(t *testing.T) {
	// Test that IP check happens before auth
	app := zh.New()
	cfg := DefaultConfig()
	cfg.Auth = &AuthConfig{Username: "admin", Password: "secret"}
	cfg.AllowedIPs = []string{"127.0.0.1/32"}
	New(app, cfg)

	// Request from disallowed IP should get 403 before auth check
	rec := makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "192.168.1.1", "admin", "secret")
	zhtest.AssertEqual(t, http.StatusForbidden, rec.Code)

	// Request from allowed IP with wrong auth should get 401
	rec = makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "127.0.0.1", "wrong", "wrong")
	zhtest.AssertEqual(t, http.StatusUnauthorized, rec.Code)

	// Request from allowed IP with correct auth should succeed
	rec = makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "127.0.0.1", "admin", "secret")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestIPAllowlistIPv6(t *testing.T) {
	app := zh.New()
	cfg := DefaultConfig()
	cfg.Auth = &AuthConfig{} // disable auth for this test
	cfg.AllowedIPs = []string{"::1/128", "2001:db8::/32"}
	New(app, cfg)

	// Request from localhost IPv6 should succeed
	rec := makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "::1", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)

	// Request from allowed IPv6 CIDR should succeed
	rec = makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "2001:db8::1", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)

	// Request from disallowed IPv6 should be forbidden
	rec = makeRequestFromIP(t, app, http.MethodGet, "/debug/pprof/", "2001:db9::1", "", "")
	zhtest.AssertEqual(t, http.StatusForbidden, rec.Code)
}

// Test parseAllowedIPs with invalid IP
func TestParseAllowedIPs_InvalidIP(t *testing.T) {
	_, err := parseAllowedIPs([]string{"not-an-ip"})
	zhtest.AssertError(t, err)
}

// Test parseAllowedIPs with empty/whitespace IPs
func TestParseAllowedIPs_EmptyAndWhitespace(t *testing.T) {
	nets, err := parseAllowedIPs([]string{"", "  ", "127.0.0.1"})
	zhtest.AssertNoError(t, err)
	// Should skip empty entries and return only valid ones
	zhtest.AssertEqual(t, 1, len(nets))
}

// Test isIPAllowed with invalid IP
func TestIsIPAllowed_InvalidIP(t *testing.T) {
	nets, _ := parseAllowedIPs([]string{"127.0.0.1/32"})
	result := isIPAllowed("not-an-ip", nets)
	zhtest.AssertFalse(t, result)
}

// Test extractClientIP with trust proxy and X-Forwarded-For header
func TestExtractClientIP_WithXForwardedFor(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-For", "10.0.0.1, 10.0.0.2")
	req.RemoteAddr = "127.0.0.1:1234"

	ip := extractClientIP(req, true)
	zhtest.AssertEqual(t, "10.0.0.1", ip)
}

// Test extractClientIP with trust proxy and X-Real-IP header
func TestExtractClientIP_WithXRealIP(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Real-IP", "192.168.1.100")
	req.RemoteAddr = "127.0.0.1:1234"

	ip := extractClientIP(req, true)
	zhtest.AssertEqual(t, "192.168.1.100", ip)
}

// Test extractClientIP without trust proxy (falls back to RemoteAddr)
func TestExtractClientIP_WithoutTrustProxy(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-For", "10.0.0.1")
	req.RemoteAddr = "192.168.1.50:1234"

	ip := extractClientIP(req, false)
	zhtest.AssertEqual(t, "192.168.1.50", ip)
}

// Test extractClientIP with RemoteAddr without port
func TestExtractClientIP_RemoteAddrNoPort(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.168.1.50"

	ip := extractClientIP(req, false)
	zhtest.AssertEqual(t, "192.168.1.50", ip)
}

// Test extractClientIP X-Forwarded-For with single IP
func TestExtractClientIP_SingleXForwardedFor(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-For", "10.0.0.5")
	req.RemoteAddr = "127.0.0.1:1234"

	ip := extractClientIP(req, true)
	zhtest.AssertEqual(t, "10.0.0.5", ip)
}

// Test extractClientIP with empty X-Forwarded-For falls back to X-Real-IP
func TestExtractClientIP_EmptyXForwardedFor(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-For", "")
	req.Header.Set("X-Real-IP", "10.0.0.10")
	req.RemoteAddr = "127.0.0.1:1234"

	ip := extractClientIP(req, true)
	zhtest.AssertEqual(t, "10.0.0.10", ip)
}

// Test generateRandomPassword generates non-empty password
func TestGenerateRandomPassword(t *testing.T) {
	pw1, err := generateRandomPassword()
	zhtest.AssertNoError(t, err)
	zhtest.AssertNotEmpty(t, pw1)

	// Should generate different passwords each time
	pw2, err := generateRandomPassword()
	zhtest.AssertNoError(t, err)
	zhtest.AssertNotEqual(t, pw1, pw2)
}

func TestGenerateRandomPasswordFailure(t *testing.T) {
	old := randRead
	randRead = func([]byte) (int, error) { return 0, errors.New("entropy unavailable") }
	t.Cleanup(func() { randRead = old })

	_, err := generateRandomPassword()
	zhtest.AssertError(t, err)

	zhtest.AssertPanicContains(t, func() {
		New(zh.New())
	}, "failed to generate authentication password")
}

func TestNewWithPartialAuthConfigPanics(t *testing.T) {
	tests := []struct {
		name string
		auth AuthConfig
	}{
		{name: "username only", auth: AuthConfig{Username: "admin"}},
		{name: "password only", auth: AuthConfig{Password: "secret"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertPanicContains(t, func() {
				New(zh.New(), Config{Auth: &tt.auth})
			}, "requires both Username and Password")
		})
	}
}

func TestDisabledProfilesUnreachableThroughIndex(t *testing.T) {
	cfg := DefaultConfig()
	cfg.EnableHeap = new(false)
	cfg.EnableAllocs = new(false)
	cfg.EnableGoroutine = new(false)
	cfg.EnableBlock = new(false)
	cfg.EnableMutex = new(false)
	cfg.EnableThreadCreate = new(false)
	cfg.EnableCmdline = new(false)
	cfg.EnableProfile = new(false)
	cfg.EnableSymbol = new(false)
	cfg.EnableTrace = new(false)
	app, _ := setupPProf(t, &cfg)

	for _, path := range []string{
		"/debug/pprof/heap",
		"/debug/pprof/allocs",
		"/debug/pprof/goroutine",
		"/debug/pprof/block",
		"/debug/pprof/mutex",
		"/debug/pprof/threadcreate",
		"/debug/pprof/cmdline",
		"/debug/pprof/profile",
		"/debug/pprof/symbol",
		"/debug/pprof/trace",
	} {
		rec := makeRequest(t, app, http.MethodGet, path, "", "")
		zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	}

	// The index itself remains available.
	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestAllocsEndpoint(t *testing.T) {
	app, _ := setupPProf(t, nil)
	rec := makeRequest(t, app, http.MethodGet, "/debug/pprof/allocs", "", "")
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)

	cfg := DefaultConfig()
	cfg.EnableAllocs = new(false)
	app, _ = setupPProf(t, &cfg)
	rec = makeRequest(t, app, http.MethodGet, "/debug/pprof/allocs", "", "")
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
}

type recordingRouter struct {
	logger *slog.Logger
	gets   map[string]http.Handler
	posts  map[string]http.Handler
}

func newRecordingRouter() *recordingRouter {
	return &recordingRouter{
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		gets:   make(map[string]http.Handler),
		posts:  make(map[string]http.Handler),
	}
}

func (r *recordingRouter) GET(path string, h http.Handler, _ ...zh.MiddlewareFunc) {
	r.gets[path] = h
}

func (r *recordingRouter) POST(path string, h http.Handler, _ ...zh.MiddlewareFunc) {
	r.posts[path] = h
}

func (r *recordingRouter) Logger() *slog.Logger {
	return r.logger
}

func TestNewAcceptsRouterInterface(t *testing.T) {
	router := newRecordingRouter()
	pp := New(router, Config{
		Auth:       &AuthConfig{},
		AllowedIPs: []string{},
	})

	zhtest.AssertNil(t, pp.Auth)
	zhtest.AssertNotNil(t, router.gets["/debug/pprof/"])
	zhtest.AssertNotNil(t, router.gets["/debug/pprof/cmdline"])
	zhtest.AssertNotNil(t, router.posts["/debug/pprof/symbol"])

	req := httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil)
	rec := httptest.NewRecorder()
	router.gets["/debug/pprof/"].ServeHTTP(rec, req)
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestPrefixNormalization(t *testing.T) {
	tests := []struct {
		prefix string
		want   string
	}{
		{"/debug/pprof/", "/debug/pprof"},
		{"/debug/pprof//", "/debug/pprof"},
		{"debug/pprof", "/debug/pprof"},
		{"/debug//pprof/", "/debug/pprof"},
		{"/", "/"},
	}

	for _, tt := range tests {
		t.Run(tt.prefix, func(t *testing.T) {
			app := zh.New()
			pp := New(app, Config{
				Prefix: tt.prefix,
				Auth:   &AuthConfig{},
			})
			zhtest.AssertEqual(t, tt.want, pp.Config.Prefix)

			index := tt.want + "/"
			if tt.want == "/" {
				index = "/"
			}
			rec := makeRequest(t, app, http.MethodGet, index, "", "")
			zhtest.AssertEqual(t, http.StatusOK, rec.Code)

			cmdline := tt.want + "/cmdline"
			if tt.want == "/" {
				cmdline = "/cmdline"
			}
			rec = makeRequest(t, app, http.MethodGet, cmdline, "", "")
			zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		})
	}
}

func TestIPAllowlistTrustProxy(t *testing.T) {
	newApp := func(trust bool) *zh.Server {
		app := zh.New()
		New(app, Config{
			Auth:       &AuthConfig{},
			AllowedIPs: []string{"203.0.113.0/24"},
			TrustProxy: trust,
		})
		return app
	}

	request := func(app *zh.Server) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("X-Forwarded-For", "203.0.113.7")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}

	// Without TrustProxy the proxy address is checked, so the request is denied.
	zhtest.AssertEqual(t, http.StatusForbidden, request(newApp(false)).Code)

	// With TrustProxy the forwarded client address is checked and allowed.
	zhtest.AssertEqual(t, http.StatusOK, request(newApp(true)).Code)

	// X-Real-IP is used when X-Forwarded-For is absent.
	app := newApp(true)
	req := httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Real-IP", "203.0.113.9")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestNewHandler(t *testing.T) {
	handler, pp := NewHandler(Config{
		Auth:       &AuthConfig{Username: "admin", Password: "secret"},
		AllowedIPs: []string{},
	})
	zhtest.AssertNotNil(t, handler)
	zhtest.AssertNotNil(t, pp.Auth)

	server := httptest.NewServer(handler)
	defer server.Close()

	req, err := http.NewRequest(http.MethodGet, server.URL+"/debug/pprof/", nil)
	zhtest.AssertNoError(t, err)
	req.SetBasicAuth("admin", "secret")
	resp, err := http.DefaultClient.Do(req)
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()
	zhtest.AssertEqual(t, http.StatusOK, resp.StatusCode)

	// POST routes are mounted on the handler too.
	req, err = http.NewRequest(http.MethodPost, server.URL+"/debug/pprof/symbol", nil)
	zhtest.AssertNoError(t, err)
	req.SetBasicAuth("admin", "secret")
	resp, err = http.DefaultClient.Do(req)
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()
	zhtest.AssertEqual(t, http.StatusOK, resp.StatusCode)

	// Disabled profiles return 404 through the handler.
	handler, _ = NewHandler(Config{
		Auth:          &AuthConfig{Username: "admin", Password: "secret"},
		AllowedIPs:    []string{},
		EnableCmdline: new(false),
	})
	req = httptest.NewRequest(http.MethodGet, "/debug/pprof/cmdline", nil)
	req.SetBasicAuth("admin", "secret")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
}
