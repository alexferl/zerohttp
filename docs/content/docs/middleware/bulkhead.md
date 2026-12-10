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
| `Limit` | 10 | Limit is the maximum number of concurrent requests per key. |
| `QueueSize` | 0 | QueueSize is the maximum number of requests waiting for a slot per key. Set to 0 to reject requests immediately when the limit is reached. |
| `WaitTimeout` | 0 | WaitTimeout bounds how long a queued request waits for a slot. When zero, a queued request waits until a slot is available or the request context is canceled. Ignored when QueueSize is zero. |
| `KeyExtractor` | nil | KeyExtractor returns the limiter key for a request. Each key gets an independent limit. When nil, a single global limiter is used. |
| `MaxKeys` | 1000 | MaxKeys bounds the number of per-key limiters retained in memory. The least recently used limiter without in-flight or waiting requests is evicted when the limit is exceeded. Busy limiters are never evicted, so the registry may temporarily grow beyond this bound. |
| `StatusCode` | 503 (Service Unavailable) | StatusCode is returned when a request is rejected. |
| `Message` | "Service unavailable" | Message is the Problem Details detail returned when a request is rejected. |
| `RetryAfter` | 1s | RetryAfter is sent in the Retry-After header when a request is rejected. Set to 0 to omit the header. Use a pointer to distinguish between "not set" and an explicit 0. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip the bulkhead. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. Long-lived connections such as SSE or WebSockets should be excluded. |
| `IncludedPaths` | [] | IncludedPaths contains paths where the bulkhead is explicitly applied. If set, the bulkhead only applies to paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, the bulkhead applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
