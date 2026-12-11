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
    Logger: log.NewDefaultLogger(),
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

By default all fields are included.

## Body logging

Request and response bodies are not logged by default. Enable them explicitly:

```go
requestlogger.Config{
    LogRequestBody:  true,
    LogResponseBody: true,
    MaxBodySize:     new(2048),
}
```

Body logging is opt-in because it costs allocations and can expose secrets.
Values of common sensitive fields (`password`, `token`, `secret`,
`authorization`, and similar) are masked automatically. Add your own names with
`SensitiveFields`.

Request body logging tees the body as the handler reads it. It does not replace
or truncate the stream, so body size limits still apply and the handler sees the
same bytes and errors as without logging. Only the bytes the handler reads are
logged.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Logger` | `slog.Default()` | Logger used to write request logs. |
| `Enabled` | `true` | Turn logging off entirely |
| `LogErrors` | `true` | Log handler errors. Pointer field; set `new(false)` to disable. |
| `Fields` | all | Fields to include |
| `ExcludedPaths` | none | Paths that skip logging |
| `IncludedPaths` | none | If set, body logging only for these paths |
| `LogRequestBody` | `false` | Log request bodies |
| `LogResponseBody` | `false` | Log response bodies |
| `MaxBodySize` | `1024` | Maximum bytes logged per body |
| `SensitiveFields` | common names | Fields masked in body logs |
| `CustomFields` | none | Function returning extra key/value pairs |

`CustomFields` runs once per request after the handler completes:

```go
requestlogger.Config{
    CustomFields: func(r *http.Request) []any {
        return []any{"tenant", tenantFrom(r)}
    },
}
```
