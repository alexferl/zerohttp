package ratelimit

import (
	"context"
	"net/http"
	"slices"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Store defines the interface for rate limit storage backends.
type Store interface {
	// CheckAndRecord checks if the request is allowed and records the attempt.
	// Returns (allowed, remainingRequests, resetTime).
	CheckAndRecord(ctx context.Context, key string, now time.Time) (bool, int, time.Time)

	// Close releases resources associated with the store.
	// Returns an error if the close operation fails.
	Close() error
}

// Algorithm defines the rate limiting algorithm
type Algorithm string

const (
	// TokenBucket uses token bucket algorithm
	TokenBucket Algorithm = "token_bucket"
	// SlidingWindow uses sliding window algorithm
	SlidingWindow Algorithm = "sliding_window"
	// FixedWindow uses fixed window algorithm
	FixedWindow Algorithm = "fixed_window"
)

// HeaderStyle selects which rate limit headers are sent.
type HeaderStyle string

const (
	// HeaderStyleLegacy sends X-RateLimit-* headers.
	HeaderStyleLegacy HeaderStyle = "legacy"

	// HeaderStyleStandard sends RateLimit-* headers from the IETF draft.
	HeaderStyleStandard HeaderStyle = "standard"

	// HeaderStyleBoth sends both legacy and standard headers.
	HeaderStyleBoth HeaderStyle = "both"
)

// KeyExtractor defines a function to extract rate limit key from request
type KeyExtractor func(*http.Request) string

// Config allows customization of rate limiting behavior
type Config struct {
	// Rate is requests per window.
	// Default: 100
	Rate int

	// Window is the time window duration.
	// Default: 1 minute
	Window time.Duration

	// Algorithm to use.
	// Default: TokenBucket
	Algorithm Algorithm

	// KeyExtractor function to get rate limit key.
	// Default: IP-based
	KeyExtractor KeyExtractor

	// StatusCode to return when rate limited.
	// Default: 429
	StatusCode int

	// Message to return when rate limited.
	// Default: "Rate limit exceeded"
	Message string

	// IncludeHeaders adds rate limit headers to responses.
	// Use a pointer to distinguish between "not set" and "explicitly false".
	// Default: true
	IncludeHeaders *bool

	// HeaderStyle selects which rate limit headers are sent when
	// IncludeHeaders is true. Unknown values fall back to
	// HeaderStyleStandard.
	// Default: HeaderStyleStandard
	HeaderStyle HeaderStyle

	// PolicyName is the policy name used in the RateLimit-Policy header.
	// Default: "default"
	PolicyName string

	// ExcludedPaths contains paths to skip rate limiting.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where rate limiting is explicitly applied.
	// If set, rate limiting will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, rate limiting applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// Store is the storage backend for rate limiting.
	// If nil, a secure in-memory store is used.
	Store Store

	// MaxKeys limits the number of unique keys stored in the default
	// in-memory store. Set to 0 for unlimited (not recommended).
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 10000
	MaxKeys *int
}

// DefaultConfig returns the default values for rate limit configuration.
// The default KeyExtractor is IP-based (via ratelimit.IPKeyExtractor).
func DefaultConfig() Config {
	return Config{
		Rate:           100,
		Window:         time.Minute,
		Algorithm:      TokenBucket,
		KeyExtractor:   nil, // Uses ratelimit.IPKeyExtractor() by default
		StatusCode:     http.StatusTooManyRequests,
		Message:        "Rate limit exceeded",
		IncludeHeaders: new(true),
		HeaderStyle:    HeaderStyleStandard,
		PolicyName:     "default",
		ExcludedPaths:  []string{},
		IncludedPaths:  []string{},
		MaxKeys:        new(DefaultMaxKeys),
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Rate != 0 {
		d.Rate = c.Rate
	}
	if c.Window != 0 {
		d.Window = c.Window
	}
	if c.Algorithm != "" {
		d.Algorithm = c.Algorithm
	}
	if c.KeyExtractor != nil {
		d.KeyExtractor = c.KeyExtractor
	}
	if c.StatusCode != 0 {
		d.StatusCode = c.StatusCode
	}
	if c.Message != "" {
		d.Message = c.Message
	}
	if c.IncludeHeaders != nil {
		d.IncludeHeaders = zconfig.ClonePtr(c.IncludeHeaders)
	}
	if c.HeaderStyle != "" {
		d.HeaderStyle = c.HeaderStyle
	}
	if c.PolicyName != "" {
		d.PolicyName = c.PolicyName
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.Store != nil {
		d.Store = c.Store
	}
	if c.MaxKeys != nil {
		d.MaxKeys = zconfig.ClonePtr(c.MaxKeys)
	}
	return d
}
