---
title: Media Type
weight: 200
---

Media type negotiation and validation middleware. Negotiation follows [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html); media types follow [RFC 6838](https://www.rfc-editor.org/rfc/rfc6838.html).

## Usage

```go
// Accept only specific vendor types
app.Use(mediatype.New(mediatype.Config{
    AllowedTypes: []string{"application/vnd.api+json"},
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `AllowedTypes` | [] (no validation, allows any) | AllowedTypes is a list of allowed media type patterns. Supports wildcards (*) and suffix matching (+json, +xml, etc.). Examples: - "application/vnd.api+json" - exact vendor type - "application/*+json" - any JSON-based media type - "application/vnd.company.*+json" - vendor types with wildcards |
| `DefaultType` | "" | DefaultType is the media type to use when the client accepts any type (*/*) or when no Accept header is provided. This value is set as the Accept header on the request, allowing handlers to perform content negotiation. If empty, the Accept header is left as-is. |
| `ValidateContentType` | false | ValidateContentType also validates the request Content-Type header. When true, both Accept and Content-Type must match AllowedTypes. |
| `ResponseTypeHeader` | "" | ResponseTypeHeader is the response header name to set with the effective media type. e.g. "X-App-Media-Type" |
| `ResponseTypeFunc` | - | ResponseTypeFunc transforms the negotiated media type into the response header value. The negotiated type is either the client's requested type (if matched) or DefaultType. If nil, the negotiated type is used as-is. Use VendorShortType to extract short identifiers from vendor types: "application/vnd.app.v1+json" -> "app.v1" Or provide a custom function for different formatting: ResponseTypeFunc: func(t string) string { return "version=" + t } // "application/vnd.app.v1+json" -> "version=application/vnd.app.v1+json" |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip media type validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where media type validation is explicitly applied. If set, validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
