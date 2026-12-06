# Adaptive Load Shedding Example

This example demonstrates zerohttp's adaptive load shedding middleware. It
maintains a per-tenant concurrency limit and rejects excess requests with an
RFC 9457 Problem Details response before latency collapses.

## Features

- Vegas-style concurrency limit derived from observed latency and in-flight requests
- Per-tenant limiters via `KeyExtractor`, with LRU eviction
- Priority reservation for critical traffic
- Warm-up, jitter, probes, and 5xx failure feedback
- Automatic `Retry-After` on shed responses
- Prometheus-compatible metrics

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Endpoint | Description                                      |
|----------|--------------------------------------------------|
| `GET /fast` | Immediate response, used as high-priority traffic |
| `GET /slow` | Sleeps for 100ms to build latency                |
| `GET /fail` | Returns a 500 to exercise failure feedback       |

All requests use the `X-Tenant` header as the limiter key. Send
`X-Priority: high` to use a reserved slot.

## Test Commands

### Basic requests

```bash
curl -i http://localhost:8080/fast
curl -i http://localhost:8080/slow
curl -i http://localhost:8080/fail
```

### Per-tenant limits

```bash
curl -H "X-Tenant: tenant-a" http://localhost:8080/fast
curl -H "X-Tenant: tenant-b" http://localhost:8080/fast
```

Each tenant gets an independent limit.

### Priority reservation

Low-priority traffic is capped below the limit so reserved slots stay
available for high-priority requests:

```bash
curl -H "X-Priority: high" http://localhost:8080/fast
```

### Trigger shedding

Send more concurrent slow requests than the current limit. Shed requests
return `503 Service Unavailable` with a `Retry-After` header:

```bash
seq 1 30 | xargs -P30 -I{} curl -s -o /dev/null -w "%{http_code}\n" \
  http://localhost:8080/slow
```

### Inspect a shed response

```bash
curl -i http://localhost:8080/slow
```

The response uses `application/problem+json`:

```json
{
  "type": "about:blank",
  "title": "Service Unavailable",
  "status": 503,
  "detail": "Service overloaded"
}
```

## Configuration

The example starts with a limit of 2, bounded between 1 and 10, with a 50ms
target latency:

```go
loadshed.New(loadshed.Config{
    InitialLimit:     2,
    MinLimit:         1,
    MaxLimit:         10,
    TargetLatency:    50 * time.Millisecond,
    Window:           time.Second,
    LongWindow:       10 * time.Second,
    MaxProbes:        1,
    ProbeProbability: 0.1,
    FailureThreshold: 0.5,
    Warmup:           5 * time.Second,
    WarmupFactor:     2,
    Jitter:           0.1,
    ReservedSlots:    1,
    MaxKeys:          100,
    KeyExtractor: func(r *http.Request) string {
        return r.Header.Get("X-Tenant")
    },
    PriorityFunc: func(r *http.Request) bool {
        return r.Header.Get("X-Priority") == "high"
    },
})
```

The limit grows while the estimated queue is small and shrinks when the
limiter is saturated and latency or failures rise. Set `MaxProbes` to 0 to
disable probes, or `RetryAfter` to 0 to omit the header.

## Metrics

The middleware records:

- `loadshed_limit`
- `loadshed_in_flight`
- `loadshed_queue`
- `loadshed_rtt_seconds`
- `loadshed_admitted_total`
- `loadshed_rejected_total`
- `loadshed_probes_total`
- `loadshed_high_priority_total`
- `loadshed_low_priority_total`
- `loadshed_failures_total`
