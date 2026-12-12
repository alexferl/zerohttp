package ratelimit

import (
	"context"
	"net/http"
	"slices"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/storage"
)

// Limit describes the rate limit applied to a single Store operation.
// It lets stateless stores evaluate requests with the middleware's
// configuration instead of duplicating it.
type Limit struct {
	Rate      int
	Window    time.Duration
	Algorithm Algorithm
}

// CheckRequest is the input to [Store.CheckAndRecord].
type CheckRequest struct {
	// Key identifies the client or resource being limited.
	Key string

	// Now is the time used to evaluate the window.
	Now time.Time

	// Limit is the middleware's rate limit configuration.
	Limit Limit
}

// CheckResult is the outcome of [Store.CheckAndRecord].
type CheckResult struct {
	// Allowed reports whether the request may proceed.
	Allowed bool

	// Remaining is the number of requests left in the current window.
	Remaining int

	// Reset is the time at which the current limit resets.
	Reset time.Time
}

// Store defines the interface for rate limit storage backends.
//
// A rate-limit store is not a key-value RecordStore; it evaluates requests
// with its own state. It shares the storage.Closer lifecycle contract with the
// cache and idempotency stores. The middleware never calls Close: the caller
// that created the store owns it and calls Close once, after in-flight
// requests. The store created internally by New is in-memory and its Close is
// a no-op.
type Store interface {
	// CheckAndRecord checks if the request is allowed and records the attempt.
	// A non-nil error means the store could not evaluate the request; the
	// middleware applies Config.FailOpen to decide the response.
	CheckAndRecord(ctx context.Context, req CheckRequest) (CheckResult, error)

	storage.Closer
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

// validateAlgorithm panics for algorithms the store does not implement.
func validateAlgorithm(algorithm Algorithm) {
	switch algorithm {
	case TokenBucket, SlidingWindow, FixedWindow:
	default:
		panic("ratelimit: unknown algorithm " + string(algorithm))
	}
}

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
	// Rate is requests per window. It must be positive; New panics otherwise.
	// A zero value uses the default.
	// Default: 100
	Rate int

	// Window is the time window duration. It must be positive; New panics
	// otherwise. A zero value uses the default.
	// Default: 1 minute
	Window time.Duration

	// Algorithm to use.
	// Default: TokenBucket
	Algorithm Algorithm

	// KeyExtractor function to get rate limit key.
	// Keys longer than 256 bytes are hashed before they reach the store or
	// metrics.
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
	// in-memory store. Set to 0 for unlimited (not recommended). Negative
	// values are rejected at construction.
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 10000
	MaxKeys *int

	// FailOpen controls behavior when Store.CheckAndRecord returns an error.
	// If true, the request is allowed. If false, the middleware responds with
	// 503 Service Unavailable so store failures are distinguishable from
	// rate limit denials.
	// Use a pointer to distinguish between "not set" and an explicit false.
	// Default: false
	FailOpen *bool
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
		FailOpen:       new(false),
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
	if c.FailOpen != nil {
		d.FailOpen = zconfig.ClonePtr(c.FailOpen)
	}
	return d
}
