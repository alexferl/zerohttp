package trailingslash

import (
	"net/http"
	"slices"
)

// Action defines the action to take for trailing slash mismatches
type Action string

const (
	// RedirectAction redirects to the canonical URL (default)
	RedirectAction Action = "redirect"
	// StripAction removes trailing slash and continues processing
	StripAction Action = "strip"
	// AppendAction adds trailing slash and continues processing
	AppendAction Action = "append"
)

// Config allows customization of trailing slash handling
type Config struct {
	// Action to take when trailing slash doesn't match preference.
	// Must be RedirectAction, StripAction, or AppendAction.
	// Default: RedirectAction
	Action Action

	// PreferTrailingSlash determines if URLs should have trailing slashes.
	// Default: false
	PreferTrailingSlash bool

	// RedirectCode for redirects. It must be one of 301, 302, 303, 307, or
	// 308. RedirectAction defaults to 308, which preserves the request method
	// for non-GET requests.
	// Default: 308 (Permanent Redirect)
	RedirectCode int

	// ExcludedPaths contains paths that skip trailing slash handling.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where trailing slash handling is explicitly
	// applied. If set, handling only occurs for paths matching these patterns.
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default values for trailing slash configuration.
func DefaultConfig() Config {
	return Config{
		Action:              RedirectAction,
		PreferTrailingSlash: false, // Most APIs prefer no trailing slash
		RedirectCode:        http.StatusPermanentRedirect,
		ExcludedPaths:       []string{},
		IncludedPaths:       []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Action != "" {
		d.Action = c.Action
	}
	if c.PreferTrailingSlash {
		d.PreferTrailingSlash = true
	}
	if c.RedirectCode != 0 {
		d.RedirectCode = c.RedirectCode
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}

// validateConfig rejects unknown actions and redirect codes.
func validateConfig(c Config) {
	switch c.Action {
	case RedirectAction, StripAction, AppendAction:
	default:
		panic("trailingslash: unknown action " + string(c.Action))
	}

	switch c.RedirectCode {
	case http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusSeeOther,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect:
	default:
		panic("trailingslash: redirect code must be one of 301, 302, 303, 307, or 308")
	}
}
