# slog Logger Example

This example demonstrates using `log/slog` with zerohttp.

The `log.NewSlogLogger` adapter implements zerohttp's `log.Logger` interface on top of a `slog.Logger`. Level filtering and output formatting stay with slog, while zerohttp middleware and handlers keep using the same Logger interface.

## Features

- JSON structured logging through `slog.NewJSONHandler`
- slog level filtering with `slog.HandlerOptions`
- Persistent fields with `WithFields`
- Request context propagation with `WithContext`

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

- The adapter logs `Panic` and `Fatal` at error level before panicking or exiting.
- `WithContext` passes the request context to the slog handler. The default slog handlers do not use it, but custom handlers can extract values from it.
- Set `slog.HandlerOptions.Level` to control filtering. The adapter does not expose `SetLevel`.
