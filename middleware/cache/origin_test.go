package cache

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCache_OriginFreshness(t *testing.T) {
	tests := []struct {
		name         string
		cacheControl string
	}{
		{"max-age", "public, max-age=60"},
		{"s-maxage wins", "public, max-age=0, s-maxage=60"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set(httpx.HeaderCacheControl, tt.cacheControl)
				_, _ = w.Write([]byte("body"))
			})

			// A tiny fallback TTL proves the origin directive wins.
			h := New(Config{DefaultTTL: time.Millisecond})(handler)

			w1 := httptest.NewRecorder()
			h.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/fresh", nil))
			assertCacheStatus(t, w1.Header(), "fwd=miss", "stored")

			time.Sleep(10 * time.Millisecond)

			w2 := httptest.NewRecorder()
			h.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/fresh", nil))
			assertCacheStatus(t, w2.Header(), "hit", "ttl=")
			zhtest.AssertEqual(t, int32(1), calls.Load())
			zhtest.AssertNotEmpty(t, w2.Header().Get(httpx.HeaderAge))
		})
	}
}

func TestCache_OriginExpires(t *testing.T) {
	var calls atomic.Int32
	now := time.Now().UTC().Truncate(time.Second)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderDate, now.Format(http.TimeFormat))
		w.Header().Set(httpx.HeaderExpires, now.Add(time.Minute).Format(http.TimeFormat))
		_, _ = w.Write([]byte("body"))
	})

	h := New(Config{DefaultTTL: time.Millisecond})(handler)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/expires", nil))
	assertCacheStatus(t, w.Header(), "fwd=miss", "stored")

	time.Sleep(10 * time.Millisecond)

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/expires", nil))
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(1), calls.Load())
}

func TestCache_LegacyModeIgnoresOrigin(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "no-store, max-age=0")
		_, _ = w.Write([]byte("body"))
	})

	h := New(Config{
		DefaultTTL:    time.Minute,
		RespectOrigin: new(false),
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/legacy", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss", "stored")

	// Legacy mode ignores the origin's no-store and uses the configured TTL.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/legacy", nil))
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(1), calls.Load())
	zhtest.AssertEqual(t, DefaultConfig().CacheControl, w.Header().Get(httpx.HeaderCacheControl))

	// Request no-cache still bypasses in legacy mode.
	req.Header.Set(httpx.HeaderCacheControl, httpx.CacheControlNoCache)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=bypass")
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_ResponseVary(t *testing.T) {
	store := NewMemoryStore(10)
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		w.Header().Set(httpx.HeaderVary, httpx.HeaderAcceptLanguage)
		_, _ = fmt.Fprintf(w, "lang=%s", r.Header.Get(httpx.HeaderAcceptLanguage))
	})

	h := New(Config{
		DefaultTTL: time.Minute,
		Store:      store,
		Vary:       []string{httpx.HeaderAccept},
	})(handler)

	fetch := func(lang string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/vary", nil)
		req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
		req.Header.Set(httpx.HeaderAcceptLanguage, lang)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	w := fetch("en")
	assertCacheStatus(t, w.Header(), "fwd=miss")
	zhtest.AssertEqual(t, "lang=en", w.Body.String())
	zhtest.AssertContains(t, w.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptLanguage)

	w = fetch("fr")
	assertCacheStatus(t, w.Header(), "fwd=miss")
	zhtest.AssertEqual(t, "lang=fr", w.Body.String())

	w = fetch("en")
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, "lang=en", w.Body.String())
	zhtest.AssertEqual(t, int32(2), calls.Load())

	// The Vary union is persisted in the metadata record.
	req := httptest.NewRequest(http.MethodGet, "/vary", nil)
	req.Header.Set(httpx.HeaderAccept, httpx.MIMEApplicationJSON)
	req.Header.Set(httpx.HeaderAcceptLanguage, "en")
	meta, found, err := store.Get(context.Background(), metaCacheKey(baseCacheKey(req)))
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, found)
	fields, ok := metaVary(meta)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, slices.Contains(fields, httpx.HeaderAccept))
	zhtest.AssertTrue(t, slices.Contains(fields, httpx.HeaderAcceptLanguage))
}

func TestCache_VaryStarNotStored(t *testing.T) {
	store := NewMemoryStore(10)
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		w.Header().Set(httpx.HeaderVary, "*")
		_, _ = w.Write([]byte("body"))
	})

	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)
	req := httptest.NewRequest(http.MethodGet, "/star", nil)

	for range 2 {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertCacheStatus(t, w.Header(), "fwd=miss")
	}
	zhtest.AssertEqual(t, int32(2), calls.Load())

	_, found, err := store.Get(context.Background(), metaCacheKey(baseCacheKey(req)))
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)
}

func TestCache_OriginStorability(t *testing.T) {
	t.Run("no-store", func(t *testing.T) {
		store := NewMemoryStore(10)
		var calls atomic.Int32
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set(httpx.HeaderCacheControl, "no-store")
			_, _ = w.Write([]byte("body"))
		})

		h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)
		req := httptest.NewRequest(http.MethodGet, "/no-store", nil)
		for range 2 {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "fwd=miss")
			zhtest.AssertFalse(t, strings.Contains(w.Header().Get(httpx.HeaderCacheStatus), "stored"))
		}
		zhtest.AssertEqual(t, int32(2), calls.Load())
		assertNoMeta(t, store, req)
	})

	t.Run("private", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderCacheControl, "private, max-age=60")
			_, _ = w.Write([]byte("body"))
		})

		req := httptest.NewRequest(http.MethodGet, "/private", nil)

		h := New(Config{DefaultTTL: time.Minute})(handler)
		for range 2 {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "fwd=miss")
		}

		// Opting in allows the private response to be stored.
		h = New(Config{DefaultTTL: time.Minute, CachePrivate: new(true)})(handler)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertCacheStatus(t, w.Header(), "fwd=miss", "stored")
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertCacheStatus(t, w.Header(), "hit")
	})

	t.Run("set-cookie", func(t *testing.T) {
		var calls atomic.Int32
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc", Secure: true})
			_, _ = w.Write([]byte("body"))
		})

		h := New(Config{DefaultTTL: time.Minute})(handler)
		req := httptest.NewRequest(http.MethodGet, "/cookie", nil)
		for range 2 {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "fwd=miss")
		}
		zhtest.AssertEqual(t, int32(2), calls.Load())
	})
}

func TestCache_RequestDirectives(t *testing.T) {
	t.Run("only-if-cached miss returns 504", func(t *testing.T) {
		var calls atomic.Int32
		h := New(Config{DefaultTTL: time.Minute})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			_, _ = w.Write([]byte("body"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/only", nil)
		req.Header.Set(httpx.HeaderCacheControl, httpx.CacheControlOnlyIfCached)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		zhtest.AssertEqual(t, http.StatusGatewayTimeout, w.Code)
		zhtest.AssertEqual(t, int32(0), calls.Load())
	})

	t.Run("only-if-cached hit", func(t *testing.T) {
		var calls atomic.Int32
		h := New(Config{DefaultTTL: time.Minute})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			_, _ = w.Write([]byte("body"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/only-hit", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertCacheStatus(t, w.Header(), "fwd=miss")

		req = httptest.NewRequest(http.MethodGet, "/only-hit", nil)
		req.Header.Set(httpx.HeaderCacheControl, httpx.CacheControlOnlyIfCached)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertCacheStatus(t, w.Header(), "hit")
		zhtest.AssertEqual(t, int32(1), calls.Load())
	})

	t.Run("max-age zero refreshes", func(t *testing.T) {
		var calls atomic.Int32
		h := New(Config{DefaultTTL: time.Minute})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			_, _ = w.Write([]byte("body"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/max-age", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertCacheStatus(t, w.Header(), "fwd=miss")

		req = httptest.NewRequest(http.MethodGet, "/max-age", nil)
		req.Header.Set(httpx.HeaderCacheControl, httpx.CacheControlMaxAge+"=0")
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertCacheStatus(t, w.Header(), "fwd=request", "fwd-status=200", "stored")
		zhtest.AssertEqual(t, int32(2), calls.Load())
	})

	t.Run("min-fresh refreshes", func(t *testing.T) {
		var calls atomic.Int32
		h := New(Config{DefaultTTL: time.Minute})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=1")
			_, _ = w.Write([]byte("body"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/min-fresh", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertCacheStatus(t, w.Header(), "fwd=miss")

		req = httptest.NewRequest(http.MethodGet, "/min-fresh", nil)
		req.Header.Set(httpx.HeaderCacheControl, httpx.CacheControlMinFresh+"=10")
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertCacheStatus(t, w.Header(), "fwd=request", "fwd-status=200", "stored")
		zhtest.AssertEqual(t, int32(2), calls.Load())
	})

	t.Run("max-stale serves stale", func(t *testing.T) {
		store := NewMemoryStore(10)
		req := httptest.NewRequest(http.MethodGet, "/max-stale", nil)
		record := Record{
			StatusCode: http.StatusOK,
			Headers: map[string][]string{
				httpx.HeaderCacheControl: {"public, max-age=0"},
			},
			Body:     []byte("stale"),
			StoredAt: time.Now().Add(-10 * time.Second),
		}
		seedCache(t, store, req, DefaultConfig().Vary, record, time.Minute)

		h := New(Config{DefaultTTL: time.Minute, Store: store})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Fatal("handler must not be called")
		}))

		req.Header.Set(httpx.HeaderCacheControl, httpx.CacheControlMaxStale+"=60")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assertCacheStatus(t, w.Header(), "hit", "ttl=-", "detail="+cacheStatusDetailRequestMaxStale)
		zhtest.AssertEqual(t, "stale", w.Body.String())
	})
}

func TestCache_OriginHeadersPreserved(t *testing.T) {
	store := NewMemoryStore(10)
	req := httptest.NewRequest(http.MethodGet, "/headers", nil)
	record := Record{
		StatusCode: http.StatusOK,
		Headers: map[string][]string{
			httpx.HeaderCacheControl: {"public, max-age=60"},
			httpx.HeaderContentType:  {httpx.MIMETextPlain},
		},
		Body:     []byte("body"),
		StoredAt: time.Now().Add(-5 * time.Second),
		ETag:     `"v1"`,
	}
	seedCache(t, store, req, DefaultConfig().Vary, record, time.Minute)

	h := New(Config{
		DefaultTTL:   time.Minute,
		Store:        store,
		CacheControl: "private, max-age=1",
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler must not be called")
	}))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, "public, max-age=60", w.Header().Get(httpx.HeaderCacheControl))
	age, err := time.ParseDuration(w.Header().Get(httpx.HeaderAge) + "s")
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, age >= 5*time.Second)
}

func TestCache_NoCacheResponseNotServed(t *testing.T) {
	var calls atomic.Int32
	var revalidated atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(httpx.HeaderIfNoneMatch) == `"v1"` {
			revalidated.Store(true)
		}
		w.Header().Set(httpx.HeaderCacheControl, "no-cache")
		w.Header().Set(httpx.HeaderETag, `"v1"`)
		_, _ = w.Write([]byte("body"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	req := httptest.NewRequest(http.MethodGet, "/no-cache", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss", "stored")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=stale", "fwd-status=200", "stored")

	zhtest.AssertEqual(t, int32(2), calls.Load())
	zhtest.AssertTrue(t, revalidated.Load())
}

func TestCache_HEADDoesNotPopulate(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("body"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	head := httptest.NewRecorder()
	h.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/head", nil))
	assertCacheStatus(t, head.Header(), "fwd=miss")

	get := httptest.NewRecorder()
	h.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/head", nil))
	assertCacheStatus(t, get.Header(), "fwd=miss")
	zhtest.AssertEqual(t, "body", get.Body.String())
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_KeyFormat(t *testing.T) {
	store := NewMemoryStore(10)
	h := New(Config{DefaultTTL: time.Minute, Store: store})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("body"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/keys", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	base := baseCacheKey(req)
	zhtest.AssertTrue(t, strings.HasPrefix(base, cacheKeyFormat))
	_, found, err := store.Get(context.Background(), metaCacheKey(base))
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, found)
	_, found, err = store.Get(context.Background(), testCacheKey(req, DefaultConfig().Vary))
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, found)
}

func TestBaseCacheKeyUnambiguous(t *testing.T) {
	request := func(path, query string) *http.Request {
		return &http.Request{
			Host:   "example.com",
			Method: http.MethodGet,
			URL:    &url.URL{Path: path, RawQuery: query},
		}
	}

	// A path containing the separator must not collide with a query.
	zhtest.AssertNotEqual(t,
		baseCacheKey(request("/a|GET|/b", "")),
		baseCacheKey(request("/a", "GET|/b")),
	)

	// Crafted query values cannot forge the meta or variant suffixes.
	plain := request("/x", "q")
	metaForged := request("/x", "q|meta")
	variantForged := request("/x", "q|vary=deadbeef")

	zhtest.AssertNotEqual(t, baseCacheKey(metaForged), metaCacheKey(baseCacheKey(plain)))
	zhtest.AssertNotEqual(t, baseCacheKey(metaForged), variantCacheKey(baseCacheKey(plain), nil, plain))
	zhtest.AssertNotEqual(t, baseCacheKey(variantForged), variantCacheKey(baseCacheKey(plain), nil, plain))
	zhtest.AssertNotEqual(t, baseCacheKey(variantForged), metaCacheKey(baseCacheKey(plain)))
}

func assertNoMeta(t *testing.T, store Store, req *http.Request) {
	t.Helper()
	_, found, err := store.Get(context.Background(), metaCacheKey(baseCacheKey(req)))
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)
}
