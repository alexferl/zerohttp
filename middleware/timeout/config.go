package timeout

import (
	"log/slog"
	"net/http"
	"slices"
	"time"
)

// Config allows customization of request timeout behavior
type Config struct {
	// Duration for the request. Must be positive.
	// Default: 30 seconds
	Duration time.Duration

	// StatusCode to return on timeout. Must be in the 400-599 range.
	// Default: 504 (Gateway Timeout)
	StatusCode int

	// Message to write on timeout.
	// Default: "" (empty)
	Message string

	// MaxBufferSize is the maximum number of response body bytes buffered
	// before the response is flushed to the client. Flushing commits the
	// status and headers, so a later timeout can no longer replace the
	// response with a 504. Set to a negative value to buffer without limit.
	// Default: 1MB
	MaxBufferSize int64

	// Logger receives panics that occur after the timeout response was
	// returned. Before the timeout, panics propagate to the caller as usual.
	// Default: nil (slog.Default() is used)
	Logger *slog.Logger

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

// DefaultBufferSize is the default maximum number of response body bytes
// buffered by the timeout middleware.
const DefaultBufferSize = 1024 * 1024

// DefaultConfig returns the default values for timeout configuration.
func DefaultConfig() Config {
	return Config{
		Duration:      30 * time.Second,
		StatusCode:    http.StatusGatewayTimeout,
		Message:       "",
		MaxBufferSize: DefaultBufferSize,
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
	if c.MaxBufferSize != 0 {
		d.MaxBufferSize = c.MaxBufferSize
	}
	if c.Logger != nil {
		d.Logger = c.Logger
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}

// validateConfig rejects values that would make timeout behavior undefined.
func validateConfig(c Config) {
	if c.Duration <= 0 {
		panic("timeout: duration must be positive")
	}
	if c.StatusCode < http.StatusBadRequest || c.StatusCode > 599 {
		panic("timeout: status code must be in the 400-599 range")
	}
}
