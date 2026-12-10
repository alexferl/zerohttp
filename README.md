# zerohttp

[![CI](https://github.com/alexferl/zerohttp/actions/workflows/test.yaml/badge.svg)](https://github.com/alexferl/zerohttp/actions/workflows/test.yaml)
[![Go Reference](https://pkg.go.dev/badge/github.com/alexferl/zerohttp.svg)](https://pkg.go.dev/github.com/alexferl/zerohttp)
[![Coverage](https://coveralls.io/repos/github/alexferl/zerohttp/badge.svg?branch=master)](https://coveralls.io/github/alexferl/zerohttp?branch=master)
[![Release](https://img.shields.io/github/v/release/alexferl/zerohttp)](https://github.com/alexferl/zerohttp/releases/latest)

A lightweight, secure-by-default HTTP framework for Go. Built on `net/http` with zero external dependencies.

## Why zerohttp?

**Built on stdlib, not instead of it.** zerohttp builds on Go's `net/http` rather than replacing it, so your handlers stay standard `http.HandlerFunc` and work with existing middleware and tooling.

**Secure by default.** Sensible security headers, request body limits, panic recovery, and request IDs are applied automatically for every request.

**Zero dependencies.** Single module, standard library only, so your service stays lean and easy to upgrade.

**Handler errors that make sense.** Handlers return `error`, and RFC 9457 Problem Details responses are generated for you automatically.

**OpenAPI 3.1 from the same types.** Typed handlers declare their request and response structs, and the spec is generated from them, so documentation, validation, and binding cannot drift apart.

## Features

- **Zero dependencies** - Single module, no external deps
- **Secure by default** - Security headers, body limits, recovery, request IDs enabled automatically
- **Standard library foundation** - Built on `net/http`, works with any `http.Handler` middleware
- **Handler errors** - Return `error`, get proper HTTP responses automatically
- **Request binding** - JSON, form, multipart, and query params to structs with struct tags
- **Validation** - Built-in struct validation with 40+ validators
- **Problem Details** - RFC 9457 compliant error responses
- **Middleware** - CORS, rate limiting, auth, circuit breaker, adaptive load shedding, and more
- **API versioning** - Path, header, and vendor media type negotiation, with deprecation and sunset support
- **Web standards** - Problem Details, Digest Fields, Deprecation/Sunset, Prefer, 103 Early Hints, Alt-Svc, and more (see [Standards](#standards))
- **Route introspection** - List routes and label requests by route pattern
- **OpenAPI 3.1** - Generate a spec from typed handlers and your bind/validate structs
- **Metrics** - Optional Prometheus-compatible metrics on a dedicated server
- **Lifecycle hooks** - Pre/post startup and shutdown hooks
- **Pluggable** - Bring your own validator, tracer, HTTP/3, WebSocket, SSE

## Standards

zerohttp implements these HTTP standards in its core packages and middleware.
For large specifications, the table lists the supported scope rather than
claiming full compliance:

| Standard | Coverage |
|----------|----------|
| [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html) | Problem Details for HTTP APIs, including validation errors |
| [RFC 9530](https://www.rfc-editor.org/rfc/rfc9530.html) | Digest Fields (`Content-Digest`, `Repr-Digest`) |
| [RFC 9745](https://www.rfc-editor.org/rfc/rfc9745.html) | `Deprecation` header |
| [RFC 8594](https://www.rfc-editor.org/rfc/rfc8594.html) | `Sunset` header |
| [RFC 8288](https://www.rfc-editor.org/rfc/rfc8288.html) | `Link` headers for deprecation, pagination, and early hints |
| [RFC 7240](https://www.rfc-editor.org/rfc/rfc7240.html) | `Prefer` and `Preference-Applied` |
| [RFC 8297](https://www.rfc-editor.org/rfc/rfc8297.html) | `103 Early Hints` |
| [RFC 7838](https://www.rfc-editor.org/rfc/rfc7838.html) | `Alt-Svc` for HTTP/3 |
| [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) | Conditional requests, range requests, and content coding in the relevant packages |
| [RFC 9111](https://www.rfc-editor.org/rfc/rfc9111.html) | Shared-cache subset: freshness, `Vary`, revalidation, stale serving, request directives |
| [RFC 5861](https://www.rfc-editor.org/rfc/rfc5861.html) | `stale-while-revalidate` in the cache middleware |
| [RFC 6265](https://www.rfc-editor.org/rfc/rfc6265.html) | Cookies through `net/http` |
| [RFC 7578](https://www.rfc-editor.org/rfc/rfc7578.html) | `multipart/form-data` binding |
| [RFC 8259](https://www.rfc-editor.org/rfc/rfc8259.html) | JSON binding and rendering through `encoding/json` |
| [RFC 3339](https://www.rfc-editor.org/rfc/rfc3339.html) | Date and time formatting through the standard library |
| [RFC 7617](https://www.rfc-editor.org/rfc/rfc7617.html) | HTTP Basic authentication middleware |
| [RFC 2104](https://www.rfc-editor.org/rfc/rfc2104.html) | HMAC request signing middleware |
| [RFC 6797](https://www.rfc-editor.org/rfc/rfc6797.html) | HTTP Strict Transport Security in the security headers middleware |
| [W3C Server-Timing](https://www.w3.org/TR/server-timing/) | Server-Timing middleware |
| [W3C Trace Context](https://www.w3.org/TR/trace-context/) | `traceparent` and `tracestate` propagation in the tracer middleware |
| [IETF RateLimit headers](https://datatracker.ietf.org/doc/draft-ietf-httpapi-ratelimit-headers/) | `RateLimit-*` headers in the rate limit middleware (draft) |

## Installation

```shell
go get github.com/alexferl/zerohttp
```

Requires Go 1.27 or later.

## Quick Start

```go
package main

import (
    "log"
    "net/http"

    zh "github.com/alexferl/zerohttp"
)

func main() {
    app := zh.New()

    app.GET("/hello/{name}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
        name := zh.Param(r, "name")
        return zh.Render.JSON(w, http.StatusOK, zh.M{"message": "Hello, " + name + "!"})
    }))

    log.Fatal(app.Start())
}
```

```shell
go run main.go
curl http://localhost:8080/hello/world
{"message":"Hello, world!"}
```

## Examples

See the [`examples/`](examples/) directory for focused examples.

Start from [`zerohttp-starter`](https://github.com/alexferl/zerohttp-starter):
a minimal API starter with typed CRUD, validation, Problem Details, OpenAPI,
health probes, configuration, metrics, tracing, and Docker.

Example applications built on the starter:

- [`zerohttp-example-fullstack`](https://github.com/alexferl/zerohttp-example-fullstack):
  a full-stack starter with a Solid SPA embedded in the Go binary, cookie JWT
  sessions with CSRF, MongoDB and Redis support, and observability.
- [`zerohttp-example-gateway`](https://github.com/alexferl/zerohttp-example-gateway):
  an API gateway with routing, authentication, weighted traffic, resilience,
  and tracing.
- [`zerohttp-example-edge-cache`](https://github.com/alexferl/zerohttp-example-edge-cache):
  an RFC 9111 edge cache with Redis, purge, signed URLs, and tracing.
- [`zerohttp-example-jobs`](https://github.com/alexferl/zerohttp-example-jobs):
  a simulated pipeline runner with live SSE job logs, Redis Streams replay,
  and Pub/Sub fan-out across replicas.

Integrations such as Redis storage, JWT/JWKS authentication, OpenTelemetry
tracing, and distributed rate-limit stores live in
[`zerohttp-contrib`](https://github.com/alexferl/zerohttp-contrib).

### Request Binding & Validation

```go
type CreateUserRequest struct {
    Name  string `json:"name" validate:"required,min=2,max=50"`
    Email string `json:"email" validate:"required,email"`
}

app.POST("/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    var req CreateUserRequest
    if err := zh.BindAndValidate(r, &req); err != nil {
        return err // Automatic Problem Details response
    }
    // Process valid request...
    return zh.R.JSON(w, http.StatusCreated, req)
}))
```

### Route Groups with Middleware

```go
app.Group(func(api zh.Router) {
    api.Use(basicauth.New(basicauth.Config{
        Credentials: map[string]string{"admin": "secret"},
    }))
    api.GET("/admin/dashboard", dashboardHandler)
})
```

### Query Parameters

```go
type SearchRequest struct {
    Query string `query:"q" validate:"required"`
    Limit int    `query:"limit" validate:"max=100"`
}

app.GET("/search", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    var req SearchRequest
    if err := zh.BindAndValidate(r, &req); err != nil {
        return err
    }
    return zh.R.JSON(w, http.StatusOK, zh.M{"results": []string{}})
}))
```

### Error Handling

```go
app.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    id := zh.Param(r, "id")
    user, err := db.GetUser(id)
    if err != nil {
        // Returned errors become RFC 9457 responses automatically.
        return zh.NewProblemDetail(http.StatusNotFound, "user not found")
    }
    return zh.R.JSON(w, http.StatusOK, user)
}))
```

### OpenAPI 3.1

Typed handlers declare their request and response types, and the spec is generated from them:

```go
type CreateUserRequest struct {
    Name string `json:"name" validate:"required,min=2"`
}

app.POST("/users", openapi.Handler[CreateUserRequest, User](
    openapi.Endpoint{Summary: "Create a user", Status: http.StatusCreated},
    func(w http.ResponseWriter, r *http.Request, req *CreateUserRequest) (*User, error) {
        return createUser(req)
    },
))

doc, _ := openapi.Collect(app, openapi.Config{
    Info: openapi.Info{Title: "Users API", Version: "1.0.0"},
})
app.GET("/openapi.json", doc.Handler())
```

JSON only: no UI, no YAML. Schemas are derived from the same structs and `validate` tags used for binding. See [`examples/core/openapi`](examples/core/openapi).

### Response Helpers

```go
app.GET("/health", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    return zh.R.Text(w, http.StatusOK, "healthy")
}))

app.GET("/docs", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    return zh.R.Redirect(w, r, "https://pkg.go.dev/github.com/alexferl/zerohttp", http.StatusFound)
}))
```

## Configuration

zerohttp uses struct-based configuration:

```go
app := zh.New(zh.Config{
    Addr: ":8080",
    TLS: zh.TLSConfig{
        Addr:     ":8443",
        CertFile: "cert.pem",
        KeyFile:  "key.pem",
        // Optional: restrict TLS versions and cipher suites
        MinVersion:   tls.VersionTLS13, // default
        MaxVersion:   tls.VersionTLS13,
        CipherSuites: []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256},
    },
    RequestBodySize: requestbodysize.Config{
        MaxBytes: 5 * 1024 * 1024, // 5MB
    },
})
```

## Secure by Default

These middlewares are applied automatically:

- **Request ID** - Unique IDs for tracing
- **Panic Recovery** - Graceful panic handling with stack traces
- **Request Body Size Limits** - DoS protection (1MB default)
- **Security Headers** - CSP, HSTS, X-Frame-Options, etc.
- **Request Logging** - Structured request/response logging

Disable or customize via `zh.Config`.

## Storage

The `storage` package provides a shared interface for middleware storage backends. Implement `storage.Storage` once (for Redis, PostgreSQL, etc.) and reuse it across multiple middlewares via adapters:

```go
import (
    "github.com/alexferl/zerohttp/middleware/cache"
    "github.com/alexferl/zerohttp/middleware/idempotency"
    "github.com/alexferl/zerohttp/storage"
)

// Implement storage.Storage and storage.Locker in your own package
type MyRedis struct { /* ... */ }
func (r *MyRedis) Get(ctx context.Context, key string) ([]byte, bool, error) { /* ... */ }
func (r *MyRedis) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error { /* ... */ }
func (r *MyRedis) Delete(ctx context.Context, key string) error { /* ... */ }
func (r *MyRedis) Lock(ctx context.Context, key string, ttl time.Duration) (bool, error) { /* ... */ }
func (r *MyRedis) Unlock(ctx context.Context, key string) error { /* ... */ }

// One backend, multiple middlewares
redis := &MyRedis{}

app.Use(cache.New(cache.Config{
    Store: cache.NewStorageAdapter(redis),
}))

idempotencyStore, _ := idempotency.NewStorageAdapter(redis)
app.Use(idempotency.New(idempotency.Config{
    Store: idempotencyStore,
}))
```

A ready-made Redis implementation is available in
[`zerohttp-contrib/storage`](https://github.com/alexferl/zerohttp-contrib/tree/master/storage).

## Benchmarks

In-process comparison against `net/http`, Echo, Fiber, Gin, and Chi on the
same routes and handlers. Median of 6 runs at `GOMAXPROCS=12` on an Apple M2
Pro with Go 1.27.4. There is no network involved.

| Framework | GET `/users/{id}` | GET + 3 middleware | POST JSON decode | Allocs (GET) |
|---|---:|---:|---:|---:|
| zerohttp | 127 ns | 133 ns | 404 ns | 2 |
| `net/http` | 123 ns | 130 ns | 398 ns | 2 |
| Echo | **55 ns** | **81 ns** | 358 ns | **0** |
| Fiber | 90 ns | 107 ns | **241 ns** | **0** |
| Gin | 162 ns | 173 ns | 473 ns | 3 |
| Chi | 277 ns | 285 ns | 476 ns | 5 |

zerohttp routes through `net/http`'s `ServeMux`, so it tracks the standard
library within noise and adds no allocations of its own. The two allocations
per GET come from `ServeMux` wildcard matching and setting the response
`Content-Type`. Echo and Fiber use their own routing and context pooling, and
Fiber runs on fasthttp rather than `net/http`, so it is not a like-for-like
server comparison.

The harness, workloads, and methodology live in [`benchmarks/`](benchmarks).
Run `make bench` and `make compare` there to reproduce the numbers.

## Testing

The `zhtest` package provides fluent test helpers:

```go
func TestGetUser(t *testing.T) {
    app := setupRouter()
    req := zhtest.NewRequest(http.MethodGet, "/users/123").Build()
    w := zhtest.Serve(app, req)
    zhtest.AssertWith(t, w).Status(http.StatusOK).JSONPathEqual("name", "John")
}
```

## License

MIT License - see [LICENSE](LICENSE) for details.
