---
title: ETag
weight: 140
---

ETag generation and validation middleware for [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) conditional requests.

## Usage

```go
// Use defaults (FNV-based ETags)
app.Use(etag.New())

// Use weak ETags
app.Use(etag.New(etag.Config{Weak: new(true)}))
```

The middleware buffers `GET` and `HEAD` responses and generates an ETag from
the bytes that will be sent.

`If-None-Match` uses weak comparison and produces `304 Not Modified` when it
matches. `If-Match` uses strong comparison as required by RFC 9110; a weak
validator never satisfies it, and a mismatch produces `412 Precondition Failed`
without a `Content-Length` header or a body.

### Conditional writes

Unsafe methods such as `PUT`, `PATCH`, and `DELETE` are not buffered. A
middleware cannot know the current representation's validator before the
handler runs, so checking `If-Match` after a mutation would be too late. The
handler must enforce conditional writes before mutating state.

### Ranges

`GET` and `HEAD` responses with a `Range` header are served as `206 Partial
Content` when the buffered representation is available and `If-Range` allows it.
`If-Range` accepts a strong entity tag or a date that is equal to or later than
the response's `Last-Modified` header. Weak tags, stale dates, and missing
`Last-Modified` headers fall back to the full `200` response. Unsatisfiable
ranges produce `416 Range Not Satisfiable` with `Content-Range: bytes */N`.
Multiple ranges are not supported and fall back to the full representation.

### Streaming and HEAD

A `Flush` commits the response without an ETag because the complete
representation is no longer available; hashing only the flushed prefix would
produce a validator for the wrong bytes.

A `HEAD` response whose handler writes the GET body receives the same content
ETag as `GET`. A `HEAD` handler that writes no body receives a weak ETag derived
from the response metadata. Write the same body as `GET` when an exact validator
is required.

### Middleware order

Place this middleware before compression (`etag` outer) so the ETag covers the
bytes actually sent after content encoding. When compression is outside, the
ETag describes the uncompressed representation while the response is compressed.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Algorithm` | FNV | Algorithm selects the hashing function. |
| `Weak` | false | Weak determines if ETags should be prefixed with "W/". Use a pointer to distinguish between "not set" and "explicitly set to false". |
| `MaxBufferSize` | 1MB | MaxBufferSize is the maximum response body size to buffer for ETag generation. Nil uses the default; an explicit 0 buffers without limit; a negative value panics. |
| `SkipStatusCodes` | error status codes (4xx, 5xx, redirects) | SkipStatusCodes contains status codes that should not have ETags generated. |
| `SkipContentTypes` | [text/event-stream] | SkipContentTypes contains content types that should not have ETags generated. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip ETag generation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where ETag generation is explicitly applied. If set, ETag will only be generated for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, ETag applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedFunc` | - | ExcludedFunc is a custom function to determine if ETag generation should be skipped for a request |
