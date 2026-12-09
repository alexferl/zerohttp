---
title: No Cache
weight: 220
---

Cache-busting middleware. Sets headers consistent with [RFC 9111](https://www.rfc-editor.org/rfc/rfc9111.html).

## Usage

```go
// Apply to all routes
app.Use(nocache.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Headers` | no-cache headers (Expires, Cache-Control, Pragma, X-Accel-Expires) | Headers to set for no-cache. |
| `ETagHeaders` | ETag-related headers | ETagHeaders are headers to delete. |
| `ExcludedPaths` | none | Paths that skip no-cache handling |
| `IncludedPaths` | none | If set, only these paths are processed |

`ExcludedPaths` and `IncludedPaths` accept exact paths, prefixes ending in `/`,
and wildcards ending in `*`. Setting both panics. Use them when the middleware
is installed globally and must not affect static assets:

```go
app.Use(nocache.New(nocache.Config{
    IncludedPaths: []string{"/api/"},
}))
```
