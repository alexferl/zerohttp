package cache

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met before timeout")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCache_SingleflightCoalescesMisses(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		once.Do(func() { close(started) })
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("shared"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	const n = 8
	results := make([]string, n)
	statuses := make([]int, n)

	var wg sync.WaitGroup
	begin := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-begin
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sf", nil))
			results[i] = rec.Body.String()
			statuses[i] = rec.Code
		}(i)
	}

	close(begin)
	<-started
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	zhtest.AssertEqual(t, int32(1), calls.Load())
	for i := range n {
		zhtest.AssertEqual(t, http.StatusOK, statuses[i])
		zhtest.AssertEqual(t, "shared", results[i])
	}
}

func TestCache_SingleflightDisabled(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("response"))
	})

	h := New(Config{
		DefaultTTL:   time.Minute,
		Singleflight: new(false),
	})(handler)

	const n = 4
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/no-sf", nil))
			zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		})
	}

	waitFor(t, 2*time.Second, func() bool { return calls.Load() == n })
	close(release)
	wg.Wait()

	zhtest.AssertEqual(t, int32(n), calls.Load())
}

func TestCache_SingleflightNonCacheable(t *testing.T) {
	var calls atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(10 * time.Millisecond)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	const n = 4
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/error", nil))
			zhtest.AssertEqual(t, http.StatusInternalServerError, rec.Code)
		})
	}
	wg.Wait()

	// Non-cacheable responses cannot be replayed, so every request executes
	// the handler.
	zhtest.AssertEqual(t, int32(n), calls.Load())
}

func TestCache_StaleWhileRevalidate(t *testing.T) {
	store := NewMemoryStore(10)
	cfg := Config{
		DefaultTTL:   time.Minute,
		StaleTTL:     time.Minute,
		CacheControl: "public, max-age=60",
		Store:        store,
	}

	var calls atomic.Int32
	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("fresh"))
	})

	h := New(cfg)(handler)

	req := httptest.NewRequest(http.MethodGet, "/swr", nil)

	// Mirror the headers the middleware stores when the origin omits
	// Cache-Control: the configured freshness plus stale-while-revalidate.
	stale := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderContentType:  {httpx.MIMETextPlain},
			httpx.HeaderCacheControl: {"public, max-age=60, stale-while-revalidate=60"},
		},
		Body:         []byte("stale"),
		LastModified: time.Now().Add(-2 * time.Minute),
		StoredAt:     time.Now().Add(-90 * time.Second),
	}
	key := seedCache(t, store, req, DefaultConfig().Vary, stale, 2*time.Minute)

	reg := metrics.NewRegistry()
	ctx := metrics.WithRegistry(context.Background(), reg)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req.WithContext(ctx))

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "stale", rec.Body.String())
	assertCacheStatus(t, rec.Header(), "hit", "ttl=-", "detail=stale-while-revalidate")
	zhtest.AssertContains(t, rec.Header().Get(httpx.HeaderCacheControl), "stale-while-revalidate=60")

	waitFor(t, 2*time.Second, func() bool { return calls.Load() == 1 })
	close(release)

	waitFor(t, 2*time.Second, func() bool {
		record, found, err := store.Get(context.Background(), key)
		return err == nil && found && string(record.Body) == "fresh"
	})

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/swr", nil))

	zhtest.AssertEqual(t, "fresh", rec.Body.String())
	assertCacheStatus(t, rec.Header(), "hit")

	families := reg.Gather()
	var staleCount float64
	for _, family := range families {
		if family.Name != "cache_requests_total" {
			continue
		}
		for _, metric := range family.Metrics {
			if metric.Labels["result"] == "stale" {
				staleCount = metric.Counter
			}
		}
	}
	zhtest.AssertEqual(t, float64(1), staleCount)
}

func TestCache_StaleRefreshCoalesced(t *testing.T) {
	store := NewMemoryStore(10)
	cfg := Config{
		DefaultTTL: time.Minute,
		StaleTTL:   time.Minute,
		Store:      store,
	}

	var calls atomic.Int32
	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("fresh"))
	})

	h := New(cfg)(handler)

	req := httptest.NewRequest(http.MethodGet, "/swr-coalesced", nil)
	stale := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=60, stale-while-revalidate=60"},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-90 * time.Second),
	}
	key := seedCache(t, store, req, DefaultConfig().Vary, stale, 2*time.Minute)

	const n = 4
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/swr-coalesced", nil))
			zhtest.AssertEqual(t, "stale", rec.Body.String())
		})
	}
	wg.Wait()

	waitFor(t, 2*time.Second, func() bool { return calls.Load() == 1 })
	close(release)

	waitFor(t, 2*time.Second, func() bool {
		record, found, err := store.Get(context.Background(), key)
		return err == nil && found && string(record.Body) == "fresh"
	})
	zhtest.AssertEqual(t, int32(1), calls.Load())
}

func TestCache_StaleBeyondWindow(t *testing.T) {
	store := NewMemoryStore(10)
	cfg := Config{
		DefaultTTL: time.Minute,
		StaleTTL:   time.Minute,
		Store:      store,
	}

	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("fresh"))
	})

	h := New(cfg)(handler)

	req := httptest.NewRequest(http.MethodGet, "/expired", nil)
	record := Record{
		StatusCode: http.StatusOK,
		Body:       []byte("stale"),
		StoredAt:   time.Now().Add(-3 * time.Minute),
	}
	seedCache(t, store, req, DefaultConfig().Vary, record, 10*time.Minute)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "fresh", rec.Body.String())
	assertCacheStatus(t, rec.Header(), "fwd=miss")
	zhtest.AssertEqual(t, int32(1), calls.Load())
}

func TestCache_StaleDisabledTreatsOldAsFresh(t *testing.T) {
	store := NewMemoryStore(10)
	cfg := Config{
		DefaultTTL:    time.Minute,
		Store:         store,
		RespectOrigin: new(false),
	}

	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("fresh"))
	})

	h := New(cfg)(handler)

	req := httptest.NewRequest(http.MethodGet, "/old", nil)
	record := Record{
		StatusCode: http.StatusOK,
		Body:       []byte("stale"),
		StoredAt:   time.Now().Add(-2 * time.Minute),
	}
	seedCache(t, store, req, DefaultConfig().Vary, record, 10*time.Minute)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, "stale", rec.Body.String())
	assertCacheStatus(t, rec.Header(), "hit")
	zhtest.AssertEqual(t, int32(0), calls.Load())
}

func TestCache_RefreshTimeout(t *testing.T) {
	store := NewMemoryStore(10)
	var refreshes atomic.Int32
	finished := make(chan struct{}, 4)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshes.Add(1)
		<-r.Context().Done()
		finished <- struct{}{}
	})

	cfg := Config{
		DefaultTTL:     time.Minute,
		StaleTTL:       time.Minute,
		RefreshTimeout: 50 * time.Millisecond,
		Store:          store,
	}
	h := New(cfg)(handler)

	req := httptest.NewRequest(http.MethodGet, "/refresh-timeout", nil)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=60, stale-while-revalidate=60"},
			httpx.HeaderETag:         {`"v1"`},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-90 * time.Second),
		ETag:     `"v1"`,
	}
	seedCache(t, store, req, DefaultConfig().Vary, record, 2*time.Minute)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit", "detail=stale-while-revalidate")

	waitFor(t, 2*time.Second, func() bool { return refreshes.Load() == 1 })
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("background refresh did not time out")
	}

	// A timed-out refresh must release the per-key guard.
	waitFor(t, 2*time.Second, func() bool {
		h.ServeHTTP(httptest.NewRecorder(), req)
		return refreshes.Load() >= 2
	})
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("second background refresh did not time out")
	}
}

func TestCacheControlValue(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		want string
	}{
		{"disabled", Config{CacheControl: "public, max-age=60"}, "public, max-age=60"},
		{
			"appended",
			Config{CacheControl: "public, max-age=60", StaleTTL: 30 * time.Second},
			"public, max-age=60, stale-while-revalidate=30",
		},
		{
			"only swr",
			Config{StaleTTL: 30 * time.Second},
			"stale-while-revalidate=30",
		},
		{
			"already present",
			Config{CacheControl: "public, stale-while-revalidate=10", StaleTTL: 30 * time.Second},
			"public, stale-while-revalidate=10",
		},
		{
			"sub-second stale",
			Config{CacheControl: "public", StaleTTL: 500 * time.Millisecond},
			"public",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, cacheControlValue(tt.cfg))
		})
	}
}

// blockingResponseWriter blocks the first client write so a test can observe
// whether waiters are released before the leader's write completes.
type blockingResponseWriter struct {
	*httptest.ResponseRecorder
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (w *blockingResponseWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.entered) })
	<-w.release
	return w.ResponseRecorder.Write(p)
}

func TestCache_SingleflightLeaderWriteDoesNotBlockWaiters(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("shared"))
	})
	h := New(Config{DefaultTTL: time.Minute})(handler)

	leader := &blockingResponseWriter{
		ResponseRecorder: httptest.NewRecorder(),
		entered:          make(chan struct{}),
		release:          make(chan struct{}),
	}
	leaderDone := make(chan struct{})
	go func() {
		defer close(leaderDone)
		h.ServeHTTP(leader, httptest.NewRequest(http.MethodGet, "/sf-write", nil))
	}()

	select {
	case <-leader.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("leader did not reach the client write")
	}

	// The singleflight slot must already be released, so a second request
	// completes even though the leader's client write is still blocked.
	waiterDone := make(chan struct{})
	go func() {
		defer close(waiterDone)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sf-write", nil))
		zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		zhtest.AssertEqual(t, "shared", rec.Body.String())
	}()

	select {
	case <-waiterDone:
	case <-time.After(2 * time.Second):
		t.Fatal("waiter blocked behind the leader's client write")
	}

	close(leader.release)
	<-leaderDone
	zhtest.AssertEqual(t, int32(1), calls.Load())
}

func TestCache_HEADMissIncludesValidators(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, _ = w.Write([]byte("hello"))
	})
	h := New(Config{DefaultTTL: time.Minute})(handler)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/head-validators", nil))

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "", rec.Body.String())
	zhtest.AssertTrue(t, rec.Header().Get(httpx.HeaderETag) != "")
	zhtest.AssertTrue(t, rec.Header().Get(httpx.HeaderLastModified) != "")
}

func TestCache_HEADMissWithoutBodyOmitsGeneratedETag(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		w.WriteHeader(http.StatusOK)
	})
	h := New(Config{DefaultTTL: time.Minute})(handler)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/head-empty", nil))

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderETag))
	zhtest.AssertTrue(t, rec.Header().Get(httpx.HeaderLastModified) != "")
}

func TestCache_HEADMissIsNotStored(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, _ = w.Write([]byte("hello"))
	})
	h := New(Config{DefaultTTL: time.Minute})(handler)

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodHead, "/head-not-stored", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/head-not-stored", nil))

	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_BackgroundRefreshIsMarked(t *testing.T) {
	var background, foreground atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsBackgroundRefresh(r.Context()) {
			background.Store(true)
		} else {
			foreground.Store(true)
		}
		w.Header().Set(httpx.HeaderETag, `"v1"`)
		w.Header().Set(httpx.HeaderCacheControl, "max-age=0, stale-while-revalidate=60")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("body"))
	})
	h := New(Config{DefaultTTL: time.Minute})(handler)

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/bg-marked", nil))
	// The stored response is immediately stale but inside the SWR window.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/bg-marked", nil))

	waitFor(t, 2*time.Second, background.Load)
	zhtest.AssertTrue(t, foreground.Load())
}
