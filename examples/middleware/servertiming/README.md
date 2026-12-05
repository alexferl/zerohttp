# Server-Timing Example

This example demonstrates the Server-Timing middleware. Metrics appear in the
browser developer tools Performance panel.

## Features

- Automatic `total` metric for the handler chain
- Custom metrics recorded with `servertiming.AddDuration` and `servertiming.Start`
- Metrics with descriptions

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Endpoint     | Description                              |
|--------------|------------------------------------------|
| `GET /`      | Total request timing and a handler metric |
| `GET /users` | A simulated database call reported as a metric |

## Test Commands

### Total and handler timing
```bash
curl -i http://localhost:8080/
```

Shows:
```
Server-Timing: total;dur=5.412, handler;dur=5.301
```

### Database timing
```bash
curl -i http://localhost:8080/users
```

Shows:
```
Server-Timing: total;dur=10.523, db;dur=10.411
```

## How It Works

`servertiming.New()` buffers responses up to `MaxBufferSize` (1MB by default)
so the header can be written after the handler returns. Handlers record their
own metrics through the request context:

```go
defer servertiming.Start(r.Context(), "handler")()

start := time.Now()
doDatabaseCall()
servertiming.AddDuration(r.Context(), "db", time.Since(start))
```

Responses larger than the buffer, or responses that call `Flush`, are sent
with the metrics collected so far.
