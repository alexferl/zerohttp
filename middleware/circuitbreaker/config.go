package circuitbreaker

import (
	"net/http"
	"slices"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
)

// KeyExtractor extracts the circuit breaker key from a request.
type KeyExtractor func(*http.Request) string

// Config allows customization of circuit breaker behavior
type Config struct {
	// FailureThreshold is the number of consecutive failures before opening the circuit.
	// Default: 5
	FailureThreshold int

	// RecoveryTimeout is how long to wait before trying to close the circuit.
	// Default: 30s
	RecoveryTimeout time.Duration

	// SuccessThreshold is the number of consecutive successes needed to close the circuit from half-open.
	// Default: 3
	SuccessThreshold int

	// MaxHalfOpenRequests is the maximum number of concurrent requests allowed in half-open state.
	// This prevents thundering herd when service recovers.
	// Default: 1
	MaxHalfOpenRequests int

	// IsFailure determines if a response should be considered a failure.
	// Default: 5xx status codes are considered failures
	IsFailure func(*http.Request, int) bool

	// KeyExtractor extracts the circuit breaker key from the request (for per-endpoint circuits).
	// The default uses the raw request path, which is client-controlled; use
	// [RouteKeyExtractor] with the server's RoutePattern method to key circuits
	// by registered route patterns such as "/users/{id}".
	// Default: r.URL.Path (per-endpoint circuit breaker)
	KeyExtractor KeyExtractor

	// OpenStatusCode is the status code to return when circuit is open.
	// Default: 503 (Service Unavailable)
	OpenStatusCode int

	// OpenMessage is the message to return when circuit is open.
	// Default: "Service temporarily unavailable"
	OpenMessage string

	// MaxKeys limits the number of per-key circuits retained in memory.
	// Closed circuits with no requests in flight are evicted to make room;
	// open, half-open, and in-use circuits are never evicted, so a new key is
	// rejected while the table is full of live circuits. Set to 0 for
	// unlimited (not recommended with client-controlled keys). Use a pointer
	// to distinguish between "not set" and an explicit 0.
	// Default: 1000
	MaxKeys *int

	// ExcludedPaths contains paths that skip circuit breaking.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where circuit breaking is explicitly
	// applied. If set, circuit breaking will only occur for paths matching
	// these patterns.
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// RouteKeyExtractor returns a KeyExtractor that keys circuits by the resolved
// route pattern, such as "/users/{id}", instead of the raw request path.
// resolve is typically the server's RoutePattern method:
//
//	app.Use(circuitbreaker.New(circuitbreaker.Config{
//	    KeyExtractor: circuitbreaker.RouteKeyExtractor(app.RoutePattern),
//	}))
//
// Unmatched requests fall back to their decoded public request path.
func RouteKeyExtractor(resolve func(*http.Request) (string, bool)) KeyExtractor {
	if resolve == nil {
		panic("circuitbreaker: RouteKeyExtractor requires a resolver")
	}
	return func(r *http.Request) string {
		if pattern, ok := resolve(r); ok {
			return pattern
		}
		return mwutil.OriginalPath(r)
	}
}

// DefaultMaxKeys is the default maximum number of per-key circuits.
const DefaultMaxKeys = 1000

// DefaultConfig returns the default values for circuit breaker configuration.
func DefaultConfig() Config {
	return Config{
		FailureThreshold:    5,
		RecoveryTimeout:     30 * time.Second,
		SuccessThreshold:    3,
		MaxHalfOpenRequests: 1,
		IsFailure: func(r *http.Request, statusCode int) bool {
			return statusCode >= http.StatusInternalServerError // Consider 5xx as failures
		},
		KeyExtractor: func(r *http.Request) string {
			return r.URL.Path // Per-endpoint circuit breaker
		},
		OpenStatusCode: http.StatusServiceUnavailable,
		OpenMessage:    "Service temporarily unavailable",
		MaxKeys:        new(DefaultMaxKeys),
		ExcludedPaths:  []string{},
		IncludedPaths:  []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.FailureThreshold != 0 {
		d.FailureThreshold = c.FailureThreshold
	}
	if c.RecoveryTimeout != 0 {
		d.RecoveryTimeout = c.RecoveryTimeout
	}
	if c.SuccessThreshold != 0 {
		d.SuccessThreshold = c.SuccessThreshold
	}
	if c.MaxHalfOpenRequests != 0 {
		d.MaxHalfOpenRequests = c.MaxHalfOpenRequests
	}
	if c.IsFailure != nil {
		d.IsFailure = c.IsFailure
	}
	if c.KeyExtractor != nil {
		d.KeyExtractor = c.KeyExtractor
	}
	if c.OpenStatusCode != 0 {
		d.OpenStatusCode = c.OpenStatusCode
	}
	if c.OpenMessage != "" {
		d.OpenMessage = c.OpenMessage
	}
	if c.MaxKeys != nil {
		d.MaxKeys = zconfig.ClonePtr(c.MaxKeys)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
