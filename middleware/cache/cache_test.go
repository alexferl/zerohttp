package cache

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCache_Basic(t *testing.T) {
	t.Run("caches GET responses", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("response " + r.URL.Query().Get("id")))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			CacheControl: "public, max-age=60",
		})

		// First request - should hit handler
		req1 := httptest.NewRequest(http.MethodGet, "/test?id=1", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)
		zhtest.AssertWith(t, w1).Status(http.StatusOK).Body("response 1")
		zhtest.AssertEqual(t, 1, callCount)

		// Second request - should be cached
		req2 := httptest.NewRequest(http.MethodGet, "/test?id=1", nil)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)
		zhtest.AssertWith(t, w2).Status(http.StatusOK).Body("response 1")
		zhtest.AssertEqual(t, 1, callCount)

		// Different query - should hit handler
		req3 := httptest.NewRequest(http.MethodGet, "/test?id=2", nil)
		w3 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w3, req3)
		zhtest.AssertWith(t, w3).Status(http.StatusOK).Body("response 2")
		zhtest.AssertEqual(t, 2, callCount)
	})

	t.Run("does not cache POST requests", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("post response"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL: time.Minute,
		})

		req1 := httptest.NewRequest(http.MethodPost, "/test", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		req2 := httptest.NewRequest(http.MethodPost, "/test", nil)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertEqual(t, 2, callCount)
	})

	t.Run("respects no-cache header", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("response"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL: time.Minute,
		})

		// First request
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		// Second request with no-cache
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req2.Header.Set("Cache-Control", "no-cache")
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertEqual(t, 2, callCount)
	})

	t.Run("respects excluded paths", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.WriteHeader(http.StatusOK)
		})

		cacheMiddleware := New(Config{
			DefaultTTL:    time.Minute,
			ExcludedPaths: []string{"/api/live*"},
		})

		req1 := httptest.NewRequest(http.MethodGet, "/api/live", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		req2 := httptest.NewRequest(http.MethodGet, "/api/live", nil)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertEqual(t, 2, callCount)
	})
}

func TestCache_ConditionalRequests(t *testing.T) {
	t.Run("returns 304 on ETag match", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("hello world"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL: time.Minute,
			ETag:       new(true),
		})

		// First request to cache
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		etag := w1.Header().Get(httpx.HeaderETag)
		zhtest.AssertNotEmpty(t, etag)

		// Second request with If-None-Match
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req2.Header.Set(httpx.HeaderIfNoneMatch, etag)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertWith(t, w2).Status(http.StatusNotModified)
		zhtest.AssertEmpty(t, w2.Body.String())
	})

	t.Run("returns 304 on Last-Modified match", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("hello world"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			LastModified: new(true),
		})

		// First request
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		lastModified := w1.Header().Get(httpx.HeaderLastModified)
		zhtest.AssertNotEmpty(t, lastModified)

		// Second request with If-Modified-Since
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req2.Header.Set(httpx.HeaderIfModifiedSince, lastModified)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertWith(t, w2).Status(http.StatusNotModified)
	})
}

func TestCache_VaryHeaders(t *testing.T) {
	t.Run("caches separately for different Accept headers", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.Header().Set(httpx.HeaderContentType, r.Header.Get(httpx.HeaderAccept))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("response"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL: time.Minute,
			Vary:       []string{httpx.HeaderAccept},
		})

		// JSON request
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req1.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		// XML request - should hit handler again
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req2.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationXML)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertEqual(t, 2, callCount)

		// Same JSON request - should be cached
		req3 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req3.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
		w3 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w3, req3)

		zhtest.AssertEqual(t, 2, callCount)
	})
}

func TestCache_HostIsPartOfKey(t *testing.T) {
	callCount := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		_, _ = w.Write([]byte(r.Host))
	})
	cacheMiddleware := New(Config{DefaultTTL: time.Minute})(handler)

	for _, host := range []string{"a.example.com", "b.example.com", "a.example.com"} {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Host = host
		w := httptest.NewRecorder()
		cacheMiddleware.ServeHTTP(w, req)
		zhtest.AssertEqual(t, host, w.Body.String())
	}

	zhtest.AssertEqual(t, 2, callCount)
}

func TestCache_AddsVaryHeader(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	cacheMiddleware := New(Config{
		DefaultTTL: time.Minute,
		Vary:       []string{httpx.HeaderAccept, httpx.HeaderAcceptLanguage},
	})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	w := httptest.NewRecorder()
	cacheMiddleware(handler).ServeHTTP(w, req)

	values := w.Header().Values(httpx.HeaderVary)
	got := strings.Join(values, ",")
	zhtest.AssertContains(t, got, httpx.HeaderAccept)
	zhtest.AssertContains(t, got, httpx.HeaderAcceptLanguage)
}

func TestCache_HEAD(t *testing.T) {
	t.Run("HEAD returns cached headers without body", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Custom", "value")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("hello world"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL: time.Minute,
		})

		// GET to populate cache
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		// HEAD should return headers without body
		req2 := httptest.NewRequest(http.MethodHead, "/test", nil)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertWith(t, w2).Status(http.StatusOK)
		zhtest.AssertEmpty(t, w2.Body.String())
		zhtest.AssertEqual(t, "value", w2.Header().Get("X-Custom"))
	})
}

func TestCache_Metrics(t *testing.T) {
	t.Run("emits cache hit and miss metrics", func(t *testing.T) {
		reg := metrics.NewRegistry()
		ctx := metrics.WithRegistry(context.Background(), reg)

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("response"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL: time.Minute,
		})

		// First request - cache miss
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req1 = req1.WithContext(ctx)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		// Second request - cache hit
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req2 = req2.WithContext(ctx)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		// Third request - cache hit
		req3 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req3 = req3.WithContext(ctx)
		w3 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w3, req3)

		// Check metrics
		families := reg.Gather()
		var counter *metrics.MetricFamily
		for _, f := range families {
			if f.Name == "cache_requests_total" {
				counter = &f
				break
			}
		}
		zhtest.AssertNotNil(t, counter)

		results := make(map[string]uint64)
		for _, m := range counter.Metrics {
			results[m.Labels["result"]] = m.Counter
		}

		zhtest.AssertEqual(t, uint64(1), results["miss"])
		zhtest.AssertEqual(t, uint64(2), results["hit"])
	})
}

func TestCache_CacheStatusPreservesOuterMembers(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderCacheStatus, "outer; hit")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	mw := New(Config{DefaultTTL: time.Minute})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	mw(handler).ServeHTTP(rr, req)

	got := rr.Header().Get(httpx.HeaderCacheStatus)
	zhtest.AssertContains(t, got, "outer; hit")
	zhtest.AssertContains(t, got, "zerohttp")
}

type optionalResponseWriter struct {
	http.ResponseWriter
	hijacked bool
	pushed   bool
	readFrom bool
}

func (w *optionalResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	return nil, nil, nil
}

func (w *optionalResponseWriter) Push(string, *http.PushOptions) error {
	w.pushed = true
	return nil
}

func (w *optionalResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	w.readFrom = true
	return io.Copy(io.Discard, r)
}

func TestCacheStatusWriterForwardsOptionalInterfaces(t *testing.T) {
	base := &optionalResponseWriter{ResponseWriter: httptest.NewRecorder()}
	w := &cacheStatusWriter{ResponseWriter: base}

	_, _, _ = w.Hijack()
	_ = w.Push("/asset", nil)
	_, _ = w.ReadFrom(strings.NewReader("x"))

	zhtest.AssertTrue(t, base.hijacked)
	zhtest.AssertTrue(t, base.pushed)
	zhtest.AssertTrue(t, base.readFrom)
}

func TestCache_CacheStatusHeader(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("response"))
	})

	t.Run("reports a miss", func(t *testing.T) {
		cacheMiddleware := New(Config{DefaultTTL: time.Minute})

		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test", nil))

		assertCacheStatus(t, w.Header(), "zerohttp", "fwd=miss", "fwd-status=200", "stored")
		zhtest.AssertFalse(t, strings.Contains(w.Header().Get(httpx.HeaderCacheStatus), "hit"))
	})

	t.Run("reports a hit", func(t *testing.T) {
		cacheMiddleware := New(Config{DefaultTTL: time.Minute})

		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/test", nil))
		assertCacheStatus(t, w1.Header(), "fwd=miss")

		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/test", nil))
		assertCacheStatus(t, w2.Header(), "zerohttp", "hit", "ttl=")
	})

	t.Run("reports bypassed requests", func(t *testing.T) {
		cacheMiddleware := New(Config{DefaultTTL: time.Minute})

		post := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/test", nil))
		assertCacheStatus(t, post.Header(), "fwd=method")

		for name, headers := range map[string]map[string]string{
			"Authorization": {httpx.HeaderAuthorization: "Bearer token"},
			"Cookie":        {httpx.HeaderCookie: "session=1"},
			"no-store":      {httpx.HeaderCacheControl: httpx.CacheControlNoStore},
		} {
			t.Run(name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodGet, "/test", nil)
				for k, v := range headers {
					req.Header.Set(k, v)
				}
				w := httptest.NewRecorder()
				cacheMiddleware(handler).ServeHTTP(w, req)
				assertCacheStatus(t, w.Header(), "fwd=bypass")
			})
		}

		// no-cache revalidates by fetching again; it does not bypass the cache.
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderCacheControl, httpx.CacheControlNoCache)
		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)
		assertCacheStatus(t, w.Header(), "fwd=miss")
	})

	t.Run("custom header name", func(t *testing.T) {
		cacheMiddleware := New(Config{
			DefaultTTL:        time.Minute,
			CacheStatusHeader: new("X-My-Cache"),
		})

		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/test", nil))
		zhtest.AssertContains(t, w1.Header().Get("X-My-Cache"), "fwd=miss")
		zhtest.AssertEmpty(t, w1.Header().Get(httpx.HeaderCacheStatus))

		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/test", nil))
		zhtest.AssertContains(t, w2.Header().Get("X-My-Cache"), "hit")
	})

	t.Run("custom cache name", func(t *testing.T) {
		cacheMiddleware := New(Config{DefaultTTL: time.Minute, CacheName: "edge-cache"})

		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test", nil))
		zhtest.AssertTrue(t, strings.HasPrefix(w.Header().Get(httpx.HeaderCacheStatus), "edge-cache; "))
	})

	t.Run("legacy style", func(t *testing.T) {
		cacheMiddleware := New(Config{DefaultTTL: time.Minute, HeaderStyle: HeaderStyleLegacy})

		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/test", nil))
		zhtest.AssertEqual(t, httpx.XCacheMiss, w1.Header().Get(httpx.HeaderXCache))
		zhtest.AssertEmpty(t, w1.Header().Get(httpx.HeaderCacheStatus))

		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/test", nil))
		zhtest.AssertEqual(t, httpx.XCacheHit, w2.Header().Get(httpx.HeaderXCache))
		zhtest.AssertEmpty(t, w2.Header().Get(httpx.HeaderCacheStatus))

		// Bypassed requests historically carried no cache header.
		post := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/test", nil))
		zhtest.AssertEmpty(t, post.Header().Get(httpx.HeaderXCache))
		zhtest.AssertEmpty(t, post.Header().Get(httpx.HeaderCacheStatus))
	})

	t.Run("legacy stale", func(t *testing.T) {
		store := NewMemoryStore(10)
		cacheMiddleware := New(Config{
			DefaultTTL:  time.Minute,
			StaleTTL:    time.Minute,
			Store:       store,
			HeaderStyle: HeaderStyleLegacy,
		})

		req := httptest.NewRequest(http.MethodGet, "/legacy-stale", nil)
		stale := Record{
			StatusCode: http.StatusOK,
			Headers: map[string][]string{
				httpx.HeaderCacheControl: {"public, max-age=60, stale-while-revalidate=60"},
			},
			Body:     []byte("stale"),
			StoredAt: time.Now().Add(-90 * time.Second),
		}
		seedCache(t, store, req, DefaultConfig().Vary, stale, 2*time.Minute)

		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)
		zhtest.AssertEqual(t, httpx.XCacheStale, w.Header().Get(httpx.HeaderXCache))
		zhtest.AssertEqual(t, "stale", w.Body.String())
	})

	t.Run("both styles", func(t *testing.T) {
		cacheMiddleware := New(Config{DefaultTTL: time.Minute, HeaderStyle: HeaderStyleBoth})

		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/test", nil))
		assertCacheStatus(t, w1.Header(), "fwd=miss")
		zhtest.AssertEqual(t, httpx.XCacheMiss, w1.Header().Get(httpx.HeaderXCache))

		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/test", nil))
		assertCacheStatus(t, w2.Header(), "hit")
		zhtest.AssertEqual(t, httpx.XCacheHit, w2.Header().Get(httpx.HeaderXCache))

		// Bypassed requests only get the standard header.
		post := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/test", nil))
		assertCacheStatus(t, post.Header(), "fwd=method")
		zhtest.AssertEmpty(t, post.Header().Get(httpx.HeaderXCache))
	})

	t.Run("legacy custom header name", func(t *testing.T) {
		cacheMiddleware := New(Config{
			DefaultTTL:        time.Minute,
			HeaderStyle:       HeaderStyleLegacy,
			CacheStatusHeader: new("X-My-Cache"),
		})

		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test", nil))
		zhtest.AssertEqual(t, httpx.XCacheMiss, w.Header().Get("X-My-Cache"))
		zhtest.AssertEmpty(t, w.Header().Get(httpx.HeaderXCache))
		zhtest.AssertEmpty(t, w.Header().Get(httpx.HeaderCacheStatus))
	})

	t.Run("both styles with custom standard name", func(t *testing.T) {
		cacheMiddleware := New(Config{
			DefaultTTL:        time.Minute,
			HeaderStyle:       HeaderStyleBoth,
			CacheStatusHeader: new("X-My-Cache"),
		})

		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test", nil))
		zhtest.AssertContains(t, w.Header().Get("X-My-Cache"), "fwd=miss")
		zhtest.AssertEqual(t, httpx.XCacheMiss, w.Header().Get(httpx.HeaderXCache))
		zhtest.AssertEmpty(t, w.Header().Get(httpx.HeaderCacheStatus))
	})

	t.Run("unknown style falls back to standard", func(t *testing.T) {
		cacheMiddleware := New(Config{DefaultTTL: time.Minute, HeaderStyle: "bogus"})

		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test", nil))
		assertCacheStatus(t, w.Header(), "fwd=miss")
		zhtest.AssertEmpty(t, w.Header().Get(httpx.HeaderXCache))
	})

	t.Run("disabled header", func(t *testing.T) {
		cacheMiddleware := New(Config{
			DefaultTTL:        time.Minute,
			CacheStatusHeader: new(""),
		})

		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/test", nil))
		zhtest.AssertEmpty(t, w1.Header().Get(httpx.HeaderCacheStatus))

		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/test", nil))
		zhtest.AssertEmpty(t, w2.Header().Get(httpx.HeaderCacheStatus))

		legacy := New(Config{
			DefaultTTL:        time.Minute,
			HeaderStyle:       HeaderStyleLegacy,
			CacheStatusHeader: new(""),
		})
		w3 := httptest.NewRecorder()
		legacy(handler).ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/test", nil))
		zhtest.AssertEmpty(t, w3.Header().Get(httpx.HeaderXCache))
		zhtest.AssertEmpty(t, w3.Header().Get(httpx.HeaderCacheStatus))
	})
}

func TestCache_CacheStatusNotStored(t *testing.T) {
	for _, style := range []HeaderStyle{HeaderStyleStandard, HeaderStyleLegacy, HeaderStyleBoth} {
		t.Run(string(style), func(t *testing.T) {
			store := NewMemoryStore(10)
			cacheMiddleware := New(Config{DefaultTTL: time.Minute, Store: store, HeaderStyle: style})
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("response"))
			})

			req := httptest.NewRequest(http.MethodGet, "/status", nil)
			w := httptest.NewRecorder()
			cacheMiddleware(handler).ServeHTTP(w, req)

			record, found, err := store.Get(context.Background(), testCacheKey(req, DefaultConfig().Vary))
			zhtest.AssertNoError(t, err)
			zhtest.AssertTrue(t, found)
			for name := range record.Headers {
				if strings.EqualFold(name, httpx.HeaderCacheStatus) || strings.EqualFold(name, httpx.HeaderXCache) {
					t.Fatalf("cache status headers must not be stored, got %q: %q", name, record.Headers[name])
				}
			}
		})
	}
}

func testCacheKey(r *http.Request, vary []string) string {
	return variantCacheKey(baseCacheKey(r), vary, r)
}

func seedCache(t *testing.T, store Store, r *http.Request, vary []string, record Record, ttl time.Duration) string {
	t.Helper()
	base := baseCacheKey(r)
	key := variantCacheKey(base, vary, r)
	zhtest.AssertNoError(t, store.Set(context.Background(), metaCacheKey(base), newMetaRecord(vary, key), max(ttl, time.Hour)))
	zhtest.AssertNoError(t, store.Set(context.Background(), key, record, ttl))
	return key
}

// assertCacheStatus checks that the Cache-Status header contains every given
// parameter.
func assertCacheStatus(t *testing.T, header http.Header, params ...string) {
	t.Helper()
	value := header.Get(httpx.HeaderCacheStatus)
	if value == "" {
		t.Fatalf("expected a %s header, got none", httpx.HeaderCacheStatus)
	}
	for _, param := range params {
		if !strings.Contains(value, param) {
			t.Fatalf("expected %q to contain %q", value, param)
		}
	}
}

func TestCache_NonCacheableResponseBody(t *testing.T) {
	t.Run("does not drop body for non-cacheable status codes", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("not found body"))
		})

		// Only cache 200 OK, not 404
		cacheMiddleware := New(Config{
			DefaultTTL:  time.Minute,
			StatusCodes: []int{http.StatusOK},
		})

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound).Body("not found body")
	})

	t.Run("does not drop body for 500 errors", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("error message"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL: time.Minute,
		})

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusInternalServerError).Body("error message")
	})
}

func TestCache_NoDuplicateHeaders(t *testing.T) {
	t.Run("does not duplicate handler-set headers", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			w.Header().Set("X-Custom", "value")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"test": true}`))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			CacheControl: "public, max-age=60",
		})

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)

		// Check that headers appear exactly once
		contentTypeValues := w.Header()["Content-Type"]
		zhtest.AssertEqual(t, 1, len(contentTypeValues))
		zhtest.AssertEqual(t, httpx.MIMEApplicationJSON, w.Header().Get(httpx.HeaderContentType))

		xCustomValues := w.Header()["X-Custom"]
		zhtest.AssertEqual(t, 1, len(xCustomValues))
	})

	t.Run("does not duplicate middleware-set headers on cache hit", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.Header().Set("X-Custom", "handler-value")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":"test"}`))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			CacheControl: "public, max-age=60",
		})

		// First request - simulate middleware setting headers before cache
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w1 := httptest.NewRecorder()
		w1.Header().Set("X-Security-Header", "security-value")
		w1.Header().Set(httpx.HeaderXRequestId, "req-123")

		cacheMiddleware(handler).ServeHTTP(w1, req1)

		zhtest.AssertEqual(t, 1, callCount)

		// Second request - cache hit, simulate different request ID from middleware
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w2 := httptest.NewRecorder()
		w2.Header().Set("X-Security-Header", "security-value")
		w2.Header().Set(httpx.HeaderXRequestId, "req-456")

		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertEqual(t, 1, callCount)

		// Verify no duplicate security headers
		securityHeaders := w2.Header()["X-Security-Header"]
		zhtest.AssertEqual(t, 1, len(securityHeaders))

		// Request ID should be the NEW one (from middleware), not cached
		requestIDs := w2.Header()[httpx.HeaderXRequestId]
		zhtest.AssertEqual(t, 1, len(requestIDs))
		zhtest.AssertEqual(t, "req-456", w2.Header().Get(httpx.HeaderXRequestId))

		// Handler's custom header should be present from cache
		zhtest.AssertEqual(t, "handler-value", w2.Header().Get("X-Custom"))
	})

	t.Run("preserves multi-value headers from cache", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.Header().Add("X-Multi", "value1")
			w.Header().Add("X-Multi", "value2")
			w.Header().Add("X-Multi", "value3")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":"test"}`))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			CacheControl: "public, max-age=60",
		})

		// First request
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		// Second request - cache hit
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		// All three values should be present
		multiHeaders := w2.Header()["X-Multi"]
		zhtest.AssertEqual(t, 3, len(multiHeaders))
	})
}

func TestCache_Flush(t *testing.T) {
	t.Run("flush switches to pass-through mode", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("before flush"))

			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}

			_, _ = w.Write([]byte("after flush"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			CacheControl: "public, max-age=60",
		})

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)

		// ResponseRecorder doesn't support real flushing, but we should still get the full body
		zhtest.AssertWith(t, w).Status(http.StatusOK).Body("before flushafter flush")

		// Content-Type should be set
		zhtest.AssertEqual(t, "text/plain", w.Header().Get(httpx.HeaderContentType))
	})

	t.Run("flush does not cache response", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("response " + fmt.Sprintf("%d", callCount)))

			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		})

		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			CacheControl: "public, max-age=60",
		})

		// First request
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		// Second request - should hit handler again since flushed responses aren't cached
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertEqual(t, 2, callCount)
	})

	t.Run("flush preserves non-200 status code", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("partial"))
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			_, _ = w.Write([]byte(" content"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			CacheControl: "public, max-age=60",
		})

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusPartialContent).Body("partial content")
	})

	t.Run("non-cacheable response with flush does not double WriteHeader", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("not found"))
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		})

		// Only cache 200 OK, so 404 is non-cacheable
		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			StatusCodes:  []int{http.StatusOK},
			CacheControl: "public, max-age=60",
		})

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusNotFound).Body("not found")
	})

	t.Run("flush before WriteHeader does not double-write status", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush() // flush before WriteHeader
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("data"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			CacheControl: "public, max-age=60",
		})

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusOK).Body("data")
	})
}

func TestCache_BodyOverflow(t *testing.T) {
	t.Run("preserves non-200 status when body overflows maxBodySize", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.WriteHeader(http.StatusPartialContent)
			// Write more than maxBodySize (10 bytes)
			_, _ = w.Write([]byte("this is a long response that exceeds ten bytes"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:   time.Minute,
			MaxBodySize:  10, // Very small to force overflow
			StatusCodes:  []int{http.StatusOK, http.StatusPartialContent},
			CacheControl: "public, max-age=60",
		})

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)

		// Status should be 206, not 200
		zhtest.AssertWith(t, w).Status(http.StatusPartialContent)
		// Body should be complete
		zhtest.AssertEqual(t, "this is a long response that exceeds ten bytes", w.Body.String())
	})

	t.Run("flush after body overflow does not double WriteHeader", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("exceeds ten bytes easily"))
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			_, _ = w.Write([]byte(" more data"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:  time.Minute,
			MaxBodySize: 10,
			StatusCodes: []int{http.StatusOK, http.StatusPartialContent},
		})

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w, req)

		zhtest.AssertWith(t, w).Status(http.StatusPartialContent)
	})
}

func TestCache_IncludedPaths(t *testing.T) {
	t.Run("only caches included paths", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("response"))
		})

		cacheMiddleware := New(Config{
			DefaultTTL:    time.Minute,
			IncludedPaths: []string{"/api/", "/cache/*"},
		})

		// First request to allowed path - should hit handler
		req1 := httptest.NewRequest(http.MethodGet, "/api/data", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		// Second request to same allowed path - should be cached
		req2 := httptest.NewRequest(http.MethodGet, "/api/data", nil)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertEqual(t, 1, callCount)

		// Request to non-allowed path - should not be cached
		callCount = 0
		req3 := httptest.NewRequest(http.MethodGet, "/other", nil)
		w3 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w3, req3)

		req4 := httptest.NewRequest(http.MethodGet, "/other", nil)
		w4 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w4, req4)

		zhtest.AssertEqual(t, 2, callCount)
	})

	t.Run("wildcard included paths", func(t *testing.T) {
		callCount := 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount++
			w.WriteHeader(http.StatusOK)
		})

		cacheMiddleware := New(Config{
			DefaultTTL:    time.Minute,
			IncludedPaths: []string{"/cache/*"},
		})

		// Request to wildcard path
		req1 := httptest.NewRequest(http.MethodGet, "/cache/anything", nil)
		w1 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w1, req1)

		req2 := httptest.NewRequest(http.MethodGet, "/cache/anything", nil)
		w2 := httptest.NewRecorder()
		cacheMiddleware(handler).ServeHTTP(w2, req2)

		zhtest.AssertEqual(t, 1, callCount)
	})
}

func TestCache_BothExcludedAndIncludedPathsPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{
			DefaultTTL:    time.Minute,
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}

func TestCache_FlushBeforeWriteDoesNotPoison(t *testing.T) {
	callCount := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.(http.Flusher).Flush()
		_, _ = w.Write([]byte("streamed-body"))
	})
	middleware := New(Config{DefaultTTL: time.Minute, CacheControl: "public, max-age=60"})(handler)

	for range 2 {
		rec := httptest.NewRecorder()
		middleware.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stream", nil))
		zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("streamed-body")
	}
	zhtest.AssertEqual(t, 2, callCount)
}

func TestCache_OverflowDoesNotPoison(t *testing.T) {
	callCount := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		_, _ = w.Write([]byte("larger than the cache limit"))
	})
	middleware := New(Config{DefaultTTL: time.Minute, MaxBodySize: 4})(handler)

	for range 2 {
		rec := httptest.NewRecorder()
		middleware.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/large", nil))
		zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("larger than the cache limit")
	}
	zhtest.AssertEqual(t, 2, callCount)
}

func TestCache_ReadFromPreservesNonCacheableBody(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.Copy(w, strings.NewReader("error-body"))
	})
	middleware := New(Config{DefaultTTL: time.Minute})(handler)

	rec := httptest.NewRecorder()
	middleware.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/error", nil))

	zhtest.AssertWith(t, rec).Status(http.StatusInternalServerError).Body("error-body")
}

func TestCache_VaryHeadersMatchOnHitAndMiss(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add(httpx.HeaderVary, "X-Tenant")
		_, _ = w.Write([]byte("body"))
	})
	middleware := New(Config{
		DefaultTTL:   time.Minute,
		Vary:         []string{"Accept-Encoding"},
		CacheControl: "public, max-age=60",
	})(handler)

	responses := make([]*httptest.ResponseRecorder, 2)
	for i := range responses {
		responses[i] = httptest.NewRecorder()
		middleware.ServeHTTP(responses[i], httptest.NewRequest(http.MethodGet, "/vary", nil))
	}

	for _, rec := range responses {
		vary := strings.Join(rec.Header().Values(httpx.HeaderVary), ", ")
		zhtest.AssertTrue(t, strings.Contains(vary, "Accept-Encoding"))
		zhtest.AssertTrue(t, strings.Contains(vary, "X-Tenant"))
	}
}

func TestCache_AuthenticatedRequestsBypassCache(t *testing.T) {
	for _, header := range []string{httpx.HeaderAuthorization, httpx.HeaderCookie} {
		t.Run(header, func(t *testing.T) {
			callCount := 0
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				callCount++
				_, _ = w.Write([]byte(r.Header.Get(header)))
			})
			middleware := New(Config{DefaultTTL: time.Minute})(handler)

			rec1 := httptest.NewRecorder()
			req1 := httptest.NewRequest(http.MethodGet, "/me", nil)
			req1.Header.Set(header, "alice")
			middleware.ServeHTTP(rec1, req1)

			rec2 := httptest.NewRecorder()
			req2 := httptest.NewRequest(http.MethodGet, "/me", nil)
			req2.Header.Set(header, "bob")
			middleware.ServeHTTP(rec2, req2)

			zhtest.AssertWith(t, rec1).Body("alice")
			zhtest.AssertWith(t, rec2).Body("bob")
			zhtest.AssertEqual(t, 2, callCount)
		})
	}
}
