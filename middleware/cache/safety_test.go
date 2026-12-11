package cache

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCache_BackgroundRefreshPanicRecovered(t *testing.T) {
	store := NewMemoryStore(10)
	var calls atomic.Int32
	panicked := make(chan struct{}, 2)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		panicked <- struct{}{}
		panic("refresh boom")
	})

	h := New(Config{
		DefaultTTL: time.Minute,
		StaleTTL:   time.Minute,
		Store:      store,
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/panic-refresh", nil)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=60, stale-while-revalidate=60"},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-90 * time.Second),
	}
	seedCache(t, store, req, DefaultConfig().Vary, record, 2*time.Minute)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	zhtest.AssertEqual(t, "stale", rec.Body.String())

	// The background refresh panics, but the middleware recovers it so the
	// process and the refresh guard survive.
	select {
	case <-panicked:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "background refresh did not run")
	}

	// The guard was released, so another request can start another refresh.
	waitFor(t, 2*time.Second, func() bool {
		h.ServeHTTP(httptest.NewRecorder(), req)
		return calls.Load() >= 2
	})

	select {
	case <-panicked:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "second background refresh did not run")
	}
}

func TestCache_ForegroundDoesNotJoinBackgroundRefresh(t *testing.T) {
	store := NewMemoryStore(10)
	var calls atomic.Int32
	starts := make(chan struct{}, 4)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseAll()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		starts <- struct{}{}
		<-release
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("fresh"))
	})

	h := New(Config{
		DefaultTTL:     time.Minute,
		Store:          store,
		RespectOrigin:  new(true),
		RefreshTimeout: time.Second,
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/fg-vs-bg", nil)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=60, stale-while-revalidate=60"},
			httpx.HeaderETag:         {`"v1"`},
		},
		Body:     []byte("stale"),
		StoredAt: time.Now().Add(-90 * time.Second),
	}
	seedCache(t, store, req, DefaultConfig().Vary, record, 2*time.Minute)

	// A stale hit starts a background refresh that blocks in the handler.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	zhtest.AssertEqual(t, "stale", w.Body.String())

	select {
	case <-starts:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "background refresh did not run")
	}

	// A forced revalidation must reach the handler on its own instead of
	// joining the background refresh and blocking on its result.
	fgDone := make(chan struct{})
	go func() {
		defer close(fgDone)
		fgReq := httptest.NewRequest(http.MethodGet, "/fg-vs-bg", nil)
		fgReq.Header.Set(httpx.HeaderCacheControl, httpx.CacheControlNoCache)
		h.ServeHTTP(httptest.NewRecorder(), fgReq)
	}()

	select {
	case <-starts:
	case <-time.After(500 * time.Millisecond):
		zhtest.AssertFail(t, "foreground request joined the background refresh")
	}

	releaseAll()

	select {
	case <-fgDone:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "foreground request did not finish")
	}

	waitFor(t, 2*time.Second, func() bool { return calls.Load() == 2 })
}

func TestCache_AuthenticatedResponsesAreIsolated(t *testing.T) {
	store := NewMemoryStore(10)
	var calls atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte(r.Header.Get(httpx.HeaderAuthorization) + "|" + r.Header.Get(httpx.HeaderCookie)))
	})

	h := New(Config{
		DefaultTTL:         time.Minute,
		CacheAuthenticated: new(true),
		Store:              store,
	})(handler)

	do := func(auth, cookie string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/private", nil)
		if auth != "" {
			req.Header.Set(httpx.HeaderAuthorization, auth)
		}
		if cookie != "" {
			req.Header.Set(httpx.HeaderCookie, cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	alice := do("Bearer alice", "session=alice")
	zhtest.AssertEqual(t, http.StatusOK, alice.Code)
	zhtest.AssertEqual(t, "Bearer alice|session=alice", alice.Body.String())
	zhtest.AssertEqual(t, int32(1), calls.Load())

	// Another user must not receive Alice's cached response.
	bob := do("Bearer bob", "session=bob")
	zhtest.AssertEqual(t, "Bearer bob|session=bob", bob.Body.String())
	zhtest.AssertEqual(t, int32(2), calls.Load())

	// The same authorization with a different cookie is a different identity.
	otherCookie := do("Bearer alice", "session=mallory")
	zhtest.AssertEqual(t, "Bearer alice|session=mallory", otherCookie.Body.String())
	zhtest.AssertEqual(t, int32(3), calls.Load())

	// Alice's repeat request is a hit and still returns her response.
	aliceAgain := do("Bearer alice", "session=alice")
	zhtest.AssertEqual(t, "Bearer alice|session=alice", aliceAgain.Body.String())
	zhtest.AssertEqual(t, int32(3), calls.Load())
	assertCacheStatus(t, aliceAgain.Header(), "hit")

	// Responses advertise the identity dimensions to downstream caches.
	vary := strings.Join(aliceAgain.Header().Values(httpx.HeaderVary), ",")
	zhtest.AssertContains(t, vary, httpx.HeaderAuthorization)
	zhtest.AssertContains(t, vary, httpx.HeaderCookie)

	// Credentials are hashed and never written into storage keys.
	store.mu.RLock()
	defer store.mu.RUnlock()
	for key := range store.entries {
		zhtest.AssertNotContains(t, key, "alice")
		zhtest.AssertNotContains(t, key, "session")
	}
}
