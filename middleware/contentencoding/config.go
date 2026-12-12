package contentencoding

import (
	"slices"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// Config allows customization of allowed content encodings
type Config struct {
	// Encodings is a list of allowed content encodings (gzip, deflate, br, etc.).
	// The identity encoding is always allowed. An explicit empty list allows
	// only identity.
	// Default: [gzip, deflate]
	Encodings []string

	// ExcludedPaths contains paths that skip content encoding validation.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where content encoding validation is explicitly applied.
	// If set, validation will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, validation applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default values for content encoding configuration.
func DefaultConfig() Config {
	return Config{
		Encodings:     []string{httpx.ContentEncodingGzip, httpx.ContentEncodingDeflate},
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Encodings != nil {
		d.Encodings = slices.Clone(c.Encodings)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
