package zerohttp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	"go.zerohttp.dev/zerohttp/v2/extensions/http3"
	"go.zerohttp.dev/zerohttp/v2/extensions/websocket"
	"go.zerohttp.dev/zerohttp/v2/extensions/webtransport"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/middleware/tracer"
	"go.zerohttp.dev/zerohttp/v2/sse"
)

const (
	DefaultReadTimeout       = 10 * time.Second
	DefaultReadHeaderTimeout = 5 * time.Second
	DefaultWriteTimeout      = 15 * time.Second
	// DefaultIdleTimeout is explicitly set to 60s.
	// Note: If IdleTimeout is 0, Go falls back to ReadTimeout. We set this
	// explicitly to avoid confusion and ensure the intended timeout is used.
	DefaultIdleTimeout    = 60 * time.Second
	DefaultMaxHeaderBytes = 16 * 1024 // 16 KB -> actual limit is ~20 KB (Go adds +4096)

	// defaultShutdownTimeout bounds the shutdown triggered by a failed start
	// or a fatal server error.
	defaultShutdownTimeout = 5 * time.Second
)

// serverState tracks the lifecycle of a [Server].
type serverState int

const (
	stateIdle serverState = iota
	stateStarting
	stateRunning
	stateShuttingDown
	stateStopped
)

func (s serverState) String() string {
	switch s {
	case stateIdle:
		return "idle"
	case stateStarting:
		return "starting"
	case stateRunning:
		return "running"
	case stateShuttingDown:
		return "shutting down"
	case stateStopped:
		return "stopped"
	default:
		return "unknown"
	}
}

// DefaultHTTPServer returns a new http.Server with sensible defaults.
// Use this as a base when you need to customize only specific server fields
// while keeping the other defaults.
//
// Example:
//
//	srv := zerohttp.DefaultHTTPServer()
//	srv.ReadTimeout = 30 * time.Second
//	app := zerohttp.New(zerohttp.Config{
//	    HTTP: zerohttp.HTTPConfig{Server: srv},
//	})
func DefaultHTTPServer() *http.Server {
	return &http.Server{
		ReadTimeout:       DefaultReadTimeout,
		ReadHeaderTimeout: DefaultReadHeaderTimeout,
		WriteTimeout:      DefaultWriteTimeout,
		IdleTimeout:       DefaultIdleTimeout,
		MaxHeaderBytes:    DefaultMaxHeaderBytes,
	}
}

// DefaultTLSServer returns a new http.Server with sensible defaults for TLS.
// Use this as a base when you need to customize only specific TLS server fields
// while keeping the other defaults.
//
// Example:
//
//	srv := zerohttp.DefaultTLSServer()
//	srv.ReadTimeout = 30 * time.Second
//	app := zerohttp.New(zerohttp.Config{
//	    TLS: TLSConfig{
//	        Server: srv,
//	    },
//	})
func DefaultTLSServer() *http.Server {
	return &http.Server{
		ReadTimeout:       DefaultReadTimeout,
		ReadHeaderTimeout: DefaultReadHeaderTimeout,
		WriteTimeout:      DefaultWriteTimeout,
		IdleTimeout:       DefaultIdleTimeout,
		MaxHeaderBytes:    DefaultMaxHeaderBytes,
		TLSConfig:         newDefaultTLSConfig(),
	}
}

// newDefaultTLSConfig returns the tls.Config zerohttp creates when it has to
// build one: TLS 1.3 as the minimum and the HTTP/2 and HTTP/1.1 ALPN
// protocols. AutoTLS appends its ACME protocol to NextProtos afterwards.
func newDefaultTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		NextProtos: []string{"h2", "http/1.1"},
	}
}

// serverRouter promotes the router's methods to Server without exposing the
// router as a replaceable field.
type serverRouter interface {
	Router
}

// Server represents a zerohttp server instance that wraps Go's standard HTTP server
// with additional functionality including middleware support, TLS configuration,
// automatic certificate management, and structured logging.
//
// Server promotes the router's methods, so routing calls such as GET, POST,
// PUT, and DELETE are available directly. The router itself is not replaceable.
type Server struct {
	// serverRouter provides HTTP routing functionality including method-specific
	// route registration, middleware support, and request handling.
	serverRouter

	// preMiddleware wraps the router before routing. It is added with Pre
	// before the server starts.
	preMiddleware []MiddlewareFunc

	// defaultMiddleware is the default middleware chain. It wraps the router
	// from the server level, so it also runs for pre-router errors and 404s.
	defaultMiddleware []MiddlewareFunc

	// handler is the router wrapped with the default middleware and
	// preMiddleware. It is set during setupServerHandlers so the same chain
	// is used by the HTTP server, the TLS server, and direct ServeHTTP calls.
	handler http.Handler

	// mu protects concurrent access to server fields during startup,
	// shutdown, and configuration operations.
	mu sync.RWMutex

	// baseCtx is the root context for all requests.
	// It is cancelled after all servers have shut down, so in-flight requests
	// are not interrupted during a graceful drain.
	baseCtx context.Context

	// cancelBaseCtx cancels the base context.
	cancelBaseCtx context.CancelFunc

	// lifecycleCtx is cancelled when shutdown begins. Startup hooks observe it,
	// so shutdown can stop them without cancelling in-flight request contexts.
	lifecycleCtx context.Context

	// cancelLifecycle cancels the lifecycle context.
	cancelLifecycle context.CancelFunc

	// state tracks the lifecycle of the server. Guarded by mu.
	state serverState

	// shutdownOnce runs the shutdown path at most once. shutdownDone is closed
	// when it completes and shutdownErr holds its result.
	shutdownOnce sync.Once
	shutdownDone chan struct{}
	shutdownErr  error

	// server is the HTTP server instance for handling plain HTTP traffic.
	// If nil, HTTP server will not be started.
	server *http.Server

	// listener is the network listener for HTTP traffic. If nil, a default
	// listener will be created using the server's configured address.
	listener net.Listener

	// tlsServer is the HTTPS server instance for handling encrypted traffic.
	// If nil, HTTPS server will not be started.
	tlsServer *http.Server

	// tlsListener is the network listener for HTTPS traffic. If nil, a default
	// TLS listener will be created using the tlsServer's configured address.
	tlsListener net.Listener

	// certFile is the file path to the TLS certificate in PEM format.
	// Used when serving HTTPS traffic with certificate files.
	certFile string

	// keyFile is the file path to the TLS private key in PEM format.
	// Used when serving HTTPS traffic with certificate files.
	keyFile string

	// redirectHTTP enables automatic HTTP to HTTPS redirects when both HTTP and
	// HTTPS servers are configured and running.
	redirectHTTP bool

	// logger is the structured logger used by the server and its middleware
	// for recording HTTP requests, errors, and server lifecycle events.
	logger *slog.Logger

	// preStartupHooks execute sequentially before any startup hooks.
	preStartupHooks []StartupHookConfig

	// startupHooks execute sequentially before the server starts accepting connections.
	// If any startup hook returns an error, the server will not start.
	startupHooks []StartupHookConfig

	// postStartupHooks execute sequentially after the server has started.
	postStartupHooks []StartupHookConfig

	// preShutdownHooks execute sequentially before server shutdown begins.
	preShutdownHooks []ShutdownHookConfig

	// shutdownHooks execute concurrently with server shutdown.
	shutdownHooks []ShutdownHookConfig

	// postShutdownHooks execute sequentially after all servers are shut down.
	postShutdownHooks []ShutdownHookConfig

	// validator is an optional struct validator for validating request data.
	// Users can inject their own implementation (e.g., go-playground/validator/v10).
	// If nil, the default built-in validator will be used.
	validator Validator

	// errorHandler renders errors returned by HandlerFunc. If nil, the
	// framework uses its built-in Problem Details mapping.
	errorHandler ErrorHandlerFunc

	// metricsRegistry holds the metrics registry for collecting and exposing metrics.
	// If nil, metrics collection is disabled.
	metricsRegistry metrics.Registry

	// metricsServer is a dedicated HTTP server for serving metrics.
	// When Metrics.ServerAddr is set, metrics are served on this separate server
	// bound to the specified address (typically localhost for security).
	metricsServer *http.Server

	// metricsListener is the network listener for the metrics server.
	metricsListener net.Listener

	// acmeServer is the HTTP server Start uses for ACME challenges and
	// HTTPS redirects. Guarded by mu.
	acmeServer *http.Server

	// autocertManager handles automatic certificate provisioning and renewal
	// using Let's Encrypt ACME protocol. If set, enables automatic TLS.
	// Users must provide their own implementation (e.g., golang.org/x/crypto/acme/autocert.Manager).
	autocertManager autocert.Manager

	// autocertRSALegacyFallback allows AutoTLS to request an RSA certificate
	// for clients that cannot verify ECDSA, in addition to the ECDSA one.
	autocertRSALegacyFallback bool

	// tlsOptions holds the TLSConfig the server was created with. It is used
	// to apply the TLS settings to HTTP/3 and WebTransport servers that are
	// started with the HTTPS server.
	tlsOptions TLSConfig

	// http3Server is an optional HTTP/3 server for handling HTTP/3 traffic over QUIC.
	// Users can inject their own implementation (e.g., quic-go/http3) to enable HTTP/3.
	// If nil, HTTP/3 server will not be started.
	http3Server http3.Server

	// altSvc holds the Alt-Svc configuration for HTTP/3.
	altSvc HTTP3AltSvcConfig

	// altSvcHeader is the Alt-Svc header value sent on HTTPS responses.
	// It is empty when advertising is disabled or no HTTP/3 server is set.
	// It is stored atomically because Start rewrites it after binding the TLS
	// listener, without taking the server lock on every HTTPS response.
	altSvcHeader atomic.Pointer[string]

	// sseProvider is an optional SSE provider for handling Server-Sent Events connections.
	// Users can inject their own implementation or use the built-in stdlib provider.
	// If nil, SSE is not available but users can still handle SSE manually in their handlers.
	sseProvider sse.Provider

	// webSocketUpgrader is an optional WebSocket upgrader for handling WebSocket connections.
	// Users provide their own implementation using their preferred WebSocket library.
	// If nil, WebSocket is not available but users can still handle upgrades manually.
	webSocketUpgrader websocket.Upgrader

	// webTransportServer is an optional WebTransport server for handling WebTransport sessions.
	// Users can inject their own implementation (e.g., quic-go/webtransport-go) to enable WebTransport.
	// If nil, WebTransport support will not be enabled.
	// The server starts automatically when Start is called with TLS configured.
	webTransportServer webtransport.Server
}

// Ensure Server exposes the promoted router methods.
var _ Router = (*Server)(nil)

// New creates and configures a new Server instance with the provided Config.
// It accepts zero or one Config and panics when more than one is supplied.
// It initializes the server with sensible defaults that can be overridden
// using the provided Config.
//
// The server includes:
//   - HTTP and HTTPS support
//   - Middleware integration
//   - Structured logging
//   - Optional metrics collection (disabled by default)
//   - Request binding and validation
//
// Example - Basic usage with defaults:
//
//	app := zh.New()
//	app.GET("/", handler)
//	log.Fatal(app.Start(context.Background()))
//
// Example - With custom configuration:
//
//	app := zh.New(Config{
//	    HTTP: HTTPConfig{
//	        Addr: ":8080",
//	        Server: &http.Server{
//	            ReadTimeout:  10 * time.Second,
//	            WriteTimeout: 15 * time.Second,
//	        },
//	    },
//	    Logger: myLogger,
//	    Metrics: metrics.Config{
//	        Enabled: new(true), // Enable metrics
//	    },
//	})
//
// Example - Customizing only specific server fields (keeps other defaults):
//
//	srv := zh.DefaultHTTPServer()
//	srv.ReadTimeout = 30 * time.Second
//	app := zh.New(Config{
//	    HTTP: HTTPConfig{
//	        Addr:   ":8080",
//	        Server: srv,
//	    },
//	})
//
// Example - With pluggable validator:
//
//	app := zh.New(Config{
//	    Validator: myCustomValidator,
//	})
func New(cfg ...Config) *Server {
	c := mergeConfig(cfg...)
	logger := createLogger(c)
	routerImpl := newRouterWithConfig(logger, c)

	server := createHTTPServer(c, logger)
	tlsServer := createTLSServer(c, logger)
	registry := createMetricsRegistry(c)
	metricsServer := createMetricsServer(c, registry, logger)

	baseCtx, cancelBaseCtx := context.WithCancel(context.Background())
	lifecycleCtx, cancelLifecycle := context.WithCancel(context.Background())

	s := &Server{
		serverRouter:    routerImpl,
		server:          server,
		listener:        c.HTTP.Listener,
		tlsServer:       tlsServer,
		tlsListener:     c.TLS.Listener,
		certFile:        c.TLS.CertFile,
		keyFile:         c.TLS.KeyFile,
		redirectHTTP:    zconfig.OrDefault(c.TLS.RedirectHTTP, true),
		autocertManager: c.Extensions.AutocertManager,
		autocertRSALegacyFallback: zconfig.OrDefault(
			c.Extensions.AutocertRSALegacyFallback, false),
		tlsOptions:         c.TLS,
		http3Server:        c.Extensions.HTTP3Server,
		altSvc:             c.Extensions.HTTP3AltSvc,
		webTransportServer: c.Extensions.WebTransportServer,
		webSocketUpgrader:  c.Extensions.WebSocketUpgrader,
		sseProvider:        c.Extensions.SSEProvider,
		metricsRegistry:    registry,
		metricsServer:      metricsServer,
		validator:          c.Validator,
		errorHandler:       c.ErrorHandler,
		logger:             logger,
		preStartupHooks:    c.Lifecycle.PreStartupHooks,
		startupHooks:       c.Lifecycle.StartupHooks,
		postStartupHooks:   c.Lifecycle.PostStartupHooks,
		preShutdownHooks:   c.Lifecycle.PreShutdownHooks,
		shutdownHooks:      c.Lifecycle.ShutdownHooks,
		postShutdownHooks:  c.Lifecycle.PostShutdownHooks,
		baseCtx:            baseCtx,
		cancelBaseCtx:      cancelBaseCtx,
		lifecycleCtx:       lifecycleCtx,
		cancelLifecycle:    cancelLifecycle,
		shutdownDone:       make(chan struct{}),
	}

	s.refreshAltSvcHeader(resolvedTLSAddr(c))

	setupMiddleware(s, c, registry)
	setupServerHandlers(s)
	registerMetricsEndpoint(s, c, registry)

	// Finalize router to register catch-all handler with middleware
	if r, ok := routerImpl.(interface{ finalize() }); ok {
		r.finalize()
	}

	return s
}

// ensureHTTPListener returns the HTTP listener, creating one from the
// configured address when none was provided. created reports whether this call
// bound a new listener.
func (s *Server) ensureHTTPListener() (net.Listener, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.listener != nil {
		return s.listener, false, nil
	}
	if s.server == nil {
		return nil, false, errors.New("HTTP server not configured")
	}

	ln, err := net.Listen("tcp", s.server.Addr)
	if err != nil {
		return nil, false, err
	}
	s.listener = ln
	return ln, true, nil
}

// ListenAndServe starts the HTTP server and begins accepting connections.
// It creates a listener if one is not already configured and serves HTTP
// traffic on the configured address. If the server is not configured,
// this method logs a debug message and returns nil without error.
//
// This is a low-level helper: it does not run lifecycle hooks, start the
// metrics server, or start HTTP/3 or WebTransport. Use [Server.Start] for the
// full lifecycle.
//
// This method blocks until the server encounters an error or is shut down.
// Returns any error encountered while starting or running the server.
func (s *Server) ListenAndServe() error {
	s.mu.RLock()
	server := s.server
	s.mu.RUnlock()

	if server == nil {
		s.logger.Debug("HTTP server not configured, skipping")
		return nil
	}

	ln, _, err := s.ensureHTTPListener()
	if err != nil {
		s.logger.Error("Failed to create HTTP listener", "error", err)
		return err
	}

	s.logger.Info("Starting HTTP server", "addr", fmtHTTPAddr(ln.Addr().String()))

	return server.Serve(ln)
}

// Start begins serving all configured traffic concurrently: HTTP, HTTPS,
// metrics, HTTP/3, and WebTransport.
//
// If Extensions.AutocertManager is configured, Start manages certificates
// automatically and serves ACME challenges on the configured HTTP address.
// Otherwise HTTPS starts when certificates are loaded in TLS.Server or when
// TLS.CertFile and TLS.KeyFile are configured. Set HTTP.Enabled or TLS.Enabled
// to false to disable a server explicitly.
//
// Pre-startup and startup hooks run before any listener accepts traffic, and
// post-startup hooks run after the listeners are active. If any server
// encounters an unexpected error (i.e. not ErrServerClosed), Start stops every
// other server, waits for them, and returns the joined errors. Returns nil when
// all servers shut down cleanly.
//
// When ctx is canceled, Start requests a graceful Shutdown with the default
// shutdown timeout. It returns nil unless that shutdown fails. A Server can be
// started only once.
func (s *Server) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	if s.state != stateIdle {
		state := s.state
		s.mu.Unlock()
		return fmt.Errorf("server cannot start: %s", state)
	}
	s.state = stateStarting
	s.mu.Unlock()

	s.logger.Info("Starting server...")

	// Hooks see cancellation from both the caller's context and shutdown.
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	stopLifecycleWatch := context.AfterFunc(s.lifecycleCtx, cancelRun)
	defer stopLifecycleWatch()

	// Hooks run before any listener accepts traffic, so initialization is
	// complete before the first request is handled.
	if err := s.runPreStartupHooks(runCtx); err != nil {
		return s.failStartup(err)
	}
	if err := s.runStartupHooks(runCtx); err != nil {
		return s.failStartup(err)
	}

	// Shutdown may have been requested while the hooks were running. Let that
	// shutdown finish; it owns the teardown and hook execution.
	if s.shutdownRequested() {
		<-s.shutdownDone
		return s.shutdownErr
	}

	// Use the handler built by setupServerHandlers so the server-level
	// middleware and Pre middleware also apply when Start is the entry point.
	handler := s.Handler()

	autoTLS := s.autocertManager != nil

	// Determine if we should start HTTPS server. AutoTLS supplies certificates
	// at handshake time, so configured certificate files are not required.
	shouldStartTLS := s.tlsServer != nil &&
		(autoTLS ||
			s.tlsListener != nil ||
			(s.tlsServer.TLSConfig != nil &&
				(len(s.tlsServer.TLSConfig.Certificates) > 0 || s.tlsServer.TLSConfig.GetCertificate != nil)) ||
			(s.certFile != "" && s.keyFile != ""))

	var autoTLSState *autoTLSState
	if autoTLS {
		autoTLSState = s.configureAutoTLS()
	} else if shouldStartTLS {
		// Cert-file mode: the QUIC servers load the certificate files
		// themselves, so no autocert manager is passed.
		s.applyHTTP3TLSConfig(nil)
		if s.tlsServer.TLSConfig == nil {
			s.tlsServer.TLSConfig = newDefaultTLSConfig()
		}
		// s.tlsServer.Handler was already set by setupServerHandlers, including
		// the Alt-Svc wrapper. Do not replace it with the plain handler here.

		// Load cert/key if paths are specified
		if s.certFile != "" && s.keyFile != "" &&
			(len(s.tlsServer.TLSConfig.Certificates) == 0 && s.tlsServer.TLSConfig.GetCertificate == nil) {
			if err := s.loadTLSCertificate(s.certFile, s.keyFile); err != nil {
				s.logger.Error("Failed to load TLS certificate", "error", err)
				return s.failStartup(fmt.Errorf("failed to load certificate files: %w", err))
			}
		}
	}

	// Bind listeners before starting any goroutines. Configured listeners are
	// adopted; otherwise a listener is created for the configured address. This
	// makes bind failures fail fast and lets address accessors report the actual
	// bound addresses, including ephemeral ports.
	var httpListener, tlsListener net.Listener
	var createdHTTP, createdTLS, createdMetrics bool
	var createdListeners []net.Listener
	closeCreatedListeners := func() {
		for _, ln := range createdListeners {
			_ = ln.Close()
		}
		// Do not leave closed listeners behind as if they could be served.
		s.mu.Lock()
		if createdHTTP {
			s.listener = nil
		}
		if createdTLS {
			s.tlsListener = nil
		}
		if createdMetrics {
			s.metricsListener = nil
		}
		s.mu.Unlock()
	}

	if s.server != nil {
		ln, created, err := s.ensureHTTPListener()
		if err != nil {
			return s.failStartup(fmt.Errorf("failed to create HTTP listener: %w", err))
		}
		httpListener = ln
		if created {
			createdHTTP = true
			createdListeners = append(createdListeners, ln)
		}
	}

	if shouldStartTLS {
		ln, created, err := s.ensureTLSListener()
		if err != nil {
			closeCreatedListeners()
			return s.failStartup(fmt.Errorf("failed to create HTTPS listener: %w", err))
		}
		tlsListener = ln
		if created {
			createdTLS = true
			createdListeners = append(createdListeners, ln)
		}
		// Advertise the port the listener actually bound, not the configured
		// one, so an ephemeral or custom-listener port is not lost.
		s.refreshAltSvcHeader(ln.Addr().String())
	}

	if s.metricsServer != nil {
		ln, created, err := s.ensureMetricsListener()
		if err != nil {
			closeCreatedListeners()
			return s.failStartup(fmt.Errorf("failed to create metrics listener: %w", err))
		}
		if created {
			createdMetrics = true
			createdListeners = append(createdListeners, ln)
		}
	}

	// Shutdown may have started while the listeners were being bound.
	s.mu.Lock()
	if s.state != stateStarting {
		s.mu.Unlock()
		closeCreatedListeners()
		<-s.shutdownDone
		return s.shutdownErr
	}
	s.state = stateRunning
	s.mu.Unlock()

	var wg sync.WaitGroup

	// Calculate actual number of servers that will start for error channel capacity
	serverCount := 0
	if s.metricsServer != nil {
		serverCount++
	}
	if s.server != nil {
		serverCount++
	}
	if shouldStartTLS {
		serverCount++ // HTTPS server
	}
	if s.http3Server != nil && shouldStartTLS {
		serverCount++
	}
	if s.webTransportServer != nil && shouldStartTLS {
		serverCount++
	}

	errCh := make(chan error, serverCount)

	// Start metrics server if configured
	if s.metricsServer != nil {
		wg.Go(func() {
			if err := s.startMetricsServer(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("metrics server error: %w", err)
			}
		})
	}

	// Start HTTP server
	if s.server != nil {
		if autoTLS {
			acmeServer := s.newACMEServer()
			s.mu.Lock()
			s.acmeServer = acmeServer
			s.mu.Unlock()

			wg.Go(func() {
				s.logger.Info("Starting HTTP server for ACME challenges and redirects",
					"addr", fmtHTTPAddr(httpListener.Addr().String()))
				if err := acmeServer.Serve(httpListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
					errCh <- fmt.Errorf("ACME HTTP server error: %w", err)
				}
			})
		} else {
			// Use redirect handler if configured and TLS is enabled
			httpHandler := handler
			redirect := s.redirectHTTP && shouldStartTLS
			if redirect {
				httpHandler = s.createHTTPSRedirectHandler()
			}
			s.mu.Lock()
			s.server.Handler = httpHandler
			s.mu.Unlock()
			if redirect {
				s.logger.Info("HTTP to HTTPS redirect enabled", "https_addr", fmtHTTPSAddr(tlsListener.Addr().String()))
			}
			wg.Go(func() {
				s.logger.Info("Starting HTTP server...", "addr", fmtHTTPAddr(httpListener.Addr().String()))
				if err := s.server.Serve(httpListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
					errCh <- fmt.Errorf("HTTP server error: %w", err)
				}
			})
		}
	}

	// Start HTTPS server
	if shouldStartTLS {
		wg.Go(func() {
			s.logger.Info("Starting HTTPS server...",
				"addr", fmtHTTPSAddr(tlsListener.Addr().String()),
				"cert_file", s.certFile,
				"key_file", s.keyFile)
			// The listener is already a TLS listener.
			if err := s.tlsServer.Serve(tlsListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("HTTPS server error: %w", err)
			}
		})
	}

	// Warm up the certificate for QUIC servers after the HTTP server starts.
	if autoTLS && autoTLSState != nil && (s.http3Server != nil || s.webTransportServer != nil) {
		go s.warmUpAutoTLSCertificate(autoTLSState)
	}

	// Start HTTP/3 server if configured and we have TLS
	if s.http3Server != nil && shouldStartTLS {
		wg.Go(func() {
			if autoTLS {
				s.logger.Info("Waiting for AutoTLS certificate before starting HTTP/3...")
				select {
				case <-autoTLSState.certReady:
				case <-s.lifecycleCtx.Done():
					return
				}
				s.logger.Info("Starting HTTP/3 server with AutoTLS")
				if h3Autocert, ok := s.http3Server.(http3.ServerWithAutocert); ok {
					if err := h3Autocert.ListenAndServeTLSWithAutocert(autoTLSState.manager); err != nil && !errors.Is(err, http.ErrServerClosed) {
						errCh <- fmt.Errorf("HTTP/3 server error: %w", err)
					}
					return
				}
				// Servers without autocert support use the TLS config prepared
				// by configureAutoTLS, which fetches certificates on handshake.
				if err := s.http3Server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					errCh <- fmt.Errorf("HTTP/3 server error: %w", err)
				}
				return
			}

			if s.certFile != "" && s.keyFile != "" {
				s.logger.Info("Starting HTTP/3 server...",
					"cert_file", s.certFile,
					"key_file", s.keyFile)
				// Pass the certificate files: quic-go's ListenAndServeTLS loads
				// them itself and ignores the TLS config's Certificates.
				if err := s.http3Server.ListenAndServeTLS(s.certFile, s.keyFile); err != nil && !errors.Is(err, http.ErrServerClosed) {
					errCh <- fmt.Errorf("HTTP/3 server error: %w", err)
				}
				return
			}

			// No certificate files: the server's own TLS config must provide
			// the certificate, for example from a secret manager.
			s.logger.Info("Starting HTTP/3 server with its TLS config...")
			if err := s.http3Server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("HTTP/3 server error: %w", err)
			}
		})
	}

	// Start WebTransport server if configured and we have TLS
	if s.webTransportServer != nil && shouldStartTLS {
		wg.Go(func() {
			if autoTLS {
				s.logger.Info("Waiting for AutoTLS certificate before starting WebTransport...")
				select {
				case <-autoTLSState.certReady:
				case <-s.lifecycleCtx.Done():
					return
				}
				s.logger.Info("Starting WebTransport server with AutoTLS")
				if wtAutocert, ok := s.webTransportServer.(webtransport.ServerWithAutocert); ok {
					if err := wtAutocert.ListenAndServeTLSWithAutocert(autoTLSState.manager); err != nil && !errors.Is(err, http.ErrServerClosed) {
						errCh <- fmt.Errorf("WebTransport server error: %w", err)
					}
					return
				}
				if err := s.webTransportServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					errCh <- fmt.Errorf("WebTransport server error: %w", err)
				}
				return
			}

			if s.certFile != "" && s.keyFile != "" {
				s.logger.Info("Starting WebTransport server...",
					"cert_file", s.certFile,
					"key_file", s.keyFile)
				if err := s.webTransportServer.ListenAndServeTLS(s.certFile, s.keyFile); err != nil && !errors.Is(err, http.ErrServerClosed) {
					errCh <- fmt.Errorf("WebTransport server error: %w", err)
				}
				return
			}

			// No certificate files: the server's own TLS config must provide
			// the certificate, for example from a secret manager.
			s.logger.Info("Starting WebTransport server with its TLS config...")
			if err := s.webTransportServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("WebTransport server error: %w", err)
			}
		})
	}

	// Guard against hanging if no servers were started.
	started := 0
	if s.metricsServer != nil {
		started++
	}
	if s.server != nil {
		started++
	}
	if shouldStartTLS {
		started++
	}
	if started == 0 {
		s.logger.Warn("No servers configured, Start returning after hooks")
	}

	// Shut down gracefully when the caller cancels ctx.
	var watchDone chan struct{}
	var ctxShutdownErr chan error
	if started > 0 {
		watchDone = make(chan struct{})
		ctxShutdownErr = make(chan error, 1)
		go func() {
			select {
			case <-ctx.Done():
				s.logger.Info("Start context done, shutting down server...")
				shutdownCtx, cancel := context.WithTimeout(context.Background(), defaultShutdownTimeout)
				defer cancel()
				ctxShutdownErr <- s.Shutdown(shutdownCtx)
			case <-watchDone:
			}
		}()
		defer close(watchDone)
	}

	// Run post-startup hooks after listeners are active. Errors are logged but
	// do not stop the server.
	if !s.shutdownRequested() {
		if err := s.runPostStartupHooks(runCtx); err != nil {
			s.logger.Error("Post-startup hook failed", "error", err)
		}
	}

	// Close errCh when all tracked serve goroutines complete.
	go func() {
		wg.Wait()
		close(errCh)
	}()

	firstErr := <-errCh
	if firstErr == nil {
		// All servers stopped without an unexpected error: graceful shutdown.
		if ctx.Err() != nil && ctxShutdownErr != nil {
			return <-ctxShutdownErr
		}
		return nil
	}

	// A server failed. Stop every other server, wait for them, and report the
	// joined errors.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), defaultShutdownTimeout)
	shutdownErr := s.Shutdown(shutdownCtx)
	cancel()

	errs := []error{firstErr}
	if shutdownErr != nil {
		errs = append(errs, shutdownErr)
	}
	for err := range errCh {
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// failStartup tears down a partially started server after a startup failure.
// When shutdown was requested while startup was in progress, that shutdown
// takes precedence and its result is returned instead of the startup error.
func (s *Server) failStartup(startErr error) error {
	if s.shutdownRequested() {
		<-s.shutdownDone
		return s.shutdownErr
	}

	s.logger.Error("Startup failed, shutting down", "error", startErr)

	ctx, cancel := context.WithTimeout(context.Background(), defaultShutdownTimeout)
	defer cancel()

	shutdownErr := s.Shutdown(ctx)
	return errors.Join(startErr, shutdownErr)
}

// shutdownRequested reports whether shutdown has started or completed.
func (s *Server) shutdownRequested() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state == stateShuttingDown || s.state == stateStopped
}

// ListenerAddr returns the actual network address the HTTP listener is bound
// to, or nil if no listener has been created yet. The returned address includes
// both host and port (e.g., "127.0.0.1:8080"), and reflects the real port when
// an ephemeral port was configured.
//
// This method is thread-safe and can be called concurrently.
func (s *Server) ListenerAddr() net.Addr {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

// Logger returns the structured logger instance used by the server.
// This logger is used for recording HTTP requests, errors, server lifecycle events,
// and can be used by application code for consistent logging. It is the same
// logger stored in every request context, so handlers can retrieve it with
// log.FromContext(r.Context()).
func (s *Server) Logger() *slog.Logger {
	return s.logger
}

// Validator returns the configured struct validator (if any).
// Returns nil if no custom validator has been configured - in this case,
// the default built-in validator (zh.V) should be used.
func (s *Server) Validator() Validator {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.validator
}

// Shutdown gracefully shuts down all servers without interrupting active
// connections. It waits for active requests to finish or for ctx to be
// cancelled; when ctx is cancelled the servers are forcefully closed. Request
// contexts are cancelled only after the servers finish draining, so a graceful
// shutdown does not cancel in-flight handlers.
//
// Shutdown is idempotent: the first call performs the shutdown, and later calls
// wait for it to complete and return the same result.
//
// Parameters:
//   - ctx: Context that controls the shutdown timeout.
//
// The shutdown process runs concurrently for all servers. Hooks run as follows:
//   - Pre-shutdown hooks run sequentially before server shutdown begins
//   - Shutdown hooks run concurrently with server shutdown
//   - Post-shutdown hooks run sequentially after all servers are shut down
//
// Returns the first error encountered during shutdown, or nil if successful.
func (s *Server) Shutdown(ctx context.Context) error {
	s.shutdownOnce.Do(func() {
		s.shutdownErr = s.shutdown(ctx)
		close(s.shutdownDone)
	})

	select {
	case <-s.shutdownDone:
		return s.shutdownErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// shutdown performs the shutdown path exactly once.
func (s *Server) shutdown(ctx context.Context) error {
	s.logger.Info("Shutting down server...")

	s.mu.Lock()
	s.state = stateShuttingDown
	s.mu.Unlock()

	// Signal startup hooks to stop. Request contexts use baseCtx, which is
	// cancelled only after the servers finish draining.
	if s.cancelLifecycle != nil {
		s.cancelLifecycle()
	}

	// Execute pre-shutdown hooks sequentially. Cancellation skips the remaining
	// hooks and forces the servers closed, but does not skip the shutdown.
	forceClose := false
	if err := s.runPreShutdownHooks(ctx); err != nil {
		s.logger.Error("Pre-shutdown hook error", "error", err)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			forceClose = true
		}
	}

	// Start shutdown hooks concurrently and wait for them.
	hookWg, hookErrCh := s.startShutdownHooks(ctx)

	var wg sync.WaitGroup
	errCh := make(chan error, 5) // server, tlsServer, webTransport, http3, metrics

	shutdownHTTP := func(name string, srv *http.Server) {
		wg.Go(func() {
			s.logger.Info("Shutting down " + name)

			var err error
			if forceClose {
				err = srv.Close()
			} else {
				err = srv.Shutdown(ctx)
				if err != nil && ctx.Err() != nil {
					// Graceful shutdown could not finish; force close so the
					// server stops accepting and active connections end.
					_ = srv.Close()
				}
			}

			if err != nil {
				s.logger.Error("Error shutting down "+name, "error", err)
				errCh <- err
			} else {
				s.logger.Info(name + " shutdown complete")
			}
		})
	}

	if s.server != nil {
		shutdownHTTP("HTTP server", s.server)
	}

	if s.tlsServer != nil {
		shutdownHTTP("HTTPS server", s.tlsServer)
	}

	if s.metricsServer != nil {
		shutdownHTTP("metrics server", s.metricsServer)
	}

	if s.acmeServer != nil {
		shutdownHTTP("ACME HTTP server", s.acmeServer)
	}

	// Shutdown WebTransport and HTTP/3 concurrently.
	if s.webTransportServer != nil {
		wg.Go(func() {
			s.logger.Info("Shutting down WebTransport server")

			var err error
			if forceClose {
				err = s.webTransportServer.Close()
			} else if graceful, ok := s.webTransportServer.(webtransport.ServerWithShutdown); ok {
				err = graceful.Shutdown(ctx)
				if err != nil && ctx.Err() != nil {
					_ = s.webTransportServer.Close()
				}
			} else {
				err = s.webTransportServer.Close()
			}

			if err != nil {
				s.logger.Error("Error shutting down WebTransport server", "error", err)
				errCh <- err
			} else {
				s.logger.Info("WebTransport server shutdown complete")
			}
		})
	}

	if s.http3Server != nil {
		wg.Go(func() {
			s.logger.Info("Shutting down HTTP/3 server")

			var err error
			if forceClose {
				err = s.http3Server.Close()
			} else {
				err = s.http3Server.Shutdown(ctx)
				if err != nil && ctx.Err() != nil {
					_ = s.http3Server.Close()
				}
			}

			if err != nil {
				s.logger.Error("Error shutting down HTTP/3 server", "error", err)
				errCh <- err
			} else {
				s.logger.Info("HTTP/3 server shutdown complete")
			}
		})
	}

	wg.Wait()
	close(errCh)

	// Collect errors from servers and return the first one.
	var firstErr error
	for err := range errCh {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil && ctx.Err() != nil {
		firstErr = ctx.Err()
	}

	// The servers have drained (or were force closed); cancel request contexts
	// now, not before, so graceful shutdown does not interrupt active request.
	if s.cancelBaseCtx != nil {
		s.cancelBaseCtx()
	}

	// Wait for shutdown hooks to complete.
	hookWg.Wait()
	close(hookErrCh)

	// Drain hook errors (log them but don't fail shutdown).
	for err := range hookErrCh {
		if err != nil {
			s.logger.Error("Shutdown hook error", "error", err)
		}
	}

	// Execute post-shutdown hooks sequentially.
	if err := s.runPostShutdownHooks(ctx); err != nil {
		s.logger.Error("Post-shutdown hook error", "error", err)
	}

	s.mu.Lock()
	s.state = stateStopped
	s.mu.Unlock()

	s.logger.Info("Server shutdown complete")
	return firstErr
}

// Close immediately closes all server listeners, terminating any active connections.
// Unlike Shutdown, this method does not wait for connections to finish gracefully.
// It closes both HTTP and HTTPS listeners concurrently.
//
// This method is thread-safe and can be called multiple times safely.
// Returns the last error encountered while closing listeners, or nil if successful.
func (s *Server) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.logger.Debug("Closing server listeners...")
	var lastErr error

	// Close HTTP server directly - works for both ListenAndServe() and Start()
	if s.server != nil {
		s.logger.Debug("Closing HTTP server")
		if err := s.server.Close(); err != nil {
			s.logger.Error("Error closing HTTP server", "error", err)
			lastErr = err
		}
	}

	// Close HTTPS server directly - works for both ListenAndServe() and Start()
	if s.tlsServer != nil {
		s.logger.Debug("Closing HTTPS server")
		if err := s.tlsServer.Close(); err != nil {
			s.logger.Error("Error closing HTTPS server", "error", err)
			lastErr = err
		}
	}

	if s.http3Server != nil {
		s.logger.Debug("Closing HTTP/3 server")
		if err := s.http3Server.Close(); err != nil {
			s.logger.Error("Error closing HTTP/3 server", "error", err)
			lastErr = err
		}
	}

	if s.webTransportServer != nil {
		s.logger.Debug("Closing WebTransport server")
		if err := s.webTransportServer.Close(); err != nil {
			s.logger.Error("Error closing WebTransport server", "error", err)
			lastErr = err
		}
	}

	// Close metrics server directly - works for both ListenAndServe() and Start()
	if s.metricsServer != nil {
		s.logger.Debug("Closing metrics server")
		if err := s.metricsServer.Close(); err != nil {
			s.logger.Error("Error closing metrics server", "error", err)
			lastErr = err
		}
	}

	if s.acmeServer != nil {
		s.logger.Debug("Closing ACME HTTP server")
		if err := s.acmeServer.Close(); err != nil {
			s.logger.Error("Error closing ACME HTTP server", "error", err)
			lastErr = err
		}
	}

	// Close terminates active connections; cancel the request and lifecycle
	// contexts so in-flight handlers and startup hooks observe the shutdown.
	if s.cancelLifecycle != nil {
		s.cancelLifecycle()
	}
	if s.cancelBaseCtx != nil {
		s.cancelBaseCtx()
	}

	if lastErr == nil {
		s.logger.Debug("All listeners closed successfully")
	}

	return lastErr
}

// mergeConfig merges user config with defaults.
func mergeConfig(cfg ...Config) Config {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("zerohttp.New", cfg); ok {
		validateServerConfig(user)
		c = user.withDefaults()
	}
	applyServerAddresses(&c)
	return c
}

// validateServerConfig rejects contradictory server settings.
func validateServerConfig(c Config) {
	if c.HTTP.Enabled != nil && !*c.HTTP.Enabled {
		if c.HTTP.Server != nil {
			panic("zerohttp: HTTP.Enabled is false but HTTP.Server is set")
		}
		if c.HTTP.Listener != nil {
			panic("zerohttp: HTTP.Enabled is false but HTTP.Listener is set")
		}
	}
	if c.HTTP.Server != nil && c.HTTP.Server.Addr != "" &&
		c.HTTP.Addr != "" && c.HTTP.Addr != c.HTTP.Server.Addr {
		panic(fmt.Sprintf("zerohttp: HTTP.Addr %q conflicts with HTTP.Server.Addr %q",
			c.HTTP.Addr, c.HTTP.Server.Addr))
	}
	if c.TLS.Server != nil && c.TLS.Server.Addr != "" &&
		c.TLS.Addr != "" && c.TLS.Addr != c.TLS.Server.Addr {
		panic(fmt.Sprintf("zerohttp: TLS.Addr %q conflicts with TLS.Server.Addr %q",
			c.TLS.Addr, c.TLS.Server.Addr))
	}

	if c.TLS.Enabled == nil {
		return
	}
	if !*c.TLS.Enabled {
		switch {
		case c.TLS.Server != nil:
			panic("zerohttp: TLS.Enabled is false but TLS.Server is set")
		case c.TLS.Listener != nil:
			panic("zerohttp: TLS.Enabled is false but TLS.Listener is set")
		case c.Extensions.AutocertManager != nil:
			panic("zerohttp: TLS.Enabled is false but Extensions.AutocertManager is set")
		case c.Extensions.HTTP3Server != nil:
			panic("zerohttp: TLS.Enabled is false but Extensions.HTTP3Server is set")
		case c.Extensions.WebTransportServer != nil:
			panic("zerohttp: TLS.Enabled is false but Extensions.WebTransportServer is set")
		}
		return
	}
	if !hasTLSCertificateSource(c) {
		panic("zerohttp: TLS.Enabled is true but no certificate source is configured; " +
			"set TLS.CertFile and TLS.KeyFile, configure TLS.Server with certificates, " +
			"or set Extensions.AutocertManager")
	}
}

// applyServerAddresses fills an empty custom server address from the
// corresponding Addr field. An explicit, differing Server.Addr is rejected by
// validateServerConfig, so the selected address is never silently ignored.
func applyServerAddresses(c *Config) {
	if c.HTTP.Server != nil && c.HTTP.Server.Addr == "" {
		c.HTTP.Server.Addr = c.HTTP.Addr
	}
	if c.TLS.Server != nil && c.TLS.Server.Addr == "" && resolveTLSEnabled(*c) {
		c.TLS.Server.Addr = c.TLS.Addr
	}
}

// resolvedTLSAddr returns the address the HTTPS server binds or reports.
func resolvedTLSAddr(c Config) string {
	if c.TLS.Server != nil && c.TLS.Server.Addr != "" {
		return c.TLS.Server.Addr
	}
	return c.TLS.Addr
}

// hasTLSCertificateSource reports whether TLS has a way to obtain a
// certificate. A TLS listener provides its own TLS configuration.
func hasTLSCertificateSource(c Config) bool {
	if c.Extensions.AutocertManager != nil {
		return true
	}
	if c.TLS.CertFile != "" && c.TLS.KeyFile != "" {
		return true
	}
	if c.TLS.Listener != nil {
		return true
	}
	if c.TLS.Server != nil && c.TLS.Server.TLSConfig != nil {
		if len(c.TLS.Server.TLSConfig.Certificates) > 0 ||
			c.TLS.Server.TLSConfig.GetCertificate != nil {
			return true
		}
	}
	return c.Extensions.HTTP3Server != nil || c.Extensions.WebTransportServer != nil
}

// resolveHTTPEnabled reports whether the plain HTTP server should run.
func resolveHTTPEnabled(c Config) bool {
	return zconfig.OrDefault(c.HTTP.Enabled, true)
}

// resolveTLSEnabled reports whether HTTPS should run. A nil Enabled value
// keeps the historical auto-detection behavior.
func resolveTLSEnabled(c Config) bool {
	if c.TLS.Enabled != nil {
		return *c.TLS.Enabled
	}
	return needsTLSServer(c) || c.TLS.Server != nil
}

// createLogger creates a logger instance from config or returns slog.Default.
func createLogger(c Config) *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.Default()
}

// createHTTPServer creates the HTTP server from config.
func createHTTPServer(c Config, logger *slog.Logger) *http.Server {
	if !resolveHTTPEnabled(c) {
		return nil
	}
	if c.HTTP.Server != nil {
		if c.HTTP.Server.ErrorLog == nil {
			c.HTTP.Server.ErrorLog = log.StdLogger(logger)
		}
		return c.HTTP.Server
	}
	srv := DefaultHTTPServer()
	srv.Addr = c.HTTP.Addr
	srv.ErrorLog = log.StdLogger(logger)
	return srv
}

// createTLSServer creates the TLS server from config if TLS is configured.
func createTLSServer(c Config, logger *slog.Logger) *http.Server {
	if !resolveTLSEnabled(c) {
		return nil
	}
	if c.TLS.Server != nil {
		if c.TLS.Server.ErrorLog == nil {
			c.TLS.Server.ErrorLog = log.StdLogger(logger)
		}
		applyTLSConfig(c.TLS, c.TLS.Server)
		return c.TLS.Server
	}
	if !needsTLSServer(c) {
		return nil
	}
	srv := DefaultTLSServer()
	srv.Addr = c.TLS.Addr
	srv.ErrorLog = log.StdLogger(logger)
	applyTLSConfig(c.TLS, srv)
	return srv
}

// applyTLSConfig applies the TLS settings from cfg to srv's tls.Config.
// Fields left unset (zero) keep whatever srv already has.
func applyTLSConfig(cfg TLSConfig, srv *http.Server) {
	if srv.TLSConfig == nil {
		if cfg.MinVersion == 0 && cfg.MaxVersion == 0 && cfg.CipherSuites == nil &&
			cfg.CurvePreferences == nil && !cfg.SessionTicketsDisabled && cfg.NextProtos == nil &&
			cfg.ClientAuth == tls.NoClientCert && cfg.ClientCAs == nil {
			return
		}
		// Keep the framework defaults when only some fields are configured.
		srv.TLSConfig = newDefaultTLSConfig()
	}
	applyTLSOptions(&cfg, srv.TLSConfig)
}

// applyTLSOptions copies the configured TLS options to tc. It takes no
// ownership of fields cfg leaves unset, so callers that build a config with
// protocol-specific defaults (such as the h3 NextProtos of the HTTP/3 and
// WebTransport servers) keep them.
func applyTLSOptions(cfg *TLSConfig, tc *tls.Config) {
	if cfg.MinVersion != 0 {
		tc.MinVersion = cfg.MinVersion
	}
	if cfg.MaxVersion != 0 {
		tc.MaxVersion = cfg.MaxVersion
	}
	if cfg.CipherSuites != nil {
		tc.CipherSuites = cfg.CipherSuites
	}
	if cfg.CurvePreferences != nil {
		tc.CurvePreferences = cfg.CurvePreferences
	}
	if cfg.SessionTicketsDisabled {
		tc.SessionTicketsDisabled = true
	}
	if cfg.NextProtos != nil {
		tc.NextProtos = cfg.NextProtos
	}
	if cfg.ClientAuth != tls.NoClientCert {
		tc.ClientAuth = cfg.ClientAuth
	}
	if cfg.ClientCAs != nil {
		tc.ClientCAs = cfg.ClientCAs
	}
}

// needsTLSServer returns true if the config requires a TLS server to be created.
func needsTLSServer(c Config) bool {
	return c.TLS.CertFile != "" ||
		c.TLS.KeyFile != "" ||
		c.Extensions.AutocertManager != nil ||
		c.TLS.Listener != nil ||
		c.Extensions.HTTP3Server != nil ||
		c.Extensions.WebTransportServer != nil
}

// applyQUICTLSConfig copies the TLSConfig options to an HTTP/3 or WebTransport
// server's tls.Config, creating one when the server has none yet. Without it,
// MinVersion, CurvePreferences, SessionTicketsDisabled and the other TLS
// options would only apply to the HTTPS server, not to HTTP/3.
//
// The ALPN protocols are left alone: QUIC servers advertise "h3", which the
// HTTPS server's NextProtos must not override.
//
// A config is created when the server has none, so the TLS options apply in
// cert-file mode too: the adapter is then responsible for loading the
// certificate into that config (or for using the certificate files it is
// given). In AutoTLS mode the created config carries the manager's
// GetCertificate hook, otherwise the servers would have no certificate source.
//
// In AutoTLS mode the GetCertificate hook is also installed on an existing
// config: adapters such as http3.NewWithAutocert create the config with the
// raw manager's hook before zerohttp sees it, which would bypass the
// ECDSA-only normalization and let HTTP/3 clients trigger RSA issuance.
// Without a manager the hook is left alone; setting it to a nil manager's
// method would panic.
func applyQUICTLSConfig(cfg TLSConfig, srv autocert.TLSConfigServer, manager autocert.Manager) {
	// The HTTPS ALPN protocols must not leak into the QUIC server, which
	// negotiates "h3" itself.
	quicCfg := cfg
	quicCfg.NextProtos = nil

	tc := srv.GetTLSConfig()
	if tc == nil {
		// Build the config completely before publishing it, so a server that
		// starts using the returned pointer never sees a half-configured
		// tls.Config.
		tc = &tls.Config{
			MinVersion: tls.VersionTLS13,
			NextProtos: []string{"h3"},
		}
		applyTLSOptions(&quicCfg, tc)
		if manager != nil {
			tc.GetCertificate = manager.GetCertificate
		}
		srv.SetTLSConfig(tc)
		return
	}
	if manager != nil {
		tc.GetCertificate = manager.GetCertificate
	}
	applyTLSOptions(&quicCfg, tc)
}

// createMetricsRegistry creates metrics registry if enabled.
// Metrics are only enabled when explicitly set to true (not nil).
func createMetricsRegistry(c Config) metrics.Registry {
	if c.Metrics.Enabled == nil || !*c.Metrics.Enabled {
		return nil
	}
	if c.Metrics.Registry != nil {
		return c.Metrics.Registry
	}
	return metrics.NewRegistry()
}

// createMetricsServer creates a separate metrics server if ServerAddr indicates a separate server.
// Returns nil if ServerAddr is empty (metrics on main server) or metrics disabled.
func createMetricsServer(c Config, registry metrics.Registry, logger *slog.Logger) *http.Server {
	if registry == nil {
		return nil
	}
	serverAddr := zconfig.OrDefault(c.Metrics.ServerAddr, "localhost:9090")
	if serverAddr == "" {
		return nil // Metrics on main server, not a separate server
	}

	metricsHandler := metrics.Handler(registry)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only serve metrics on the configured endpoint
		if r.URL.Path != c.Metrics.Endpoint {
			http.NotFound(w, r)
			return
		}
		metricsHandler.ServeHTTP(w, r)
	})

	return &http.Server{
		Addr:              serverAddr,
		ReadTimeout:       DefaultReadTimeout,
		ReadHeaderTimeout: DefaultReadHeaderTimeout,
		WriteTimeout:      DefaultWriteTimeout,
		IdleTimeout:       DefaultIdleTimeout,
		Handler:           handler,
		ErrorLog:          log.StdLogger(logger),
	}
}

// setupMiddleware builds the server-level default middleware chain.
func setupMiddleware(s *Server, c Config, registry metrics.Registry) {
	var middlewares []MiddlewareFunc

	// The first entry is the outermost. Metrics stays outermost so it can
	// capture status codes written by all other middleware.
	if registry != nil {
		metricsCfg := c.Metrics
		if metricsCfg.RoutePattern == nil {
			// Label requests by their registered route pattern so dynamic
			// paths (e.g. /users/42) do not create high-cardinality labels.
			metricsCfg.RoutePattern = s.RoutePattern
		}
		// When the endpoint is served on the main server, do not measure
		// requests to it. IncludedPaths takes precedence when configured.
		if len(metricsCfg.IncludedPaths) == 0 &&
			len(metricsCfg.ExcludedPaths) == 0 &&
			zconfig.OrDefault(c.Metrics.ServerAddr, "") == "" {
			metricsCfg.ExcludedPaths = []string{metricsCfg.Endpoint}
		}
		metricsCfg.Registry = registry
		middlewares = append(middlewares, metrics.NewMiddleware(metricsCfg))
	}

	// Tracing is opt-in through Config.Tracer. Installing it here, instead
	// of requiring a manual app.Use(tracer.New(...)), makes the configured
	// tracer authoritative and keeps it in the built-in chain. It sits inside
	// metrics, which stays outermost to measure every response.
	if c.Tracer.TracerField != nil {
		middlewares = append(middlewares, tracer.New(c.Tracer))
	}

	if !c.DisableBuiltinMiddlewares {
		middlewares = append(middlewares, BuiltinMiddlewares(c)...)
	}

	s.mu.Lock()
	s.defaultMiddleware = middlewares
	s.mu.Unlock()

	s.syncDefaultChain()
}

// syncDefaultChain updates the router's introspection chain so it mirrors the
// middleware applied around the router.
func (s *Server) syncDefaultChain() {
	s.mu.RLock()
	chain := make([]MiddlewareFunc, 0, len(s.defaultMiddleware)+len(s.preMiddleware))
	chain = append(chain, s.defaultMiddleware...)
	chain = append(chain, s.preMiddleware...)
	s.mu.RUnlock()

	if r, ok := s.serverRouter.(interface {
		setDefaultMiddleware([]MiddlewareFunc)
	}); ok {
		r.setDefaultMiddleware(chain)
	}
}

// setupServerHandlers sets the router and base context on server instances.
func setupServerHandlers(s *Server) {
	handler := s.buildHandler()

	s.mu.Lock()
	s.handler = handler
	s.mu.Unlock()

	if s.server != nil {
		s.server.Handler = handler
		s.server.BaseContext = func(net.Listener) context.Context {
			return s.baseCtx
		}
	}

	if s.tlsServer != nil {
		tlsHandler := handler
		if zconfig.OrDefault(s.altSvc.Enabled, true) {
			tlsHandler = s.withAltSvc(handler)
		}
		s.tlsServer.Handler = tlsHandler
		s.tlsServer.BaseContext = func(net.Listener) context.Context {
			return s.baseCtx
		}
	}
}

// buildHandler composes the server-level middleware chain around the router.
// Built-in and optional middleware are outermost so they also run for
// pre-router errors and 404 responses. Pre middleware runs inside them but
// still before routing.
func (s *Server) buildHandler() http.Handler {
	s.mu.RLock()
	defaults := s.defaultMiddleware
	preRouting := s.preMiddleware
	s.mu.RUnlock()

	// Install the configured validator and error handler in each request
	// context so BindAndValidate, OpenAPI typed handlers, and HandlerFunc use
	// the server's configuration.
	router := s.serverRouter
	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		v := s.validator
		eh := s.errorHandler
		s.mu.RUnlock()
		if v != nil {
			r = r.WithContext(context.WithValue(r.Context(), validatorContextKey{}, v))
		}
		if eh != nil {
			r = r.WithContext(withErrorHandler(r.Context(), eh))
		}
		router.ServeHTTP(w, r)
	}))

	all := make([]MiddlewareFunc, 0, len(defaults)+len(preRouting))
	all = append(all, defaults...)
	all = append(all, preRouting...)
	handler = applyServerMiddleware(handler, all)

	// Make the server logger available to every middleware and handler,
	// including server-level middleware that runs before routing.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(log.WithLogger(r.Context(), s.logger))
		handler.ServeHTTP(w, r)
	})
}

// Pre appends middleware that runs before routing. Pre middleware wraps the
// router, so it runs on every request, including unmatched paths and
// pre-router errors, and can rewrite the request path before the router
// selects a route. It must be called before the server starts.
//
// Pre middleware is included in RouteMiddleware introspection, so OpenAPI
// security inference can see authentication middleware added here.
//
// Middleware runs in the order it is added, so the first call is the
// outermost.
func (s *Server) Pre(mw ...MiddlewareFunc) {
	if len(mw) == 0 {
		return
	}

	s.mu.Lock()
	if s.state != stateIdle {
		s.mu.Unlock()
		panic("zerohttp: Pre must be called before the server starts")
	}
	s.preMiddleware = append(s.preMiddleware, mw...)
	s.mu.Unlock()

	setupServerHandlers(s)
	s.syncDefaultChain()
}

// Handler returns the HTTP handler with the built-in middleware and Pre
// middleware applied. It is safe to use with HTTP/3, WebTransport,
// WebSocket, or any other integration that accepts an http.Handler.
func (s *Server) Handler() http.Handler {
	s.mu.RLock()
	handler := s.handler
	s.mu.RUnlock()
	if handler != nil {
		return handler
	}
	return s.buildHandler()
}

// ServeHTTP implements http.Handler. It applies Pre middleware before
// routing, so direct use of a Server as an http.Handler behaves the same as
// the server started by Start.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Handler().ServeHTTP(w, r)
}

// applyServerMiddleware wraps handler with middleware so the first entry is
// the outermost. The middleware runs before the router, which lets it rewrite
// the request path or reject a request before routing.
func applyServerMiddleware(handler http.Handler, mw []MiddlewareFunc) http.Handler {
	for _, m := range slices.Backward(mw) {
		handler = m(handler)
	}
	return handler
}

// registerMetricsEndpoint registers the metrics endpoint on the main router if needed.
func registerMetricsEndpoint(s *Server, c Config, registry metrics.Registry) {
	// Register on main server only if ServerAddr is explicitly set to empty string
	serverAddr := ""
	if c.Metrics.ServerAddr != nil {
		serverAddr = *c.Metrics.ServerAddr
	}
	if registry != nil && c.Metrics.ServerAddr != nil && serverAddr == "" {
		s.logger.Warn("Metrics endpoint registered on main server (set Metrics.ServerAddr to isolate)", "endpoint", c.Metrics.Endpoint)
		s.GET(c.Metrics.Endpoint, metrics.Handler(registry))
	}
}

func fmtHTTPAddr(addr string) string {
	return fmt.Sprintf("http://%s", addr)
}

func fmtHTTPSAddr(addr string) string {
	return fmt.Sprintf("https://%s", addr)
}
