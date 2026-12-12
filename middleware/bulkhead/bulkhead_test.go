package bulkhead

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestMiddleware_AdmitsAndReleases(t *testing.T) {
	var calls int
	h := New(Config{Limit: 2})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))

	for range 3 {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		zhtest.AssertWith(t, rec).Status(http.StatusOK)
	}

	zhtest.AssertEqual(t, 3, calls)
}

func TestMiddleware_RejectsWhenSaturated(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup

	h := New(Config{Limit: 1})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { entered <- struct{}{} })
		<-release
		w.WriteHeader(http.StatusOK)
	}))

	wg.Go(func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	})
	<-entered

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertWith(t, rec).
		Status(http.StatusServiceUnavailable).
		Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
		Header(httpx.HeaderRetryAfter, "1").
		JSONPathEqual("detail", "Service unavailable")

	close(release)
	wg.Wait()
}

func TestMiddleware_Queues(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})

	h := New(Config{
		Limit:       1,
		QueueSize:   1,
		WaitTimeout: time.Second,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		if r.Header.Get("X-Block") == "1" {
			<-release
		}
		w.WriteHeader(http.StatusOK)
	}))

	firstDone := make(chan struct{})
	go func() {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Block", "1")
		h.ServeHTTP(httptest.NewRecorder(), req)
		close(firstDone)
	}()
	<-entered

	secondDone := make(chan struct{})
	var secondRec *httptest.ResponseRecorder
	go func() {
		secondRec = httptest.NewRecorder()
		h.ServeHTTP(secondRec, httptest.NewRequest(http.MethodGet, "/", nil))
		close(secondDone)
	}()

	// Give the second request time to enter the queue, then release the first.
	time.Sleep(20 * time.Millisecond)
	select {
	case <-secondDone:
		t.Fatal("queued request completed before a slot was released")
	default:
	}
	close(release)

	select {
	case <-secondDone:
	case <-time.After(time.Second):
		t.Fatal("queued request was not admitted")
	}
	<-firstDone
	zhtest.AssertWith(t, secondRec).Status(http.StatusOK)
}

func TestMiddleware_WaitTimeout(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup

	h := New(Config{
		Limit:       1,
		QueueSize:   1,
		WaitTimeout: 10 * time.Millisecond,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { entered <- struct{}{} })
		<-release
		w.WriteHeader(http.StatusOK)
	}))

	wg.Go(func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	})
	<-entered

	start := time.Now()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertWith(t, rec).Status(http.StatusServiceUnavailable)
	zhtest.AssertTrue(t, time.Since(start) >= 9*time.Millisecond)

	close(release)
	wg.Wait()
}

func TestMiddleware_CustomStatusAndMessage(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	zero := time.Duration(0)

	h := New(Config{
		Limit:      1,
		StatusCode: http.StatusTooManyRequests,
		Message:    "Too many concurrent requests",
		RetryAfter: &zero,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { entered <- struct{}{} })
		<-release
		w.WriteHeader(http.StatusOK)
	}))

	wg.Go(func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	})
	<-entered

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertWith(t, rec).
		Status(http.StatusTooManyRequests).
		JSONPathEqual("detail", "Too many concurrent requests")
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderRetryAfter))

	close(release)
	wg.Wait()
}

func TestMiddleware_KeyIsolation(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup

	h := New(Config{
		Limit:        1,
		KeyExtractor: func(r *http.Request) string { return r.Header.Get("X-Key") },
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Key") == "a" {
			once.Do(func() { entered <- struct{}{} })
			<-release
		}
		w.WriteHeader(http.StatusOK)
	}))

	wg.Go(func() {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Key", "a")
		h.ServeHTTP(httptest.NewRecorder(), req)
	})
	<-entered

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Key", "b")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	close(release)
	wg.Wait()
}

func TestMiddleware_ExcludedPaths(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup

	h := New(Config{
		Limit:         1,
		ExcludedPaths: []string{"/health"},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			once.Do(func() { entered <- struct{}{} })
			<-release
		}
		w.WriteHeader(http.StatusOK)
	}))

	wg.Go(func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	})
	<-entered

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	close(release)
	wg.Wait()
}

func TestMiddleware_IncludedPaths(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup

	h := New(Config{
		Limit:         1,
		IncludedPaths: []string{"/limited"},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/limited" {
			once.Do(func() { entered <- struct{}{} })
			<-release
		}
		w.WriteHeader(http.StatusOK)
	}))

	wg.Go(func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/limited", nil))
	})
	<-entered

	// Paths outside IncludedPaths bypass the limiter.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/other", nil))
	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	// Paths inside IncludedPaths are limited.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/limited", nil))
	zhtest.AssertWith(t, rec).Status(http.StatusServiceUnavailable)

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

func TestNew_Defaults(t *testing.T) {
	h := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertWith(t, rec).Status(http.StatusNoContent)
}

func TestBulkhead_EvictionDoesNotBypassLimit(t *testing.T) {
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
		Limit:   1,
		MaxKeys: new(1),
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

	// "a" is still saturated by the first request, so this is rejected.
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
