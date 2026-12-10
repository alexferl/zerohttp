---
title: Configuration
weight: 5
---

zerohttp is configured with a struct. Zero values select the defaults, so you
only set what you want to change.

## Basic configuration

```go
app := zh.New(zh.Config{
    Addr: "localhost:8080",
    RequestBodySize: requestbodysize.Config{
        MaxBytes: 5 * 1024 * 1024, // 5 MiB
    },
})
```

The HTTP server listens on `localhost:8080` by default. The HTTPS server listens
on `localhost:8443` and starts when a certificate is configured.

## TLS

```go
app := zh.New(zh.Config{
    Addr: ":80",
    TLS: zh.TLSConfig{
        Addr:     ":443",
        CertFile: "cert.pem",
        KeyFile:  "key.pem",
        MinVersion: tls.VersionTLS13,
    },
})
```

`RedirectHTTP` redirects plain HTTP to HTTPS and is enabled by default when both
servers run. It is a pointer field so a partial config keeps the secure default:
set `RedirectHTTP: new(false)` to disable it explicitly. `MinVersion` defaults
to TLS 1.3.

## Default middleware

The secure defaults can be tuned individually through the config:

```go
app := zh.New(zh.Config{
    RequestID:       requestid.Config{ /* ... */ },
    Recover:         recover.Config{ /* ... */ },
    RequestLogger:   requestlogger.Config{ /* ... */ },
    SecurityHeaders: securityheaders.Config{ /* ... */ },
    RequestBodySize: requestbodysize.Config{ MaxBytes: 2 << 20 },
})
```

Disable them all, or replace the chain:

```go
app := zh.New(zh.Config{
    DisableDefaultMiddlewares: true,
    DefaultMiddlewares: []zh.MiddlewareFunc{
        requestid.New(),
        recover.New(),
    },
})
```

## Server middleware

`ServerMiddleware` wraps the router before routing. Unlike `Use`, it also runs
for unmatched routes and pre-router errors:

```go
reg := metrics.NewRegistry()

app := zh.New(zh.Config{
    ServerMiddleware: []zh.MiddlewareFunc{
        metrics.NewMiddleware(reg),
    },
})
```

## Logger and validator

```go
app := zh.New(zh.Config{
    Logger:    log.NewSlogLogger(slog.Default()),
    Validator: myValidator,
})
```

## Lifecycle

`Start` blocks until the server stops. `Shutdown` drains connections with the
context deadline you provide:

```go
go func() {
    <-sigCh
    ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()
    _ = app.Shutdown(ctx)
}()

log.Fatal(app.Start())
```

Startup and shutdown hooks are available through `zh.Config.Lifecycle`.
