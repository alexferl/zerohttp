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

    params := req.Request.Params().Defaults()
    items, total := fetchItems(params.Offset(), params.PerPage)

    params.WriteHeaders(w, r.URL, total)
    return zh.Render.JSON(w, http.StatusOK, items)
}))
```

`zh.B.Query` binds `page` and `per_page` and validates them with `omitempty,min=1`.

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

`Offset`, `LimitSkip`, and `TotalPages` apply the same defaults as `Defaults`.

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

| Variable | Default | Description |
|---|---|---|
| `DefaultPerPage` | 25 | Page size when `per_page` is absent |
| `DefaultMaxPerPage` | 100 | Upper bound for `per_page` |

Both are package variables and can be changed at startup to match your API.

## API reference

[`pagination` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/pagination)
