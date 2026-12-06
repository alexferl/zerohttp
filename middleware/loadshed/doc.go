// Package loadshed provides adaptive load shedding middleware.
//
// The middleware estimates queue depth with Little's law:
//
//	queue = limit * (1 - baselineRTT / observedRTT)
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
// downstream that is not caused by concurrency does not shrink capacity.
//
// Requests that arrive while the limit is saturated are rejected immediately
// with an RFC 9457 Problem Details response instead of being queued. Set
// Config.MaxProbes to admit a small number of requests beyond the limit to
// probe whether the service has recovered.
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
//	}))
//
// # Metrics
//
// The middleware records loadshed_limit, loadshed_in_flight,
// loadshed_queue, loadshed_rtt_seconds, loadshed_admitted_total,
// loadshed_probes_total, and loadshed_rejected_total.
//
// # Long-lived connections
//
// Server-Sent Events responses do not contribute latency samples, so a
// streaming connection does not drive the limit down. Other long-lived
// connections, such as WebSockets, should be excluded with ExcludedPaths.
package loadshed
