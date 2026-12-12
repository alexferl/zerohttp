---
title: Content Charset
weight: 70
---

Content-Type charset validation middleware for [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) representation metadata.

## Usage

```go
// Accept only UTF-8
app.Use(contentcharset.New(contentcharset.Config{
    Charsets: []string{"utf-8"},
}))
```

Requests whose `Content-Type` charset is not allowed receive 415 Unsupported
Media Type. The allowed charsets are listed in the `allowedCharsets` extension
of the problem details body. No `Accept-Post` header is sent, because
`Accept-Post` describes media types rather than charsets.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Charsets` | ["utf-8", ""] | Charsets is a list of allowed character encodings. An empty string allows requests with no charset specified. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip charset validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where charset validation is explicitly applied. If set, validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
