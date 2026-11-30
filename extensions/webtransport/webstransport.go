package webtransport

import (
	"crypto/tls"

	"github.com/alexferl/zerohttp/extensions/autocert"
)

// Server is the interface that WebTransport servers must implement
// to be used with zerohttp. Users can inject their own WebTransport implementation
// (e.g., github.com/quic-go/webtransport-go).
type Server interface {
	// ListenAndServeTLS starts the WebTransport server with the provided certificate and key.
	// Certificate files are in PEM format.
	ListenAndServeTLS(certFile, keyFile string) error

	// Close immediately closes the WebTransport server.
	Close() error
}

// ServerWithAutocert is an optional interface for WebTransport servers that support
// automatic certificate management via autocert.Manager. If a WebTransport server
// implements this interface, it will be used by StartAutoTLS to configure
// WebTransport with Let's Encrypt certificates.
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

	// GetTLSConfig returns the server's TLS config, or nil if it has none yet.
	GetTLSConfig() *tls.Config

	// SetTLSConfig sets the server's TLS config.
	SetTLSConfig(cfg *tls.Config)
}
