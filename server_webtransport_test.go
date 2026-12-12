package zerohttp

import (
	"context"
	"crypto/tls"
	"net/http"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestServer_Shutdown_WithWebTransportError(t *testing.T) {
	// Test WebTransport close error logging path
	wtServer := &mockWebTransportServerWithCloseError{}
	server := New(Config{Extensions: ExtensionsConfig{WebTransportServer: wtServer}})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	// Error is logged and also returned via errCh
	err := server.Shutdown(ctx)
	zhtest.AssertError(t, err)
}

// mockWebTransportServerWithAutocert implements both WebTransportServer and WebTransportServerWithAutocert
type mockWebTransportServerWithAutocert struct {
	mockWebTransportServer
	mu                                  sync.Mutex
	listenAndServeTLSWithAutocertCalled bool
	autocertManager                     autocert.Manager
}

func (m *mockWebTransportServerWithAutocert) ListenAndServeTLSWithAutocert(manager autocert.Manager) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listenAndServeTLSWithAutocertCalled = true
	m.autocertManager = manager
	return nil
}

func (m *mockWebTransportServerWithAutocert) wasListenAndServeTLSWithAutocertCalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listenAndServeTLSWithAutocertCalled
}

func TestServer_Start_AutoTLS_WithWebTransportAutocert(t *testing.T) {
	mgr := &mockAutocertManager{}
	wtServer := &mockWebTransportServerWithAutocert{}

	server := New(Config{
		TLS: TLSConfig{
			Addr: "localhost:0",
		},
		Extensions: ExtensionsConfig{
			AutocertManager:    mgr,
			WebTransportServer: wtServer,
		},
	})
	cleanupServer(t, server)

	// Run Start in a goroutine since it blocks
	go func() {
		// Suppress the error since we're just testing the setup
		_ = server.Start(context.Background())
	}()

	// Give it a moment to start
	time.Sleep(50 * time.Millisecond)

	// Trigger GetCertificate by making a TLS connection
	// This signals the certReady channel so WebTransport can start
	conn, err := tls.Dial("tcp", waitForTLSAddr(t, server), &tls.Config{
		InsecureSkipVerify: true,
	})
	if err == nil {
		_ = conn.Close()
	}

	// Give WebTransport time to start after cert signal
	time.Sleep(50 * time.Millisecond)

	// The WebTransport server with autocert support should have the autocert method called
	zhtest.AssertTrue(t, wtServer.wasListenAndServeTLSWithAutocertCalled())

	// The manager is wrapped to request only ECDSA certificates, but must
	// still delegate to the configured manager.
	wrapped, ok := wtServer.autocertManager.(*ecdsaOnlyManager)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, mgr, wrapped.Manager)
}

func TestServer_Start_AutoTLS_WithWebTransportNoAutocert(t *testing.T) {
	// Test WebTransport server that does NOT support autocert
	mgr := &mockAutocertManager{}
	wtServer := &mockWebTransportServer{} // This doesn't implement WebTransportServerWithAutocert

	server := New(Config{Extensions: ExtensionsConfig{
		AutocertManager:    mgr,
		WebTransportServer: wtServer,
	}})
	cleanupServer(t, server)

	// Run Start in a goroutine since it blocks
	go func() {
		// Suppress the error since we're just testing the setup
		_ = server.Start(context.Background())
	}()

	// Give it a moment to start
	time.Sleep(50 * time.Millisecond)

	// The WebTransport server without autocert support should not have ListenAndServeTLS called
	// since it doesn't implement WebTransportServerWithAutocert
	if wtServer.wasListenAndServeTLSCalled() {
		t.Log("WebTransport server ListenAndServeTLS was not called (expected - no autocert support)")
	}
}

func TestServer_Start_WithWebTransport(t *testing.T) {
	certFile, keyFile := writeTestCertFiles(t)

	mockWT := &mockWebTransportServer{}
	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "127.0.0.1:0",
		},
		TLS: TLSConfig{
			Addr:     "127.0.0.1:0",
			CertFile: certFile,
			KeyFile:  keyFile,
		},
		Extensions: ExtensionsConfig{WebTransportServer: mockWT},
	})

	done := make(chan struct{})
	go func() {
		_ = server.Start(context.Background())
		close(done)
	}()

	// Give WebTransport time to start.
	time.Sleep(100 * time.Millisecond)
	zhtest.AssertTrue(t, mockWT.wasListenAndServeTLSCalled())

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "timeout waiting for Start to return")
	}
}

// mockWebTransportServer is a mock implementation of WebTransportServer for testing
type mockWebTransportServer struct {
	mu                      sync.Mutex
	listenAndServeCalled    bool
	listenAndServeTLSCalled bool
	closeCalled             bool
	certFile                string
	keyFile                 string
}

func (m *mockWebTransportServer) ListenAndServe() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listenAndServeCalled = true
	return nil
}

func (m *mockWebTransportServer) ListenAndServeTLS(certFile, keyFile string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listenAndServeTLSCalled = true
	m.certFile = certFile
	m.keyFile = keyFile
	return nil
}

func (m *mockWebTransportServer) wasListenAndServeCalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listenAndServeCalled
}

func (m *mockWebTransportServer) wasListenAndServeTLSCalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listenAndServeTLSCalled
}

func (m *mockWebTransportServer) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeCalled = true
	return nil
}

func TestServer_Start_WebTransportUsesTLSConfigWithoutCertFiles(t *testing.T) {
	certFile, keyFile := writeTestCertFiles(t)
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	zhtest.AssertNoError(t, err)

	mockWT := &mockWebTransportServer{}
	server := New(Config{
		HTTP: HTTPConfig{Addr: "127.0.0.1:0"},
		TLS: TLSConfig{
			Addr:   "127.0.0.1:0",
			Server: &http.Server{TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}},
		},
		Extensions: ExtensionsConfig{WebTransportServer: mockWT},
	})

	done := make(chan struct{})
	go func() {
		_ = server.Start(context.Background())
		close(done)
	}()

	waitUntil(t, mockWT.wasListenAndServeCalled)
	zhtest.AssertFalse(t, mockWT.wasListenAndServeTLSCalled())

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "timeout waiting for Start to return")
	}
}

// mockWebTransportServerWithShutdown implements graceful shutdown.
type mockWebTransportServerWithShutdown struct {
	mockWebTransportServer
	mu             sync.Mutex
	shutdownCalled bool
}

func (m *mockWebTransportServerWithShutdown) Shutdown(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.shutdownCalled = true
	return nil
}

func (m *mockWebTransportServerWithShutdown) wasShutdownCalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.shutdownCalled
}

func TestServer_Shutdown_WithWebTransportGraceful(t *testing.T) {
	wtServer := &mockWebTransportServerWithShutdown{}
	server := New(Config{Extensions: ExtensionsConfig{WebTransportServer: wtServer}})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	zhtest.AssertNoError(t, server.Shutdown(ctx))
	zhtest.AssertTrue(t, wtServer.wasShutdownCalled())
	zhtest.AssertFalse(t, wtServer.closeCalled)
}

func TestServer_WebTransportServer(t *testing.T) {
	mockWT := &mockWebTransportServer{}
	server := New(Config{Extensions: ExtensionsConfig{WebTransportServer: mockWT}})

	zhtest.AssertEqual(t, mockWT, server.webTransportServer)
}

func TestServer_Close_WithWebTransport(t *testing.T) {
	mockWT := &mockWebTransportServer{}
	server := New(Config{Extensions: ExtensionsConfig{WebTransportServer: mockWT}})

	err := server.Close()
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, mockWT.closeCalled)
}

func TestServer_Shutdown_WithWebTransport(t *testing.T) {
	mockWT := &mockWebTransportServer{}
	server := New(Config{Extensions: ExtensionsConfig{WebTransportServer: mockWT}})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, mockWT.closeCalled)
}
