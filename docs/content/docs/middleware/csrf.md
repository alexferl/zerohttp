---
title: CSRF
weight: 110
---

The `csrf` middleware protects state-changing requests with a signed
double-submit token. Tokens are HMAC-signed, so the server does not need to
store them.

```go
import "go.zerohttp.dev/zerohttp/v2/middleware/csrf"

app.Use(csrf.New(csrf.Config{
    HMACKey: []byte("a-32-byte-secret-from-your-config"),
}))
```

`HMACKey` is required and must be at least 32 bytes. Every server in a cluster
must use the same key, or tokens issued by one instance will be rejected by
another.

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
read:

```go
app.Use(csrf.New(csrf.Config{
    HMACKey:             key,
    TokenResponseHeader: "X-CSRF-Token",
}))
```

The first safe request (for example `GET /api/csrf`) issues a token, and each
processed response carries the current one. Validated mutating requests reuse
the existing token instead of rotating it, so concurrent tabs and in-flight
forms that share the cookie jar stay valid. Rejected mutating requests also
carry a usable token, so an SPA with a stale token can resynchronize from the
403 response and retry.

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

The `form:` source reads only the request body, never the URL query string. It
bounds the body with `MaxFormSize` (1 MiB by default) so an unauthenticated
request cannot force an arbitrarily large form parse. Use a header lookup for
large uploads, or raise the limit when the token must travel in the form.

Custom token formats can pair `TokenGenerator` with `TokenValidator`. The
validator must compare in constant time and reject tokens that are not
authentic.

## Configuration

| Field | Default | Description |
|---|---|---|
| `HMACKey` | none | Required signing key of at least 32 bytes |
| `CookieName` | `csrf_token` | Cookie holding the token |
| `CookieMaxAge` | `86400` | Cookie lifetime in seconds; `0` for a session cookie |
| `CookieDomain` | none | Cookie domain |
| `CookiePath` | `/` | Cookie path |
| `CookieSecure` | `true` | Secure flag |
| `CookieSameSite` | `Strict` | SameSite mode |
| `TokenLookup` | `header:X-CSRF-Token` | `header:`, `form:`, or `query:` source; `form:` ignores the URL query |
| `ExcludedMethods` | `GET`, `HEAD`, `OPTIONS`, `TRACE` | Methods that skip validation |
| `ExcludedPaths` | none | Paths that skip validation |
| `IncludedPaths` | none | If set, only these paths are validated |
| `ErrorHandler` | 403 RFC 9457 Problem Details | Custom failure handler |
| `TokenGenerator` | crypto/rand | Custom token generator; pair with `TokenValidator` for custom formats |
| `TokenValidator` | built-in HMAC format | Custom cookie/request token validator |
| `MaxFormSize` | 1 MiB | Maximum body read for the `form:` lookup |
| `TokenResponseHeader` | none | Response header that mirrors the current token (useful for SPAs) |

`ExcludedPaths` and `IncludedPaths` accept exact paths, prefixes ending in `/`,
and wildcards ending in `*`. Setting both panics.
