package cache

import (
	"context"
	"slices"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Store is the interface for cache storage backends.
// Users can implement this interface to provide their own storage
// (e.g., Redis, database, or distributed cache).
// Implement this if you only need cache storage.
// For a backend shared with other middlewares, implement storage.Storage
// and use cache.NewStorageAdapter instead.
type Store interface {
	// Get retrieves a cached response by key.
	// Returns the cached record, true if found, and any error.
	// If not found, returns false and nil error.
	// If an error occurs (e.g., network error), returns false and the error.
	Get(ctx context.Context, key string) (Record, bool, error)

	// Set stores a response in the cache with the given TTL.
	// Returns an error if the operation fails (e.g., network error for external stores).
	Set(ctx context.Context, key string, record Record, ttl time.Duration) error

	// Delete removes a cached response by key.
	// Returns an error if the operation fails.
	Delete(ctx context.Context, key string) error

	// Close releases resources associated with the store.
	// Returns an error if the close operation fails.
	Close() error
}

// Record represents a cached HTTP response.
type Record struct {
	StatusCode   int
	Headers      map[string][]string
	Body         []byte
	ETag         string
	LastModified time.Time
	VaryHeaders  map[string]string

	// StoredAt is when the record was written to the cache. It is used to
	// decide whether the response is fresh or stale. A zero value means the
	// record predates stale-while-revalidate and is treated as fresh.
	StoredAt time.Time
}

// HeaderStyle selects which cache status headers are sent.
type HeaderStyle string

const (
	// HeaderStyleLegacy sends the legacy X-Cache header with HIT, MISS, or
	// STALE values.
	HeaderStyleLegacy HeaderStyle = "legacy"

	// HeaderStyleStandard sends the RFC 9211 Cache-Status header.
	HeaderStyleStandard HeaderStyle = "standard"

	// HeaderStyleBoth sends both the legacy and standard headers.
	HeaderStyleBoth HeaderStyle = "both"
)

// Config configures the HTTP cache middleware.
type Config struct {
	// CacheControl is the fallback Cache-Control header for responses that do
	// not provide their own. In legacy mode (RespectOrigin false) it always
	// overrides the response header.
	// Default: "private, max-age=60"
	CacheControl string

	// DefaultTTL is the cache duration used when the origin does not provide
	// explicit freshness information.
	// Default: 1m
	DefaultTTL time.Duration

	// StaleTTL is how long after DefaultTTL a cached response may still be
	// served while it is refreshed in the background. It is added to the
	// fallback Cache-Control header; an origin's stale-while-revalidate
	// directive takes precedence. Set to 0 to disable stale-while-revalidate.
	// Default: 0
	StaleTTL time.Duration

	// RefreshTimeout bounds a background stale-while-revalidate refresh so a
	// stalled origin cannot block future refreshes for the key.
	// Default: 30s
	RefreshTimeout time.Duration

	// Singleflight coalesces concurrent cache misses for the same key so
	// only one request reaches the origin. Use a pointer to distinguish
	// between "not set" and "explicitly false".
	// Default: true
	Singleflight *bool

	// MaxBodySize is the maximum response body size to cache (in bytes).
	// Responses larger than this are not cached. Zero uses the default; a
	// negative value panics.
	// Default: 10MB
	MaxBodySize int64

	// MaxEntries is the maximum number of entries to keep in the in-memory cache.
	// Set to 0 for unlimited (not recommended for production).
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 10000
	MaxEntries *int

	// ETag enables automatic ETag generation (SHA256 hash of body).
	// Use a pointer to distinguish between "not set" and "explicitly false".
	// Default: true
	ETag *bool

	// LastModified enables automatic Last-Modified timestamp.
	// Use a pointer to distinguish between "not set" and "explicitly false".
	// Default: true
	LastModified *bool

	// Vary headers that should be included in the cache key. In origin mode
	// these are combined with the response's Vary header.
	// Default: ["Accept", "Accept-Encoding", "Accept-Language"]
	Vary []string

	// CacheAuthenticated allows caching responses to requests that carry an
	// Authorization or Cookie header. The cache is shared between clients, so
	// this is disabled by default to prevent one user's authenticated response
	// from being served to another. When enabled, the credential values are
	// hashed into the cache key and responses advertise Vary: Authorization,
	// Cookie, so each identity gets its own cached entries. Use a pointer to
	// distinguish between "not set" and explicitly true.
	// Default: false
	CacheAuthenticated *bool

	// BypassRequestHeaders lists request headers that make a request ineligible
	// for the cache. Requests carrying any of these headers bypass the cache
	// regardless of CacheAuthenticated. Use this for custom authentication
	// headers such as X-API-Key.
	// Default: []
	BypassRequestHeaders []string

	// Store is a custom cache store implementation.
	// If nil, an in-memory LRU cache is used.
	// Default: nil
	Store Store

	// ExcludedPaths are paths that should not be cached.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where caching is explicitly applied.
	// If set, caching will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, caching applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// StatusCodes is a list of status codes that can be cached.
	// Default: [200, 201, 204, 301, 302, 304, 307, 308]
	StatusCodes []int

	// RespectOrigin enables RFC 9111 handling of response Cache-Control,
	// Expires, response Vary, request cache directives, conditional
	// revalidation, and stale-if-error. Disable to keep the configured TTL and
	// Vary behavior of earlier releases. When disabled, origin directives such
	// as no-store and private are ignored, and CachePrivate and CacheSetCookie
	// are not consulted.
	// Default: true
	RespectOrigin *bool

	// CachePrivate allows caching responses marked Cache-Control: private.
	// The cache is shared between clients, so this is disabled by default.
	// Default: false
	CachePrivate *bool

	// CacheSetCookie allows caching responses that set cookies. This is unsafe
	// for user-specific responses and disabled by default.
	// Default: false
	CacheSetCookie *bool

	// CacheStatusHeader sets the name of the cache status header.
	// In standard mode it is the RFC 9211 Cache-Status header and defaults to
	// "Cache-Status". In legacy mode it names the legacy header and defaults
	// to "X-Cache". In both mode it names the standard header and the legacy
	// header is always "X-Cache". Set to empty string to disable cache status
	// headers in every mode.
	// Default: "Cache-Status" (standard, both); "X-Cache" (legacy)
	CacheStatusHeader *string

	// HeaderStyle selects which cache status headers are sent. Unknown values
	// fall back to HeaderStyleStandard.
	// Default: HeaderStyleStandard
	HeaderStyle HeaderStyle

	// CacheName identifies this cache in the Cache-Status header (RFC 9211).
	// It should be a valid Structured Fields token, such as "zerohttp" or
	// "edge-cache".
	// Default: "zerohttp"
	CacheName string
}

// DefaultMaxEntries is the default maximum number of entries in the in-memory
// cache.
const DefaultMaxEntries = 10000

// DefaultRefreshTimeout bounds a background stale-while-revalidate refresh.
const DefaultRefreshTimeout = 30 * time.Second

// DefaultConfig returns the default configuration for the cache middleware.
func DefaultConfig() Config {
	return Config{
		CacheControl:         "private, max-age=60",
		DefaultTTL:           time.Minute,
		StaleTTL:             0,
		RefreshTimeout:       DefaultRefreshTimeout,
		Singleflight:         new(true),
		MaxBodySize:          10 * 1024 * 1024,
		MaxEntries:           new(DefaultMaxEntries),
		ETag:                 new(true),
		LastModified:         new(true),
		Vary:                 []string{httpx.HeaderAccept, httpx.HeaderAcceptEncoding, httpx.HeaderAcceptLanguage},
		ExcludedPaths:        []string{},
		IncludedPaths:        []string{},
		StatusCodes:          []int{200, 201, 204, 301, 302, 304, 307, 308},
		RespectOrigin:        new(true),
		CachePrivate:         new(false),
		CacheSetCookie:       new(false),
		BypassRequestHeaders: []string{},
		HeaderStyle:          HeaderStyleStandard,
		CacheName:            DefaultCacheName,
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.CacheControl != "" {
		d.CacheControl = c.CacheControl
	}
	if c.DefaultTTL != 0 {
		d.DefaultTTL = c.DefaultTTL
	}
	if c.StaleTTL != 0 {
		d.StaleTTL = c.StaleTTL
	}
	if c.RefreshTimeout != 0 {
		d.RefreshTimeout = c.RefreshTimeout
	}
	if c.Singleflight != nil {
		d.Singleflight = zconfig.ClonePtr(c.Singleflight)
	}
	if c.MaxBodySize != 0 {
		d.MaxBodySize = c.MaxBodySize
	}
	if c.MaxEntries != nil {
		d.MaxEntries = zconfig.ClonePtr(c.MaxEntries)
	}
	if c.ETag != nil {
		d.ETag = zconfig.ClonePtr(c.ETag)
	}
	if c.LastModified != nil {
		d.LastModified = zconfig.ClonePtr(c.LastModified)
	}
	if c.Vary != nil {
		d.Vary = slices.Clone(c.Vary)
	}
	if c.CacheAuthenticated != nil {
		d.CacheAuthenticated = zconfig.ClonePtr(c.CacheAuthenticated)
	}
	if c.BypassRequestHeaders != nil {
		d.BypassRequestHeaders = slices.Clone(c.BypassRequestHeaders)
	}
	if c.Store != nil {
		d.Store = c.Store
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.StatusCodes != nil {
		d.StatusCodes = slices.Clone(c.StatusCodes)
	}
	if c.RespectOrigin != nil {
		d.RespectOrigin = zconfig.ClonePtr(c.RespectOrigin)
	}
	if c.CachePrivate != nil {
		d.CachePrivate = zconfig.ClonePtr(c.CachePrivate)
	}
	if c.CacheSetCookie != nil {
		d.CacheSetCookie = zconfig.ClonePtr(c.CacheSetCookie)
	}
	if c.CacheStatusHeader != nil {
		d.CacheStatusHeader = zconfig.ClonePtr(c.CacheStatusHeader)
	}
	if c.HeaderStyle != "" {
		d.HeaderStyle = c.HeaderStyle
	}
	if c.CacheName != "" {
		d.CacheName = c.CacheName
	}
	return d
}
