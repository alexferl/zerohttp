package cache

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/zhtest"
)

func TestCache_Revalidation304(t *testing.T) {
	var calls atomic.Int32
	var revalidated atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(httpx.HeaderIfNoneMatch) == `"v1"` {
			revalidated.Store(true)
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			w.Header().Set("X-Merged", "yes")
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=0")
		w.Header().Set(httpx.HeaderETag, `"v1"`)
		_, _ = w.Write([]byte("stored"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	req := httptest.NewRequest(http.MethodGet, "/revalidate", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss", "stored")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=stale", "fwd-status=304", "ttl=")
	zhtest.AssertEqual(t, "stored", w.Body.String())
	zhtest.AssertEqual(t, "public, max-age=60", w.Header().Get(httpx.HeaderCacheControl))
	zhtest.AssertEqual(t, "yes", w.Header().Get("X-Merged"))
	zhtest.AssertTrue(t, revalidated.Load())

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, "stored", w.Body.String())
	zhtest.AssertEqual(t, "yes", w.Header().Get("X-Merged"))
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_RevalidationClient304(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(httpx.HeaderIfNoneMatch) == `"v1"` {
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=0")
		w.Header().Set(httpx.HeaderETag, `"v1"`)
		_, _ = w.Write([]byte("stored"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	req := httptest.NewRequest(http.MethodGet, "/client-304", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss", "stored")

	req = httptest.NewRequest(http.MethodGet, "/client-304", nil)
	req.Header.Set(httpx.HeaderIfNoneMatch, `"v1"`)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)

	zhtest.AssertEqual(t, http.StatusNotModified, w.Code)
	zhtest.AssertEmpty(t, w.Body.String())
	zhtest.AssertEqual(t, `"v1"`, w.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, "public, max-age=60", w.Header().Get(httpx.HeaderCacheControl))
	assertCacheStatus(t, w.Header(), "fwd=stale", "fwd-status=304")
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_RevalidationReplaces(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(httpx.HeaderIfNoneMatch) == `"v1"` {
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			w.Header().Set(httpx.HeaderETag, `"v2"`)
			_, _ = w.Write([]byte("new"))
			return
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=0")
		w.Header().Set(httpx.HeaderETag, `"v1"`)
		_, _ = w.Write([]byte("old"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	req := httptest.NewRequest(http.MethodGet, "/replace", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss", "stored")
	zhtest.AssertEqual(t, "old", w.Body.String())

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=stale", "fwd-status=200", "stored")
	zhtest.AssertEqual(t, "new", w.Body.String())
	zhtest.AssertEqual(t, `"v2"`, w.Header().Get(httpx.HeaderETag))

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, "new", w.Body.String())
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_RevalidationSingleflight(t *testing.T) {
	var revalidations atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(httpx.HeaderIfNoneMatch) == `"v1"` {
			revalidations.Add(1)
			once.Do(func() { close(started) })
			<-release
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=0")
		w.Header().Set(httpx.HeaderETag, `"v1"`)
		_, _ = w.Write([]byte("stored"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	warm := httptest.NewRecorder()
	h.ServeHTTP(warm, httptest.NewRequest(http.MethodGet, "/revalidate-sf", nil))
	assertCacheStatus(t, warm.Header(), "fwd=miss", "stored")

	const n = 8
	var wg sync.WaitGroup
	begin := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-begin
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/revalidate-sf", nil))
			zhtest.AssertEqual(t, "stored", w.Body.String())
		}()
	}

	close(begin)
	<-started
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	zhtest.AssertEqual(t, int32(1), revalidations.Load())
}

func TestCache_StaleIfErrorFullFetch(t *testing.T) {
	store := NewMemoryStore(10)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=0, stale-if-error=60"},
			"X-Stale":                {"1"},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-10 * time.Second),
	}
	req := httptest.NewRequest(http.MethodGet, "/sie", nil)
	seedCache(t, store, req, DefaultConfig.Vary, record, time.Minute)

	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-Error", "1")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	zhtest.AssertEqual(t, http.StatusOK, w.Code)
	zhtest.AssertEqual(t, "stale", w.Body.String())
	zhtest.AssertEmpty(t, w.Header().Get("X-Error"))
	zhtest.AssertEqual(t, "1", w.Header().Get("X-Stale"))
	assertCacheStatus(t, w.Header(), "fwd=stale", "fwd-status=500", "ttl=-", "detail=stale-if-error")
	zhtest.AssertEqual(t, int32(1), calls.Load())
}

func TestCache_StaleIfErrorFullFetchSuccess(t *testing.T) {
	store := NewMemoryStore(10)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=0, stale-if-error=60"},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-10 * time.Second),
	}
	req := httptest.NewRequest(http.MethodGet, "/sie-success", nil)
	seedCache(t, store, req, DefaultConfig.Vary, record, time.Minute)

	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("fresh"))
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	zhtest.AssertEqual(t, "fresh", w.Body.String())
	assertCacheStatus(t, w.Header(), "fwd=miss", "fwd-status=200", "stored")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/sie-success", nil))
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, "fresh", w.Body.String())
	zhtest.AssertEqual(t, int32(1), calls.Load())
}

func TestCache_StaleIfErrorRevalidation(t *testing.T) {
	store := NewMemoryStore(10)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=0, stale-if-error=60"},
			httpx.HeaderETag:         {`"v1"`},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-10 * time.Second),
		ETag:     `"v1"`,
	}
	req := httptest.NewRequest(http.MethodGet, "/sie-revalidate", nil)
	seedCache(t, store, req, DefaultConfig.Vary, record, time.Minute)

	var calls atomic.Int32
	var conditional atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(httpx.HeaderIfNoneMatch) == `"v1"` {
			conditional.Store(true)
		}
		w.Header().Set("X-Error", "1")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	zhtest.AssertEqual(t, http.StatusOK, w.Code)
	zhtest.AssertEqual(t, "stale", w.Body.String())
	zhtest.AssertEmpty(t, w.Header().Get("X-Error"))
	assertCacheStatus(t, w.Header(), "fwd=stale", "fwd-status=500", "detail=stale-if-error")
	zhtest.AssertEqual(t, int32(1), calls.Load())
	zhtest.AssertTrue(t, conditional.Load())
}

func TestCache_StaleIfErrorExpired(t *testing.T) {
	store := NewMemoryStore(10)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=0, stale-if-error=5"},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-10 * time.Second),
	}
	req := httptest.NewRequest(http.MethodGet, "/sie-expired", nil)
	seedCache(t, store, req, DefaultConfig.Vary, record, time.Minute)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, w.Code)
	zhtest.AssertEqual(t, "error", w.Body.String())
}

func TestCache_StaleIfErrorMustRevalidate(t *testing.T) {
	store := NewMemoryStore(10)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=0, stale-if-error=60, must-revalidate"},
			httpx.HeaderETag:         {`"v1"`},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-10 * time.Second),
		ETag:     `"v1"`,
	}
	req := httptest.NewRequest(http.MethodGet, "/sie-must", nil)
	seedCache(t, store, req, DefaultConfig.Vary, record, time.Minute)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, w.Code)
	zhtest.AssertEqual(t, "error", w.Body.String())
	assertCacheStatus(t, w.Header(), "fwd=stale", "fwd-status=500")
}

func TestCache_StaleIfErrorRequestNoCache(t *testing.T) {
	store := NewMemoryStore(10)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=0, stale-if-error=60"},
			httpx.HeaderETag:         {`"v1"`},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-10 * time.Second),
		ETag:     `"v1"`,
	}
	req := httptest.NewRequest(http.MethodGet, "/sie-request", nil)
	seedCache(t, store, req, DefaultConfig.Vary, record, time.Minute)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)
	req.Header.Set(httpx.HeaderCacheControl, httpx.CacheControlNoCache)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, w.Code)
	zhtest.AssertEqual(t, "error", w.Body.String())
	assertCacheStatus(t, w.Header(), "fwd=request", "fwd-status=500")
}

func TestCache_StaleIfErrorFullFetchSingleflight(t *testing.T) {
	store := NewMemoryStore(10)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=0, stale-if-error=60"},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-10 * time.Second),
	}
	req := httptest.NewRequest(http.MethodGet, "/sie-sf", nil)
	seedCache(t, store, req, DefaultConfig.Vary, record, time.Minute)

	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		once.Do(func() { close(started) })
		<-release
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	const n = 4
	results := make([]string, n)
	var wg sync.WaitGroup
	begin := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-begin
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/sie-sf", nil))
			results[i] = w.Body.String()
		}(i)
	}

	close(begin)
	<-started
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	for i := 0; i < n; i++ {
		zhtest.AssertEqual(t, "stale", results[i])
	}
	zhtest.AssertEqual(t, int32(1), calls.Load())
}

func TestCache_StaleWhileRevalidateConditional(t *testing.T) {
	store := NewMemoryStore(10)
	var calls atomic.Int32
	var conditional atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(httpx.HeaderIfNoneMatch) == `"v1"` {
			conditional.Store(true)
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60, stale-while-revalidate=60")
			w.Header().Set("X-Refreshed", "1")
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("fresh"))
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	req := httptest.NewRequest(http.MethodGet, "/swr-conditional", nil)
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
	key := seedCache(t, store, req, DefaultConfig.Vary, record, 2*time.Minute)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit", "detail=stale-while-revalidate")
	zhtest.AssertEqual(t, "stale", w.Body.String())

	waitFor(t, 2*time.Second, func() bool {
		updated, found, err := store.Get(context.Background(), key)
		return err == nil && found && http.Header(updated.Headers).Get("X-Refreshed") == "1"
	})
	zhtest.AssertTrue(t, conditional.Load())

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/swr-conditional", nil))
	assertCacheStatus(t, w.Header(), "hit", "ttl=")
	zhtest.AssertEqual(t, "stale", w.Body.String())
	zhtest.AssertEqual(t, "1", w.Header().Get("X-Refreshed"))
	zhtest.AssertEqual(t, int32(1), calls.Load())
}

func TestCache_RevalidationVaryChange(t *testing.T) {
	store := NewMemoryStore(10)
	req := httptest.NewRequest(http.MethodGet, "/vary-change", nil)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	req.Header.Set(httpx.HeaderAcceptLanguage, "en")
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=0"},
			httpx.HeaderETag:         {`"v1"`},
		},
		Body:     []byte("stored"),
		StoredAt: time.Now().Add(-time.Second),
		ETag:     `"v1"`,
	}
	seedCache(t, store, req, []string{httpx.HeaderAccept}, record, time.Minute)

	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(httpx.HeaderIfNoneMatch) == `"v1"` {
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			w.Header().Set(httpx.HeaderVary, httpx.HeaderAcceptLanguage)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("fresh"))
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store, Vary: []string{httpx.HeaderAccept}})(handler)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=stale", "fwd-status=304")
	zhtest.AssertEqual(t, "stored", w.Body.String())
	varyFields, _ := ParseVary(w.Header().Values(httpx.HeaderVary))
	zhtest.AssertTrue(t, slices.Contains(varyFields, httpx.HeaderAccept))
	zhtest.AssertTrue(t, slices.Contains(varyFields, httpx.HeaderAcceptLanguage))

	// The updated Vary is persisted, so the same variant is found again.
	req2 := httptest.NewRequest(http.MethodGet, "/vary-change", nil)
	req2.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	req2.Header.Set(httpx.HeaderAcceptLanguage, "en")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req2)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, "stored", w.Body.String())

	// A different language is a different variant and misses.
	req3 := httptest.NewRequest(http.MethodGet, "/vary-change", nil)
	req3.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	req3.Header.Set(httpx.HeaderAcceptLanguage, "fr")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req3)
	assertCacheStatus(t, w.Header(), "fwd=miss")
	zhtest.AssertEqual(t, "fresh", w.Body.String())
	zhtest.AssertEqual(t, int32(2), calls.Load())
}
