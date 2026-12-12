# pprof Example

This example demonstrates Go's pprof profiling integration with zerohttp for runtime profiling and debugging.

## Features

- Basic authentication with credentials from environment variables
- IP allowlist (localhost-only by default)
- CPU, heap, goroutine, and other profile types
- Trace and execution analysis

## Running the Example

```bash
PPROF_USERNAME=pprof PPROF_PASSWORD=secret go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

All pprof endpoints are available at `/debug/pprof/`:

| Endpoint                        | Description                     |
|---------------------------------|---------------------------------|
| `GET /debug/pprof/`             | Index page listing all profiles |
| `GET /debug/pprof/cmdline`      | Command line arguments          |
| `GET /debug/pprof/profile`      | CPU profile (30s sampling)      |
| `GET /debug/pprof/symbol`       | Symbol lookup                   |
| `GET /debug/pprof/trace`        | Execution trace                 |
| `GET /debug/pprof/heap`         | Heap memory profile             |
| `GET /debug/pprof/allocs`       | Allocation profile              |
| `GET /debug/pprof/goroutine`    | Goroutine stack dump            |
| `GET /debug/pprof/threadcreate` | OS thread creation profile      |
| `GET /debug/pprof/block`        | Blocking operations profile     |
| `GET /debug/pprof/mutex`        | Mutex contention profile        |

## Test Commands

### View the pprof index page
```bash
curl -u pprof:secret http://localhost:8080/debug/pprof/
```

### Capture a 5-second CPU profile
```bash
curl -u pprof:secret http://localhost:8080/debug/pprof/profile?seconds=5 -o cpu.prof
```

### Get heap memory profile
```bash
curl -u pprof:secret http://localhost:8080/debug/pprof/heap -o heap.prof
```

### View goroutine stack dump
```bash
curl -u pprof:secret http://localhost:8080/debug/pprof/goroutine?debug=1
```

### Analyze profiles with Go's pprof tool
```bash
go tool pprof -http=:8081 cpu.prof
go tool pprof -http=:8081 heap.prof
```

## Configuration Examples

### Custom prefix and credentials
```go
pp := pprof.New(app, pprof.Config{
    Prefix: "/admin/pprof",
    Auth: &pprof.AuthConfig{
        Username: "admin",
        Password: "secret",
    },
})
```

### Allow specific IP ranges
```go
pp := pprof.New(app, pprof.Config{
    AllowedIPs: []string{"10.0.0.0/8", "192.168.1.100"},
})
```

### Trust a reverse proxy's forwarded client IP
```go
pp := pprof.New(app, pprof.Config{
    AllowedIPs: []string{"10.0.0.0/8"},
    TrustProxy: true,
})
```

Only enable `TrustProxy` when the proxy sets or overwrites `X-Forwarded-For` or `X-Real-IP`.

### Disable specific profiles
```go
pp := pprof.New(app, pprof.Config{
    EnableBlock: new(false),
    EnableMutex: new(false),
})
```

## Security Notes

- pprof endpoints are **localhost-only** by default
- The example reads credentials from `PPROF_USERNAME` and `PPROF_PASSWORD` so it never logs a password
- The allowlist sees the TCP peer address; behind a same-host reverse proxy every request appears to come from `127.0.0.1`, so the allowlist does not restrict external clients
- Set `TrustProxy: true` only when the proxy sets or overwrites `X-Forwarded-For` or `X-Real-IP`; otherwise clients can spoof those headers
- When no auth config is provided, the package auto-generates a secure password; generation failure stops startup
- Partial auth configs in which only a username or only a password is set panic
- Always use authentication in production environments
- Consider disabling pprof entirely in production if not needed
- Prefer a separate admin listener via `pprof.NewHandler` when profiling must stay off the application server
