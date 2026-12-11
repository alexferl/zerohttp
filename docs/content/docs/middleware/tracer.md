---
title: Tracer
weight: 350
---

Distributed tracing middleware. Propagates [W3C Trace Context](https://www.w3.org/TR/trace-context/).

The middleware validates an incoming `traceparent`/`tracestate`, stores the
context in the request before starting the span, and records `trace.id`,
`span.parent_id`, and `trace.sampled` attributes. Tracer implementations should
read it with `trace.TraceContextFromContext(ctx)` in `Start` and use it as the
parent of the request span. The OpenTelemetry adapter does this automatically,
so an incoming traceparent produces a child span rather than a new root trace.
`trace.SpanFromContext` returns a no-op span rather than nil when tracing is
disabled, so handler code can use it unconditionally.

## Usage

Set the tracer implementation on the server config; `zh.New` installs the middleware automatically:

```go
app := zh.New(zh.Config{
    Tracer: tracer.Config{TracerField: myTracer},
})
```

Or install it manually with `app.Use(tracer.New(tracer.Config{TracerField: myTracer}))`. Do not combine both, or each request will produce duplicate spans.

## Configuration

| Field | Default | Description |
|---|---|---|
| `TracerField` | - | Tracer implementation. Setting it in `zh.Config.Tracer` makes `zh.New` install the middleware automatically. |
| `ExcludedPaths` | [] | ExcludedPaths is a list of paths that should not be traced. Requests to these paths will not create spans. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where tracing is explicitly applied. If set, tracing will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, tracing applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `SpanNameFormatter` | nil | SpanNameFormatter is a custom function to generate span names. If nil, the default formatter is used (returns "{method} {path}"). |
