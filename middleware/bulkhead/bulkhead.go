package bulkhead

import (
	"math"
	"net/http"
	"strconv"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates bulkhead middleware with a fixed concurrency limit.
//
// A request acquires a slot before reaching the next handler and releases it
// when the handler returns. When the limit is reached, requests can wait in a
// bounded queue for up to WaitTimeout before being admitted, or are rejected
// with a Problem Details response.
//
// When KeyExtractor is set, each key gets an independent limit. The number of
// retained limiters is bounded by MaxKeys: least recently used limiters
// without in-flight or waiting requests are evicted, so the registry can
// temporarily grow while limiters are busy. A MaxKeys of 0 disables eviction.
//
// New panics when the configuration is invalid, for example a negative
// QueueSize, MaxKeys, WaitTimeout, or RetryAfter, or a StatusCode outside the
// 400-599 range.
//
// Example:
//
//	app.Use(bulkhead.New(bulkhead.Config{
//	    Limit:       20,
//	    QueueSize:   40,
//	    WaitTimeout: 250 * time.Millisecond,
//	}))
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("bulkhead.New", cfg); ok {
		c = user.withDefaults()
	}
	validateConfig(c)
	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "bulkhead")

	reg := newRegistry(c)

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
			entry := reg.get(key)
			l := entry.limiter

			admitted, waited := l.acquire(r.Context(), c.WaitTimeout)
			reg.unpin(entry)
			if !admitted {
				mreg.Counter("bulkhead_rejected_total").Inc()
				if c.RetryAfter != nil && *c.RetryAfter > 0 {
					seconds := max(int(math.Ceil(c.RetryAfter.Seconds())), 1)
					w.Header().Set(httpx.HeaderRetryAfter, strconv.Itoa(seconds))
				}
				_ = problem.NewDetail(c.StatusCode, c.Message).RenderAuto(w, r)
				return
			}

			mreg.Counter("bulkhead_admitted_total").Inc()
			if waited {
				mreg.Counter("bulkhead_queued_total").Inc()
			}
			snap := l.snapshot()
			mreg.Gauge("bulkhead_limit").Set(float64(snap.limit))
			mreg.Gauge("bulkhead_in_flight").Set(float64(snap.inFlight))
			mreg.Gauge("bulkhead_waiting").Set(float64(snap.waiting))

			defer l.release()
			next.ServeHTTP(w, r)
		})
	}
}
