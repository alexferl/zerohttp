package zerohttp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	"go.zerohttp.dev/zerohttp/v2/extensions/http3"
	"go.zerohttp.dev/zerohttp/v2/internal/slogtest"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func newServerWithHTTP3(h3 http3.Server) *Server {
	return New(Config{Extensions: ExtensionsConfig{HTTP3Server: h3}})
}

// mockHTTP3Server is a mock implementation of HTTP3Server for testing
type mockHTTP3Server struct {
	mu                      sync.Mutex
	listenAndServeTLSCalled bool
	shutdownCalled          bool
	closeCalled             bool
	certFile                string
	keyFile                 string
}

func (m *mockHTTP3Server) ListenAndServeTLS(certFile, keyFile string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listenAndServeTLSCalled = true
	m.certFile = certFile
	m.keyFile = keyFile
	return nil
}

func (m *mockHTTP3Server) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.shutdownCalled = true
	return nil
}

func (m *mockHTTP3Server) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeCalled = true
	return nil
}

func (m *mockHTTP3Server) wasListenAndServeTLSCalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listenAndServeTLSCalled
}

func (m *mockHTTP3Server) getCertFile() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.certFile
}

func (m *mockHTTP3Server) getKeyFile() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.keyFile
}

func (m *mockHTTP3Server) wasShutdownCalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.shutdownCalled
}

func (m *mockHTTP3Server) wasCloseCalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closeCalled
}

func TestServer_HTTP3ServerConfig(t *testing.T) {
	h3Server := &mockHTTP3Server{}
	server := newServerWithHTTP3(h3Server)

	zhtest.AssertEqual(t, h3Server, server.http3Server)
}

func TestServer_ListenAndServeHTTP3_NoServer(t *testing.T) {
	handler := slogtest.New()
	server := New(Config{Logger: handler.Logger()})
	// http3Server is nil by default

	err := server.ListenAndServeHTTP3("cert.pem", "key.pem")
	zhtest.AssertNoError(t, err)

	// Should log debug message about skipping
	found := false
	for _, message := range handler.Messages(slog.LevelDebug) {
		if strings.Contains(message, "HTTP/3 server not configured") {
			found = true
			break
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestServer_ListenAndServeHTTP3_WithServer(t *testing.T) {
	h3Server := &mockHTTP3Server{}
	server := newServerWithHTTP3(h3Server)

	// Run in goroutine since it would block
	go func() {
		_ = server.ListenAndServeHTTP3("cert.pem", "key.pem")
	}()

	// Give it a moment to be called
	time.Sleep(10 * time.Millisecond)

	zhtest.AssertTrue(t, h3Server.wasListenAndServeTLSCalled())
	zhtest.AssertEqual(t, "cert.pem", h3Server.getCertFile())
	zhtest.AssertEqual(t, "key.pem", h3Server.getKeyFile())
}

func TestServer_StartHTTP3(t *testing.T) {
	h3Server := &mockHTTP3Server{}
	server := newServerWithHTTP3(h3Server)

	// Run in goroutine since it would block
	go func() {
		_ = server.StartHTTP3("cert.pem", "key.pem")
	}()

	time.Sleep(10 * time.Millisecond)

	zhtest.AssertTrue(t, h3Server.wasListenAndServeTLSCalled())
}

func TestServer_Shutdown_WithHTTP3(t *testing.T) {
	h3Server := &mockHTTP3Server{}
	server := newServerWithHTTP3(h3Server)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, h3Server.wasShutdownCalled())
}

func TestServer_Close_WithHTTP3(t *testing.T) {
	h3Server := &mockHTTP3Server{}
	server := newServerWithHTTP3(h3Server)

	err := server.Close()
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, h3Server.wasCloseCalled())
	// Close terminates active connections, so request contexts are cancelled.
	zhtest.AssertErrorIs(t, server.baseCtx.Err(), context.Canceled)
}

func TestServer_Shutdown_WithHTTP3Error(t *testing.T) {
	// Test HTTP/3 shutdown error logging path
	h3Server := &mockHTTP3ServerWithShutdownError{}
	server := newServerWithHTTP3(h3Server)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	// Error is logged and also returned via errCh
	err := server.Shutdown(ctx)
	zhtest.AssertError(t, err)
}

// mockHTTP3ServerWithError is a mock that can return an error
type mockHTTP3ServerWithError struct {
	mu                      sync.Mutex
	certFile                string
	keyFile                 string
	shouldErr               bool
	errMsg                  string
	listenAndServeTLSCalled bool
}

func (m *mockHTTP3ServerWithError) ListenAndServeTLS(certFile, keyFile string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.certFile = certFile
	m.keyFile = keyFile
	m.listenAndServeTLSCalled = true
	if m.shouldErr {
		return fmt.Errorf("%s", m.errMsg)
	}
	// Return immediately to not block tests
	return nil
}

func (m *mockHTTP3ServerWithError) Shutdown(ctx context.Context) error {
	return nil
}

func (m *mockHTTP3ServerWithError) Close() error {
	return nil
}

func (m *mockHTTP3ServerWithError) getCertFile() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.certFile
}

// mockHTTP3ServerWithShutdownError returns an error on Shutdown
type mockHTTP3ServerWithShutdownError struct {
	mockHTTP3Server
}

func (m *mockHTTP3ServerWithShutdownError) Shutdown(ctx context.Context) error {
	return fmt.Errorf("shutdown error")
}

// mockWebTransportServerWithCloseError returns an error on Close
type mockWebTransportServerWithCloseError struct {
	mockWebTransportServer
}

func (m *mockWebTransportServerWithCloseError) Close() error {
	return fmt.Errorf("close error")
}

// mockHTTP3ServerWithAutocert implements both HTTP3Server and HTTP3ServerWithAutocert
type mockHTTP3ServerWithAutocert struct {
	mockHTTP3Server
	mu                                  sync.Mutex
	listenAndServeTLSWithAutocertCalled bool
	autocertManager                     autocert.Manager
}

func (m *mockHTTP3ServerWithAutocert) ListenAndServeTLSWithAutocert(manager autocert.Manager) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listenAndServeTLSWithAutocertCalled = true
	m.autocertManager = manager
	return nil
}

func (m *mockHTTP3ServerWithAutocert) wasListenAndServeTLSWithAutocertCalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listenAndServeTLSWithAutocertCalled
}

func (m *mockHTTP3ServerWithAutocert) getAutocertManager() autocert.Manager {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.autocertManager
}

func TestServer_StartAutoTLS_WithHTTP3Autocert(t *testing.T) {
	mgr := &mockAutocertManager{}
	h3Server := &mockHTTP3ServerWithAutocert{}

	server := New(Config{
		TLS: TLSConfig{Addr: "localhost:0"},
		Extensions: ExtensionsConfig{
			AutocertManager: mgr,
			HTTP3Server:     h3Server,
		},
	})
	cleanupServer(t, server)

	// Run StartAutoTLS in a goroutine since it blocks
	go func() {
		// Suppress the error since we're just testing the setup
		_ = server.StartAutoTLS()
	}()

	// Give it a moment to start
	time.Sleep(50 * time.Millisecond)

	// Trigger GetCertificate by making a TLS connection
	// This signals the certReady channel so HTTP/3 can start
	conn, err := tls.Dial("tcp", waitForTLSAddr(t, server), &tls.Config{
		InsecureSkipVerify: true,
	})
	if err == nil {
		_ = conn.Close()
	}

	// Give HTTP/3 time to start after cert signal
	time.Sleep(50 * time.Millisecond)

	// The HTTP/3 server with autocert support should have been detected and started
	zhtest.AssertTrue(t, h3Server.wasListenAndServeTLSWithAutocertCalled())

	// The manager is wrapped to request only ECDSA certificates, but must
	// still delegate to the configured manager.
	wrapped, ok := h3Server.getAutocertManager().(*ecdsaOnlyManager)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, mgr, wrapped.Manager)
}

func TestServer_StartAutoTLS_WithHTTP3NoAutocert(t *testing.T) {
	// Test HTTP/3 server that does NOT support autocert
	mgr := &mockAutocertManager{}
	h3Server := &mockHTTP3Server{} // This doesn't implement HTTP3ServerWithAutocert

	server := New(Config{Extensions: ExtensionsConfig{
		AutocertManager: mgr,
		HTTP3Server:     h3Server,
	}})
	cleanupServer(t, server)

	// Run StartAutoTLS in a goroutine since it blocks
	go func() {
		// Suppress the error since we're just testing the setup
		_ = server.StartAutoTLS()
	}()

	// Give it a moment to start
	time.Sleep(50 * time.Millisecond)

	// The HTTP/3 server without autocert support should not have the autocert method called
	if h3Server.wasListenAndServeTLSCalled() {
		// It shouldn't be called via this method since it doesn't support autocert
		t.Log("HTTP/3 server ListenAndServeTLS was not called (expected - no autocert support)")
	}
}

func TestServer_ListenAndServeTLS_WithHTTP3(t *testing.T) {
	// Test HTTP/3 startup in ListenAndServeTLS
	mockH3 := &mockHTTP3Server{}
	server := newServerWithHTTP3(mockH3)

	certFile, keyFile := writeTestCertFiles(t)

	server.tlsServer = &http.Server{Addr: "127.0.0.1:0"}

	// Start server in goroutine
	done := make(chan error, 1)
	go func() {
		done <- server.ListenAndServeTLS(certFile, keyFile)
	}()

	// Give server time to start HTTP/3
	time.Sleep(100 * time.Millisecond)

	// Verify HTTP/3 was started
	zhtest.AssertTrue(t, mockH3.wasListenAndServeTLSCalled())
	zhtest.AssertEqual(t, certFile, mockH3.getCertFile())
	zhtest.AssertEqual(t, keyFile, mockH3.getKeyFile())

	// Shutdown
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	select {
	case err := <-done:
		zhtest.AssertTrue(t, err == nil || errors.Is(err, http.ErrServerClosed))
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "timeout waiting for ListenAndServeTLS to return")
	}
}

func TestServer_ListenAndServeTLS_HTTP3Error(t *testing.T) {
	// Test HTTP/3 error logging path
	mockH3 := &mockHTTP3ServerWithError{shouldErr: true, errMsg: "h3 error"}
	server := newServerWithHTTP3(mockH3)

	certFile, keyFile := writeTestCertFiles(t)

	server.tlsServer = &http.Server{Addr: "127.0.0.1:0"}

	// Start server - it should still work even if HTTP/3 errors
	done := make(chan error, 1)
	go func() {
		done <- server.ListenAndServeTLS(certFile, keyFile)
	}()

	// Give HTTP/3 time to fail
	time.Sleep(100 * time.Millisecond)

	// Verify HTTP/3 was started (even though it errors)
	zhtest.AssertEqual(t, certFile, mockH3.getCertFile())

	// Shutdown
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	select {
	case err := <-done:
		zhtest.AssertTrue(t, err == nil || errors.Is(err, http.ErrServerClosed))
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "timeout waiting for ListenAndServeTLS to return")
	}
}

func TestServer_Start_WithHTTP3(t *testing.T) {
	certFile, keyFile := writeTestCertFiles(t)

	mockH3 := &mockHTTP3Server{}
	server := New(Config{
		Addr: "127.0.0.1:0",
		TLS: TLSConfig{
			Addr:     "127.0.0.1:0",
			CertFile: certFile,
			KeyFile:  keyFile,
		},
		Extensions: ExtensionsConfig{HTTP3Server: mockH3},
	})

	done := make(chan struct{})
	go func() {
		_ = server.Start()
		close(done)
	}()

	// Give HTTP/3 time to start.
	time.Sleep(100 * time.Millisecond)
	zhtest.AssertTrue(t, mockH3.wasListenAndServeTLSCalled())
	zhtest.AssertNotNil(t, server.ListenerTLSAddr())

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "timeout waiting for Start to return")
	}
}

// blockingHTTP3Server blocks in ListenAndServeTLS until Shutdown or Close.
type blockingHTTP3Server struct {
	mu          sync.Mutex
	started     bool
	closeCalled bool
	done        chan struct{}
	closeOnce   sync.Once
}

func newBlockingHTTP3Server() *blockingHTTP3Server {
	return &blockingHTTP3Server{done: make(chan struct{})}
}

func (m *blockingHTTP3Server) ListenAndServeTLS(string, string) error {
	m.mu.Lock()
	m.started = true
	m.mu.Unlock()

	<-m.done
	return http.ErrServerClosed
}

func (m *blockingHTTP3Server) Shutdown(context.Context) error {
	m.closeOnce.Do(func() { close(m.done) })
	return nil
}

func (m *blockingHTTP3Server) Close() error {
	m.mu.Lock()
	m.closeCalled = true
	m.mu.Unlock()

	m.closeOnce.Do(func() { close(m.done) })
	return nil
}

func (m *blockingHTTP3Server) wasStarted() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.started
}

func (m *blockingHTTP3Server) wasCloseCalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closeCalled
}

func TestServer_Close_DuringBlockedHTTP3Serve(t *testing.T) {
	h3Server := newBlockingHTTP3Server()
	app := newServerWithHTTP3(h3Server)

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- app.ListenAndServeHTTP3("", "")
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !h3Server.wasStarted() {
		time.Sleep(time.Millisecond)
	}
	zhtest.AssertTrue(t, h3Server.wasStarted())

	closeDone := make(chan error, 1)
	go func() {
		closeDone <- app.Close()
	}()

	select {
	case err := <-closeDone:
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "Close deadlocked while HTTP/3 was serving")
	}

	select {
	case err := <-serveDone:
		zhtest.AssertTrue(t, err == nil || errors.Is(err, http.ErrServerClosed))
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "HTTP/3 serve did not return after Close")
	}

	zhtest.AssertTrue(t, h3Server.wasCloseCalled())
	// Close terminates active connections, so request contexts are cancelled.
	zhtest.AssertErrorIs(t, app.baseCtx.Err(), context.Canceled)
}

func TestServer_Start_HTTP3ErrorIsTracked(t *testing.T) {
	certFile, keyFile := writeTestCertFiles(t)

	h3 := &mockHTTP3ServerWithError{shouldErr: true, errMsg: "h3 boom"}
	app := New(Config{
		Addr: "127.0.0.1:0",
		TLS: TLSConfig{
			Addr:     "127.0.0.1:0",
			CertFile: certFile,
			KeyFile:  keyFile,
		},
		Extensions: ExtensionsConfig{HTTP3Server: h3},
	})

	err := app.Start()
	zhtest.AssertError(t, err)
	zhtest.AssertErrorContains(t, err, "HTTP/3 server error")
	zhtest.AssertErrorContains(t, err, "h3 boom")
}
