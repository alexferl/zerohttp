---
title: Idempotency
weight: 170
---

Idempotent request handling middleware. Follows [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) idempotent method semantics and the [Idempotency-Key draft](https://datatracker.ietf.org/doc/draft-ietf-httpapi-idempotency-key-header/).

## Usage

```go
// Use defaults (in-memory store)
app.Use(idempotency.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `HeaderName` | "Idempotency-Key" | HeaderName is the header to read the idempotency key from. |
| `TTL` | 24h | TTL is the cache duration for idempotent responses. |
| `MaxBodySize` | 1MB | MaxBodySize is the maximum request body size to hash (in bytes). Requests with larger bodies are not cached. Nil uses the default; an explicit 0 means unlimited; a negative value panics. |
| `MaxResponseSize` | 10MB | MaxResponseSize is the maximum response body size to cache (in bytes). Larger responses are streamed to the client but not cached. Nil uses the default; an explicit 0 means unlimited (not recommended); a negative value panics. |
| `Store` | nil | Store is a custom idempotency store implementation. If nil, an in-memory store is used. |
| `Required` | false | Required makes the idempotency key required on state-changing methods. If true and no key is provided, returns 400 Bad Request. |
| `ExcludedPaths` | [] | ExcludedPaths are paths that should skip idempotency check. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where idempotency check is explicitly applied. If set, idempotency check will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, idempotency check applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
| `MaxKeys` | 10000 | MaxKeys limits the number of unique keys stored in the default in-memory store. Set to 0 for unlimited (not recommended). Use a pointer to distinguish between "not set" and an explicit 0. |
| `LockRetryInterval` | 10ms | LockRetryInterval is the initial interval between retries when waiting for an in-flight request to complete. Uses exponential backoff with jitter. |
| `LockMaxRetries` | 300 (exponential backoff from 10ms up to 500ms, roughly 2.5 minutes in total) | LockMaxRetries is the maximum number of retries when waiting for an in-flight request to complete. After this is exhausted, a 409 Conflict is returned. |
| `LockMaxInterval` | 500ms | LockMaxInterval is the maximum interval between retries (caps exponential backoff). |
| `LockBackoffMultiplier` | 2.0 | LockBackoffMultiplier is the multiplier for exponential backoff. |

## Behavior

### Recording

Only responses with a final 2xx status are recorded. Error responses (4xx and
5xx), responses larger than `MaxResponseSize`, and responses from handlers that
panic are forwarded to the client but not stored, so a retry executes the
handler again.

### Replay

A matching request replays the stored status, headers, and body. Replayed
responses carry `X-Idempotency-Replay: true`; the original response does not.
Reusing an idempotency key with a different request body returns 422
Unprocessable Entity without executing the handler again.

### Failure handling

The middleware prefers availability over strict replay when the store fails:

- A `Get` error, a `Lock` error, or a `Get` error while waiting for another
  request logs the error and processes the request normally.
- When the lock cannot be acquired within `LockMaxRetries`, the middleware
  returns 409 Conflict.
- A `Set` error is logged after the response has been sent; the request is not
  replayable later.

Store writes and unlocks use a context detached from request cancellation, so
a response that was already sent is still recorded when the client disconnects
during handler execution.
