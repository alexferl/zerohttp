package recover

import (
	"log/slog"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Config allows customization of panic recovery
type Config struct {
	// Logger is the logger used to report recovered panics.
	// Default: nil (slog.Default() is used)
	Logger *slog.Logger

	// StackSize is the maximum size of the stack trace in bytes.
	// Default: 4KB
	StackSize int64

	// EnableStackTrace determines if stack traces should be included.
	// Use a pointer to distinguish between "not set" and "explicitly false".
	// Default: true
	EnableStackTrace *bool

	// RequestIDHeader is the fallback header name for the request ID. The
	// requestid middleware's context value takes precedence when present.
	// Default: "X-Request-Id"
	RequestIDHeader string
}

// DefaultConfig returns the default panic recovery configuration
func DefaultConfig() Config {
	return Config{
		StackSize:        4 << 10, // 4KB
		EnableStackTrace: new(true),
		RequestIDHeader:  "X-Request-Id",
	}
}

// WithDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) WithDefaults() Config {
	d := DefaultConfig()
	if c.Logger != nil {
		d.Logger = c.Logger
	}
	if c.StackSize != 0 {
		d.StackSize = c.StackSize
	}
	if c.EnableStackTrace != nil {
		d.EnableStackTrace = zconfig.ClonePtr(c.EnableStackTrace)
	}
	if c.RequestIDHeader != "" {
		d.RequestIDHeader = c.RequestIDHeader
	}
	return d
}
