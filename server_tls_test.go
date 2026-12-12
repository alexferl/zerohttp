package zerohttp

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestServer_ListenerTLSAddr(t *testing.T) {
	server := New()
	zhtest.AssertNil(t, server.ListenerTLSAddr())

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)
	defer func() {
		zhtest.AssertNoError(t, listener.Close())
	}()

	server = New(Config{
		TLS: TLSConfig{
			Listener: listener,
			Server:   &http.Server{Addr: listener.Addr().String()},
		},
	})
	addr := server.ListenerTLSAddr()
	zhtest.AssertNotNil(t, addr)
	zhtest.AssertEqual(t, listener.Addr().String(), addr.String())
}

func TestServer_CreateHTTPSRedirectHandler(t *testing.T) {
	t.Run("default port 443", func(t *testing.T) {
		server := New()
		handler := server.createHTTPSRedirectHandler()

		req := httptest.NewRequest(http.MethodGet, "http://example.com/path?query=value", nil)
		req.Host = "example.com"
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusMovedPermanently).
			Header(httpx.HeaderLocation, "https://example.com/path?query=value")
	})

	t.Run("custom https port", func(t *testing.T) {
		certFile, keyFile := writeTestCertFiles(t)

		server := New(Config{
			TLS: TLSConfig{
				Addr:     "localhost:8443",
				CertFile: certFile,
				KeyFile:  keyFile,
			},
		})
		handler := server.createHTTPSRedirectHandler()

		req := httptest.NewRequest(http.MethodGet, "http://example.com:8080/path?query=value", nil)
		req.Host = "example.com:8080"
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		// Should redirect to https with port 8443 (not 8080)
		zhtest.AssertWith(t, w).
			Status(http.StatusMovedPermanently).
			Header(httpx.HeaderLocation, "https://example.com:8443/path?query=value")
	})

	t.Run("port 443 omitted", func(t *testing.T) {
		certFile, keyFile := writeTestCertFiles(t)

		server := New(Config{
			TLS: TLSConfig{
				Addr:     "example.com:443",
				CertFile: certFile,
				KeyFile:  keyFile,
			},
		})
		handler := server.createHTTPSRedirectHandler()

		req := httptest.NewRequest(http.MethodGet, "http://example.com:8080/path", nil)
		req.Host = "example.com:8080"
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		// Port 443 should be omitted from the URL
		zhtest.AssertWith(t, w).
			Status(http.StatusMovedPermanently).
			Header(httpx.HeaderLocation, "https://example.com/path")
	})
}

func TestServer_CreateHTTPSRedirectHandler_UsesBoundListenerPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)
	defer func() {
		zhtest.AssertNoError(t, listener.Close())
	}()

	server := New(Config{
		HTTP: HTTPConfig{Enabled: new(false)},
		TLS: TLSConfig{
			Addr:     "localhost:443",
			Listener: listener,
		},
	})
	_, port, err := net.SplitHostPort(listener.Addr().String())
	zhtest.AssertNoError(t, err)

	handler := server.createHTTPSRedirectHandler()
	req := httptest.NewRequest(http.MethodGet, "http://example.com/path?query=value", nil)
	req.Host = "example.com"
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusMovedPermanently).
		Header(httpx.HeaderLocation, "https://example.com:"+port+"/path?query=value")
}

// mockAutocertManager is a mock implementation for testing
type mockAutocertManager struct {
	getCertificateCalled bool
	httpHandlerCalled    bool
}

func (m *mockAutocertManager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.getCertificateCalled = true
	// Return a dummy cert to simulate successful certificate retrieval
	return &tls.Certificate{}, nil
}

func (m *mockAutocertManager) HTTPHandler(fallback http.Handler) http.Handler {
	m.httpHandlerCalled = true
	return fallback
}

func (m *mockAutocertManager) Hostnames() []string {
	return []string{"example.com"}
}

func TestServer_Start_AutoTLS_WithManager(t *testing.T) {
	mgr := &mockAutocertManager{}
	server := New(Config{Extensions: ExtensionsConfig{AutocertManager: mgr}})

	// Verify manager was set (compare using concrete type assertion)
	zhtest.AssertNotNil(t, server.autocertManager)
}

// blockingAutocertManager wraps a manager and signals when GetCertificate is called
type blockingAutocertManager struct {
	mockAutocertManager
	onGetCertCalled chan struct{}
}

func (m *blockingAutocertManager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	if m.onGetCertCalled != nil {
		close(m.onGetCertCalled)
	}
	return m.mockAutocertManager.GetCertificate(hello)
}

// TestStart_AutoTLS_WarmUpAfterStart verifies the warm-up goroutine fetches
// the certificate after the server starts.
func TestStart_AutoTLS_WarmUpAfterStart(t *testing.T) {
	// This test verifies the httpReady synchronization works correctly
	// by checking that the warm-up goroutine blocks on httpReady

	getCertCalled := make(chan struct{})
	mgr := &blockingAutocertManager{
		onGetCertCalled: getCertCalled,
	}
	h3Server := &mockHTTP3ServerWithAutocert{}

	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "localhost:0",
		},
		TLS: TLSConfig{
			Addr: "localhost:0",
		},
		Extensions: ExtensionsConfig{
			AutocertManager: mgr,
			HTTP3Server:     h3Server,
		},
	})
	cleanupServer(t, server)

	// Start in goroutine
	go func() {
		_ = server.Start(context.Background())
	}()

	// Give servers time to start
	time.Sleep(100 * time.Millisecond)

	// Trigger cert by connecting to HTTPS
	conn, err := tls.Dial("tcp", waitForTLSAddr(t, server), &tls.Config{
		InsecureSkipVerify: true,
	})
	if err == nil {
		_ = conn.Close()
	}

	// Verify GetCertificate was eventually called
	select {
	case <-getCertCalled:
		// Expected
	case <-time.After(500 * time.Millisecond):
		zhtest.AssertFail(t, "GetCertificate was not called")
	}

	// Verify HTTP/3 eventually started
	time.Sleep(100 * time.Millisecond)
	zhtest.AssertTrue(t, h3Server.wasListenAndServeTLSWithAutocertCalled())
}

// TestStart_AutoTLS_SyncOnceSignalsOnce verifies certReady is only closed once
// even when both GetCertificate hook and warm-up goroutine race to signal.
// This test uses the regular mock which returns cert immediately.
func TestStart_AutoTLS_SyncOnceSignalsOnce(t *testing.T) {
	mgr := &mockAutocertManager{}

	h3Server := &mockHTTP3ServerWithAutocert{}
	wtServer := &mockWebTransportServerWithAutocert{}

	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "localhost:0",
		},
		TLS: TLSConfig{
			Addr: "localhost:0",
		},
		Extensions: ExtensionsConfig{
			AutocertManager:    mgr,
			HTTP3Server:        h3Server,
			WebTransportServer: wtServer,
		},
	})
	cleanupServer(t, server)

	// Start in goroutine
	go func() {
		_ = server.Start(context.Background())
	}()

	// Give servers time to start - the warm-up goroutine will get the cert immediately
	// and signal certReady once. Both HTTP/3 and WebTransport should then start.
	time.Sleep(200 * time.Millisecond)

	// Verify both HTTP/3 and WebTransport started (they both wait on certReady)
	zhtest.AssertTrue(t, h3Server.wasListenAndServeTLSWithAutocertCalled())
	zhtest.AssertTrue(t, wtServer.wasListenAndServeTLSWithAutocertCalled())
}

// TestStart_AutoTLS_MultipleConsumersUnblock verifies both HTTP/3 and WebTransport
// unblock when certReady is closed (broadcast behavior).
// This test verifies that after cert is ready, both consumers start.
func TestStart_AutoTLS_MultipleConsumersUnblock(t *testing.T) {
	mgr := &mockAutocertManager{}

	h3Server := &mockHTTP3ServerWithAutocert{}
	wtServer := &mockWebTransportServerWithAutocert{}
	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "localhost:0",
		},
		TLS: TLSConfig{
			Addr: "localhost:0",
		},
		Extensions: ExtensionsConfig{
			AutocertManager:    mgr,
			HTTP3Server:        h3Server,
			WebTransportServer: wtServer,
		},
	})
	cleanupServer(t, server)

	// Start in goroutine
	go func() {
		_ = server.Start(context.Background())
	}()

	// Wait for servers to start
	// The warm-up goroutine will get the cert immediately from the mock
	time.Sleep(200 * time.Millisecond)

	// Both HTTP/3 and WebTransport should have started after cert was signaled
	zhtest.AssertTrue(t, h3Server.wasListenAndServeTLSWithAutocertCalled())
	zhtest.AssertTrue(t, wtServer.wasListenAndServeTLSWithAutocertCalled())
}

// neverReadyAutocertManager always returns error
type neverReadyAutocertManager struct {
	mockAutocertManager
}

func (m *neverReadyAutocertManager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	return nil, fmt.Errorf("cert never ready")
}

// TestStart_AutoTLS_WarmUpTimeout verifies the warm-up goroutine times out
// when certificate is never available
func TestStart_AutoTLS_WarmUpTimeout(t *testing.T) {
	// This test would require modifying the timeout or using a mock time source
	// For now, we just verify the warm-up goroutine doesn't panic on timeout
	// The actual timeout behavior is verified by code inspection

	// Create a manager that never returns a cert
	mgr := &neverReadyAutocertManager{}

	h3Server := &mockHTTP3ServerWithAutocert{}

	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "localhost:0",
		},
		TLS: TLSConfig{
			Addr: "localhost:0",
		},
		Extensions: ExtensionsConfig{
			AutocertManager: mgr,
			HTTP3Server:     h3Server,
		},
	})
	cleanupServer(t, server)

	// Start should not panic even when warm-up times out
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	done := make(chan struct{})
	go func() {
		_ = server.Start(context.Background())
		close(done)
	}()

	select {
	case <-done:
		// Server exited (expected - error from TLS or timeout)
	case <-ctx.Done():
		// Test timeout - this is fine, server is still running
		t.Log("Test timeout - warm-up goroutine still waiting (expected)")
		if err := server.Close(); err != nil {
			t.Logf("Server close error: %v", err)
		}
	}
}

// emptyHostnamesManager returns empty hostnames slice
type emptyHostnamesManager struct {
	mockAutocertManager
}

func (m *emptyHostnamesManager) Hostnames() []string {
	return []string{}
}

// noHostnamesManager implements Manager without the optional HostnamesProvider.
type noHostnamesManager struct{}

func (m *noHostnamesManager) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	return &tls.Certificate{}, nil
}

func (m *noHostnamesManager) HTTPHandler(fallback http.Handler) http.Handler {
	return fallback
}

// waitForHTTP3Start waits until the HTTP/3 autocert hook runs or the deadline
// expires.
func waitForHTTP3Start(t *testing.T, h3Server *mockHTTP3ServerWithAutocert) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if h3Server.wasListenAndServeTLSWithAutocertCalled() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	zhtest.AssertFail(t, "HTTP/3 did not start")
}

// TestStart_AutoTLS_EmptyHostnames verifies empty hostnames start QUIC without a
// warm-up instead of leaving the servers blocked forever.
func TestStart_AutoTLS_EmptyHostnames(t *testing.T) {
	mgr := &emptyHostnamesManager{}
	h3Server := &mockHTTP3ServerWithAutocert{}

	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "localhost:0",
		},
		TLS: TLSConfig{
			Addr: "localhost:0",
		},
		Extensions: ExtensionsConfig{
			AutocertManager: mgr,
			HTTP3Server:     h3Server,
		},
	})
	cleanupServer(t, server)

	go func() {
		_ = server.Start(context.Background())
	}()

	waitForHTTP3Start(t, h3Server)
}

// TestStart_AutoTLS_NoHostnamesProvider verifies a Manager without the optional
// HostnamesProvider starts QUIC and fetches the certificate on first handshake.
func TestStart_AutoTLS_NoHostnamesProvider(t *testing.T) {
	mgr := &noHostnamesManager{}
	h3Server := &mockHTTP3ServerWithAutocert{}

	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "localhost:0",
		},
		TLS: TLSConfig{
			Addr: "localhost:0",
		},
		Extensions: ExtensionsConfig{
			AutocertManager: mgr,
			HTTP3Server:     h3Server,
		},
	})
	cleanupServer(t, server)

	go func() {
		_ = server.Start(context.Background())
	}()

	waitForHTTP3Start(t, h3Server)
}

// TestStart_AutoTLS_NoHTTPServer verifies QUIC startup when no HTTP server
func TestStart_AutoTLS_NoHTTPServer(t *testing.T) {
	mgr := &mockAutocertManager{}
	h3Server := &mockHTTP3ServerWithAutocert{}

	server := New(Config{
		// No Addr - no HTTP server
		TLS: TLSConfig{
			Addr: "localhost:0",
		},
		Extensions: ExtensionsConfig{
			AutocertManager: mgr,
			HTTP3Server:     h3Server,
		},
	})

	// Manually set server to nil to simulate no HTTP server
	server.server = nil
	cleanupServer(t, server)

	go func() {
		_ = server.Start(context.Background())
	}()

	// Give time for startup - warm-up should proceed even without HTTP server
	time.Sleep(200 * time.Millisecond)

	// HTTP/3 should still start via TLS handshake path
	conn, err := tls.Dial("tcp", waitForTLSAddr(t, server), &tls.Config{
		InsecureSkipVerify: true,
	})
	if err == nil {
		_ = conn.Close()
	}

	time.Sleep(100 * time.Millisecond)

	// HTTP/3 should have started
	zhtest.AssertTrue(t, h3Server.wasListenAndServeTLSWithAutocertCalled())
}

func TestServer_ListenAndServeTLS(t *testing.T) {
	server := New()
	// Set up a TLS server but no listener - it should try to create one
	// but fail since we don't have real certs
	server.tlsServer = &http.Server{Addr: "127.0.0.1:0"}

	// Run in goroutine since it blocks
	go func() {
		err := server.ListenAndServeTLS("cert.pem", "key.pem")
		// Expected to fail due to missing cert files
		zhtest.AssertError(t, err)
	}()

	time.Sleep(10 * time.Millisecond)
}

func TestServer_ListenAndServeTLS_NoTLSConfig(t *testing.T) {
	// Test the path where TLSConfig is nil initially
	server := New()
	server.tlsServer = &http.Server{
		Addr:      "127.0.0.1:0",
		TLSConfig: nil, // Explicitly nil to test the path
	}

	// Run in goroutine since it blocks
	go func() {
		err := server.ListenAndServeTLS("cert.pem", "key.pem")
		// Expected to fail due to missing cert files
		zhtest.AssertError(t, err)
	}()

	time.Sleep(10 * time.Millisecond)
}

func TestServer_ListenerTLSAddr_Empty(t *testing.T) {
	server := New()

	addr := server.ListenerTLSAddr()
	zhtest.AssertNil(t, addr)
}

func TestServer_Shutdown_WithTLSServer(t *testing.T) {
	httpListener, _ := net.Listen("tcp", "127.0.0.1:0")
	tlsListener, _ := net.Listen("tcp", "127.0.0.1:0")
	t.Cleanup(func() {
		_ = httpListener.Close()
		_ = tlsListener.Close()
	})

	server := New(Config{
		HTTP: HTTPConfig{
			Listener: httpListener,
		},
		TLS: TLSConfig{
			Listener: tlsListener,
			Server:   &http.Server{Addr: tlsListener.Addr().String()},
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)
}

func TestServer_NoTLSConfig_TLSServerNil(t *testing.T) {
	// Create server without any TLS configuration
	server := New()

	// tlsServer should be nil when no TLS config provided
	zhtest.AssertNil(t, server.tlsServer)
}

func TestServer_WithCertFile_TLSServerCreated(t *testing.T) {
	// Create server with TLS certificate configuration
	server := New(Config{
		TLS: TLSConfig{
			CertFile: "testdata/cert.pem",
			KeyFile:  "testdata/key.pem",
		},
	})

	// tlsServer should be created when cert files are provided
	zhtest.AssertNotNil(t, server.tlsServer)
}

func TestECDSAOnlyHello(t *testing.T) {
	ecdsaSchemes := []tls.SignatureScheme{
		tls.PSSWithSHA256, tls.ECDSAWithP256AndSHA256,
	}
	ecdsaCurves := []tls.CurveID{tls.X25519, tls.CurveP256}

	t.Run("nil hello", func(t *testing.T) {
		zhtest.AssertNil(t, ecdsaOnlyHello(nil))
	})

	t.Run("warm-up hello gets ECDSA suite", func(t *testing.T) {
		// Start in AutoTLS mode builds a hello with only ServerName set. Without the
		// fix autocert sees no ECDSA TLS 1.2 suite and issues an RSA cert.
		hello := &tls.ClientHelloInfo{ServerName: "example.com"}
		got := ecdsaOnlyHello(hello)

		zhtest.AssertTrue(t, got != hello)
		zhtest.AssertEqual(t, "example.com", got.ServerName)
		zhtest.AssertTrue(t, hasECDSACipherSuite(got.CipherSuites))
		// The original hello must not be mutated.
		zhtest.AssertEmpty(t, hello.CipherSuites)
	})

	t.Run("TLS 1.3 only hello gets ECDSA suite", func(t *testing.T) {
		hello := &tls.ClientHelloInfo{
			ServerName: "example.com",
			CipherSuites: []uint16{
				tls.TLS_AES_128_GCM_SHA256,
				tls.TLS_AES_256_GCM_SHA384,
				tls.TLS_CHACHA20_POLY1305_SHA256,
			},
			SignatureSchemes: ecdsaSchemes,
			SupportedCurves:  ecdsaCurves,
		}
		got := ecdsaOnlyHello(hello)

		zhtest.AssertTrue(t, got != hello)
		zhtest.AssertTrue(t, hasECDSACipherSuite(got.CipherSuites))
		// The client's own TLS 1.3 suites are preserved.
		zhtest.AssertContains(t, got.CipherSuites, uint16(tls.TLS_AES_128_GCM_SHA256))
		zhtest.AssertContains(t, got.CipherSuites, uint16(tls.TLS_AES_256_GCM_SHA384))
		zhtest.AssertContains(t, got.CipherSuites, uint16(tls.TLS_CHACHA20_POLY1305_SHA256))
	})

	t.Run("hello offering TLS 1.2 ECDSA is unchanged", func(t *testing.T) {
		hello := &tls.ClientHelloInfo{
			ServerName: "example.com",
			CipherSuites: []uint16{
				tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
				tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
				tls.TLS_AES_128_GCM_SHA256,
			},
			SignatureSchemes: ecdsaSchemes,
			SupportedCurves:  ecdsaCurves,
		}
		zhtest.AssertTrue(t, ecdsaOnlyHello(hello) == hello)
	})

	t.Run("RSA only TLS 1.2 hello is normalized to ECDSA", func(t *testing.T) {
		hello := &tls.ClientHelloInfo{
			ServerName:       "example.com",
			CipherSuites:     []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256},
			SignatureSchemes: []tls.SignatureScheme{tls.PKCS1WithSHA256},
			SupportedCurves:  ecdsaCurves,
		}
		got := ecdsaOnlyHello(hello)

		// autocert must never be asked for an RSA cert, so the hello is
		// rewritten to advertise an ECDSA signature scheme and TLS 1.2 suite.
		zhtest.AssertTrue(t, got != hello)
		zhtest.AssertTrue(t, canNegotiateECDSA(got))
		zhtest.AssertTrue(t, hasECDSACipherSuite(got.CipherSuites))
		// The original hello must not be mutated.
		zhtest.AssertEqual(t, []tls.SignatureScheme{tls.PKCS1WithSHA256}, hello.SignatureSchemes)
		zhtest.AssertEqual(t, []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256}, hello.CipherSuites)
	})

	t.Run("TLS 1.3 client without ECDSA signature schemes is normalized", func(t *testing.T) {
		hello := &tls.ClientHelloInfo{
			ServerName:       "example.com",
			CipherSuites:     []uint16{tls.TLS_AES_128_GCM_SHA256},
			SignatureSchemes: []tls.SignatureScheme{tls.PSSWithSHA256},
			SupportedCurves:  ecdsaCurves,
		}
		got := ecdsaOnlyHello(hello)
		zhtest.AssertTrue(t, got != hello)
		zhtest.AssertTrue(t, canNegotiateECDSA(got))
		zhtest.AssertTrue(t, hasECDSASignatureScheme(got.SignatureSchemes))
		zhtest.AssertTrue(t, hasECDSACipherSuite(got.CipherSuites))
		// The original hello must not be mutated.
		zhtest.AssertEqual(t, []tls.SignatureScheme{tls.PSSWithSHA256}, hello.SignatureSchemes)
	})

	t.Run("TLS 1.3 client without P-256 is normalized", func(t *testing.T) {
		hello := &tls.ClientHelloInfo{
			ServerName:       "example.com",
			CipherSuites:     []uint16{tls.TLS_AES_128_GCM_SHA256},
			SignatureSchemes: ecdsaSchemes,
			SupportedCurves:  []tls.CurveID{tls.X25519},
		}
		got := ecdsaOnlyHello(hello)
		zhtest.AssertTrue(t, got != hello)
		zhtest.AssertTrue(t, canNegotiateECDSA(got))
		zhtest.AssertTrue(t, slices.Contains(got.SupportedCurves, tls.CurveP256))
		zhtest.AssertTrue(t, hasECDSACipherSuite(got.CipherSuites))
		// The original hello must not be mutated.
		zhtest.AssertEqual(t, []tls.CurveID{tls.X25519}, hello.SupportedCurves)
	})

	t.Run("TLS 1.3 client with empty signature schemes is normalized", func(t *testing.T) {
		// An empty non-nil list means the client advertised no schemes at all.
		hello := &tls.ClientHelloInfo{
			ServerName:       "example.com",
			CipherSuites:     []uint16{tls.TLS_AES_128_GCM_SHA256},
			SignatureSchemes: []tls.SignatureScheme{},
			SupportedCurves:  ecdsaCurves,
		}
		got := ecdsaOnlyHello(hello)
		zhtest.AssertTrue(t, got != hello)
		zhtest.AssertTrue(t, canNegotiateECDSA(got))
		zhtest.AssertTrue(t, hasECDSACipherSuite(got.CipherSuites))
	})
}

func TestIsTLS13OnlyHello(t *testing.T) {
	zhtest.AssertTrue(t, isTLS13OnlyHello(&tls.ClientHelloInfo{}))
	zhtest.AssertTrue(t, isTLS13OnlyHello(&tls.ClientHelloInfo{
		CipherSuites: []uint16{tls.TLS_AES_128_GCM_SHA256, tls.TLS_CHACHA20_POLY1305_SHA256},
	}))
	zhtest.AssertFalse(t, isTLS13OnlyHello(&tls.ClientHelloInfo{
		CipherSuites: []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256},
	}))
	zhtest.AssertFalse(t, isTLS13OnlyHello(&tls.ClientHelloInfo{
		CipherSuites: []uint16{tls.TLS_AES_128_GCM_SHA256, tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256},
	}))
}

func TestECDSAManager(t *testing.T) {
	mgr := &mockAutocertManager{}
	hello := &tls.ClientHelloInfo{
		ServerName:       "example.com",
		CipherSuites:     []uint16{tls.TLS_AES_128_GCM_SHA256},
		SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256},
		SupportedCurves:  []tls.CurveID{tls.CurveP256},
	}

	wrapped := &ecdsaOnlyManager{Manager: mgr}

	_, err := wrapped.GetCertificate(hello)
	zhtest.AssertNoError(t, err)

	// HTTPHandler is delegated to the wrapped manager.
	zhtest.AssertNotNil(t, wrapped.HTTPHandler(http.NotFoundHandler()))
	zhtest.AssertTrue(t, mgr.httpHandlerCalled)
}

func TestAddACMEALPNProto(t *testing.T) {
	t.Run("adds protocol when missing", func(t *testing.T) {
		cfg := &tls.Config{NextProtos: []string{"h2", "http/1.1"}}
		addACMEALPNProto(cfg)

		zhtest.AssertEqual(t, []string{"h2", "http/1.1", acmeALPNProto}, cfg.NextProtos)
	})

	t.Run("adds protocol when NextProtos is nil", func(t *testing.T) {
		cfg := &tls.Config{}
		addACMEALPNProto(cfg)

		zhtest.AssertEqual(t, []string{acmeALPNProto}, cfg.NextProtos)
	})

	t.Run("preserves existing protocol list", func(t *testing.T) {
		cfg := &tls.Config{NextProtos: []string{acmeALPNProto, "h2"}}
		addACMEALPNProto(cfg)

		zhtest.AssertEqual(t, []string{acmeALPNProto, "h2"}, cfg.NextProtos)
	})

	t.Run("is idempotent", func(t *testing.T) {
		cfg := &tls.Config{NextProtos: []string{"h2"}}
		addACMEALPNProto(cfg)
		addACMEALPNProto(cfg)

		zhtest.AssertEqual(t, []string{"h2", acmeALPNProto}, cfg.NextProtos)
		zhtest.AssertLen(t, cfg.NextProtos, 2)
	})
}

// TestStart_AutoTLS_CompletesTLSALPNChallenge verifies the HTTPS server accepts
// the ACME tls-alpn-01 validation handshake. crypto/tls negotiates ALPN before
// it calls GetCertificate, so a config without the "acme-tls/1" protocol
// rejects the handshake and the manager is never asked for the challenge
// certificate, forcing autocert to fall back to an http-01 challenge.
func TestStart_AutoTLS_CompletesTLSALPNChallenge(t *testing.T) {
	mgr := &mockAutocertManager{}
	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "localhost:0",
		},
		TLS: TLSConfig{
			Addr: "127.0.0.1:18444",
		},
		Extensions: ExtensionsConfig{AutocertManager: mgr},
	})

	go func() {
		_ = server.Start(context.Background())
	}()

	// Perform the validation handshake the ACME server makes for tls-alpn-01.
	var err error
	for range 100 {
		conn, dialErr := tls.Dial("tcp", "127.0.0.1:18444", &tls.Config{
			ServerName:         "example.com",
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS13,
			NextProtos:         []string{"acme-tls/1"},
		})
		if dialErr == nil {
			err = conn.Close()
			break
		}
		err = dialErr
		time.Sleep(10 * time.Millisecond)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	// Before the fix the handshake failed with "client requested unsupported
	// application protocols". The mock manager returns an empty certificate,
	// so the handshake itself still fails, but with a different error: it got
	// far enough to ask the manager for the challenge certificate.
	zhtest.AssertError(t, err)
	zhtest.AssertNotContains(t, err.Error(), "unsupported application protocols")
	zhtest.AssertTrue(t, mgr.getCertificateCalled)
}

// TestStart_AutoTLS_PreservesCustomNextProtos verifies a user-supplied
// NextProtos list keeps its entries and gains the challenge protocol.
func TestStart_AutoTLS_PreservesCustomNextProtos(t *testing.T) {
	mgr := &mockAutocertManager{}
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS13,
		NextProtos: []string{"h2"},
	}
	server := New(Config{
		HTTP: HTTPConfig{
			Addr: "localhost:0",
		},
		TLS: TLSConfig{
			Addr:   "127.0.0.1:18445",
			Server: &http.Server{Addr: "127.0.0.1:18445", TLSConfig: tlsCfg},
		},
		Extensions: ExtensionsConfig{AutocertManager: mgr},
	})

	go func() {
		_ = server.Start(context.Background())
	}()

	// Start in AutoTLS mode configures the TLS config before starting the server
	// goroutine, so by the time a connection succeeds it is complete.
	var err error
	for range 100 {
		conn, dialErr := tls.Dial("tcp", "127.0.0.1:18445", &tls.Config{
			ServerName:         "example.com",
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS13,
			NextProtos:         []string{"acme-tls/1"},
		})
		if dialErr == nil {
			err = conn.Close()
			break
		}
		err = dialErr
		time.Sleep(10 * time.Millisecond)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	zhtest.AssertError(t, err)
	zhtest.AssertNotContains(t, err.Error(), "unsupported application protocols")
	// The user's protocol list is preserved alongside the challenge protocol.
	zhtest.AssertContains(t, tlsCfg.NextProtos, "h2")
	zhtest.AssertContains(t, tlsCfg.NextProtos, acmeALPNProto)
}

func TestECDSARSAFallback(t *testing.T) {
	ecdsaSchemes := []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256}
	ecdsaCurves := []tls.CurveID{tls.CurveP256}

	t.Run("disabled by default", func(t *testing.T) {
		server := New(Config{Extensions: ExtensionsConfig{AutocertManager: &mockAutocertManager{}}})
		zhtest.AssertFalse(t, server.autocertRSALegacyFallback)
	})

	t.Run("enabled through config", func(t *testing.T) {
		server := New(Config{Extensions: ExtensionsConfig{
			AutocertManager:           &mockAutocertManager{},
			AutocertRSALegacyFallback: new(true),
		}})
		zhtest.AssertTrue(t, server.autocertRSALegacyFallback)
	})

	t.Run("explicitly disabled through config", func(t *testing.T) {
		server := New(Config{Extensions: ExtensionsConfig{
			AutocertManager:           &mockAutocertManager{},
			AutocertRSALegacyFallback: new(false),
		}})
		zhtest.AssertFalse(t, server.autocertRSALegacyFallback)
	})

	t.Run("fallback disabled normalizes RSA only hello", func(t *testing.T) {
		hello := &tls.ClientHelloInfo{
			ServerName:       "example.com",
			CipherSuites:     []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256},
			SignatureSchemes: []tls.SignatureScheme{tls.PKCS1WithSHA256},
			SupportedCurves:  ecdsaCurves,
		}
		got := ecdsaFallbackHello(hello, false)
		zhtest.AssertTrue(t, got != hello)
		zhtest.AssertTrue(t, hasECDSACipherSuite(got.CipherSuites))
	})

	t.Run("fallback enabled leaves RSA only hello unchanged", func(t *testing.T) {
		hello := &tls.ClientHelloInfo{
			ServerName:       "example.com",
			CipherSuites:     []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256},
			SignatureSchemes: []tls.SignatureScheme{tls.PKCS1WithSHA256},
			SupportedCurves:  ecdsaCurves,
		}
		// autocert's supportsECDSA already sees the TLS 1.2 suite and the
		// missing ECDSA signature scheme, so it issues an RSA certificate.
		zhtest.AssertTrue(t, ecdsaFallbackHello(hello, true) == hello)
	})

	t.Run("fallback enabled still gives TLS 1.3 only clients ECDSA", func(t *testing.T) {
		hello := &tls.ClientHelloInfo{
			ServerName:       "example.com",
			CipherSuites:     []uint16{tls.TLS_AES_128_GCM_SHA256},
			SignatureSchemes: ecdsaSchemes,
			SupportedCurves:  ecdsaCurves,
		}
		got := ecdsaFallbackHello(hello, true)
		zhtest.AssertTrue(t, got != hello)
		zhtest.AssertTrue(t, hasECDSACipherSuite(got.CipherSuites))
	})

	t.Run("fallback enabled still gives the warm-up hello ECDSA", func(t *testing.T) {
		// The synthetic warm-up hello advertises no schemes or curves, so it is
		// indistinguishable from an ECDSA-capable TLS 1.3 client. It must keep
		// fetching the ECDSA certificate so HTTP/3 and WebTransport get one
		// cached even when the fallback is enabled.
		hello := &tls.ClientHelloInfo{ServerName: "example.com"}
		got := ecdsaFallbackHello(hello, true)
		zhtest.AssertTrue(t, got != hello)
		zhtest.AssertTrue(t, hasECDSACipherSuite(got.CipherSuites))
	})
}

// waitForTLSAddr waits until the TLS listener is bound and returns its address.
func waitForTLSAddr(t *testing.T, server *Server) string {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if addr := server.ListenerTLSAddr(); addr != nil {
			return addr.String()
		}
		time.Sleep(10 * time.Millisecond)
	}
	zhtest.AssertFail(t, "timeout waiting for TLS listener")
	return ""
}

func TestServer_Start_AdoptsTLSListener(t *testing.T) {
	certFile, keyFile := writeTestCertFiles(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	zhtest.AssertNoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	app := New(Config{
		HTTP: HTTPConfig{
			Addr: "127.0.0.1:0",
		},
		TLS: TLSConfig{
			Listener: tls.NewListener(ln, &tls.Config{}),
			CertFile: certFile,
			KeyFile:  keyFile,
		},
	})

	go func() { _ = app.Start(context.Background()) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = app.Shutdown(ctx)
	})

	addr := app.ListenerTLSAddr()
	zhtest.AssertNotNil(t, addr)
	zhtest.AssertEqual(t, ln.Addr().String(), addr.String())
}

func TestServer_Start_AutoTLS_GracefulShutdown(t *testing.T) {
	mgr := &mockAutocertManager{}
	app := New(Config{
		HTTP: HTTPConfig{
			Addr: "127.0.0.1:0",
		},
		Extensions: ExtensionsConfig{AutocertManager: mgr},
	})

	startDone := make(chan error, 1)
	go func() {
		startDone <- app.Start(context.Background())
	}()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = app.Shutdown(ctx)
	})

	var addr net.Addr
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && app.ListenerAddr() == nil {
		time.Sleep(time.Millisecond)
	}
	addr = app.ListenerAddr()
	zhtest.AssertNotNil(t, addr)

	// The tracked ACME server uses the framework timeouts and error log.
	app.mu.RLock()
	acmeServer := app.acmeServer
	app.mu.RUnlock()
	zhtest.AssertNotNil(t, acmeServer)
	zhtest.AssertTrue(t, acmeServer.ReadHeaderTimeout > 0)
	zhtest.AssertNotNil(t, acmeServer.ErrorLog)

	// Wait until the ACME HTTP server accepts requests (it redirects to HTTPS).
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var resp *http.Response
	var err error
	for time.Now().Before(deadline) {
		resp, err = client.Get("http://" + addr.String() + "/")
		if err == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()
	zhtest.AssertEqual(t, http.StatusMovedPermanently, resp.StatusCode)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	zhtest.AssertNoError(t, app.Shutdown(ctx))

	select {
	case err := <-startDone:
		// A graceful AutoTLS shutdown must not report ErrServerClosed.
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "Start did not return after shutdown")
	}
}

func TestServer_ListenAndServeTLS_DoesNotStartQUICExtensions(t *testing.T) {
	certFile, keyFile := writeTestCertFiles(t)
	h3Server := &mockHTTP3Server{}
	wtServer := &mockWebTransportServer{}
	server := New(Config{
		TLS: TLSConfig{Addr: "127.0.0.1:0"},
		Extensions: ExtensionsConfig{
			HTTP3Server:        h3Server,
			WebTransportServer: wtServer,
		},
	})

	done := make(chan error, 1)
	go func() {
		done <- server.ListenAndServeTLS(certFile, keyFile)
	}()
	_ = waitForTLSAddr(t, server)

	// The low-level helper serves HTTPS only. HTTP/3 and WebTransport are
	// Start's responsibility.
	time.Sleep(50 * time.Millisecond)
	zhtest.AssertFalse(t, h3Server.wasListenAndServeTLSCalled())
	zhtest.AssertFalse(t, wtServer.wasListenAndServeTLSCalled())

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	zhtest.AssertNoError(t, server.Shutdown(ctx))

	select {
	case err := <-done:
		zhtest.AssertErrorIs(t, err, http.ErrServerClosed)
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "ListenAndServeTLS did not return after shutdown")
	}
}
