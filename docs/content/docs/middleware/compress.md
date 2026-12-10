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

## Configuration

| Field | Default | Description |
|---|---|---|
| `Level` | 6 | Level is the compression level (1-9 for gzip/deflate). |
| `Types` | common text types (HTML, CSS, JS, JSON, XML, SVG) | Types are MIME types to compress. |
| `Algorithms` | [Gzip, Deflate] | Algorithms are compression algorithms to support. The order determines precedence when the client accepts multiple encodings - earlier algorithms are preferred over later ones. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip compression. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where compression is explicitly applied. If set, compression will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, compression applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `Providers` | nil (use only built-in gzip/deflate) | Providers are optional custom compression providers. If set, the providers' encoders will be used in addition to built-in gzip/deflate. This allows users to add Brotli, zstd, or other algorithms without core dependencies. |

Brotli and Zstd providers are available in
[`zerohttp-contrib`](https://alexferl.github.io/zerohttp-contrib/docs/middleware/compress/).
