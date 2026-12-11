---
title: Pagination
weight: 80
---

`pagination` handles offset pagination for list endpoints: binding `page` and `per_page`, computing offsets, and writing standard response headers.

## Usage

Embed `pagination.Request` in your request struct:

```go
type ListRequest struct {
    pagination.Request
    Search string `query:"search"`
}

app.GET("/items", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    var req ListRequest
    if err := zh.B.Query(r, &req); err != nil {
        return err
    }

    limit, skip := req.Params().LimitSkip()
    items, total := fetchItems(limit, skip)

    req.Params().WriteHeaders(w, r.URL, total)
    return zh.Render.JSON(w, http.StatusOK, items)
}))
```

`zh.B.Query` binds `page` and `per_page` and validates them with `omitempty,min=1`.

Defaults and limits are applied inside `LimitSkip`, `Headers`, `WriteHeaders`, and the other calculation methods, so the query values and response headers always agree. Calling `Defaults` explicitly is optional.

## Custom defaults

Use `Config` for per-handler defaults instead of changing package state:

```go
cfg := pagination.Config{PerPage: 50, MaxPerPage: 200}

limit, skip := cfg.LimitSkip(req.Params())
cfg.WriteHeaders(w, r.URL, req.Params(), total)
```

`Config` is a value, so it is safe to share across concurrent requests.

## Parameters

`Params` holds `Page` and `PerPage`. Its methods:

| Method | Returns |
|---|---|
| `Defaults()` | Params with defaults and limits applied |
| `Offset()` | Database skip offset |
| `LimitSkip()` | `(limit, skip)` for queries |
| `TotalPages(total)` | Number of pages for a total item count |
| `Headers(total)` | `ResponseHeaders` without writing |
| `WriteHeaders(w, u, total)` | Sets all response headers |

Every method applies the same defaults and limits. `WriteHeaders` skips the `Link` header when the URL is nil instead of panicking.

The `Config` methods take the params as an argument: `Config.Defaults(params)`, `Config.Offset(params)`, `Config.LimitSkip(params)`, `Config.TotalPages(params, total)`, `Config.Headers(params, total)`, and `Config.WriteHeaders(w, u, params, total)`.

## Response headers

`WriteHeaders` sets:

| Header | Value |
|---|---|
| `X-Total` | Total items |
| `X-Total-Pages` | Total pages |
| `X-Page` | Current page |
| `X-Per-Page` | Items per page |
| `X-Prev-Page` | Previous page, when present |
| `X-Next-Page` | Next page, when present |
| `Link` | RFC 5988 links for first, prev, next, and last |

## Defaults

| Constant | Value | Description |
|---|---|---|
| `DefaultPerPage` | 25 | Page size when `per_page` is absent |
| `DefaultMaxPerPage` | 100 | Upper bound for `per_page` |

They are constants. Use `pagination.DefaultConfig()` for the zero-value defaults, or `pagination.Config{PerPage: ..., MaxPerPage: ...}` to customize a handler. A zero `Config` uses the constants.

## API reference

[`pagination` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/pagination)
