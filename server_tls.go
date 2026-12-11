// This file provides TLS and HTTPS server support. See [Server.ListenAndServeTLS] and [Server.StartAutoTLS].

package zerohttp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/alexferl/zerohttp/extensions/autocert"
	"github.com/alexferl/zerohttp/extensions/http3"
	"github.com/alexferl/zerohttp/extensions/webtransport"
	"github.com/alexferl/zerohttp/log"
)

// ensureTLSListener returns the TLS listener, creating one from the configured
// address when none was provided. created reports whether this call bound a new
// listener. The TLS server must be configured.
func (s *Server) ensureTLSListener() (net.Listener, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.tlsListener != nil {
		return s.tlsListener, false, nil
	}
	if s.tlsServer == nil {
		return nil, false, errors.New("TLS server not configured")
	}

	ln, err := tls.Listen("tcp", s.tlsServer.Addr, s.tlsServer.TLSConfig)
	if err != nil {
		return nil, false, err
	}
	s.tlsListener = ln
	return ln, true, nil
}

// ListenAndServeTLS starts the HTTPS server with the specified certificate files.
// It creates a TLS listener if one is not already configured and serves HTTPS
// traffic using the provided certificate and key files. If the TLS server is
// not configured, this method logs a debug message and returns nil without error.
//
// Parameters:
//   - certFile: Path to the TLS certificate file in PEM format
//   - keyFile: Path to the TLS private key file in PEM format
//
// This method blocks until the server encounters an error or is shut down.
// Returns any error encountered while starting or running the TLS server.
func (s *Server) ListenAndServeTLS(certFile, keyFile string) error {
	s.mu.Lock()
	tlsServer := s.tlsServer

	if tlsServer == nil {
		s.mu.Unlock()
		s.logger.Debug("TLS server not configured, skipping")
		return nil
	}

	s.logger.Debug("TLS server is configured, proceeding")

	// Load certificates if provided
	if certFile != "" && keyFile != "" {
		s.logger.Debug("Loading TLS certificates", log.F("cert", certFile), log.F("key", keyFile))
		if err := s.loadTLSCertificate(certFile, keyFile); err != nil {
			s.mu.Unlock()
			s.logger.Error("Failed to load TLS certificates", log.E(err))
			return fmt.Errorf("failed to load certificates: %w", err)
		}
	}

	// Apply the TLS options to HTTP/3 and WebTransport as well, so QUIC
	// traffic enforces the same settings (versions, curves, client auth, ...)
	// as the HTTPS listener.
	s.applyHTTP3TLSConfig(nil)
	s.mu.Unlock()

	ln, _, err := s.ensureTLSListener()
	if err != nil {
		s.logger.Error("Failed to create TLS listener", log.E(err))
		return err
	}

	s.logger.Info("Starting HTTPS server",
		log.F("addr", fmtHTTPSAddr(ln.Addr().String())),
		log.F("cert_file", certFile),
		log.F("key_file", keyFile))

	// Start HTTP/3 server in background if configured
	if s.http3Server != nil {
		go func() {
			s.logger.Info("Starting HTTP/3 server",
				log.F("cert_file", certFile),
				log.F("key_file", keyFile))
			if err := s.http3Server.ListenAndServeTLS(certFile, keyFile); err != nil && !errors.Is(err, http.ErrServerClosed) {
				s.logger.Error("HTTP/3 server error", log.E(err))
			}
		}()
	}

	// Start WebTransport server in background if configured
	if s.webTransportServer != nil {
		go func() {
			s.logger.Info("Starting WebTransport server",
				log.F("cert_file", certFile),
				log.F("key_file", keyFile))
			if err := s.webTransportServer.ListenAndServeTLS(certFile, keyFile); err != nil && !errors.Is(err, http.ErrServerClosed) {
				s.logger.Error("WebTransport server error", log.E(err))
			}
		}()
	}

	// Use Serve (not ServeTLS) since we already have a tls.Listener
	return tlsServer.Serve(ln)
}

// StartTLS is a convenience method that starts only the HTTPS server with
// the specified certificate files. If the TLS server is not configured,
// this method returns nil without error.
//
// Parameters:
//   - certFile: Path to the TLS certificate file in PEM format
//   - keyFile: Path to the TLS private key file in PEM format
//
// This is equivalent to calling ListenAndServeTLS directly.
// Returns any error encountered while starting or running the TLS server.
func (s *Server) StartTLS(certFile, keyFile string) error {
	if s.tlsServer == nil {
		return fmt.Errorf("TLS server not configured")
	}

	return s.ListenAndServeTLS(certFile, keyFile)
}

// StartAutoTLS starts the server with automatic TLS certificate management using Let's Encrypt.
// It starts both HTTP (for ACME challenges) and HTTPS servers.
// The HTTP server redirects to HTTPS and handles ACME challenges.
//
// Users must configure the AutocertManager with their desired host policy before calling
// this method. For example, using golang.org/x/crypto/acme/autocert:
//
//	mgr := &autocert.Manager{
//	    Cache:      autocert.DirCache("/var/cache/certs"),
//	    Prompt:     autocert.AcceptTOS,
//	    HostPolicy: autocert.HostWhitelist("example.com"),
//	}
//	srv := zerohttp.New(WithAutocertManager(mgr))
//	srv.StartAutoTLS()
//
// The HTTP server handles:
//   - ACME challenge requests from Let's Encrypt
//   - Redirects all other HTTP traffic to HTTPS
//
// Returns an error if the autocert manager is not configured or if any server fails to start.
func (s *Server) StartAutoTLS() error {
	if s.autocertManager == nil {
		return fmt.Errorf("autocert manager not configured")
	}

	s.logger.Info("Starting server with AutoTLS...")

	errCh := make(chan error, 4)
	httpReady := make(chan struct{})
	var wg sync.WaitGroup

	if s.server == nil {
		close(httpReady)
	}

	// Start the ACME HTTP server from the configured server defaults. It is
	// stored on the Server so Shutdown and Close stop it.
	if s.server != nil {
		acmeServer := s.newACMEServer()
		s.mu.Lock()
		s.acmeServer = acmeServer
		s.mu.Unlock()

		wg.Go(func() {
			ln, _, err := s.ensureHTTPListener()
			if err != nil {
				s.logger.Error("Failed to bind HTTP listener", log.E(err))
				close(httpReady)
				errCh <- err
				return
			}

			s.logger.Info("Starting HTTP server for ACME challenges and redirects",
				log.F("addr", fmtHTTPAddr(ln.Addr().String())))
			close(httpReady)
			errCh <- acmeServer.Serve(ln)
		})
	}

	certReady := make(chan struct{})
	var certOnce sync.Once
	signalCertReady := func() {
		certOnce.Do(func() {
			s.logger.Info("AutoTLS certificate is ready")
			close(certReady)
		})
	}
	signalNoWarmUp := func() {
		certOnce.Do(func() {
			s.logger.Info("AutocertManager does not provide hostnames; QUIC servers will fetch certificates on first handshake")
			close(certReady)
		})
	}

	// GetCertificate asks the autocert manager for a certificate. The client
	// hello is normalized first so TLS 1.3-only clients (e.g. HTTP/3) and the
	// synthetic warm-up hello below still get ECDSA certificates; unless the
	// legacy fallback is enabled, RSA certificates are never requested. See
	// ecdsaOnlyHello and s.ecdsaFallbackHello.
	getCertificate := func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		cert, err := s.autocertManager.GetCertificate(s.ecdsaFallbackHello(hello))
		if err == nil {
			// Signal that cert is ready (first successful retrieval)
			signalCertReady()
		}
		return cert, err
	}

	// autocertManager is the manager handed to HTTP/3 and WebTransport. It
	// shares the certificate cache with s.autocertManager but normalizes the
	// hello, since those servers only ever see TLS 1.3-only clients and would
	// otherwise request RSA certificates.
	autocertManager := &ecdsaOnlyManager{Manager: s.autocertManager, allowRSA: s.autocertRSALegacyFallback}

	// Start HTTPS server with autocert
	if s.tlsServer != nil {
		// Apply the TLS options to HTTP/3 and WebTransport before configuring
		// the HTTPS server, so all TLS servers share the same settings. The
		// ECDSA-normalizing manager is passed along because any TLS config
		// created here supplies the QUIC servers' GetCertificate hook, and
		// it must not be the raw manager.
		s.applyHTTP3TLSConfig(autocertManager)
		// Configure TLS with autocert before starting the server goroutine so
		// the configuration is complete before the listener accepts traffic
		// and is visible to other goroutines without additional locking.
		if s.tlsServer.TLSConfig == nil {
			s.tlsServer.TLSConfig = &tls.Config{
				MinVersion: tls.VersionTLS13,
			}
		}
		addACMEALPNProto(s.tlsServer.TLSConfig)
		s.tlsServer.TLSConfig.GetCertificate = getCertificate

		wg.Go(func() {
			ln, _, err := s.ensureTLSListener()
			if err != nil {
				s.logger.Error("Failed to bind HTTPS listener", log.E(err))
				errCh <- err
				return
			}
			s.logger.Info("Starting HTTPS server with AutoTLS",
				log.F("addr", fmtHTTPSAddr(ln.Addr().String())))
			errCh <- s.tlsServer.Serve(ln)
		})
	}

	// Warm-up goroutine: proactively fetch certificate for HTTP/3/WebTransport
	if s.http3Server != nil || s.webTransportServer != nil {
		go func() {
			<-httpReady
			var hostnames []string
			if provider, ok := s.autocertManager.(autocert.HostnamesProvider); ok {
				hostnames = provider.Hostnames()
			}
			if len(hostnames) == 0 {
				// Without a hostname there is no synthetic hello to warm up.
				// Start the QUIC servers anyway; their first handshake
				// fetches the certificate through GetCertificate.
				signalNoWarmUp()
				return
			}

			hello := s.ecdsaFallbackHello(&tls.ClientHelloInfo{ServerName: hostnames[0]})

			// Attempt immediately before starting the ticker loop
			// so a cached cert on restart doesn't incur a 2-second delay
			cert, err := s.autocertManager.GetCertificate(hello)
			if err == nil && cert != nil {
				signalCertReady()
				return
			}
			s.logger.Debug("Certificate not yet ready on first attempt, starting poll loop...", log.E(err))

			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			timeout := time.After(5 * time.Minute)

			for {
				select {
				case <-ticker.C:
					cert, err := s.autocertManager.GetCertificate(hello)
					if err != nil {
						s.logger.Debug("Certificate not yet ready, retrying...", log.E(err))
						continue
					}
					if cert != nil {
						signalCertReady()
						return
					}
				case <-timeout:
					s.logger.Error("Timed out waiting for AutoTLS certificate")
					return
				}
			}
		}()
	}

	// Start HTTP/3 server with autocert if supported (after cert is ready)
	if s.http3Server != nil {
		if h3Autocert, ok := s.http3Server.(http3.ServerWithAutocert); ok {
			wg.Go(func() {
				s.logger.Info("Waiting for certificate before starting HTTP/3...")
				select {
				case <-certReady:
				case <-s.lifecycleCtx.Done():
					return
				}
				s.logger.Info("Starting HTTP/3 server with AutoTLS")
				errCh <- h3Autocert.ListenAndServeTLSWithAutocert(autocertManager)
			})
		}
	}

	// Start WebTransport server with autocert if supported (after cert is ready)
	if s.webTransportServer != nil {
		if wtAutocert, ok := s.webTransportServer.(webtransport.ServerWithAutocert); ok {
			wg.Go(func() {
				s.logger.Info("Waiting for certificate before starting WebTransport...")
				select {
				case <-certReady:
				case <-s.lifecycleCtx.Done():
					return
				}
				s.logger.Info("Starting WebTransport server with AutoTLS")
				errCh <- wtAutocert.ListenAndServeTLSWithAutocert(autocertManager)
			})
		}
	}

	// Close errCh once every serving goroutine exits, then wait for them all
	// and return the first real error. ErrServerClosed means graceful shutdown.
	go func() {
		wg.Wait()
		close(errCh)
	}()

	var firstErr error
	for err := range errCh {
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			continue
		}
		if firstErr == nil {
			firstErr = err
			// Stop the remaining servers on the first fatal error.
			shutdownCtx, cancel := context.WithTimeout(context.Background(), defaultShutdownTimeout)
			_ = s.Shutdown(shutdownCtx)
			cancel()
		}
	}
	return firstErr
}

// newACMEServer builds the HTTP server StartAutoTLS uses for ACME challenges
// and HTTPS redirects. It inherits the configured HTTP server timeouts and
// error log, falling back to the framework defaults when they are unset.
func (s *Server) newACMEServer() *http.Server {
	srv := &http.Server{
		Addr:              s.server.Addr,
		Handler:           s.autocertManager.HTTPHandler(s.createHTTPSRedirectHandler()),
		ReadTimeout:       s.server.ReadTimeout,
		ReadHeaderTimeout: s.server.ReadHeaderTimeout,
		WriteTimeout:      s.server.WriteTimeout,
		IdleTimeout:       s.server.IdleTimeout,
		ErrorLog:          s.server.ErrorLog,
		BaseContext: func(net.Listener) context.Context {
			return s.baseCtx
		},
	}

	if srv.ReadTimeout <= 0 {
		srv.ReadTimeout = DefaultReadTimeout
	}
	if srv.ReadHeaderTimeout <= 0 {
		srv.ReadHeaderTimeout = DefaultReadHeaderTimeout
	}
	if srv.WriteTimeout <= 0 {
		srv.WriteTimeout = DefaultWriteTimeout
	}
	if srv.IdleTimeout <= 0 {
		srv.IdleTimeout = DefaultIdleTimeout
	}
	if srv.ErrorLog == nil {
		srv.ErrorLog = log.StdLogger(s.logger)
	}

	return srv
}

// acmeALPNProto is the ALPN protocol identifier for the ACME tls-alpn-01
// challenge (RFC 8737). It matches golang.org/x/crypto/acme.ALPNProto; it is
// duplicated here as a literal so zerohttp does not need to depend on
// x/crypto, whose manager is injected through the autocert.Manager interface.
const acmeALPNProto = "acme-tls/1"

// addACMEALPNProto adds the tls-alpn-01 challenge protocol to cfg's NextProtos
// if it is missing, leaving any protocols the user configured in place.
//
// crypto/tls negotiates ALPN before it calls GetCertificate, so a TLS config
// that does not advertise "acme-tls/1" rejects the ACME validation handshake
// with "client requested unsupported application protocols" and the manager is
// never asked for the challenge certificate. Without it a tls-alpn-01 challenge
// can never succeed and autocert has to fall back to an http-01 challenge on
// port 80.
func addACMEALPNProto(cfg *tls.Config) {
	if slices.Contains(cfg.NextProtos, acmeALPNProto) {
		return
	}
	cfg.NextProtos = append(cfg.NextProtos, acmeALPNProto)
}

// ecdsaOnlyManager wraps an autocert.Manager, normalizing client hellos with
// ecdsaFallbackHello before they reach the underlying manager. HTTPHandler is
// passed through unchanged.
type ecdsaOnlyManager struct {
	autocert.Manager
	// allowRSA mirrors ExtensionsConfig.AutocertRSALegacyFallback: when true,
	// clients that cannot verify ECDSA may be issued an RSA certificate.
	allowRSA bool
}

// GetCertificate returns a certificate for hello, preferring ECDSA keys.
func (m *ecdsaOnlyManager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	return m.Manager.GetCertificate(ecdsaFallbackHello(hello, m.allowRSA))
}

// ecdsaFallbackHello applies ecdsaOnlyHello to hello unless allowRSA is set
// and the client cannot verify an ECDSA certificate. In that case the hello is
// passed through unchanged so autocert requests an RSA certificate for it,
// exactly as it would without zerohttp.
//
// In fallback mode, hellos that already offer a TLS 1.0-1.2 cipher suite are
// passed through unchanged: autocert's own supportsECDSA picks ECDSA for them
// when the client supports it, and RSA otherwise. Only TLS 1.3-only hellos,
// whose TLS 1.3 suites autocert cannot see, are adapted.
func ecdsaFallbackHello(hello *tls.ClientHelloInfo, allowRSA bool) *tls.ClientHelloInfo {
	if !allowRSA {
		return ecdsaOnlyHello(hello)
	}
	if hello == nil || !isTLS13OnlyHello(hello) {
		return hello
	}
	if !canNegotiateECDSA(hello) {
		// The client cannot verify ECDSA; serving it RSA is the whole point of
		// the fallback.
		return hello
	}
	return withECDSACipherSuite(hello)
}

// ecdsaFallbackHello applies ecdsaFallbackHello with the server's
// ExtensionsConfig.AutocertRSALegacyFallback setting.
func (s *Server) ecdsaFallbackHello(hello *tls.ClientHelloInfo) *tls.ClientHelloInfo {
	return ecdsaFallbackHello(hello, s.autocertRSALegacyFallback)
}

// ecdsaOnlyHello adapts a client hello so that autocert managers issue an
// ECDSA certificate and never request an RSA one.
//
// golang.org/x/crypto/acme/autocert picks the private key type in its
// (unexported) supportsECDSA, which requires the hello to advertise an ECDSA
// signature scheme, the P-256 curve and a TLS 1.0-1.2 ECDHE_ECDSA cipher suite.
// TLS 1.3 suites cannot be configured through tls.Config and are not matched
// by that function, so a TLS 1.3-only client (HTTP/3 and QUIC clients are)
// would be handed an RSA-2048 certificate. The same would happen for the
// synthetic warm-up hello built by StartAutoTLS, which has no cipher suites.
//
// autocert keys certificates by the client's capabilities, so a single RSA-only
// hello also makes every RSA-only client share a certificate this server would
// otherwise never request. To keep all clients on ECDSA, ecdsaOnlyHello
// normalizes every hello that autocert would otherwise judge unable to use
// ECDSA: it adds the ECDSA P-256 signature scheme and curve when they are
// missing and appends an ECDSA TLS 1.2 cipher suite. A hello that already
// satisfies all three checks is passed through untouched.
//
// The rewrite only affects the manager's key type decision, not the handshake:
// a TLS 1.3-only client never negotiates TLS 1.2, so the added suite is unused,
// and a client that really cannot verify an ECDSA certificate fails the
// handshake instead of being served an RSA one. Set
// ExtensionsConfig.AutocertRSALegacyFallback to keep serving such clients with
// an RSA certificate; see ecdsaFallbackHello.
func ecdsaOnlyHello(hello *tls.ClientHelloInfo) *tls.ClientHelloInfo {
	if hello == nil {
		return nil
	}
	sigOK := hello.SignatureSchemes == nil || hasECDSASignatureScheme(hello.SignatureSchemes)
	curveOK := hello.SupportedCurves == nil || slices.Contains(hello.SupportedCurves, tls.CurveP256)
	suiteOK := hasECDSACipherSuite(hello.CipherSuites)
	if sigOK && curveOK && suiteOK {
		return hello
	}
	clone := *hello
	if !sigOK {
		clone.SignatureSchemes = append(append([]tls.SignatureScheme(nil), hello.SignatureSchemes...),
			tls.ECDSAWithP256AndSHA256)
	}
	if !curveOK {
		clone.SupportedCurves = append(append([]tls.CurveID(nil), hello.SupportedCurves...),
			tls.CurveP256)
	}
	if !suiteOK {
		clone.CipherSuites = append(append([]uint16(nil), hello.CipherSuites...),
			tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256)
	}
	return &clone
}

// withECDSACipherSuite returns a copy of hello with an ECDSA TLS 1.2 cipher
// suite appended, leaving the original hello untouched.
func withECDSACipherSuite(hello *tls.ClientHelloInfo) *tls.ClientHelloInfo {
	clone := *hello
	clone.CipherSuites = append(append([]uint16(nil), hello.CipherSuites...),
		tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256)
	return &clone
}

// hasECDSASignatureScheme reports whether schemes contains a signature scheme
// that acme/autocert's supportsECDSA accepts as evidence that the client can
// verify an ECDSA certificate.
func hasECDSASignatureScheme(schemes []tls.SignatureScheme) bool {
	// TLS_ECDSA_WITH_SHA1 was only ever defined for TLS 1.0-1.2 and no
	// longer has a named constant in crypto/tls.
	const ecdsaWithSHA1 tls.SignatureScheme = 0x0203
	for _, scheme := range schemes {
		switch scheme {
		case ecdsaWithSHA1, tls.ECDSAWithP256AndSHA256,
			tls.ECDSAWithP384AndSHA384, tls.ECDSAWithP521AndSHA512:
			return true
		}
	}
	return false
}

// hasECDSACipherSuite reports whether suites contains a TLS 1.0-1.2
// ECDHE_ECDSA cipher suite, i.e. one that acme/autocert's supportsECDSA
// accepts as evidence that the client can use an ECDSA certificate.
func hasECDSACipherSuite(suites []uint16) bool {
	for _, suite := range suites {
		switch suite {
		case tls.TLS_ECDHE_ECDSA_WITH_RC4_128_SHA,
			tls.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA,
			tls.TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA,
			tls.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA256,
			tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305:
			return true
		}
	}
	return false
}

// isTLS13OnlyHello reports whether the hello offers no TLS 1.0-1.2 cipher
// suites at all, i.e. nil or only TLS 1.3 suite IDs. A nil list is treated as
// TLS 1.3-only because the synthetic warm-up hello has no cipher suites and
// only TLS 1.3 suites can be in use with a TLS 1.3-only tls.Config.
func isTLS13OnlyHello(hello *tls.ClientHelloInfo) bool {
	for _, suite := range hello.CipherSuites {
		switch suite {
		case tls.TLS_AES_128_GCM_SHA256,
			tls.TLS_AES_256_GCM_SHA384,
			tls.TLS_CHACHA20_POLY1305_SHA256:
		default:
			return false
		}
	}
	return true
}

// canNegotiateECDSA reports whether the hello advertises an ECDSA signature
// scheme and the P-256 curve, which are the checks acme/autocert makes before
// looking at cipher suites. It mirrors the signature scheme and curve portions
// of acme/autocert's supportsECDSA.
func canNegotiateECDSA(hello *tls.ClientHelloInfo) bool {
	if hello.SignatureSchemes != nil && !hasECDSASignatureScheme(hello.SignatureSchemes) {
		return false
	}
	if hello.SupportedCurves != nil && !slices.Contains(hello.SupportedCurves, tls.CurveP256) {
		return false
	}
	return true
}

// ListenerTLSAddr returns the actual network address the HTTPS listener is
// bound to, or nil if no TLS listener has been created yet.
//
// This method is thread-safe and can be called concurrently.
// The returned address includes both host and port (e.g., "127.0.0.1:8443").
func (s *Server) ListenerTLSAddr() net.Addr {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.tlsListener == nil {
		return nil
	}
	return s.tlsListener.Addr()
}

// createHTTPSRedirectHandler creates an HTTP handler that redirects all requests
// to their HTTPS equivalent. This handler is used by the HTTP server when
// running in AutoTLS mode to ensure all traffic is encrypted.
//
// The redirect preserves the original request path and query parameters.
// Returns an http.Handler that performs permanent redirects (301) to HTTPS.
func (s *Server) createHTTPSRedirectHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Extract host from the request (without port)
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			// No port in Host, use as-is
			host = r.Host
		}

		// Get the HTTPS port from the TLS server config
		httpsPort := ""
		if s.tlsServer != nil && s.tlsServer.Addr != "" {
			_, port, err := net.SplitHostPort(s.tlsServer.Addr)
			if err == nil && port != "" && port != "443" {
				httpsPort = ":" + port
			}
		}

		// Build HTTPS URL by copying the URL and changing scheme
		target := *r.URL
		target.Scheme = "https"
		target.Host = host + httpsPort

		httpsURL := target.String()
		s.logger.Debug("Redirecting HTTP to HTTPS",
			log.F("from", r.URL.String()),
			log.F("to", httpsURL))
		http.Redirect(w, r, httpsURL, http.StatusMovedPermanently)
	})
}
