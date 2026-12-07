---
title: Request ID
weight: 280
---

Request ID generation middleware. Reuses the [W3C Trace Context](https://www.w3.org/TR/trace-context/) trace ID when no request ID is supplied.

## Usage

```go
// Use defaults
app.Use(requestid.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Header` | "X-Request-Id" | Header is the header name for the request ID. |
| `Generator` | GenerateRequestID | Generator is a custom function to generate request IDs. The default generator uses crypto/rand (CSPRNG) for 128 bits of entropy. |
| `ContextKey` | package-provided ContextKey | ContextKey is the key to store the request ID in context. |
| `UseTraceID` | true | UseTraceID uses the trace ID from a valid W3C traceparent header as the request ID when no request ID header is present. Use a pointer to distinguish between "not set" and "explicitly false". |
