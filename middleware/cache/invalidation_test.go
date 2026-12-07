package cache

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/zhtest"
)

func TestCache_UnsafeMethodInvalidates(t *testing.T) {
	for _, method := range []string{
		http.MethodPost,
		http.MethodPut,
		http.MethodPatch,
		http.MethodDelete,
	} {
		t.Run(method, func(t *testing.T) {
			var getCalls atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					getCalls.Add(1)
					w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
					_, _ = w.Write([]byte("body"))
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})

			h := New(Config{DefaultTTL: time.Minute})(handler)

			req := httptest.NewRequest(http.MethodGet, "/invalidate", nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "fwd=miss")

			w = httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "hit")
			zhtest.AssertEqual(t, int32(1), getCalls.Load())

			unsafeReq := httptest.NewRequest(method, "/invalidate", nil)
			w = httptest.NewRecorder()
			h.ServeHTTP(w, unsafeReq)
			zhtest.AssertEqual(t, http.StatusNoContent, w.Code)
			assertCacheStatus(t, w.Header(), "fwd=method")

			w = httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "fwd=miss")
			zhtest.AssertEqual(t, int32(2), getCalls.Load())
		})
	}
}

func TestCache_FailedUnsafeMethodDoesNotInvalidate(t *testing.T) {
	var getCalls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			getCalls.Add(1)
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			_, _ = w.Write([]byte("body"))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	req := httptest.NewRequest(http.MethodGet, "/invalidate-failed", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/invalidate-failed", nil))
	zhtest.AssertEqual(t, http.StatusInternalServerError, w.Code)

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(1), getCalls.Load())
}

func TestCache_BypassRequestHeaders(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("body"))
	})

	h := New(Config{
		DefaultTTL:           time.Minute,
		CacheAuthenticated:   new(true),
		BypassRequestHeaders: []string{httpx.HeaderXAPIKey},
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/bypass-header", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(1), calls.Load())

	bypass := httptest.NewRequest(http.MethodGet, "/bypass-header", nil)
	bypass.Header.Set(httpx.HeaderXAPIKey, "secret")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, bypass)
	assertCacheStatus(t, w.Header(), "fwd=bypass")
	zhtest.AssertEqual(t, int32(2), calls.Load())

	// The bypassed request must not replace or invalidate the stored entry.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_RangeAndUpgradeBypass(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("body"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	req := httptest.NewRequest(http.MethodGet, "/bypass", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(1), calls.Load())

	for name, headers := range map[string]map[string]string{
		"range":   {httpx.HeaderRange: "bytes=0-3"},
		"upgrade": {httpx.HeaderUpgrade: "websocket"},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/bypass", nil)
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "fwd=bypass")
		})
	}
	zhtest.AssertEqual(t, int32(3), calls.Load())
}
