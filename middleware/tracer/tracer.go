package tracer

import (
	"net/http"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/trace"
)

// New creates a tracer middleware with the provided configuration that traces HTTP requests
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("tracer.New", cfg); ok {
		c = user.WithDefaults()
	}

	tracer := c.TracerField
	if tracer == nil {
		tracer = trace.NewNoopTracer()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "Tracer")

	wrapper := c.Wrap()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			spanName := wrapper.GetSpanName(r)

			ctx := r.Context()
			tc, hasTraceContext := trace.Extract(r.Header)
			if hasTraceContext {
				ctx = trace.ContextWithTraceContext(ctx, tc)
			}

			ctx, span := tracer.Start(ctx, spanName,
				trace.WithAttributes(
					trace.String("http.method", r.Method),
					trace.String("http.target", r.URL.Path),
					trace.String("http.scheme", scheme(r)),
					trace.String("http.host", r.Host),
				),
			)
			defer span.End()

			if hasTraceContext {
				// Keep the trace context available even if the tracer replaced
				// the context it was given.
				if _, ok := trace.TraceContextFromContext(ctx); !ok {
					ctx = trace.ContextWithTraceContext(ctx, tc)
				}
				span.SetAttributes(
					trace.String("trace.id", tc.TraceID),
					trace.String("span.parent_id", tc.SpanID),
					trace.Bool("trace.sampled", tc.Sampled()),
				)
			}

			if r.ContentLength > 0 {
				span.SetAttributes(trace.Int64("http.request_content_length", r.ContentLength))
			}

			rw := rwutil.NewResponseWriter(w)
			wrapped := &tracingResponseWriter{
				ResponseWriter: rw,
				span:           span,
			}

			next.ServeHTTP(wrapped, r.WithContext(ctx))

			if wrapped.StatusCode() >= 500 {
				span.SetStatus(trace.CodeError, http.StatusText(wrapped.StatusCode()))
			} else {
				span.SetStatus(trace.CodeOk, "")
			}
		})
	}
}

type tracingResponseWriter struct {
	*rwutil.ResponseWriter
	span trace.Span
}

func (w *tracingResponseWriter) WriteHeader(code int) {
	w.ResponseWriter.WriteHeader(code)
	w.span.SetAttributes(trace.Int("http.status_code", code))
}

func scheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	if scheme := r.Header.Get(httpx.HeaderXForwardedProto); scheme != "" {
		return scheme
	}
	return "http"
}
