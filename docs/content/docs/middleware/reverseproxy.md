---
title: Reverse Proxy
weight: 300
---

Reverse proxy middleware with weighted load balancing and optional health
checking.

## Usage

```go
// Single upstream
app.Use(reverseproxy.New(reverseproxy.Config{
    Target: "http://localhost:8081",
}))
```

```go
// Load balancing with health checks
proxy := reverseproxy.NewProxy(reverseproxy.Config{
    Targets: []reverseproxy.Backend{
        {Target: "http://app1:8080", Weight: 3},
        {Target: "http://app2:8080", Weight: 1},
    },
    LoadBalancer:        reverseproxy.RoundRobin,
    HealthCheckInterval: 10 * time.Second,
    HealthCheckPath:     "/health",
})
app.RegisterShutdownHook("reverseproxy", func(context.Context) error {
    return proxy.Close()
})
app.Use(proxy.Handler)
```

`New` accepts the same configuration and returns only the middleware. When
health checks are enabled, use `NewProxy` so `Close` can stop them on shutdown.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Target` | "" | A single upstream URL. Use this or `Targets`, not both. Must be an absolute `http` or `https` URL. |
| `Targets` | [] | Backends for load balancing. Use this or `Target`, not both. |
| `LoadBalancer` | RoundRobin | `RoundRobin`, `Random`, or `LeastConnections`. Unknown values panic at construction. |
| `HealthCheckInterval` | 0 (disabled) | How often to check backend health. Must not be negative. |
| `HealthCheckTimeout` | 0 (no timeout) | Timeout for health check requests. Zero or negative means no timeout; checks are bounded by the proxy lifecycle context. |
| `HealthCheckPath` | "/" | Path used for health checks. |
| `StripPrefix` | "" | Prefix removed from the request path before proxying. |
| `AddPrefix` | "" | Prefix added to the request path after stripping. |
| `Rewrites` | [] | Path rewrite rules with `Pattern` and `Replacement`. Captures use `$1`, `$2`, or `${1}`. |
| `SetHeaders` | {} | Headers set on the outgoing request. |
| `RemoveHeaders` | [] | Headers removed from the outgoing request. |
| `ForwardHeaders` | true | Adds `X-Forwarded-For`, `X-Forwarded-Proto`, and `X-Forwarded-Host`, replacing client-supplied values. |
| `ErrorHandler` | nil | Called when the proxy encounters an error. The default returns Problem Details: 503 for no healthy backend, 502 for upstream failures. |
| `FallbackHandler` | nil | Called when no backend is healthy. Takes precedence over the error handler. |
| `Transport` | `http.DefaultTransport` | Transport for proxied requests and health checks. |
| `FlushInterval` | 0 | Flush interval for streaming responses. Negative flushes immediately. |
| `ModifyRequest` | nil | Customizes the outgoing request after all other modifications. |
| `ModifyResponse` | nil | Customizes the response before it is written. Return an error to trigger the error handler. |
| `ExcludedPaths` | [] | Paths that skip reverse proxying. Cannot be combined with `IncludedPaths`. |
| `IncludedPaths` | [] | Paths where reverse proxying applies. Cannot be combined with `ExcludedPaths`. |

### Backend

| Field | Default | Description |
|---|---|---|
| `Target` | required | Absolute `http` or `https` upstream URL. |
| `Weight` | 1 | Relative weight for load balancing. Zero uses 1; must not be negative. |
| `Healthy` | true | Initial health state. Use a pointer to distinguish unset from explicitly false. |

## Load balancing

- `RoundRobin` uses smooth weighted round-robin, spreading each backend's share
  across the sequence instead of sending all heavy-backend requests together.
- `Random` selects with probability proportional to weight.
- `LeastConnections` picks the healthy backend with the fewest active
  connections relative to its weight.

Unhealthy backends are skipped by every algorithm.

## Health checks

Health checks start when `HealthCheckInterval` is positive and run until
`Proxy.Close` is called. They share one HTTP client and use the configured
`Transport`. The check succeeds for status codes below 500.

## Errors

When no backend is healthy, the proxy calls `FallbackHandler` if set. Otherwise
it calls `ErrorHandler` with `ErrNoHealthyBackend`, and the default handler
returns a Problem Details 503 response. Upstream transport failures return a
Problem Details 502 response.

## Validation

`New` and `NewProxy` panic when neither `Target` nor `Targets` is set, when both
are set, when a target is not an absolute `http`/`https` URL, when a weight or
interval is negative, when the load balancer is unknown, or when a health check
path is malformed. Target userinfo is allowed but is removed from metric labels.
