// Package loadshed provides adaptive load shedding middleware.
//
// The middleware maintains a concurrency limit and rejects requests that
// arrive when the limit is saturated, instead of letting them queue. Queue
// depth is estimated with Little's law from the observed in-flight concurrency
// and latency:
//
//	queue = avgInFlight * (1 - baselineRTT / observedRTT)
//
// The baseline is Config.TargetLatency, or the minimum observed latency when
// TargetLatency is zero. The limit grows when the estimated queue is at or
// below Config.IncreaseThreshold, shrinks when it is at or above
// Config.DecreaseThreshold, and holds otherwise.
//
// A short window (Config.Window) reacts to latency changes. A long window
// (Config.LongWindow) smooths the short window; the higher of the two
// suggested limits wins, so a brief spike does not collapse the limit. The
// limit is only reduced when the middleware was recently saturated, so a slow
// downstream that is not caused by concurrency does not shrink capacity. A
// failed probe, or a 5xx failure rate above Config.FailureThreshold while
// saturated, also reduces the limit.
//
// # Per-key limits
//
// Config.KeyExtractor assigns each request to an independent limiter, for
// example per tenant, route, or client IP. Config.MaxKeys bounds the number of
// limiters retained; the least recently used limiter without in-flight
// requests is evicted. A MaxKeys of 0 disables eviction. When KeyExtractor is
// nil, a single global limiter is used.
//
// # Priority
//
// Config.PriorityFunc marks requests as high priority. High-priority requests
// may use the full limit while low-priority requests are capped at
// limit - Config.ReservedSlots, which keeps capacity available for critical
// traffic.
//
// # Probes
//
// When the limit is saturated, up to Config.MaxProbes high-priority requests
// may be admitted beyond the limit with probability Config.ProbeProbability to
// test whether the service has recovered. Low-priority requests are never
// admitted as probes. A failed probe immediately reduces the limit.
//
// # Warm-up and jitter
//
// During Config.Warmup normal evaluation does not reduce the limit below the
// warm-up floor, and the limit grows by Config.WarmupFactor to help a cold
// service fill its capacity quickly. A failed probe can still reduce the limit
// during warm-up. Config.Jitter randomizes increases to avoid synchronized
// adjustments across instances.
//
// # Validation
//
// New panics when limits are non-positive or contradictory, when thresholds
// are outside their documented ranges, when a duration is negative, or when
// StatusCode is outside the 400-599 range. Invalid configuration fails at
// construction instead of being silently clamped.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/loadshed"
//
//	app.Use(loadshed.New(loadshed.Config{
//	    InitialLimit:  20,
//	    MinLimit:      5,
//	    MaxLimit:      200,
//	    TargetLatency: 100 * time.Millisecond,
//	    Window:        time.Second,
//	    LongWindow:    10 * time.Second,
//	    ReservedSlots: 5,
//	    PriorityFunc: func(r *http.Request) bool {
//	        return r.URL.Path == "/checkout"
//	    },
//	}))
//
// # Metrics
//
// The middleware records loadshed_limit, loadshed_in_flight,
// loadshed_queue, loadshed_rtt_seconds, loadshed_admitted_total,
// loadshed_probes_total, loadshed_rejected_total,
// loadshed_high_priority_total, loadshed_low_priority_total, and
// loadshed_failures_total. When KeyExtractor is used, the gauges reflect the
// limiter for the most recently admitted request.
//
// # Long-lived connections
//
// Server-Sent Events responses do not contribute latency samples, so a
// streaming connection does not drive the limit down. Other long-lived
// connections, such as WebSockets, should be excluded with ExcludedPaths.
package loadshed
