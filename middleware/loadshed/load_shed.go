package loadshed

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	zconfig "github.com/alexferl/zerohttp/internal/config"
	"github.com/alexferl/zerohttp/internal/mwutil"
	"github.com/alexferl/zerohttp/internal/problem"
	"github.com/alexferl/zerohttp/metrics"
)

// sampleWindow aggregates request latency over a measurement window.
type sampleWindow struct {
	duration time.Duration
	start    time.Time
	samples  int
	rttSum   time.Duration
	rttMin   time.Duration
}

func (w *sampleWindow) add(rtt time.Duration, _ time.Time) {
	w.samples++
	w.rttSum += rtt
	if w.rttMin == 0 || rtt < w.rttMin {
		w.rttMin = rtt
	}
}

func (w *sampleWindow) elapsed(now time.Time) bool {
	return w.samples > 0 && now.Sub(w.start) >= w.duration
}

func (w *sampleWindow) avg() time.Duration {
	if w.samples == 0 {
		return 0
	}
	return w.rttSum / time.Duration(w.samples)
}

func (w *sampleWindow) reset(now time.Time) {
	w.start = now
	w.samples = 0
	w.rttSum = 0
	w.rttMin = 0
}

// limiter implements a Vegas-style concurrency limit with an AIMD backoff.
//
// Queue depth is estimated from Little's law:
//
//	queue = limit * (1 - baselineRTT / observedRTT)
//
// The limit grows when the estimated queue is at or below IncreaseThreshold,
// shrinks when it is at or above DecreaseThreshold and the limiter was
// recently saturated, and holds otherwise.
type limiter struct {
	mu        sync.Mutex
	cfg       Config
	now       func() time.Time
	limit     int
	inFlight  int
	probes    int
	lastShed  time.Time
	short     sampleWindow
	long      sampleWindow
	lastRTT   time.Duration
	lastQueue float64
}

func newLimiter(cfg Config, now func() time.Time) *limiter {
	if now == nil {
		now = time.Now
	}
	start := now()
	return &limiter{
		cfg:   cfg,
		now:   now,
		limit: cfg.InitialLimit,
		short: sampleWindow{duration: cfg.Window, start: start},
		long:  sampleWindow{duration: cfg.LongWindow, start: start},
	}
}

// acquire reserves a concurrency slot. A request may be admitted as a probe
// when the limit is saturated, up to Config.MaxProbes outstanding probes.
func (l *limiter) acquire() (admitted, probe bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.inFlight < l.limit {
		l.inFlight++
		return true, false
	}

	l.lastShed = l.now()

	if l.probes < l.cfg.MaxProbes {
		l.probes++
		l.inFlight++
		return true, true
	}

	return false, false
}

// release returns a concurrency slot and records the request latency. When
// record is false the latency is not sampled, which keeps long-lived streams
// from skewing the average.
func (l *limiter) release(latency time.Duration, record, probe bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.inFlight--
	if probe {
		l.probes--
	}
	if !record {
		return
	}

	now := l.now()
	l.short.add(latency, now)
	l.long.add(latency, now)

	shortReady := l.short.elapsed(now)
	longReady := l.long.elapsed(now)

	if shortReady {
		next := l.candidate(&l.short, now)
		if l.long.samples >= l.cfg.MinSamples {
			next = max(next, l.candidate(&l.long, now))
		}
		l.limit = min(max(next, l.cfg.MinLimit), l.cfg.MaxLimit)
		l.short.reset(now)
	}
	if longReady {
		l.long.reset(now)
	}
}

// candidate computes the limit suggested by a window. The long window is used
// to smooth the short window: taking the higher of the two suggestions avoids
// collapsing the limit on a brief spike.
func (l *limiter) candidate(w *sampleWindow, now time.Time) int {
	avg := w.avg()
	if avg <= 0 {
		return l.limit
	}

	baseline := l.cfg.TargetLatency
	if baseline <= 0 {
		baseline = w.rttMin
	}
	if baseline <= 0 {
		baseline = avg
	}

	queue := float64(l.limit) * (1 - float64(baseline)/float64(avg))
	l.lastRTT = avg
	l.lastQueue = queue

	if queue >= l.cfg.DecreaseThreshold {
		if !l.wasSaturated(now) {
			return l.limit
		}
		return max(int(float64(l.limit)*l.cfg.DecreaseFactor), l.cfg.MinLimit)
	}
	if queue <= l.cfg.IncreaseThreshold {
		return min(l.limit+l.cfg.IncreaseStep, l.cfg.MaxLimit)
	}
	return l.limit
}

// wasSaturated reports whether the limiter hit its limit within the last long
// window. A decrease is only justified when concurrency was actually the
// bottleneck.
func (l *limiter) wasSaturated(now time.Time) bool {
	horizon := max(l.cfg.Window, l.cfg.LongWindow)
	return !l.lastShed.IsZero() && now.Sub(l.lastShed) <= horizon
}

// Limit returns the current concurrency limit.
func (l *limiter) Limit() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.limit
}

// InFlight returns the number of requests currently holding a slot.
func (l *limiter) InFlight() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inFlight
}

// Queue returns the most recent queue-depth estimate.
func (l *limiter) Queue() float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastQueue
}

// RTT returns the most recent observed average latency.
func (l *limiter) RTT() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastRTT
}

// New creates adaptive load shedding middleware.
//
// The middleware estimates queue depth with Little's law and adjusts a
// concurrency limit using an additive increase, multiplicative decrease
// (AIMD) algorithm. A short window reacts to latency changes while a long
// window smooths the response. The limit is only reduced when the limiter was
// recently saturated, so a slow downstream that is not caused by concurrency
// does not shrink capacity.
//
// Requests that arrive while the limit is saturated are rejected with a
// Problem Details response. A small number of probes may be admitted beyond
// the limit to test whether the service has recovered.
//
// Example:
//
//	app.Use(loadshed.New(loadshed.Config{
//	    InitialLimit: 20,
//	    TargetLatency: 100 * time.Millisecond,
//	}))
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig
	if len(cfg) > 0 {
		zconfig.Merge(&c, cfg[0])
	}
	c = normalizeConfig(c)
	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "LoadShed")

	l := newLimiter(c, time.Now)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessMiddleware(r.URL.Path, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			admitted, probe := l.acquire()
			if !admitted {
				reg.Counter("loadshed_rejected_total").Inc()
				if c.RetryAfter > 0 {
					seconds := max(int(math.Ceil(c.RetryAfter.Seconds())), 1)
					w.Header().Set(httpx.HeaderRetryAfter, strconv.Itoa(seconds))
				}
				_ = problem.NewDetail(c.StatusCode, c.Message).RenderAuto(w, r)
				return
			}

			if probe {
				reg.Counter("loadshed_probes_total").Inc()
			}
			reg.Counter("loadshed_admitted_total").Inc()
			reg.Gauge("loadshed_limit").Set(float64(l.Limit()))
			reg.Gauge("loadshed_in_flight").Set(float64(l.InFlight()))
			reg.Gauge("loadshed_queue").Set(l.Queue())
			reg.Gauge("loadshed_rtt_seconds").Set(l.RTT().Seconds())

			start := l.now()
			recordLatency := r.Header.Get(httpx.HeaderAccept) != httpx.MIMETextEventStream
			defer func() {
				l.release(l.now().Sub(start), recordLatency, probe)
			}()

			next.ServeHTTP(w, r)
		})
	}
}
