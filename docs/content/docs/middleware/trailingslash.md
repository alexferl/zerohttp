---
title: Trailing Slash
weight: 360
---

Trailing slash normalization middleware.

## Usage

```go
// Remove trailing slashes (default)
app.Use(trailingslash.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Action` | RedirectAction | Action to take when trailing slash doesn't match preference. |
| `PreferTrailingSlash` | false | PreferTrailingSlash determines if URLs should have trailing slashes. |
| `RedirectCode` | 301 (Moved Permanently) | RedirectCode for redirects. |
