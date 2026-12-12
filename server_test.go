package zerohttp

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/internal/slogtest"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

const testCertPEM = `-----BEGIN CERTIFICATE-----
MIIDCTCCAfGgAwIBAgIUIDs/2QUFXaOYCjjcMnewtycJdJowDQYJKoZIhvcNAQEL
BQAwFDESMBAGA1UEAwwJbG9jYWxob3N0MB4XDTI2MDMwMjE1NTA0OVoXDTI2MDMw
MzE1NTA0OVowFDESMBAGA1UEAwwJbG9jYWxob3N0MIIBIjANBgkqhkiG9w0BAQEF
AAOCAQ8AMIIBCgKCAQEAmiK+7HVK42Gk9eqX+e817mKN0USk2Uf9hbbec/b6PcJz
8h/MUS3ZChPAyV3rtQQUoPECE8twl3xClmTS/zI4zdVCu5D6TfDXh9svIfZcApi9
gsvfSkHUItCkeknFBvb14ssxEYDlxdWH+KhKRl7eHV96GXdKCT+fMmw0u6hzoG4X
Z19U+radt5FeYeNlUlzh2JuZA5NEYtPZov6P4qogc4Irdx0JWHa+cNJpM8nF8VHq
/afEm4uayUfJzmDj4KYzqUDRRBQsgtbnmztFgrE0kTGLGQtamEevypVgma1fBXUi
+aMn11FRLe6/l5iFLgqcV4/HS+oNDm6xOiN9lGcYWQIDAQABo1MwUTAdBgNVHQ4E
FgQUbyRgX50ORFrxQmjL7r1yHYwXS+owHwYDVR0jBBgwFoAUbyRgX50ORFrxQmjL
7r1yHYwXS+owDwYDVR0TAQH/BAUwAwEB/zANBgkqhkiG9w0BAQsFAAOCAQEAHtPH
MS/2DTXs6p6Jf/3ptxR5siG3jY1qGITTMGeUFX8VkiUb6+ZDd2jBzs1QXXIfUzpj
NYG5+Gm5FHiDfiZsfjZFrWqqgS1KSY3mVmzKluZVf0/soQsnV8mwoV71I1IYAs3k
DHkPu15cya6dOTm34yd/3t64EB6UrFkkB8r6Ylkik7Zql9AvMJVT9tjMQX+chbJm
424dI43JAerY8hpYUBAzQenk4w/MoRLUa4Lthu1IQJ8eZLcKwoPnTorLh8o8GUZ2
2C00A+tQVGp8nkuxn+H6UfEB0469cVmvtgSdGxc/GZ49B/u3t0Zq2ZzEH/mcVzc5
LQWCo/jnIFbvhjdZrQ==
-----END CERTIFICATE-----`

const testKeyPEM = `-----BEGIN PRIVATE KEY-----
MIIEvgIBADANBgkqhkiG9w0BAQEFAASCBKgwggSkAgEAAoIBAQCaIr7sdUrjYaT1
6pf57zXuYo3RRKTZR/2Ftt5z9vo9wnPyH8xRLdkKE8DJXeu1BBSg8QITy3CXfEKW
ZNL/MjjN1UK7kPpN8NeH2y8h9lwCmL2Cy99KQdQi0KR6ScUG9vXiyzERgOXF1Yf4
qEpGXt4dX3oZd0oJP58ybDS7qHOgbhdnX1T6tp23kV5h42VSXOHYm5kDk0Ri09mi
/o/iqiBzgit3HQlYdr5w0mkzycXxUer9p8Sbi5rJR8nOYOPgpjOpQNFEFCyC1ueb
O0WCsTSRMYsZC1qYR6/KlWCZrV8FdSL5oyfXUVEt7r+XmIUuCpxXj8dL6g0ObrE6
I32UZxhZAgMBAAECggEABk0Ok0XJu5EjsFpoX1MmOCIvBDurRgclf+x9fE3fxbvP
59lhLb3jMiBj2I+GedpKehhUIolF52lw4utI/V35GMADt/15oAtNEkyVaQzkTsZd
8+1/6a4WfRxcpvOiUnIw09ZE4Z9sdTmREwsVKzqIV7jOGeGopQdk64elIblFjcy2
FwYjAu4qsRwz1bcYZsLrLBswOA2AUakWI7lDYskXZVhmskzsrFdW5eRntvit+PjR
UQ8zlKUAU3TJTMZ2SoAMeBfaLeejMAXSnNO7xt7tpsFzjxjNEspKBzeUHzHiJ9eN
zLxUVTXGu5BeXBcipflYDUs6jfnMRVnnl7eHtvLQkQKBgQDOoHGA8aw+DHggg6CQ
jsp+MiZJXm/Ste7nbu6XBdHJgsxtSKxQMY8WwC+byCYOkJVMLVGHY1tV5vJoYD/P
nlY17MW9B+UCr9N9PIwzRdRSEPKn9dNAmoPh2iDIGztkvlC4kuyBu96db3XDx2CX
SvEJvwSkKvFFzBf3u2o2dk8mkQKBgQC+92B9OvxvYmR1pL6V839I7b4ak+4Biits
jdIE37a/RFa1+vkg5dTqZmvrqbxNhp61WjHwdPb5v0pbAqFafpkj7qO8JV1Lg/c1
IdfHcfWGBfmaz5NKiSSU7dRYBFPF6rjPCgzLukiUlb7BytgUAKaMKy3zfNxT3Sqk
2ATOuNoJSQKBgQCprpJnXI+hCOZhdRaXf9uEVLSiTb4w4J0HS079kJbeD97G5AY1
eO1TtpGiMXQnQ86HFzQ7pXktCxIIavocCqArenxMJr6HPVLFJsLPnEmm9yn+il5o
UDt7boC7M7nLmop5eJZmV5yR1yVzmDiXJcDZyxcJpgYq1lbcZvjrLq8DMQKBgEYG
sHs7hhXSHsSFBN43zBUSGQPl+wDVidbkqn7fCkRY6vMQdQp7PPg3Vpu0QjirhMc7
q9RhD6/FVZ7J+CEXC1EB0UjM6skmOyBgqJ+aSk47IqyCMaDDaYazL4qXC6En0V0a
clbCmJrjzm+B0nqDQo9jxhXjU2ftUhXgoOKtJkcBAoGBAKw7d/V/XzdZakiFajz7
xzKGQgvxYl3wxq3D3J3tQR3KsZ4ueGmATp7F/AkpBJdk1TJFDdWr9/OsdPyNiIcu
VrZYW+DzdGqEaVYWCIzyw6CykDvUG9eq3AgHJK3Li87o0jJ9GvvOX1YuiE7/FHY3
O6lBO0Onq9vJGuITYJtl/t+6
-----END PRIVATE KEY-----`

// writeTestCertFiles creates temporary certificate and key files for testing.
// Returns the paths to the cert and key files.
func writeTestCertFiles(t *testing.T) (certFile, keyFile string) {
	t.Helper()

	tmpDir := t.TempDir()
	certFile = tmpDir + "/test.crt"
	keyFile = tmpDir + "/test.key"

	if err := os.WriteFile(certFile, []byte(testCertPEM), 0o644); err != nil {
		t.Fatalf("Failed to write cert file: %v", err)
	}
	if err := os.WriteFile(keyFile, []byte(testKeyPEM), 0o600); err != nil {
		t.Fatalf("Failed to write key file: %v", err)
	}

	return certFile, keyFile
}

func TestNew_DefaultConfig(t *testing.T) {
	server := New()

	zhtest.AssertNotNil(t, server)
	zhtest.AssertNotNil(t, server.serverRouter)
	zhtest.AssertNotNil(t, server.logger)
}

func TestNew_MiddlewareScenarios(t *testing.T) {
	// Test with DisableBuiltinMiddlewares set to true and custom middlewares
	customMiddleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
		})
	}

	server := New(Config{DisableBuiltinMiddlewares: true})
	server.Pre(customMiddleware)

	zhtest.AssertNotNil(t, server)

	// Test with Pre middleware combined with the built-ins
	server2 := New()
	server2.Pre(customMiddleware)

	zhtest.AssertNotNil(t, server2)
}

func TestServer_ListenerAddr(t *testing.T) {
	server := New()
	zhtest.AssertNil(t, server.ListenerAddr())

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)
	defer func() {
		zhtest.AssertNoError(t, listener.Close())
	}()

	server = New(Config{
		HTTP: HTTPConfig{
			Listener: listener,
		},
	})
	addr := server.ListenerAddr()
	zhtest.AssertNotNil(t, addr)
	zhtest.AssertEqual(t, listener.Addr().String(), addr.String())
	zhtest.AssertTrue(t, strings.Contains(addr.String(), "127.0.0.1"))
}

func TestServer_ListenAndServe_NoServer(t *testing.T) {
	handler := slogtest.New()
	server := New(Config{Logger: handler.Logger()})
	server.server = nil

	err := server.ListenAndServe()
	zhtest.AssertNoError(t, err)

	// Should log debug message about skipping
	found := false
	for _, message := range handler.Messages(slog.LevelDebug) {
		if strings.Contains(message, "HTTP server not configured") {
			found = true
			break
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestServer_Close_WithServers(t *testing.T) {
	// Test Close() with servers configured (new behavior - uses server.Close() not listener.Close())
	server := New()

	// Create http.Servers directly (simulating Start() path where listener is nil)
	server.server = &http.Server{Addr: "127.0.0.1:0"}
	server.tlsServer = &http.Server{Addr: "127.0.0.1:0"}

	// Close should work even with nil listeners (uses server.Close() internally)
	err := server.Close()
	zhtest.AssertNoError(t, err)

	// Calling Close again should handle closed servers gracefully
	_ = server.Close()
	// May return error from already closed servers, but shouldn't crash
}

func TestServer_Start_NoServersConfigured(t *testing.T) {
	// When no servers are configured, Start() should return immediately without hanging
	server := New()
	server.server = nil
	server.metricsServer = nil
	// tlsServer will be nil since we didn't configure TLS

	done := make(chan error, 1)
	go func() {
		done <- server.Start(context.Background())
	}()

	select {
	case err := <-done:
		zhtest.AssertNoError(t, err)
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "Start() hung when no servers configured - expected immediate return")
	}
}

func TestServer_Shutdown_NoServers(t *testing.T) {
	server := New()
	server.server = nil
	server.tlsServer = nil

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)
}

func TestServer_Shutdown_AfterStart(t *testing.T) {
	// Test that Shutdown works when server was started via Start()
	// (where listener fields are nil)
	server := New()
	server.server = &http.Server{Addr: "127.0.0.1:0"}
	// Note: server.listener is nil - Start() creates its own listener

	done := make(chan error, 1)
	go func() {
		done <- server.Start(context.Background())
	}()

	// Give server time to start
	time.Sleep(50 * time.Millisecond)

	// Shutdown should work even though server.listener is nil
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)

	// Wait for Start() to return
	select {
	case err := <-done:
		zhtest.AssertNoError(t, err)
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "timeout waiting for Start() to return after shutdown")
	}
}

func TestServer_Close_AfterStart(t *testing.T) {
	// Test that Close works when server was started via Start()
	// (where listener fields are nil)
	server := New()
	server.server = &http.Server{Addr: "127.0.0.1:0"}
	// Note: server.listener is nil - Start() creates its own listener

	done := make(chan error, 1)
	go func() {
		done <- server.Start(context.Background())
	}()

	// Give server time to start
	time.Sleep(50 * time.Millisecond)

	// Close should work even though server.listener is nil
	err := server.Close()
	zhtest.AssertNoError(t, err)

	// Wait for Start() to return
	select {
	case err := <-done:
		zhtest.AssertNoError(t, err)
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "timeout waiting for Start() to return after close")
	}
}

func TestServer_Start_MultipleServers_CleanShutdown(t *testing.T) {
	// Test Start() with multiple servers and verify clean shutdown returns nil
	server := New()
	server.server = &http.Server{Addr: "127.0.0.1:0"}
	server.metricsServer = &http.Server{Addr: "127.0.0.1:0"}

	done := make(chan error, 1)
	go func() {
		done <- server.Start(context.Background())
	}()

	// Give servers time to start
	time.Sleep(50 * time.Millisecond)

	// Clean shutdown should make Start() return nil
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)

	select {
	case startErr := <-done:
		zhtest.AssertNoError(t, startErr)
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "timeout waiting for Start() to return after shutdown")
	}
}

func TestServer_Shutdown_DrainsHookErrors(t *testing.T) {
	// Test that Shutdown properly drains hookErrCh and logs errors
	server := New()
	server.server = &http.Server{Addr: "127.0.0.1:0"}

	// Register shutdown hooks that return errors
	hook1Called := false
	hook2Called := false
	server.RegisterShutdownHook("error-hook-1", func(ctx context.Context) error {
		hook1Called = true
		return errors.New("hook 1 error")
	})
	server.RegisterShutdownHook("error-hook-2", func(ctx context.Context) error {
		hook2Called = true
		return errors.New("hook 2 error")
	})

	done := make(chan error, 1)
	go func() {
		done <- server.Start(context.Background())
	}()

	time.Sleep(50 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	// Shutdown should complete without deadlock even with hook errors
	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)

	// Wait for Start() to complete
	select {
	case err := <-done:
		zhtest.AssertTrue(t, err == nil || errors.Is(err, http.ErrServerClosed))
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "timeout waiting for Start() to return")
	}

	// Verify hooks were called
	zhtest.AssertTrue(t, hook1Called)
	zhtest.AssertTrue(t, hook2Called)
}

func TestServer_ConcurrentAccess(t *testing.T) {
	server := New()

	// Test concurrent access to address getters
	done := make(chan bool, 10)
	for range 10 {
		go func() {
			_ = server.ListenerAddr()
			_ = server.ListenerTLSAddr()
			done <- true
		}()
	}

	// Wait for all goroutines
	for range 10 {
		<-done
	}
}

func TestServer_ListenAndServe_WithListener(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)
	server := New(Config{
		HTTP: HTTPConfig{
			Listener: listener,
		},
	})

	// Start server in goroutine
	done := make(chan error, 1)
	go func() {
		done <- server.ListenAndServe()
	}()

	// Give server a moment to start
	time.Sleep(10 * time.Millisecond)

	// Shutdown to stop the server
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err = server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)

	// Wait for ListenAndServe to return
	select {
	case err := <-done:
		// ErrServerClosed is expected after shutdown
		isExpectedErr := err == nil || errors.Is(err, http.ErrServerClosed)
		zhtest.AssertTrue(t, isExpectedErr)
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "timeout waiting for ListenAndServe to return")
	}
}

func TestServer_ListenAndServe_CreatesListener(t *testing.T) {
	// Test the path where ListenAndServe creates its own listener
	server := New(Config{
		HTTP: HTTPConfig{
			Server: &http.Server{Addr: "127.0.0.1:0"},
		},
	})

	// Start server in goroutine
	done := make(chan error, 1)
	go func() {
		done <- server.ListenAndServe()
	}()

	// Give server a moment to start
	time.Sleep(20 * time.Millisecond)

	// Verify listener was created (use the public method to avoid race)
	zhtest.AssertNotNil(t, server.ListenerAddr())

	// Shutdown to stop the server
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	_ = server.Shutdown(ctx)

	// Wait for ListenAndServe to return
	select {
	case err := <-done:
		zhtest.AssertTrue(t, err == nil || errors.Is(err, http.ErrServerClosed))
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "timeout waiting for ListenAndServe to return")
	}
}

func TestServer_Start_WithCertLoading(t *testing.T) {
	// Test the cert loading path in Start()
	server := New()
	server.server = nil // Disable HTTP server

	certFile, keyFile := writeTestCertFiles(t)

	server.certFile = certFile
	server.keyFile = keyFile

	// Should attempt to load certs but fail on ListenAndServeTLS since we don't have valid certs
	done := make(chan bool, 1)
	go func() {
		_ = server.Start(context.Background())
		done <- true
	}()

	select {
	case <-done:
		// Expected - returns due to error
	case <-time.After(100 * time.Millisecond):
		// Also acceptable
	}
}

func TestServer_Start_PassesCertFilesToQUICServer(t *testing.T) {
	certFile, keyFile := writeTestCertFiles(t)
	h3Server := &mockHTTP3Server{}
	server := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:0",
			CertFile: certFile,
			KeyFile:  keyFile,
		},
		Extensions: ExtensionsConfig{HTTP3Server: h3Server},
	})
	server.server = nil // Disable HTTP server

	done := make(chan struct{})
	go func() {
		_ = server.Start(context.Background())
		close(done)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !h3Server.wasListenAndServeTLSCalled() {
		time.Sleep(5 * time.Millisecond)
	}

	zhtest.AssertTrue(t, h3Server.wasListenAndServeTLSCalled())
	zhtest.AssertEqual(t, certFile, h3Server.getCertFile())
	zhtest.AssertEqual(t, keyFile, h3Server.getKeyFile())

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	select {
	case <-done:
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "timeout waiting for Start to return")
	}
}

func TestServer_Start(t *testing.T) {
	server := New()
	server.server = nil    // Disable HTTP
	server.tlsServer = nil // Disable HTTPS

	// With no servers, Start should block indefinitely waiting for an error
	// Just verify it doesn't panic immediately
	done := make(chan bool, 1)
	go func() {
		_ = server.Start(context.Background())
		done <- true
	}()

	select {
	case <-done:
		// Expected - returns when no servers configured
	case <-time.After(100 * time.Millisecond):
		// Also fine - still waiting
	}
}

func TestServer_RouterFieldIsUnexported(t *testing.T) {
	serverType := reflect.TypeFor[Server]()

	_, exported := serverType.FieldByName("Router")
	zhtest.AssertFalse(t, exported)

	field, found := serverType.FieldByName("serverRouter")
	zhtest.AssertTrue(t, found)
	zhtest.AssertNotEmpty(t, field.PkgPath)
}

func TestServer_Logger(t *testing.T) {
	handler := slogtest.New()
	server := New(Config{Logger: handler.Logger()})

	zhtest.AssertEqual(t, handler.Logger(), server.Logger())
}

func TestServer_LoggerDefaultsToSlogDefault(t *testing.T) {
	server := New()

	zhtest.AssertEqual(t, slog.Default(), server.Logger())
}

func TestServer_LoggerIsolation(t *testing.T) {
	first := slogtest.New()
	second := slogtest.New()

	firstServer := New(Config{Logger: first.Logger()})
	firstServer.GET("/", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		log.FromContext(r.Context()).Info("from first server")
		return R.Text(w, http.StatusOK, "first")
	}))

	secondServer := New(Config{Logger: second.Logger()})
	secondServer.GET("/", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		log.FromContext(r.Context()).Info("from second server")
		return R.Text(w, http.StatusOK, "second")
	}))

	firstServer.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	secondServer.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertTrue(t, slices.Contains(first.Messages(slog.LevelInfo), "from first server"))
	zhtest.AssertFalse(t, slices.Contains(first.Messages(slog.LevelInfo), "from second server"))
	zhtest.AssertTrue(t, slices.Contains(second.Messages(slog.LevelInfo), "from second server"))
	zhtest.AssertFalse(t, slices.Contains(second.Messages(slog.LevelInfo), "from first server"))
}

func TestServer_DefaultMiddlewaresUseConfiguredLogger(t *testing.T) {
	handler := slogtest.New()
	server := New(Config{Logger: handler.Logger()})
	server.GET("/", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.Text(w, http.StatusOK, "ok")
	}))
	server.GET("/panic", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		panic("boom")
	}))

	server.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	server.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/panic", nil))

	zhtest.AssertTrue(t, slices.Contains(handler.Messages(slog.LevelInfo), "Request completed"))
	zhtest.AssertTrue(t, slices.Contains(handler.Messages(slog.LevelError), "Recovered from panic"))
}

func TestServer_RequestContextLogger(t *testing.T) {
	handler := slogtest.New()
	server := New(Config{Logger: handler.Logger()})
	server.GET("/log", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		log.FromContext(r.Context()).Info("logged from handler")
		return R.Text(w, http.StatusOK, "ok")
	}))

	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/log", nil))

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertTrue(t, slices.Contains(handler.Messages(slog.LevelInfo), "logged from handler"))
}

func TestServer_ListenerAddr_Empty(t *testing.T) {
	server := New()

	addr := server.ListenerAddr()
	zhtest.AssertNil(t, addr)
}

// mockValidator is a mock implementation of Validator for testing.
type mockValidator struct {
	structCalled   bool
	registerCalled bool
	lastDst        any
	lastName       string
	structErr      error
}

func (m *mockValidator) Struct(dst any) error {
	m.structCalled = true
	m.lastDst = dst
	return m.structErr
}

func (m *mockValidator) Register(name string, fn func(reflect.Value, string) error, _ ...RegisterOption) {
	m.registerCalled = true
	m.lastName = name
}

func TestServerValidator(t *testing.T) {
	// Test that validator can be set and retrieved
	app := New()

	// Initially should be nil
	zhtest.AssertNil(t, app.Validator())

	// Configure a validator before construction.
	mockVal := &mockValidator{}
	app = New(Config{Validator: mockVal})

	// Should be retrievable
	zhtest.AssertEqual(t, mockVal, app.Validator())

	// Test that it works
	type testStruct struct {
		Name string
	}
	ts := testStruct{Name: "test"}
	zhtest.AssertNoError(t, app.Validator().Struct(&ts))
	zhtest.AssertTrue(t, mockVal.structCalled)
}

func TestServerWithValidator(t *testing.T) {
	// Test that validator can be set via config option
	mockVal := &mockValidator{}
	app := New(Config{Validator: mockVal})

	zhtest.AssertEqual(t, mockVal, app.Validator())
}

func TestDefaultTimeoutConstants(t *testing.T) {
	zhtest.AssertEqual(t, 10*time.Second, DefaultReadTimeout)
	zhtest.AssertEqual(t, 15*time.Second, DefaultWriteTimeout)
	zhtest.AssertEqual(t, 60*time.Second, DefaultIdleTimeout)
}

func TestServer_DefaultTimeoutsApplied(t *testing.T) {
	server := New()

	zhtest.AssertNotNil(t, server.server)
	zhtest.AssertEqual(t, DefaultReadTimeout, server.server.ReadTimeout)
	zhtest.AssertEqual(t, DefaultWriteTimeout, server.server.WriteTimeout)
	zhtest.AssertEqual(t, DefaultIdleTimeout, server.server.IdleTimeout)
}

func TestServer_RedirectHTTPConfig(t *testing.T) {
	// Test that RedirectHTTP is stored correctly
	server := New(Config{
		TLS: TLSConfig{
			RedirectHTTP: new(true),
		},
	})

	zhtest.AssertTrue(t, server.redirectHTTP)
}

func TestServer_RedirectHTTPByDefault(t *testing.T) {
	// Test that RedirectHTTP is true by default for security
	server := New()

	zhtest.AssertTrue(t, server.redirectHTTP)
}

func TestServer_RedirectHTTPPartialConfig(t *testing.T) {
	// A partial config must not reset the secure default.
	server := New(Config{
		HTTP: HTTPConfig{
			Addr: ":8080",
		},
	})

	zhtest.AssertTrue(t, server.redirectHTTP)
}

func TestServer_RedirectHTTPCanBeDisabled(t *testing.T) {
	// Test that RedirectHTTP can be explicitly disabled
	server := New(Config{
		TLS: TLSConfig{
			RedirectHTTP: new(false),
		},
	})

	zhtest.AssertFalse(t, server.redirectHTTP)
}

func TestDefaultHTTPServer(t *testing.T) {
	srv := DefaultHTTPServer()

	zhtest.AssertEqual(t, DefaultReadTimeout, srv.ReadTimeout)
	zhtest.AssertEqual(t, DefaultReadHeaderTimeout, srv.ReadHeaderTimeout)
	zhtest.AssertEqual(t, DefaultWriteTimeout, srv.WriteTimeout)
	zhtest.AssertEqual(t, DefaultIdleTimeout, srv.IdleTimeout)
	zhtest.AssertEqual(t, DefaultMaxHeaderBytes, srv.MaxHeaderBytes)

	// Test that modifying the returned server doesn't affect subsequent calls
	srv.ReadTimeout = 30 * time.Second
	srv2 := DefaultHTTPServer()
	zhtest.AssertEqual(t, DefaultReadTimeout, srv2.ReadTimeout)
}

func TestDefaultTLSServer(t *testing.T) {
	srv := DefaultTLSServer()

	zhtest.AssertEqual(t, DefaultReadTimeout, srv.ReadTimeout)
	zhtest.AssertEqual(t, DefaultReadHeaderTimeout, srv.ReadHeaderTimeout)
	zhtest.AssertEqual(t, DefaultWriteTimeout, srv.WriteTimeout)
	zhtest.AssertEqual(t, DefaultIdleTimeout, srv.IdleTimeout)
	zhtest.AssertEqual(t, DefaultMaxHeaderBytes, srv.MaxHeaderBytes)

	// TLS-specific defaults
	zhtest.AssertNotNil(t, srv.TLSConfig)
	zhtest.AssertEqual(t, uint16(tls.VersionTLS13), srv.TLSConfig.MinVersion)
	zhtest.AssertEqual(t, []string{"h2", "http/1.1"}, srv.TLSConfig.NextProtos)

	// Test that modifying the returned server doesn't affect subsequent calls
	srv.ReadTimeout = 30 * time.Second
	srv.TLSConfig.MinVersion = tls.VersionTLS12
	srv2 := DefaultTLSServer()
	zhtest.AssertEqual(t, DefaultReadTimeout, srv2.ReadTimeout)
	zhtest.AssertEqual(t, uint16(tls.VersionTLS13), srv2.TLSConfig.MinVersion)
}

func TestCreateTLSServer_TLSVersionAndCiphers(t *testing.T) {
	suites := []uint16{
		tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
		tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
	}

	t.Run("applied to default TLS server", func(t *testing.T) {
		logger := log.NewDefaultLogger()
		srv := createTLSServer(Config{
			TLS: TLSConfig{
				CertFile:     "cert.pem",
				KeyFile:      "key.pem",
				MinVersion:   tls.VersionTLS13,
				MaxVersion:   tls.VersionTLS13,
				CipherSuites: suites,
			},
		}, logger)

		zhtest.AssertNotNil(t, srv)
		zhtest.AssertEqual(t, uint16(tls.VersionTLS13), srv.TLSConfig.MinVersion)
		zhtest.AssertEqual(t, uint16(tls.VersionTLS13), srv.TLSConfig.MaxVersion)
		zhtest.AssertEqual(t, suites, srv.TLSConfig.CipherSuites)
		// Defaults not overridden by the TLS fields are preserved
		zhtest.AssertEqual(t, []string{"h2", "http/1.1"}, srv.TLSConfig.NextProtos)
	})

	t.Run("unset fields keep defaults", func(t *testing.T) {
		logger := log.NewDefaultLogger()
		srv := createTLSServer(Config{
			TLS: TLSConfig{
				CertFile: "cert.pem",
				KeyFile:  "key.pem",
			},
		}, logger)

		zhtest.AssertEqual(t, uint16(tls.VersionTLS13), srv.TLSConfig.MinVersion)
		zhtest.AssertEqual(t, uint16(0), srv.TLSConfig.MaxVersion)
		zhtest.AssertNil(t, srv.TLSConfig.CipherSuites)
	})

	t.Run("applied to user supplied server", func(t *testing.T) {
		logger := log.NewDefaultLogger()
		userSrv := &http.Server{}
		srv := createTLSServer(Config{
			TLS: TLSConfig{
				Server:       userSrv,
				MinVersion:   tls.VersionTLS13,
				CipherSuites: suites,
			},
		}, logger)

		zhtest.AssertEqual(t, userSrv, srv)
		zhtest.AssertNotNil(t, srv.TLSConfig)
		zhtest.AssertEqual(t, uint16(tls.VersionTLS13), srv.TLSConfig.MinVersion)
		zhtest.AssertEqual(t, suites, srv.TLSConfig.CipherSuites)
	})

	t.Run("user supplied server without TLS fields untouched", func(t *testing.T) {
		logger := log.NewDefaultLogger()
		userSrv := &http.Server{}
		srv := createTLSServer(Config{
			TLS: TLSConfig{Server: userSrv},
		}, logger)

		zhtest.AssertNil(t, srv.TLSConfig)
	})
}

func TestServer_TLSVersionEnforced(t *testing.T) {
	certFile, keyFile := writeTestCertFiles(t)

	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "127.0.0.1:0",
		},
		TLS: TLSConfig{
			Addr:       "127.0.0.1:0",
			CertFile:   certFile,
			KeyFile:    keyFile,
			MinVersion: tls.VersionTLS13,
			MaxVersion: tls.VersionTLS13,
		},
	})

	go func() {
		_ = server.Start(context.Background())
	}()

	// Wait for the TLS listener to be ready (the configured :0 port is
	// replaced by the actual bound port once the listener is created).
	var tlsAddr string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if addr := server.ListenerTLSAddr(); addr != nil {
			tlsAddr = addr.String()
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	zhtest.AssertNotEmpty(t, tlsAddr)

	// A TLS 1.2 client must be rejected
	_, err := tls.Dial("tcp", tlsAddr, &tls.Config{
		InsecureSkipVerify: true,
		MaxVersion:         tls.VersionTLS12,
	})
	zhtest.AssertError(t, err)

	// A TLS 1.3 client must negotiate TLS 1.3
	conn, err := tls.Dial("tcp", tlsAddr, &tls.Config{
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS13,
	})
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, uint16(tls.VersionTLS13), conn.ConnectionState().Version)
	_ = conn.Close()

	zhtest.AssertNoError(t, server.Shutdown(context.Background()))
}

func TestCreateTLSServer_ExtendedOptions(t *testing.T) {
	curves := []tls.CurveID{tls.X25519, tls.CurveP256}
	protos := []string{"h2"}

	t.Run("curve preferences and session tickets", func(t *testing.T) {
		logger := log.NewDefaultLogger()
		srv := createTLSServer(Config{
			TLS: TLSConfig{
				CertFile:               "cert.pem",
				KeyFile:                "key.pem",
				CurvePreferences:       curves,
				SessionTicketsDisabled: true,
			},
		}, logger)

		zhtest.AssertEqual(t, curves, srv.TLSConfig.CurvePreferences)
		zhtest.AssertTrue(t, srv.TLSConfig.SessionTicketsDisabled)
		// Unset fields keep their defaults.
		zhtest.AssertEqual(t, uint16(tls.VersionTLS13), srv.TLSConfig.MinVersion)
		zhtest.AssertEqual(t, []string{"h2", "http/1.1"}, srv.TLSConfig.NextProtos)
	})

	t.Run("NextProtos overrides the default", func(t *testing.T) {
		logger := log.NewDefaultLogger()
		srv := createTLSServer(Config{
			TLS: TLSConfig{
				CertFile:   "cert.pem",
				KeyFile:    "key.pem",
				NextProtos: protos,
			},
		}, logger)

		zhtest.AssertEqual(t, protos, srv.TLSConfig.NextProtos)
	})

	t.Run("user supplied server without TLSConfig gets framework defaults", func(t *testing.T) {
		logger := log.NewDefaultLogger()
		userSrv := &http.Server{}
		srv := createTLSServer(Config{
			TLS: TLSConfig{
				Server:                 userSrv,
				SessionTicketsDisabled: true,
			},
		}, logger)

		zhtest.AssertEqual(t, uint16(tls.VersionTLS13), srv.TLSConfig.MinVersion)
		zhtest.AssertTrue(t, srv.TLSConfig.SessionTicketsDisabled)
	})
}

// quicTLSConfigServer is an HTTP/3 server that exposes its TLS config through
// the optional ServerWithTLSConfig interface, like the zerohttp-contrib
// adapters do for quic-go's http3.Server. Access is guarded by a mutex because
// Start in AutoTLS mode writes the TLS config before serving.
type quicTLSConfigServer struct {
	mu        sync.Mutex
	tlsConfig *tls.Config
}

func (s *quicTLSConfigServer) ListenAndServe() error                  { return nil }
func (s *quicTLSConfigServer) ListenAndServeTLS(string, string) error { return nil }
func (s *quicTLSConfigServer) Shutdown(ctx context.Context) error     { return nil }
func (s *quicTLSConfigServer) Close() error                           { return nil }

func (s *quicTLSConfigServer) GetTLSConfig() *tls.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tlsConfig
}

func (s *quicTLSConfigServer) SetTLSConfig(cfg *tls.Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tlsConfig = cfg
}

func TestApplyHTTP3TLSConfig(t *testing.T) {
	curves := []tls.CurveID{tls.X25519}

	t.Run("creates an h3 config when missing", func(t *testing.T) {
		h3 := &quicTLSConfigServer{}
		server := New(Config{
			TLS: TLSConfig{
				CurvePreferences:       curves,
				SessionTicketsDisabled: true,
			},
			Extensions: ExtensionsConfig{HTTP3Server: h3},
		})
		server.applyHTTP3TLSConfig(&mockAutocertManager{})

		zhtest.AssertNotNil(t, h3.tlsConfig)
		zhtest.AssertEqual(t, uint16(tls.VersionTLS13), h3.tlsConfig.MinVersion)
		zhtest.AssertEqual(t, []string{"h3"}, h3.tlsConfig.NextProtos)
		zhtest.AssertEqual(t, curves, h3.tlsConfig.CurvePreferences)
		zhtest.AssertTrue(t, h3.tlsConfig.SessionTicketsDisabled)
		zhtest.AssertNotNil(t, h3.tlsConfig.GetCertificate)
	})

	t.Run("keeps h3 ALPN when NextProtos is configured", func(t *testing.T) {
		h3 := &quicTLSConfigServer{}
		server := New(Config{
			TLS: TLSConfig{
				NextProtos: []string{"h2", "acme-tls/1"},
			},
			Extensions: ExtensionsConfig{HTTP3Server: h3},
		})
		server.applyHTTP3TLSConfig(&mockAutocertManager{})

		// HTTPS ALPN must not leak into the QUIC server.
		zhtest.AssertEqual(t, []string{"h3"}, h3.tlsConfig.NextProtos)
	})

	t.Run("installs the ECDSA manager hook on an existing config", func(t *testing.T) {
		raw := &mockAutocertManager{}
		h3 := &quicTLSConfigServer{tlsConfig: &tls.Config{
			GetCertificate: raw.GetCertificate,
			NextProtos:     []string{"h3"},
		}}
		server := New(Config{Extensions: ExtensionsConfig{HTTP3Server: h3}})
		server.applyHTTP3TLSConfig(&ecdsaOnlyManager{Manager: raw})

		// The hook must call the manager passed in (the ECDSA-normalizing
		// wrapper in AutoTLS mode), not the raw manager baked into the
		// adapter's config.
		_, err := h3.tlsConfig.GetCertificate(&tls.ClientHelloInfo{ServerName: "example.com"})
		zhtest.AssertNoError(t, err)
		zhtest.AssertTrue(t, raw.getCertificateCalled)
	})

	t.Run("cert-file mode creates a config without an autocert hook", func(t *testing.T) {
		h3 := &quicTLSConfigServer{}
		server := New(Config{
			TLS: TLSConfig{
				CurvePreferences:       curves,
				SessionTicketsDisabled: true,
			},
			Extensions: ExtensionsConfig{HTTP3Server: h3},
		})
		server.applyHTTP3TLSConfig(nil)

		zhtest.AssertNotNil(t, h3.tlsConfig)
		zhtest.AssertEqual(t, uint16(tls.VersionTLS13), h3.tlsConfig.MinVersion)
		zhtest.AssertEqual(t, curves, h3.tlsConfig.CurvePreferences)
		zhtest.AssertTrue(t, h3.tlsConfig.SessionTicketsDisabled)
		zhtest.AssertNil(t, h3.tlsConfig.GetCertificate)
	})

	t.Run("cert-file mode applies options to an existing config without panicking", func(t *testing.T) {
		h3 := &quicTLSConfigServer{tlsConfig: &tls.Config{
			NextProtos: []string{"h3"},
		}}
		server := New(Config{
			TLS:        TLSConfig{SessionTicketsDisabled: true},
			Extensions: ExtensionsConfig{HTTP3Server: h3},
		})

		// A nil manager must not be dereferenced when installing the hook.
		server.applyHTTP3TLSConfig(nil)

		zhtest.AssertTrue(t, h3.tlsConfig.SessionTicketsDisabled)
		zhtest.AssertNil(t, h3.tlsConfig.GetCertificate)
	})

	t.Run("leaves servers without TLS accessor alone", func(t *testing.T) {
		h3 := &mockHTTP3Server{}
		server := New(Config{
			TLS:        TLSConfig{MinVersion: tls.VersionTLS12},
			Extensions: ExtensionsConfig{HTTP3Server: h3},
		})
		// Must not panic.
		server.applyHTTP3TLSConfig(&mockAutocertManager{})
	})
}

func TestServer_Start_AutoTLS_AppliesTLSOptionsToH3(t *testing.T) {
	h3 := &quicTLSConfigServer{}
	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "localhost:0",
		},
		TLS: TLSConfig{
			Addr:                   "localhost:0",
			SessionTicketsDisabled: true,
		},
		Extensions: ExtensionsConfig{
			AutocertManager: &mockAutocertManager{},
			HTTP3Server:     h3,
		},
	})

	go func() {
		_ = server.Start(context.Background())
	}()

	deadline := time.Now().Add(2 * time.Second)
	var got *tls.Config
	for time.Now().Before(deadline) {
		if cfg := h3.GetTLSConfig(); cfg != nil && cfg.SessionTicketsDisabled {
			got = cfg
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	zhtest.AssertNotNil(t, got)
	zhtest.AssertTrue(t, got.SessionTicketsDisabled)
	zhtest.AssertEqual(t, []string{"h3"}, got.NextProtos)
	zhtest.AssertNotNil(t, got.GetCertificate)
	zhtest.AssertNoError(t, server.Shutdown(context.Background()))
}

// configWithListener adds an already bound HTTP listener and a matching server
// address to cfg, so tests exercise configured listeners without mutating
// unexported fields.
func configWithListener(t *testing.T, cfg Config) Config {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	cfg.HTTP.Listener = ln
	if cfg.HTTP.Server == nil {
		cfg.HTTP.Server = &http.Server{Addr: ln.Addr().String()}
	}
	return cfg
}

// testServerWithListener creates a server configured with a bound HTTP
// listener and returns the listener alongside it.
func testServerWithListener(t *testing.T, cfg Config) (*Server, net.Listener) {
	t.Helper()

	cfg = configWithListener(t, cfg)
	return New(cfg), cfg.HTTP.Listener
}

func TestServer_Start_UsesConfiguredListener(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	app := New(Config{
		HTTP: HTTPConfig{
			Listener: listener,
		},
	})
	app.GET("/ping", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.Text(w, http.StatusOK, "pong")
	}))

	go func() { _ = app.Start(context.Background()) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = app.Shutdown(ctx)
	})

	addr := app.ListenerAddr()
	zhtest.AssertNotNil(t, addr)
	zhtest.AssertEqual(t, listener.Addr().String(), addr.String())

	resp := getEventually(t, "http://"+addr.String()+"/ping")
	defer func() { _ = resp.Body.Close() }()
	zhtest.AssertEqual(t, http.StatusOK, resp.StatusCode)
}

func TestServer_Start_EphemeralPort(t *testing.T) {
	app := New(Config{
		HTTP: HTTPConfig{
			Addr: "127.0.0.1:0",
		},
	})
	app.GET("/ping", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.Text(w, http.StatusOK, "pong")
	}))

	go func() { _ = app.Start(context.Background()) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = app.Shutdown(ctx)
	})

	var addr net.Addr
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if addr = app.ListenerAddr(); addr != nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	zhtest.AssertNotNil(t, addr)
	zhtest.AssertNotEqual(t, "127.0.0.1:0", addr.String())

	_, port, err := net.SplitHostPort(addr.String())
	zhtest.AssertNoError(t, err)
	zhtest.AssertNotEqual(t, "0", port)

	resp := getEventually(t, "http://"+addr.String()+"/ping")
	defer func() { _ = resp.Body.Close() }()
	zhtest.AssertEqual(t, http.StatusOK, resp.StatusCode)
}

func TestServer_Start_HTTPBindError(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)
	defer func() { _ = occupied.Close() }()

	app := New(Config{
		HTTP: HTTPConfig{
			Addr: occupied.Addr().String(),
		},
	})

	err = app.Start(context.Background())
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "failed to create HTTP listener")
}

// getEventually GETs url until the server accepts connections or the timeout
// expires, so tests do not race the serve loop.
func getEventually(t *testing.T, url string) *http.Response {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			return resp
		}
		lastErr = err
		time.Sleep(time.Millisecond)
	}
	zhtest.AssertFailf(t, "GET %s failed: %v", url, lastErr)
	return nil
}

// failAcceptListener is a listener whose Accept fails once fail is closed.
type failAcceptListener struct {
	net.Listener
	fail chan struct{}
}

func (l *failAcceptListener) Accept() (net.Conn, error) {
	<-l.fail
	return nil, errors.New("accept failed")
}

func TestServer_Start_StopsAllServersOnFatalError(t *testing.T) {
	realListener, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)
	t.Cleanup(func() { _ = realListener.Close() })

	listener := &failAcceptListener{Listener: realListener, fail: make(chan struct{})}

	app := New(Config{
		HTTP: HTTPConfig{
			Listener: listener,
		},
		Metrics: metrics.Config{
			Enabled:    new(true),
			ServerAddr: new("127.0.0.1:0"),
		},
	})
	app.GET("/ping", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.Text(w, http.StatusOK, "pong")
	}))

	startDone := make(chan error, 1)
	go func() {
		startDone <- app.Start(context.Background())
	}()

	// Wait until the metrics listener is bound before failing the HTTP server.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && app.MetricsAddr() == nil {
		time.Sleep(time.Millisecond)
	}
	zhtest.AssertNotNil(t, app.MetricsAddr())

	close(listener.fail)

	select {
	case err := <-startDone:
		zhtest.AssertError(t, err)
		zhtest.AssertErrorContains(t, err, "accept failed")
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "Start did not return after the fatal server error")
	}

	// The first fatal error stops the other servers, including metrics.
	metricsAddr := app.MetricsAddr()
	zhtest.AssertNotNil(t, metricsAddr)

	resp, err := http.Get("http://" + metricsAddr.String() + "/metrics")
	if err == nil {
		_ = resp.Body.Close()
		zhtest.AssertFail(t, "metrics server still accepting requests after fatal error")
	}
}

// cleanupServer registers a test cleanup that shuts the server down, so
// lifecycle servers do not leak between tests.
func cleanupServer(t *testing.T, server *Server) {
	t.Helper()

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})
}
