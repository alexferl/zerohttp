---
title: Profiling
weight: 90
---

`pprof` registers the standard Go profiling handlers with authentication and an IP allowlist enabled by default. Profiling endpoints expose process internals, so zerohttp does not serve them unauthenticated.

## Quick start

```go
app := zh.New()
pp := pprof.New(app)
if pp.Auth != nil {
    log.Printf("pprof credentials: %s / %s", pp.Auth.Username, pp.Auth.Password)
}
```

Profiles are available under `http://localhost:8080/debug/pprof/`. When `Auth` is nil, a random password is generated and stored in `pp.Auth`. Log the generated password only for local development; in production, supply credentials through configuration or a secret manager. When authentication is disabled with `Auth: &pprof.AuthConfig{}`, `pp.Auth` is nil.

## Separate admin server

`NewHandler` returns a plain `http.Handler`, so pprof can run on a dedicated admin listener instead of the application server:

```go
handler, pp := pprof.NewHandler()
admin := &http.Server{Addr: "127.0.0.1:6060", Handler: handler}
go admin.ListenAndServe()
```

`New` accepts any router that provides `GET`, `POST`, and `Logger`; `*zh.Server` satisfies that interface.

## Endpoints

| Endpoint | Profile |
|---|---|
| `GET /debug/pprof/` | Index page |
| `GET /debug/pprof/cmdline` | Command line arguments |
| `GET /debug/pprof/profile` | CPU profile, 30 seconds by default |
| `GET /debug/pprof/symbol` | Symbol lookup |
| `GET /debug/pprof/trace` | Execution trace |
| `GET /debug/pprof/heap` | Heap profile |
| `GET /debug/pprof/allocs` | Allocation profile |
| `GET /debug/pprof/goroutine` | Goroutine profile |
| `GET /debug/pprof/threadcreate` | Thread creation profile |
| `GET /debug/pprof/block` | Block profile |
| `GET /debug/pprof/mutex` | Mutex profile |

Each handler can be disabled with the matching `Enable*` field (`EnableIndex`, `EnableCmdline`, `EnableProfile`, `EnableSymbol`, `EnableTrace`, `EnableHeap`, `EnableAllocs`, `EnableGoroutine`, `EnableThreadCreate`, `EnableBlock`, `EnableMutex`). Disabled profiles are unreachable through the index page as well as their direct paths.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Prefix` | `/debug/pprof` | Base path for all endpoints |
| `Auth` | nil (generated password) | Basic auth credentials |
| `AllowedIPs` | `127.0.0.1/8`, `::1/128` | IP and CIDR allowlist |
| `TrustProxy` | `false` | Use forwarded client IP headers for `AllowedIPs` |
| `Enable*` | true | Toggle individual profiles |

`Prefix` is normalized: `"/debug/pprof/"`, `"/debug//pprof"`, and `"debug/pprof"` all mount at `/debug/pprof`. The normalized value is stored in `pp.Config.Prefix`.

Set `Auth: &pprof.AuthConfig{}` with empty username and password to disable authentication. A partial `AuthConfig` with only one field set panics, so an account with an empty username or password cannot be created. If the random password cannot be generated, `pprof.New` panics instead of falling back to a known password. Set `AllowedIPs` to an empty slice to allow any IP, keeping auth in place.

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

The allowlist only sees the TCP peer address. Behind a same-host reverse proxy every request arrives from `127.0.0.1`, so the default allowlist does not restrict external clients. In that setup:

- Set `TrustProxy: true` only when the proxy sets or overwrites `X-Forwarded-For` or `X-Real-IP`. If clients can reach the application directly, they can spoof those headers and bypass the allowlist.
- If the proxy does not sanitize forwarded headers, disable the IP allowlist with `AllowedIPs: []string{}` and rely on authentication and network policy instead.

Run pprof on a separate admin listener with `NewHandler` when possible, so profiling endpoints are not exposed through the application server at all.

## API reference

[`pprof` on pkg.go.dev](https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2/pprof)
