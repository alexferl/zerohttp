package zerohttp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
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
	cfg := DefaultConfig
	zhtest.AssertEqual(t, cfg.Addr, "localhost:8080")
	zhtest.AssertEqual(t, cfg.TLS.Addr, "localhost:8443")
	zhtest.AssertFalse(t, cfg.DisableDefaultMiddlewares)
	zhtest.AssertNil(t, cfg.DefaultMiddlewares)
	zhtest.AssertNil(t, cfg.Logger)
	zhtest.AssertEqual(t, cfg.TLS.CertFile, "")
	zhtest.AssertEqual(t, cfg.TLS.KeyFile, "")
	zhtest.AssertNotNil(t, cfg.TLS.RedirectHTTP)
	zhtest.AssertTrue(t, *cfg.TLS.RedirectHTTP)
	zhtest.AssertNil(t, cfg.Extensions.AutocertManager)
	zhtest.AssertNil(t, cfg.Server)
	zhtest.AssertNil(t, cfg.TLS.Server)
	zhtest.AssertNil(t, cfg.Listener)
	zhtest.AssertNil(t, cfg.TLS.Listener)

	// Test middleware configs are initialized with defaults
	zhtest.AssertEqual(t, cfg.Recover.StackSize, recover.DefaultConfig.StackSize)
	zhtest.AssertEqual(t, cfg.RequestBodySize.MaxBytes, requestbodysize.DefaultConfig.MaxBytes)
	zhtest.AssertEqual(t, cfg.RequestID.Header, requestid.DefaultConfig.Header)
}

func TestConfigZeroValues(t *testing.T) {
	var cfg Config
	zhtest.AssertEqual(t, cfg.Addr, "")
	zhtest.AssertEqual(t, cfg.TLS.Addr, "")
	zhtest.AssertFalse(t, cfg.DisableDefaultMiddlewares)
	zhtest.AssertNil(t, cfg.DefaultMiddlewares)
	zhtest.AssertNil(t, cfg.Logger)
	zhtest.AssertNil(t, cfg.Server)
	zhtest.AssertNil(t, cfg.TLS.Server)
	zhtest.AssertNil(t, cfg.Listener)
	zhtest.AssertNil(t, cfg.TLS.Listener)
	zhtest.AssertEqual(t, cfg.TLS.CertFile, "")
	zhtest.AssertEqual(t, cfg.TLS.KeyFile, "")
	zhtest.AssertNil(t, cfg.TLS.RedirectHTTP)
	zhtest.AssertNil(t, cfg.Extensions.AutocertManager)
}

func TestWithWebTransportServer(t *testing.T) {
	cfg := DefaultConfig
	mockServer := &mockWebTransportServer{}
	cfg.Extensions.WebTransportServer = mockServer

	zhtest.AssertNotNil(t, cfg.Extensions.WebTransportServer)
}

func TestShutdownHookWithError(t *testing.T) {
	expectedErr := errors.New("hook error")
	hook := func(ctx context.Context) error {
		return expectedErr
	}

	cfg := DefaultConfig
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

	cfg := DefaultConfig
	cfg.Lifecycle.ShutdownHooks = []ShutdownHookConfig{{Name: "ctx-hook", Hook: hook}}

	// Test with cancelled context
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := cfg.Lifecycle.ShutdownHooks[0].Hook(ctx)
	zhtest.AssertErrorIs(t, err, context.Canceled)
}

func TestValidator(t *testing.T) {
	cfg := DefaultConfig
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
	cfg := DefaultConfig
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
	cfg := DefaultConfig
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
		Addr: "127.0.0.1:8080",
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
	zhtest.AssertEqual(t, "127.0.0.1:8080", cfg.Addr)
	zhtest.AssertEqual(t, "localhost:8443", cfg.TLS.Addr)
	zhtest.AssertEqual(t, "cert.pem", cfg.TLS.CertFile)
	zhtest.AssertNotNil(t, cfg.TLS.RedirectHTTP)
	zhtest.AssertTrue(t, *cfg.TLS.RedirectHTTP)

	// Nested middleware configs combine user fields with package defaults.
	zhtest.AssertEqual(t, int64(1024), cfg.Recover.StackSize)
	zhtest.AssertEqual(t, recover.DefaultConfig.RequestIDHeader, cfg.Recover.RequestIDHeader)
	zhtest.AssertNotNil(t, cfg.RequestLogger.Enabled)
	zhtest.AssertFalse(t, *cfg.RequestLogger.Enabled)
	zhtest.AssertEqual(t, requestlogger.DefaultConfig.MaxBodySize, cfg.RequestLogger.MaxBodySize)
	zhtest.AssertEqual(t, "/custom-metrics", cfg.Metrics.Endpoint)
	zhtest.AssertEqual(t, metrics.DefaultConfig.DurationBuckets, cfg.Metrics.DurationBuckets)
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
