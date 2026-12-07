---
title: Deprecation
weight: 120
---

Middleware for announcing deprecated resources. Emits [RFC 9745](https://www.rfc-editor.org/rfc/rfc9745.html) Deprecation, [RFC 8594](https://www.rfc-editor.org/rfc/rfc8594.html) Sunset, and [RFC 8288](https://www.rfc-editor.org/rfc/rfc8288.html) Link headers.

## Usage

```go
app.GET("/v1/users", listUsersV1,
    deprecation.New(deprecation.Config{
        Deprecation: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
        Sunset:      time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
        Link:        "https://example.com/deprecations/v1-users",
    }),
)
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Deprecation` | zero | Deprecation is when the resource was deprecated. A zero value omits the Deprecation header. The header value is a Structured Field Date. |
| `Sunset` | zero | Sunset is when the resource is expected to become unavailable. A zero value omits the Sunset header. The header value is an HTTP-date. |
| `Link` | "" | Link is an optional URL with more information about the deprecation. When set, a Link header with rel="deprecation" is added. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where the headers are explicitly applied. If set, headers are only added to paths matching these patterns. Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedFunc` | - | ExcludedFunc is a custom function to determine if headers should be skipped for a request. |
