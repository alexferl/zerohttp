---
title: Request Logger
weight: 290
---

The `requestlogger` middleware writes structured logs for every request. It is
installed by default, so most services only need to tune it through
`zh.Config`:

```go
app := zh.New(zh.Config{
    RequestLogger: requestlogger.Config{
        ExcludedPaths: []string{"/healthz", "/readyz"},
    },
})
```

Use it standalone when you are not using `zh.New`:

```go
app.Use(requestlogger.New(requestlogger.Config{
    Fields: []requestlogger.LogField{
        requestlogger.FieldMethod,
        requestlogger.FieldPath,
        requestlogger.FieldStatus,
        requestlogger.FieldDurationHuman,
    },
}))
```

## Fields

`Fields` selects what is logged. The available fields are:

`method`, `uri`, `path`, `host`, `protocol`, `referer`, `user_agent`,
`status`, `duration_ns`, `duration_human`, `remote_addr`, `client_ip`,
`request_id`, `request_body`, and `response_body`.

The default set includes every field except the two body fields. Configured
fields are always emitted, even when their value is empty, so records keep a
stable shape. `request_id` is an empty string when the request has no
`X-Request-ID` header. `client_ip` is the host part of `remote_addr` (or the
address set by the `realip` middleware).

`uri` and `referer` redact the values of query parameters named in
`SensitiveFields`. The rest of the URL is unchanged.

## Body logging

Request and response bodies are not logged by default. Enable them explicitly:

```go
requestlogger.Config{
    LogRequestBody:  true,
    LogResponseBody: true,
    MaxBodySize:     new(2048),
}
```

`MaxBodySize` bounds each captured body and must be positive for body logging
to run. An explicit zero disables body logging, so capture never buffers
an unbounded body. Truncated bodies end with `...`.

Body logging is opt-in because it costs allocations and can expose secrets.
Values of common sensitive fields (`password`, `token`, `secret`,
`authorization`, and similar) are masked automatically. Add your own names with
`SensitiveFields`.

Masking applies to JSON object and array fields and to `key=value` bodies such
as form data. JSON masking replaces only the sensitive values, so formatting and
number precision are preserved. Truncated or malformed JSON is redacted
entirely, because a partial value may still contain a secret.

Request body logging tees the body as the handler reads it. It does not replace
or truncate the stream, so body size limits still apply and the handler sees the
same bytes and errors as without logging. Only the bytes the handler reads are
logged.

## Panics

When a handler panics, the middleware logs the request once with the request
context before the panic continues to the `recover` middleware. If the handler
had not written a response, the logged status is `500`.

Cache background refreshes have no client request and are not logged.

## Configuration

Logs use the request-scoped logger from `log.FromContext`, falling back to
`slog.Default()`. The server populates the request context from
`Config.Logger`.

| Field | Default | Description |
|---|---|---|
| `Enabled` | `true` | Turn logging off entirely |
| `LogErrors` | `true` | Log handler errors. Pointer field; set `new(false)` to disable. |
| `Fields` | all except bodies | Fields to include |
| `ExcludedPaths` | none | Paths that skip logging |
| `IncludedPaths` | none | If set, body logging only for these paths |
| `LogRequestBody` | `false` | Log request bodies |
| `LogResponseBody` | `false` | Log response bodies |
| `MaxBodySize` | `1024` | Maximum bytes logged per body. Nil uses the default; an explicit 0 disables body logging; a negative value panics. |
| `SensitiveFields` | common names | Values masked in bodies and query strings |
| `CustomFields` | none | Function returning extra key/value pairs |

`CustomFields` runs once per request after the handler completes:

```go
requestlogger.Config{
    CustomFields: func(r *http.Request) []any {
        return []any{"tenant", tenantFrom(r)}
    },
}
```
