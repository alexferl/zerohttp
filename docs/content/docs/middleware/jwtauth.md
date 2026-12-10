---
title: JWT Auth
weight: 180
---

JWT authentication middleware. Tokens follow [RFC 7519](https://www.rfc-editor.org/rfc/rfc7519.html) (JWT) and signatures use [RFC 7515](https://www.rfc-editor.org/rfc/rfc7515.html) (JWS).

## Usage

```go
app.Use(jwtauth.New(jwtauth.Config{
    Store: myStore,
    RequiredClaims: []string{"sub"},
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Extractor` | extracts from "Authorization: Bearer <token>" header, then checks CookieName | Extractor extracts the JWT token from the request. |
| `Cookie` | sensible defaults with HttpOnly, Secure, SameSite=Strict | Cookie configures JWT cookie settings. Used by SetCookie, SetRefreshCookie, DeleteCookie, and DeleteRefreshCookie helpers. |
| `CookieOnly` | `false` | Deliver tokens only through cookies in the built-in token handlers. `RefreshTokenHandler` responds with 204 instead of a JSON body. Requires `Cookie.Enabled`. |
| `Store` | - | Store handles all token operations (validate, generate, revoke). This is the PLUGGABLE INTERFACE - users implement this with their JWT library. REQUIRED for authentication to work. |
| `RequiredClaims` | none | RequiredClaims are claims that MUST be present in the token. Validation fails if any are missing. |
| `ExcludedPaths` | [] | ExcludedPaths are paths that skip JWT validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where JWT validation is explicitly applied. If set, JWT validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, JWT validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedMethods` | [] (OPTIONS is always excluded) | ExcludedMethods are HTTP methods that skip JWT validation. |
| `ErrorHandler` | Returns 401/403 with [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html) Problem Details | ErrorHandler is called when JWT validation fails. |
| `OnSuccess` | - | OnSuccess is called after successful validation (optional). Use for audit logging, metrics, etc. |
| `AccessTokenTTL` | 15 minutes | AccessTokenTTL is the time-to-live for access tokens. |
| `RefreshTokenTTL` | 7 days | RefreshTokenTTL is the time-to-live for refresh tokens. |

## Token lifecycle

`GenerateAccessToken` and `GenerateRefreshToken` add a random `jti` when the
claims do not already provide one, so a custom `Store` can revoke tokens by
`jti` as the `Store` interface describes. Callers that supply a `jti` keep it,
which lets an access/refresh pair share one. Claims may be `map[string]any`,
`HS256Claims`, or another string-keyed map whose values can hold any, including
named types such as `jwt.MapClaims`.

`RefreshTokenHandler` revokes the presented refresh token, mints a fresh pair
with a new shared `jti`, and sets both cookies when `Cookie.Enabled` is true.
With `CookieOnly: true` it responds `204 No Content` and omits the tokens from
the body. Protect the route with CSRF middleware like any other POST.

A `Store` that implements `ConsumingStore` gets atomic refresh-token
consumption. `Consume` must check and revoke in one operation and return true
only for the caller that performed the revocation, for example with Redis
`SET NX`. `HS256Store` implements this in memory; use a shared store for
multiple instances. Stores without `Consume` fall back to `IsRevoked` plus
`Revoke`, which is not safe under concurrent refreshes.

A jwx-based implementation with Redis revocation and atomic refresh-token
rotation is available in
[`zerohttp-contrib`](https://alexferl.github.io/zerohttp-contrib/docs/middleware/jwtauth/).

`StorageAdapter` provides `Revoke` and `IsRevoked`. To combine a
validation/generation `Store` with a `storage.Locker` backend:

```go
revocations, err := jwtauth.NewConsumingStorageAdapter(redisStorage)
if err != nil {
    log.Fatal(err)
}
store := jwtauth.NewConsumingStoreAdapter(validationStore, revocations)
```

`RefreshTokenHandler` and `LogoutTokenHandler` require `RefreshTokenTTL` to be
at least `AccessTokenTTL` and panic otherwise. Wrappers around a
`ConsumingStore` must forward `Consume` explicitly; embedding `Store` hides it
and selects the fallback. Tokens without `exp` cannot be consumed and return
`422`.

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
