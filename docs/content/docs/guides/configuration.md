---
title: Configuration
weight: 5
---

zerohttp is configured with a struct. Zero values select the defaults, so you
only set what you want to change.

## Basic configuration

```go
app := zh.New(zh.Config{
    HTTP: zh.HTTPConfig{Addr: "localhost:8080"},
    RequestBodySize: requestbodysize.Config{
        MaxBytes: 5 * 1024 * 1024, // 5 MiB
    },
})
```

The HTTP server listens on `localhost:8080` by default. The HTTPS server listens
on `localhost:8443` and starts when a certificate is configured. The full field
list is in the [configuration reference](configuration-reference/).

## TLS

```go
app := zh.New(zh.Config{
    HTTP: zh.HTTPConfig{Addr: ":80"},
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
set `RedirectHTTP: new(false)` to disable it explicitly.

Configs created by zerohttp use `MinVersion: tls.VersionTLS13` and
`NextProtos: []string{"h2", "http/1.1"}`. A supplied `TLS.Server` keeps its own
`tls.Config` values; setting a TLS option overrides only that option, and when
the server has no `tls.Config` at all one is created with those defaults.

## Address precedence and disabling servers

The selected HTTP address is, in order: `HTTP.Listener`, a non-empty
`HTTP.Server.Addr`, then `HTTP.Addr`. A custom listener wins over both address
fields. Setting `HTTP.Addr` and a different `HTTP.Server.Addr` panics at
construction instead of silently ignoring one. When `HTTP.Server.Addr` is
empty, `HTTP.Addr` is applied to it, so a custom server never falls back to
`net/http`'s port 80 default. The HTTPS address follows the same rules with the
`TLS` fields.

Plain HTTP can be disabled explicitly:

```go
app := zh.New(zh.Config{
    HTTP: zh.HTTPConfig{Enabled: new(false)},
    TLS: zh.TLSConfig{
        CertFile: "cert.pem",
        KeyFile:  "key.pem",
    },
})
```

`TLS.Enabled` is auto-detected when nil. Set it to `new(true)` to require TLS, or
`new(false)` to disable HTTPS, HTTP/3, WebTransport, and automatic redirects.
Combining `Enabled: new(false)` with an explicit server, listener, autocert
manager, or QUIC server panics.

Disabling HTTP also disables the HTTP-01 ACME challenge listener used by
AutoTLS. Certificate issuance can still use TLS-ALPN-01.

## Built-in middleware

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
app := zh.New(zh.Config{DisableBuiltinMiddlewares: true})
app.Pre(
    requestid.New(),
    recover.New(),
)
```

## Pre-routing middleware

`app.Pre` installs middleware that wraps the router before routing. Unlike
`Use`, it also runs for unmatched routes and pre-router errors, and it can
rewrite the request path before the router selects a route:

```go
app := zh.New()
app.Pre(
    versioningMiddleware,
    authMiddleware,
)

app.Use(routeOnlyMiddleware)
```

## Defaults and unset fields

Each config type applies its package defaults to the fields you leave zero. A
non-nil slice or map replaces the default, so an empty non-nil value clears it:

```go
app.Use(cors.New(cors.Config{
    AllowedOrigins: []string{},
}))
```

Fields that use pointers distinguish "not set" from an explicit zero:

```go
app.Use(csrf.New(csrf.Config{
    HMACKey:      key,
    CookieMaxAge: new(0), // session cookie instead of 24 hours
}))
```

Package defaults are returned by functions such as `cors.DefaultConfig()`. Each
call returns a fresh copy, so modifying it affects only that config value.
Constructors snapshot their config: after `New` returns, mutating the config
value or any slice, map, or pointer target it refers to does not change the
running server.

## Logger and validator

```go
app := zh.New(zh.Config{
    Logger:    slog.Default(),
    Validator: myValidator,
})
```

## Lifecycle

`Start(ctx)` runs pre-startup and startup hooks before any listener accepts
traffic, serves every configured server, and shuts down gracefully when `ctx`
is canceled. If a server fails at runtime, `Start` stops every other server and
returns the joined errors.

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
defer stop()

if err := app.Start(ctx); err != nil {
    log.Fatal(err)
}
```

`Shutdown` drains connections with the context deadline you provide. Request
contexts are cancelled only after in-flight requests finish, and shutdown is
idempotent: later calls wait for the first one and return the same result. Call
it directly when you need a custom deadline instead of the default used by
context cancellation.

Startup and shutdown hooks are available through `zh.Config.Lifecycle`.
