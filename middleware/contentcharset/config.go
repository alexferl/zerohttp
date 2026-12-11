package contentcharset

import "slices"

// Config allows customization of allowed charsets
type Config struct {
	// Charsets is a list of allowed character encodings.
	// An empty string allows requests with no charset specified.
	// Default: ["utf-8", ""]
	Charsets []string
}

// DefaultConfig returns the default values for content charset configuration.
func DefaultConfig() Config {
	return Config{
		Charsets: []string{"utf-8", ""}, // Default allows UTF-8 and no charset
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Charsets != nil {
		d.Charsets = slices.Clone(c.Charsets)
	}
	return d
}
