---
title: Middleware
weight: 2
---

Middleware is any `func(http.Handler) http.Handler`. zerohttp does not define a
new middleware type, so middleware written for `net/http` works unchanged.

## Applying middleware

Global middleware runs for every route:

```go
app.Use(
    csrf.New(csrf.Config{HMACKey: key}),
    compress.New(),
)
```

Route middleware runs only for that route:

```go
app.GET("/reports", reports, authMiddleware)
```

Group middleware runs for routes in the group:

```go
app.Group(func(api zh.Router) {
    api.Use(authMiddleware)
    api.GET("/admin", admin)
})
```

`Use` applies to routes registered after the call. Call it before registering
any routes in that scope or its nested groups; it panics otherwise.

## Built-in middleware

`zh.New()` installs secure defaults for every request:

- Request ID generation
- Panic recovery
- Request body size limits (1 MiB by default)
- Security headers
- Request logging

Customize them through `zh.Config`, or disable them:

```go
app := zh.New(zh.Config{
    DisableBuiltinMiddlewares: true,
})
```

You can also replace the built-in chain and install your own server-level
middleware:

```go
app := zh.New(zh.Config{DisableBuiltinMiddlewares: true})
app.Pre(
    requestid.New(),
    recover.New(),
)
```

`Pre` middleware wraps the router, so it runs before routing and also for 404
responses and pre-router errors. Use `Use` for route-level middleware.

## Writing middleware

```go
func timing(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        start := time.Now()
        next.ServeHTTP(w, r)
        log.Printf("%s %s took %s", r.Method, r.URL.Path, time.Since(start))
    })
}

app.Use(timing)
```

To read the status code after the handler runs, wrap the `http.ResponseWriter`
and record `WriteHeader`. See the
[request logger](https://pkg.go.dev/github.com/alexferl/zerohttp/middleware/requestlogger)
for a complete implementation.

## Available middleware

See [Middleware]({{< ref "/docs/middleware" >}}) for the full list, or browse
[pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/middleware) for
configuration details.
