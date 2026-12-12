package reverseproxy

import (
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// LoadBalancerAlgorithm defines the load balancing strategy
type LoadBalancerAlgorithm string

const (
	// RoundRobin cycles through backends in order
	RoundRobin LoadBalancerAlgorithm = "round_robin"
	// Random picks a random backend
	Random LoadBalancerAlgorithm = "random"
	// LeastConnections routes to backend with fewest active connections
	LeastConnections LoadBalancerAlgorithm = "least_connections"
)

// Backend represents a single upstream server
type Backend struct {
	// Target is the upstream URL (e.g., "http://localhost:8081")
	Target string

	// Weight is used for weighted load balancing.
	// A zero or unset weight uses 1. Must not be negative.
	// Default: 1
	Weight int

	// Healthy indicates if the backend is currently healthy.
	// Use a pointer to distinguish between "not set" and "explicitly false".
	// Default: true
	Healthy *bool
}

// RewriteRule defines a path rewrite pattern
type RewriteRule struct {
	// Pattern is a glob pattern to match (e.g., "/api/v1/*").
	// * matches any characters, including "/", so it spans path segments.
	Pattern string

	// Replacement is the replacement path (e.g., "/api/v2/$1").
	// Use $1, $2, or ${1} to reference glob captures. A literal '$' is written
	// as "$$"; a non-numeric suffix after a capture is kept as literal text,
	// so "$1_cache" appends "_cache" to capture 1.
	Replacement string
}

// Config allows customization of reverse proxy behavior
type Config struct {
	// Target is a single upstream URL (use this OR Targets, not both).
	// It must be an absolute http or https URL.
	// Example: "http://localhost:8081"
	// Default: ""
	Target string

	// Targets is a list of backends for load balancing (use this OR Target, not both).
	// Each backend target must be an absolute http or https URL.
	// Default: []
	Targets []Backend

	// LoadBalancer specifies the algorithm for multiple targets.
	// Must be RoundRobin, Random, or LeastConnections.
	// Default: RoundRobin
	LoadBalancer LoadBalancerAlgorithm

	// HealthCheckInterval is how often to check backend health (0 = disabled).
	// Must not be negative.
	// Default: 0 (disabled)
	HealthCheckInterval time.Duration

	// HealthCheckTimeout is the timeout for health check requests.
	// A zero or negative value means no timeout; the check is bounded only by
	// the proxy lifecycle context.
	// Default: 0 (no timeout)
	HealthCheckTimeout time.Duration

	// HealthCheckPath is the path to use for health checks.
	// Default: "/"
	HealthCheckPath string

	// StripPrefix removes this prefix from the request path before proxying.
	// Example: "/api/v1" -> request to "/api/v1/users" becomes "/users".
	// Default: "" (no stripping)
	StripPrefix string

	// AddPrefix adds this prefix to the request path after stripping.
	// Example: "/v2" -> request to "/users" becomes "/v2/users".
	// Default: "" (no prefix added)
	AddPrefix string

	// Rewrites is a list of path rewrite rules.
	// Example: [{Pattern: "/old/*", Replacement: "/new/$1"}].
	// Default: []
	Rewrites []RewriteRule

	// SetHeaders are headers to add/set on the outgoing request.
	// Default: {}
	SetHeaders map[string]string

	// RemoveHeaders are header names to remove from the outgoing request.
	// Default: []
	RemoveHeaders []string

	// ForwardHeaders automatically adds X-Forwarded-* headers.
	// X-Forwarded-For: Client IP
	// X-Forwarded-Proto: Original protocol (http/https)
	// X-Forwarded-Host: Original host header.
	// Client-supplied X-Forwarded-For, X-Forwarded-Host, X-Forwarded-Proto,
	// and Forwarded headers are stripped and replaced, so clients cannot spoof
	// them.
	// Use a pointer to distinguish between "not set" and "explicitly false".
	// Default: true
	ForwardHeaders *bool

	// ErrorHandler is called when the proxy encounters an error.
	// If nil, a default error handler is used.
	// Default: nil (uses default error handler)
	ErrorHandler func(http.ResponseWriter, *http.Request, error)

	// FallbackHandler is called when all backends are unavailable.
	// If nil, the ErrorHandler is used with a "Service Unavailable" error.
	// Default: nil
	FallbackHandler http.Handler

	// Transport allows customizing the HTTP transport.
	// If nil, http.DefaultTransport is used.
	// Default: nil (uses http.DefaultTransport)
	Transport http.RoundTripper

	// FlushInterval specifies the flush interval for streaming responses.
	// If 0, no periodic flushing.
	// Default: 0
	FlushInterval time.Duration

	// ModifyRequest allows customizing the outgoing request.
	// Called after all other modifications (strip/add prefix, headers, etc.).
	// Default: nil
	ModifyRequest func(*http.Request)

	// ModifyResponse allows customizing the response before it's written.
	// Return an error to trigger the error handler.
	// Default: nil
	ModifyResponse func(*http.Response) error

	// ExcludedPaths contains paths that skip reverse proxying.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where reverse proxying is explicitly applied.
	// If set, reverse proxying will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, reverse proxying applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns sensible defaults
func DefaultConfig() Config {
	return Config{
		LoadBalancer:    RoundRobin,
		HealthCheckPath: "/",
		StripPrefix:     "",
		AddPrefix:       "",
		Rewrites:        []RewriteRule{},
		SetHeaders:      map[string]string{},
		RemoveHeaders:   []string{},
		ForwardHeaders:  new(true),
		ExcludedPaths:   []string{},
		IncludedPaths:   []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Target != "" {
		d.Target = c.Target
	}
	if c.Targets != nil {
		d.Targets = slices.Clone(c.Targets)
		for i := range d.Targets {
			d.Targets[i].Healthy = zconfig.ClonePtr(d.Targets[i].Healthy)
			if d.Targets[i].Weight == 0 {
				d.Targets[i].Weight = 1
			}
		}
	}
	if c.LoadBalancer != "" {
		d.LoadBalancer = c.LoadBalancer
	}
	if c.HealthCheckInterval != 0 {
		d.HealthCheckInterval = c.HealthCheckInterval
	}
	if c.HealthCheckTimeout != 0 {
		d.HealthCheckTimeout = c.HealthCheckTimeout
	}
	if c.HealthCheckPath != "" {
		d.HealthCheckPath = c.HealthCheckPath
	}
	if c.StripPrefix != "" {
		d.StripPrefix = c.StripPrefix
	}
	if c.AddPrefix != "" {
		d.AddPrefix = c.AddPrefix
	}
	if c.Rewrites != nil {
		d.Rewrites = slices.Clone(c.Rewrites)
	}
	if c.SetHeaders != nil {
		d.SetHeaders = maps.Clone(c.SetHeaders)
	}
	if c.RemoveHeaders != nil {
		d.RemoveHeaders = slices.Clone(c.RemoveHeaders)
	}
	if c.ForwardHeaders != nil {
		d.ForwardHeaders = zconfig.ClonePtr(c.ForwardHeaders)
	}
	if c.ErrorHandler != nil {
		d.ErrorHandler = c.ErrorHandler
	}
	if c.FallbackHandler != nil {
		d.FallbackHandler = c.FallbackHandler
	}
	if c.Transport != nil {
		d.Transport = c.Transport
	}
	if c.FlushInterval != 0 {
		d.FlushInterval = c.FlushInterval
	}
	if c.ModifyRequest != nil {
		d.ModifyRequest = c.ModifyRequest
	}
	if c.ModifyResponse != nil {
		d.ModifyResponse = c.ModifyResponse
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}

// validateConfig rejects targets and options that cannot be proxied.
func validateConfig(c Config) {
	if c.Target != "" && len(c.Targets) > 0 {
		panic("reverse proxy: set either Target or Targets, not both")
	}
	if c.Target == "" && len(c.Targets) == 0 {
		panic("reverse proxy: Target or Targets is required")
	}

	switch c.LoadBalancer {
	case RoundRobin, Random, LeastConnections:
	default:
		panic("reverse proxy: unknown load balancer algorithm " + string(c.LoadBalancer))
	}
	if c.HealthCheckInterval < 0 {
		panic("reverse proxy: health check interval must not be negative")
	}
	if _, err := url.Parse(c.HealthCheckPath); err != nil {
		panic("reverse proxy: invalid health check path: " + err.Error())
	}

	if c.Target != "" {
		if err := validateTargetURL(c.Target); err != nil {
			panic("reverse proxy: invalid target URL: " + err.Error())
		}
	}
	for _, b := range c.Targets {
		if b.Weight < 0 {
			panic("reverse proxy: backend weight must not be negative")
		}
		if err := validateTargetURL(b.Target); err != nil {
			panic("reverse proxy: invalid target URL: " + err.Error())
		}
	}
}

// validateTargetURL checks that a backend target is an absolute HTTP(S) URL.
func validateTargetURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("target must use http or https")
	}
	if u.Host == "" {
		return errors.New("target must include a host")
	}
	if u.Fragment != "" {
		return errors.New("target must not include a fragment")
	}
	return nil
}
