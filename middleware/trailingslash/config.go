package trailingslash

import "net/http"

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
	// Default: RedirectAction
	Action Action

	// PreferTrailingSlash determines if URLs should have trailing slashes.
	// Default: false
	PreferTrailingSlash bool

	// RedirectCode for redirects.
	// Default: 301 (Moved Permanently)
	RedirectCode int
}

// DefaultConfig returns the default values for trailing slash configuration.
func DefaultConfig() Config {
	return Config{
		Action:              RedirectAction,
		PreferTrailingSlash: false, // Most APIs prefer no trailing slash
		RedirectCode:        http.StatusMovedPermanently,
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
	return d
}
