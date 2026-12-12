// Package bulkhead provides fixed concurrency limiting middleware.
//
// A request acquires a concurrency slot before reaching the next handler and
// releases it when the handler returns. This bounds the number of requests
// executing at the same time, protecting a downstream resource from overload.
//
// # Queueing
//
// When the limit is reached, Config.QueueSize controls how many requests may
// wait for a slot. A value of zero rejects requests immediately. When the queue
// is bounded, Config.WaitTimeout limits how long a request waits. With a zero
// WaitTimeout, a queued request waits until a slot is available or the request
// context is canceled.
//
// Rejected requests receive a Problem Details response with the configured
// Config.StatusCode, and a Retry-After header when Config.RetryAfter is
// positive.
//
// # Per-key limits
//
// Config.KeyExtractor assigns each request to an independent limiter, for
// example per tenant or per route. Config.MaxKeys bounds the number of
// limiters retained; the least recently used limiter without in-flight or
// waiting requests is evicted. Busy limiters are never evicted. A MaxKeys of 0
// disables eviction. When KeyExtractor is nil, a single global limiter is used.
//
// # Validation
//
// New panics when Limit, QueueSize, WaitTimeout, MaxKeys, StatusCode, or
// RetryAfter is outside its documented range. Invalid configuration fails at
// construction instead of being silently clamped.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/bulkhead"
//
//	app.Use(bulkhead.New(bulkhead.Config{
//	    Limit:       20,
//	    QueueSize:   40,
//	    WaitTimeout: 250 * time.Millisecond,
//	}))
//
// # Long-lived connections
//
// A slot is held for the entire request, so long-lived connections such as
// Server-Sent Events or WebSockets should be excluded with Config.ExcludedPaths.
//
// # Metrics
//
// The middleware records bulkhead_limit, bulkhead_in_flight,
// bulkhead_waiting, bulkhead_admitted_total, bulkhead_queued_total, and
// bulkhead_rejected_total. When KeyExtractor is used, the gauges reflect the
// limiter for the most recently admitted request.
package bulkhead
