package contenttype

import (
	"slices"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// Config allows customization of allowed content types
type Config struct {
	// ContentTypes is a list of allowed content types. Each entry may be a
	// concrete media type or a wildcard pattern such as "application/*",
	// "application/*+json", or "*/*". Parameters are ignored when matching.
	// An explicit empty list rejects every request that carries a body.
	// Default: [application/json, application/x-www-form-urlencoded, multipart/form-data]
	ContentTypes []string

	// ExcludedPaths contains paths that skip content type validation.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where content type validation is explicitly applied.
	// If set, validation will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, validation applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default values for content type configuration.
func DefaultConfig() Config {
	return Config{
		ContentTypes: []string{
			httpx.MIMEApplicationJSON,
			httpx.MIMEApplicationFormURLEncoded,
			httpx.MIMEMultipartFormData,
		},
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.ContentTypes != nil {
		d.ContentTypes = slices.Clone(c.ContentTypes)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
