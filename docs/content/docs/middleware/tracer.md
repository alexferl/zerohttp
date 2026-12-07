---
title: Tracer
weight: 350
---

Distributed tracing middleware. Propagates [W3C Trace Context](https://www.w3.org/TR/trace-context/).

## Usage

```go
app.Use(tracer.New(tracer.Config{
    Tracer: otel.Tracer("myapp"),
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `TracerField` | - |  |
| `ExcludedPaths` | [] | ExcludedPaths is a list of paths that should not be traced. Requests to these paths will not create spans. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where tracing is explicitly applied. If set, tracing will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, tracing applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `SpanNameFormatter` | nil | SpanNameFormatter is a custom function to generate span names. If nil, the default formatter is used (returns "{method} {path}"). |
