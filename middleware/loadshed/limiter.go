package loadshed

import (
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"time"
)

// sample is one completed request observation.
type sample struct {
	at       time.Time
	rtt      time.Duration
	inFlight int
	success  bool
}

// sampleBuffer is a fixed-size ring buffer of latency samples.
type sampleBuffer struct {
	samples []sample
	head    int
	size    int
	max     int
}

func newSampleBuffer(max int) *sampleBuffer {
	return &sampleBuffer{samples: make([]sample, max), max: max}
}

func (b *sampleBuffer) add(s sample) {
	b.samples[b.head] = s
	b.head = (b.head + 1) % b.max
	if b.size < b.max {
		b.size++
	}
}

// copyTo copies the buffered samples into dst in chronological order and
// returns the number copied. The caller must provide room for b.size samples.
func (b *sampleBuffer) copyTo(dst []sample) int {
	n := 0
	for i := range b.size {
		idx := (b.head - b.size + i + b.max) % b.max
		dst[n] = b.samples[idx]
		n++
	}
	return n
}

// windowStats summarizes the samples in a time window.
type windowStats struct {
	count       int
	rttAvg      time.Duration
	rttMin      time.Duration
	rttP50      time.Duration
	rttP90      time.Duration
	rttP99      time.Duration
	inFlightAvg float64
	failures    int
	failureRate float64
}

func (b *sampleBuffer) stats(since time.Time) windowStats {
	copied := make([]sample, b.size)
	n := b.copyTo(copied)
	return statsOf(copied[:n], since)
}

// statsOf summarizes samples that fall within the window starting at since.
func statsOf(samples []sample, since time.Time) windowStats {
	var st windowStats
	var sum time.Duration
	var inFlightSum int
	rtts := make([]time.Duration, 0, len(samples))

	for _, s := range samples {
		if s.at.Before(since) {
			continue
		}
		st.count++
		sum += s.rtt
		if st.rttMin == 0 || s.rtt < st.rttMin {
			st.rttMin = s.rtt
		}
		inFlightSum += s.inFlight
		if !s.success {
			st.failures++
		}
		rtts = append(rtts, s.rtt)
	}

	if st.count == 0 {
		return st
	}

	st.rttAvg = sum / time.Duration(st.count)
	st.inFlightAvg = float64(inFlightSum) / float64(st.count)
	st.failureRate = float64(st.failures) / float64(st.count)

	slices.Sort(rtts)
	st.rttP50 = percentile(rtts, 50)
	st.rttP90 = percentile(rtts, 90)
	st.rttP99 = percentile(rtts, 99)

	return st
}

// percentile returns the nearest-rank percentile from a sorted slice.
func percentile(sorted []time.Duration, p int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := max((p*len(sorted)+99)/100-1, 0)
	return sorted[idx]
}

// admission is the slot granted by acquire.
type admission struct {
	probe    bool
	priority bool
	inFlight int
}

// limiterSnapshot holds the limiter gauges captured under one lock.
type limiterSnapshot struct {
	limit    int
	inFlight int
	queue    float64
	rtt      time.Duration
}

// limiter implements a Vegas-style concurrency limit with sliding windows.
type limiter struct {
	mu        sync.Mutex
	cfg       Config
	now       func() time.Time
	randFloat func() float64

	samples *sampleBuffer

	// scratch holds a copy of the samples used by an evaluation. Only the
	// goroutine that sets evaluating may access it.
	scratch    []sample
	evaluating bool

	limit        int
	limitVersion uint64
	inFlight     int
	inFlightLow  int
	probes       int

	start    time.Time
	lastEval time.Time
	lastShed time.Time

	lastStats windowStats
	lastQueue float64
}

func newLimiter(cfg Config, now func() time.Time, randFloat func() float64) *limiter {
	if now == nil {
		now = time.Now
	}
	if randFloat == nil {
		randFloat = rand.Float64
	}
	start := now()
	return &limiter{
		cfg:       cfg,
		now:       now,
		randFloat: randFloat,
		samples:   newSampleBuffer(cfg.MaxSamples),
		scratch:   make([]sample, cfg.MaxSamples),
		limit:     cfg.InitialLimit,
		start:     start,
		lastEval:  start,
	}
}

// acquire reserves a concurrency slot. A high-priority request may be admitted
// as a probe when the limit is saturated, up to Config.MaxProbes outstanding
// probes. Low-priority requests are never admitted as probes.
func (l *limiter) acquire(priority bool) (admission, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	lowLimit := max(l.limit-l.cfg.ReservedSlots, 1)

	if l.inFlight < l.limit {
		if priority {
			l.inFlight++
			return admission{priority: true, inFlight: l.inFlight}, true
		}
		if l.inFlightLow < lowLimit {
			l.inFlight++
			l.inFlightLow++
			return admission{priority: false, inFlight: l.inFlight}, true
		}
	}

	l.lastShed = l.now()

	if l.cfg.MaxProbes > 0 &&
		priority &&
		l.probes < l.cfg.MaxProbes &&
		l.randFloat() < l.cfg.ProbeProbability {
		l.probes++
		l.inFlight++
		return admission{probe: true, priority: true, inFlight: l.inFlight}, true
	}

	return admission{}, false
}

// release returns a concurrency slot and records the request outcome.
func (l *limiter) release(latency time.Duration, record bool, adm admission, success bool) {
	var (
		evalTime    time.Time
		evalLimit   int
		evalVersion uint64
		evalSamples []sample
		saturated   bool
	)

	l.mu.Lock()
	l.inFlight--
	if !adm.priority {
		l.inFlightLow--
	}
	if adm.probe {
		l.probes--
	}

	if !record {
		l.mu.Unlock()
		return
	}

	now := l.now()
	l.samples.add(sample{
		at:       now,
		rtt:      latency,
		inFlight: adm.inFlight,
		success:  success,
	})

	// A failed probe is a strong signal that the service has not recovered.
	if adm.probe && !success {
		l.lastShed = now
		l.setLimitLocked(max(int(float64(l.limit)*l.cfg.DecreaseFactor), l.cfg.MinLimit))
		l.lastEval = now
		l.mu.Unlock()
		return
	}

	if l.evaluating || now.Sub(l.lastEval) < l.cfg.Window {
		l.mu.Unlock()
		return
	}

	// Mark the evaluation as due and copy the samples while holding the lock.
	// Statistics and sorting then run without blocking acquire.
	l.evaluating = true
	l.lastEval = now
	evalTime = now
	evalLimit = l.limit
	evalVersion = l.limitVersion
	saturated = l.wasSaturatedAt(now)
	n := l.samples.copyTo(l.scratch)
	evalSamples = l.scratch[:n]
	l.mu.Unlock()

	short := statsOf(evalSamples, evalTime.Add(-l.cfg.Window))
	if short.count == 0 {
		l.mu.Lock()
		l.evaluating = false
		l.mu.Unlock()
		return
	}
	long := statsOf(evalSamples, evalTime.Add(-l.cfg.LongWindow))
	next, queue := l.nextLimit(short, long, evalLimit, evalTime, saturated)

	l.mu.Lock()
	// A failed probe may have reduced the limit while this evaluation ran. In
	// that case its result is stale, and the reduction wins.
	if l.limitVersion == evalVersion {
		l.setLimitLocked(next)
		l.lastStats = short
		l.lastQueue = queue
	}
	l.evaluating = false
	l.mu.Unlock()
}

// setLimitLocked changes the limit and records the change for staged
// evaluations. The caller must hold l.mu.
func (l *limiter) setLimitLocked(limit int) {
	if l.limit != limit {
		l.limit = limit
		l.limitVersion++
	}
}

// nextLimit computes the next limit from a sample snapshot and the limiter
// state captured when the evaluation started.
func (l *limiter) nextLimit(short, long windowStats, limit int, now time.Time, saturated bool) (int, float64) {
	next, queue := l.candidateAt(short, now, limit, saturated)
	if long.count >= l.cfg.MinSamples {
		longNext, longQueue := l.candidateAt(long, now, limit, saturated)
		next = max(next, longNext)
		queue = longQueue
	}

	if l.cfg.Warmup > 0 && now.Sub(l.start) < l.cfg.Warmup {
		warm := min(int(float64(limit)*l.cfg.WarmupFactor), l.cfg.MaxLimit)
		next = max(next, warm)
	}

	if next > limit && l.cfg.Jitter > 0 {
		delta := int(float64(next-limit) * l.cfg.Jitter * (l.randFloat()*2 - 1))
		next += delta
	}

	return min(max(next, l.cfg.MinLimit), l.cfg.MaxLimit), queue
}

// candidate computes the limit suggested by one window. It reads the current
// limit and saturation state without locking and is used by tests.
func (l *limiter) candidate(stats windowStats, now time.Time) int {
	next, queue := l.candidateAt(stats, now, l.limit, l.wasSaturatedAt(now))
	l.lastQueue = queue
	return next
}

// candidateAt computes the limit suggested by one window against a snapshot of
// the limit and saturation state.
func (l *limiter) candidateAt(stats windowStats, now time.Time, limit int, saturated bool) (int, float64) {
	if stats.count == 0 || stats.rttAvg <= 0 {
		return limit, 0
	}

	queue := l.queueDepth(stats)

	if stats.failureRate >= l.cfg.FailureThreshold && saturated {
		return max(int(float64(limit)*l.cfg.DecreaseFactor), l.cfg.MinLimit), queue
	}

	if queue >= l.cfg.DecreaseThreshold {
		if !saturated {
			return limit, queue
		}
		return max(int(float64(limit)*l.cfg.DecreaseFactor), l.cfg.MinLimit), queue
	}

	if queue <= l.cfg.IncreaseThreshold {
		return min(limit+l.cfg.IncreaseStep, l.cfg.MaxLimit), queue
	}

	return limit, queue
}

// queueDepth estimates the number of requests queued beyond the service's
// baseline latency.
func (l *limiter) queueDepth(stats windowStats) float64 {
	if stats.count == 0 || stats.rttAvg <= 0 {
		return 0
	}

	baseline := l.cfg.TargetLatency
	if baseline <= 0 {
		baseline = stats.rttMin
	}
	if baseline <= 0 {
		baseline = stats.rttAvg
	}

	queue := stats.inFlightAvg * (1 - float64(baseline)/float64(stats.rttAvg))
	return max(queue, 0)
}

// wasSaturatedAt reports whether the limiter hit its limit within the last
// long window at the given time.
func (l *limiter) wasSaturatedAt(now time.Time) bool {
	horizon := max(l.cfg.Window, l.cfg.LongWindow)
	return !l.lastShed.IsZero() && now.Sub(l.lastShed) <= horizon
}

// finish releases an admission and records the request outcome. A handler
// panic is a failure, not a success. http.ErrAbortHandler is a client abort:
// it releases the slot without recording a sample or changing the limit.
// observed reports whether the outcome says anything about the service.
func (l *limiter) finish(latency time.Duration, record bool, adm admission, statusCode int, recovered any) (success, observed bool) {
	if recovered == http.ErrAbortHandler {
		l.release(latency, false, adm, false)
		return false, false
	}
	success = recovered == nil && statusCode < http.StatusInternalServerError
	l.release(latency, record, adm, success)
	return success, true
}

// snapshot returns the limiter gauges under a single lock.
func (l *limiter) snapshot() limiterSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return limiterSnapshot{
		limit:    l.limit,
		inFlight: l.inFlight,
		queue:    l.lastQueue,
		rtt:      l.lastStats.rttAvg,
	}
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

// idle reports whether the limiter has no in-flight requests and can
// therefore be evicted without bypassing its concurrency limit.
func (l *limiter) idle() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inFlight == 0
}

// Queue returns the most recent queue-depth estimate.
func (l *limiter) Queue() float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastQueue
}

// RTT returns the most recent average latency.
func (l *limiter) RTT() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastStats.rttAvg
}

// Stats returns the most recent short-window statistics.
func (l *limiter) Stats() windowStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastStats
}
