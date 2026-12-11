---
title: API Versioning
weight: 140
---

`versioning` negotiates an API version from the path, the `API-Version` header, or a vendor media type in `Accept`, then rewrites the request path before routing.

## Setup

Install the middleware with `app.Pre` so it runs before routing:

```go
v := versioning.New(versioning.Config{
    Current: "v2",
    Versions: []versioning.Version{
        {Name: "v1"},
        {Name: "v2"},
    },
})

app := zh.New()
app.Pre(v.Middleware())

v1 := v.Group(app, "v1")
v1.GET("/users", listUsersV1)

v2 := v.Group(app, "v2")
v2.GET("/users", listUsersV2)
```

Paths stay public as written in the router (`/v1/users`); the middleware maps a request without a version to the selected version internally.

## Negotiation order

1. A version in the path always wins.
2. The `API-Version` request header.
3. A vendor media type in `Accept`, when `MediaType` is configured.
4. `Current`.

When the path has no version, the middleware rewrites it before routing. `OriginalPath(r)` returns the path the client requested, for logging and signed URL validation. Redirect `Location` headers are rewritten back to the public path.

Header negotiation adds `Vary: API-Version`. Media type negotiation adds `Vary: Accept` and rewrites JSON responses that carry a body to the negotiated vendor media type, preserving parameters such as `charset`. Informational responses, `204 No Content`, `205 Reset Content`, and `304 Not Modified` are left unchanged. Problem Details keep `application/problem+json`.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Current` | required | Version used when none is selected; must exist in `Versions` |
| `Versions` | required | Registered versions |
| `Header` | `API-Version` | Request header for negotiation |
| `DisableHeader` | false | Disable header negotiation |
| `MediaType` | empty (disabled) | Vendor media type template with one `{version}` placeholder |
| `ErrorHandler` | nil (Problem Details) | Handle negotiation failures |
| `ExcludedPaths` | nil | Unversioned paths, such as health checks, metrics, and OpenAPI |

`ExcludedPaths` supports exact matches, prefixes ending in `/`, and wildcards ending in `*`. `New` panics on invalid configuration.

Version names are normalized to lower case and gain a leading `v` when missing. The normalized name may contain only letters, digits, dots, hyphens, and underscores after the leading `v`, and it may be at most 64 characters. `New` panics on names such as `v1?x`, `v1 beta`, or `..`.

## Statuses

| Situation | Status |
|---|---|
| Unsupported `API-Version` value | `400 Bad Request` |
| No acceptable vendor media type | `406 Not Acceptable` |
| Retired version | `410 Gone` |

All three use a Problem Details body by default, or `Config.ErrorHandler` when set.

## Static files

`Static` and `StaticDir` serve at the root and are not scoped to the version prefix. Register them once, and include their paths in `ExcludedPaths` when version negotiation should not rewrite them. `Files` and `FilesDir` do honor the version prefix.

## Deprecation and retirement

```go
Versions: []versioning.Version{
    {
        Name: "v1",
        Deprecation: versioning.Deprecation{
            Since:  time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
            Sunset: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
            Link:   "https://example.com/migrate-v2",
        },
        Successor: "/v2",
    },
    {Name: "v2", Retired: false},
}
```

Deprecated versions get `Deprecation`, `Sunset`, and `Link` headers on every response, including 404, 405, and automatic OPTIONS responses. Retired versions return `410 Gone`, still with the successor link when configured.

## Media type negotiation

```go
MediaType: "application/vnd.example.{version}+json"
```

A request with `Accept: application/vnd.example.v2+json` selects `v2` when the path carries no version. Unsupported media types return `406 Not Acceptable` through the configured error handler.

## API reference

[`versioning` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/versioning)
