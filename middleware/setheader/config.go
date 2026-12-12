package setheader

import (
	"maps"
	"slices"
)

// Config allows customization of response headers
type Config struct {
	// Headers is a map of header key-value pairs to set.
	// Default: {} (empty map)
	Headers map[string]string

	// ExcludedPaths contains paths that skip the header middleware.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where the header middleware is explicitly
	// applied. If set, headers are only set for paths matching these patterns.
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default values for set header configuration.
func DefaultConfig() Config {
	return Config{
		Headers:       make(map[string]string),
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
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
