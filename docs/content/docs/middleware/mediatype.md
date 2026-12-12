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

## Negotiation

The `Accept` header is parsed with quality values. A range with `q=0` is a
refusal, so `Accept: application/json;q=0` returns 406 when JSON is the only
allowed type. When several allowed types are acceptable, the highest quality
wins. Client order breaks ties for types the client named explicitly; otherwise
the order of `AllowedTypes` is used.

The negotiated type is always concrete. A client wildcard such as
`application/*` selects the first acceptable concrete allowed type; it is never
echoed into the response type header.

When the client accepts any type (`*/*`) or sends no `Accept` header,
`DefaultType` is used if it is set and acceptable to the client. `DefaultType`
must be a concrete media type that matches `AllowedTypes` when that list is set;
`New` panics otherwise.

An empty `AllowedTypes` disables Accept validation but leaves `DefaultType`,
`ResponseTypeHeader`, and `ValidateContentType` enabled.

## Content-Type validation

When `ValidateContentType` is true, a request with a body must carry a
syntactically valid, concrete `Content-Type`, otherwise it receives 415
Unsupported Media Type. When `AllowedTypes` is set, the type must also match one
of the patterns; when `AllowedTypes` is empty, any valid type is accepted.

## Rejections

406 and 415 responses use RFC 9457 problem details. The configured media ranges
are listed in the `supportedTypes` extension of the body. The middleware does
not set an `Accept` response header, because `Accept` is defined for requests
only.

## Configuration

| Field | Default | Description |
|---|---|---|
| `AllowedTypes` | [] (no Accept validation, allows any) | AllowedTypes is a list of allowed media type patterns. Supports wildcards (*) and suffix matching (+json, +xml, etc.). Examples: - "application/vnd.api+json" - exact vendor type - "application/*+json" - any JSON-based media type - "application/vnd.company.*+json" - vendor types with wildcards. The Accept header is validated against these patterns using the client's quality values; q=0 ranges are refusals. An empty list disables Accept validation but leaves the other features enabled. |
| `DefaultType` | "" | DefaultType is the media type to use when the client accepts any type (*/*) or when no Accept header is provided, unless the client also refuses that type with q=0. It is set as the Accept header on the request when the client expressed no concrete preference, allowing handlers to perform content negotiation. It must be a concrete media type that matches AllowedTypes when that list is set; New panics otherwise. If empty, the Accept header is left as-is and the negotiated response type falls back to the first allowed concrete type. |
| `ValidateContentType` | false | ValidateContentType also validates the request Content-Type header. When true, a request with a body must carry a syntactically valid, concrete Content-Type. When AllowedTypes is set, the type must also match one of the allowed patterns; when AllowedTypes is empty, any valid type is accepted. |
| `ResponseTypeHeader` | "" | ResponseTypeHeader is the response header name to set with the effective media type. e.g. "X-App-Media-Type" |
| `ResponseTypeFunc` | - | ResponseTypeFunc transforms the negotiated media type into the response header value. The negotiated type is the highest-quality allowed type the client accepts, or DefaultType when the client accepts any type. The implicit default is a concrete type, never a client wildcard. If nil, the negotiated type is used as-is. Use VendorShortType to extract short identifiers from vendor types: "application/vnd.app.v1+json" -> "app.v1" Or provide a custom function for different formatting: ResponseTypeFunc: func(t string) string { return "version=" + t } // "application/vnd.app.v1+json" -> "version=application/vnd.app.v1+json" |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip media type validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where media type validation is explicitly applied. If set, validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
