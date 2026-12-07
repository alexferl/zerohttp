---
title: No Cache
weight: 220
---

Cache-busting middleware. Sets headers consistent with [RFC 9111](https://www.rfc-editor.org/rfc/rfc9111.html).

## Usage

```go
// Apply to all routes
app.Use(nocache.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Headers` | no-cache headers (Expires, Cache-Control, Pragma, X-Accel-Expires) | Headers to set for no-cache. |
| `ETagHeaders` | ETag-related headers | ETagHeaders are headers to delete. |
