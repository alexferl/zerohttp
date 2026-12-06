package loadshed

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	zconfig "github.com/alexferl/zerohttp/internal/config"
	"github.com/alexferl/zerohttp/zhtest"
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

func newTestLimiter(cfg Config, clock *fakeClock) *limiter {
	return newLimiter(normalizeConfig(cfg), clock.Now)
}

func TestLimiter_AIMD(t *testing.T) {
	base := Config{
		MinLimit:          1,
		MaxLimit:          100,
		InitialLimit:      10,
		TargetLatency:     100 * time.Millisecond,
		Window:            time.Second,
		LongWindow:        10 * time.Second,
		IncreaseThreshold: 1,
		DecreaseThreshold: 2,
		MinSamples:        1,
		IncreaseStep:      1,
		DecreaseFactor:    0.5,
		MaxProbes:         0,
	}

	tests := []struct {
		name     string
		override Config
		saturate bool
		rtt      time.Duration
		want     int
	}{
		{"increase", Config{InitialLimit: 2}, false, 100 * time.Millisecond, 3},
		{"hold when slow but not saturated", Config{InitialLimit: 10}, false, 500 * time.Millisecond, 10},
		{"decrease when saturated", Config{InitialLimit: 10}, true, 500 * time.Millisecond, 5},
		{"increase clamps to max", Config{InitialLimit: 4, MaxLimit: 5, IncreaseStep: 10}, false, 100 * time.Millisecond, 5},
		{"decrease clamps to min", Config{InitialLimit: 4, MinLimit: 3}, true, 500 * time.Millisecond, 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			zconfig.Merge(&cfg, tt.override)

			clock := newFakeClock()
			l := newTestLimiter(cfg, clock)

			l.acquire()
			l.release(tt.rtt, true, false)
			clock.Advance(cfg.Window)

			if tt.saturate {
				for range l.Limit() {
					l.acquire()
				}
				l.acquire()
				l.release(tt.rtt, true, false)
			} else {
				l.acquire()
				l.release(tt.rtt, true, false)
			}

			zhtest.AssertEqual(t, tt.want, l.Limit())
		})
	}
}

func TestLimiter_Probes(t *testing.T) {
	l := newTestLimiter(Config{
		MinLimit:     2,
		MaxLimit:     2,
		InitialLimit: 2,
		MaxProbes:    1,
	}, newFakeClock())

	admitted, probe := l.acquire()
	zhtest.AssertTrue(t, admitted)
	zhtest.AssertFalse(t, probe)

	admitted, probe = l.acquire()
	zhtest.AssertTrue(t, admitted)
	zhtest.AssertFalse(t, probe)

	admitted, probe = l.acquire()
	zhtest.AssertTrue(t, admitted)
	zhtest.AssertTrue(t, probe)

	admitted, probe = l.acquire()
	zhtest.AssertFalse(t, admitted)
	zhtest.AssertFalse(t, probe)

	l.release(0, false, true)

	admitted, probe = l.acquire()
	zhtest.AssertTrue(t, admitted)
	zhtest.AssertTrue(t, probe)
}

func TestLimiter_ObservedMinBaseline(t *testing.T) {
	clock := newFakeClock()
	l := newTestLimiter(Config{
		MinLimit:          1,
		MaxLimit:          10,
		InitialLimit:      4,
		Window:            time.Second,
		LongWindow:        10 * time.Second,
		IncreaseThreshold: 1,
		DecreaseThreshold: 2,
		MinSamples:        1,
		IncreaseStep:      1,
		DecreaseFactor:    0.5,
		MaxProbes:         0,
	}, clock)

	l.acquire()
	l.release(50*time.Millisecond, true, false)
	clock.Advance(time.Second)
	l.acquire()
	l.release(150*time.Millisecond, true, false)

	// avg = 100ms, min = 50ms, queue = 4 * (1 - 50/100) = 2.
	zhtest.AssertEqual(t, 2.0, l.Queue())
	zhtest.AssertEqual(t, 4, l.Limit())
}

func TestLimiter_LongWindowSmoothsShortWindow(t *testing.T) {
	clock := newFakeClock()
	l := newTestLimiter(Config{
		MinLimit:          1,
		MaxLimit:          100,
		InitialLimit:      10,
		TargetLatency:     100 * time.Millisecond,
		Window:            time.Second,
		LongWindow:        10 * time.Second,
		IncreaseThreshold: 1,
		DecreaseThreshold: 2,
		MinSamples:        1,
		IncreaseStep:      1,
		DecreaseFactor:    0.5,
		MaxProbes:         0,
	}, clock)

	for range 10 {
		l.acquire()
	}
	l.acquire()

	now := clock.Now()
	l.short.add(500*time.Millisecond, now)
	l.long.add(50*time.Millisecond, now)

	shortCandidate := l.candidate(&l.short, now)
	longCandidate := l.candidate(&l.long, now)

	zhtest.AssertEqual(t, 5, shortCandidate)
	zhtest.AssertEqual(t, 11, longCandidate)
	zhtest.AssertEqual(t, 11, max(shortCandidate, longCandidate))
}

func TestLimiter_ReleaseWithoutSample(t *testing.T) {
	l := newTestLimiter(Config{
		MinLimit:     1,
		MaxLimit:     10,
		InitialLimit: 2,
		Window:       time.Millisecond,
		LongWindow:   time.Millisecond,
		MaxProbes:    0,
	}, newFakeClock())

	l.acquire()
	l.release(time.Second, false, false)

	zhtest.AssertEqual(t, 2, l.Limit())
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
		RetryAfter:   time.Second,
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

func TestNew_PathConfigPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{
			ExcludedPaths: []string{"/excluded"},
			IncludedPaths: []string{"/included"},
		})
	})
}
