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
| `MinLimit` | 1 | MinLimit is the lowest concurrency limit the algorithm may choose. |
| `MaxLimit` | 1000 | MaxLimit is the highest concurrency limit the algorithm may choose. |
| `InitialLimit` | 10 | InitialLimit is the concurrency limit at startup. |
| `TargetLatency` | 0 | TargetLatency is the baseline round-trip time used to estimate queue depth. When zero, the minimum observed latency is used. |
| `Window` | 1s | Window is the short measurement window. It controls how quickly the limit reacts to latency changes. |
| `LongWindow` | 10s | LongWindow is the long measurement window. It smooths the short window so a brief latency spike does not collapse the limit. |
| `IncreaseThreshold` | 1 | IncreaseThreshold is the estimated queue depth at or below which the limit grows. It is the alpha value in the Vegas algorithm. |
| `DecreaseThreshold` | 2 | DecreaseThreshold is the estimated queue depth at or above which the limit shrinks. It must be greater than IncreaseThreshold. |
| `MinSamples` | 10 | MinSamples is the minimum number of samples in the long window before it is used to smooth the short window. |
| `MaxSamples` | 1024 | MaxSamples is the maximum number of latency samples retained per limiter. It bounds memory use. |
| `IncreaseStep` | 1 | IncreaseStep is added to the limit when the estimated queue is at or below IncreaseThreshold. |
| `DecreaseFactor` | 0.9 | DecreaseFactor multiplies the limit when the estimated queue is at or above DecreaseThreshold and the limiter was recently saturated. It must be between 0 and 1 exclusive. |
| `MaxProbes` | 0 | MaxProbes is the number of requests allowed beyond the limit to probe whether the service has recovered. Set to 0 to disable probes. |
| `ProbeProbability` | 0.1 | ProbeProbability is the probability that a request that would otherwise be shed is admitted as a probe when MaxProbes is greater than zero. |
| `FailureThreshold` | 0.5 | FailureThreshold is the fraction of failed requests (5xx) in a window that triggers a decrease when the limiter was recently saturated. |
| `Warmup` | 0 | Warmup is how long after startup the limit grows aggressively and is never reduced. Set to 0 to disable warm-up. |
| `WarmupFactor` | 2 | WarmupFactor multiplies the limit during warm-up. |
| `Jitter` | 0 | Jitter randomizes increases by this fraction to avoid synchronized adjustments across instances. It must be between 0 and 1. |
| `KeyExtractor` | nil | KeyExtractor returns the limiter key for a request. Each key gets an independent limit. When nil, a single global limiter is used. |
| `MaxKeys` | 1000 | MaxKeys bounds the number of per-key limiters retained in memory. The least recently used limiter without in-flight requests is evicted when the limit is exceeded. Busy limiters are never evicted, so the registry may temporarily grow beyond this bound. |
| `PriorityFunc` | nil (all requests are high priority) | PriorityFunc reports whether a request is high priority. High-priority requests may use the full limit while low-priority requests are capped at limit - ReservedSlots. |
| `ReservedSlots` | 0 | ReservedSlots is the number of concurrency slots reserved for high-priority requests. |
| `StatusCode` | 503 (Service Unavailable) | StatusCode is returned when a request is shed. |
| `Message` | "Service overloaded" | Message is the Problem Details detail returned when a request is shed. |
| `RetryAfter` | 1s | RetryAfter is sent in the Retry-After header when a request is shed. Set to 0 to omit the header. Use a pointer to distinguish between "not set" and an explicit 0. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip load shedding. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where load shedding is explicitly applied. If set, load shedding will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, load shedding applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
