---
title: Content Encoding
weight: 80
---

Content-Encoding validation middleware for [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) content codings.

## Usage

```go
// Accept specific encodings
app.Use(contentencoding.New(contentencoding.Config{
    Encodings: []string{"gzip", "deflate", "br"},
}))
```

Every coding in the request `Content-Encoding` header must be configured.
`identity` means no transformation and is always allowed, including when
`Encodings` is empty. Requests with a body that use any other unconfigured
coding receive 415 Unsupported Media Type.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Encodings` | [gzip, deflate] | Encodings is a list of allowed content encodings (gzip, deflate, br, etc.). The identity encoding is always allowed. An explicit empty list allows only identity. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip content encoding validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where content encoding validation is explicitly applied. If set, validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
