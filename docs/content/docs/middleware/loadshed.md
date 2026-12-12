---
title: Load Shedding
weight: 190
---

Adaptive load shedding middleware.

## Usage

```go
app.Use(loadshed.New(loadshed.Config{
    InitialLimit:  20,
    MinLimit:      5,
    MaxLimit:      200,
    TargetLatency: 100 * time.Millisecond,
    Window:        time.Second,
    LongWindow:    10 * time.Second,
    ReservedSlots: 5,
    PriorityFunc: func(r *http.Request) bool {
        return r.URL.Path == "/checkout"
    },
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `MinLimit` | 1 | Lowest concurrency limit the algorithm may choose. Must be positive and no greater than `MaxLimit`. |
| `MaxLimit` | 1000 | Highest concurrency limit the algorithm may choose. Must be at least `MinLimit`. |
| `InitialLimit` | 10 | Concurrency limit at startup. Must be within `MinLimit` and `MaxLimit`. When unset, it is clamped into the configured range. |
| `TargetLatency` | 0 | Baseline round-trip time used to estimate queue depth. When zero, the minimum observed latency is used. Must not be negative. |
| `Window` | 1s | Short measurement window. It controls how quickly the limit reacts to latency changes. Must be positive. |
| `LongWindow` | 10s | Long measurement window. It smooths the short window so a brief latency spike does not collapse the limit. Must be at least `Window`. |
| `IncreaseThreshold` | 1 | Estimated queue depth at or below which the limit grows. Must be positive. |
| `DecreaseThreshold` | 2 | Estimated queue depth at or above which the limit shrinks. Must be greater than `IncreaseThreshold`. |
| `MinSamples` | 10 | Minimum number of samples in the long window before it is used to smooth the short window. Must be at least 1. |
| `MaxSamples` | 1024 | Maximum number of latency samples retained per limiter. Bounds memory use and must be at least `MinSamples`. |
| `IncreaseStep` | 1 | Added to the limit when the estimated queue is at or below `IncreaseThreshold`. Must be positive. |
| `DecreaseFactor` | 0.9 | Multiplies the limit when the estimated queue is at or above `DecreaseThreshold` and the limiter was recently saturated. Must be between 0 and 1 exclusive. |
| `MaxProbes` | 0 | Number of high-priority requests allowed beyond the limit to probe whether the service has recovered. Low-priority requests are never probes. Set to 0 to disable probes. |
| `ProbeProbability` | 0.1 | Probability that a high-priority request that would otherwise be shed is admitted as a probe. Must be greater than 0 and at most 1. |
| `FailureThreshold` | 0.5 | Fraction of failed requests (5xx, panics, or other handler errors) in a window that triggers a decrease when the limiter was recently saturated. Must be greater than 0 and at most 1. |
| `Warmup` | 0 | How long after startup the limit grows aggressively. During warm-up normal evaluation does not reduce the limit below the warm-up floor, but a failed probe can still reduce it immediately. Must not be negative. |
| `WarmupFactor` | 2 | Multiplies the limit during warm-up. Must be at least 1. |
| `Jitter` | 0 | Randomizes increases by this fraction to avoid synchronized adjustments across instances. Must be between 0 and 1. |
| `KeyExtractor` | nil | Returns the limiter key for a request. Each key gets an independent limit. When nil, a single global limiter is used. |
| `MaxKeys` | 1000 | Bounds the number of per-key limiters retained in memory. The least recently used limiter without in-flight requests is evicted when the limit is exceeded. Busy limiters are never evicted, so the registry may temporarily grow beyond this bound. Set to 0 for unlimited. Use a pointer to distinguish between "not set" and an explicit 0. |
| `PriorityFunc` | nil (all requests are high priority) | Reports whether a request is high priority. High-priority requests may use the full limit while low-priority requests are capped at `limit - ReservedSlots`. Only high-priority requests are eligible as probes. |
| `ReservedSlots` | 0 | Number of concurrency slots reserved for high-priority requests. Must not be negative and must be below `MaxLimit`. |
| `StatusCode` | 503 (Service Unavailable) | Returned when a request is shed. Must be in the 400-599 range. |
| `Message` | "Service overloaded" | Problem Details detail returned when a request is shed. |
| `RetryAfter` | 1s | Sent in the Retry-After header when a request is shed. Set to 0 to omit the header. Must not be negative. Use a pointer to distinguish between "not set" and an explicit 0. |
| `ExcludedPaths` | [] | Paths that skip load shedding. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths. |
| `IncludedPaths` | [] | Paths where load shedding is explicitly applied. If set, load shedding only applies to matching paths. Cannot be used with ExcludedPaths. |

## Failures and panics

A handler panic is recorded as a failure, never as a success, so a crashing
handler cannot increase capacity. `http.ErrAbortHandler` is treated as a client
abort: the slot is released without recording a latency sample or changing the
limit. SSE responses are detected from the `Accept` header with quality values
and parameters, so a streaming connection does not drive the limit down.

## Validation

`New` panics on invalid or contradictory configuration, including non-positive
limits, an `InitialLimit` outside the configured range, thresholds outside
their ranges, negative durations, a negative `MaxKeys`, `ReservedSlots` at or
above `MaxLimit`, or a `StatusCode` outside the 400-599 range.
