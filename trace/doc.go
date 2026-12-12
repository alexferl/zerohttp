// Package trace provides interfaces for distributed tracing.
//
// This package defines a pluggable tracing interface that allows users to integrate
// their preferred tracing implementation (e.g., [OpenTelemetry], [Jaeger], [Zipkin]) without
// forcing dependencies on the core framework.
//
// # Quick Start
//
// No tracing is enabled by default. To enable tracing:
//
//	app := zh.New(zh.Config{
//	    Tracer: tracer.Config{TracerField: myTracer},
//	})
//
// # W3C Trace Context
//
// Parse incoming traceparent and tracestate headers, and inject them into
// outgoing requests:
//
//	tc, ok := trace.Extract(r.Header)
//	if ok {
//	    outReq = outReq.WithContext(trace.ContextWithTraceContext(outReq.Context(), tc))
//	    trace.Inject(outReq.Header, tc)
//	}
//
// The tracer middleware extracts the trace context into the request context
// and records the trace ID, parent span ID, and sampling flag on the span:
//
//	tc, ok := trace.TraceContextFromContext(r.Context())
//
// Tracer implementations should read that context in Start and use it as the
// parent of the request span, so an incoming traceparent produces a child
// span rather than a new root trace. The OpenTelemetry adapter in
// zerohttp-contrib does this.
//
// Use [NewTraceContext] to create a context for a new root trace.
//
// # Accessing Spans in Handlers
//
// Access the current span from request context. SpanFromContext never returns
// nil: when tracing is disabled it returns a no-op span, so handler code can
// use it unconditionally.
//
//	app.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
//	    span := trace.SpanFromContext(r.Context())
//	    span.SetAttributes(
//	        trace.String("user.id", userID),
//	        trace.String("db.operation", "select"),
//	    )
//
//	    // Record errors
//	    if err != nil {
//	        span.RecordError(err)
//	        span.SetStatus(trace.CodeError, "database error")
//	    }
//
//	    return zh.Render.JSON(w, http.StatusOK, user)
//	}))
//
// # Creating a Custom Tracer
//
// Implement the [Tracer] and [Span] interfaces:
//
//	type MyTracer struct{}
//
//	func (t *MyTracer) Start(ctx context.Context, name string, opts ...trace.SpanOption) (context.Context, trace.Span) {
//	    // When present, tc is the remote parent from the incoming traceparent.
//	    tc, _ := trace.TraceContextFromContext(ctx)
//	    span := &MySpan{name: name, parent: tc}
//	    span.SetAttributes(trace.AttributesFromSpanOptions(opts...)...)
//	    return trace.ContextWithSpan(ctx, span), span
//	}
//
//	type MySpan struct{ name string }
//
//	func (s *MySpan) End() {}
//	func (s *MySpan) SetStatus(code trace.Code, description string) {}
//	func (s *MySpan) SetAttributes(attrs ...trace.Attribute) {}
//	func (s *MySpan) RecordError(err error, opts ...trace.ErrorOption) {}
//
// # Span Options
//
// SpanOption and ErrorOption are function types over exported [SpanConfig] and
// [ErrorConfig]. Third-party tracers can define their own options:
//
//	func WithRequestID(id string) trace.SpanOption {
//	    return func(cfg *trace.SpanConfig) {
//	        cfg.Attributes = append(cfg.Attributes, trace.String("request.id", id))
//	    }
//	}
//
// Tracer implementations apply the built-in and third-party options with
// [AttributesFromSpanOptions] and [AttributesFromErrorOptions].
//
// # Using OpenTelemetry
//
// Wrap an OpenTelemetry tracer to implement the interface:
//
//	type OTelTracer struct {
//	    tracer oteltrace.Tracer
//	}
//
//	func (t *OTelTracer) Start(ctx context.Context, name string, opts ...trace.SpanOption) (context.Context, trace.Span) {
//	    ctx, otelSpan := t.tracer.Start(ctx, name)
//	    return ctx, &OTelSpan{span: otelSpan}
//	}
//
// See examples/middleware/tracer_otel for a complete working example.
//
// [OpenTelemetry]: https://opentelemetry.io/
// [Jaeger]: https://www.jaegertracing.io/
// [Zipkin]: https://zipkin.io/
package trace
