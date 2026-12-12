// This file provides configuration structs for zerohttp servers.
//
// The main [Config] struct holds server configuration including address,
// TLS settings, lifecycle hooks, and middleware configuration.
//
// # Basic Usage
//
//	app := zerohttp.New(zerohttp.Config{
//	    HTTP: zerohttp.HTTPConfig{Addr: ":8080"},
//	})
//
// # TLS Configuration
//
//	app := zerohttp.New(zerohttp.Config{
//	    TLS: zerohttp.TLSConfig{
//	        Addr:     ":8443",
//	        CertFile: "server.crt",
//	        KeyFile:  "server.key",
//	    },
//	})
//
// TLS versions and cipher suites can be restricted directly on the config:
//
//	app := zerohttp.New(zerohttp.Config{
//	    TLS: zerohttp.TLSConfig{
//	        Addr:         ":8443",
//	        CertFile:     "server.crt",
//	        KeyFile:      "server.key",
//	        MinVersion:   tls.VersionTLS13,
//	        MaxVersion:   tls.VersionTLS13,
//	        CipherSuites: []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256},
//	    },
//	})
//
// Mutual TLS requires client certificates during the handshake:
//
//	app := zerohttp.New(zerohttp.Config{
//	    TLS: zerohttp.TLSConfig{
//	        CertFile:   "server.crt",
//	        KeyFile:    "server.key",
//	        ClientAuth: tls.RequireAndVerifyClientCert,
//	        ClientCAs:  clientCAs,
//	    },
//	})
//
// Combine it with the middleware/mtls package to enforce the certificate,
// check a CRL, and expose the client identity to handlers.
//
// Certificates can be reloaded when their files change, without a restart:
//
//	app := zerohttp.New(zerohttp.Config{
//	    TLS: zerohttp.TLSConfig{
//	        CertFile:           "server.crt",
//	        KeyFile:            "server.key",
//	        ReloadCertificates: new(true),
//	    },
//	})

package zerohttp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"slices"
	"time"

	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	"go.zerohttp.dev/zerohttp/v2/extensions/http3"
	"go.zerohttp.dev/zerohttp/v2/extensions/websocket"
	"go.zerohttp.dev/zerohttp/v2/extensions/webtransport"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/middleware/recover"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestbodysize"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestid"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestlogger"
	"go.zerohttp.dev/zerohttp/v2/middleware/securityheaders"
	"go.zerohttp.dev/zerohttp/v2/middleware/tracer"
	"go.zerohttp.dev/zerohttp/v2/sse"
)

// HTTPConfig holds the configuration for the plain HTTP server.
type HTTPConfig struct {
	// Enabled controls whether the HTTP server runs.
	// Use a pointer to distinguish "not set" from an explicit false.
	// Setting it to false while Server or Listener is set is a contradiction
	// and panics at construction.
	// Default: true
	Enabled *bool

	// Addr is the address for the HTTP server to listen on.
	//
	// When Server is set and its Addr is non-empty, Server.Addr takes
	// precedence. Setting both Addr and a different Server.Addr panics.
	// When Server.Addr is empty, this Addr is applied to that server.
	// When Listener is set, it is adopted and Addr is not used for binding.
	// Default: "localhost:8080"
	Addr string

	// Server is the HTTP server instance for plain (non-TLS) traffic.
	//
	// A non-empty Server.Addr takes precedence over Addr. When Server.Addr is
	// empty, Addr is applied to it. The framework fills in timeouts, TLS
	// settings, and the error logger only for servers it creates; a supplied
	// server is used as given apart from the error log and address.
	// Default: nil (a server listening on Addr is created)
	Server *http.Server

	// Listener allows specifying a custom net.Listener for HTTP traffic.
	// The server adopts it and serves HTTP on it instead of binding Addr.
	// Use [Server.ListenerAddr] to get the actual bound address, including
	// ephemeral ports.
	// Default: nil (a listener is created for the selected address)
	Listener net.Listener
}

// ErrorHandlerFunc renders an error returned by a [HandlerFunc].
type ErrorHandlerFunc func(w http.ResponseWriter, r *http.Request, err error)

// Config holds server and middleware configuration options for zerohttp.
type Config struct {
	// HTTP holds the configuration for the plain HTTP server.
	HTTP HTTPConfig

	// TLS holds the configuration for the HTTPS server.
	TLS TLSConfig

	// Lifecycle holds the server startup and shutdown hook configuration.
	Lifecycle LifecycleConfig

	// Logger is the logger used by the server, its middleware, and request
	// contexts. Framework errors are logged through it, and handlers can
	// retrieve it with log.FromContext(r.Context()).
	// Default: nil (slog.Default() is used)
	Logger *slog.Logger

	// ErrorHandler handles errors returned by HandlerFunc. It is called only
	// when the handler has not committed a response, so it cannot write over a
	// partially sent response. If nil, errors use the built-in Problem Details
	// mapping.
	// Default: nil
	ErrorHandler ErrorHandlerFunc

	// DisableBuiltinMiddlewares disables the built-in middleware chain when true.
	// Middleware added with Pre and route middleware are still applied, so
	// they can provide a replacement chain.
	// Default: false (built-in middlewares are enabled)
	DisableBuiltinMiddlewares bool

	// Recover holds the configuration for the panic recovery middleware.
	Recover recover.Config

	// RequestBodySize holds the configuration for the request body size limiting middleware.
	RequestBodySize requestbodysize.Config

	// RequestID holds the configuration for the request ID generation middleware.
	RequestID requestid.Config

	// RequestLogger holds the configuration for the HTTP request logging middleware.
	RequestLogger requestlogger.Config

	// SecurityHeaders holds the configuration for the security headers middleware.
	SecurityHeaders securityheaders.Config

	// StaticCacheControl configures the Cache-Control header for files served
	// by Files, FilesDir, Static, and StaticDir. name is the file path relative
	// to the served directory; fallback reports whether index.html is being
	// served as the SPA fallback. For a directory index, name is the resolved
	// index path (for example "docs/index.html"). Return "" to leave the header
	// unset. The function runs before the response is written, so it also runs
	// for conditional (304 Not Modified) and range-not-satisfiable (416)
	// responses, not only for 200 OK.
	// Default: nil (no Cache-Control header)
	StaticCacheControl func(name string, fallback bool) string

	// StaticDirectoryListings enables directory listings for on-disk and
	// embedded directories served by Files and FilesDir when the directory
	// has no index.html. When false, such requests use the router's NotFound
	// handler.
	//
	// Static and StaticDir never list directories: they serve index.html, the
	// SPA fallback, or the NotFound handler.
	// Default: false
	StaticDirectoryListings bool

	// Metrics holds the configuration for the metrics middleware.
	Metrics metrics.Config

	// Tracer holds the configuration for the tracing middleware.
	// The middleware is installed by New when TracerField is non-nil, so do
	// not also add it with app.Use(tracer.New(...)).
	// Default: tracer.DefaultConfig() (tracing is disabled until TracerField
	// is set)
	Tracer tracer.Config

	// Validator is an optional struct validator for validating request data.
	// Users can inject their own implementation (e.g., github.com/go-playground/validator/v10).
	// The validator must implement the Validator interface. It is used by
	// BindAndValidate and the OpenAPI typed handler for requests served by this
	// server.
	// If nil, the default built-in validator will be used.
	// Default: nil
	Validator Validator

	// Extensions holds optional protocol and feature extensions.
	Extensions ExtensionsConfig
}

// TLSConfig holds the configuration for the HTTPS server. The connection
// options are applied to the HTTPS server's tls.Config and, except for
// NextProtos, to HTTP/3 and WebTransport servers that expose a TLS config.
//
// A tls.Config supplied through TLS.Server is left untouched except for the
// options set here. When zerohttp has to create a config (a supplied server
// without one, cert-file mode, or AutoTLS), it starts with MinVersion
// tls.VersionTLS13 and NextProtos ["h2", "http/1.1"]. Options left unset keep
// the existing values of a supplied config.
type TLSConfig struct {
	// Enabled controls whether HTTPS and TLS-dependent extensions run.
	// Use a pointer to distinguish "not set" from an explicit value.
	//
	// When nil, TLS is enabled automatically when a certificate source,
	// TLS.Listener, or a QUIC server is configured. When true, a certificate
	// source is required and TLS is started even if the source is only visible
	// at Start. When false, TLS, HTTP/3, WebTransport, and automatic
	// redirects are disabled. Combining false with Server, Listener,
	// AutocertManager, HTTP3Server, or WebTransportServer panics.
	// Default: nil (auto-detect)
	Enabled *bool

	// Addr is the address for the HTTPS server to listen on.
	//
	// When Server is set and its Addr is non-empty, Server.Addr takes
	// precedence. Setting both Addr and a different Server.Addr panics.
	// When Server.Addr is empty, this Addr is applied to that server.
	// When Listener is set, it is adopted and Addr is not used for binding.
	// Default: "localhost:8443"
	Addr string
	// Server is the HTTPS server instance for encrypted traffic.
	// Default: preconfigured server listening on "localhost:8443"
	Server *http.Server

	// Listener allows specifying a custom net.Listener for HTTPS traffic (optional).
	// The server adopts it and serves HTTPS on it instead of binding Addr. The
	// listener is expected to provide TLS, for example one created with
	// [tls.Listen]. Use [Server.ListenerTLSAddr] to get the actual bound address.
	// Default: nil (system default listener will be created)
	Listener net.Listener

	// CertFile is the file path to the TLS certificate (PEM) when serving HTTPS.
	// Default: "" (no certificate loaded unless specified)
	CertFile string

	// KeyFile is the file path to the TLS private key (PEM) when serving HTTPS.
	// Default: "" (no key loaded unless specified)
	KeyFile string

	// RedirectHTTP enables automatic HTTP to HTTPS redirects when both HTTP and
	// HTTPS servers are running. When enabled, all HTTP traffic is redirected
	// to HTTPS with a 301 Moved Permanently status.
	// Use a pointer to distinguish between "not set" and explicitly false so a
	// partial Config does not disable the secure default.
	// Default: true (for security, redirects to HTTPS by default)
	RedirectHTTP *bool

	// MinVersion is the minimum TLS version accepted, e.g. tls.VersionTLS13.
	// Configs created by zerohttp start at tls.VersionTLS13; a tls.Config
	// supplied through TLS.Server keeps its own value unless this field is set.
	// Default: 0 (keep the existing value)
	MinVersion uint16

	// MaxVersion is the maximum TLS version accepted, e.g. tls.VersionTLS13.
	// Zero means no maximum (Go's default).
	// Default: 0 (keep the existing value)
	MaxVersion uint16

	// CipherSuites is the list of enabled TLS 1.0-1.2 cipher suites, as
	// defined in crypto/tls. TLS 1.3 cipher suites are not configurable.
	// Nil means the existing or Go's default cipher suites.
	// Default: nil (keep the existing value)
	CipherSuites []uint16

	// CurvePreferences is the list of key exchange groups for TLS 1.3 and
	// ECDHE-based TLS 1.0-1.2 handshakes. This is how the X25519MLKEM768
	// post-quantum hybrid is selected or dropped on Go 1.24+.
	// Nil means the existing or Go's default curves.
	// Default: nil (keep the existing value)
	CurvePreferences []tls.CurveID

	// SessionTicketsDisabled disables TLS session resumption. When enabled,
	// every connection performs a full handshake; HTTP/3 (QUIC) 0-RTT
	// resumption is disabled with it, since 0-RTT requires a session ticket.
	// Setting false does not re-enable tickets on a supplied tls.Config that
	// disables them.
	// Default: false (keep the existing value; enabled for new configs)
	SessionTicketsDisabled bool

	// NextProtos is the list of ALPN protocols advertised by the HTTPS
	// server. HTTP/3 and WebTransport keep their own "h3" entry, so setting
	// this only affects HTTP/2 and HTTP/1.1 clients.
	// Configs created by zerohttp start with ["h2", "http/1.1"]; a tls.Config
	// supplied through TLS.Server keeps its own list unless this field is set.
	// Default: nil (keep the existing value)
	NextProtos []string

	// ClientAuth determines the server's policy for TLS client authentication.
	// Use tls.RequireAndVerifyClientCert with ClientCAs to enable mutual TLS.
	// Default: tls.NoClientCert (keep the existing value)
	ClientAuth tls.ClientAuthType

	// ClientCAs defines the root CA certificates used to verify client
	// certificates. Required when ClientAuth verifies client certificates.
	// Default: nil (keep the existing value)
	ClientCAs *x509.CertPool

	// ReloadCertificates reloads CertFile and KeyFile when they change on
	// disk, without restarting the server. The certificate is checked on each
	// TLS handshake. Reload errors keep serving the previous certificate.
	// Only file-based certificates are reloaded; AutoTLS manages its own
	// rotation, and HTTP/3 and WebTransport servers keep loading certificates
	// at startup.
	// Default: false
	ReloadCertificates *bool
}

type LifecycleConfig struct {
	// PreStartupHooks are hooks that execute sequentially before any startup hooks.
	// These run before the server begins initialization.
	// Default: nil
	PreStartupHooks []StartupHookConfig

	// StartupHooks are hooks that execute sequentially before the server starts
	// accepting connections. If any startup hook returns an error, the server
	// will not start.
	// Default: nil
	StartupHooks []StartupHookConfig

	// PostStartupHooks are hooks that execute sequentially after the server has
	// started accepting connections.
	// Default: nil
	PostStartupHooks []StartupHookConfig

	// PreShutdownHooks are hooks that execute sequentially before server shutdown begins.
	// These run before any servers start shutting down.
	// Default: nil
	PreShutdownHooks []ShutdownHookConfig

	// ShutdownHooks are hooks that execute concurrently with server shutdown.
	// These run alongside the HTTP/HTTPS/HTTP3 server shutdown.
	// Default: nil
	ShutdownHooks []ShutdownHookConfig

	// PostShutdownHooks are hooks that execute sequentially after all servers are shut down.
	// These run after all servers have completed shutdown.
	// Default: nil
	PostShutdownHooks []ShutdownHookConfig
}

// HTTP3AltSvcConfig configures the automatic Alt-Svc header that advertises
// an HTTP/3 server on HTTPS responses.
type HTTP3AltSvcConfig struct {
	// Enabled controls whether the Alt-Svc header is added. It only has an
	// effect when Extensions.HTTP3Server is configured. Use a pointer to
	// distinguish between "not set" and "explicitly false".
	// Default: true
	Enabled *bool

	// Port is the UDP port of the HTTP/3 server. A leading colon is ignored.
	// When empty, the port from TLS.Addr is used, falling back to 443.
	// Default: "" (derived)
	Port string

	// MaxAge is how long the Alt-Svc entry is valid.
	// Default: 24h
	MaxAge time.Duration
}

type ExtensionsConfig struct {
	// AutocertManager is an optional autocert manager for automatic
	// certificate management (AutoTLS). Users can inject their own
	// implementation (e.g., golang.org/x/crypto/acme/autocert.Manager) by
	// implementing the AutocertManager interface.
	// Default: nil (AutoTLS not enabled unless set)
	AutocertManager autocert.Manager

	// AutocertRSALegacyFallback allows AutoTLS to request an RSA certificate in
	// addition to the ECDSA one for clients that cannot verify ECDSA (no ECDSA
	// signature scheme or no P-256 curve), such as very old TLS stacks.
	// When false, every client is served an ECDSA certificate and clients that
	// cannot verify it fail the TLS handshake.
	// Default: false
	AutocertRSALegacyFallback *bool

	// HTTP3Server is an optional HTTP/3 server instance for handling HTTP/3 traffic over QUIC.
	// Users can inject their own HTTP/3 implementation (e.g., quic-go/http3).
	// The server must implement the http3.Server interface.
	// When TLS.CertFile and TLS.KeyFile are empty, zerohttp calls the server's
	// ListenAndServe method and its own TLS config supplies the certificate.
	//
	// HTTP/3 0-RTT is enabled by the underlying QUIC server (quic-go enables
	// it by default) and is inherently replayable: early requests can be
	// replayed by anyone who captured them. Handlers for non-idempotent
	// methods must tolerate that, or 0-RTT must be disabled in the QUIC
	// server's config. HTTP/2 and HTTP/1.1 have no 0-RTT because Go's
	// crypto/tls does not implement it.
	// Default: nil (HTTP/3 not enabled unless set)
	HTTP3Server http3.Server

	// HTTP3AltSvc configures the automatic Alt-Svc header that advertises
	// Extensions.HTTP3Server on HTTPS responses.
	// Default: enabled with a 24h max age
	HTTP3AltSvc HTTP3AltSvcConfig

	// SSEProvider is an optional handler for Server-Sent Events connections.
	// Users can set their own provider (e.g., wrapping a custom SSE library).
	// If nil, SSE is not available but users can still handle SSE manually in their handlers.
	// Default: nil
	SSEProvider sse.Provider

	// WebSocketUpgrader is an optional handler for WebSocket upgrades.
	// Users can set their own upgrader (e.g., wrapping gorilla/websocket).
	// If nil, WebSocket is not available but users can still handle
	// upgrades manually in their handlers.
	WebSocketUpgrader websocket.Upgrader

	// WebTransportServer is an optional WebTransport server for handling WebTransport sessions.
	// Users can inject their own implementation (e.g., quic-go/webtransport-go).
	// The server must implement the webtransport.Server interface.
	// When TLS.CertFile and TLS.KeyFile are empty, zerohttp calls the server's
	// ListenAndServe method and its own TLS config supplies the certificate.
	// If the server implements webtransport.ServerWithShutdown, a graceful
	// shutdown drains open sessions before closing.
	// Do not set both HTTP3Server and WebTransportServer when they wrap the
	// same underlying HTTP/3 server; configure only the WebTransport extension.
	// If nil, WebTransport support will not be enabled.
	// The server starts automatically when Start is called.
	// Default: nil
	WebTransportServer webtransport.Server
}

// DefaultConfig returns all default values used by Config.
// Change this function if you want to change system-wide defaults.
func DefaultConfig() Config {
	return Config{
		HTTP: HTTPConfig{
			Addr: "localhost:8080",
		},
		TLS: TLSConfig{
			Addr:         "localhost:8443",
			Server:       nil,
			RedirectHTTP: new(true),
		},
		DisableBuiltinMiddlewares: false,
		Recover:                   recover.DefaultConfig(),
		RequestBodySize:           requestbodysize.DefaultConfig(),
		RequestID:                 requestid.DefaultConfig(),
		RequestLogger:             requestlogger.DefaultConfig(),
		SecurityHeaders:           securityheaders.DefaultConfig(),
		Metrics:                   metrics.DefaultConfig(),
		Tracer:                    tracer.DefaultConfig(),
		Logger:                    nil, // means use slog.Default()
		Extensions: ExtensionsConfig{
			HTTP3AltSvc: HTTP3AltSvcConfig{
				Enabled: new(true),
				MaxAge:  defaultAltSvcMaxAge,
			},
		},
	}
}

// withDefaults returns c with unset fields filled from DefaultConfig. Non-nil
// slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	d.HTTP = c.HTTP.withDefaults(d.HTTP)
	d.TLS = c.TLS.withDefaults(d.TLS)
	d.Lifecycle = c.Lifecycle.withDefaults(d.Lifecycle)
	if c.Logger != nil {
		d.Logger = c.Logger
	}
	if c.ErrorHandler != nil {
		d.ErrorHandler = c.ErrorHandler
	}
	if c.DisableBuiltinMiddlewares {
		d.DisableBuiltinMiddlewares = true
	}
	d.Recover = c.Recover.WithDefaults()
	d.RequestBodySize = c.RequestBodySize.WithDefaults()
	d.RequestID = c.RequestID.WithDefaults()
	d.RequestLogger = c.RequestLogger.WithDefaults()
	d.SecurityHeaders = c.SecurityHeaders.WithDefaults()
	if c.StaticCacheControl != nil {
		d.StaticCacheControl = c.StaticCacheControl
	}
	if c.StaticDirectoryListings {
		d.StaticDirectoryListings = true
	}
	d.Metrics = c.Metrics.WithDefaults()
	d.Tracer = c.Tracer.WithDefaults()
	if c.Validator != nil {
		d.Validator = c.Validator
	}
	d.Extensions = c.Extensions.withDefaults(d.Extensions)
	return d
}

// withDefaults returns c with unset fields filled from base.
func (c HTTPConfig) withDefaults(base HTTPConfig) HTTPConfig {
	d := base
	if c.Enabled != nil {
		d.Enabled = zconfig.ClonePtr(c.Enabled)
	}
	if c.Addr != "" {
		d.Addr = c.Addr
	}
	if c.Server != nil {
		d.Server = c.Server
	}
	if c.Listener != nil {
		d.Listener = c.Listener
	}
	return d
}

// withDefaults returns c with unset fields filled from base.
func (c TLSConfig) withDefaults(base TLSConfig) TLSConfig {
	d := base
	if c.Enabled != nil {
		d.Enabled = zconfig.ClonePtr(c.Enabled)
	}
	if c.Addr != "" {
		d.Addr = c.Addr
	}
	if c.Server != nil {
		d.Server = c.Server
	}
	if c.Listener != nil {
		d.Listener = c.Listener
	}
	if c.CertFile != "" {
		d.CertFile = c.CertFile
	}
	if c.KeyFile != "" {
		d.KeyFile = c.KeyFile
	}
	if c.RedirectHTTP != nil {
		d.RedirectHTTP = zconfig.ClonePtr(c.RedirectHTTP)
	}
	if c.MinVersion != 0 {
		d.MinVersion = c.MinVersion
	}
	if c.MaxVersion != 0 {
		d.MaxVersion = c.MaxVersion
	}
	if c.CipherSuites != nil {
		d.CipherSuites = slices.Clone(c.CipherSuites)
	}
	if c.CurvePreferences != nil {
		d.CurvePreferences = slices.Clone(c.CurvePreferences)
	}
	if c.SessionTicketsDisabled {
		d.SessionTicketsDisabled = true
	}
	if c.NextProtos != nil {
		d.NextProtos = slices.Clone(c.NextProtos)
	}
	if c.ClientAuth != 0 {
		d.ClientAuth = c.ClientAuth
	}
	if c.ClientCAs != nil {
		d.ClientCAs = c.ClientCAs
	}
	if c.ReloadCertificates != nil {
		d.ReloadCertificates = zconfig.ClonePtr(c.ReloadCertificates)
	}
	return d
}

// withDefaults returns c with unset fields filled from base.
func (c LifecycleConfig) withDefaults(base LifecycleConfig) LifecycleConfig {
	d := base
	if c.PreStartupHooks != nil {
		d.PreStartupHooks = slices.Clone(c.PreStartupHooks)
	}
	if c.StartupHooks != nil {
		d.StartupHooks = slices.Clone(c.StartupHooks)
	}
	if c.PostStartupHooks != nil {
		d.PostStartupHooks = slices.Clone(c.PostStartupHooks)
	}
	if c.PreShutdownHooks != nil {
		d.PreShutdownHooks = slices.Clone(c.PreShutdownHooks)
	}
	if c.ShutdownHooks != nil {
		d.ShutdownHooks = slices.Clone(c.ShutdownHooks)
	}
	if c.PostShutdownHooks != nil {
		d.PostShutdownHooks = slices.Clone(c.PostShutdownHooks)
	}
	return d
}

// withDefaults returns c with unset fields filled from base.
func (c HTTP3AltSvcConfig) withDefaults(base HTTP3AltSvcConfig) HTTP3AltSvcConfig {
	d := base
	if c.Enabled != nil {
		d.Enabled = zconfig.ClonePtr(c.Enabled)
	}
	if c.Port != "" {
		d.Port = c.Port
	}
	if c.MaxAge != 0 {
		d.MaxAge = c.MaxAge
	}
	return d
}

// withDefaults returns c with unset fields filled from base.
func (c ExtensionsConfig) withDefaults(base ExtensionsConfig) ExtensionsConfig {
	d := base
	if c.AutocertManager != nil {
		d.AutocertManager = c.AutocertManager
	}
	if c.AutocertRSALegacyFallback != nil {
		d.AutocertRSALegacyFallback = zconfig.ClonePtr(c.AutocertRSALegacyFallback)
	}
	if c.HTTP3Server != nil {
		d.HTTP3Server = c.HTTP3Server
	}
	d.HTTP3AltSvc = c.HTTP3AltSvc.withDefaults(d.HTTP3AltSvc)
	if c.SSEProvider != nil {
		d.SSEProvider = c.SSEProvider
	}
	if c.WebSocketUpgrader != nil {
		d.WebSocketUpgrader = c.WebSocketUpgrader
	}
	if c.WebTransportServer != nil {
		d.WebTransportServer = c.WebTransportServer
	}
	return d
}

// ============================================================================
// Startup Hook Types
// ============================================================================

// StartupHook is a function called before the server starts accepting connections.
// The context is cancelled when shutdown begins, so hooks can stop early.
//
// Startup hooks execute sequentially in registration order.
// If any startup hook returns an error, the server will not start.
//
// Hooks must respect context cancellation by checking ctx.Done().
// If a hook blocks without respecting the context, startup will hang.
//
// Example:
//
//	app.RegisterStartupHook("migrations", func(ctx context.Context) error {
//	    return goose.Up(db.DB, "migrations")
//	})
type StartupHook func(ctx context.Context) error

// StartupHookConfig configures a startup hook.
type StartupHookConfig struct {
	Name string
	Hook StartupHook
}

// ============================================================================
// Shutdown Hook Types
// ============================================================================

// ShutdownHook is a function called during server shutdown.
// The context passed to the hook will be cancelled when the shutdown
// timeout is reached or if the parent context is cancelled.
//
// Hooks must respect context cancellation by checking ctx.Done().
// If a hook blocks without respecting the context, shutdown will hang.
type ShutdownHook func(ctx context.Context) error

// ShutdownHookConfig configures a shutdown hook.
type ShutdownHookConfig struct {
	Name string
	Hook ShutdownHook
}

// ============================================================================
// Validator Interface
// ============================================================================

// Validator is the interface for struct validation.
// Users can implement this interface to provide their own validation logic
// (e.g., wrapping github.com/go-playground/validator/v10).
//
// Example with go-playground/validator:
//
//	import "github.com/go-playground/validator/v10"
//
//	type myValidator struct {
//	    v *validator.Validate
//	}
//
//	func (m *myValidator) Struct(dst any) error {
//	    return m.v.Struct(dst)
//	}
//
//	func (m *myValidator) Register(name string, fn func(reflect.Value, string) error, _ ...zerohttp.RegisterOption) {
//	    // Custom registration or no-op
//	}
//
//	app := zerohttp.New(zerohttp.Config{Validator: &myValidator{v: validator.New()}})
type Validator interface {
	// Struct validates a struct using `validate` struct tags.
	// It returns an error containing all validation failures, or nil if valid.
	// A nil, nil pointer, or non-struct destination returns a plain error
	// instead of a validation failure.
	Struct(dst any) error

	// Register adds a custom validation function with the given name.
	// The name can be used in struct tags like `validate:"customName"`.
	// Pass [WithOverride] to replace an existing rule.
	Register(name string, fn func(reflect.Value, string) error, opts ...RegisterOption)
}
