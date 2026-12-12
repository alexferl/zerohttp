// Package circuitbreaker provides circuit breaker middleware for fault tolerance.
//
// The circuit breaker prevents cascade failures by temporarily rejecting requests
// when a service is experiencing high error rates.
//
// # States
//
//   - Closed: Normal operation, requests pass through
//   - Open: Requests are rejected immediately (service failing)
//   - Half-Open: Testing if service has recovered
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/circuitbreaker"
//
//	app.Use(circuitbreaker.New(circuitbreaker.Config{
//	    FailureThreshold: 5,                // Open after 5 failures
//	    RecoveryTimeout:  30 * time.Second, // Try again after 30s
//	}))
//
// # Per-Endpoint Circuits
//
// The default key is the raw request path, which is client-controlled. Key by
// the resolved route pattern instead so every request to a route shares one
// circuit:
//
//	app.Use(circuitbreaker.New(circuitbreaker.Config{
//	    KeyExtractor: circuitbreaker.RouteKeyExtractor(app.RoutePattern),
//	}))
//
// # Introspection
//
// Use [NewBreaker] when the circuit state must be observed or reset:
//
//	breaker := circuitbreaker.NewBreaker(circuitbreaker.Config{})
//	app.Use(breaker.Handler)
//
//	state := breaker.GetState("/users/{id}") // StateClosed, StateOpen, StateHalfOpen
//	breaker.Reset("/users/{id}")
package circuitbreaker
