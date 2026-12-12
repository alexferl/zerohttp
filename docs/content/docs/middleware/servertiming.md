---
title: Server Timing
weight: 320
---

Server-Timing response header middleware per the [W3C Server Timing](https://www.w3.org/TR/server-timing/) specification.

## Usage

```go
app.Use(servertiming.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `IncludeTotal` | true | IncludeTotal adds a "total" metric measuring the time spent in the handler chain. Use a pointer to distinguish between "not set" and "explicitly set to false". |
| `MaxBufferSize` | 1MB | Maximum response body bytes buffered so the Server-Timing header can include metrics recorded during the handler. When the response exceeds this size, the header is finalized with the metrics collected so far and the remaining body passes through. Nil uses the default; an explicit 0 buffers without limit; a negative value panics. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip timing. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where timing is explicitly applied. If set, timing only applies to paths matching these patterns. Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedFunc` | - | ExcludedFunc is a custom function to determine if timing should be skipped for a request. |
