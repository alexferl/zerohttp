package zerohttp

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/internal/problem"
	"github.com/alexferl/zerohttp/log"
	"github.com/alexferl/zerohttp/middleware/etag"
	"github.com/alexferl/zerohttp/validator"
)

var (
	// preEncodedNotFoundJSON is the pre-encoded 404 Not Found JSON response
	preEncodedNotFoundJSON []byte
	// preEncodedMethodNotAllowedJSON is the pre-encoded 405 Method Not Allowed JSON response
	preEncodedMethodNotAllowedJSON []byte
)

func init() {
	// Pre-encode JSON responses at init time to avoid repeated encoding overhead
	notFoundProblem := &ProblemDetail{
		Title:  "Not Found",
		Status: http.StatusNotFound,
		Detail: "Requested resource was not found",
	}
	preEncodedNotFoundJSON, _ = json.Marshal(notFoundProblem)

	methodNotAllowedProblem := &ProblemDetail{
		Title:  "Method Not Allowed",
		Status: http.StatusMethodNotAllowed,
		Detail: "HTTP method is not allowed",
	}
	preEncodedMethodNotAllowedJSON, _ = json.Marshal(methodNotAllowedProblem)
}

// HandlerFunc is a handler function that returns an error.
// It implements [http.Handler], allowing it to be used anywhere a standard
// HTTP handler is expected.
//
// Errors are automatically converted to appropriate HTTP responses:
//   - Validation errors return 422 Unprocessable Entity with field details
//   - Unknown fields return 422 Unprocessable Entity
//   - Binding errors return 400 Bad Request
//   - Request too large returns 413 Payload Too Large
//   - Errors implementing [ProblemDetailer] (including *ProblemDetail) return
//     their specified status code
//   - All other errors return 500 Internal Server Error
//
// Example:
//
//	app.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
//	    id := zh.Param(r, "id")
//	    user, err := db.GetUser(id)
//	    if err != nil {
//	        return err // Returns 500
//	    }
//	    if user == nil {
//	        return zh.NewProblemDetail(http.StatusNotFound, "User not found")
//	    }
//	    return zh.Render.JSON(w, http.StatusOK, user)
//	}))
type (
	HandlerFunc    func(w http.ResponseWriter, r *http.Request) error
	MiddlewareFunc func(http.Handler) http.Handler
)

// ServeHTTP implements http.Handler interface.
// It handles all errors directly; no panic propagation is used.
//
// HEAD responses rely on net/http discarding body writes, so handlers can use
// the same rendering path as GET. Because the framework no longer buffers the
// body or commits the status early, panics reach the recover middleware and
// produce a 500 when the response has not been committed.
func (h HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h(w, r); err != nil {
		// Handle all errors directly - no panic propagation
		handleHandlerError(w, err)
	}
}

// handleHandlerError handles all handler errors.
// Returns appropriate HTTP responses for different error types.
func handleHandlerError(w http.ResponseWriter, err error) {
	// Typed errors that carry their own Problem Details take precedence.
	// This covers *ProblemDetail returned directly, as well as custom error
	// types implementing ProblemDetailer.
	var pdErr ProblemDetailer
	if errors.As(err, &pdErr) {
		if pd := pdErr.ProblemDetail(); pd != nil && pd.Status >= 100 && pd.Status <= 599 {
			if pd.Status >= http.StatusInternalServerError {
				log.GetGlobalLogger().Error("Handler error", log.E(err))
			}
			if encErr := pd.Render(w); encErr != nil {
				log.GetGlobalLogger().Error("Failed to encode problem detail response", log.E(encErr))
			}
			return
		}
	}

	// Check for validation errors (422)
	if verr, ok := errors.AsType[validator.ValidationErrorer](err); ok {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
		w.WriteHeader(http.StatusUnprocessableEntity)
		response := map[string]any{
			"title":  "Unprocessable Entity",
			"status": http.StatusUnprocessableEntity,
			"detail": "Validation failed",
			"errors": verr.ValidationErrors(),
		}
		if encErr := json.NewEncoder(w).Encode(response); encErr != nil {
			log.GetGlobalLogger().Error("Failed to encode validation error response", log.E(encErr))
		}
		return
	}

	// Check for unknown field errors (422)
	if IsUnknownFieldError(err) {
		var ufe *validator.UnknownFieldError
		errors.As(err, &ufe)
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
		w.WriteHeader(http.StatusUnprocessableEntity)
		response := map[string]any{
			"title":  "Unprocessable Entity",
			"status": http.StatusUnprocessableEntity,
			"detail": "Validation failed",
			"errors": map[string][]string{ufe.Field: {"extra inputs are not permitted"}},
		}
		if encErr := json.NewEncoder(w).Encode(response); encErr != nil {
			log.GetGlobalLogger().Error("Failed to encode unknown field error response", log.E(encErr))
		}
		return
	}

	// Check for binding errors (400)
	if IsBindError(err) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
		w.WriteHeader(http.StatusBadRequest)
		detail := "Invalid request body"
		if be, ok := errors.AsType[*validator.BindError](err); ok {
			if syntaxErr, ok := errors.AsType[*json.SyntaxError](be.Unwrap()); ok {
				detail = syntaxErr.Error()
			}
		}
		response := map[string]any{
			"title":  "Bad Request",
			"status": http.StatusBadRequest,
			"detail": detail,
		}
		if encErr := json.NewEncoder(w).Encode(response); encErr != nil {
			log.GetGlobalLogger().Error("Failed to encode binding error response", log.E(encErr))
		}
		return
	}

	// Check for request body too large errors (413)
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		response := map[string]any{
			"title":  "Payload Too Large",
			"status": http.StatusRequestEntityTooLarge,
			"detail": "Request body exceeds maximum allowed size",
		}
		if encErr := json.NewEncoder(w).Encode(response); encErr != nil {
			log.GetGlobalLogger().Error("Failed to encode payload too large error response", log.E(encErr))
		}
		return
	}

	// For all other errors, return 500 Internal Server Error
	// Log the actual error for debugging
	log.GetGlobalLogger().Error("Handler error", log.E(err))

	w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
	w.WriteHeader(http.StatusInternalServerError)
	response := map[string]any{
		"title":  "Internal Server Error",
		"status": http.StatusInternalServerError,
		"detail": "An unexpected error occurred",
	}
	if encErr := json.NewEncoder(w).Encode(response); encErr != nil {
		log.GetGlobalLogger().Error("Failed to encode internal server error response", log.E(encErr))
	}
}

// Router interface defines the contract for HTTP routing operations.
// It provides methods for registering HTTP handlers for specific HTTP methods,
// applying middleware, creating route groups, and customizing error handlers.
type Router interface {
	// DELETE registers a handler for HTTP DELETE requests to the specified path.
	// Additional middleware can be provided that will be applied only to this route.
	DELETE(path string, h http.Handler, mw ...MiddlewareFunc)

	// GET registers a handler for HTTP GET requests to the specified path.
	// Additional middleware can be provided that will be applied only to this route.
	GET(path string, h http.Handler, mw ...MiddlewareFunc)

	// HEAD registers a handler for HTTP HEAD requests to the specified path.
	// Additional middleware can be provided that will be applied only to this route.
	HEAD(path string, h http.Handler, mw ...MiddlewareFunc)

	// OPTIONS registers a handler for HTTP OPTIONS requests to the specified path.
	// Additional middleware can be provided that will be applied only to this route.
	OPTIONS(path string, h http.Handler, mw ...MiddlewareFunc)

	// PATCH registers a handler for HTTP PATCH requests to the specified path.
	// Additional middleware can be provided that will be applied only to this route.
	PATCH(path string, h http.Handler, mw ...MiddlewareFunc)

	// POST registers a handler for HTTP POST requests to the specified path.
	// Additional middleware can be provided that will be applied only to this route.
	POST(path string, h http.Handler, mw ...MiddlewareFunc)

	// PUT registers a handler for HTTP PUT requests to the specified path.
	// Additional middleware can be provided that will be applied only to this route.
	PUT(path string, h http.Handler, mw ...MiddlewareFunc)

	// CONNECT registers a handler for HTTP CONNECT requests to the specified path.
	// Additional middleware can be provided that will be applied only to this route.
	// CONNECT is typically used for WebSocket and WebTransport upgrades.
	CONNECT(path string, h http.Handler, mw ...MiddlewareFunc)

	// Use adds middleware to the router's global middleware chain.
	// Middleware is applied to all routes registered after this call.
	Use(mw ...MiddlewareFunc)

	// Group creates a new router scope that inherits the current middleware chain.
	// This allows for organizing routes and applying middleware to specific groups.
	//
	// Group middleware also runs for CORS preflight requests (OPTIONS carrying
	// Origin and Access-Control-Request-Method) to routes in the group. Install
	// CORS before middleware that can reject the request, such as auth. Other
	// auto-generated OPTIONS/405 responses run only router-level middleware.
	Group(fn func(Router))

	// NotFound sets a custom handler for 404 Not Found responses.
	// If not set, a default handler that returns a problem detail response is used.
	NotFound(h http.Handler)

	// MethodNotAllowed sets a custom handler for 405 Method Not Allowed responses.
	// If not set, a default handler that returns a problem detail response is used.
	MethodNotAllowed(h http.Handler)

	// Files serves static files from embedded FS at the specified prefix.
	// The prefix is stripped from URLs before looking up files in the embedFS.
	// Files are served with file-based ETags and range support.
	//
	// Directory listings are disabled unless Config.StaticDirectoryListings
	// is enabled. A directory request without an index.html returns 404.
	Files(prefix string, embedFS embed.FS, dir string)

	// FilesDir serves static files from a directory at the specified prefix.
	// The prefix is stripped from URLs before looking up files in the directory.
	// Files are served with file-based ETags and range support.
	//
	// Directory listings are disabled unless Config.StaticDirectoryListings
	// is enabled. A directory request without an index.html returns 404.
	//
	// The directory is opened with os.Root, so symbolic links that resolve
	// outside dir are not followed.
	FilesDir(prefix, dir string)

	// Static serves a static web application from embedded FS with configurable fallback behavior.
	// If fallback is true, falls back to index.html for non-existent files (SPA behavior).
	// If fallback is false, uses the custom NotFound handler for missing files.
	// Existing files are served even under an apiPrefix; missing requests under
	// one return 404 instead of falling back. Prefixes are matched by path
	// segment, so "/api/" matches "/api" and "/api/notes" but not "/apix".
	// Files are served with file-based ETags and range support. The Cache-Control
	// header for successful responses can be set with Config.StaticCacheControl.
	Static(embedFS embed.FS, distDir string, fallback bool, apiPrefix ...string)

	// StaticDir serves a static web application from a directory with configurable fallback behavior.
	// If fallback is true, falls back to index.html for non-existent files (SPA behavior).
	// If fallback is false, uses the custom NotFound handler for missing files.
	// Existing files are served even under an apiPrefix; missing requests under
	// one return 404 instead of falling back. Prefixes are matched by path
	// segment, so "/api/" matches "/api" and "/api/notes" but not "/apix".
	// Files are served with file-based ETags and range support. The Cache-Control
	// header for successful responses can be set with Config.StaticCacheControl.
	//
	// The directory is opened with os.Root, so symbolic links that resolve
	// outside dir are not followed.
	StaticDir(dir string, fallback bool, apiPrefix ...string)

	// ServeMux returns the underlying http.ServeMux for advanced usage or integration.
	ServeMux() *http.ServeMux

	// Routes returns a snapshot of all registered routes, including those
	// registered by nested groups. The result is sorted by pattern and method.
	Routes() []Route

	// RoutePattern returns the registered path pattern that matches the given
	// method and concrete path, e.g. "/users/{id}" for GET /users/42.
	//
	// It is intended for low-cardinality labels in metrics and logs. When
	// several patterns match, the most specific one is returned. It returns
	// false when no route is registered for the method and path.
	RoutePattern(method, path string) (string, bool)

	// RouteHandler returns the handler registered for the given method and
	// registered path pattern, e.g. "/users/{id}". Static file routes
	// registered by Files, FilesDir, Static, and StaticDir are included.
	//
	// The handler is the one passed at registration, before any middleware
	// is applied.
	RouteHandler(method, pattern string) (http.Handler, bool)

	// RouteMiddleware returns the middleware chain applied to the given method
	// and registered path pattern. The chain includes the built-in server-level
	// default middleware, Config.DefaultMiddlewares, Config.ServerMiddleware,
	// the router's global middleware at registration time, followed by any
	// route-specific middleware, in execution order.
	//
	// Middleware applied by manually wrapping the server or router in your own
	// handler is not visible to introspection.
	RouteMiddleware(method, pattern string) []MiddlewareFunc

	// ServeHTTP implements the http.Handler interface, making the router compatible
	// with Go's standard HTTP server and middleware ecosystem.
	ServeHTTP(w http.ResponseWriter, req *http.Request)

	// Logger returns the logger instance used by the router for logging
	// requests, errors, and other router-specific events.
	Logger() log.Logger

	// SetLogger configures the logger instance that the router should use
	// for logging operations. This allows for custom logger configuration.
	SetLogger(logger log.Logger)

	// Config returns the current configuration used by the router.
	// This configuration controls various aspects of router behavior
	// including middleware settings and error response handling.
	Config() Config

	// SetConfig updates the router's configuration. This affects how
	// the router handles various behaviors including middleware settings
	// and error response processing.
	//
	// Note: Changing the configuration affects both regular routes
	// and 404/405 error responses.
	SetConfig(config Config)
}

// Ensure defaultRouter implements Router
var _ Router = (*defaultRouter)(nil)

// configHolder stores a router's configuration. The parent router and every
// group share one holder, so SetConfig on either applies everywhere and
// request-time reads (such as StaticCacheControl) are race-free.
type configHolder struct {
	mu  sync.RWMutex
	cfg Config
}

func (h *configHolder) get() Config {
	if h == nil {
		return Config{}
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cfg
}

func (h *configHolder) set(cfg Config) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.cfg = cfg
	h.mu.Unlock()
}

// defaultRouter is the concrete implementation of the Router interface.
// It wraps Go's standard http.ServeMux and adds method-specific routing,
// middleware support, and proper HTTP status code handling.
type defaultRouter struct {
	// mux is the underlying HTTP multiplexer that handles request routing
	mux *http.ServeMux

	// chain contains the middleware functions that will be applied to all routes
	chain []MiddlewareFunc

	// defaultChain contains the server-level middleware applied around the
	// router (defaults, DefaultMiddlewares, and ServerMiddleware). It is not
	// applied per route; it is kept for RouteMiddleware introspection.
	defaultChain []MiddlewareFunc

	// handlerMu protects notFoundHandler and methodNotAllowedHandler.
	// These handlers can be changed at runtime via NotFound() and MethodNotAllowed().
	handlerMu sync.RWMutex

	// notFoundHandler is called when no route matches the request path
	notFoundHandler http.Handler

	// methodNotAllowedHandler is called when a path exists but the HTTP method is not allowed
	methodNotAllowedHandler http.Handler

	// routesMu protects registeredRoutes. Uses pointer so groups share the same mutex.
	routesMu *sync.RWMutex

	// registeredRoutes tracks which HTTP methods are registered for each path
	// This is used to distinguish between 404 Not Found and 405 Method Not Allowed
	registeredRoutes map[string]map[string]bool // path -> method -> bool

	// routeHandlers stores the handler registered for each route, keyed by
	// path pattern and method.
	routeHandlers map[string]map[string]http.Handler // path -> method -> handler

	// routeChain stores the middleware chain applied to each route (global
	// chain plus route-specific middleware) at registration time.
	routeChain map[string]map[string][]MiddlewareFunc // path -> method -> chain

	// routeGroupChain stores only the group's Use chain for each route,
	// without route-specific middleware. CORS preflight requests use it so
	// group CORS middleware applies; other auto-generated OPTIONS/405
	// responses use the router-level chain only, because application
	// middleware such as auth must not reject protocol-level responses.
	routeGroupChain map[string]map[string][]MiddlewareFunc // path -> method -> chain

	// logger is the structured logger used by the server and its middleware
	// for recording HTTP requests, errors, and server lifecycle events.
	logger log.Logger

	// config holds the complete configuration for the router including
	// middleware settings and behavioral options. Groups share the parent's
	// holder, so a config change applies to routes registered in either scope.
	config *configHolder

	// finalizeOnce ensures the router is finalized exactly once, even with concurrent access.
	// The finalize operation registers the catch-all handler for 404/405 responses.
	finalizeOnce sync.Once
}

// NewRouter creates a new router instance with optional global middleware.
// The middleware provided here will be applied to all routes registered on this router.
//
// Example:
//
//	router := NewRouter(loggingMiddleware, authMiddleware)
func NewRouter(mw ...MiddlewareFunc) Router {
	cfg := DefaultConfig
	logger := log.NewDefaultLogger()

	// Initialize the package-level logger for error handling
	log.SetGlobalLogger(logger)

	r := &defaultRouter{
		mux:                     &http.ServeMux{},
		chain:                   mw,
		notFoundHandler:         defaultNotFoundHandler,
		methodNotAllowedHandler: defaultMethodNotAllowedHandler,
		routesMu:                &sync.RWMutex{},
		registeredRoutes:        make(map[string]map[string]bool),
		routeHandlers:           make(map[string]map[string]http.Handler),
		routeChain:              make(map[string]map[string][]MiddlewareFunc),
		routeGroupChain:         make(map[string]map[string][]MiddlewareFunc),
		logger:                  logger,
		config:                  &configHolder{cfg: cfg},
	}
	return r
}

// Use adds middleware functions to the router's global middleware chain.
// These middleware functions will be applied to all routes registered after this call.
// Middleware is executed in the order it was added (first added, first executed).
//
// Example:
//
//	router.Use(loggingMiddleware, corsMiddleware)
func (r *defaultRouter) Use(mw ...MiddlewareFunc) {
	r.chain = append(r.chain, mw...)
}

// setDefaultMiddleware records the server-level default middleware for route
// introspection. The middleware itself is applied by the server around the
// router, not per route.
func (r *defaultRouter) setDefaultMiddleware(mw []MiddlewareFunc) {
	r.routesMu.Lock()
	r.defaultChain = slices.Clone(mw)
	r.routesMu.Unlock()
}

// Group creates a new router scope that inherits the current middleware chain.
// This allows for organizing related routes and applying middleware to specific groups.
// Changes to middleware within the group do not affect the parent router.
//
// Example:
//
//	router.Group(func(api Router) {
//	    api.Use(authMiddleware) // Only applies to routes in this group
//	    api.GET("/users", getUsersHandler)
//	    api.POST("/users", createUserHandler)
//	})
func (r *defaultRouter) Group(fn func(Router)) {
	r.handlerMu.RLock()
	notFoundHandler := r.notFoundHandler
	methodNotAllowedHandler := r.methodNotAllowedHandler
	r.handlerMu.RUnlock()

	groupRouter := &defaultRouter{
		mux:                     r.mux,
		chain:                   slices.Clone(r.chain), // Clone to avoid affecting parent
		defaultChain:            r.defaultChain,
		notFoundHandler:         notFoundHandler,
		methodNotAllowedHandler: methodNotAllowedHandler,
		routesMu:                r.routesMu,         // Share mutex with parent
		registeredRoutes:        r.registeredRoutes, // Share map with parent
		routeHandlers:           r.routeHandlers,    // Share map with parent
		routeChain:              r.routeChain,       // Share map with parent
		routeGroupChain:         r.routeGroupChain,  // Share map with parent
		logger:                  r.logger,
		config:                  r.config, // Share the holder with the parent.
	}
	fn(groupRouter)
}

// DELETE registers a handler for HTTP DELETE requests to the specified path.
// Additional route-specific middleware can be provided.
func (r *defaultRouter) DELETE(path string, h http.Handler, mw ...MiddlewareFunc) {
	r.handle(http.MethodDelete, path, h, mw)
}

// GET registers a handler for HTTP GET requests to the specified path.
// Additional route-specific middleware can be provided.
func (r *defaultRouter) GET(path string, h http.Handler, mw ...MiddlewareFunc) {
	r.handle(http.MethodGet, path, h, mw)
}

// HEAD registers a handler for HTTP HEAD requests to the specified path.
// Additional route-specific middleware can be provided.
func (r *defaultRouter) HEAD(path string, h http.Handler, mw ...MiddlewareFunc) {
	r.handle(http.MethodHead, path, h, mw)
}

// OPTIONS registers a handler for HTTP OPTIONS requests to the specified path.
// Additional route-specific middleware can be provided.
func (r *defaultRouter) OPTIONS(path string, h http.Handler, mw ...MiddlewareFunc) {
	r.handle(http.MethodOptions, path, h, mw)
}

// PATCH registers a handler for HTTP PATCH requests to the specified path.
// Additional route-specific middleware can be provided.
func (r *defaultRouter) PATCH(path string, h http.Handler, mw ...MiddlewareFunc) {
	r.handle(http.MethodPatch, path, h, mw)
}

// POST registers a handler for HTTP POST requests to the specified path.
// Additional route-specific middleware can be provided.
func (r *defaultRouter) POST(path string, h http.Handler, mw ...MiddlewareFunc) {
	r.handle(http.MethodPost, path, h, mw)
}

// PUT registers a handler for HTTP PUT requests to the specified path.
// Additional route-specific middleware can be provided.
func (r *defaultRouter) PUT(path string, h http.Handler, mw ...MiddlewareFunc) {
	r.handle(http.MethodPut, path, h, mw)
}

// CONNECT registers a handler for HTTP CONNECT requests to the specified path.
// Additional route-specific middleware can be provided.
// CONNECT is typically used for WebSocket and WebTransport upgrades.
func (r *defaultRouter) CONNECT(path string, h http.Handler, mw ...MiddlewareFunc) {
	r.handle(http.MethodConnect, path, h, mw)
}

// NotFound sets a custom handler for 404 Not Found responses.
// This handler will be called when no registered route matches the request path.
//
// Example:
//
//	router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//	    http.Error(w, "Custom 404 message", http.StatusNotFound)
//	}))
func (r *defaultRouter) NotFound(h http.Handler) {
	r.handlerMu.Lock()
	defer r.handlerMu.Unlock()
	r.notFoundHandler = h
}

// MethodNotAllowed sets a custom handler for 405 Method Not Allowed responses.
// This handler will be called when a path exists but the HTTP method is not registered for it.
// The handler should check the "Allow" header to see which methods are allowed.
//
// Example:
//
//	router.MethodNotAllowed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//	    allow := w.Header().Get(httpx.HeaderAllow)
//	    http.Error(w, fmt.Sprintf("Method not allowed. Allowed: %s", allow), http.StatusMethodNotAllowed)
//	}))
func (r *defaultRouter) MethodNotAllowed(h http.Handler) {
	r.handlerMu.Lock()
	defer r.handlerMu.Unlock()
	r.methodNotAllowedHandler = h
}

// Files serves static files from embedded FS at the specified prefix.
// Files are served with file-based ETags and range support.
// Directory listings are disabled unless Config.StaticDirectoryListings is set.
func (r *defaultRouter) Files(prefix string, embedFS embed.FS, dir string) {
	subFS, err := fs.Sub(embedFS, dir)
	if err != nil {
		panic(fmt.Errorf("failed to create sub-filesystem: %w", err))
	}

	handler := http.StripPrefix(prefix, staticFileHandler(subFS, newStaticETagCache(), r.staticCacheControl(), r.staticDirectoryListings()))

	// Ensure prefix ends with slash for subtree matching
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	r.trackRoute(http.MethodGet, prefix+"{path...}", slices.Clone(r.chain), handler)
	r.mux.Handle("GET "+prefix, r.wrap(handler, nil))
}

// FilesDir serves static files from a directory at the specified prefix.
// Files are served with file-based ETags and range support.
// Directory listings are disabled unless Config.StaticDirectoryListings is set.
// The directory is opened with os.Root, so symlinks cannot escape it.
func (r *defaultRouter) FilesDir(prefix, dir string) {
	handler := http.StripPrefix(prefix, staticDirHandler(dir, newStaticETagCache(), r.staticCacheControl(), r.staticDirectoryListings()))

	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	r.trackRoute(http.MethodGet, prefix+"{path...}", slices.Clone(r.chain), handler)
	r.mux.Handle("GET "+prefix, r.wrap(handler, nil))
}

// checkAndMarkRoot atomically verifies that GET / is not yet claimed
// and claims it for Static/StaticDir. Panics with the caller's name on conflict.
func (r *defaultRouter) checkAndMarkRoot(caller string, h http.Handler) {
	r.routesMu.Lock()
	defer r.routesMu.Unlock()

	if r.registeredRoutes["/"] != nil && r.registeredRoutes["/"][http.MethodGet] {
		panic(fmt.Sprintf("zerohttp: %s conflicts with an existing GET / route", caller))
	}
	if r.registeredRoutes["/"] == nil {
		r.registeredRoutes["/"] = make(map[string]bool)
	}
	r.registeredRoutes["/"][http.MethodGet] = true
	if r.routeChain["/"] == nil {
		r.routeChain["/"] = make(map[string][]MiddlewareFunc)
	}
	r.routeChain["/"][http.MethodGet] = slices.Clone(r.chain)
	if r.routeGroupChain["/"] == nil {
		r.routeGroupChain["/"] = make(map[string][]MiddlewareFunc)
	}
	r.routeGroupChain["/"][http.MethodGet] = slices.Clone(r.chain)
	if r.routeHandlers["/"] == nil {
		r.routeHandlers["/"] = make(map[string]http.Handler)
	}
	r.routeHandlers["/"][http.MethodGet] = h
}

// Static serves a static web application from embedded FS with fallback to index.html.
// Files are served with file-based ETags and range support.
func (r *defaultRouter) Static(embedFS embed.FS, distDir string, fallback bool, apiPrefix ...string) {
	// Validate filesystem first before claiming root to avoid blocking recovery
	subFS, err := fs.Sub(embedFS, distDir)
	if err != nil {
		panic(fmt.Errorf("failed to create sub-filesystem: %w", err))
	}

	handler := r.createStaticHandler(subFS, fallback, apiPrefix, r.staticCacheControl())

	r.checkAndMarkRoot("Static()", handler)

	r.trackRoute(http.MethodGet, "/{path...}", slices.Clone(r.chain), handler)
	r.mux.Handle("GET /{$}", r.wrap(handler, nil))
	r.mux.Handle("GET /{path...}", r.wrap(handler, nil))
}

// StaticDir serves a static web application from a directory with fallback to index.html.
// Files are served with file-based ETags and range support.
func (r *defaultRouter) StaticDir(dir string, fallback bool, apiPrefix ...string) {
	// os.OpenRoot is called per request rather than at construction time, so
	// a missing directory does not fail registration and is picked up once
	// created. os.Root keeps symlinks from escaping dir.
	handler := r.createStaticDirHandler(dir, fallback, apiPrefix, r.staticCacheControl())

	r.checkAndMarkRoot("StaticDir()", handler)

	r.trackRoute(http.MethodGet, "/{path...}", slices.Clone(r.chain), handler)
	r.mux.Handle("GET /{$}", r.wrap(handler, nil))
	r.mux.Handle("GET /{path...}", r.wrap(handler, nil))
}

// statusCapture wraps http.ResponseWriter to capture the status code.
// Used by static file handler to log actual response status instead of hardcoded 200.
type statusCapture struct {
	http.ResponseWriter
	status int
}

func (s *statusCapture) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusCapture) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap allows middleware and http.ResponseController to access the
// underlying ResponseWriter.
func (s *statusCapture) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

// staticETagCache caches ETags for files that cannot be identified by
// modification time, such as files in an embed.FS. Those files have a zero
// modification time, so the ETag is derived from their content.
type staticETagCache struct {
	m sync.Map
}

func newStaticETagCache() *staticETagCache {
	return &staticETagCache{}
}

func (c *staticETagCache) get(filesystem fs.FS, name string, info fs.FileInfo) string {
	if modTime := info.ModTime(); !modTime.IsZero() {
		return etag.GenerateFromFile(modTime.Unix(), info.Size(), false)
	}

	key := name + ":" + strconv.FormatInt(info.Size(), 10)
	if cached, ok := c.m.Load(key); ok {
		return cached.(string)
	}

	file, err := filesystem.Open(name)
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()

	h := fnv.New64a()
	if _, err := io.Copy(h, file); err != nil {
		return ""
	}
	tag := `"` + strconv.FormatUint(h.Sum64(), 16) + `"`
	c.m.Store(key, tag)
	return tag
}

// isIndexHTMLPath reports whether name points directly at an index.html file.
// http.FileServer redirects those requests to "./" instead of serving the file,
// so cache metadata must not be attached to the redirect.
func isIndexHTMLPath(name string) bool {
	return name == "index.html" || strings.HasSuffix(name, "/index.html")
}

// setStaticFileHeaders adds ETag and Cache-Control for a file that
// http.FileServer is about to serve successfully.
func setStaticFileHeaders(w http.ResponseWriter, filesystem fs.FS, etags *staticETagCache, cacheControl func(string, bool) string, name string, info fs.FileInfo, fallback bool) {
	if tag := etags.get(filesystem, name, info); tag != "" {
		w.Header().Set(httpx.HeaderETag, tag)
	}
	setStaticCacheControl(w, cacheControl, name, fallback)
}

// staticFileHandler serves files from filesystem with file-based ETags.
func staticFileHandler(filesystem fs.FS, etags *staticETagCache, cacheControl func(string, bool) string, directoryListings func() bool) http.Handler {
	fileServer := http.FileServer(http.FS(filesystem))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveStaticFile(w, r, filesystem, fileServer, etags, cacheControl, directoryListings)
	})
}

// staticDirHandler serves files from an on-disk directory. The directory is
// opened as an os.Root on every request, so symlinks that resolve outside dir
// are rejected and a directory created after route registration is still
// served.
func staticDirHandler(dir string, etags *staticETagCache, cacheControl func(string, bool) string, directoryListings func() bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		root, err := os.OpenRoot(dir)
		if err != nil {
			status := staticRootErrorStatus(err)
			http.Error(w, http.StatusText(status), status)
			return
		}
		defer func() { _ = root.Close() }()

		filesystem := root.FS()
		serveStaticFile(w, r, filesystem, http.FileServer(http.FS(filesystem)), etags, cacheControl, directoryListings)
	})
}

// serveStaticFile serves a file from filesystem and adds ETag and cache
// headers. Directory listings are served only when directoryListings reports
// true; otherwise a directory without index.html returns 404.
func serveStaticFile(w http.ResponseWriter, r *http.Request, filesystem fs.FS, fileServer http.Handler, etags *staticETagCache, cacheControl func(string, bool) string, directoryListings func() bool) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "."
	}

	info, err := statStaticPath(filesystem, name)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist), isRootEscapeError(err):
			http.NotFound(w, r)
		case errors.Is(err, fs.ErrPermission):
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		default:
			// Let FileServer produce its usual response for unexpected errors.
			fileServer.ServeHTTP(w, r)
		}
		return
	}

	switch {
	case name == ".":
		// A directory root (for example /files/) is served as index.html.
		if indexInfo, ok := statStaticFile(filesystem, "index.html"); ok {
			setStaticFileHeaders(w, filesystem, etags, cacheControl, "index.html", indexInfo, false)
		} else if !directoryListings() {
			http.NotFound(w, r)
			return
		}
	case info.IsDir():
		index := path.Join(name, "index.html")
		indexInfo, ok := statStaticFile(filesystem, index)
		if ok {
			// Serve the directory index rather than the directory itself.
			// Without a trailing slash FileServer redirects first, so only
			// add metadata for the successful response.
			if strings.HasSuffix(r.URL.Path, "/") {
				setStaticFileHeaders(w, filesystem, etags, cacheControl, index, indexInfo, false)
			}
		} else if !directoryListings() {
			http.NotFound(w, r)
			return
		}
	case !isIndexHTMLPath(name):
		setStaticFileHeaders(w, filesystem, etags, cacheControl, name, info, false)
	}
	fileServer.ServeHTTP(w, r)
}

// staticRootErrorStatus maps an os.OpenRoot error to an HTTP status.
func staticRootErrorStatus(err error) int {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return http.StatusNotFound
	case errors.Is(err, fs.ErrPermission):
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}

// isRootEscapeError reports whether err is the os.Root error returned when a
// path or symlink resolves outside the root. os.Root does not export the
// error value, so match its documented message.
func isRootEscapeError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "path escapes from parent")
}

// statStaticPath returns info for an existing path, including a directory.
func statStaticPath(filesystem fs.FS, name string) (fs.FileInfo, error) {
	file, err := filesystem.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return file.Stat()
}

// statStaticFile returns info for a regular file, or false when name is
// missing or a directory.
func statStaticFile(filesystem fs.FS, name string) (fs.FileInfo, bool) {
	info, err := statStaticPath(filesystem, name)
	if err != nil || info.IsDir() {
		return nil, false
	}
	return info, true
}

// staticCacheControl returns a function that reads the router's current static
// cache policy, so SetConfig is honored even when called after route
// registration.
func (r *defaultRouter) staticCacheControl() func(string, bool) string {
	return func(name string, fallback bool) string {
		// Snapshot under the config lock; the callback itself runs outside it
		// so it may safely call SetConfig.
		cfg := r.config.get()
		if cfg.StaticCacheControl == nil {
			return ""
		}
		return cfg.StaticCacheControl(name, fallback)
	}
}

// staticDirectoryListings returns a function that reads the router's current
// directory listing policy, so SetConfig is honored even when called after
// route registration.
func (r *defaultRouter) staticDirectoryListings() func() bool {
	return func() bool {
		return r.config.get().StaticDirectoryListings
	}
}

// setStaticCacheControl applies the configured Cache-Control value for a
// successfully served file.
func setStaticCacheControl(w http.ResponseWriter, cacheControl func(string, bool) string, name string, fallback bool) {
	if cacheControl == nil {
		return
	}
	if value := cacheControl(name, fallback); value != "" {
		w.Header().Set(httpx.HeaderCacheControl, value)
	}
}

// hasPathPrefix reports whether p is prefix itself or is under prefix,
// treating prefix as a path segment rather than a raw string prefix. A
// trailing slash on prefix is ignored, so "/api/" matches "/api" and
// "/api/notes" but not "/apix".
func hasPathPrefix(p, prefix string) bool {
	if prefix == "" {
		return false
	}
	if prefix == "/" {
		return true
	}
	prefix = strings.TrimSuffix(prefix, "/")
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}

func (r *defaultRouter) createStaticHandler(filesystem fs.FS, fallback bool, apiPrefixes []string, cacheControl func(string, bool) string) http.Handler {
	logger := r.logger
	fileServer := http.FileServer(http.FS(filesystem))
	etags := newStaticETagCache()

	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.serveStaticApp(w, req, filesystem, fileServer, etags, fallback, apiPrefixes, cacheControl, logger)
	})
}

// createStaticDirHandler serves a static web application from an on-disk
// directory. The directory is opened as an os.Root on every request, so
// symlinks that resolve outside dir are rejected and a directory created
// after route registration is still served.
func (r *defaultRouter) createStaticDirHandler(dir string, fallback bool, apiPrefixes []string, cacheControl func(string, bool) string) http.Handler {
	logger := r.logger
	etags := newStaticETagCache()

	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		root, err := os.OpenRoot(dir)
		if err != nil {
			// An unavailable root is handled like a missing path, so the SPA
			// fallback or the custom NotFound handler still applies.
			r.serveNotFound(w, req)
			return
		}
		defer func() { _ = root.Close() }()

		filesystem := root.FS()
		r.serveStaticApp(w, req, filesystem, http.FileServer(http.FS(filesystem)), etags, fallback, apiPrefixes, cacheControl, logger)
	})
}

// serveNotFound serves the router's current NotFound handler.
func (r *defaultRouter) serveNotFound(w http.ResponseWriter, req *http.Request) {
	r.handlerMu.RLock()
	notFoundHandler := r.notFoundHandler
	r.handlerMu.RUnlock()
	notFoundHandler.ServeHTTP(w, req)
}

// serveStaticApp serves a static web application request from filesystem.
func (r *defaultRouter) serveStaticApp(w http.ResponseWriter, req *http.Request, filesystem fs.FS, fileServer http.Handler, etags *staticETagCache, fallback bool, apiPrefixes []string, cacheControl func(string, bool) string, logger log.Logger) {
	r.handlerMu.RLock()
	notFoundHandler := r.notFoundHandler
	r.handlerMu.RUnlock()

	// Security: reject any request whose raw path contains ".." before
	// it can be resolved away by cleaning. fs.FS also enforces this at
	// Open time via fs.ValidPath, but blocking early allows accurate logging.
	if strings.Contains(req.URL.Path, "..") {
		logger.Warn("Path traversal attempt blocked", log.F("path", req.URL.Path))
		notFoundHandler.ServeHTTP(w, req)
		return
	}

	cleanPath := path.Clean(req.URL.Path)

	// Serve existing files first, including files under an apiPrefix. A
	// prefix only suppresses the index.html fallback for missing paths, so
	// "/assets/" can 404 missing assets while still serving real ones.
	// Close immediately after stat - we only need to verify existence.
	name := strings.TrimPrefix(cleanPath, "/")
	if stat, ok := statStaticFile(filesystem, name); ok {
		// http.FileServer redirects direct index.html requests to "./".
		if !isIndexHTMLPath(name) {
			if tag := etags.get(filesystem, name, stat); tag != "" {
				w.Header().Set(httpx.HeaderETag, tag)
			}
			setStaticCacheControl(w, cacheControl, name, false)
		}
		fileServer.ServeHTTP(w, req)
		return
	}

	// Missing paths under an API or asset prefix return 404 instead of
	// falling back to the SPA shell.
	for _, prefix := range apiPrefixes {
		if hasPathPrefix(cleanPath, prefix) {
			notFoundHandler.ServeHTTP(w, req)
			return
		}
	}

	if fallback {
		if info, ok := statStaticFile(filesystem, "index.html"); ok {
			if tag := etags.get(filesystem, "index.html", info); tag != "" {
				w.Header().Set(httpx.HeaderETag, tag)
			}
			setStaticCacheControl(w, cacheControl, "index.html", true)
		}

		// Serve the SPA entry point. Restore the path so the server-level
		// request logger and other outer middleware see the public path.
		originalPath := req.URL.Path
		req.URL.Path = "/"
		defer func() { req.URL.Path = originalPath }()
		fileServer.ServeHTTP(w, req)
		return
	}

	notFoundHandler.ServeHTTP(w, req)
}

// ServeMux returns the underlying http.ServeMux instance.
// This can be useful for advanced integration scenarios or when you need
// to access ServeMux-specific functionality.
func (r *defaultRouter) ServeMux() *http.ServeMux {
	return r.mux
}

// ServeHTTP implements the http.Handler interface, making the router compatible
// with Go's standard HTTP server. This is the entry point for all HTTP requests.
func (r *defaultRouter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	// Auto-finalize on first use - safe for concurrent access.
	// The catch-all applies the matching route's middleware itself, so
	// auto-generated OPTIONS/405 responses get group middleware exactly once.
	r.finalizeOnce.Do(func() {
		r.mux.Handle("/", r.catchAllHandler())
	})
	r.mux.ServeHTTP(w, req)
}

// Logger returns the logger instance used by the router for logging
// requests, errors, and other router-specific events.
func (r *defaultRouter) Logger() log.Logger {
	return r.logger
}

// SetLogger configures the logger instance that the router should use
// for logging operations. This allows for custom logger configuration
// and ensures consistent logging across the application.
func (r *defaultRouter) SetLogger(logger log.Logger) {
	r.logger = logger
	// Also update the global logger for error handling
	log.SetGlobalLogger(logger)
}

// Config returns the current configuration used by the router.
// This configuration controls various aspects of router behavior
// including middleware settings and error response handling.
func (r *defaultRouter) Config() Config {
	return r.config.get()
}

// SetConfig updates the router's configuration. This affects how
// the router handles various behaviors including middleware settings
// and error response processing. Groups share the parent's configuration,
// so the change applies to routes registered in either scope. It is safe
// to call while the router is serving requests.
//
// Note: Changing the configuration affects both regular routes
// and 404/405 error responses.
func (r *defaultRouter) SetConfig(cfg Config) {
	r.config.set(cfg)
}

// wrap applies middleware to a handler function.
// It combines the router's global middleware chain with route-specific middleware.
// Middleware is applied in reverse order so that the first middleware added
// is the outermost (executed first).
func (r *defaultRouter) wrap(fn http.Handler, mw []MiddlewareFunc) (out http.Handler) {
	out = fn

	// Combine global and route-specific middleware
	allMiddleware := append(slices.Clone(r.chain), mw...)

	// Reverse the order so first added middleware executes first
	slices.Reverse(allMiddleware)

	// Apply middleware from outermost to innermost
	for _, m := range allMiddleware {
		out = m(out)
	}
	return
}

// handle is the internal method that registers a handler for a specific HTTP method and path.
// It tracks registered routes for proper 404/405 handling and registers the handler with ServeMux.
func (r *defaultRouter) handle(method, path string, fn http.Handler, mw []MiddlewareFunc) {
	// Capture the effective middleware chain now so introspection reflects
	// the chain that was applied to this route at registration time.
	chain := append(slices.Clone(r.chain), mw...)

	// Track the route and method for 404/405 determination
	r.routesMu.Lock()
	if r.registeredRoutes[path] == nil {
		r.registeredRoutes[path] = make(map[string]bool)
	}
	// Detect duplicate route registration before overwriting
	if r.registeredRoutes[path][method] {
		r.routesMu.Unlock()
		panic(fmt.Sprintf("zerohttp: route %s %s already registered", method, path))
	}
	r.registeredRoutes[path][method] = true
	if r.routeHandlers[path] == nil {
		r.routeHandlers[path] = make(map[string]http.Handler)
	}
	r.routeHandlers[path][method] = fn
	if r.routeChain[path] == nil {
		r.routeChain[path] = make(map[string][]MiddlewareFunc)
	}
	r.routeChain[path][method] = chain
	if r.routeGroupChain[path] == nil {
		r.routeGroupChain[path] = make(map[string][]MiddlewareFunc)
	}
	r.routeGroupChain[path][method] = slices.Clone(r.chain)
	r.routesMu.Unlock()

	// Special handling for root path to prevent catch-all behavior
	// The {$} pattern ensures exact match for the root path
	if path == "/" {
		r.mux.Handle(method+" /{$}", r.wrap(fn, mw))
	} else {
		r.mux.Handle(method+" "+path, r.wrap(fn, mw))
	}
}

// trackRoute records a route, its middleware chain, and its handler for
// introspection and 404/405 determination. Static file handlers use it because
// they register directly with the ServeMux instead of going through handle.
func (r *defaultRouter) trackRoute(method, pattern string, chain []MiddlewareFunc, h http.Handler) {
	r.routesMu.Lock()
	defer r.routesMu.Unlock()

	if r.registeredRoutes[pattern] == nil {
		r.registeredRoutes[pattern] = make(map[string]bool)
	}
	r.registeredRoutes[pattern][method] = true

	if r.routeChain[pattern] == nil {
		r.routeChain[pattern] = make(map[string][]MiddlewareFunc)
	}
	r.routeChain[pattern][method] = chain
	if r.routeGroupChain[pattern] == nil {
		r.routeGroupChain[pattern] = make(map[string][]MiddlewareFunc)
	}
	r.routeGroupChain[pattern][method] = slices.Clone(r.chain)

	if h != nil {
		if r.routeHandlers[pattern] == nil {
			r.routeHandlers[pattern] = make(map[string]http.Handler)
		}
		r.routeHandlers[pattern][method] = h
	}
}

// shouldLogRequest returns true if request logging should be enabled.
// It checks both the RequestLogger.Enabled setting and DisableDefaultMiddlewares.
func (r *defaultRouter) shouldLogRequest() bool {
	cfg := r.config.get()
	if cfg.DisableDefaultMiddlewares {
		return false
	}
	return cfg.RequestLogger.Enabled == nil || *cfg.RequestLogger.Enabled
}

// catchAllHandler returns a handler that processes unmatched requests.
// It determines whether to return a 404 Not Found or 405 Method Not Allowed response
// based on whether any methods are registered for the requested path.
func (r *defaultRouter) catchAllHandler() http.HandlerFunc {
	logger := r.logger

	return func(w http.ResponseWriter, req *http.Request) {
		// Access registered routes with proper locking.
		// Must hold lock while reading from the inner map to avoid races
		// with handle() which writes to the same inner map.
		r.routesMu.RLock()

		// Check if this path matches any registered route pattern.
		// For parameterized routes, we need to match the pattern, not the exact path.
		pattern, methods, exists := r.findMatchingRoute(req.URL.Path)

		var groupChain []MiddlewareFunc
		var methodAllowed bool
		var allowHeader string
		var optionsAllowHeader string
		if exists {
			optionsAllowHeader = allowedMethods(methods)
			methodAllowed = methods[req.Method]
			if !methodAllowed {
				allowHeader = optionsAllowHeader
			}
			// Only CORS preflight is a protocol-level operation that group
			// middleware must see. Running the full group chain for every
			// auto OPTIONS/405 would let auth middleware reject preflights and
			// would return 401 where the router should return 405.
			if req.Method == http.MethodOptions && isCORSPreflight(req) {
				if chains := r.routeGroupChain[pattern]; chains != nil {
					groupChain = slices.Clone(chains[firstMethod(methods)])
				}
			}
		}
		if groupChain == nil {
			groupChain = slices.Clone(r.chain)
		}
		r.routesMu.RUnlock()

		if !exists {
			r.handlerMu.RLock()
			notFoundHandler := r.notFoundHandler
			r.handlerMu.RUnlock()
			applyMiddleware(notFoundHandler, slices.Clone(r.chain)).ServeHTTP(w, req)
			return
		}

		// Auto-generate OPTIONS response
		if req.Method == http.MethodOptions {
			h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set(httpx.HeaderAllow, optionsAllowHeader)
				w.WriteHeader(http.StatusNoContent)
			})
			if isCORSPreflight(req) {
				// Run group middleware for its headers (CORS, security), but
				// discard any response it writes. A preflight must not fail
				// because auth middleware rejected it before CORS ran.
				aw := &autoResponseWriter{ResponseWriter: w}
				applyMiddleware(h, groupChain).ServeHTTP(aw, req)
				w.Header().Set(httpx.HeaderAllow, optionsAllowHeader)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			applyMiddleware(h, groupChain).ServeHTTP(w, req)
			return
		}

		if !methodAllowed {
			r.handlerMu.RLock()
			methodNotAllowedHandler := r.methodNotAllowedHandler
			r.handlerMu.RUnlock()

			h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set(httpx.HeaderAllow, allowHeader)
				methodNotAllowedHandler.ServeHTTP(w, req)
			})
			applyMiddleware(h, groupChain).ServeHTTP(w, req)
			return
		}

		// This path should be unreachable: if the method is registered,
		// ServeMux should have routed to its handler before the catch-all.
		// Log a warning to help diagnose route registration issues.
		logger.Warn("Catch-all reached for registered route - route table out of sync",
			log.F("path", req.URL.Path),
			log.F("method", req.Method))

		r.handlerMu.RLock()
		notFoundHandler := r.notFoundHandler
		r.handlerMu.RUnlock()
		applyMiddleware(notFoundHandler, groupChain).ServeHTTP(w, req)
	}
}

// findMatchingRoute checks if the request path matches any registered route pattern.
// It returns the matched pattern, its methods map, and true if a match is found.
// This handles parameterized routes like /hello/{name} matching /hello/as.
// When several patterns match, the most specific one is selected, with a
// lexical tie-break, so results are deterministic.
func (r *defaultRouter) findMatchingRoute(path string) (string, map[string]bool, bool) {
	// First try exact match (fast path for static routes)
	if methods, exists := r.registeredRoutes[path]; exists {
		return path, methods, true
	}

	// For parameterized routes, we need to check each pattern
	// Go's ServeMux uses patterns like /hello/{name}
	// We need to check if our path matches any registered pattern
	bestPattern := ""
	var bestMethods map[string]bool
	bestScore := 0
	for pattern, methods := range r.registeredRoutes {
		if !matchPattern(pattern, path) {
			continue
		}
		score := patternSpecificity(pattern)
		if bestPattern == "" || score > bestScore || (score == bestScore && pattern < bestPattern) {
			bestPattern = pattern
			bestMethods = methods
			bestScore = score
		}
	}

	if bestPattern == "" {
		return "", nil, false
	}
	return bestPattern, bestMethods, true
}

// autoResponseWriter shares the underlying header map but discards status and
// body writes. It is used for CORS preflight so middleware side effects such as
// CORS headers survive without letting auth or rate limiting reject the
// protocol-level response.
type autoResponseWriter struct {
	http.ResponseWriter
}

func (w *autoResponseWriter) WriteHeader(int) {}

func (w *autoResponseWriter) Write(p []byte) (int, error) { return len(p), nil }

// isCORSPreflight reports whether the request is a CORS preflight, which is
// the only auto-generated OPTIONS response that group middleware must handle.
func isCORSPreflight(r *http.Request) bool {
	return r.Method == http.MethodOptions &&
		r.Header.Get(httpx.HeaderOrigin) != "" &&
		r.Header.Get(httpx.HeaderAccessControlRequestMethod) != ""
}

// firstMethod returns the lexicographically first registered method, giving a
// deterministic middleware chain for auto-generated OPTIONS/405 responses when
// a path has routes registered with different middleware chains.
func firstMethod(methods map[string]bool) string {
	var first string
	for method := range methods {
		if first == "" || method < first {
			first = method
		}
	}
	return first
}

// applyMiddleware wraps h with chain, with the first middleware outermost.
func applyMiddleware(h http.Handler, chain []MiddlewareFunc) http.Handler {
	for _, m := range slices.Backward(chain) {
		h = m(h)
	}
	return h
}

// matchPattern checks if a path matches a route pattern.
// It handles parameterized segments like {name} and trailing wildcards like
// {name...} and {...}.
func matchPattern(pattern, path string) bool {
	// Split pattern and path into segments
	patternParts := strings.Split(strings.Trim(pattern, "/"), "/")
	pathParts := strings.Split(strings.Trim(path, "/"), "/")

	// A trailing wildcard matches the rest of the path, including no segments.
	if len(patternParts) > 0 {
		last := patternParts[len(patternParts)-1]
		if last == "..." || (strings.HasPrefix(last, "{") && strings.HasSuffix(last, "...}")) {
			if len(pathParts) < len(patternParts)-1 {
				return false
			}
			patternParts = patternParts[:len(patternParts)-1]
			pathParts = pathParts[:len(patternParts)]
		}
	}

	// Different number of segments means no match.
	if len(patternParts) != len(pathParts) {
		return false
	}

	// Compare each segment.
	for i, p := range patternParts {
		// Parameterized segment like {name}, it matches any value.
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
			continue
		}

		// Exact match required.
		if p != pathParts[i] {
			return false
		}
	}

	return true
}

// defaultNotFoundHandler is the default handler for 404 Not Found responses.
// It checks the Accept header and returns JSON problem detail by default.
var defaultNotFoundHandler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	// Default to JSON; only use plain text if client explicitly requests it
	if problem.AcceptsJSON(r) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(preEncodedNotFoundJSON)
		return
	}
	// Plain text for non-JSON clients
	w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlainCharset)
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("Requested resource was not found\n"))
})

// defaultMethodNotAllowedHandler is the default handler for 405 Method Not Allowed responses.
// It checks the Accept header and returns JSON problem detail by default.
// The "Allow" header should be set by the caller to indicate which methods are allowed.
var defaultMethodNotAllowedHandler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	// Default to JSON; only use plain text if client explicitly requests it
	if problem.AcceptsJSON(r) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write(preEncodedMethodNotAllowedJSON)
		return
	}
	// Plain text for non-JSON clients
	w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlainCharset)
	w.WriteHeader(http.StatusMethodNotAllowed)
	_, _ = w.Write([]byte("HTTP method is not allowed\n"))
})

// jsonNotFoundHandler returns a JSON problem detail 404 response.
func jsonNotFoundHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write(preEncodedNotFoundJSON)
}

// jsonMethodNotAllowedHandler returns a JSON problem detail 405 response.
// The "Allow" header should be set by the caller to indicate which methods are allowed.
func jsonMethodNotAllowedHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
	w.WriteHeader(http.StatusMethodNotAllowed)
	_, _ = w.Write(preEncodedMethodNotAllowedJSON)
}

// allowedMethods converts a map of HTTP methods to a comma-separated string
// suitable for the "Allow" header in 405 Method Not Allowed responses.
// Implicit HEAD is included if GET is present. OPTIONS is always included.
func allowedMethods(methods map[string]bool) string {
	result := make([]string, 0, len(methods)+2)
	for method := range methods {
		result = append(result, method)
	}
	// Implicit HEAD when GET is registered
	if methods[http.MethodGet] && !methods[http.MethodHead] {
		result = append(result, http.MethodHead)
	}
	// OPTIONS is always implicitly allowed
	if !methods[http.MethodOptions] {
		result = append(result, http.MethodOptions)
	}
	slices.Sort(result)
	return strings.Join(result, ", ")
}
