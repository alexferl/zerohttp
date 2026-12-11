package basicauth

import (
	"maps"
	"slices"
)

// Config allows customization of basic authentication
type Config struct {
	// Realm is the authentication realm.
	// Default: "Restricted"
	Realm string

	// Credentials is a map of username -> password
	Credentials map[string]string

	// Validator is a custom function to validate credentials (optional)
	Validator func(username, password string) bool

	// ExcludedPaths contains paths that skip basic auth.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where basic auth is explicitly applied.
	// If set, basic auth will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, basic auth applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default basic authentication configuration
func DefaultConfig() Config {
	return Config{
		Realm:         "Restricted",
		Credentials:   nil,
		Validator:     nil,
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Realm != "" {
		d.Realm = c.Realm
	}
	if c.Credentials != nil {
		d.Credentials = maps.Clone(c.Credentials)
	}
	if c.Validator != nil {
		d.Validator = c.Validator
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
