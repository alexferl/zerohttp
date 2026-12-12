---
title: Request Body Size
weight: 270
---

Request body size limiting middleware.

## Usage

```go
// Limit to 1MB (default)
app.Use(requestbodysize.New())
```

## Behavior

A request that declares a `Content-Length` above `MaxBytes` is rejected with
413 before the body is read, and the response sets `Connection: close` so the
client stops uploading. Requests with an unknown length, such as chunked
bodies, are limited while reading; the handler receives an
`*http.MaxBytesError` from the body.

The `request_body_size_rejected_total` metric increments whenever the limit is
reached, including when the handler ignores the read error and writes a
different status.

## Configuration

| Field | Default | Description |
|---|---|---|
| `MaxBytes` | 1MB | MaxBytes is the maximum request body size in bytes. A zero value uses the default; a negative value panics. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip body size limiting. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where body size limiting is explicitly applied. If set, body size limiting will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, body size limiting applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
