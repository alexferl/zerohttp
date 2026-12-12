---
title: Trailing Slash
weight: 360
---

Trailing slash normalization middleware.

## Usage

```go
// Remove trailing slashes (default)
app.Use(trailingslash.New())

// Add trailing slashes
app.Use(trailingslash.New(trailingslash.Config{
    Action:              trailingslash.AppendAction,
    PreferTrailingSlash: true,
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Action` | RedirectAction | Action to take when the trailing slash does not match the preference: `RedirectAction`, `StripAction`, or `AppendAction`. Unknown actions panic. |
| `PreferTrailingSlash` | false | Whether canonical URLs have trailing slashes. |
| `RedirectCode` | 308 (Permanent Redirect) | Redirect status code. Must be one of 301, 302, 303, 307, or 308. 308 preserves the request method for non-GET requests. |
| `ExcludedPaths` | [] | Paths that skip trailing slash handling. Cannot be combined with `IncludedPaths`. |
| `IncludedPaths` | [] | Paths where trailing slash handling applies. Cannot be combined with `ExcludedPaths`. |

## Actions

- `RedirectAction` redirects to the canonical URL.
- `StripAction` removes the trailing slash and continues to the handler.
- `AppendAction` adds the trailing slash and continues to the handler.

Path changes update both `URL.Path` and `URL.RawPath`, so encoded characters
such as `%2F` keep their spelling. Unknown actions and unsupported redirect
codes panic at construction.
