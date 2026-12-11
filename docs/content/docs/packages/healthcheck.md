---
title: Health Checks
weight: 30
---

`healthcheck` registers Kubernetes-style liveness, readiness, and startup probes.

## Quick start

```go
app := zh.New()
healthcheck.New(app)
```

| Endpoint | Default | Meaning |
|---|---|---|
| `GET /livez` | `/livez` | The process is running |
| `GET /readyz` | `/readyz` | The app can receive traffic |
| `GET /startupz` | `/startupz` | Initial startup finished |

The default handlers return `200 OK` with the body `ok`.

## Custom handlers

Readiness usually checks downstream dependencies:

```go
healthcheck.New(app, healthcheck.Config{
    ReadinessHandler: func(w http.ResponseWriter, r *http.Request) error {
        if !db.IsConnected() {
            return zh.NewProblemDetail(http.StatusServiceUnavailable, "database not ready")
        }
        return zh.Render.Text(w, http.StatusOK, "ready")
    },
})
```

Handlers use the standard `zh.HandlerFunc` signature, so returning an error renders a Problem Details response.

## Configuration

| Field | Default | Description |
|---|---|---|
| `LivenessEndpoint` | `/livez` | Liveness path |
| `LivenessHandler` | `200 ok` | Liveness handler |
| `ReadinessEndpoint` | `/readyz` | Readiness path |
| `ReadinessHandler` | `200 ok` | Readiness handler |
| `StartupEndpoint` | `/startupz` | Startup path |
| `StartupHandler` | `200 ok` | Startup handler |

`DefaultConfig()` returns a fresh copy of the default configuration. Modify the returned value to customize endpoints without changing later defaults.

## Kubernetes probes

Point the probe manifests at the matching endpoints. A failing liveness probe restarts the container; a failing readiness probe removes it from service endpoints without a restart.

## API reference

[`healthcheck` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/healthcheck)
