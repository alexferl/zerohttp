package http3

import (
	"context"
	"crypto/tls"

	"github.com/alexferl/zerohttp/extensions/autocert"
)

// Server is the interface that HTTP/3 servers must implement to be used with zerohttp.
// Users can inject their own HTTP/3 implementation (e.g., github.com/quic-go/quic-go/http3).
type Server interface {
	// ListenAndServeTLS starts the HTTP/3 server with the provided certificate and key.
	// Certificate files are in PEM format.
	ListenAndServeTLS(certFile, keyFile string) error

	// Shutdown gracefully shuts down the HTTP/3 server.
	Shutdown(ctx context.Context) error

	// Close immediately closes the HTTP/3 server.
	Close() error
}

// ServerWithAutocert is an optional interface for HTTP/3 servers that support
// automatic certificate management via autocert.Manager. If an HTTP/3 server
// implements this interface, it will be used by StartAutoTLS to configure
// HTTP/3 with Let's Encrypt certificates.
//
// quic-go's http3.Server implements this interface when configured with a TLSConfig
// containing the autocert GetCertificate function.
type ServerWithAutocert interface {
	Server

	// ListenAndServeTLSWithAutocert starts the HTTP/3 server with automatic
	// certificate management using the provided autocert manager.
	// The manager's GetCertificate function is used to obtain TLS certificates.
	ListenAndServeTLSWithAutocert(manager autocert.Manager) error
}

// ServerWithTLSConfig is an optional interface for HTTP/3 servers whose
// *tls.Config zerohttp manages. When an injected server implements it,
// zerohttp applies the TLSConfig options (versions, curves, session tickets,
// NextProtos excluded) to it so HTTP/3 uses the same TLS settings as HTTPS,
// and provides the autocert GetCertificate when it creates the config.
//
// Servers that do not implement it keep full control of their own TLS
// configuration; HTTP/3 traffic will then not inherit TLSConfig options.
type ServerWithTLSConfig interface {
	Server

	// GetTLSConfig returns the server's TLS config, or nil if it has none yet.
	GetTLSConfig() *tls.Config

	// SetTLSConfig sets the server's TLS config.
	SetTLSConfig(cfg *tls.Config)
}
