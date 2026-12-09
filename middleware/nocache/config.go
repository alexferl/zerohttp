package nocache

import (
	"net/http"
	"time"

	"github.com/alexferl/zerohttp/httpx"
)

var Epoch = time.Unix(0, 0).UTC().Format(http.TimeFormat)

var DefaultHeaders = map[string]string{
	httpx.HeaderExpires:       Epoch,
	httpx.HeaderCacheControl:  "no-cache, no-store, no-transform, must-revalidate, private, max-age=0",
	httpx.HeaderPragma:        httpx.CacheControlNoCache,
	httpx.HeaderXAccelExpires: "0",
}

var DefaultETagHeaders = []string{
	httpx.HeaderETag,
	httpx.HeaderIfModifiedSince,
	httpx.HeaderIfMatch,
	httpx.HeaderIfNoneMatch,
	httpx.HeaderIfRange,
	httpx.HeaderIfUnmodifiedSince,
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

// DefaultConfig contains the default values for no-cache configuration.
var DefaultConfig = Config{
	Headers:       DefaultHeaders,
	ETagHeaders:   DefaultETagHeaders,
	ExcludedPaths: []string{},
	IncludedPaths: []string{},
}
