---
title: Compression
weight: 60
---

Response compression middleware. Content codings follow [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html).

## Usage

```go
// Use defaults (gzip, level 6)
app.Use(compress.New())
```

## Negotiation

The `Accept-Encoding` header is parsed with quality values. The supported coding
with the highest quality wins; equal qualities follow `Algorithms` order. A
coding with `q=0` is a refusal and is never selected, even when a wildcard range
would otherwise accept it.

If the client refuses every supported coding and also refuses `identity` (for
example `Accept-Encoding: gzip;q=0, deflate;q=0, identity;q=0` or
`Accept-Encoding: *;q=0`), the middleware responds with 406 Not Acceptable.
When the client accepts no supported coding but accepts identity, the response
is sent uncompressed. A missing `Accept-Encoding` header accepts any coding, and
the middleware chooses identity.

Responses whose content type is eligible for compression include
`Vary: Accept-Encoding`, whether or not the client accepted a coding, so caches
key on the header. Content types are matched case-insensitively and
Content-Type parameters are ignored. Bodyless statuses such as 204, 205, and 304
are never compressed; a 304 still carries `Vary`.

`deflate` uses the zlib format (RFC 1950) wrapping DEFLATE data (RFC 1951), as
required by HTTP.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Level` | 6 | Level is the compression level. Built-in gzip and deflate accept 1-9, -1 (default compression), and -2 (Huffman only). New panics if an encoder rejects the level. |
| `Types` | common text types (HTML, CSS, JS, JSON, XML, SVG) | Types are MIME types to compress. Matching is case-insensitive. |
| `Algorithms` | [Gzip, Deflate] | Algorithms are compression algorithms to support. The order determines precedence when the client accepts multiple encodings with equal quality - earlier algorithms are preferred over later ones. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip compression. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where compression is explicitly applied. If set, compression will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, compression applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `Providers` | nil (use only built-in gzip/deflate) | Providers are optional custom compression providers. If set, the providers' encoders will be used in addition to built-in gzip/deflate. This allows users to add Brotli, zstd, or other algorithms without core dependencies. |

Brotli and Zstd providers are available in
[`zerohttp-contrib`](https://alexferl.github.io/zerohttp-contrib/docs/middleware/compress/).
