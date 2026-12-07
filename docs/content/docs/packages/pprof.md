---
title: Profiling
weight: 90
---

`pprof` registers the standard Go profiling handlers with authentication and an IP allowlist enabled by default. Profiling endpoints expose process internals, so zerohttp does not serve them unauthenticated.

## Quick start

```go
app := zh.New()
pp := pprof.New(app)

log.Printf("pprof credentials: %s / %s", pp.Auth.Username, pp.Auth.Password)
```

Profiles are available under `http://localhost:8080/debug/pprof/`. When `Auth` is nil, a random password is generated and stored in `pp.Auth`.

## Endpoints

| Endpoint | Profile |
|---|---|
| `GET /debug/pprof/` | Index page |
| `GET /debug/pprof/cmdline` | Command line arguments |
| `GET /debug/pprof/profile` | CPU profile, 30 seconds by default |
| `GET /debug/pprof/symbol` | Symbol lookup |
| `GET /debug/pprof/trace` | Execution trace |
| `GET /debug/pprof/heap` | Heap profile |
| `GET /debug/pprof/goroutine` | Goroutine profile |
| `GET /debug/pprof/threadcreate` | Thread creation profile |
| `GET /debug/pprof/block` | Block profile |
| `GET /debug/pprof/mutex` | Mutex profile |

Each handler can be disabled with the matching `Enable*` field (`EnableIndex`, `EnableCmdline`, `EnableProfile`, `EnableSymbol`, `EnableTrace`, `EnableHeap`, `EnableGoroutine`, `EnableThreadCreate`, `EnableBlock`, `EnableMutex`).

## Configuration

| Field | Default | Description |
|---|---|---|
| `Prefix` | `/debug/pprof` | Base path for all endpoints |
| `Auth` | nil (generated password) | Basic auth credentials |
| `AllowedIPs` | `127.0.0.1/8`, `::1/128` | IP and CIDR allowlist |
| `Enable*` | true | Toggle individual profiles |

Set `Auth: &pprof.AuthConfig{}` with empty username and password to disable authentication. Set `AllowedIPs` to an empty slice to allow any IP, keeping auth in place.

Custom credentials and prefix:

```go
pprof.New(app, pprof.Config{
    Prefix: "/admin/pprof",
    Auth: &pprof.AuthConfig{
        Username: "admin",
        Password: "secret",
    },
})
```

## Security

Profiles can reveal function names, file paths, and memory contents. Keep the localhost allowlist in production, or place the endpoints behind your own auth middleware and network policy.

## API reference

[`pprof` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/pprof)
