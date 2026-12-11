package contentencoding

import "go.zerohttp.dev/zerohttp/v2/httpx"

// Config allows customization of allowed content encodings
type Config struct {
	// Encodings is a list of allowed content encodings (gzip, deflate, br, etc.).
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

// DefaultConfig contains the default values for content encoding configuration.
var DefaultConfig = Config{
	Encodings:     []string{httpx.ContentEncodingGzip, httpx.ContentEncodingDeflate},
	ExcludedPaths: []string{},
	IncludedPaths: []string{},
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig
	if c.Encodings != nil {
		d.Encodings = c.Encodings
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = c.ExcludedPaths
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = c.IncludedPaths
	}
	return d
}
