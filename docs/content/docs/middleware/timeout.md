---
title: Timeout
weight: 340
---

Request timeout middleware.

## Usage

```go
// 30 second timeout (default)
app.Use(timeout.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Duration` | 30 seconds | Duration for the request. Must be positive. |
| `StatusCode` | 504 (Gateway Timeout) | StatusCode to return on timeout. Must be in the 400-599 range. |
| `Message` | "" (empty) | Message to write on timeout. |
| `MaxBufferSize` | 1MB | Maximum number of response body bytes buffered before the response is flushed to the client. Flushing commits the status and headers, so a later timeout can no longer replace the response with a 504. Set to a negative value to buffer without limit. |
| `Logger` | nil (`slog.Default`) | Receives panics that occur after the timeout response was returned. Before the timeout, panics propagate to the caller as usual. |
| `ExcludedPaths` | [] | Paths that skip timeout enforcement. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths. |
| `IncludedPaths` | [] | Paths where timeout is explicitly applied. If set, timeout is only enforced for matching paths. Cannot be used with ExcludedPaths. |

## Committed responses

The handler's response is buffered up to `MaxBufferSize` so a timeout can still
replace it. Once the buffer overflows, or the handler calls `Flush`, the status
and headers are committed. A timeout after that point does not append a 504 to
the stream; the committed response is left as-is.

A handler that returns without producing any response after the deadline is
reported as a timeout, not as an empty 200.

## Handler requirements

The middleware cancels the request context at the deadline. A handler that
ignores the context keeps running after the timeout response is sent; Go cannot
stop it. Handlers should watch `ctx.Done()` and return promptly.

## Panics

A panic before the timeout propagates to the caller, so the recover middleware
can handle it. A panic after the timeout response is logged with `Logger`
instead of being silently swallowed.

## Validation

`New` panics when `Duration` is not positive or `StatusCode` is outside the
400-599 range.
