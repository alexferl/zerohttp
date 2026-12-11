---
title: Tracing
weight: 120
---

`trace` defines the tracing interfaces zerohttp uses internally. Integrate OpenTelemetry, Jaeger, Zipkin, or your own tracer without adding a dependency to the core framework.

## Interfaces

```go
type Tracer interface {
    Start(ctx context.Context, name string, opts ...SpanOption) (context.Context, Span)
}

type Span interface {
    End()
    SetStatus(code Code, description string)
    SetAttributes(attrs ...Attribute)
    RecordError(err error, opts ...ErrorOption)
}
```

`NoopTracer` is the default. `SpanFromContext` returns the span stored in a
request context, and `ContextWithSpan` stores one. `SpanFromContext` never
returns nil: when tracing is disabled or the context has no span it returns a
no-op span, so handler code can call span methods unconditionally.

## Enabling tracing

Set the tracer on the server and let zerohttp install the middleware:

```go
app := zh.New(zh.Config{
    Tracer: tracer.Config{
        TracerField: myTracer,
    },
})
```

Or install it manually:

```go
app.Use(tracer.New(tracer.Config{TracerField: myTracer}))
```

The middleware creates a span per request, records the method, path, status, and duration, and propagates the trace context.

## W3C trace context

Parse and inject `traceparent` and `tracestate` headers:

```go
tc, ok := trace.Extract(r.Header)
if ok {
    outReq = outReq.WithContext(trace.ContextWithTraceContext(outReq.Context(), tc))
    trace.Inject(outReq.Header, tc)
}
```

Use `trace.NewTraceContext(sampled)` to start a new root trace,
`trace.TraceContextFromContext(ctx)` to read one back, and
`trace.ParseTraceparent` to parse a single header value.

The tracer middleware extracts the incoming context before calling
`Tracer.Start`. Implementations should read it in `Start` and use it as the
parent of the request span:

```go
func (t *MyTracer) Start(ctx context.Context, name string, opts ...trace.SpanOption) (context.Context, trace.Span) {
    parent, _ := trace.TraceContextFromContext(ctx)
    span := newSpan(name, parent) // same trace ID, parent.TraceID
    return trace.ContextWithSpan(ctx, span), span
}
```

The OpenTelemetry adapter in zerohttp-contrib does this automatically, so an
incoming `traceparent` produces a child span instead of a new root trace.

## Spans in handlers

```go
app.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    span := trace.SpanFromContext(r.Context())
    span.SetAttributes(
        trace.String("user.id", userID),
        trace.String("db.operation", "select"),
    )

    if err != nil {
        span.RecordError(err)
        span.SetStatus(trace.CodeError, "database error")
    }

    return zh.Render.JSON(w, http.StatusOK, user)
}))
```

Attribute helpers include `String`, `Int`, `Int64`, `Float64`, and `Bool`. `WithAttributes` and `WithErrorAttributes` pass attributes through span options.

## OpenTelemetry

Implement `trace.Tracer` by wrapping an OpenTelemetry tracer, or use the
[OpenTelemetry adapter](https://alexferl.github.io/zerohttp-contrib/docs/middleware/tracer/)
in `zerohttp-contrib/middleware/tracer`, which provides `NewGRPCDefault` and
OTLP span export.

## API reference

[`trace` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/trace)
