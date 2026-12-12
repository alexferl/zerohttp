---
title: Mutual TLS
weight: 210
---

Mutual TLS client certificate middleware.

## Configuration

| Field | Default | Description |
|---|---|---|
| `CRLFile` | "" | CRLFile is the path to a PEM or DER encoded certificate revocation list. The CRL is loaded at startup and reloaded when the file contents change. Takes precedence over CRL. |
| `CRL` | nil | CRL is a PEM or DER encoded certificate revocation list loaded once at startup. Use CRLFile for automatic reloading. |
| `CRLReloadInterval` | time.Minute | CRLReloadInterval is how often CRLFile is checked for changes. A negative value disables reloading after startup. A zero value uses the default, because zero-valued config fields are not merged. |
| `AllowExpiredCRL` | false | AllowExpiredCRL continues serving requests when the CRL NextUpdate has passed. By default an expired CRL rejects requests. |
| `CRLIssuers` | nil | Certificates whose public keys may sign the CRL. Required when a CRL is configured unless AllowUnverifiedCRL is set. The CRL issuer name and signature must match one of these certificates. |
| `AllowUnverifiedCRL` | false | Accepts a CRL without verifying its signature and issuer. Enable this only when the CRL file is protected by filesystem permissions and cannot be replaced by an attacker. |
| `AllowUnverified` | false | AllowUnverified accepts peer certificates that do not have a verified chain. Enable this only with a TLS ClientAuth policy that does not verify certificates. The middleware still checks the validity period and client-auth key usage, but it cannot verify the issuer or chain. |
| `StatusCode` | 403 | StatusCode is returned when a request is rejected. |
| `Message` | "client certificate required" | Message is the Problem Details detail returned when no client certificate is present. |
| `ErrorHandler` | 403 RFC 9457 Problem Details | ErrorHandler is called when a request is rejected. The failure reason is available through GetError. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where the middleware is explicitly applied. If set, the middleware only runs for paths matching these patterns. Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedFunc` | - | ExcludedFunc is a custom function to determine if the middleware should be skipped for a request. |

## Revocation

Set `CRLFile` or `CRL` to check client certificates against a revocation list.
The CRL signature and issuer are verified against `CRLIssuers` at load time and
after every reload:

```go
ca, _ := x509.ParseCertificate(caDER)

app.Use(mtls.New(mtls.Config{
    CRLFile:    "crl.pem",
    CRLIssuers: []*x509.Certificate{ca},
}))
```

An expired CRL rejects requests unless `AllowExpiredCRL` is enabled. Reloads
compare file contents, so a same-size rewrite within the filesystem timestamp
granularity is still detected. Requests read an immutable snapshot, so a
reload does not block certificate checks.
