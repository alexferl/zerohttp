---
title: Content Type
weight: 90
---

Content-Type validation middleware for [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) representation metadata and [RFC 6838](https://www.rfc-editor.org/rfc/rfc6838.html) media types.

## Usage

```go
// Accept only JSON
app.Use(contenttype.New(contenttype.Config{
    ContentTypes: []string{"application/json"},
}))

// Accept a family of types
app.Use(contenttype.New(contenttype.Config{
    ContentTypes: []string{"application/*", "text/plain"},
}))
```

Requests with a body must carry a syntactically valid, concrete `Content-Type`
that matches one of the configured patterns. A missing, malformed, or wildcard
`Content-Type` is rejected with 415, as is a concrete type that no pattern
matches. Content-Type parameters such as `charset` and `boundary` are ignored
during matching. Requests without a body are not validated.

Patterns support `*` wildcards in the type or subtype, including suffix forms
such as `application/*+json`.

Rejected requests receive a 415 Unsupported Media Type Problem Details
response. The `supportedTypes` extension lists every configured media range,
matching the rejection format used by the other negotiation middleware.

## Configuration

| Field | Default | Description |
|---|---|---|
| `ContentTypes` | [application/json, application/x-www-form-urlencoded, multipart/form-data] | ContentTypes is a list of allowed content types. Each entry may be a concrete media type or a wildcard pattern such as "application/*", "application/*+json", or "*/*". Parameters are ignored when matching. An explicit empty list rejects every request that carries a body. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip content type validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where content type validation is explicitly applied. If set, validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
