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

| Field | Default | Description |
|---|---|---|
| `Logger` | `slog.Default()` | Logger used to report recovered panics. |
| `StackSize` | 4KB | StackSize is the maximum size of the stack trace in bytes. |
| `EnableStackTrace` | true | EnableStackTrace determines if stack traces should be included. Use a pointer to distinguish between "not set" and "explicitly false". |
| `RequestIDHeader` | "X-Request-Id" | RequestIDHeader is the header name for the request ID. This should match the header configured in RequestIDConfig. |
