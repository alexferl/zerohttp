---
title: Signed URL
weight: 335
---

HMAC-signed URLs grant temporary access to a resource without a session or
credentials. The link itself is the credential.

## Usage

Generate a link in an authenticated handler, then validate it with the
middleware:

```go
secret := []byte("a-32-byte-secret-from-your-config")
signer := signedurl.NewSigner(signedurl.Config{Secret: secret})

app.Group(func(g zh.Router) {
    g.Use(signer.Middleware())
    g.GET("/files/{name}", serveFile)
})

link, err := signer.Sign(
    "https://example.com/files/report.pdf",
    http.MethodGet,
    time.Now().Add(time.Hour),
)
```

`NewSigner` returns a `Signer` that both generates URLs and provides the
middleware. `signedurl.New(cfg)` is a shorthand for `NewSigner(cfg).Middleware()`
when you do not need to generate links.

## What is signed

The signature covers:

- the HTTP method
- the URL scheme, unless `BindScheme` is disabled. `X-Forwarded-Proto` is
  honored only when `TrustForwardedProto` is enabled
- the host, unless `BindHost` is disabled. Default ports 80 and 443 and a
  trailing dot are normalized, so `example.com`, `example.com:443`, and
  `example.com.` all match
- the path
- the remaining query parameters
- the expiry

A URL signed for `GET` cannot be replayed as `DELETE`, a URL signed for
`https://` cannot be replayed over `http://`, and a URL signed for one host
cannot be used against another. Query parameters are canonicalized, so their
order does not matter.

On success, the expiry and signature parameters are removed before the handler
runs, without re-encoding or reordering the remaining query, so they do not
reach caches or upstream services. Invalid, expired, or malformed URLs receive
`403 Forbidden` with a Problem Details response.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Secret` | none | HMAC-SHA256 key for single-key mode (at least 32 bytes) |
| `Secrets` | none | Map of key ID to secret for rotation (each at least 32 bytes) |
| `ActiveKeyID` | none | Key ID used for new signatures when `Secrets` is set |
| `KeyIDParam` | `kid` | Query parameter holding the key ID |
| `SignatureParam` | `sig` | Query parameter holding the signature |
| `ExpiresParam` | `exp` | Query parameter holding the expiry as Unix seconds |
| `BindHost` | `true` | Include the host in the signed payload |
| `BindScheme` | `true` | Include the URL scheme in the signed payload |
| `TrustForwardedProto` | `false` | Trust `X-Forwarded-Proto` when determining the request scheme |
| `Leeway` | `0` | Accept URLs this long after expiry, for clock skew |
| `ErrorHandler` | 403 Problem Details | Called with the validation error |
| `Now` | `time.Now` | Clock override for tests |

## Key rotation

```go
signer := signedurl.NewSigner(signedurl.Config{
    Secrets: map[string][]byte{
        "2026-01": oldKey,
        "2026-02": newKey,
    },
    ActiveKeyID: "2026-02",
})
```

New URLs carry `kid=2026-02`. URLs signed with `2026-01` remain valid while
that key stays in the map. Remove the old key to invalidate them at their next
request, or let them expire.

## Observability

Rejected requests increment `signedurl_rejected_total` with a `reason` label of
`missing`, `expired`, or `invalid`.

## Security

- Anyone with the link has access until it expires. Use short lifetimes.
- Secrets must be at least 32 bytes. That is a floor against weak
  configuration, not a measure of entropy. Use random keys from a secret
  manager.
- Serve signed URLs over HTTPS. URLs leak through logs, browser history, and
  Referer headers.
- Keep `BindScheme` enabled so an HTTPS link cannot be replayed over HTTP.
  Behind a TLS-terminating proxy, enable `TrustForwardedProto` only when the
  proxy overwrites `X-Forwarded-Proto`.
- Rotate the secret to revoke links before their expiry.
- Signed URLs do not replace authentication on sensitive or state-changing
  endpoints.
- A one-time link needs storage or a nonce; signatures alone cannot revoke a
  URL after its first use.
