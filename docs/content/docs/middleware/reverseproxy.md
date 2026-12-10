---
title: Reverse Proxy
weight: 300
---

Reverse proxy middleware.

## Usage

```go
// Single upstream
app.Use(reverseproxy.New(reverseproxy.Config{
    Targets: []string{"http://localhost:8081"},
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Target` | "" | Target is a single upstream URL (use this OR Targets, not both). Example: "http://localhost:8081" |
| `Targets` | [] | Targets is a list of backends for load balancing (use this OR Target, not both). |
| `LoadBalancer` | RoundRobin | LoadBalancer specifies the algorithm for multiple targets. |
| `HealthCheckInterval` | 0 (disabled) | HealthCheckInterval is how often to check backend health (0 = disabled). |
| `HealthCheckTimeout` | 0 (no timeout) | HealthCheckTimeout is the timeout for health check requests. A zero or negative value means no timeout; the check is bounded only by the proxy lifecycle context. |
| `HealthCheckPath` | "/" | HealthCheckPath is the path to use for health checks. |
| `StripPrefix` | "" (no stripping) | StripPrefix removes this prefix from the request path before proxying. Example: "/api/v1" -> request to "/api/v1/users" becomes "/users". |
| `AddPrefix` | "" (no prefix added) | AddPrefix adds this prefix to the request path after stripping. Example: "/v2" -> request to "/users" becomes "/v2/users". |
| `Rewrites` | [] | Rewrites is a list of path rewrite rules. Example: [{Pattern: "/old/*", Replacement: "/new/$1"}]. |
| `SetHeaders` | {} | SetHeaders are headers to add/set on the outgoing request. |
| `RemoveHeaders` | [] | RemoveHeaders are header names to remove from the outgoing request. |
| `ForwardHeaders` | true | ForwardHeaders automatically adds X-Forwarded-* headers. X-Forwarded-For: Client IP X-Forwarded-Proto: Original protocol (http/https) X-Forwarded-Host: Original host header. Client-supplied X-Forwarded-For, X-Forwarded-Host, X-Forwarded-Proto, and Forwarded headers are stripped and replaced, so clients cannot spoof them. Use a pointer to distinguish between "not set" and "explicitly false". |
| `ErrorHandler` | nil (uses default error handler) | ErrorHandler is called when the proxy encounters an error. If nil, a default error handler is used. |
| `FallbackHandler` | nil | FallbackHandler is called when all backends are unavailable. If nil, the ErrorHandler is used with a "Service Unavailable" error. |
| `Transport` | nil (uses http.DefaultTransport) | Transport allows customizing the HTTP transport. If nil, http.DefaultTransport is used. |
| `FlushInterval` | 0 | FlushInterval specifies the flush interval for streaming responses. If 0, no periodic flushing. |
| `ModifyRequest` | nil | ModifyRequest allows customizing the outgoing request. Called after all other modifications (strip/add prefix, headers, etc.). |
| `ModifyResponse` | nil | ModifyResponse allows customizing the response before it's written. Return an error to trigger the error handler. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip reverse proxying. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where reverse proxying is explicitly applied. If set, reverse proxying will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, reverse proxying applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
