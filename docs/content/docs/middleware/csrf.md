---
title: CSRF
weight: 110
---

The `csrf` middleware protects state-changing requests with a signed
double-submit token. Tokens are HMAC-signed, so the server does not need to
store them.

```go
import "github.com/alexferl/zerohttp/middleware/csrf"

app.Use(csrf.New(csrf.Config{
    HMACKey: []byte("a-32-byte-secret-from-your-config"),
}))
```

`HMACKey` is required and must be 32 bytes. Every server in a cluster must use
the same key, or tokens issued by one instance will be rejected by another.

## How it works

- The middleware sets a `csrf_token` cookie containing a random value signed
  with the HMAC key.
- State-changing requests must send the same token in `X-CSRF-Token` by
  default.
- `GET`, `HEAD`, `OPTIONS`, and `TRACE` are exempt by default.
- Failed validation returns `403 Forbidden`.

Read the current token in a handler or template with `csrf.Get(r)`:

```go
token := csrf.Get(r)
```

## Single-page apps

The CSRF cookie is `HttpOnly`, so JavaScript cannot read it. Set
`TokenResponseHeader` to mirror the token into a response header the SPA can
read. The middleware rotates the token on validated mutating requests and
writes the new value to the same header:

```go
app.Use(csrf.New(csrf.Config{
    HMACKey:             key,
    TokenResponseHeader: "X-CSRF-Token",
}))
```

The first safe request (for example `GET /api/csrf`) issues a token, and each
processed response carries the current one. That includes rejected mutating
requests, so an SPA whose token was rotated in another tab can resynchronize
from the 403 response and retry.

On safe requests the middleware reuses a cookie only when its signature matches
`HMACKey`. After a key rotation the stale cookie is replaced instead of being
mirrored until it expires.

## Token lookup

Change where the token is read from:

```go
csrf.New(csrf.Config{
    HMACKey:     key,
    TokenLookup: "form:_csrf", // header:X-CSRF-Token (default), form:name, query:name
})
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `HMACKey` | none | Required 32-byte signing key |
| `CookieName` | `csrf_token` | Cookie holding the token |
| `CookieMaxAge` | `86400` | Cookie lifetime in seconds; `0` for a session cookie |
| `CookieDomain` | none | Cookie domain |
| `CookiePath` | `/` | Cookie path |
| `CookieSecure` | `true` | Secure flag |
| `CookieSameSite` | `Strict` | SameSite mode |
| `TokenLookup` | `header:X-CSRF-Token` | `header:`, `form:`, or `query:` source |
| `ExcludedMethods` | `GET`, `HEAD`, `OPTIONS`, `TRACE` | Methods that skip validation |
| `ExcludedPaths` | none | Paths that skip validation |
| `IncludedPaths` | none | If set, only these paths are validated |
| `ErrorHandler` | 403 plain text | Custom failure handler |
| `TokenGenerator` | crypto/rand | Custom token generator |
| `TokenResponseHeader` | none | Response header that mirrors the current token (useful for SPAs) |

`ExcludedPaths` and `IncludedPaths` accept exact paths, prefixes ending in `/`,
and wildcards ending in `*`. Setting both panics.
