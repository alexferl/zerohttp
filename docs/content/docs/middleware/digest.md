---
title: Digest
weight: 130
---

Content-Digest and Repr-Digest middleware ([RFC 9530](https://www.rfc-editor.org/rfc/rfc9530.html)).

## Usage

```go
app.Use(digest.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Algorithms` | [SHA256] | Algorithms is the ordered list of digest algorithms to compute. Unknown algorithms are ignored. |
| `Fields` | [ContentDigest, ReprDigest] | Fields is the ordered list of digest headers to send. Unknown fields are ignored. |
| `MaxBufferSize` | 1MB | MaxBufferSize is the maximum response body size to buffer so the digest can be computed before the response is written. Responses larger than this are sent without digest headers. Nil uses the default; an explicit 0 buffers without limit; a negative value panics. |
| `SkipStatusCodes` | 204, 304 | SkipStatusCodes contains status codes that should not have digest headers generated. |
| `SkipContentTypes` | [text/event-stream] | SkipContentTypes contains content types that should not have digest headers generated. Content type parameters are ignored and matching is case-insensitive. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip digest generation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where digest generation is explicitly applied. If set, digests are only generated for paths matching these patterns. Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedFunc` | - | ExcludedFunc is a custom function to determine if digest generation should be skipped for a request. |
