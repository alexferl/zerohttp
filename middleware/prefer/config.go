package prefer

import "net/http"

// Config allows customization of Prefer middleware behavior.
type Config struct {
	// ExcludedPaths contains paths to skip parsing.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where parsing is explicitly applied.
	// If set, the Prefer header is only parsed for paths matching these patterns.
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// ExcludedFunc is a custom function to determine if parsing should be
	// skipped for a request.
	ExcludedFunc func(r *http.Request) bool
}

// DefaultConfig contains the default values for Prefer configuration.
var DefaultConfig = Config{
	ExcludedPaths: []string{},
	IncludedPaths: []string{},
	ExcludedFunc:  nil,
}
