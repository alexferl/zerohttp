package autocert

import (
	"crypto/tls"
	"net/http"
)

// Manager is the interface for automatic TLS certificate management.
// golang.org/x/crypto/acme/autocert.Manager satisfies it without an adapter.
type Manager interface {
	// GetCertificate returns a TLS certificate for the given client hello.
	// This is called by the TLS server during the handshake.
	GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error)

	// HTTPHandler wraps the given handler to handle ACME HTTP-01 challenges.
	// Non-challenge requests are passed through to the wrapped handler.
	HTTPHandler(fallback http.Handler) http.Handler
}

// HostnamesProvider is an optional interface for Manager implementations that
// can report their configured hostnames. Start uses it to warm up the
// certificate before starting HTTP/3 and WebTransport. Managers without it, or
// that return no hostnames, fetch the certificate on the first QUIC handshake
// instead.
type HostnamesProvider interface {
	// Hostnames returns the hostnames configured for this manager. Returning
	// an empty list skips the warm-up.
	Hostnames() []string
}

// TLSConfigServer is an optional interface for QUIC servers whose *tls.Config
// zerohttp manages. HTTP/3 and WebTransport servers implement it so zerohttp
// can apply the shared TLS options and install the autocert certificate hook.
//
// quic-go's http3.Server exposes its TLS config as a field instead of these
// methods, so use an adapter that implements this interface when zerohttp
// should manage its TLS settings.
type TLSConfigServer interface {
	// GetTLSConfig returns the server's TLS config, or nil if it has none yet.
	GetTLSConfig() *tls.Config

	// SetTLSConfig sets the server's TLS config.
	SetTLSConfig(cfg *tls.Config)
}
