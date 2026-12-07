---
title: Security Headers
weight: 310
---

Security header middleware. Includes [RFC 6797](https://www.rfc-editor.org/rfc/rfc6797.html) HSTS and [Content Security Policy](https://www.w3.org/TR/CSP3/).

## Usage

```go
// Use defaults (recommended security headers)
app.Use(securityheaders.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `ContentSecurityPolicy` | "default-src 'none'; script-src 'self'; connect-src 'self'; img-src 'self'; style-src 'self'; frame-ancestors 'self'; form-action 'self';" | ContentSecurityPolicy sets the `Content-Security-Policy` header. Use "{{nonce}}" placeholder to enable nonce generation (e.g., script-src 'nonce-{{nonce}}'). |
| `ContentSecurityPolicyReportOnly` | false | ContentSecurityPolicyReportOnly sets the policy in report-only mode. |
| `ContentSecurityPolicyNonceEnabled` | false | ContentSecurityPolicyNonceEnabled generates a unique nonce per request when true. The nonce replaces "{{nonce}}" in the CSP header and is stored in context. |
| `ContentSecurityPolicyNonceContextKey` | CSPNonceContextKey | ContentSecurityPolicyNonceContextKey overrides the default context key for storing the nonce. |
| `CrossOriginEmbedderPolicy` | "require-corp" | CrossOriginEmbedderPolicy sets the `Cross-Origin-Embedder-Policy` header. |
| `CrossOriginOpenerPolicy` | "same-origin" | CrossOriginOpenerPolicy sets the `Cross-Origin-Opener-Policy` header. |
| `CrossOriginResourcePolicy` | "same-origin" | CrossOriginResourcePolicy sets the `Cross-Origin-Resource-Policy` header. |
| `PermissionsPolicy` | permission policy features (accelerometer, camera, geolocation, etc.) | PermissionsPolicy sets the `Permissions-Policy` header. |
| `ReferrerPolicy` | "no-referrer" | ReferrerPolicy sets the `Referrer-Policy` header. |
| `Server` | "" (hidden) | Server sets the `Server` header. Use empty string to hide server info. |
| `StrictTransportSecurity` | MaxAge=0 (disabled), ExcludeSubdomains=false, PreloadEnabled=false | StrictTransportSecurity configures HSTS header. |
| `XContentTypeOptions` | "nosniff" | XContentTypeOptions sets the `X-Content-Type-Options` header. |
| `XFrameOptions` | "DENY" | XFrameOptions sets the `X-Frame-Options` header. |
| `DisableHeaders` | [] | DisableHeaders lists header names to omit, even when their value is set. Names are compared case-insensitively. This is useful for disabling a secure-by-default header without clearing its configured value. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip security headers. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where security headers are explicitly applied. If set, security headers will only be set for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, security headers apply to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
