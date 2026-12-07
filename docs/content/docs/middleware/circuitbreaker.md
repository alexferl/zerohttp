---
title: Circuit Breaker
weight: 50
---

Circuit breaker middleware for fault tolerance.

## Usage

```go
app.Use(circuitbreaker.New(circuitbreaker.Config{
    Threshold:   5,                // Open after 5 failures
    ResetTimeout: 30 * time.Second, // Try again after 30s
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `FailureThreshold` | 5 | FailureThreshold is the number of consecutive failures before opening the circuit. |
| `RecoveryTimeout` | 30s | RecoveryTimeout is how long to wait before trying to close the circuit. |
| `SuccessThreshold` | 3 | SuccessThreshold is the number of consecutive successes needed to close the circuit from half-open. |
| `MaxHalfOpenRequests` | 1 | MaxHalfOpenRequests is the maximum number of concurrent requests allowed in half-open state. This prevents thundering herd when service recovers. |
| `IsFailure` | 5xx status codes are considered failures | IsFailure determines if a response should be considered a failure. |
| `KeyExtractor` | r.URL.Path (per-endpoint circuit breaker) | KeyExtractor extracts the circuit breaker key from the request (for per-endpoint circuits). |
| `OpenStatusCode` | 503 (Service Unavailable) | OpenStatusCode is the status code to return when circuit is open. |
| `OpenMessage` | "Service temporarily unavailable" | OpenMessage is the message to return when circuit is open. |
| `MaxKeys` | 1000 | MaxKeys limits the number of per-key circuits retained in memory. Closed circuits are evicted first; if every circuit is open or half-open, the oldest is evicted as a last resort. Set to 0 for unlimited (not recommended with user-controlled keys). Use a pointer to distinguish between "not set" and an explicit 0. |
