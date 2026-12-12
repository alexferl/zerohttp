---
title: Cache
weight: 40
---

The `cache` middleware implements an [RFC 9111](https://www.rfc-editor.org/rfc/rfc9111.html) shared cache driven by the
origin's response headers.

```go
import "go.zerohttp.dev/zerohttp/v2/middleware/cache"

app.Use(cache.New(cache.Config{
    DefaultTTL: time.Minute,
}))
```

## Behavior

With `RespectOrigin` enabled (the default), the middleware honors:

- `Cache-Control` directives: `max-age`, `s-maxage`, `no-store`, `private`,
  `no-cache`, `must-revalidate`, `proxy-revalidate`, `stale-while-revalidate`,
  and `stale-if-error`
- `Expires` and `Date` for freshness
- Response `Vary` when building the cache key
- Request directives such as `no-store` and `only-if-cached`
- Conditional requests with `If-None-Match` and `If-Modified-Since`
- Invalidation after successful unsafe methods

Responses that set cookies or are marked `private` are not stored by default.
Authenticated requests bypass the cache unless `CacheAuthenticated` is enabled.

`Cache-Status` ([RFC 9211](https://www.rfc-editor.org/rfc/rfc9211.html)) reports the outcome, for example
`zerohttp; hit; ttl=42` or `zerohttp; fwd=miss`.

## Background refresh

With stale-while-revalidate enabled, a stale response is served while the
cache refreshes the entry in the background. The refresh re-runs the
middleware chain inside the cache, so add `cache.New` after middleware with
side effects. It should be the last `Use` before the routes, so a refresh
reaches only the handler.

Middleware can also check `cache.IsBackgroundRefresh(r.Context())` and skip
work that requires a client. The built-in `ratelimit` and `requestlogger`
middleware already skip background refreshes.

## Singleflight

Concurrent misses for the same key are coalesced by default. The leader
stores the response and releases the singleflight slot before writing to its
client, so waiters are not blocked behind a slow client. Disable it with
`Singleflight: new(false)`.

## Configuration

| Field | Default | Description |
|---|---|---|
| `CacheControl` | `private, max-age=60` | Fallback when the origin sends no caching headers |
| `DefaultTTL` | `1m` | Fallback freshness lifetime |
| `StaleTTL` | `0` | Window for stale-while-revalidate |
| `RefreshTimeout` | `30s` | Bound on background refreshes |
| `Singleflight` | `true` | Coalesce concurrent misses for the same key |
| `MaxBodySize` | 10 MiB | Largest cacheable response. Nil uses the default; an explicit 0 means unlimited; a negative value panics. |
| `MaxEntries` | `10000` | In-memory entry limit |
| `ETag` | `true` | Generate ETags from the body |
| `LastModified` | `true` | Generate Last-Modified timestamps |
| `Vary` | `Accept`, `Accept-Encoding`, `Accept-Language` | Headers always in the key |
| `CacheAuthenticated` | `false` | Cache requests carrying auth or cookie headers |
| `BypassRequestHeaders` | none | Headers that force a bypass |
| `RespectOrigin` | `true` | Follow origin caching headers. When disabled, origin directives such as `no-store` and `private` are ignored, and `CachePrivate` and `CacheSetCookie` are not consulted. |
| `HeaderStyle` | `standard` | `standard`, `legacy`, or `both` |
| `Store` | in-memory LRU | Custom storage backend |

## Custom storage

Implement `cache.Store` to back the cache with Redis or another service:

```go
type Store interface {
    Get(ctx context.Context, key string) (cache.Record, bool, error)
    Set(ctx context.Context, key string, record cache.Record, ttl time.Duration) error
    Delete(ctx context.Context, key string) error
    Close() error
}
```

Pass it as `Store` in the config. A Redis implementation is available in
[`zerohttp-contrib`](https://zerohttp-dev.github.io/contrib/docs/middleware/cache/).

## Invalidation

`cache.Invalidate` deletes the metadata for an absolute URL, making every
stored `Vary` variant unreachable. Pass the same store instance the middleware
uses:

```go
store := cache.NewMemoryStore(10000)

app.Use(cache.New(cache.Config{Store: store}))

u, _ := url.Parse("https://example.com/assets/app.js")
if err := cache.Invalidate(ctx, store, u); err != nil {
    return err
}
```

The URL's scheme, host, path, and query must match the incoming request.
Invalidating a URL that was never cached is a no-op. Variant records expire on
their own TTL.
