package bulkhead

import (
	"net/http"
	"slices"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Config allows customization of bulkhead behavior.
type Config struct {
	// Limit is the maximum number of concurrent requests per key.
	// Default: 10
	Limit int

	// QueueSize is the maximum number of requests waiting for a slot per key.
	// Set to 0 to reject requests immediately when the limit is reached.
	// Default: 0
	QueueSize int

	// WaitTimeout bounds how long a queued request waits for a slot.
	// When zero, a queued request waits until a slot is available or the
	// request context is canceled. Ignored when QueueSize is zero.
	// Default: 0
	WaitTimeout time.Duration

	// KeyExtractor returns the limiter key for a request. Each key gets an
	// independent limit. When nil, a single global limiter is used.
	// Default: nil
	KeyExtractor func(*http.Request) string

	// MaxKeys bounds the number of per-key limiters retained in memory.
	// The least recently used limiter without in-flight or waiting requests
	// is evicted when the limit is exceeded. Busy limiters are never evicted,
	// so the registry may temporarily grow beyond this bound.
	// Default: 1000
	MaxKeys int

	// StatusCode is returned when a request is rejected.
	// Default: 503 (Service Unavailable)
	StatusCode int

	// Message is the Problem Details detail returned when a request is rejected.
	// Default: "Service unavailable"
	Message string

	// RetryAfter is sent in the Retry-After header when a request is rejected.
	// Set to 0 to omit the header.
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 1s
	RetryAfter *time.Duration

	// ExcludedPaths contains paths to skip the bulkhead.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Long-lived connections such as SSE or WebSockets should be excluded.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where the bulkhead is explicitly applied.
	// If set, the bulkhead only applies to paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, the bulkhead applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default values for bulkhead configuration.
func DefaultConfig() Config {
	return Config{
		Limit:         10,
		QueueSize:     0,
		WaitTimeout:   0,
		MaxKeys:       1000,
		StatusCode:    http.StatusServiceUnavailable,
		Message:       "Service unavailable",
		RetryAfter:    new(time.Second),
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Limit != 0 {
		d.Limit = c.Limit
	}
	if c.QueueSize != 0 {
		d.QueueSize = c.QueueSize
	}
	if c.WaitTimeout != 0 {
		d.WaitTimeout = c.WaitTimeout
	}
	if c.KeyExtractor != nil {
		d.KeyExtractor = c.KeyExtractor
	}
	if c.MaxKeys != 0 {
		d.MaxKeys = c.MaxKeys
	}
	if c.StatusCode != 0 {
		d.StatusCode = c.StatusCode
	}
	if c.Message != "" {
		d.Message = c.Message
	}
	if c.RetryAfter != nil {
		d.RetryAfter = zconfig.ClonePtr(c.RetryAfter)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}

// normalizeConfig clamps values to safe ranges and fills in defaults.
func normalizeConfig(c Config) Config {
	if c.Limit <= 0 {
		c.Limit = DefaultConfig().Limit
	}
	if c.QueueSize < 0 {
		c.QueueSize = 0
	}
	if c.WaitTimeout < 0 {
		c.WaitTimeout = 0
	}
	if c.MaxKeys <= 0 {
		c.MaxKeys = DefaultConfig().MaxKeys
	}
	if c.StatusCode <= 0 {
		c.StatusCode = DefaultConfig().StatusCode
	}
	if c.Message == "" {
		c.Message = DefaultConfig().Message
	}
	return c
}
