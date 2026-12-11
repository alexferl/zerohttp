package timeout

import (
	"net/http"
	"slices"
	"time"
)

// Config allows customization of request timeout behavior
type Config struct {
	// Duration for the request.
	// Default: 30 seconds
	Duration time.Duration

	// StatusCode to return on timeout.
	// Default: 504 (Gateway Timeout)
	StatusCode int

	// Message to write on timeout.
	// Default: "" (empty)
	Message string

	// ExcludedPaths contains paths that skip timeout enforcement.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where timeout is explicitly applied.
	// If set, timeout will only be enforced for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, timeout applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default values for timeout configuration.
func DefaultConfig() Config {
	return Config{
		Duration:      30 * time.Second,
		StatusCode:    http.StatusGatewayTimeout,
		Message:       "",
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Duration != 0 {
		d.Duration = c.Duration
	}
	if c.StatusCode != 0 {
		d.StatusCode = c.StatusCode
	}
	if c.Message != "" {
		d.Message = c.Message
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
