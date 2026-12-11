package zerohttp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"reflect"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/middleware/recover"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestbodysize"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestid"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestlogger"
	"go.zerohttp.dev/zerohttp/v2/sse"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDefaultConfigValues(t *testing.T) {
	cfg := DefaultConfig()
	zhtest.AssertEqual(t, cfg.HTTP.Addr, "localhost:8080")
	zhtest.AssertEqual(t, cfg.TLS.Addr, "localhost:8443")
	zhtest.AssertFalse(t, cfg.DisableDefaultMiddlewares)
	zhtest.AssertNil(t, cfg.DefaultMiddlewares)
	zhtest.AssertNil(t, cfg.Logger)
	zhtest.AssertEqual(t, cfg.TLS.CertFile, "")
	zhtest.AssertEqual(t, cfg.TLS.KeyFile, "")
	zhtest.AssertNotNil(t, cfg.TLS.RedirectHTTP)
	zhtest.AssertTrue(t, *cfg.TLS.RedirectHTTP)
	zhtest.AssertNil(t, cfg.Extensions.AutocertManager)
	zhtest.AssertNil(t, cfg.HTTP.Server)
	zhtest.AssertNil(t, cfg.TLS.Server)
	zhtest.AssertNil(t, cfg.HTTP.Listener)
	zhtest.AssertNil(t, cfg.TLS.Listener)

	// Test middleware configs are initialized with defaults
	zhtest.AssertEqual(t, cfg.Recover.StackSize, recover.DefaultConfig().StackSize)
	zhtest.AssertEqual(t, cfg.RequestBodySize.MaxBytes, requestbodysize.DefaultConfig().MaxBytes)
	zhtest.AssertEqual(t, cfg.RequestID.Header, requestid.DefaultConfig().Header)
}

func TestDefaultConfig_ReturnsIndependentCopies(t *testing.T) {
	first := DefaultConfig()
	second := DefaultConfig()

	first.HTTP.Addr = ":9999"
	first.TLS.Addr = ":9443"
	*first.TLS.RedirectHTTP = false
	*first.Extensions.HTTP3AltSvc.Enabled = false
	first.Extensions.HTTP3AltSvc.Port = "443"
	*first.Recover.EnableStackTrace = false
	first.DefaultMiddlewares = append(first.DefaultMiddlewares, func(next http.Handler) http.Handler {
		return next
	})
	first.ServerMiddleware = append(first.ServerMiddleware, func(next http.Handler) http.Handler {
		return next
	})
	first.Lifecycle.StartupHooks = append(first.Lifecycle.StartupHooks, StartupHookConfig{Name: "test"})

	if second.HTTP.Addr != "localhost:8080" {
		t.Fatalf("second default Addr = %q, want localhost:8080", second.HTTP.Addr)
	}
	if second.TLS.Addr != "localhost:8443" {
		t.Fatalf("second default TLS.Addr = %q, want localhost:8443", second.TLS.Addr)
	}
	if second.TLS.RedirectHTTP == first.TLS.RedirectHTTP {
		t.Fatal("DefaultConfig calls share the RedirectHTTP pointer")
	}
	if !*second.TLS.RedirectHTTP {
		t.Fatal("second default RedirectHTTP was changed")
	}
	if second.Extensions.HTTP3AltSvc.Enabled == first.Extensions.HTTP3AltSvc.Enabled {
		t.Fatal("DefaultConfig calls share the HTTP3AltSvc.Enabled pointer")
	}
	if !*second.Extensions.HTTP3AltSvc.Enabled {
		t.Fatal("second default HTTP3AltSvc.Enabled was changed")
	}
	if second.Extensions.HTTP3AltSvc.Port != "" {
		t.Fatalf("second default HTTP3AltSvc.Port = %q, want empty", second.Extensions.HTTP3AltSvc.Port)
	}
	if second.Recover.EnableStackTrace == first.Recover.EnableStackTrace {
		t.Fatal("DefaultConfig calls share the Recover.EnableStackTrace pointer")
	}
	if len(second.DefaultMiddlewares) != 0 || len(second.ServerMiddleware) != 0 {
		t.Fatal("DefaultConfig calls share middleware slices")
	}
	if len(second.Lifecycle.StartupHooks) != 0 {
		t.Fatal("DefaultConfig calls share lifecycle hook slices")
	}
}

func TestConfigWithDefaults_ClonesCallerReferences(t *testing.T) {
	startupHooks := []StartupHookConfig{{Name: "before"}}
	redirectHTTP := true
	user := Config{
		DefaultMiddlewares: []MiddlewareFunc{func(next http.Handler) http.Handler { return next }},
		ServerMiddleware:   []MiddlewareFunc{func(next http.Handler) http.Handler { return next }},
		TLS:                TLSConfig{RedirectHTTP: &redirectHTTP},
		Lifecycle:          LifecycleConfig{StartupHooks: startupHooks},
	}

	got := user.withDefaults()

	*user.TLS.RedirectHTTP = false
	startupHooks[0].Name = "after"
	user.DefaultMiddlewares[0] = nil

	if !*got.TLS.RedirectHTTP {
		t.Fatal("withDefaults retained the caller RedirectHTTP pointer")
	}
	if got.Lifecycle.StartupHooks[0].Name != "before" {
		t.Fatalf("withDefaults retained the caller startup hook slice: %q", got.Lifecycle.StartupHooks[0].Name)
	}
	if got.DefaultMiddlewares[0] == nil {
		t.Fatal("withDefaults retained the caller middleware slice")
	}
}

func TestNew_AppliesAddrToCustomServers(t *testing.T) {
	app := New(Config{
		HTTP: HTTPConfig{
			Addr:   ":9090",
			Server: &http.Server{},
		},
	})
	if app.server == nil {
		t.Fatal("HTTP server is nil")
	}
	if app.server.Addr != ":9090" {
		t.Fatalf("HTTP server address = %q, want :9090", app.server.Addr)
	}

	app = New(Config{HTTP: HTTPConfig{Server: DefaultHTTPServer()}})
	if app.server.Addr != "localhost:8080" {
		t.Fatalf("default custom server address = %q, want localhost:8080", app.server.Addr)
	}

	app = New(Config{TLS: TLSConfig{Server: &http.Server{}}})
	if app.tlsServer == nil {
		t.Fatal("TLS server is nil")
	}
	if app.tlsServer.Addr != "localhost:8443" {
		t.Fatalf("TLS server address = %q, want localhost:8443", app.tlsServer.Addr)
	}
}

func TestNew_RejectsConflictingServerAddrs(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		New(Config{
			HTTP: HTTPConfig{
				Addr:   ":8080",
				Server: &http.Server{Addr: ":9090"},
			},
		})
	}, "HTTP.Addr \":8080\" conflicts with HTTP.Server.Addr \":9090\"")

	zhtest.AssertPanicContains(t, func() {
		New(Config{
			TLS: TLSConfig{
				Addr:   ":8443",
				Server: &http.Server{Addr: ":9443"},
			},
		})
	}, "TLS.Addr \":8443\" conflicts with TLS.Server.Addr \":9443\"")

	if app := New(Config{
		HTTP: HTTPConfig{
			Addr:   ":8080",
			Server: &http.Server{Addr: ":8080"},
		},
	}); app.server.Addr != ":8080" {
		t.Fatalf("matching addresses produced %q, want :8080", app.server.Addr)
	}
}

func newTestListener(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func TestNew_HTTPDisabled(t *testing.T) {
	app := New(Config{HTTP: HTTPConfig{Enabled: new(false)}})
	if app.server != nil {
		t.Fatal("HTTP server was created while HTTP.Enabled is false")
	}
	if app.listener != nil {
		t.Fatal("HTTP listener was retained while HTTP.Enabled is false")
	}

	app = New(Config{
		HTTP: HTTPConfig{Enabled: new(false)},
		TLS: TLSConfig{
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
	})
	if app.server != nil {
		t.Fatal("HTTP server was created with HTTP.Enabled false and TLS configured")
	}
	if app.tlsServer == nil {
		t.Fatal("TLS server was not created with HTTP.Enabled false")
	}

	zhtest.AssertPanicContains(t, func() {
		New(Config{HTTP: HTTPConfig{Enabled: new(false), Server: &http.Server{}}})
	}, "HTTP.Enabled is false but HTTP.Server is set")

	zhtest.AssertPanicContains(t, func() {
		New(Config{HTTP: HTTPConfig{Enabled: new(false), Listener: newTestListener(t)}})
	}, "HTTP.Enabled is false but HTTP.Listener is set")
}

func TestNew_TLSDisabled(t *testing.T) {
	app := New(Config{TLS: TLSConfig{
		Enabled:  new(false),
		CertFile: "cert.pem",
		KeyFile:  "key.pem",
	}})
	if app.tlsServer != nil {
		t.Fatal("TLS server was created while TLS.Enabled is false")
	}
	if app.tlsListener != nil {
		t.Fatal("TLS listener was retained while TLS.Enabled is false")
	}

	zhtest.AssertPanicContains(t, func() {
		New(Config{TLS: TLSConfig{Enabled: new(false), Server: &http.Server{}}})
	}, "TLS.Enabled is false but TLS.Server is set")

	zhtest.AssertPanicContains(t, func() {
		New(Config{TLS: TLSConfig{Enabled: new(false), Listener: newTestListener(t)}})
	}, "TLS.Enabled is false but TLS.Listener is set")

	zhtest.AssertPanicContains(t, func() {
		New(Config{
			TLS:        TLSConfig{Enabled: new(false), CertFile: "cert.pem", KeyFile: "key.pem"},
			Extensions: ExtensionsConfig{AutocertManager: &mockAutocertManager{}},
		})
	}, "TLS.Enabled is false but Extensions.AutocertManager is set")
}

func TestNew_TLSEnabledRequiresCertificateSource(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		New(Config{TLS: TLSConfig{Enabled: new(true)}})
	}, "no certificate source is configured")

	app := New(Config{TLS: TLSConfig{
		Enabled:  new(true),
		CertFile: "cert.pem",
		KeyFile:  "key.pem",
	}})
	if app.tlsServer == nil {
		t.Fatal("TLS server was not created")
	}
}

func TestConfigZeroValues(t *testing.T) {
	var cfg Config
	zhtest.AssertEqual(t, cfg.HTTP.Addr, "")
	zhtest.AssertEqual(t, cfg.TLS.Addr, "")
	zhtest.AssertFalse(t, cfg.DisableDefaultMiddlewares)
	zhtest.AssertNil(t, cfg.DefaultMiddlewares)
	zhtest.AssertNil(t, cfg.Logger)
	zhtest.AssertNil(t, cfg.HTTP.Server)
	zhtest.AssertNil(t, cfg.TLS.Server)
	zhtest.AssertNil(t, cfg.HTTP.Listener)
	zhtest.AssertNil(t, cfg.TLS.Listener)
	zhtest.AssertEqual(t, cfg.TLS.CertFile, "")
	zhtest.AssertEqual(t, cfg.TLS.KeyFile, "")
	zhtest.AssertNil(t, cfg.TLS.RedirectHTTP)
	zhtest.AssertNil(t, cfg.Extensions.AutocertManager)
}

func TestWithWebTransportServer(t *testing.T) {
	cfg := DefaultConfig()
	mockServer := &mockWebTransportServer{}
	cfg.Extensions.WebTransportServer = mockServer

	zhtest.AssertNotNil(t, cfg.Extensions.WebTransportServer)
}

func TestShutdownHookWithError(t *testing.T) {
	expectedErr := errors.New("hook error")
	hook := func(ctx context.Context) error {
		return expectedErr
	}

	cfg := DefaultConfig()
	cfg.Lifecycle.ShutdownHooks = []ShutdownHookConfig{{Name: "error-hook", Hook: hook}}

	err := cfg.Lifecycle.ShutdownHooks[0].Hook(context.Background())
	zhtest.AssertErrorIs(t, err, expectedErr)
}

func TestShutdownHookContextCancellation(t *testing.T) {
	hook := func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}

	cfg := DefaultConfig()
	cfg.Lifecycle.ShutdownHooks = []ShutdownHookConfig{{Name: "ctx-hook", Hook: hook}}

	// Test with cancelled context
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := cfg.Lifecycle.ShutdownHooks[0].Hook(ctx)
	zhtest.AssertErrorIs(t, err, context.Canceled)
}

func TestValidator(t *testing.T) {
	cfg := DefaultConfig()
	mockVal := &mockValidator{}
	cfg.Validator = mockVal

	zhtest.AssertNotNil(t, cfg.Validator)

	// Test that the mock works
	type testStruct struct {
		Name string
	}
	ts := testStruct{Name: "test"}
	zhtest.AssertNoError(t, cfg.Validator.Struct(&ts))
	zhtest.AssertTrue(t, mockVal.structCalled)

	// Test Register
	cfg.Validator.Register("custom", func(v reflect.Value, s string) error { return nil })
	zhtest.AssertTrue(t, mockVal.registerCalled)
	zhtest.AssertEqual(t, mockVal.lastName, "custom")
}

func TestWebSocketUpgrader(t *testing.T) {
	cfg := DefaultConfig()
	mockUpgrader := &mockWebSocketUpgrader{}
	cfg.Extensions.WebSocketUpgrader = mockUpgrader

	zhtest.AssertNotNil(t, cfg.Extensions.WebSocketUpgrader)
}

// mockSSEConnection is a mock implementation of SSEConnection for testing
type mockSSEConnection struct{}

func (m *mockSSEConnection) Send(event sse.Event) error       { return nil }
func (m *mockSSEConnection) SendComment(comment string) error { return nil }
func (m *mockSSEConnection) Close() error                     { return nil }
func (m *mockSSEConnection) SetRetry(d time.Duration) error   { return nil }
func (m *mockSSEConnection) Done() <-chan struct{}            { return nil }

// mockSSEProvider is a mock implementation of SSEProvider for testing
type mockSSEProvider struct{}

func (m *mockSSEProvider) New(w http.ResponseWriter, r *http.Request) (sse.Connection, error) {
	return &mockSSEConnection{}, nil
}

func TestSSEProvider(t *testing.T) {
	cfg := DefaultConfig()
	mockProvider := &mockSSEProvider{}
	cfg.Extensions.SSEProvider = mockProvider

	zhtest.AssertNotNil(t, cfg.Extensions.SSEProvider)
}

func TestApplyTLSOptions_ClientAuth(t *testing.T) {
	pool := x509.NewCertPool()
	tc := &tls.Config{}

	applyTLSOptions(&TLSConfig{
		ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs:  pool,
	}, tc)

	zhtest.AssertEqual(t, tls.RequireAndVerifyClientCert, tc.ClientAuth)
	zhtest.AssertTrue(t, tc.ClientCAs == pool)
}

func TestApplyTLSConfig_ClientAuthCreatesConfig(t *testing.T) {
	srv := &http.Server{}

	applyTLSConfig(TLSConfig{ClientAuth: tls.RequireAnyClientCert}, srv)

	zhtest.AssertNotNil(t, srv.TLSConfig)
	zhtest.AssertEqual(t, tls.RequireAnyClientCert, srv.TLSConfig.ClientAuth)
}

func TestApplyTLSConfig_ClientCAsCreatesConfig(t *testing.T) {
	pool := x509.NewCertPool()
	srv := &http.Server{}

	applyTLSConfig(TLSConfig{ClientCAs: pool}, srv)

	zhtest.AssertNotNil(t, srv.TLSConfig)
	zhtest.AssertTrue(t, srv.TLSConfig.ClientCAs == pool)
}

func TestApplyTLSConfig_NoOptions(t *testing.T) {
	srv := &http.Server{}

	applyTLSConfig(TLSConfig{}, srv)

	zhtest.AssertNil(t, srv.TLSConfig)
}

func TestConfig_WithDefaults_PartialNestedConfigs(t *testing.T) {
	cfg := Config{
		HTTP: HTTPConfig{
			Addr: "127.0.0.1:8080",
		},
		TLS: TLSConfig{
			CertFile: "cert.pem",
		},
		Recover: recover.Config{
			StackSize: 1024,
		},
		RequestLogger: requestlogger.Config{
			Enabled: new(false),
		},
		Metrics: metrics.Config{
			Endpoint: "/custom-metrics",
		},
	}.withDefaults()

	// The nested TLS config keeps its defaults for unset fields.
	zhtest.AssertEqual(t, "127.0.0.1:8080", cfg.HTTP.Addr)
	zhtest.AssertEqual(t, "localhost:8443", cfg.TLS.Addr)
	zhtest.AssertEqual(t, "cert.pem", cfg.TLS.CertFile)
	zhtest.AssertNotNil(t, cfg.TLS.RedirectHTTP)
	zhtest.AssertTrue(t, *cfg.TLS.RedirectHTTP)

	// Nested middleware configs combine user fields with package defaults.
	zhtest.AssertEqual(t, int64(1024), cfg.Recover.StackSize)
	zhtest.AssertEqual(t, recover.DefaultConfig().RequestIDHeader, cfg.Recover.RequestIDHeader)
	zhtest.AssertNotNil(t, cfg.RequestLogger.Enabled)
	zhtest.AssertFalse(t, *cfg.RequestLogger.Enabled)
	zhtest.AssertEqual(t, requestlogger.DefaultConfig().MaxBodySize, cfg.RequestLogger.MaxBodySize)
	zhtest.AssertEqual(t, "/custom-metrics", cfg.Metrics.Endpoint)
	zhtest.AssertEqual(t, metrics.DefaultConfig().DurationBuckets, cfg.Metrics.DurationBuckets)
}

func TestConfig_WithDefaults_ExplicitZeroPointers(t *testing.T) {
	cfg := Config{
		TLS: TLSConfig{RedirectHTTP: new(false)},
		Metrics: metrics.Config{
			Enabled:    new(false),
			ServerAddr: new(""),
		},
	}.withDefaults()

	zhtest.AssertNotNil(t, cfg.TLS.RedirectHTTP)
	zhtest.AssertFalse(t, *cfg.TLS.RedirectHTTP)
	zhtest.AssertNotNil(t, cfg.Metrics.Enabled)
	zhtest.AssertFalse(t, *cfg.Metrics.Enabled)
	zhtest.AssertNotNil(t, cfg.Metrics.ServerAddr)
	zhtest.AssertEqual(t, "", *cfg.Metrics.ServerAddr)
}

func TestNew_RejectsMultipleConfigs(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		New(Config{}, Config{})
	}, "zerohttp.New: accepts at most one config")
}
