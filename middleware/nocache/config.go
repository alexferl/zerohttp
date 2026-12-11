package nocache

import (
	"maps"
	"net/http"
	"slices"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

var Epoch = time.Unix(0, 0).UTC().Format(http.TimeFormat)

// DefaultHeaders returns the default no-cache headers.
func DefaultHeaders() map[string]string {
	return map[string]string{
		httpx.HeaderExpires:       Epoch,
		httpx.HeaderCacheControl:  "no-cache, no-store, no-transform, must-revalidate, private, max-age=0",
		httpx.HeaderPragma:        httpx.CacheControlNoCache,
		httpx.HeaderXAccelExpires: "0",
	}
}

// DefaultETagHeaders returns the default ETag headers to delete.
func DefaultETagHeaders() []string {
	return []string{
		httpx.HeaderETag,
		httpx.HeaderIfModifiedSince,
		httpx.HeaderIfMatch,
		httpx.HeaderIfNoneMatch,
		httpx.HeaderIfRange,
		httpx.HeaderIfUnmodifiedSince,
	}
}

// Config allows customization of the set/deleted headers
type Config struct {
	// Headers to set for no-cache.
	// Default: no-cache headers (Expires, Cache-Control, Pragma, X-Accel-Expires)
	Headers map[string]string

	// ETagHeaders are headers to delete.
	// Default: ETag-related headers
	ETagHeaders []string

	// ExcludedPaths contains paths that skip no-cache handling.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where no-cache handling is explicitly applied.
	// If set, only matching paths are processed.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default values for no-cache configuration.
func DefaultConfig() Config {
	return Config{
		Headers:       DefaultHeaders(),
		ETagHeaders:   DefaultETagHeaders(),
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Headers != nil {
		d.Headers = maps.Clone(c.Headers)
	}
	if c.ETagHeaders != nil {
		d.ETagHeaders = slices.Clone(c.ETagHeaders)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
