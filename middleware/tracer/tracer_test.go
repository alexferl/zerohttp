package tracer

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/trace"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// mockTracer is a test tracer that records span creation
type mockTracer struct {
	spans           []*mockSpan
	startedWith     trace.TraceContext
	sawTraceContext bool
}

func newTracerMiddleware(t trace.Tracer, cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if len(cfg) > 0 {
		c = cfg[0]
	}
	c.TracerField = t
	return New(c)
}

func (m *mockTracer) Start(ctx context.Context, name string, opts ...trace.SpanOption) (context.Context, trace.Span) {
	span := &mockSpan{name: name}
	if tc, ok := trace.TraceContextFromContext(ctx); ok {
		m.startedWith = tc
		m.sawTraceContext = true
		span.parent = tc
	}
	m.spans = append(m.spans, span)

	span.attributes = trace.AttributesFromSpanOptions(opts...)

	return trace.ContextWithSpan(ctx, span), span
}

type mockSpan struct {
	name       string
	statusCode trace.Code
	statusDesc string
	parent     trace.TraceContext
	attributes []trace.Attribute
	errors     []error
	ended      bool
}

func (m *mockSpan) End()                { m.ended = true }
func (m *mockSpan) SetName(name string) { m.name = name }
func (m *mockSpan) SetStatus(code trace.Code, description string) {
	m.statusCode = code
	m.statusDesc = description
}

func (m *mockSpan) SetAttributes(attrs ...trace.Attribute) {
	m.attributes = append(m.attributes, attrs...)
}

func (m *mockSpan) RecordError(err error, opts ...trace.ErrorOption) {
	m.errors = append(m.errors, err)
}

func TestTrace_CreatesSpan(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, 1, len(mock.spans))
	zhtest.AssertTrue(t, mock.spans[0].ended)
}

func TestTrace_SetsAttributes(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))

	req := httptest.NewRequest(http.MethodPost, "/api/users", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	span := mock.spans[0]
	attrs := make(map[string]any)
	for _, attr := range span.attributes {
		attrs[attr.Key] = attr.Value
	}

	// The status code is set via SetAttributes after Start
	zhtest.AssertEqual(t, 201, attrs["http.status_code"])
}

func TestTrace_ContentLength(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Request with body (ContentLength > 0)
	body := "test body"
	req := httptest.NewRequest(http.MethodPost, "/api/users", strings.NewReader(body))
	req.ContentLength = int64(len(body))
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	span := mock.spans[0]
	attrs := make(map[string]any)
	for _, attr := range span.attributes {
		attrs[attr.Key] = attr.Value
	}

	zhtest.AssertEqual(t, int64(9), attrs["http.request_content_length"])
}

func TestTrace_ExcludedPaths(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock, Config{
		ExcludedPaths: []string{"/health", "/metrics"},
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Request to excluded path should not create span
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, 0, len(mock.spans))

	// Request to non-excluded path should create span
	req = httptest.NewRequest(http.MethodGet, "/api/users", nil)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, 1, len(mock.spans))
}

func TestTrace_NilTracer(t *testing.T) {
	mw := New()

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rr := httptest.NewRecorder()

	// Should not panic with nil tracer
	handler.ServeHTTP(rr, req)
}

func TestTrace_StatusCode(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		wantCode   trace.Code
	}{
		{"success", 200, trace.CodeOk},
		{"created", 201, trace.CodeOk},
		{"bad_request", 400, trace.CodeOk},
		{"not_found", 404, trace.CodeOk},
		{"server_error", 500, trace.CodeError},
		{"bad_gateway", 502, trace.CodeError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &mockTracer{}
			mw := newTracerMiddleware(mock)

			handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.statusCode)
			}))

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			span := mock.spans[0]
			zhtest.AssertEqual(t, tt.wantCode, span.statusCode)
		})
	}
}

func TestTrace_SpanNameFormatter(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock, Config{
		SpanNameFormatter: func(r *http.Request) string {
			return "custom:" + r.Method
		},
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	span := mock.spans[0]
	zhtest.AssertEqual(t, "custom:GET", span.name)
}

func TestScheme(t *testing.T) {
	tests := []struct {
		name       string
		tls        bool
		header     string
		trust      bool
		wantScheme string
	}{
		{"http", false, "", false, "http"},
		{"https", true, "", false, "https"},
		{"forwarded ignored by default", false, "https", false, "http"},
		{"trusted forwarded https", false, "https", true, "https"},
		{"trusted forwarded http", false, "http", true, "http"},
		{"trusted forwarded first value", false, "https, http", true, "https"},
		{"trusted forwarded case and spaces", false, " HTTPS , http", true, "https"},
		{"trusted forwarded invalid", false, "ftp", true, "http"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.tls {
				req.TLS = &tls.ConnectionState{}
			}
			if tt.header != "" {
				req.Header.Set(httpx.HeaderXForwardedProto, tt.header)
			}

			got := scheme(req, tt.trust)
			zhtest.AssertEqual(t, tt.wantScheme, got)
		})
	}
}

func TestTraceResponseWriter(t *testing.T) {
	mock := &mockTracer{}
	ctx := context.Background()
	_, span := mock.Start(ctx, "test")

	rr := httptest.NewRecorder()
	rw := rwutil.NewResponseWriter(rr)
	trw := &tracingResponseWriter{
		ResponseWriter: rw,
		span:           span,
	}

	// Write should trigger WriteHeader
	_, _ = trw.Write([]byte("hello"))

	zhtest.AssertEqual(t, 200, trw.StatusCode())
	zhtest.AssertEqual(t, 200, rr.Code)

	// Multiple WriteHeader calls should be safe
	trw.WriteHeader(500)
	zhtest.AssertEqual(t, 200, trw.StatusCode())
}

func TestTrace_IncludedPaths(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock, Config{
		IncludedPaths: []string{"/api/", "/admin"},
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		name       string
		path       string
		expectSpan bool
	}{
		{"allowed path - creates span", "/api/users", true},
		{"allowed exact path", "/admin", true},
		{"non-allowed path - no span", "/health", false},
		{"non-allowed path 2", "/metrics", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Reset spans for each test
			mock.spans = nil

			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if tt.expectSpan {
				zhtest.AssertEqual(t, 1, len(mock.spans))
			} else {
				zhtest.AssertEqual(t, 0, len(mock.spans))
			}
		})
	}
}

func TestTrace_BothExcludedAndIncludedPathsPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = newTracerMiddleware(&mockTracer{}, Config{
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}

func TestTrace_PropagatesTraceContext(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	const (
		traceID = "4bf92f3577b34da6a3ce929d0e0e4736"
		spanID  = "00f067aa0ba902b7"
	)

	var (
		got trace.TraceContext
		ok  bool
	)
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok = trace.TraceContextFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderTraceparent, "00-"+traceID+"-"+spanID+"-01")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if !ok {
		t.Fatal("trace context missing from request context")
	}
	if got.TraceID != traceID || got.SpanID != spanID || !got.Sampled() {
		t.Fatalf("trace context = %+v", got)
	}

	attrs := make(map[string]any)
	for _, attr := range mock.spans[0].attributes {
		attrs[attr.Key] = attr.Value
	}
	if attrs["trace.id"] != traceID {
		t.Fatalf("trace.id = %v", attrs["trace.id"])
	}
	if attrs["span.parent_id"] != spanID {
		t.Fatalf("span.parent_id = %v", attrs["span.parent_id"])
	}
	if attrs["trace.sampled"] != true {
		t.Fatalf("trace.sampled = %v", attrs["trace.sampled"])
	}
}

func TestTrace_NoTraceContext(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := trace.TraceContextFromContext(r.Context()); ok {
			t.Error("unexpected trace context")
		}
		w.WriteHeader(http.StatusOK)
	}))

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/test", nil))
}

func TestTrace_RemoteTraceContextReachesTracer(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	const (
		traceID = "4bf92f3577b34da6a3ce929d0e0e4736"
		spanID  = "00f067aa0ba902b7"
	)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderTraceparent, "00-"+traceID+"-"+spanID+"-01")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if !mock.sawTraceContext {
		t.Fatal("tracer did not receive the remote trace context")
	}
	if mock.startedWith.TraceID != traceID || mock.startedWith.SpanID != spanID || !mock.startedWith.Sampled() {
		t.Fatalf("tracer parent = %+v", mock.startedWith)
	}
	if mock.spans[0].parent.TraceID != traceID || mock.spans[0].parent.SpanID != spanID {
		t.Fatalf("span parent = %+v", mock.spans[0].parent)
	}
}

func TestTrace_NoopSpanWhenTracingDisabled(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		span := trace.SpanFromContext(r.Context())
		span.SetAttributes(trace.String("handler", "ran"))
		span.End()
		w.WriteHeader(http.StatusOK)
	}))

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/test", nil))
	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
}

func TestTracerNew_RejectsMultipleConfigs(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		New(Config{}, Config{})
	}, "tracer.New: accepts at most one config")
}

func TestNew_UsesConfigTracerField(t *testing.T) {
	mock := &mockTracer{}
	req := httptest.NewRequest(http.MethodGet, "/config-tracer", nil)
	zhtest.TestMiddleware(New(Config{TracerField: mock}), req)

	zhtest.AssertEqual(t, 1, len(mock.spans))
}

func TestTrace_RenamesSpanFromRoutePattern(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := mwutil.RoutePatternStateFromContext(r.Context())
		state.Set("/users/{id}")
		w.WriteHeader(http.StatusOK)
	}))

	handler.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/users/42", nil))

	zhtest.AssertEqual(t, "GET /users/{id}", mock.spans[0].name)
}

func TestTrace_UnmatchedSpanName(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))

	handler.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/missing/42", nil))

	zhtest.AssertEqual(t, "GET unmatched", mock.spans[0].name)
}

func TestTrace_ImplicitStatusAttribute(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("body"))
	}))

	handler.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/test", nil))

	attrs := make(map[string]any)
	for _, attr := range mock.spans[0].attributes {
		attrs[attr.Key] = attr.Value
	}
	zhtest.AssertEqual(t, http.StatusOK, attrs["http.status_code"])
}

func TestTrace_InformationalStatusDoesNotOverride(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusCreated)
	}))

	handler.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/test", nil))

	attrs := make(map[string]any)
	for _, attr := range mock.spans[0].attributes {
		attrs[attr.Key] = attr.Value
	}
	zhtest.AssertEqual(t, http.StatusCreated, attrs["http.status_code"])
}

func TestTrace_TrustIncomingTraceContext(t *testing.T) {
	traceparent := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

	t.Run("trusted by default", func(t *testing.T) {
		mock := &mockTracer{}
		handler := newTracerMiddleware(mock)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Traceparent", traceparent)
		handler.ServeHTTP(httptest.NewRecorder(), req)
		zhtest.AssertTrue(t, mock.sawTraceContext)
	})

	t.Run("ignored when disabled", func(t *testing.T) {
		mock := &mockTracer{}
		handler := newTracerMiddleware(mock, Config{
			TrustIncomingTraceContext: new(false),
		})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Traceparent", traceparent)
		handler.ServeHTTP(httptest.NewRecorder(), req)
		zhtest.AssertFalse(t, mock.sawTraceContext)
	})
}

func attributesOf(span *mockSpan) map[string]any {
	attrs := make(map[string]any, len(span.attributes))
	for _, attr := range span.attributes {
		attrs[attr.Key] = attr.Value
	}
	return attrs
}

func TestTrace_HTTPAttributes(t *testing.T) {
	mock := &mockTracer{}
	handler := newTracerMiddleware(mock)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "http://example.com/api/users?active=true", strings.NewReader("body"))
	req.ContentLength = 4
	handler.ServeHTTP(httptest.NewRecorder(), req)

	attrs := attributesOf(mock.spans[0])
	zhtest.AssertEqual(t, http.MethodPost, attrs["http.method"])
	zhtest.AssertEqual(t, "/api/users?active=true", attrs["http.target"])
	zhtest.AssertEqual(t, "http", attrs["http.scheme"])
	zhtest.AssertEqual(t, "example.com", attrs["http.host"])
	zhtest.AssertEqual(t, int64(4), attrs["http.request_content_length"])
	zhtest.AssertEqual(t, http.StatusOK, attrs["http.status_code"])
}

func TestTrace_TrustForwardedProto(t *testing.T) {
	for _, trust := range []bool{false, true} {
		mock := &mockTracer{}
		handler := newTracerMiddleware(mock, Config{
			TrustForwardedProto: new(trust),
		})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderXForwardedProto, "https")
		handler.ServeHTTP(httptest.NewRecorder(), req)

		want := "http"
		if trust {
			want = "https"
		}
		zhtest.AssertEqual(t, want, attributesOf(mock.spans[0])["http.scheme"])
	}
}

func TestTrace_IncomingTraceContextIsParent(t *testing.T) {
	mock := &mockTracer{}
	mw := newTracerMiddleware(mock)

	const (
		traceID = "4bf92f3577b34da6a3ce929d0e0e4736"
		spanID  = "00f067aa0ba902b7"
	)

	var handlerSpan trace.Span
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerSpan = trace.SpanFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderTraceparent, "00-"+traceID+"-"+spanID+"-01")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	zhtest.AssertEqual(t, 1, len(mock.spans))
	zhtest.AssertEqual(t, mock.spans[0], handlerSpan)
	zhtest.AssertTrue(t, mock.sawTraceContext)
	zhtest.AssertEqual(t, traceID, mock.startedWith.TraceID)
	zhtest.AssertEqual(t, spanID, mock.startedWith.SpanID)
	zhtest.AssertEqual(t, traceID, mock.spans[0].parent.TraceID)
	zhtest.AssertEqual(t, spanID, mock.spans[0].parent.SpanID)
}
