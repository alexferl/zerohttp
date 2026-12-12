---
title: Recover
weight: 260
---

Panic recovery middleware.

## Usage

```go
// Use defaults
app.Use(recover.New())
```

## Configuration

Panics are logged through the request-scoped logger from `log.FromContext`,
falling back to `slog.Default()`. The server populates the request context from
`Config.Logger`.

| Field | Default | Description |
|---|---|---|
| `StackSize` | 4KB | StackSize is the maximum size of the stack trace in bytes. It must not be negative; `New` panics otherwise. |
| `EnableStackTrace` | true | EnableStackTrace determines if stack traces should be included. Use a pointer to distinguish between "not set" and "explicitly false". |
| `RequestIDHeader` | "X-Request-Id" | Fallback header name for the request ID. The `requestid` middleware's context value takes precedence when present. |

## Behavior

Panic logs include the request ID from the `requestid` middleware's context
value, falling back to `RequestIDHeader` when that middleware is not installed.
A response that has already been committed, including a flushed stream or an
upgrade request (`Connection` containing the `upgrade` token and a non-empty
`Upgrade` header), is not modified with a 500 response.
