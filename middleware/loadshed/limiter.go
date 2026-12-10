package loadshed

import (
	"math/rand/v2"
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
	var st windowStats
	var sum time.Duration
	var inFlightSum int
	rtts := make([]time.Duration, 0, b.size)

	for i := range b.size {
		idx := (b.head - b.size + i + b.max) % b.max
		s := b.samples[idx]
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

// limiter implements a Vegas-style concurrency limit with sliding windows.
type limiter struct {
	mu        sync.Mutex
	cfg       Config
	now       func() time.Time
	randFloat func() float64

	samples *sampleBuffer

	limit       int
	inFlight    int
	inFlightLow int
	probes      int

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
		limit:     cfg.InitialLimit,
		start:     start,
		lastEval:  start,
	}
}

// acquire reserves a concurrency slot. A request may be admitted as a probe
// when the limit is saturated, up to Config.MaxProbes outstanding probes.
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
	l.mu.Lock()
	defer l.mu.Unlock()

	l.inFlight--
	if !adm.priority {
		l.inFlightLow--
	}
	if adm.probe {
		l.probes--
	}

	if !record {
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
		l.limit = max(int(float64(l.limit)*l.cfg.DecreaseFactor), l.cfg.MinLimit)
		l.lastEval = now
		return
	}

	if now.Sub(l.lastEval) < l.cfg.Window {
		return
	}

	l.evaluate(now)
}

func (l *limiter) evaluate(now time.Time) {
	short := l.samples.stats(now.Add(-l.cfg.Window))
	if short.count == 0 {
		l.lastEval = now
		return
	}
	long := l.samples.stats(now.Add(-l.cfg.LongWindow))

	next := l.candidate(short, now)
	if long.count >= l.cfg.MinSamples {
		next = max(next, l.candidate(long, now))
	}

	if l.cfg.Warmup > 0 && now.Sub(l.start) < l.cfg.Warmup {
		warm := min(int(float64(l.limit)*l.cfg.WarmupFactor), l.cfg.MaxLimit)
		next = max(next, warm)
	}

	if next > l.limit && l.cfg.Jitter > 0 {
		delta := int(float64(next-l.limit) * l.cfg.Jitter * (l.randFloat()*2 - 1))
		next += delta
	}

	l.limit = min(max(next, l.cfg.MinLimit), l.cfg.MaxLimit)
	l.lastStats = short
	l.lastQueue = l.queueDepth(short)
	l.lastEval = now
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

// candidate computes the limit suggested by a window.
func (l *limiter) candidate(stats windowStats, now time.Time) int {
	if stats.count == 0 || stats.rttAvg <= 0 {
		return l.limit
	}

	queue := l.queueDepth(stats)
	l.lastQueue = queue

	if stats.failureRate >= l.cfg.FailureThreshold && l.wasSaturated(now) {
		return max(int(float64(l.limit)*l.cfg.DecreaseFactor), l.cfg.MinLimit)
	}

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
// window.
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
