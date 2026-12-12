package servertiming

import (
	"net/http"
	"slices"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Config allows customization of Server-Timing middleware behavior.
type Config struct {
	// IncludeTotal adds a "total" metric measuring the time spent in the
	// handler chain. Use a pointer to distinguish between "not set" and
	// "explicitly set to false".
	// Default: true
	IncludeTotal *bool

	// MaxBufferSize is the maximum number of response body bytes buffered so
	// the Server-Timing header can include metrics recorded during the
	// handler. When a response exceeds this size, the header is finalized with
	// the metrics collected so far and the remaining body passes through.
	// Nil uses the default; an explicit 0 buffers without limit; a negative
	// value panics.
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 1MB
	MaxBufferSize *int64

	// ExcludedPaths contains paths to skip timing.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where timing is explicitly applied.
	// If set, timing only applies to paths matching these patterns.
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// ExcludedFunc is a custom function to determine if timing should be
	// skipped for a request.
	ExcludedFunc func(r *http.Request) bool
}

// DefaultConfig returns the default values for Server-Timing configuration.
func DefaultConfig() Config {
	return Config{
		IncludeTotal:  new(true),
		MaxBufferSize: new(int64(1024 * 1024)), // 1MB
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
		ExcludedFunc:  nil,
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.IncludeTotal != nil {
		d.IncludeTotal = zconfig.ClonePtr(c.IncludeTotal)
	}
	if c.MaxBufferSize != nil {
		d.MaxBufferSize = zconfig.ClonePtr(c.MaxBufferSize)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.ExcludedFunc != nil {
		d.ExcludedFunc = c.ExcludedFunc
	}
	return d
}
