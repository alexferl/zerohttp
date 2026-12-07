---
title: ETag
weight: 140
---

ETag generation and validation middleware for [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) conditional requests.

## Usage

```go
// Use defaults (MD5-based ETags)
app.Use(etag.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Algorithm` | FNV | Algorithm selects the hashing function. |
| `Weak` | false | Weak determines if ETags should be prefixed with "W/". Use a pointer to distinguish between "not set" and "explicitly set to false". |
| `MaxBufferSize` | 1MB | MaxBufferSize is the maximum response body size to buffer for ETag generation. |
| `SkipStatusCodes` | error status codes (4xx, 5xx, redirects) | SkipStatusCodes contains status codes that should not have ETags generated. |
| `SkipContentTypes` | [text/event-stream] | SkipContentTypes contains content types that should not have ETags generated. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip ETag generation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where ETag generation is explicitly applied. If set, ETag will only be generated for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, ETag applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedFunc` | - | ExcludedFunc is a custom function to determine if ETag generation should be skipped for a request |
