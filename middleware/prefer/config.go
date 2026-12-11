package prefer

import (
	"net/http"
	"slices"
)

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

// DefaultConfig returns the default values for Prefer configuration.
func DefaultConfig() Config {
	return Config{
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
		ExcludedFunc:  nil,
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.ExcludedFunc != nil {
		d.ExcludedFunc = c.ExcludedFunc
	}
	return d
}
