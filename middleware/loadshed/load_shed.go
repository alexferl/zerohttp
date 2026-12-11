package loadshed

import (
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/problem"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

// New creates adaptive load shedding middleware.
//
// The middleware estimates queue depth with Little's law and adjusts a
// concurrency limit using an additive increase, multiplicative decrease
// (AIMD) algorithm. A short window reacts to latency changes while a long
// window smooths the response. The limit is only reduced when the limiter was
// recently saturated, so a slow downstream that is not caused by concurrency
// does not shrink capacity.
//
// Each KeyExtractor value gets an independent limiter. Retained limiters are
// bounded by MaxKeys: least recently used limiters without in-flight requests
// are evicted, so the registry can temporarily grow while limiters are busy.
// High-priority requests may use the full limit while low-priority requests
// are capped below ReservedSlots. Requests that arrive while the limit is
// saturated are rejected with a Problem Details response; a small number of
// probes may be admitted beyond the limit to test whether the service has
// recovered.
//
// Example:
//
//	app.Use(loadshed.New(loadshed.Config{
//	    InitialLimit: 20,
//	    TargetLatency: 100 * time.Millisecond,
//	}))
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("loadshed.New", cfg); ok {
		c = user.withDefaults()
	}
	c = normalizeConfig(c)
	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "LoadShed")

	reg := newRegistry(c, time.Now, rand.Float64)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mreg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			key := ""
			if c.KeyExtractor != nil {
				key = c.KeyExtractor(r)
			}

			priority := true
			if c.PriorityFunc != nil {
				priority = c.PriorityFunc(r)
			}

			entry := reg.get(key)
			l := entry.limiter
			adm, ok := l.acquire(priority)
			reg.unpin(entry)
			if !ok {
				mreg.Counter("loadshed_rejected_total").Inc()
				if c.RetryAfter != nil && *c.RetryAfter > 0 {
					seconds := max(int(math.Ceil(c.RetryAfter.Seconds())), 1)
					w.Header().Set(httpx.HeaderRetryAfter, strconv.Itoa(seconds))
				}
				_ = problem.NewDetail(c.StatusCode, c.Message).RenderAuto(w, r)
				return
			}

			if adm.probe {
				mreg.Counter("loadshed_probes_total").Inc()
			}
			mreg.Counter("loadshed_admitted_total").Inc()
			if priority {
				mreg.Counter("loadshed_high_priority_total").Inc()
			} else {
				mreg.Counter("loadshed_low_priority_total").Inc()
			}
			mreg.Gauge("loadshed_limit").Set(float64(l.Limit()))
			mreg.Gauge("loadshed_in_flight").Set(float64(l.InFlight()))
			mreg.Gauge("loadshed_queue").Set(l.Queue())
			mreg.Gauge("loadshed_rtt_seconds").Set(l.RTT().Seconds())

			start := l.now()
			// Streaming responses do not contribute latency samples, so a
			// long-lived SSE connection does not drive the limit down.
			recordLatency := r.Header.Get(httpx.HeaderAccept) != httpx.MIMETextEventStream
			wrapped := rwutil.NewResponseWriter(w)

			defer func() {
				success := wrapped.StatusCode() < http.StatusInternalServerError
				if !success {
					mreg.Counter("loadshed_failures_total").Inc()
				}
				l.release(l.now().Sub(start), recordLatency, adm, success)
			}()

			next.ServeHTTP(wrapped, r)
		})
	}
}
