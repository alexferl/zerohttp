package cors

import (
	"net/http"

	"github.com/alexferl/zerohttp/httpx"
)

// OriginValidator is a function that validates if an origin is allowed.
// Returns true if the origin is allowed, false otherwise.
type OriginValidator func(origin string) bool

// Config allows customization of CORS behavior
type Config struct {
	// AllowedOrigins is a list of allowed origins. Use ["*"] to allow all origins.
	// Default: ["*"]
	AllowedOrigins []string

	// AllowedMethods is a list of allowed HTTP methods.
	// Default: [GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS]
	AllowedMethods []string

	// AllowedHeaders is a list of allowed request headers.
	// Default: [Accept, Authorization, Content-Type, X-CSRF-Token, X-Request-Id]
	AllowedHeaders []string

	// ExposedHeaders is a list of headers exposed to the client.
	// Default: []
	ExposedHeaders []string

	// AllowCredentials indicates whether credentials are allowed.
	// Default: false
	AllowCredentials bool

	// MaxAge indicates how long preflight requests can be cached (in seconds).
	// Set to 0 to disable preflight caching.
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 86400 (24 hours)
	MaxAge *int

	// OptionsPassthrough allows OPTIONS requests to be passed to the next handler.
	// Default: false
	OptionsPassthrough bool

	// ExcludedPaths contains paths that skip CORS processing.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where CORS processing is explicitly applied.
	// If set, CORS will only be processed for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, CORS applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// AllowOriginFunc is a custom function to validate origins dynamically.
	// If set, this takes precedence over AllowedOrigins matching.
	AllowOriginFunc OriginValidator
}

// DefaultConfig contains the default values for CORS configuration.
var DefaultConfig = Config{
	AllowedOrigins: []string{"*"},
	AllowedMethods: []string{
		http.MethodGet,
		http.MethodPost,
		http.MethodPut,
		http.MethodPatch,
		http.MethodDelete,
		http.MethodHead,
		http.MethodOptions,
	},
	AllowedHeaders: []string{
		httpx.HeaderAccept,
		httpx.HeaderAuthorization,
		httpx.HeaderContentType,
		httpx.HeaderXCSRFToken,
		httpx.HeaderXRequestId,
	},
	ExposedHeaders:     []string{},
	AllowCredentials:   false,
	MaxAge:             new(86400), // 24 hours
	OptionsPassthrough: false,
	ExcludedPaths:      []string{},
	IncludedPaths:      []string{},
}
