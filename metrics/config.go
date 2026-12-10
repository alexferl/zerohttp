package metrics

import "net/http"

// Config allows customization of metrics behavior.
type Config struct {
	// Enabled determines if metrics are collected.
	// nil = use default (disabled), true = enabled, false = disabled
	// Default: nil (disabled)
	Enabled *bool

	// Registry, if set and metrics are enabled, is used instead of creating a
	// new registry. The caller owns the registry. This allows components
	// constructed outside the HTTP request path, such as background workers
	// and SSE broadcasters, to share the application's registry.
	// Default: nil (a new registry is created when enabled).
	Registry Registry

	// Endpoint is the path where metrics are exposed.
	// Default: "/metrics"
	Endpoint string

	// ServerAddr is the address for a dedicated metrics server.
	// Metrics are served on a separate port bound to localhost for security,
	// preventing exposure of internal metrics to the public internet.
	// Set to empty string (via new("")) to serve metrics on the main application server (not recommended).
	// Default: "localhost:9090"
	ServerAddr *string

	// DurationBuckets defines histogram buckets for request duration (seconds).
	// Default: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}
	DurationBuckets []float64

	// SizeBuckets defines histogram buckets for request/response size (bytes).
	// Default: []float64{100, 1000, 10000, 100000, 1000000, 10000000}
	SizeBuckets []float64

	// ExcludedPaths are paths to exclude from metrics (e.g., health checks).
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// When metrics are served on the main server (ServerAddr is explicitly
	// empty), zerohttp excludes the configured Endpoint automatically.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where metrics collection is explicitly applied.
	// If set, metrics will only be collected for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, metrics collection applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// PathLabelFunc transforms path for labeling (e.g., normalize IDs).
	// Default: identity function (path used as-is)
	PathLabelFunc func(path string) string

	// RoutePattern resolves a concrete request path to its registered route
	// pattern, e.g. "/users/{id}" for "/users/42". When set, it takes
	// precedence over PathLabelFunc. HEAD requests fall back to the GET
	// pattern, and requests that match no route use UnmatchedPathLabel.
	// Default: nil
	RoutePattern func(method, path string) (string, bool)

	// CustomLabels allows adding user-defined labels to all metrics.
	// Called per-request to extract dynamic labels.
	// Default: nil
	CustomLabels func(r *http.Request) map[string]string
}

// DefaultConfig contains default values for metrics configuration.
var DefaultConfig = Config{
	Endpoint:        "/metrics",
	ServerAddr:      new("localhost:9090"),
	DurationBuckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	SizeBuckets:     []float64{100, 1000, 10000, 100000, 1000000, 10000000},
	ExcludedPaths:   []string{},
	IncludedPaths:   []string{},
	PathLabelFunc:   func(p string) string { return p },
}
