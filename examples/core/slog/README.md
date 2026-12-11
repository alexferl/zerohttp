# slog Logger Example

This example demonstrates using `log/slog` directly with zerohttp. `Config.Logger`
is a `*slog.Logger`, so no adapter is required.

## Features

- JSON structured logging through `slog.NewJSONHandler`
- slog level filtering with `slog.HandlerOptions`
- Request-scoped logger from `log.FromContext`
- Persistent fields with `With`

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Endpoint    | Description                                    |
|-------------|------------------------------------------------|
| `GET /demo` | Logs at debug, info, warn, and error levels    |

## Test Command

```bash
curl -i http://localhost:8080/demo
```

The response returns JSON, and the server prints JSON log lines to stdout:

```json
{"time":"...","level":"DEBUG","msg":"debug message","request_id":"demo-123","detail":"..."}
{"time":"...","level":"INFO","msg":"info message","request_id":"demo-123","path":"/demo"}
{"time":"...","level":"WARN","msg":"warning message","request_id":"demo-123","attempt":1}
{"time":"...","level":"ERROR","msg":"error message","request_id":"demo-123","error":"example error"}
```

## Notes

- The server injects its configured logger into every request context.
  `log.FromContext(r.Context())` returns it, and falls back to `slog.Default()`
  when no logger is present.
- `With` derives a logger that adds fields to every record, which is how
  `request_id` appears on each line.
- Set `slog.HandlerOptions.Level` to control filtering.
- To use another logging library, implement a `slog.Handler` and wrap it with
  `slog.New`.
