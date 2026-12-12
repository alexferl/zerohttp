package http3

import (
	"context"

	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
)

// Server is the interface that HTTP/3 servers must implement to be used with zerohttp.
// Users can inject their own HTTP/3 implementation (e.g., github.com/quic-go/quic-go/http3).
type Server interface {
	// ListenAndServe starts the HTTP/3 server using its TLS config.
	// Use this instead of ListenAndServeTLS when the certificate is loaded in
	// memory, for example from a secret manager.
	ListenAndServe() error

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
// implements this interface, it will be used by Start to configure
// HTTP/3 with Let's Encrypt certificates.
//
// quic-go's http3.Server has no ListenAndServeTLSWithAutocert method, so use
// an adapter that implements this interface for AutoTLS.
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
	autocert.TLSConfigServer
}
