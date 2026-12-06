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
// limiters retained; the least recently used limiter is evicted. When
// KeyExtractor is nil, a single global limiter is used.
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
// When the limit is saturated, Config.MaxProbes requests may be admitted
// beyond the limit with probability Config.ProbeProbability to test whether
// the service has recovered. A failed probe immediately reduces the limit.
//
// # Warm-up and jitter
//
// During Config.Warmup the limit is never reduced and grows by
// Config.WarmupFactor, which helps a cold service fill its capacity quickly.
// Config.Jitter randomizes increases to avoid synchronized adjustments across
// instances.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/loadshed"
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
