# HTTP Cache Middleware Example

This example demonstrates zerohttp's origin-driven cache middleware.

The handlers set `Cache-Control`, `Vary`, and `ETag` headers; the cache follows them. The configuration supplies a fallback policy and shared settings.

## Features

- Origin freshness from `Cache-Control` and `Expires`
- Response `Vary` merged into the cache key
- Conditional revalidation with ETag and 304 header merging
- `stale-while-revalidate` and `stale-if-error`
- Unsafe-method invalidation
- Request directives: `no-cache`, `max-age`, `min-fresh`, `max-stale`, `only-if-cached`
- Cache bypass for custom authentication headers
- Excluded paths and RFC 9211 `Cache-Status`

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Endpoint               | Origin policy                              | Demonstrates                     |
|------------------------|--------------------------------------------|----------------------------------|
| `GET /api/public/data` | `public, max-age=30, stale-while-revalidate=60` | Origin freshness and SWR    |
| `GET /api/revalidate`  | `public, max-age=0` then `max-age=60` on 304 | Conditional revalidation      |
| `GET /api/users/{id}`  | `public, max-age=60`, `Vary: Accept-Language` | Response Vary               |
| `GET /api/records`     | `public, max-age=60`                       | Cache invalidation               |
| `POST /api/records`    | None                                       | Invalidates the GET variants     |
| `GET /api/flaky`       | `public, max-age=0, stale-if-error=60`     | Stale-if-error                   |
| `GET /api/live`        | Excluded from the cache                    | Excluded paths                   |
| `GET /api/config`      | `public, max-age=3600, immutable`          | Long-lived config                |
| `GET /page/info`       | `public, max-age=120`                      | Cached HTML                      |

## Test Commands

### Origin freshness
```bash
curl -i http://localhost:8080/api/public/data
curl -i http://localhost:8080/api/public/data
# First response: Cache-Status: fwd=miss
# Second response: Cache-Status: hit, same timestamp
```

### Conditional revalidation and 304 merging
```bash
curl -i http://localhost:8080/api/revalidate
curl -i http://localhost:8080/api/revalidate
# Second response: Cache-Status: fwd=stale; fwd-status=304
# The stored body and timestamp are reused, and Cache-Control is updated to 60s.
# A third request is a normal hit.
curl -i http://localhost:8080/api/revalidate
```

### Response Vary
```bash
curl -i -H 'Accept-Language: en' http://localhost:8080/api/users/7
curl -i -H 'Accept-Language: fr' http://localhost:8080/api/users/7
# The two responses are cached independently.
# Repeating either request returns a hit with the same timestamp.
```

### Unsafe-method invalidation
```bash
curl -i http://localhost:8080/api/records
curl -i http://localhost:8080/api/records
# Second response is a hit with the same version.
curl -i -X POST http://localhost:8080/api/records
curl -i http://localhost:8080/api/records
# The POST invalidated the entry; this is a miss with a new version.
```

### Stale-if-error
```bash
curl -i http://localhost:8080/api/flaky
curl -i -H 'X-Fail: 1' http://localhost:8080/api/flaky
# The second request returns the stored 200 response instead of the 500.
# Cache-Status: fwd=stale; fwd-status=500; detail=stale-if-error
```

### Cache bypass for a custom auth header
```bash
curl -i -H 'X-API-Key: anything' http://localhost:8080/api/public/data
# Cache-Status: fwd=bypass
# The request is neither served from nor written to the cache.
```

### Request directives
```bash
# Revalidate even though the entry is fresh
curl -i -H 'Cache-Control: no-cache' http://localhost:8080/api/public/data

# Refuse to contact the origin for a cold variant
curl -i -H 'Cache-Control: only-if-cached' http://localhost:8080/api/users/999
# Returns 504 Gateway Timeout when that variant is not cached

# Accept a stale response after the 30s fresh window
curl -i -H 'Cache-Control: max-stale=60' http://localhost:8080/api/public/data
```

### Excluded path
```bash
curl -i http://localhost:8080/api/live
curl -i http://localhost:8080/api/live
# The timestamps always change and no Cache-Status header is added.
```

### Other cached routes
```bash
curl -i http://localhost:8080/api/config
curl -i http://localhost:8080/page/info
```

## Cache-Status

Standard RFC 9211 headers are enabled by default. For the legacy `X-Cache` header, set `HeaderStyle: cache.HeaderStyleLegacy`; use `cache.HeaderStyleBoth` to send both.
