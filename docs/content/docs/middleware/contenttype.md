---
title: Content Type
weight: 90
---

Content-Type validation middleware for [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) representation metadata and [RFC 6838](https://www.rfc-editor.org/rfc/rfc6838.html) media types.

## Usage

```go
// Accept only JSON
app.Use(contenttype.New(contenttype.Config{
    AllowedTypes: []string{"application/json"},
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `ContentTypes` | [application/json, application/x-www-form-urlencoded, multipart/form-data] | ContentTypes is a list of allowed content types. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip content type validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where content type validation is explicitly applied. If set, validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
