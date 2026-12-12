---
title: Rate Limiting
weight: 240
---

The `ratelimit` middleware limits requests per client using a token bucket,
sliding window, or fixed window. The `RateLimit` and `RateLimit-Policy`
headers follow the current
[IETF RateLimit draft](https://datatracker.ietf.org/doc/draft-ietf-httpapi-ratelimit-headers/).

```go
import "go.zerohttp.dev/zerohttp/v2/middleware/ratelimit"

app.Use(ratelimit.New(ratelimit.Config{
    Rate:      100,
    Window:    time.Minute,
    Algorithm: ratelimit.TokenBucket,
}))
```

Requests over the limit receive `429 Too Many Requests` with a `Retry-After`
header. `Retry-After` is rounded up to at least one second.

`Rate` and `Window` must be positive, and the configured algorithm must be one
of the constants below. `New` panics for invalid configuration.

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

Keys longer than 256 bytes are replaced with their SHA-256 digest before they
reach the store, so long client-controlled values cannot grow store memory
without bound.

Metric labels use hashed keys and are capped at 1000 distinct values. Keys
beyond the cap share the `other` label, so raw client keys never appear in
metrics and label cardinality is bounded.

## Store errors

By default the middleware fails closed when the store returns an error and
responds with `503 Service Unavailable`, which is distinguishable from a `429`
denial. Set `FailOpen` to serve the request when the store is unavailable.

## Headers

Standard headers are sent by default. Choose the style with `HeaderStyle`:

- `ratelimit.HeaderStyleStandard`: `RateLimit-Policy` (for example
  `"default";q=100;w=60`) and `RateLimit` (for example
  `"default";a=95;w=60`). `q` is the quota, `a` is the quota available when
  the response was generated, and `w` is the window in seconds.
- `ratelimit.HeaderStyleLegacy`: `X-RateLimit-*`
- `ratelimit.HeaderStyleBoth`: both sets

The fields from drafts before -07 (`RateLimit-Limit`, `RateLimit-Remaining`,
and `RateLimit-Reset`) are not emitted, so a response never mixes two draft
revisions. Use the legacy `X-RateLimit-*` headers if you need the older
fields.

Headers are skipped when the client explicitly accepts `text/event-stream`, so
they do not interfere with SSE responses.

Background cache refreshes are not rate limited and do not consume a client's
quota.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Rate` | `100` | Requests per window; must be positive |
| `Window` | `1m` | Window duration; must be positive |
| `Algorithm` | `TokenBucket` | Limiting algorithm |
| `KeyExtractor` | client IP | Function returning the limit key |
| `StatusCode` | `429` | Status returned when limited |
| `Message` | `Rate limit exceeded` | Error message |
| `IncludeHeaders` | `true` | Send rate limit headers |
| `HeaderStyle` | `standard` | Header set to send |
| `PolicyName` | `default` | Name in `RateLimit-Policy` |
| `Store` | in-memory | Custom storage backend |
| `MaxKeys` | `10000` | Key limit for the default store; `0` is unlimited |
| `FailOpen` | `false` | Allow requests when the store fails |
| `ExcludedPaths` | none | Paths that skip limiting |
| `IncludedPaths` | none | If set, only these paths are limited |

## Distributed limiting

The default store is in-memory and per-process. Implement `ratelimit.Store` to
share limits across instances:

```go
type Store interface {
    CheckAndRecord(ctx context.Context, req ratelimit.CheckRequest) (ratelimit.CheckResult, error)
    Close() error
}

type CheckRequest struct {
    Key   string
    Now   time.Time
    Limit ratelimit.Limit // Rate, Window, Algorithm
}

type CheckResult struct {
    Allowed   bool
    Remaining int
    Reset     time.Time
}
```

The request carries the middleware's `Rate`, `Window`, and `Algorithm`, so
stateless stores do not need to duplicate the configuration.

A Redis-backed store is available in
[`zerohttp-contrib`](https://zerohttp-dev.github.io/contrib/docs/middleware/ratelimit/).
