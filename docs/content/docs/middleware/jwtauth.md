---
title: JWT Auth
weight: 180
---

JWT authentication middleware. Tokens follow [RFC 7519](https://www.rfc-editor.org/rfc/rfc7519.html) (JWT) and signatures use [RFC 7515](https://www.rfc-editor.org/rfc/rfc7515.html) (JWS).

## Usage

```go
app.Use(jwtauth.New(jwtauth.Config{
    Validator: myValidator,
    Revoker: myRevoker, // optional
    RequiredClaims: []string{"sub"},
}))
```

`Validator` is the only interface the middleware needs. `Generator` is needed
by the token helpers and refresh handler; `Revoker` is needed for revocation.
`Store` remains available as a convenience when one value implements all three.
Explicit `Validator`, `Generator`, and `Revoker` fields take precedence over
`Store`.

Tokens must contain a valid `exp` claim. Set `AllowMissingExpiration: true`
only when an external store enforces lifetime elsewhere. `HS256Store` always
requires `exp`.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Extractor` | extracts from "Authorization: Bearer <token>" header, then checks CookieName | Extractor extracts the JWT token from the request. |
| `Cookie` | sensible defaults with HttpOnly, Secure, SameSite=Strict | Cookie configures JWT cookie settings. Used by SetCookie, SetRefreshCookie, DeleteCookie, and DeleteRefreshCookie helpers. |
| `CookieOnly` | `false` | Deliver tokens only through cookies in the built-in token handlers. `RefreshTokenHandler` responds with 204 instead of a JSON body. Requires `Cookie.Enabled`. |
| `Validator` | - | Validates tokens. Required for authentication. Falls back to `Store` when nil; `New` panics when neither is set. |
| `Generator` | - | Issues tokens for the token helpers and refresh handler. Falls back to `Store` when nil. |
| `Revoker` | - | Records and checks revocation. Optional for middleware-only authentication; required by the refresh and logout handlers. Falls back to `Store` when nil. |
| `Store` | - | Convenience composite of `Validator`, `Generator`, and `Revoker` for implementations that support all three. |
| `AllowMissingExpiration` | `false` | Allow tokens without an `exp` claim. A present but malformed `exp` is still rejected. The built-in HS256 store always requires `exp`. |
| `RequiredClaims` | none | RequiredClaims are claims that MUST be present in the token. Validation fails if any are missing. |
| `ExcludedPaths` | [] | ExcludedPaths are paths that skip JWT validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where JWT validation is explicitly applied. If set, JWT validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, JWT validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedMethods` | [] (OPTIONS is always excluded) | ExcludedMethods are HTTP methods that skip JWT validation. |
| `ErrorHandler` | Returns 401/403 with [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html) Problem Details | ErrorHandler is called when JWT validation fails. The failure is available through `GetError`, and the RFC 6750 challenge is set before the handler runs. |
| `OnSuccess` | - | OnSuccess is called after successful validation (optional). Use for audit logging, metrics, etc. The claims and token are already available through `GetClaims` and `GetToken`. |
| `RefreshClaims` | - | Builds replacement claims for `RefreshTokenHandler`. Receives a deep copy of the validated refresh claims. When nil, application claims are preserved except `type`, `exp`, `iat`, and `jti`. |
| `AccessTokenTTL` | 15 minutes | AccessTokenTTL is the time-to-live for access tokens. |
| `RefreshTokenTTL` | 7 days | RefreshTokenTTL is the time-to-live for refresh tokens. |

## Token lifecycle

`GenerateAccessToken` and `GenerateRefreshToken` add a random `jti` and an
`exp` claim when the claims do not already provide them, so a custom
`Generator` can revoke tokens by `jti` as the `Revoker` interface describes.
Callers that supply a `jti` keep it, which lets an access/refresh pair share
one. Nil claims are treated as an empty map; unsupported claim types return an
error instead of producing a token without `exp`. Claims may be
`map[string]any`, `HS256Claims`, or another string-keyed map whose values can
hold any, including named types such as `jwt.MapClaims`.

`RefreshTokenHandler` preserves the validated refresh token's application
claims, including roles, scopes, tenant, audience, and issuer. It replaces
`type`, `exp`, `iat`, and `jti`, revokes the presented refresh token, and mints
a fresh pair with a new shared `jti`. `RefreshClaims` can replace the claims
from a database or authorization service; an error aborts the refresh before
the old token is consumed. When `Cookie.Enabled` is true, both cookies are set.
With `CookieOnly: true` the handler responds `204 No Content` and omits the
tokens from the body. Protect the route with CSRF middleware like any other
POST.

A `Revoker` that implements `ConsumingStore` gets atomic refresh-token
consumption. `Consume` must check and revoke in one operation and return true
only for the caller that performed the revocation, for example with Redis
`SET NX`. `HS256Store` implements this in memory; use a shared store for
multiple instances. Revokers without `Consume` fall back to `IsRevoked` plus
`Revoke`, which is not safe under concurrent refreshes.

A jwx-based implementation with Redis revocation and atomic refresh-token
rotation is available in
[`zerohttp-contrib`](https://zerohttp-dev.github.io/contrib/docs/middleware/jwtauth/).

`StorageAdapter` provides `Revoke` and `IsRevoked`. To combine a
validation/generation `Store` with a `storage.Locker` backend:

```go
revocations, err := jwtauth.NewConsumingStorageAdapter(redisStorage)
if err != nil {
    log.Fatal(err)
}
store := jwtauth.NewConsumingStoreAdapter(validationStore, revocations)
```

`RefreshTokenHandler` requires `Validator`, `Generator`, and `Revoker`.
`LogoutTokenHandler` requires `Validator` and `Revoker`. Both require
`RefreshTokenTTL` to be at least `AccessTokenTTL` and panic otherwise. Wrappers
around a `ConsumingStore` must forward `Consume` explicitly; embedding only
`Revoker` hides it and selects the fallback. Tokens without `exp` are rejected.
The middleware does not close stores; close backend resources during
application shutdown.

`LogoutTokenHandler` is idempotent for a presented token: an invalid, expired,
or already revoked refresh token still deletes both cookies and returns 204.
A request with no refresh token returns 204 without changing cookies, so an
unauthenticated cross-site request cannot force a logout. Mount the handler
behind CSRF protection when cookies are enabled.

## OpenAPI

`Config.AppliesTo` reports whether JWT validation runs for a path, honoring
`IncludedPaths` and `ExcludedPaths`. Pass it to
`openapi.Security.WithPathFilter` so routes excluded from authentication are
not documented as requiring it.

During `openapi.Collect`, the filter receives the registered route pattern
(for example `/api/{version}/notes`), not a concrete request path. Prefix
filters that cross a parameter need to account for the pattern, or those
operations should set `Endpoint.Security` directly.
