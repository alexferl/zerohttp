---
title: Mutual TLS
weight: 210
---

Mutual TLS client certificate middleware.

## Configuration

| Field | Default | Description |
|---|---|---|
| `CRLFile` | "" | CRLFile is the path to a PEM or DER encoded certificate revocation list. The CRL is loaded at startup and reloaded when the file changes. Takes precedence over CRL. |
| `CRL` | nil | CRL is a PEM or DER encoded certificate revocation list loaded once at startup. Use CRLFile for automatic reloading. |
| `CRLReloadInterval` | time.Minute | CRLReloadInterval is how often CRLFile is checked for changes. A negative value disables reloading after startup. A zero value uses the default, because zero-valued config fields are not merged. |
| `AllowExpiredCRL` | false | AllowExpiredCRL continues serving requests when the CRL NextUpdate has passed. By default an expired CRL rejects requests. |
| `AllowUnverified` | false | AllowUnverified accepts peer certificates that do not have a verified chain. Enable this only with a TLS ClientAuth policy that does not verify certificates. |
| `StatusCode` | 403 | StatusCode is returned when a request is rejected. |
| `Message` | "client certificate required" | Message is the Problem Details detail returned when no client certificate is present. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where the middleware is explicitly applied. If set, the middleware only runs for paths matching these patterns. Cannot be used with ExcludedPaths - setting both will panic. |
| `ExcludedFunc` | - | ExcludedFunc is a custom function to determine if the middleware should be skipped for a request. |
