package webtransport

import (
	"context"

	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
)

// Server is the interface that WebTransport servers must implement
// to be used with zerohttp. Users can inject their own WebTransport implementation
// (e.g., github.com/quic-go/webtransport-go).
type Server interface {
	// ListenAndServe starts the WebTransport server using its TLS config.
	// Use this instead of ListenAndServeTLS when the certificate is loaded in
	// memory, for example from a secret manager.
	ListenAndServe() error

	// ListenAndServeTLS starts the WebTransport server with the provided certificate and key.
	// Certificate files are in PEM format.
	ListenAndServeTLS(certFile, keyFile string) error

	// Close immediately closes the WebTransport server, terminating open sessions.
	Close() error
}

// ServerWithShutdown is an optional interface for WebTransport servers that
// can drain open sessions before closing. Start prefers Shutdown during a
// graceful server shutdown and falls back to Close when the server does not
// implement it or when the shutdown context expires.
type ServerWithShutdown interface {
	Server

	// Shutdown gracefully shuts down the WebTransport server.
	Shutdown(ctx context.Context) error
}

// ServerWithAutocert is an optional interface for WebTransport servers that support
// automatic certificate management via autocert.Manager. If a WebTransport server
// implements this interface, it will be used by Start to configure
// WebTransport with Let's Encrypt certificates.
//
// webtransport-go's Server has no ListenAndServeTLSWithAutocert method, so use
// an adapter that implements this interface for AutoTLS.
type ServerWithAutocert interface {
	Server

	// ListenAndServeTLSWithAutocert starts the WebTransport server with automatic
	// certificate management using the provided autocert manager.
	// The manager's GetCertificate function is used to obtain TLS certificates.
	ListenAndServeTLSWithAutocert(manager autocert.Manager) error
}

// ServerWithTLSConfig is an optional interface for WebTransport servers whose
// *tls.Config zerohttp manages. When an injected server implements it,
// zerohttp applies the TLSConfig options (versions, curves, session tickets,
// NextProtos excluded) so WebTransport uses the same TLS settings as HTTPS,
// and provides the autocert GetCertificate when it creates the config.
type ServerWithTLSConfig interface {
	Server
	autocert.TLSConfigServer
}
