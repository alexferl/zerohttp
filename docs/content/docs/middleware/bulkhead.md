---
title: Bulkhead
weight: 30
---

Fixed concurrency limiting middleware.

## Usage

```go
app.Use(bulkhead.New(bulkhead.Config{
    Limit:       20,
    QueueSize:   40,
    WaitTimeout: 250 * time.Millisecond,
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Limit` | 10 | Maximum number of concurrent requests per key. Must be positive. |
| `QueueSize` | 0 | Maximum number of requests waiting for a slot per key. Set to 0 to reject requests immediately when the limit is reached. Must not be negative. |
| `WaitTimeout` | 0 | Bounds how long a queued request waits for a slot. When zero, a queued request waits until a slot is available or the request context is canceled. Ignored when QueueSize is zero. Must not be negative. |
| `KeyExtractor` | nil | Returns the limiter key for a request. Each key gets an independent limit. When nil, a single global limiter is used. |
| `MaxKeys` | 1000 | Bounds the number of per-key limiters retained in memory. The least recently used limiter without in-flight or waiting requests is evicted when the limit is exceeded. Busy limiters are never evicted, so the registry may temporarily grow beyond this bound. Set to 0 for unlimited. Use a pointer to distinguish between "not set" and an explicit 0. |
| `StatusCode` | 503 (Service Unavailable) | Returned when a request is rejected. Must be in the 400-599 range. |
| `Message` | "Service unavailable" | Problem Details detail returned when a request is rejected. |
| `RetryAfter` | 1s | Sent in the Retry-After header when a request is rejected. Set to 0 to omit the header. Must not be negative. Use a pointer to distinguish between "not set" and an explicit 0. |
| `ExcludedPaths` | [] | Paths that skip the bulkhead. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths. Long-lived connections such as SSE or WebSockets should be excluded. |
| `IncludedPaths` | [] | Paths where the bulkhead is explicitly applied. If set, the bulkhead only applies to matching paths. Cannot be used with ExcludedPaths. |

## Validation

`New` panics on invalid configuration, including a negative `Limit`,
`QueueSize`, `WaitTimeout`, or `RetryAfter`, a negative `MaxKeys`, or a
`StatusCode` outside the 400-599 range. Invalid configuration fails at
construction instead of being silently clamped.
