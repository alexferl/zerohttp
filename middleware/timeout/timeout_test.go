package timeout

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/slogtest"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestTimeout_Scenarios(t *testing.T) {
	tests := []struct {
		name       string
		delay      time.Duration
		timeout    time.Duration
		statusCode int
		message    string
		wantStatus int
		wantBody   string
	}{
		{"success", 10 * time.Millisecond, 50 * time.Millisecond, 0, "", http.StatusOK, "ok"},
		{"timeout", 100 * time.Millisecond, 50 * time.Millisecond, 0, "timeout", http.StatusGatewayTimeout, "timeout"},
		{"custom status", 100 * time.Millisecond, 50 * time.Millisecond, http.StatusRequestTimeout, "custom", http.StatusRequestTimeout, "custom"},
		{"empty message", 100 * time.Millisecond, 50 * time.Millisecond, 0, "", http.StatusGatewayTimeout, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(tt.delay):
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte("ok"))
				}
			})

			cfg := Config{Duration: tt.timeout}
			if tt.statusCode != 0 {
				cfg.StatusCode = tt.statusCode
			}
			if tt.message != "" {
				cfg.Message = tt.message
			}
			middleware := New(cfg)(handler)

			req := zhtest.NewRequest(http.MethodGet, "/").Build()
			w := zhtest.Serve(middleware, req)

			if tt.name == "success" {
				zhtest.AssertWith(t, w).Status(tt.wantStatus).Body(tt.wantBody)
			} else {
				// Timeout cases return ProblemDetail
				// Test JSON response
				req = zhtest.NewRequest(http.MethodGet, "/").WithHeader("Accept", "application/json").Build()
				w = zhtest.Serve(middleware, req)
				zhtest.AssertWith(t, w).Status(tt.wantStatus).IsProblemDetail()

				// Test JSON response without Accept header (defaults to JSON)
				req = zhtest.NewRequest(http.MethodGet, "/").Build()
				w = zhtest.Serve(middleware, req)
				zhtest.AssertWith(t, w).Status(tt.wantStatus).Header(httpx.HeaderContentType, "application/problem+json")
			}
		})
	}
}

func TestTimeout_DefaultValues(t *testing.T) {
	tests := []struct {
		name   string
		cfg    Config
		delay  time.Duration
		expect func(t *testing.T, w *httptest.ResponseRecorder)
	}{
		{
			"zero timeout uses default",
			Config{Duration: 0},
			10 * time.Millisecond,
			func(t *testing.T, w *httptest.ResponseRecorder) {
				zhtest.AssertWith(t, w).Status(http.StatusOK)
			},
		},
		{
			"zero status code uses default",
			Config{Duration: 50 * time.Millisecond, StatusCode: 0},
			100 * time.Millisecond,
			func(t *testing.T, w *httptest.ResponseRecorder) {
				zhtest.AssertWith(t, w).Status(http.StatusGatewayTimeout)
			},
		},
		{
			"nil excluded paths uses default",
			Config{Duration: 50 * time.Millisecond, ExcludedPaths: nil},
			100 * time.Millisecond,
			func(t *testing.T, w *httptest.ResponseRecorder) {
				zhtest.AssertWith(t, w).Status(http.StatusGatewayTimeout)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(tt.delay):
					_, _ = w.Write([]byte("ok"))
				}
			})
			middleware := New(tt.cfg)(handler)

			req := zhtest.NewRequest(http.MethodGet, "/").Build()
			w := zhtest.Serve(middleware, req)

			tt.expect(t, w)
		})
	}
}

func TestTimeout_AllDefaults(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(10 * time.Millisecond)
		_, _ = w.Write([]byte("success"))
	})
	middleware := New()(handler)

	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK).Body("success")
}

func TestTimeout_ExcludedPaths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte("done"))
	})
	middleware := New(Config{
		Duration:      50 * time.Millisecond,
		ExcludedPaths: []string{"/health"},
	})(handler)

	req := zhtest.NewRequest(http.MethodGet, "/health").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK).Body("done")
}

func TestTimeout_HeadersPreserved(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Custom", "test")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	})
	middleware := New()(handler)

	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.Serve(middleware, req)

	zhtest.AssertWith(t, w).Status(http.StatusCreated).Header("X-Custom", "test")
}

func TestTimeout_PanicPropagation(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("test panic")
	})
	middleware := New()(handler)

	req := zhtest.NewRequest(http.MethodGet, "/").Build()

	zhtest.AssertPanic(t, func() {
		zhtest.Serve(middleware, req)
	})
}

func TestTimeout_NoRaceCondition(t *testing.T) {
	for range 20 {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(45 * time.Millisecond):
				_, err := w.Write([]byte("done"))
				// Ignore timeout middleware write errors - this is expected behavior
				if err != nil && !errors.Is(err, ErrTimeoutWrite) {
					zhtest.AssertFailf(t, "unexpected write error: %v", err)
				}
			}
		})
		middleware := New(Config{Duration: 50 * time.Millisecond})(handler)

		req := zhtest.NewRequest(http.MethodGet, "/").Build()
		w := zhtest.Serve(middleware, req)

		body := w.Body.String()
		if w.Code == http.StatusOK && body != "done" {
			zhtest.AssertFailf(t, "race detected: status 200 but body %q", body)
		}
		if w.Code == http.StatusGatewayTimeout && body == "done" {
			zhtest.AssertFail(t, "race detected: timeout status but success body")
		}
	}
}

func TestTimeout_Metrics(t *testing.T) {
	reg := metrics.NewRegistry()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(100 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		}
	})

	// Wrap with metrics middleware to provide registry in context
	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})
	timeoutMw := New(Config{Duration: 50 * time.Millisecond})

	// Chain: metrics -> timeout -> handler
	wrapped := metricsMw(timeoutMw(handler))

	req := zhtest.NewRequest(http.MethodGet, "/test").Build()
	w := zhtest.Serve(wrapped, req)

	// Should timeout
	zhtest.AssertEqual(t, http.StatusGatewayTimeout, w.Code)

	// Check that timeout metric was recorded
	families := reg.Gather()

	var timeoutCounter *metrics.MetricFamily
	for _, f := range families {
		if f.Name == "timeout_requests_total" {
			timeoutCounter = &f
			break
		}
	}

	zhtest.AssertNotNil(t, timeoutCounter)
	zhtest.AssertEqual(t, 1, len(timeoutCounter.Metrics))
}

type flusherRecorder struct {
	*httptest.ResponseRecorder
	flushed bool
}

func (f *flusherRecorder) Flush() {
	f.flushed = true
}

func TestTimeout_Flush(t *testing.T) {
	tests := []struct {
		name              string
		underlyingFlusher bool
		expectFlushCalled bool
	}{
		{
			name:              "flush passes through to underlying Flusher",
			underlyingFlusher: true,
			expectFlushCalled: true,
		},
		{
			name:              "flush no-op when underlying doesn't implement Flusher",
			underlyingFlusher: false,
			expectFlushCalled: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var base http.ResponseWriter
			var flushCalled *bool

			if tt.underlyingFlusher {
				rec := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}
				base = rec
				flushCalled = &rec.flushed
			} else {
				rec := httptest.NewRecorder()
				base = rec
				flushCalled = new(bool)
			}

			// Create timeoutWriter
			tw := &timeoutWriter{
				w:   base,
				req: httptest.NewRequest(http.MethodGet, "/", nil),
				h:   make(http.Header),
			}

			// Call Flush
			tw.Flush()

			zhtest.AssertEqual(t, tt.expectFlushCalled, *flushCalled)
		})
	}
}

func TestTimeout_Flush_WritesBufferedData(t *testing.T) {
	rec := httptest.NewRecorder()

	// Create timeoutWriter
	tw := &timeoutWriter{
		w:   rec,
		req: httptest.NewRequest(http.MethodGet, "/", nil),
		h:   make(http.Header),
	}

	// Write some data (buffered)
	_, _ = tw.Write([]byte("hello"))

	// Buffered data should not be written yet
	zhtest.AssertEqual(t, "", rec.Body.String())

	// Flush should write buffered data
	tw.Flush()

	// Now data should be written
	zhtest.AssertEqual(t, "hello", rec.Body.String())
}

func TestTimeout_IncludedPaths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte("done"))
	})

	middleware := New(Config{
		Duration:      50 * time.Millisecond,
		IncludedPaths: []string{"/api/", "/admin"},
	})(handler)

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantBody   string
	}{
		{"allowed path - timeout applies", "/api/users", http.StatusGatewayTimeout, ""},
		{"allowed exact path", "/admin", http.StatusGatewayTimeout, ""},
		{"non-allowed path - no timeout", "/health", http.StatusOK, "done"},
		{"non-allowed path 2", "/metrics", http.StatusOK, "done"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := zhtest.NewRequest(http.MethodGet, tt.path).Build()
			w := zhtest.Serve(middleware, req)

			if tt.wantStatus == http.StatusOK {
				zhtest.AssertWith(t, w).Status(tt.wantStatus).Body(tt.wantBody)
			} else {
				// Timeout cases
				zhtest.AssertWith(t, w).Status(tt.wantStatus)
			}
		})
	}
}

func TestTimeout_OptionalInterfaces(t *testing.T) {
	var hasHijacker, hasPusher, hasReaderFrom, hasUnwrap bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hasHijacker = w.(http.Hijacker)
		_, hasPusher = w.(http.Pusher)
		_, hasReaderFrom = w.(io.ReaderFrom)
		_, hasUnwrap = w.(interface{ Unwrap() http.ResponseWriter })
		_, _ = io.WriteString(w, "ok")
	})

	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.Serve(New()(handler), req)

	zhtest.AssertWith(t, w).Status(http.StatusOK).Body("ok")
	zhtest.AssertTrue(t, hasHijacker)
	zhtest.AssertTrue(t, hasPusher)
	zhtest.AssertTrue(t, hasReaderFrom)
	zhtest.AssertTrue(t, hasUnwrap)
}

func TestTimeout_ReadFrom(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rf := w.(io.ReaderFrom)
		n, err := rf.ReadFrom(io.LimitReader(strings.NewReader("streamed"), 8))
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, int64(8), n)
	})

	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.Serve(New()(handler), req)

	zhtest.AssertWith(t, w).Status(http.StatusOK).Body("streamed")
}

func TestTimeout_Unwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	tw := &timeoutWriter{w: rec, h: make(http.Header)}

	zhtest.AssertTrue(t, tw.Unwrap() == rec)
}

func TestTimeout_PushUnsupported(t *testing.T) {
	tw := &timeoutWriter{w: httptest.NewRecorder(), h: make(http.Header)}
	zhtest.AssertError(t, tw.Push("/style.css", nil))
}

func TestTimeout_HijackUnsupported(t *testing.T) {
	tw := &timeoutWriter{w: httptest.NewRecorder(), h: make(http.Header)}
	_, _, err := tw.Hijack()
	zhtest.AssertError(t, err)
}

type hijackRecorder struct {
	*httptest.ResponseRecorder
	conn net.Conn
	rw   *bufio.ReadWriter
}

func (h *hijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return h.conn, h.rw, nil
}

func TestTimeout_Hijack(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj := w.(http.Hijacker)
		_, _, err := hj.Hijack()
		zhtest.AssertNoError(t, err)
	})

	serverConn, clientConn := net.Pipe()
	defer func() { _ = serverConn.Close() }()
	defer func() { _ = clientConn.Close() }()

	base := &hijackRecorder{
		ResponseRecorder: httptest.NewRecorder(),
		conn:             serverConn,
		rw:               bufio.NewReadWriter(bufio.NewReader(serverConn), bufio.NewWriter(serverConn)),
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	New()(handler).ServeHTTP(base, req)

	// No status line or body should be written for a bare hijack.
	zhtest.AssertEqual(t, 0, base.Body.Len())
}

func TestTimeout_HijackStopsDeadline(t *testing.T) {
	canceled := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj := w.(http.Hijacker)
		_, _, err := hj.Hijack()
		zhtest.AssertNoError(t, err)

		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(200 * time.Millisecond):
		}
	})

	serverConn, clientConn := net.Pipe()
	defer func() { _ = serverConn.Close() }()
	defer func() { _ = clientConn.Close() }()

	base := &hijackRecorder{
		ResponseRecorder: httptest.NewRecorder(),
		conn:             serverConn,
		rw:               bufio.NewReadWriter(bufio.NewReader(serverConn), bufio.NewWriter(serverConn)),
	}

	New(Config{Duration: 50 * time.Millisecond})(handler).ServeHTTP(base, httptest.NewRequest(http.MethodGet, "/", nil))

	select {
	case <-canceled:
		t.Fatal("handler context was canceled after a successful hijack")
	default:
	}
}

func TestTimeout_FlushCommitsHandlerHeaders(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Stream", "yes")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		_, _ = w.Write([]byte("data"))
	})

	rec := httptest.NewRecorder()
	New()(handler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, "text/event-stream", rec.Header().Get("Content-Type"))
	zhtest.AssertEqual(t, "yes", rec.Header().Get("X-Stream"))
}

func TestTimeout_BothExcludedAndIncludedPathsPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{
			Duration:      50 * time.Millisecond,
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}

type tracedResponse struct {
	status int
	oneXX  []int
	body   string
	header http.Header
}

func doTracedRequest(t *testing.T, handler http.Handler, method string, header http.Header) tracedResponse {
	t.Helper()

	srv := httptest.NewServer(handler)
	defer srv.Close()

	var oneXX []int
	trace := &httptrace.ClientTrace{
		Got1xxResponse: func(code int, _ textproto.MIMEHeader) error {
			oneXX = append(oneXX, code)
			return nil
		},
	}
	req, err := http.NewRequestWithContext(
		httptrace.WithClientTrace(context.Background(), trace),
		method, srv.URL+"/", nil,
	)
	zhtest.AssertNoError(t, err)
	req.Header = header.Clone()

	resp, err := http.DefaultClient.Do(req)
	zhtest.AssertNoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	zhtest.AssertNoError(t, err)

	return tracedResponse{
		status: resp.StatusCode,
		oneXX:  oneXX,
		body:   string(body),
		header: resp.Header.Clone(),
	}
}

func TestTimeout_EarlyHintsDoNotCommitFinalStatus(t *testing.T) {
	handler := New(Config{Duration: time.Second})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add(httpx.HeaderLink, `</style.css>; rel="preload"; as="style"`)
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	}))

	resp := doTracedRequest(t, handler, http.MethodGet, nil)
	zhtest.AssertEqual(t, http.StatusCreated, resp.status)
	zhtest.AssertEqual(t, []int{http.StatusEarlyHints}, resp.oneXX)
	zhtest.AssertEqual(t, "created", resp.body)
	zhtest.AssertContains(t, resp.header.Get(httpx.HeaderLink), "</style.css>")
}

func newCaptureLogger() (*slogtest.Handler, *slog.Logger) {
	handler := slogtest.New()
	logger := handler.Logger()
	// The middleware reads the request-scoped logger, falling back to
	// slog.Default when the request carries none. Tests set the default so
	// they can assert log output without wrapping every request.
	slog.SetDefault(logger)
	return handler, logger
}

func TestTimeout_FlushThenTimeoutDoesNotAppend(t *testing.T) {
	finished := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		w.Header().Set("X-Stream", "yes")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		time.Sleep(20 * time.Millisecond)
	})

	rec := zhtest.Serve(New(Config{Duration: 10 * time.Millisecond})(handler), zhtest.NewRequest(http.MethodGet, "/").Build())
	<-finished

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Header("X-Stream", "yes")
	zhtest.AssertEqual(t, "partial", rec.Body.String())
}

func TestTimeout_HandlerCancellationWithoutResponseReturnsTimeout(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})

	rec := zhtest.Serve(New(Config{Duration: 10 * time.Millisecond})(handler), zhtest.NewRequest(http.MethodGet, "/").Build())

	zhtest.AssertWith(t, rec).Status(http.StatusGatewayTimeout)
}

func TestTimeout_CallerCancellationCommitsCompletedResponse(t *testing.T) {
	written := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
		close(written)
	})

	ctx, cancel := context.WithCancel(context.Background())
	req := zhtest.NewRequest(http.MethodGet, "/").Build().WithContext(ctx)
	rec := httptest.NewRecorder()

	served := make(chan struct{})
	go func() {
		defer close(served)
		New(Config{Duration: time.Hour})(handler).ServeHTTP(rec, req)
	}()

	<-written
	time.Sleep(10 * time.Millisecond)
	cancel()

	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("middleware did not return after caller cancellation")
	}

	zhtest.AssertWith(t, rec).Status(http.StatusCreated).Body("created")
}

func TestTimeout_LatePanicIsLogged(t *testing.T) {
	capture, _ := newCaptureLogger()
	panicked := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		defer close(panicked)
		panic("late panic")
	})

	rec := zhtest.Serve(New(Config{Duration: 10 * time.Millisecond})(handler),
		zhtest.NewRequest(http.MethodGet, "/late").Build())
	zhtest.AssertWith(t, rec).Status(http.StatusGatewayTimeout)

	select {
	case <-panicked:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not panic")
	}

	deadline := time.Now().Add(2 * time.Second)
	for len(capture.Messages(slog.LevelError)) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	messages := capture.Messages(slog.LevelError)
	zhtest.AssertEqual(t, 1, len(messages))
	zhtest.AssertEqual(t, "timeout: handler panicked after the timeout response", messages[0])

	attrs := capture.Attrs(slog.LevelError, messages[0])
	zhtest.AssertEqual(t, "late panic", attrs["panic"])
	zhtest.AssertEqual(t, http.MethodGet, attrs["method"])
	zhtest.AssertEqual(t, "/late", attrs["path"])
}

func TestTimeout_BoundsResponseBuffer(t *testing.T) {
	finished := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		_, _ = w.Write([]byte("0123456789abcdef"))
		<-r.Context().Done()
	})

	rec := zhtest.Serve(New(Config{
		Duration:      10 * time.Millisecond,
		MaxBufferSize: new(int64(8)),
	})(handler), zhtest.NewRequest(http.MethodGet, "/").Build())
	<-finished

	// The response overflowed the buffer, so it was committed before the
	// timeout and must not be replaced by a 504.
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("0123456789abcdef")
}

func TestTimeoutWriter_BoundsBuffer(t *testing.T) {
	rec := httptest.NewRecorder()
	tw := &timeoutWriter{
		w:             rec,
		h:             make(http.Header),
		maxBufferSize: 4,
	}

	n, err := tw.Write([]byte("0123456789"))
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 10, n)
	zhtest.AssertEqual(t, "0123456789", rec.Body.String())
	zhtest.AssertEqual(t, 0, tw.wbuf.Len())
}

func TestTimeout_GoroutinesReturnToBaseline(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	mw := New(Config{Duration: 5 * time.Millisecond})(handler)

	before := runtime.NumGoroutine()
	for range 20 {
		zhtest.Serve(mw, zhtest.NewRequest(http.MethodGet, "/").Build())
	}

	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	zhtest.AssertTrue(t, runtime.NumGoroutine() <= before)
}

func TestNew_RejectsInvalidConfig(t *testing.T) {
	tests := []Config{
		{Duration: -time.Second},
		{StatusCode: http.StatusOK},
		{StatusCode: 600},
	}
	for _, cfg := range tests {
		zhtest.AssertPanic(t, func() { New(cfg) })
	}
}
