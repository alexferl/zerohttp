---
title: Rate Limiting
weight: 240
---

The `ratelimit` middleware limits requests per client using a token bucket,
sliding window, or fixed window. The `RateLimit-*` headers follow the
[IETF RateLimit draft](https://datatracker.ietf.org/doc/draft-ietf-httpapi-ratelimit-headers/).

```go
import "github.com/alexferl/zerohttp/middleware/ratelimit"

app.Use(ratelimit.New(ratelimit.Config{
    Rate:      100,
    Window:    time.Minute,
    Algorithm: ratelimit.TokenBucket,
}))
```

Requests over the limit receive `429 Too Many Requests` and a
`Retry-After` header.

## Algorithms

| Constant | Behavior |
|---|---|
| `ratelimit.TokenBucket` | Smooths bursts; default |
| `ratelimit.SlidingWindow` | Enforces the limit over a rolling window |
| `ratelimit.FixedWindow` | Resets the count at fixed intervals |

## Keys

The default key is the client IP. Use a different key, such as an API key or
user ID, with `KeyExtractor`:

```go
ratelimit.New(ratelimit.Config{
    KeyExtractor: func(r *http.Request) string {
        return r.Header.Get("X-API-Key")
    },
})
```

## Headers

`RateLimit-*` headers are sent by default. Choose the style with `HeaderStyle`:

- `ratelimit.HeaderStyleStandard`: `RateLimit-Limit`, `RateLimit-Remaining`,
  `RateLimit-Reset`
- `ratelimit.HeaderStyleLegacy`: `X-RateLimit-*`
- `ratelimit.HeaderStyleBoth`: both sets

## Configuration

| Field | Default | Description |
|---|---|---|
| `Rate` | `100` | Requests per window |
| `Window` | `1m` | Window duration |
| `Algorithm` | `TokenBucket` | Limiting algorithm |
| `KeyExtractor` | client IP | Function returning the limit key |
| `StatusCode` | `429` | Status returned when limited |
| `Message` | `Rate limit exceeded` | Error message |
| `IncludeHeaders` | `true` | Send rate limit headers |
| `HeaderStyle` | `standard` | Header set to send |
| `PolicyName` | `default` | Name in `RateLimit-Policy` |
| `Store` | in-memory | Custom storage backend |
| `MaxKeys` | `10000` | Key limit for the default store |
| `ExcludedPaths` | none | Paths that skip limiting |
| `IncludedPaths` | none | If set, only these paths are limited |

## Distributed limiting

The default store is in-memory and per-process. Implement `ratelimit.Store` to
share limits across instances:

```go
type Store interface {
    CheckAndRecord(ctx context.Context, key string, now time.Time) (bool, int, time.Time)
    Close() error
}
```

A Redis-backed store is available in
[`zerohttp-contrib`](https://alexferl.github.io/zerohttp-contrib/docs/middleware/ratelimit/).
