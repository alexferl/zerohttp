// Package metrics provides [Prometheus]-compatible metrics collection with zero external dependencies.
//
// The metrics system provides counters, gauges, and histograms that can be used
// throughout your application. Metrics are automatically collected for HTTP
// requests when enabled.
//
// # Quick Start
//
// Metrics are opt-in. Enable them explicitly; they are then exposed at /metrics
// on a separate server bound to localhost:9090 by default:
//
//	app := zh.New(zh.Config{
//	    Metrics: metrics.Config{Enabled: new(true)},
//	})
//
//	// Access metrics in handlers
//	app.GET("/orders", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
//	    reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))
//	    counter := reg.Counter("orders_total", "status")
//	    counter.WithLabelValues("completed").Inc()
//	    return zh.Render.JSON(w, http.StatusOK, order)
//	})
//
// # Metric Types
//
// Counter - Monotonically increasing values:
//
//	counter := reg.Counter("requests_total", "endpoint", "status")
//	counter.WithLabelValues("/api/users", "200").Inc()
//
// Gauge - Values that can go up or down:
//
//	gauge := reg.Gauge("active_connections", "service")
//	gauge.WithLabelValues("api").Set(42)
//
// Histogram - Sample observations into buckets:
//
//	hist := reg.Histogram("request_duration_seconds",
//	    []float64{0.01, 0.05, 0.1, 0.5, 1, 5},
//	    "endpoint")
//	hist.WithLabelValues("/api/users").Observe(0.045)
//
// Counters accept positive fractional increments and ignore negative, NaN, and
// infinite values. Gauges round to the nearest 0.001 and ignore NaN and
// infinite values. Histograms ignore negative, NaN, and infinite observations.
//
// # Registration
//
// The first registration of a name fixes its type, label names, histogram
// buckets, and HELP text. Later calls with the same schema return the existing
// series. A name used by another type or registered with different labels or
// buckets panics.
//
// Use [Registry.RegisterCounter], [Registry.RegisterGauge], or
// [Registry.RegisterHistogram] to supply HELP text and report conflicts as
// errors instead of panicking. They return [ErrDuplicateMetric],
// [ErrMetricTypeConflict], [ErrLabelMismatch], or [ErrBucketMismatch].
// [MetricFamily] values returned by [Registry.Gather] carry the registered HELP
// text and label names.
//
// # Cardinality
//
// [RegistryConfig.MaxCardinality] bounds the unique label combinations per
// metric. Once a metric reaches the limit, new combinations are dropped and
// their handles are no-ops. Existing series are never evicted, so handles
// returned earlier remain valid.
//
// # Configuration
//
// Customize metrics behavior:
//
//	app := zh.New(zh.Config{
//	    Metrics: metrics.Config{
//	        Enabled:      new(true),
//	        Endpoint:     "/metrics",
//	        ExcludedPaths: []string{"/health", "/readyz"},
//	        CustomLabels: func(r *http.Request) map[string]string {
//	            return map[string]string{
//	                "tenant": r.Header.Get("X-Tenant-ID"),
//	            }
//	        },
//	    },
//	})
//
// # Sharing the Registry
//
// Server.Metrics returns the application registry after construction, so
// background components can share it. When metrics are disabled, it returns a
// no-op registry, so callers do not need a nil check:
//
//	app := zh.New(zh.Config{Metrics: metrics.Config{Enabled: new(true)}})
//	worker := NewWorker(app.Metrics())
//
// To supply a registry before constructing the server, set [Config.Registry].
// The caller owns that registry.
//
// # Safe Registry
//
// Use [SafeRegistry] to handle cases where metrics might be disabled:
//
//	reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))
//	// Works even if metrics are disabled - becomes a no-op
//
// # Path Labels
//
// When the middleware runs on a zerohttp server, paths are labeled by their
// registered route pattern (e.g. "/users/{id}" for "/users/42"), keeping label
// cardinality low. Implicit HEAD requests use their GET route's pattern,
// auto-generated OPTIONS and 405 responses use the path's route pattern, and
// requests that match no route (404s) use [UnmatchedPathLabel] instead of the
// raw path. Set [Config.RoutePattern] to override the resolver.
//
// # Built-in HTTP Metrics
//
// The following metrics are collected automatically:
//   - http_requests_total - Total requests by method, status, path
//   - http_request_duration_seconds - Request latency distribution
//   - http_request_size_bytes - Request body size distribution
//   - http_response_size_bytes - Response body size distribution
//   - http_requests_in_flight - Currently processing requests
//
// [Prometheus]: https://prometheus.io/
package metrics
