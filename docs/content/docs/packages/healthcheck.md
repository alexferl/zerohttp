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

The default handlers return `200 OK` with the body `ok`. They are static checks: they do not inspect dependencies, so a process that is running but unable to serve traffic still reports ready until you supply a readiness handler that checks the real state.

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
| `DisableLiveness` | `false` | Skip liveness registration |
| `ReadinessEndpoint` | `/readyz` | Readiness path |
| `ReadinessHandler` | `200 ok` | Readiness handler |
| `DisableReadiness` | `false` | Skip readiness registration |
| `StartupEndpoint` | `/startupz` | Startup path |
| `StartupHandler` | `200 ok` | Startup handler |
| `DisableStartup` | `false` | Skip startup registration |

`DefaultConfig()` returns a fresh copy of the default configuration. Modify the returned value to customize endpoints without changing later defaults.

Disabled probes are not registered at all, so requests to their endpoints return `404`. `New` panics when two enabled probes use the same endpoint, because the second registration would otherwise silently replace the first.

## Metrics

Probe requests are recorded by the metrics middleware like any other route. Add the probe endpoints to `ExcludedPaths` in the metrics configuration to keep health traffic out of request metrics:

```go
app := zh.New(zh.Config{
    Metrics: metrics.Config{
        Enabled:       new(true),
        ExcludedPaths: []string{"/livez", "/readyz", "/startupz"},
    },
})
healthcheck.New(app)
```

## Kubernetes probes

Point the probe manifests at the matching endpoints. A failing liveness probe restarts the container; a failing readiness probe removes it from service endpoints without a restart.

## API reference

[`healthcheck` on pkg.go.dev](https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2/healthcheck)
