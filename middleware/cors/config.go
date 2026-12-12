package cors

import (
	"net/http"
	"slices"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// OriginValidator is a function that validates if an origin is allowed.
// Returns true if the origin is allowed, false otherwise.
type OriginValidator func(origin string) bool

// Config allows customization of CORS behavior
type Config struct {
	// AllowedOrigins is a list of allowed origins. Use ["*"] to allow all origins.
	// Wildcard origins cannot be combined with AllowCredentials unless
	// AllowOriginFunc is also set; doing so panics.
	// Default: ["*"]
	AllowedOrigins []string

	// AllowedMethods is a list of allowed HTTP methods. Use ["*"] to allow any
	// method. Wildcard preflight responses echo the requested method.
	// Default: [GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS]
	AllowedMethods []string

	// AllowedHeaders is a list of allowed request headers. Use ["*"] to allow
	// any header. Wildcard preflight responses echo the requested headers.
	// Default: [Accept, Authorization, Content-Type, X-CSRF-Token, X-Request-Id]
	AllowedHeaders []string

	// ExposedHeaders is a list of headers exposed to the client.
	// Default: []
	ExposedHeaders []string

	// AllowCredentials indicates whether credentials are allowed.
	// Requires an explicit AllowedOrigins list or AllowOriginFunc; a wildcard
	// AllowedOrigins list without AllowOriginFunc panics.
	// Default: false
	AllowCredentials bool

	// MaxAge indicates how long preflight requests can be cached (in seconds).
	// Set to 0 to disable preflight caching.
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 86400 (24 hours)
	MaxAge *int

	// OptionsPassthrough allows preflight OPTIONS requests, which have an
	// Origin header, to be passed to the next handler after the CORS response
	// headers are set. OPTIONS requests without an Origin are not CORS
	// requests and always pass through.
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

// DefaultConfig returns the default values for CORS configuration.
func DefaultConfig() Config {
	return Config{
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
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.AllowedOrigins != nil {
		d.AllowedOrigins = slices.Clone(c.AllowedOrigins)
	}
	if c.AllowedMethods != nil {
		d.AllowedMethods = slices.Clone(c.AllowedMethods)
	}
	if c.AllowedHeaders != nil {
		d.AllowedHeaders = slices.Clone(c.AllowedHeaders)
	}
	if c.ExposedHeaders != nil {
		d.ExposedHeaders = slices.Clone(c.ExposedHeaders)
	}
	if c.AllowCredentials {
		d.AllowCredentials = true
	}
	if c.MaxAge != nil {
		d.MaxAge = zconfig.ClonePtr(c.MaxAge)
	}
	if c.OptionsPassthrough {
		d.OptionsPassthrough = true
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.AllowOriginFunc != nil {
		d.AllowOriginFunc = c.AllowOriginFunc
	}
	return d
}
