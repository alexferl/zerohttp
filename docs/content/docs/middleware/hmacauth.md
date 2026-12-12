---
title: HMAC Auth
weight: 150
---

HMAC request signing authentication using [RFC 2104](https://www.rfc-editor.org/rfc/rfc2104.html).

## Usage

```go
secrets := map[string]string{
    "key-id-1": "secret-for-key-1",
}

app.Use(hmacauth.New(hmacauth.Config{
    CredentialStore: func(accessKeyID string) []string {
        if secret, ok := secrets[accessKeyID]; ok {
            return []string{secret}
        }
        return nil
    },
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `CredentialStore` | - | CredentialStore retrieves the secret key(s) for a given access key ID. Returns a slice of valid secrets - multiple secrets enable key rotation. During rotation, both old and new keys can be valid simultaneously. Return nil or empty slice if access key ID is not found. REQUIRED. |
| `Algorithm` | SHA256 | Algorithm is the HMAC hash algorithm to use. |
| `MaxSkew` | 5 minutes | MaxSkew is the maximum allowed time difference between request timestamp and server time. Used for replay attack protection. The timestamp window is the only built-in replay protection; add a shared nonce store at the application layer when replays must be rejected. |
| `ClockSkewGrace` | 1 minute | ClockSkewGrace adds extra tolerance for clock skew between client and server. |
| `RequiredHeaders` | ["host", "x-timestamp"] | RequiredHeaders are headers that must be present and included in signature. |
| `OptionalHeaders` | ["content-type"] | OptionalHeaders are headers that must be covered by the signature when the request includes them. A request that sends one of these headers without listing it in SignedHeaders is rejected. Set to an empty slice to disable the check. |
| `ExcludedPaths` | [] | ExcludedPaths are paths that skip HMAC validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where HMAC validation is explicitly applied. If set, HMAC validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, HMAC validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `ErrorHandler` | Returns 401 Unauthorized with [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html) Problem Details | ErrorHandler is called when HMAC validation fails. |
| `AuthHeaderName` | "Authorization" | AuthHeaderName is the header containing the authorization. |
| `TimestampHeader` | "X-Timestamp" | TimestampHeader is the header containing the request timestamp. Must be ISO8601 format (e.g., 2026-03-07T12:00:00Z). |
| `AllowUnsignedPayload` | false | AllowUnsignedPayload allows requests without body signature for streaming. When true, body hash is set to "UNSIGNED-PAYLOAD" and not verified. |
| `AllowPresignedURLs` | false | AllowPresignedURLs allows authentication via query string parameters. When true, the middleware will check for HMAC parameters in the URL query (X-HMAC-Algorithm, X-HMAC-Credential, X-HMAC-SignedHeaders, X-HMAC-Signature) as an alternative to the Authorization header. This is useful for pre-signed URLs. |
| `AuditLogger` | nil (no audit logging) | AuditLogger is called for every HMAC authentication attempt. Use this for logging auth successes and failures to a security log. |
| `MaxBodySize` | 10MB | MaxBodySize is the maximum body size in bytes that will be read for computing the body hash. Requests with bodies larger than this will be rejected with 413 Payload Too Large unless AllowUnsignedPayload is true. A zero value uses the default; a negative value panics. The body is buffered before authentication, so this limit also bounds per-request pre-auth memory. |
