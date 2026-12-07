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
| `Cookie` | sensible defaults with HttpOnly, Secure, SameSite=Strict | Cookie configures JWT cookie settings. Used by SetCookie and DeleteCookie helpers. |
| `Store` | - | Store handles all token operations (validate, generate, revoke). This is the PLUGGABLE INTERFACE - users implement this with their JWT library. REQUIRED for authentication to work. |
| `RequiredClaims` | none | RequiredClaims are claims that MUST be present in the token. Validation fails if any are missing. |
| `ExcludedPaths` | [] | ExcludedPaths are paths that skip JWT validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where JWT validation is explicitly applied. If set, JWT validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, JWT validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedMethods` | [] (OPTIONS is always excluded) | ExcludedMethods are HTTP methods that skip JWT validation. |
| `ErrorHandler` | Returns 401/403 with [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html) Problem Details | ErrorHandler is called when JWT validation fails. |
| `OnSuccess` | - | OnSuccess is called after successful validation (optional). Use for audit logging, metrics, etc. |
| `AccessTokenTTL` | 15 minutes | AccessTokenTTL is the time-to-live for access tokens. |
| `RefreshTokenTTL` | 7 days | RefreshTokenTTL is the time-to-live for refresh tokens. |
