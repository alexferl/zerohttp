package cache

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/zhtest"
)

func TestInvalidate_RequiresAbsoluteURL(t *testing.T) {
	store := NewMemoryStore(10)
	ctx := context.Background()

	zhtest.AssertError(t, Invalidate(ctx, store, nil))
	zhtest.AssertError(t, Invalidate(ctx, store, &url.URL{Path: "/relative"}))
	zhtest.AssertError(t, Invalidate(ctx, store, &url.URL{Scheme: "https", Path: "/no-host"}))
	zhtest.AssertError(t, Invalidate(ctx, nil, &url.URL{Scheme: "https", Host: "example.com"}))
}

func TestInvalidate_UncachedURLIsNoop(t *testing.T) {
	store := NewMemoryStore(10)
	u, err := url.Parse("https://example.com/never-cached")
	zhtest.AssertNoError(t, err)
	zhtest.AssertNoError(t, Invalidate(context.Background(), store, u))
}

func TestInvalidate_RemovesVariants(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		w.Header().Set(httpx.HeaderVary, httpx.HeaderAcceptLanguage)
		_, _ = w.Write([]byte("body"))
	})

	store := NewMemoryStore(100)
	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	req := func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "http://example.com/asset?x=1", nil)
		r.Header.Set(httpx.HeaderAcceptLanguage, "en")
		return r
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, req())
	assertCacheStatus(t, w.Header(), "fwd=miss")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req())
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(1), calls.Load())

	u, err := url.Parse("http://example.com/asset?x=1")
	zhtest.AssertNoError(t, err)
	zhtest.AssertNoError(t, Invalidate(context.Background(), store, u))

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req())
	assertCacheStatus(t, w.Header(), "fwd=miss")
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestInvalidate_RootPath(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("root"))
	})

	store := NewMemoryStore(10)
	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	req := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")

	u, err := url.Parse("http://example.com")
	zhtest.AssertNoError(t, err)
	zhtest.AssertNoError(t, Invalidate(context.Background(), store, u))

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")
	zhtest.AssertEqual(t, int32(2), calls.Load())
}
