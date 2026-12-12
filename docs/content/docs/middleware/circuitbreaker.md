---
title: Circuit Breaker
weight: 50
---

Circuit breaker middleware for fault tolerance.

## Usage

```go
app.Use(circuitbreaker.New(circuitbreaker.Config{
    FailureThreshold: 5,                // Open after 5 failures
    RecoveryTimeout:  30 * time.Second, // Try again after 30s
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `FailureThreshold` | 5 | Number of consecutive failures before opening the circuit. Must be positive. |
| `RecoveryTimeout` | 30s | How long to wait before allowing probes. Must be positive. |
| `SuccessThreshold` | 3 | Number of consecutive successes needed to close the circuit from half-open. Must be positive. |
| `MaxHalfOpenRequests` | 1 | Maximum number of concurrent requests allowed in half-open state. Must be positive. |
| `IsFailure` | 5xx status codes are considered failures | Determines if a response should be considered a failure. |
| `KeyExtractor` | `r.URL.Path` | Extracts the circuit breaker key from the request. |
| `OpenStatusCode` | 503 (Service Unavailable) | Status code returned when the circuit is open. Must be in the 400-599 range. |
| `OpenMessage` | "Service temporarily unavailable" | Problem detail message returned when the circuit is open. |
| `MaxKeys` | 1000 | Limits the number of per-key circuits retained in memory. Closed, idle circuits are evicted to make room; open, half-open, and in-use circuits are never evicted. If the table is full of live circuits, a new key is rejected with `OpenStatusCode` until capacity frees up. Set to 0 for unlimited (not recommended with client-controlled keys). Use a pointer to distinguish between "not set" and an explicit 0. |
| `ExcludedPaths` | `[]` | Paths that skip circuit breaking. Supports exact matches, prefixes ending in `/`, and wildcards ending in `*`. Cannot be combined with `IncludedPaths`. |
| `IncludedPaths` | `[]` | Paths where circuit breaking applies. If set, all other paths skip the breaker. Cannot be combined with `ExcludedPaths`. |

## Per-Route Circuits

The default key is the raw request path, so a client requesting
`/users/1`, `/users/2`, and so on creates a separate circuit for every value.
Key by the resolved route pattern instead:

```go
app.Use(circuitbreaker.New(circuitbreaker.Config{
    KeyExtractor: circuitbreaker.RouteKeyExtractor(app.RoutePattern),
}))
```

This gives one circuit per registered route such as `/users/{id}` and bounds
memory to the number of routes. Unmatched requests fall back to their request
path.

## Introspection

Use `NewBreaker` instead of `New` when the circuit state must be observed or
reset at runtime:

```go
breaker := circuitbreaker.NewBreaker(circuitbreaker.Config{})
app.Use(breaker.Handler)

state := breaker.GetState("/users/{id}")
if state == circuitbreaker.StateOpen {
    // ...
}
breaker.Reset("/users/{id}")
```

`GetState` returns `StateClosed` for keys that have not been seen yet, and
`Reset` returns an open circuit to closed without affecting requests already in
flight.

## Metrics

The middleware records:

- `circuit_breaker_state` (gauge, `key`) with values `0` closed, `1` open, `2` half-open
- `circuit_breaker_requests_total` (counter, `key`, `result`) where result is `allowed` or `rejected`
- `circuit_breaker_failures_total` (counter, `key`)
- `circuit_breaker_trips_total` (counter, `key`)

Circuit keys are hashed before they become metric labels, and at most 1000
distinct key labels are emitted. Further keys share the `other` label, so raw
client-controlled paths cannot cause unbounded label cardinality.
