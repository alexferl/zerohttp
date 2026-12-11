package cache

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCache_InvalidationDeletesEveryVariant(t *testing.T) {
	store := NewMemoryStore(10)
	var calls atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusOK)
			return
		}
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = fmt.Fprintf(w, "%s:%d", r.Header.Get(httpx.HeaderAcceptLanguage), calls.Load())
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	request := func(lang string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/variants", nil)
		if lang != "" {
			req.Header.Set(httpx.HeaderAcceptLanguage, lang)
		}
		return req
	}
	serve := func(req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	en := request("en")
	zhtest.AssertEqual(t, "en:1", serve(en).Body.String())
	zhtest.AssertEqual(t, int32(1), calls.Load())

	fr := request("fr")
	zhtest.AssertEqual(t, "fr:2", serve(fr).Body.String())
	zhtest.AssertEqual(t, int32(2), calls.Load())

	// Both variants are hits before invalidation.
	zhtest.AssertEqual(t, "en:1", serve(request("en")).Body.String())
	zhtest.AssertEqual(t, "fr:2", serve(request("fr")).Body.String())
	zhtest.AssertEqual(t, int32(2), calls.Load())

	// Invalidate through the unsafe method path.
	post := httptest.NewRequest(http.MethodPost, "/variants", nil)
	zhtest.AssertEqual(t, http.StatusOK, serve(post).Code)

	// The metadata and both variant records are gone.
	base := baseCacheKey(en)
	metaKey := metaCacheKey(base)
	_, found, err := store.Get(context.Background(), metaKey)
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)

	for _, req := range []*http.Request{en, fr} {
		_, found, err := store.Get(context.Background(), variantCacheKey(base, DefaultConfig().Vary, req))
		zhtest.AssertNoError(t, err)
		zhtest.AssertFalse(t, found)
	}

	// Neither variant can be served after invalidation.
	zhtest.AssertEqual(t, "en:3", serve(request("en")).Body.String())
	zhtest.AssertEqual(t, "fr:4", serve(request("fr")).Body.String())
	zhtest.AssertEqual(t, int32(4), calls.Load())
}

func TestCache_PublicInvalidateDeletesVariants(t *testing.T) {
	store := NewMemoryStore(10)
	var calls atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("cached"))
	})
	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	req := httptest.NewRequest(http.MethodGet, "/public-invalidate", nil)
	h.ServeHTTP(httptest.NewRecorder(), req)
	zhtest.AssertEqual(t, int32(1), calls.Load())

	key := variantCacheKey(baseCacheKey(req), DefaultConfig().Vary, req)
	u := &url.URL{Scheme: "http", Host: req.Host, Path: req.URL.Path}
	zhtest.AssertNoError(t, Invalidate(context.Background(), store, u))

	_, found, err := store.Get(context.Background(), key)
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)
	_, found, err = store.Get(context.Background(), metaCacheKey(baseCacheKey(req)))
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)

	// The next request repopulates the cache from the origin.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/public-invalidate", nil))
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_RefreshStartedBeforeInvalidationIsDiscarded(t *testing.T) {
	store := NewMemoryStore(10)
	var calls atomic.Int32
	refreshStarted := make(chan struct{})
	releaseRefresh := make(chan struct{})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusOK)
			return
		}

		n := calls.Add(1)
		if n == 1 {
			close(refreshStarted)
			<-releaseRefresh
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			_, _ = w.Write([]byte("refreshed"))
			return
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("fresh"))
	})

	h := New(Config{
		DefaultTTL:    time.Minute,
		Store:         store,
		RespectOrigin: new(true),
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/refresh-race", nil)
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
	key := seedCache(t, store, req, DefaultConfig().Vary, record, 2*time.Minute)

	// Start a forced revalidation that will be in flight across the
	// invalidation.
	refreshDone := make(chan struct{})
	go func() {
		defer close(refreshDone)
		forced := httptest.NewRequest(http.MethodGet, "/refresh-race", nil)
		forced.Header.Set(httpx.HeaderCacheControl, httpx.CacheControlNoCache)
		h.ServeHTTP(httptest.NewRecorder(), forced)
	}()

	select {
	case <-refreshStarted:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "revalidation did not reach the handler")
	}

	// Invalidate while the refresh is still running.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/refresh-race", nil))

	close(releaseRefresh)

	select {
	case <-refreshDone:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "revalidation did not finish")
	}

	// The refresh must not have restored the invalidated entry.
	_, found, err := store.Get(context.Background(), key)
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)
	_, found, err = store.Get(context.Background(), metaCacheKey(baseCacheKey(req)))
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)

	// The next request misses and fetches fresh content.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/refresh-race", nil))
	zhtest.AssertEqual(t, "fresh", rec.Body.String())
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_HitsHonorPreconditions(t *testing.T) {
	store := NewMemoryStore(10)
	var calls atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("origin"))
	})
	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	req := httptest.NewRequest(http.MethodGet, "/preconditions", nil)
	lastModified := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	record := Record{
		StatusCode:   http.StatusOK,
		Headers:      map[string][]string{httpx.HeaderContentType: {httpx.MIMETextPlain}},
		Body:         []byte("cached"),
		ETag:         `"v1"`,
		LastModified: lastModified,
		StoredAt:     time.Now(),
	}
	seedCache(t, store, req, DefaultConfig().Vary, record, time.Minute)

	tests := []struct {
		name    string
		headers map[string]string
		status  int
		body    string
	}{
		{"if-match matches", map[string]string{httpx.HeaderIfMatch: `"v1"`}, http.StatusOK, "cached"},
		{"if-match star", map[string]string{httpx.HeaderIfMatch: "*"}, http.StatusOK, "cached"},
		{"if-match mismatch", map[string]string{httpx.HeaderIfMatch: `"v2"`}, http.StatusPreconditionFailed, ""},
		{"if-match weak does not match strong", map[string]string{httpx.HeaderIfMatch: `W/"v1"`}, http.StatusPreconditionFailed, ""},
		{"if-unmodified-since before", map[string]string{httpx.HeaderIfUnmodifiedSince: lastModified.Add(-time.Hour).Format(http.TimeFormat)}, http.StatusPreconditionFailed, ""},
		{"if-unmodified-since after", map[string]string{httpx.HeaderIfUnmodifiedSince: lastModified.Add(time.Hour).Format(http.TimeFormat)}, http.StatusOK, "cached"},
		{"if-match takes precedence", map[string]string{
			httpx.HeaderIfMatch:           `"v1"`,
			httpx.HeaderIfUnmodifiedSince: lastModified.Add(-time.Hour).Format(http.TimeFormat),
		}, http.StatusOK, "cached"},
		{"if-none-match still yields 304", map[string]string{httpx.HeaderIfNoneMatch: `"v1"`}, http.StatusNotModified, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/preconditions", nil)
			for name, value := range tt.headers {
				req.Header.Set(name, value)
			}

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			zhtest.AssertEqual(t, tt.status, rec.Code)
			zhtest.AssertEqual(t, tt.body, rec.Body.String())
			if tt.status == http.StatusPreconditionFailed {
				zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentLength))
			}
		})
	}

	zhtest.AssertEqual(t, int32(0), calls.Load())
}

func TestCache_SMaxAgeImpliesProxyRevalidate(t *testing.T) {
	d := ParseCacheControl([]string{"public, s-maxage=60, stale-while-revalidate=30"})
	zhtest.AssertTrue(t, d.ProxyRevalidate)
	zhtest.AssertEqual(t, 60*time.Second, d.StorableTTL(60*time.Second, false, time.Minute))

	store := NewMemoryStore(10)
	var calls atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, s-maxage=60")
		_, _ = w.Write([]byte("fresh"))
	})
	h := New(Config{
		DefaultTTL:    time.Minute,
		Store:         store,
		RespectOrigin: new(true),
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/s-maxage", nil)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, s-maxage=60, stale-while-revalidate=60"},
			httpx.HeaderETag:         {`"v1"`},
		},
		Body:     []byte("stale"),
		ETag:     `"v1"`,
		StoredAt: time.Now().Add(-90 * time.Second),
	}
	seedCache(t, store, req, DefaultConfig().Vary, record, 2*time.Minute)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	zhtest.AssertEqual(t, "fresh", rec.Body.String())
	zhtest.AssertEqual(t, int32(1), calls.Load())
}

func TestCache_VaryHashesAllHeaderValues(t *testing.T) {
	single := httptest.NewRequest(http.MethodGet, "/vary-values", nil)
	single.Header.Set(httpx.HeaderAcceptLanguage, "en")

	multiple := httptest.NewRequest(http.MethodGet, "/vary-values", nil)
	multiple.Header.Add(httpx.HeaderAcceptLanguage, "en")
	multiple.Header.Add(httpx.HeaderAcceptLanguage, "fr")

	vary := []string{httpx.HeaderAcceptLanguage}
	zhtest.AssertNotEqual(t, varyHash(vary, single), varyHash(vary, multiple))

	store := NewMemoryStore(10)
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte(strings.Join(r.Header.Values(httpx.HeaderAcceptLanguage), ",")))
	})
	h := New(Config{
		DefaultTTL: time.Minute,
		Store:      store,
		Vary:       []string{httpx.HeaderAcceptLanguage},
	})(handler)

	serve := func(req *http.Request) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Body.String()
	}

	zhtest.AssertEqual(t, "en", serve(single))
	zhtest.AssertEqual(t, "en,fr", serve(multiple))
	zhtest.AssertEqual(t, "en,fr", serve(multiple))
	zhtest.AssertEqual(t, "en", serve(single))
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_KeyUsesEscapedPath(t *testing.T) {
	escaped := httptest.NewRequest(http.MethodGet, "/a%2Fb", nil)
	plain := httptest.NewRequest(http.MethodGet, "/a/b", nil)

	zhtest.AssertNotEqual(t, baseCacheKey(escaped), baseCacheKey(plain))

	store := NewMemoryStore(10)
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte(r.URL.EscapedPath()))
	})
	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	serve := func(req *http.Request) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Body.String()
	}

	zhtest.AssertEqual(t, "/a%2Fb", serve(httptest.NewRequest(http.MethodGet, "/a%2Fb", nil)))
	zhtest.AssertEqual(t, "/a/b", serve(httptest.NewRequest(http.MethodGet, "/a/b", nil)))
	zhtest.AssertEqual(t, "/a%2Fb", serve(httptest.NewRequest(http.MethodGet, "/a%2Fb", nil)))
	zhtest.AssertEqual(t, "/a/b", serve(httptest.NewRequest(http.MethodGet, "/a/b", nil)))
	zhtest.AssertEqual(t, int32(2), calls.Load())
}
