package recover

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/slogtest"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestid"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func newCaptureLogger() (*slogtest.Handler, *slog.Logger) {
	handler := slogtest.New()
	return handler, handler.Logger()
}

func panicHandler(panicValue any) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(panicValue)
	})
}

func normalHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})
}

func TestRecover_NoPanic(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := New(Config{Logger: logger})(normalHandler())
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.Serve(handler, req)

	zhtest.AssertEqual(t, 0, len(capture.Messages(slog.LevelError)))
	zhtest.AssertWith(t, w).Status(http.StatusOK).Body("OK")
}

func TestRecover_WithPanic(t *testing.T) {
	capture, logger := newCaptureLogger()
	panicMsg := "test panic"
	handler := New(Config{Logger: logger})(panicHandler(panicMsg))
	req := zhtest.NewRequest(http.MethodGet, "/").WithHeader("X-Request-Id", "test-req-123").Build()
	w := zhtest.Serve(handler, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))
	zhtest.AssertEqual(t, "Recovered from panic", capture.Messages(slog.LevelError)[0])
	zhtest.AssertWith(t, w).Status(http.StatusInternalServerError)

	fields := capture.Attrs(slog.LevelError, "Recovered from panic")
	zhtest.AssertEqual(t, panicMsg, fields["panic"])
	zhtest.AssertEqual(t, "test-req-123", fields["request_id"])
	stack, _ := fields["stack"].(string)
	zhtest.AssertTrue(t, len(stack) > 0)
}

func TestRecover_HTTPAbortHandler(t *testing.T) {
	_, logger := newCaptureLogger()
	handler := New(Config{Logger: logger})(panicHandler(http.ErrAbortHandler))
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	defer func() {
		r := recover()
		zhtest.AssertEqual(t, http.ErrAbortHandler, r)
	}()
	zhtest.Serve(handler, req)
	zhtest.AssertFail(t, "Expected panic to be re-raised")
}

func TestRecover_UpgradeConnection(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := New(Config{Logger: logger})(panicHandler("websocket panic"))
	req := zhtest.NewRequest(http.MethodGet, "/").
		WithHeader("Connection", "keep-alive, Upgrade").
		WithHeader("Upgrade", "websocket").
		Build()
	w := zhtest.Serve(handler, req)

	zhtest.AssertEqual(t, http.StatusOK, w.Code)
	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))
}

func TestIsUpgradeRequest(t *testing.T) {
	tests := []struct {
		name       string
		connection string
		upgrade    string
		want       bool
	}{
		{"exact", "Upgrade", "websocket", true},
		{"lowercase", "upgrade", "websocket", true},
		{"comma separated", "keep-alive, Upgrade", "websocket", true},
		{"comma without space", "keep-alive,upgrade", "websocket", true},
		{"upgrade first", "Upgrade, keep-alive", "websocket", true},
		{"missing upgrade header", "Upgrade", "", false},
		{"missing connection header", "", "websocket", false},
		{"other connection token", "keep-alive", "websocket", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.connection != "" {
				req.Header.Set(httpx.HeaderConnection, tt.connection)
			}
			if tt.upgrade != "" {
				req.Header.Set(httpx.HeaderUpgrade, tt.upgrade)
			}
			zhtest.AssertEqual(t, tt.want, isUpgradeRequest(req))
		})
	}
}

func TestRecover_NegativeStackSizePanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{StackSize: -1})
	})
}

func TestRecover_UsesRequestIDFromContext(t *testing.T) {
	capture, logger := newCaptureLogger()
	recoverMw := New(Config{
		Logger:           logger,
		EnableStackTrace: new(false),
	})(panicHandler("boom"))

	// Change the request header after requestid has populated the context, so
	// the context value and the header disagree.
	between := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set(httpx.HeaderXRequestId, "header-value")
		recoverMw.ServeHTTP(w, r)
	})
	handler := requestid.New()(between)

	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.Serve(handler, req)

	contextID := w.Header().Get(httpx.HeaderXRequestId)
	zhtest.AssertTrue(t, contextID != "")
	zhtest.AssertTrue(t, contextID != "header-value")

	fields := capture.Attrs(slog.LevelError, "Recovered from panic")
	zhtest.AssertEqual(t, contextID, fields["request_id"])
}

func TestRecover_CustomConfig(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := New(Config{
		Logger:           logger,
		StackSize:        1024,
		EnableStackTrace: new(true),
	})(panicHandler("custom config panic"))
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.Serve(handler, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))

	fields := capture.Attrs(slog.LevelError, "Recovered from panic")
	stack, _ := fields["stack"].(string)
	zhtest.AssertTrue(t, len(stack) > 0)
}

func TestRecover_DisabledStackTrace(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := New(Config{
		Logger:           logger,
		StackSize:        4096,
		EnableStackTrace: new(false),
	})(panicHandler("no stack panic"))
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.Serve(handler, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))

	fields := capture.Attrs(slog.LevelError, "Recovered from panic")
	zhtest.AssertNil(t, fields["stack"])
}

func TestRecover_InvalidStackSize(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := New(Config{
		Logger:           logger,
		StackSize:        0,
		EnableStackTrace: new(true),
	})(panicHandler("invalid stack size"))
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.Serve(handler, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))

	fields := capture.Attrs(slog.LevelError, "Recovered from panic")
	stack, _ := fields["stack"].(string)
	zhtest.AssertTrue(t, len(stack) > 0)
}

func TestRecover_ErrorValue(t *testing.T) {
	capture, logger := newCaptureLogger()
	testError := errors.New("test error panic")
	handler := New(Config{Logger: logger})(panicHandler(testError))
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.Serve(handler, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))

	fields := capture.Attrs(slog.LevelError, "Recovered from panic")
	zhtest.AssertEqual(t, testError, fields["panic"])
}

func TestRecover_StringPanic(t *testing.T) {
	capture, logger := newCaptureLogger()
	panicMsg := "string panic message"
	handler := New(Config{Logger: logger})(panicHandler(panicMsg))
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.Serve(handler, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))

	fields := capture.Attrs(slog.LevelError, "Recovered from panic")
	zhtest.AssertEqual(t, panicMsg, fields["panic"])
}

func TestDefaultRecoverConfig(t *testing.T) {
	cfg := DefaultConfig()
	expectedStackSize := int64(4 << 10)
	zhtest.AssertEqual(t, expectedStackSize, cfg.StackSize)
	zhtest.AssertTrue(t, *cfg.EnableStackTrace)
}

func TestRecover_MultipleOptions(t *testing.T) {
	capture, logger := newCaptureLogger()
	handler := New(Config{
		Logger:           logger,
		StackSize:        1024,
		EnableStackTrace: new(true),
	})(panicHandler("multiple options"))
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.Serve(handler, req)

	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))

	fields := capture.Attrs(slog.LevelError, "Recovered from panic")
	_, foundStack := fields["stack"]
	zhtest.AssertTrue(t, foundStack)
}

func TestRecover_PanicFieldLogging(t *testing.T) {
	capture, logger := newCaptureLogger()
	panicValue := "test panic for field check"
	handler := New(Config{Logger: logger})(panicHandler(panicValue))
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.Serve(handler, req)

	zhtest.AssertTrue(t, len(capture.Messages(slog.LevelError)) > 0)

	fields := capture.Attrs(slog.LevelError, "Recovered from panic")
	zhtest.AssertEqual(t, panicValue, fields["panic"])
}

func TestRecover_NonHandlerError(t *testing.T) {
	capture, logger := newCaptureLogger()
	// Regular panic (not a handler error wrapper)
	handler := New(Config{Logger: logger})(panicHandler("random panic"))

	// Test JSON response with Accept header
	req := zhtest.NewRequest(http.MethodGet, "/").WithHeader("Accept", "application/json").Build()
	w := zhtest.Serve(handler, req)

	// Should return 500
	zhtest.AssertEqual(t, http.StatusInternalServerError, w.Code)

	// Should log as error with stack trace
	zhtest.AssertEqual(t, 1, len(capture.Messages(slog.LevelError)))

	// Should return problem detail response body
	contentType := w.Header().Get(httpx.HeaderContentType)
	zhtest.AssertTrue(t, strings.Contains(contentType, "application/problem+json"))

	body := w.Body.String()
	zhtest.AssertTrue(t, strings.Contains(body, `"status":500`))
	zhtest.AssertTrue(t, strings.Contains(body, `"title":"Internal Server Error"`))

	// Test JSON response without Accept header (defaults to JSON)
	_, logger = newCaptureLogger() // Reset logger
	handler = New(Config{Logger: logger})(panicHandler("random panic"))
	req = zhtest.NewRequest(http.MethodGet, "/").Build()
	w = zhtest.Serve(handler, req)

	contentType = w.Header().Get(httpx.HeaderContentType)
	zhtest.AssertTrue(t, strings.Contains(contentType, "application/problem+json"))
}

func TestRecover_Metrics(t *testing.T) {
	reg := metrics.NewRegistry()
	_, logger := newCaptureLogger()
	mw := New(Config{Logger: logger})

	// Wrap with metrics middleware to provide registry in context
	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})
	wrapped := metricsMw(mw(panicHandler("test panic")))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rr.Code)

	// Check metrics
	families := reg.Gather()
	var counter *metrics.MetricFamily
	for _, f := range families {
		if f.Name == "recover_panics_total" {
			counter = &f
			break
		}
	}
	zhtest.AssertNotNil(t, counter)
	zhtest.AssertEqual(t, 1, len(counter.Metrics))
}

func TestRecover_CustomRequestIDHeader(t *testing.T) {
	capture, logger := newCaptureLogger()
	customHeader := "X-Custom-Request-ID"

	cfg := Config{
		RequestIDHeader:  customHeader,
		EnableStackTrace: new(false),
	}

	cfg.Logger = logger
	handler := New(cfg)(panicHandler("test panic"))

	// Test 1: Request with custom header should log that request ID
	req1 := zhtest.NewRequest(http.MethodGet, "/").WithHeader(customHeader, "custom-req-456").Build()
	w1 := zhtest.Serve(handler, req1)

	zhtest.AssertEqual(t, http.StatusInternalServerError, w1.Code)

	foundCustomID := false
	for _, record := range capture.Records() {
		if record.Level == slog.LevelError && record.Attrs["request_id"] == "custom-req-456" {
			foundCustomID = true
			break
		}
	}
	zhtest.AssertTrue(t, foundCustomID)

	// Reset logger for next test
	capture.Reset()

	// Test 2: Request with default X-Request-Id header should NOT use it
	req2 := zhtest.NewRequest(http.MethodGet, "/").WithHeader("X-Request-Id", "should-be-ignored").Build()
	w2 := zhtest.Serve(handler, req2)

	zhtest.AssertEqual(t, http.StatusInternalServerError, w2.Code)

	foundDefaultID := false
	for _, record := range capture.Records() {
		if record.Level == slog.LevelError && record.Attrs["request_id"] == "should-be-ignored" {
			foundDefaultID = true
			break
		}
	}
	zhtest.AssertFalse(t, foundDefaultID)
}

func TestRecover_DoesNotAppendToCommittedResponse(t *testing.T) {
	handler := New(Config{Logger: slogtest.New().Logger()})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		panic("boom")
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, zhtest.NewRequest(http.MethodGet, "/").Build())

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "partial", rec.Body.String())
}

func TestRecover_DoesNotAppendAfterFlush(t *testing.T) {
	handler := New(Config{Logger: slogtest.New().Logger()})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		panic("boom")
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, zhtest.NewRequest(http.MethodGet, "/").Build())

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "partial", rec.Body.String())
}

func TestRecover_ClearsFramingHeaders(t *testing.T) {
	handler := New(Config{Logger: slogtest.New().Logger()})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentLength, "999")
		w.Header().Set(httpx.HeaderTransferEncoding, "chunked")
		w.Header().Set(httpx.HeaderTrailer, "X-Trailer")
		panic("boom")
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, zhtest.NewRequest(http.MethodGet, "/").Build())

	zhtest.AssertEqual(t, http.StatusInternalServerError, rec.Code)
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderContentLength))
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderTransferEncoding))
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderTrailer))
}

func TestRedactRequestID(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{"empty", "", ""},
		{"plain", "req-123", "req-123"},
		{"control characters", "req\nid\twith\rcontrol\x00", "reqidwithcontrol"},
		{"delete character", "req\x7fid", "reqid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, redactRequestID(tt.value))
		})
	}

	t.Run("caps length", func(t *testing.T) {
		value := strings.Repeat("a", maxRequestIDLength+10)
		zhtest.AssertEqual(t, maxRequestIDLength, len(redactRequestID(value)))
	})
}
