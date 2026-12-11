package circuitbreaker

import (
	"net/http"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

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
	// Default: r.URL.Path (per-endpoint circuit breaker)
	KeyExtractor func(*http.Request) string

	// OpenStatusCode is the status code to return when circuit is open.
	// Default: 503 (Service Unavailable)
	OpenStatusCode int

	// OpenMessage is the message to return when circuit is open.
	// Default: "Service temporarily unavailable"
	OpenMessage string

	// MaxKeys limits the number of per-key circuits retained in memory.
	// Closed circuits are evicted first; if every circuit is open or half-open,
	// the oldest is evicted as a last resort. Set to 0 for unlimited (not
	// recommended with user-controlled keys). Use a pointer to distinguish
	// between "not set" and an explicit 0.
	// Default: 1000
	MaxKeys *int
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
	return d
}
