package setheader

import "maps"

// Config allows customization of response headers
type Config struct {
	// Headers is a map of header key-value pairs to set.
	// Default: {} (empty map)
	Headers map[string]string
}

// DefaultConfig returns the default values for set header configuration.
func DefaultConfig() Config {
	return Config{
		Headers: make(map[string]string),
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
	return d
}
