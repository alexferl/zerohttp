// This file provides HTTP/3 server support. See [Server.ListenAndServeHTTP3].

package zerohttp

import (
	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	"go.zerohttp.dev/zerohttp/v2/extensions/http3"
	"go.zerohttp.dev/zerohttp/v2/extensions/webtransport"
)

// applyHTTP3TLSConfig copies the TLS options from the server's TLSConfig to
// the HTTP/3 and WebTransport servers' TLS configs. Without it those servers
// would enforce different TLS settings than the HTTPS server: they build their
// own tls.Config, so MinVersion, CurvePreferences, SessionTicketsDisabled and
// the rest would silently not apply to HTTP/3 traffic.
//
// Servers that do not expose their TLS config are left untouched, and a QUIC
// server's config is only created when manager is non-nil (see
// applyQUICTLSConfig).
func (s *Server) applyHTTP3TLSConfig(manager autocert.Manager) {
	if s.http3Server != nil {
		if applier, ok := s.http3Server.(http3.ServerWithTLSConfig); ok {
			applyQUICTLSConfig(s.tlsOptions, applier, manager)
		}
	}
	if s.webTransportServer != nil {
		if applier, ok := s.webTransportServer.(webtransport.ServerWithTLSConfig); ok {
			applyQUICTLSConfig(s.tlsOptions, applier, manager)
		}
	}
}

// ListenAndServeHTTP3 starts the HTTP/3 server with the specified certificate files.
// HTTP/3 requires TLS and uses the provided certificate and key files for encryption.
// If the HTTP/3 server is not configured, this method logs a debug message and returns nil without error.
//
// Parameters:
//   - certFile: Path to the TLS certificate file in PEM format
//   - keyFile: Path to the TLS private key file in PEM format
//
// This method blocks until the server encounters an error or is shut down.
// Returns any error encountered while starting or running the HTTP/3 server.
func (s *Server) ListenAndServeHTTP3(certFile, keyFile string) error {
	s.mu.RLock()

	if s.http3Server == nil {
		s.mu.RUnlock()
		s.logger.Debug("HTTP/3 server not configured, skipping")
		return nil
	}

	h3Server := s.http3Server

	// Apply the TLS options to the HTTP/3 server so QUIC traffic enforces the
	// same settings as the HTTPS server.
	s.applyHTTP3TLSConfig(nil)
	s.mu.RUnlock()

	s.logger.Info("Starting HTTP/3 server",
		"cert_file", certFile,
		"key_file", keyFile)

	// The lock must not be held across the blocking serve call, or Close
	// cannot take the write lock to stop the server.
	return h3Server.ListenAndServeTLS(certFile, keyFile)
}

// StartHTTP3 starts only the HTTP/3 server with the specified certificate files.
// This is a convenience method for starting just HTTP/3 without HTTP or HTTPS.
// If the HTTP/3 server is not configured, this method returns nil without error.
//
// Parameters:
//   - certFile: Path to the TLS certificate file in PEM format
//   - keyFile: Path to the TLS private key file in PEM format
//
// This is equivalent to calling ListenAndServeHTTP3 directly.
// Returns any error encountered while starting or running the HTTP/3 server.
func (s *Server) StartHTTP3(certFile, keyFile string) error {
	return s.ListenAndServeHTTP3(certFile, keyFile)
}
