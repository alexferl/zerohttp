package requestbodysize

import "slices"

// Config allows customization of request size limiting.
type Config struct {
	// MaxBytes is the maximum request body size in bytes. A zero value uses
	// the default; a negative value panics.
	// Default: 1MB
	MaxBytes int64

	// ExcludedPaths contains paths that skip body size limiting.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where body size limiting is explicitly applied.
	// If set, body size limiting will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, body size limiting applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default values for request body size limiting.
func DefaultConfig() Config {
	return Config{
		MaxBytes:      1 << 20, // 1MB default
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
	}
}

// WithDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) WithDefaults() Config {
	d := DefaultConfig()
	if c.MaxBytes != 0 {
		d.MaxBytes = c.MaxBytes
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
