---
title: Metrics
weight: 60
---

`metrics` provides Prometheus-compatible counters, gauges, and histograms with no external dependencies. When enabled, zerohttp collects HTTP metrics automatically.

## Enable metrics

```go
app := zh.New(zh.Config{
    Metrics: metrics.Config{
        Enabled: new(true),
    },
})
```

By default the metrics are served on a separate server at `localhost:9090/metrics`. Keeping them off the public listener avoids exposing internal labels to the internet. Set `ServerAddr` to `new("")` to serve them on the main server instead; when you do, zerohttp automatically excludes the configured `Endpoint` from the collected metrics.

## Built-in HTTP metrics

| Metric | Type | Labels |
|---|---|---|
| `http_requests_total` | Counter | method, status, path |
| `http_request_duration_seconds` | Histogram | method, status, path |
| `http_request_size_bytes` | Histogram | method, path |
| `http_response_size_bytes` | Histogram | method, status, path |
| `http_requests_in_flight` | Gauge | method, path |

Paths are labeled by registered route pattern (`/users/{id}` rather than `/users/42`) when the middleware runs on a zerohttp server, which keeps cardinality low. Implicit HEAD requests use their GET route's pattern. Requests that match no route, including 404s, auto-generated OPTIONS responses, and 405s, use the constant label `unmatched` instead of the raw path.

## Custom metrics

```go
app.GET("/orders", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

    reg.Counter("orders_total", "status").
        WithLabelValues("completed").
        Inc()

    return zh.Render.JSON(w, http.StatusOK, order)
}))
```

`SafeRegistry` returns a no-op registry when metrics are disabled, so handlers do not need nil checks. `app.Metrics()` returns the same no-op registry when metrics are disabled.

The three metric types:

```go
counter := reg.Counter("requests_total", "endpoint", "status")
counter.WithLabelValues("/api/users", "200").Inc()

gauge := reg.Gauge("active_connections", "service")
gauge.WithLabelValues("api").Set(42)

hist := reg.Histogram("request_duration_seconds",
    []float64{0.01, 0.05, 0.1, 0.5, 1, 5},
    "endpoint")
hist.WithLabelValues("/api/users").Observe(0.045)
```

Counters accept positive fractional increments and are stored to the nearest
0.001; negative, NaN, and infinite increments are ignored. Gauges round to the
nearest 0.001 and ignore NaN and infinite values. Histograms ignore negative,
NaN, and infinite observations. Label values may contain any byte, including
NUL.

Registration is idempotent for a matching schema: the first call fixes the
label names, histogram buckets, and HELP text, and later calls with the same
name and schema return the same series. A name used by another metric type or
a different label set panics. Use the strict constructors to get an error
instead:

```go
counter, err := reg.RegisterCounter("orders_total", "Orders processed.", "status")
if err != nil {
    // errors.Is(err, metrics.ErrMetricTypeConflict), ErrDuplicateMetric,
    // ErrLabelMismatch, or ErrBucketMismatch
    return err
}
```

`MetricFamily` returned by `Gather` carries the registered HELP text and label
names alongside the type and metrics.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Enabled` | `nil` (disabled) | Turn collection on |
| `Endpoint` | `/metrics` | Metrics path |
| `ServerAddr` | `localhost:9090` | Dedicated metrics listener; `new("")` uses the main server |
| `DurationBuckets` | 5ms to 10s | Request duration histogram buckets |
| `SizeBuckets` | 100B to 10MB | Request and response size buckets |
| `ExcludedPaths` | none | Paths to skip |
| `IncludedPaths` | none | Paths to include exclusively |
| `PathLabelFunc` | identity | Transform the path label |
| `RoutePattern` | nil | Resolve requests to route patterns |
| `CustomLabels` | nil | Add per-request labels |

`ExcludedPaths` and `IncludedPaths` support exact matches, prefixes ending in `/`, and wildcards ending in `*`. Setting both panics.

## Registry control

`metrics.NewRegistry` creates a standalone registry. `metrics.RegistryConfig.MaxCardinality` limits unique label combinations per metric; the default is 1000. When the limit is reached, new combinations are dropped and their handles are no-ops. Existing series are never evicted, so handles already returned by `WithLabelValues` stay valid. Set `MaxCardinality` to 0 for unlimited (not recommended with user-controlled labels). `metrics.Handler(reg)` exposes any registry as an `http.Handler` using the Prometheus text exposition format version 0.0.4.

## API reference

[`metrics` on pkg.go.dev](https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2/metrics)
