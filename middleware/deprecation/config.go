package deprecation

import (
	"net/http"
	"time"
)

// Config allows customization of deprecation middleware behavior.
type Config struct {
	// Deprecation is when the resource was deprecated. A zero value omits the
	// Deprecation header. The header value is a Structured Field Date.
	// Default: zero
	Deprecation time.Time

	// Sunset is when the resource is expected to become unavailable. A zero
	// value omits the Sunset header. The header value is an HTTP-date.
	// Default: zero
	Sunset time.Time

	// Link is an optional URL with more information about the deprecation.
	// When set, a Link header with rel="deprecation" is added.
	// Default: ""
	Link string

	// ExcludedPaths contains paths to skip.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where the headers are explicitly applied.
	// If set, headers are only added to paths matching these patterns.
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// ExcludedFunc is a custom function to determine if headers should be
	// skipped for a request.
	ExcludedFunc func(r *http.Request) bool
}

// DefaultConfig contains the default values for deprecation configuration.
var DefaultConfig = Config{
	ExcludedPaths: []string{},
	IncludedPaths: []string{},
	ExcludedFunc:  nil,
}
