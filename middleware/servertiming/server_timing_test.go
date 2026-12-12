package servertiming

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestServerTiming_Total(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("OK"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK).Body("OK")
	zhtest.AssertWith(t, w).HeaderContains(httpx.HeaderServerTiming, "total;dur=")
}

func TestServerTiming_Metrics(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		AddDuration(r.Context(), "db", 5*time.Millisecond)
		Add(r.Context(), Metric{
			Name:        "render time",
			Duration:    2*time.Millisecond + 500*time.Microsecond,
			Description: `render "page"`,
		})
		_, _ = w.Write([]byte("OK"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	value := w.Header().Get(httpx.HeaderServerTiming)
	zhtest.AssertTrue(t, strings.Contains(value, "db;dur=5"))
	zhtest.AssertTrue(t, strings.Contains(value, `render_time;dur=2.5;desc="render \"page\""`))
}

func TestServerTiming_Start(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		done := Start(r.Context(), "work")
		done()
		_, _ = w.Write([]byte("OK"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).HeaderContains(httpx.HeaderServerTiming, "work;dur=")
}

func TestServerTiming_NoTotal(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		AddDuration(r.Context(), "db", time.Millisecond)
		_, _ = w.Write([]byte("OK"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		IncludeTotal: new(false),
	}), handler, req)

	value := w.Header().Get(httpx.HeaderServerTiming)
	zhtest.AssertEqual(t, "db;dur=1", value)
}

func TestServerTiming_NoMetrics(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("OK"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		IncludeTotal: new(false),
	}), handler, req)

	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderServerTiming)
}

func TestServerTiming_BufferOverflow(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		AddDuration(r.Context(), "before", time.Millisecond)
		_, _ = w.Write([]byte("this body is larger than the buffer"))
		AddDuration(r.Context(), "after", time.Millisecond)
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		MaxBufferSize: new(int64(4)),
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK).Body("this body is larger than the buffer")
	value := w.Header().Get(httpx.HeaderServerTiming)
	zhtest.AssertTrue(t, strings.Contains(value, "before;dur=1"))
	zhtest.AssertTrue(t, !strings.Contains(value, "after"))
}

func TestServerTiming_Flush(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		AddDuration(r.Context(), "first", time.Millisecond)
		w.(http.Flusher).Flush()
		_, _ = w.Write([]byte("stream"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Body("stream")
	zhtest.AssertWith(t, w).HeaderContains(httpx.HeaderServerTiming, "first;dur=1")
}

func TestServerTiming_ExcludedPaths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("OK"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/health").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		ExcludedPaths: []string{"/health"},
	}), handler, req)

	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderServerTiming)
}

func TestServerTiming_IncludedPaths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("OK"))
	})

	req := zhtest.NewRequest(http.MethodGet, "/api/users").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		IncludedPaths: []string{"/api/"},
	}), handler, req)
	zhtest.AssertWith(t, w).HeaderExists(httpx.HeaderServerTiming)

	req = zhtest.NewRequest(http.MethodGet, "/other").Build()
	w = zhtest.TestMiddlewareWithHandler(New(Config{
		IncludedPaths: []string{"/api/"},
	}), handler, req)
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderServerTiming)
}

func TestServerTiming_ExcludedFunc(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("OK"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").WithHeader("X-Skip", "1").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip") == "1" },
	}), handler, req)

	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderServerTiming)
}

func TestServerTiming_PathConfigConflict(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{
			ExcludedPaths: []string{"/a"},
			IncludedPaths: []string{"/b"},
		})
	})
}

func TestAdd_NoMiddleware(t *testing.T) {
	Add(context.Background(), Metric{Name: "x", Duration: time.Second})
	AddDuration(context.Background(), "x", time.Second)
	Add(httpRequestContext(), Metric{Name: "x", Duration: time.Second})
}

func TestAdd_NilContext(t *testing.T) {
	var ctx context.Context
	Add(ctx, Metric{Name: "x", Duration: time.Second})
	AddDuration(ctx, "x", time.Second)
}

func TestServerTiming_Unwrap(t *testing.T) {
	var unwrapped http.ResponseWriter

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		zhtest.AssertTrue(t, ok)
		unwrapped = u.Unwrap()
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertNotNil(t, unwrapped)
}

func TestFormatMetrics_SkipsEmptyName(t *testing.T) {
	zhtest.AssertEqual(t, "", formatMetrics([]Metric{{Name: "", Duration: time.Second}}))
}

func httpRequestContext() context.Context {
	return httptest.NewRequest(http.MethodGet, "/", nil).Context()
}

func TestFormatMilliseconds(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{0, "0"},
		{time.Millisecond, "1"},
		{1500 * time.Microsecond, "1.5"},
		{1234 * time.Microsecond, "1.234"},
		{100 * time.Millisecond, "100"},
		{-time.Second, "0"},
	}

	for _, tt := range tests {
		zhtest.AssertEqual(t, tt.want, formatMilliseconds(tt.d))
	}
}

func TestMetricName(t *testing.T) {
	zhtest.AssertEqual(t, "db", metricName("db"))
	zhtest.AssertEqual(t, "render_time", metricName("render time"))
	zhtest.AssertEqual(t, "a_b_c", metricName("a/b?c"))
	zhtest.AssertEqual(t, "a~b", metricName("a~b"))
	zhtest.AssertEqual(t, "", metricName(""))
}

func TestEscapeDescription(t *testing.T) {
	zhtest.AssertEqual(t, `a\"b\\c d`, escapeDescription("a\"b\\c\nd"))
}

func TestServerTiming_MaxBufferSizeConfig(t *testing.T) {
	if got := (Config{}).withDefaults(); *got.MaxBufferSize != *DefaultConfig().MaxBufferSize {
		t.Fatalf("unset MaxBufferSize = %d, want default %d", *got.MaxBufferSize, *DefaultConfig().MaxBufferSize)
	}
	if got := (Config{MaxBufferSize: new(int64(0))}).withDefaults(); *got.MaxBufferSize != 0 {
		t.Fatalf("zero MaxBufferSize = %d, want 0", *got.MaxBufferSize)
	}
}

func TestNewNegativeMaxBufferSizePanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{MaxBufferSize: new(int64(-1))})
	})
}

func TestServerTiming_UnlimitedBuffer(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		AddDuration(r.Context(), "before", time.Millisecond)
		_, _ = w.Write([]byte("a body larger than a tiny bound"))
		AddDuration(r.Context(), "after", time.Millisecond)
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{MaxBufferSize: new(int64(0))}), handler, req)

	value := w.Header().Get(httpx.HeaderServerTiming)
	zhtest.AssertTrue(t, strings.Contains(value, "before;dur=1"))
	zhtest.AssertTrue(t, strings.Contains(value, "after;dur=1"))
}

func TestServerTiming_ConcurrentWritesAreSerialized(t *testing.T) {
	rec := httptest.NewRecorder()
	tw := &timingWriter{
		ResponseBuffer: rwutil.NewResponseBuffer(rec, 0),
		col:            &collector{},
	}

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			_, _ = tw.Write([]byte("x"))
		})
	}
	wg.Wait()

	tw.mu.Lock()
	tw.finalizeLocked()
	tw.Commit()
	tw.mu.Unlock()

	zhtest.AssertEqual(t, 20, rec.Body.Len())
}

func TestServerTiming_OptionalInterfaces(t *testing.T) {
	var hasFlusher, hasHijacker, hasPusher, hasReaderFrom, hasUnwrap bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hasFlusher = w.(http.Flusher)
		_, hasHijacker = w.(http.Hijacker)
		_, hasPusher = w.(http.Pusher)
		_, hasReaderFrom = w.(io.ReaderFrom)
		_, hasUnwrap = w.(interface{ Unwrap() http.ResponseWriter })
		w.WriteHeader(http.StatusOK)
	})

	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, hasFlusher)
	zhtest.AssertTrue(t, hasHijacker)
	zhtest.AssertTrue(t, hasPusher)
	zhtest.AssertTrue(t, hasReaderFrom)
	zhtest.AssertTrue(t, hasUnwrap)
}

func TestServerTiming_BufferReleasedAfterOverflow(t *testing.T) {
	rec := httptest.NewRecorder()
	tw := &timingWriter{
		ResponseBuffer: rwutil.NewResponseBuffer(rec, 4),
		col:            &collector{},
	}

	if _, err := tw.Write([]byte("0123456789")); err != nil {
		t.Fatal(err)
	}

	// The overflow switches the buffer to pass-through mode and releases the
	// buffered bytes, so later writes do not stack another buffer.
	zhtest.AssertFalse(t, tw.Buffering)
	zhtest.AssertEqual(t, 0, tw.Buf.Len())

	if _, err := tw.Write([]byte("more")); err != nil {
		t.Fatal(err)
	}
	zhtest.AssertEqual(t, "0123456789more", rec.Body.String())
}
