package loadshed

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(1000, 0)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// resolvedConfig applies defaults and validation the way New does.
func resolvedConfig(cfg Config) Config {
	cfg = cfg.withDefaults()
	validateConfig(cfg)
	return cfg
}

func newTestLimiter(cfg Config, clock *fakeClock, randFloat func() float64) *limiter {
	if randFloat == nil {
		randFloat = func() float64 { return 0.5 }
	}
	return newLimiter(resolvedConfig(cfg), clock.Now, randFloat)
}

func acquireN(l *limiter, n int) []admission {
	adms := make([]admission, 0, n)
	for range n {
		adm, ok := l.acquire(true)
		if !ok {
			break
		}
		adms = append(adms, adm)
	}
	return adms
}

// fill acquires slots until the limiter sheds, which marks it saturated.
func fill(l *limiter) []admission {
	var adms []admission
	for {
		adm, ok := l.acquire(true)
		if !ok {
			return adms
		}
		adms = append(adms, adm)
	}
}

func releaseAll(l *limiter, adms []admission, rtt time.Duration, success bool) {
	for _, adm := range adms {
		l.release(rtt, true, adm, success)
	}
}

// advanceAndObserve moves past the short window and records one sample, which
// triggers an evaluation.
func advanceAndObserve(l *limiter, clock *fakeClock, rtt time.Duration, success bool) {
	clock.Advance(l.cfg.Window)
	releaseAll(l, acquireN(l, 1), rtt, success)
}

func aimdConfig() Config {
	return Config{
		MinLimit:          1,
		MaxLimit:          100,
		InitialLimit:      10,
		TargetLatency:     100 * time.Millisecond,
		Window:            time.Second,
		LongWindow:        10 * time.Second,
		IncreaseThreshold: 1,
		DecreaseThreshold: 2,
		MinSamples:        1,
		MaxSamples:        64,
		IncreaseStep:      1,
		DecreaseFactor:    0.5,
		MaxProbes:         0,
	}
}

func TestLimiter_AIMD(t *testing.T) {
	t.Run("increase", func(t *testing.T) {
		cfg := aimdConfig()
		cfg.InitialLimit = 2
		clock := newFakeClock()
		l := newTestLimiter(cfg, clock, nil)

		releaseAll(l, acquireN(l, 1), 100*time.Millisecond, true)
		advanceAndObserve(l, clock, 100*time.Millisecond, true)

		zhtest.AssertEqual(t, 3, l.Limit())
	})

	t.Run("hold when slow but not saturated", func(t *testing.T) {
		clock := newFakeClock()
		l := newTestLimiter(aimdConfig(), clock, nil)

		releaseAll(l, acquireN(l, 8), 500*time.Millisecond, true)
		advanceAndObserve(l, clock, 500*time.Millisecond, true)

		zhtest.AssertEqual(t, 10, l.Limit())
	})

	t.Run("decrease when saturated", func(t *testing.T) {
		clock := newFakeClock()
		l := newTestLimiter(aimdConfig(), clock, nil)

		releaseAll(l, fill(l), 500*time.Millisecond, true)
		advanceAndObserve(l, clock, 500*time.Millisecond, true)

		zhtest.AssertEqual(t, 5, l.Limit())
	})

	t.Run("increase clamps to max", func(t *testing.T) {
		cfg := aimdConfig()
		cfg.InitialLimit = 4
		cfg.MaxLimit = 5
		cfg.IncreaseStep = 10
		clock := newFakeClock()
		l := newTestLimiter(cfg, clock, nil)

		releaseAll(l, acquireN(l, 1), 100*time.Millisecond, true)
		advanceAndObserve(l, clock, 100*time.Millisecond, true)

		zhtest.AssertEqual(t, 5, l.Limit())
	})

	t.Run("decrease clamps to min", func(t *testing.T) {
		cfg := aimdConfig()
		cfg.InitialLimit = 4
		cfg.MinLimit = 3
		cfg.TargetLatency = 10 * time.Millisecond
		clock := newFakeClock()
		l := newTestLimiter(cfg, clock, nil)

		releaseAll(l, fill(l), 500*time.Millisecond, true)
		advanceAndObserve(l, clock, 500*time.Millisecond, true)

		zhtest.AssertEqual(t, 3, l.Limit())
	})
}

func TestLimiter_FailureThreshold(t *testing.T) {
	clock := newFakeClock()
	l := newTestLimiter(aimdConfig(), clock, nil)

	releaseAll(l, fill(l), 100*time.Millisecond, false)
	advanceAndObserve(l, clock, 100*time.Millisecond, false)

	zhtest.AssertEqual(t, 5, l.Limit())
}

func TestLimiter_Probes(t *testing.T) {
	cfg := aimdConfig()
	cfg.InitialLimit = 2
	cfg.MaxLimit = 2
	cfg.MaxProbes = 1
	cfg.ProbeProbability = 1

	clock := newFakeClock()
	l := newTestLimiter(cfg, clock, func() float64 { return 0 })

	adm, ok := l.acquire(true)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertFalse(t, adm.probe)

	adm, ok = l.acquire(true)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertFalse(t, adm.probe)

	adm, ok = l.acquire(true)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, adm.probe)

	_, ok = l.acquire(true)
	zhtest.AssertFalse(t, ok)

	l.release(0, false, adm, true)

	adm, ok = l.acquire(true)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, adm.probe)
}

func TestLimiter_ProbeFailureDecreases(t *testing.T) {
	cfg := aimdConfig()
	cfg.InitialLimit = 2
	cfg.MaxLimit = 2
	cfg.MaxProbes = 1
	cfg.ProbeProbability = 1

	clock := newFakeClock()
	l := newTestLimiter(cfg, clock, func() float64 { return 0 })

	acquireN(l, 2)
	adm, ok := l.acquire(true)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, adm.probe)

	l.release(50*time.Millisecond, true, adm, false)

	zhtest.AssertEqual(t, 1, l.Limit())
}

func TestLimiter_PriorityReservation(t *testing.T) {
	cfg := aimdConfig()
	cfg.InitialLimit = 4
	cfg.MaxLimit = 4
	cfg.ReservedSlots = 2

	clock := newFakeClock()
	l := newTestLimiter(cfg, clock, nil)

	adm, ok := l.acquire(false)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertFalse(t, adm.priority)
	_, ok = l.acquire(false)
	zhtest.AssertTrue(t, ok)
	_, ok = l.acquire(false)
	zhtest.AssertFalse(t, ok)

	adm, ok = l.acquire(true)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, adm.priority)
	_, ok = l.acquire(true)
	zhtest.AssertTrue(t, ok)
	_, ok = l.acquire(true)
	zhtest.AssertFalse(t, ok)
}

func TestLimiter_Warmup(t *testing.T) {
	cfg := aimdConfig()
	cfg.Warmup = time.Hour
	cfg.WarmupFactor = 3

	clock := newFakeClock()
	l := newTestLimiter(cfg, clock, nil)

	releaseAll(l, acquireN(l, 1), 100*time.Millisecond, true)
	advanceAndObserve(l, clock, 100*time.Millisecond, true)

	zhtest.AssertEqual(t, 30, l.Limit())
}

func TestLimiter_Jitter(t *testing.T) {
	cfg := aimdConfig()
	cfg.IncreaseStep = 10
	cfg.Jitter = 0.5

	clock := newFakeClock()
	l := newTestLimiter(cfg, clock, func() float64 { return 1 })

	releaseAll(l, acquireN(l, 1), 100*time.Millisecond, true)
	advanceAndObserve(l, clock, 100*time.Millisecond, true)

	zhtest.AssertEqual(t, 25, l.Limit())
}

func TestLimiter_ObservedMinBaseline(t *testing.T) {
	cfg := aimdConfig()
	cfg.InitialLimit = 4
	cfg.TargetLatency = 0

	clock := newFakeClock()
	l := newTestLimiter(cfg, clock, nil)
	l.lastShed = clock.Now()

	got := l.candidate(windowStats{
		count:       1,
		rttAvg:      100 * time.Millisecond,
		rttMin:      50 * time.Millisecond,
		inFlightAvg: 4,
	}, clock.Now())

	zhtest.AssertEqual(t, 2.0, l.Queue())
	zhtest.AssertEqual(t, 2, got)
}

func TestLimiter_EdgeCases(t *testing.T) {
	cfg := aimdConfig()
	cfg.TargetLatency = 0

	t.Run("default clock and random source", func(t *testing.T) {
		l := newLimiter(resolvedConfig(cfg), nil, nil)
		zhtest.AssertTrue(t, l.now != nil)
		zhtest.AssertTrue(t, l.randFloat != nil)
	})

	t.Run("candidate without samples", func(t *testing.T) {
		clock := newFakeClock()
		l := newTestLimiter(cfg, clock, nil)
		zhtest.AssertEqual(t, 10, l.candidate(windowStats{}, clock.Now()))
		zhtest.AssertEqual(t, 0.0, l.queueDepth(windowStats{}))
	})

	t.Run("queue depth falls back to average latency", func(t *testing.T) {
		clock := newFakeClock()
		l := newTestLimiter(cfg, clock, nil)
		stats := windowStats{count: 1, rttAvg: 100 * time.Millisecond, inFlightAvg: 4}
		zhtest.AssertEqual(t, 0.0, l.queueDepth(stats))
	})

	t.Run("hold between thresholds", func(t *testing.T) {
		clock := newFakeClock()
		l := newTestLimiter(cfg, clock, nil)
		stats := windowStats{
			count:       1,
			rttAvg:      200 * time.Millisecond,
			rttMin:      100 * time.Millisecond,
			inFlightAvg: 3,
		}
		zhtest.AssertEqual(t, 10, l.candidate(stats, clock.Now()))
	})
}

func TestLimiter_ReleaseWithoutSample(t *testing.T) {
	cfg := aimdConfig()
	cfg.InitialLimit = 2
	cfg.Window = time.Millisecond
	cfg.LongWindow = time.Millisecond

	clock := newFakeClock()
	l := newTestLimiter(cfg, clock, nil)

	adm, _ := l.acquire(true)
	l.release(time.Second, false, adm, true)

	zhtest.AssertEqual(t, 2, l.Limit())
	zhtest.AssertEqual(t, 0, l.InFlight())
}

func TestLimiter_Stats(t *testing.T) {
	clock := newFakeClock()
	l := newTestLimiter(aimdConfig(), clock, nil)

	releaseAll(l, acquireN(l, 1), 10*time.Millisecond, true)
	advanceAndObserve(l, clock, 30*time.Millisecond, true)

	stats := l.Stats()
	zhtest.AssertEqual(t, 2, stats.count)
	zhtest.AssertEqual(t, 20*time.Millisecond, stats.rttAvg)
	zhtest.AssertEqual(t, 20*time.Millisecond, l.RTT())
	zhtest.AssertEqual(t, 0.0, l.Queue())
}

func TestSampleBuffer_Stats(t *testing.T) {
	base := time.Unix(1000, 0)
	b := newSampleBuffer(10)

	b.add(sample{at: base, rtt: 10 * time.Millisecond, inFlight: 1, success: true})
	b.add(sample{at: base, rtt: 20 * time.Millisecond, inFlight: 2, success: true})
	b.add(sample{at: base, rtt: 30 * time.Millisecond, inFlight: 3, success: true})
	b.add(sample{at: base, rtt: 40 * time.Millisecond, inFlight: 4, success: false})

	st := b.stats(base.Add(-time.Second))
	zhtest.AssertEqual(t, 4, st.count)
	zhtest.AssertEqual(t, 25*time.Millisecond, st.rttAvg)
	zhtest.AssertEqual(t, 10*time.Millisecond, st.rttMin)
	zhtest.AssertEqual(t, 20*time.Millisecond, st.rttP50)
	zhtest.AssertEqual(t, 40*time.Millisecond, st.rttP90)
	zhtest.AssertEqual(t, 40*time.Millisecond, st.rttP99)
	zhtest.AssertEqual(t, 2.5, st.inFlightAvg)
	zhtest.AssertEqual(t, 1, st.failures)
	zhtest.AssertEqual(t, 0.25, st.failureRate)

	zhtest.AssertEqual(t, 0, b.stats(base.Add(time.Second)).count)
}

func TestSampleBuffer_Wraps(t *testing.T) {
	base := time.Unix(1000, 0)
	b := newSampleBuffer(3)

	for i := range 4 {
		b.add(sample{at: base, rtt: time.Duration(i+1) * 10 * time.Millisecond})
	}

	st := b.stats(base.Add(-time.Second))
	zhtest.AssertEqual(t, 3, st.count)
	zhtest.AssertEqual(t, 20*time.Millisecond, st.rttMin)
	zhtest.AssertEqual(t, 30*time.Millisecond, st.rttAvg)
	zhtest.AssertEqual(t, 30*time.Millisecond, st.rttP50)
}

func TestPercentile(t *testing.T) {
	zhtest.AssertEqual(t, time.Duration(0), percentile(nil, 50))

	one := []time.Duration{time.Second}
	zhtest.AssertEqual(t, time.Second, percentile(one, 50))
	zhtest.AssertEqual(t, time.Second, percentile(one, 100))

	many := []time.Duration{time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}
	zhtest.AssertEqual(t, time.Millisecond, percentile(many, 1))
	zhtest.AssertEqual(t, 3*time.Millisecond, percentile(many, 100))
}

func TestRegistry_LRU(t *testing.T) {
	cfg := resolvedConfig(Config{MaxKeys: new(2)})
	clock := newFakeClock()
	r := newRegistry(cfg, clock.Now, nil)

	ea := r.get("a")
	eb := r.get("b")
	r.unpin(ea)
	r.unpin(eb)

	ea = r.get("a")
	zhtest.AssertTrue(t, ea == r.entries["a"])
	r.unpin(ea)

	ec := r.get("c")
	r.unpin(ec)

	zhtest.AssertEqual(t, 2, r.len())
	_, ok := r.entries["a"]
	zhtest.AssertTrue(t, ok)
	_, ok = r.entries["b"]
	zhtest.AssertFalse(t, ok)
}

func newBlockingHandler(t *testing.T, cfg Config, skipPath string) (http.Handler, <-chan struct{}, func()) {
	t.Helper()

	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once

	h := New(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if skipPath != "" && r.URL.Path == skipPath {
			w.WriteHeader(http.StatusOK)
			return
		}
		once.Do(func() { close(started) })
		<-release
		w.WriteHeader(http.StatusOK)
	}))

	return h, started, func() { close(release) }
}

func TestMiddleware_Sheds(t *testing.T) {
	h, started, unblock := newBlockingHandler(t, Config{
		MinLimit:     1,
		MaxLimit:     1,
		InitialLimit: 1,
		Window:       time.Hour,
		LongWindow:   time.Hour,
		MaxProbes:    0,
		RetryAfter:   new(time.Second),
	}, "")

	var wg sync.WaitGroup
	wg.Go(func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	})
	<-started

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertWith(t, rec).
		Status(http.StatusServiceUnavailable).
		Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
		Header(httpx.HeaderRetryAfter, "1").
		JSONPathEqual("detail", "Service overloaded")

	unblock()
	wg.Wait()
}

func TestMiddleware_ExcludedPaths(t *testing.T) {
	h, started, unblock := newBlockingHandler(t, Config{
		MinLimit:      1,
		MaxLimit:      1,
		InitialLimit:  1,
		Window:        time.Hour,
		LongWindow:    time.Hour,
		MaxProbes:     0,
		ExcludedPaths: []string{"/health"},
	}, "/health")

	var wg sync.WaitGroup
	wg.Go(func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	})
	<-started

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	unblock()
	wg.Wait()
}

func TestMiddleware_Probe(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})

	h := New(Config{
		MinLimit:         1,
		MaxLimit:         1,
		InitialLimit:     1,
		Window:           time.Hour,
		LongWindow:       time.Hour,
		MaxProbes:        1,
		ProbeProbability: 1,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(http.StatusOK)
	}))

	var wg sync.WaitGroup
	wg.Go(func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	})
	<-entered

	probe := httptest.NewRecorder()
	wg.Go(func() {
		h.ServeHTTP(probe, httptest.NewRequest(http.MethodGet, "/", nil))
	})
	<-entered

	close(release)
	wg.Wait()

	zhtest.AssertWith(t, probe).Status(http.StatusOK)
}

func TestMiddleware_FailureMetric(t *testing.T) {
	h := New(Config{
		Window:     time.Hour,
		LongWindow: time.Hour,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertWith(t, rec).Status(http.StatusInternalServerError)
}

func TestMiddleware_KeyIsolation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once

	h := New(Config{
		MinLimit:     1,
		MaxLimit:     1,
		InitialLimit: 1,
		Window:       time.Hour,
		LongWindow:   time.Hour,
		MaxProbes:    0,
		KeyExtractor: func(r *http.Request) string { return r.Header.Get("X-Key") },
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Key") == "a" {
			once.Do(func() { close(started) })
			<-release
		}
		w.WriteHeader(http.StatusOK)
	}))

	var wg sync.WaitGroup
	wg.Go(func() {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Key", "a")
		h.ServeHTTP(httptest.NewRecorder(), req)
	})
	<-started

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Key", "b")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	close(release)
	wg.Wait()
}

func TestMiddleware_PriorityReservation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once

	h := New(Config{
		MinLimit:      2,
		MaxLimit:      2,
		InitialLimit:  2,
		ReservedSlots: 1,
		Window:        time.Hour,
		LongWindow:    time.Hour,
		MaxProbes:     0,
		PriorityFunc: func(r *http.Request) bool {
			return r.Header.Get("X-Priority") == "high"
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Block") == "1" {
			once.Do(func() { close(started) })
			<-release
		}
		w.WriteHeader(http.StatusOK)
	}))

	var wg sync.WaitGroup
	wg.Go(func() {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Block", "1")
		h.ServeHTTP(httptest.NewRecorder(), req)
	})
	<-started

	// Low priority is capped at limit - reserved slots.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusServiceUnavailable)

	// High priority can still use the reserved slot.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Priority", "high")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	close(release)
	wg.Wait()
}

func TestNew_PathConfigPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{
			ExcludedPaths: []string{"/excluded"},
			IncludedPaths: []string{"/included"},
		})
	})
}

func TestLoadShed_EvictionDoesNotBypassLimit(t *testing.T) {
	var mu sync.Mutex
	inFlight := map[string]int{}
	maxInFlight := map[string]int{}
	aStarted := make(chan struct{})
	releaseA := make(chan struct{})
	var startOnce sync.Once

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-Key")
		mu.Lock()
		inFlight[key]++
		maxInFlight[key] = max(maxInFlight[key], inFlight[key])
		mu.Unlock()

		if key == "a" && r.Header.Get("X-Block") == "true" {
			startOnce.Do(func() { close(aStarted) })
			<-releaseA
		}

		w.WriteHeader(http.StatusOK)

		mu.Lock()
		inFlight[key]--
		mu.Unlock()
	})

	middleware := New(Config{
		InitialLimit: 1,
		MinLimit:     1,
		MaxLimit:     1,
		MaxKeys:      new(1),
		MaxProbes:    0,
		KeyExtractor: func(r *http.Request) string {
			return r.Header.Get("X-Key")
		},
	})(handler)

	serve := func(key, block string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Key", key)
		req.Header.Set("X-Block", block)
		rec := httptest.NewRecorder()
		middleware.ServeHTTP(rec, req)
		return rec
	}

	aDone := make(chan struct{})
	go func() {
		defer close(aDone)
		serve("a", "true")
	}()

	select {
	case <-aStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("request A was not admitted")
	}

	// A limiter for another key must not evict the busy "a" limiter.
	zhtest.AssertWith(t, serve("b", "")).Status(http.StatusOK)

	// "a" is still saturated by the first request, so this is shed.
	zhtest.AssertWith(t, serve("a", "")).Status(http.StatusServiceUnavailable)

	mu.Lock()
	gotMax := maxInFlight["a"]
	mu.Unlock()
	zhtest.AssertEqual(t, 1, gotMax)

	close(releaseA)
	select {
	case <-aDone:
	case <-time.After(2 * time.Second):
		t.Fatal("request A did not finish")
	}

	// Once idle, the limiter is reusable and admits the next request.
	zhtest.AssertWith(t, serve("a", "")).Status(http.StatusOK)
}

func TestRegistry_KeepsBusyLimiter(t *testing.T) {
	clock := newFakeClock()
	r := newRegistry(resolvedConfig(Config{
		InitialLimit: 1,
		MinLimit:     1,
		MaxLimit:     1,
		MaxKeys:      new(1),
	}), clock.Now, nil)

	ea := r.get("a")
	adm, ok := ea.limiter.acquire(true)
	zhtest.AssertTrue(t, ok)
	r.unpin(ea)

	eb := r.get("b")
	r.unpin(eb)
	zhtest.AssertEqual(t, 2, r.len())

	ea.limiter.release(0, false, adm, true)

	ec := r.get("c")
	r.unpin(ec)
	zhtest.AssertEqual(t, 1, r.len())
}

func counterValue(t *testing.T, reg metrics.Registry, name string) float64 {
	t.Helper()
	for _, family := range reg.Gather() {
		if family.Name != name {
			continue
		}
		var total float64
		for _, metric := range family.Metrics {
			total += metric.Counter
		}
		return total
	}
	return 0
}

func TestMiddleware_PanicIsFailure(t *testing.T) {
	reg := metrics.NewRegistry()
	calls := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			panic("boom")
		}
		w.WriteHeader(http.StatusOK)
	})
	h := New(Config{Window: time.Hour, LongWindow: time.Hour})(handler)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(metrics.WithRegistry(req.Context(), reg))

	func() {
		defer func() {
			zhtest.AssertEqual(t, "boom", recover())
		}()
		h.ServeHTTP(httptest.NewRecorder(), req)
	}()
	zhtest.AssertEqual(t, float64(1), counterValue(t, reg, "loadshed_failures_total"))

	// The slot was released and the next request is admitted.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, float64(2), counterValue(t, reg, "loadshed_admitted_total"))
}

func TestMiddleware_AbortHandlerIsNotFailure(t *testing.T) {
	reg := metrics.NewRegistry()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	})
	h := New(Config{Window: time.Hour, LongWindow: time.Hour})(handler)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(metrics.WithRegistry(req.Context(), reg))

	func() {
		defer func() {
			zhtest.AssertEqual(t, http.ErrAbortHandler, recover())
		}()
		h.ServeHTTP(httptest.NewRecorder(), req)
	}()

	zhtest.AssertEqual(t, float64(0), counterValue(t, reg, "loadshed_failures_total"))
	zhtest.AssertEqual(t, float64(1), counterValue(t, reg, "loadshed_admitted_total"))
}

func TestLimiter_FinishPanicFailsProbe(t *testing.T) {
	cfg := aimdConfig()
	cfg.InitialLimit = 2
	cfg.MaxLimit = 2
	cfg.MaxProbes = 1
	cfg.ProbeProbability = 1

	clock := newFakeClock()
	l := newTestLimiter(cfg, clock, func() float64 { return 0 })
	acquireN(l, 2)

	adm, ok := l.acquire(true)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, adm.probe)

	success, observed := l.finish(50*time.Millisecond, true, adm, http.StatusOK, errors.New("boom"))
	zhtest.AssertFalse(t, success)
	zhtest.AssertTrue(t, observed)
	zhtest.AssertEqual(t, 1, l.Limit())
}

func TestLimiter_FinishAbortReleasesProbe(t *testing.T) {
	cfg := aimdConfig()
	cfg.InitialLimit = 2
	cfg.MaxLimit = 2
	cfg.MaxProbes = 1
	cfg.ProbeProbability = 1

	clock := newFakeClock()
	l := newTestLimiter(cfg, clock, func() float64 { return 0 })
	acquireN(l, 2)

	adm, ok := l.acquire(true)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, adm.probe)

	success, observed := l.finish(50*time.Millisecond, true, adm, http.StatusOK, http.ErrAbortHandler)
	zhtest.AssertFalse(t, success)
	zhtest.AssertFalse(t, observed)
	zhtest.AssertEqual(t, 2, l.Limit())
	zhtest.AssertEqual(t, 2, l.InFlight())

	// The probe slot was released, so another probe is admitted.
	adm, ok = l.acquire(true)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, adm.probe)
}

func TestLimiter_WarmupFailedProbeReducesLimit(t *testing.T) {
	cfg := aimdConfig()
	cfg.InitialLimit = 2
	cfg.MaxLimit = 2
	cfg.MaxProbes = 1
	cfg.ProbeProbability = 1
	cfg.Warmup = time.Hour
	cfg.WarmupFactor = 3

	clock := newFakeClock()
	l := newTestLimiter(cfg, clock, func() float64 { return 0 })
	acquireN(l, 2)

	adm, ok := l.acquire(true)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, adm.probe)

	// A failed probe reduces the limit even during warm-up.
	l.finish(50*time.Millisecond, true, adm, http.StatusOK, errors.New("boom"))
	zhtest.AssertEqual(t, 1, l.Limit())

	// Normal evaluation still applies the warm-up floor afterwards.
	advanceAndObserve(l, clock, 10*time.Millisecond, true)
	zhtest.AssertEqual(t, 2, l.Limit())
}

func TestAcceptsSSE(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		want   bool
	}{
		{"exact", []string{"text/event-stream"}, true},
		{"with quality", []string{"text/event-stream;q=0.5"}, true},
		{"with parameter", []string{"text/event-stream; charset=utf-8"}, true},
		{"in list", []string{"text/html, text/event-stream"}, true},
		{"multiple headers", []string{"text/html", "text/event-stream"}, true},
		{"type wildcard", []string{"text/*"}, false},
		{"any wildcard", []string{"*/*"}, false},
		{"q=0 refused", []string{"text/event-stream;q=0"}, false},
		{"other type", []string{"application/json"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := http.Header{}
			for _, value := range tt.values {
				h.Add(httpx.HeaderAccept, value)
			}
			zhtest.AssertEqual(t, tt.want, acceptsSSE(h))
		})
	}
}

func TestNew_RejectsInvalidConfig(t *testing.T) {
	tests := []Config{
		{MinLimit: -1},
		{MaxLimit: 2, MinLimit: 5},
		{StatusCode: http.StatusOK},
		{MaxKeys: new(-1)},
	}
	for _, cfg := range tests {
		zhtest.AssertPanic(t, func() { New(cfg) })
	}
}
