---
title: Testing
weight: 150
---

`zhtest` provides request builders, response assertions, golden files, and HTTP fixtures on top of `net/http/httptest`, with no external dependencies.

## Quick start

```go
func TestGetUser(t *testing.T) {
    router := setupRouter()

    req := zhtest.NewRequest(http.MethodGet, "/users/123").Build()
    w := zhtest.Serve(router, req)

    zhtest.AssertWith(t, w).Status(http.StatusOK)
}
```

## Request builder

```go
req := zhtest.NewRequest(http.MethodPost, "/users").
    WithHeader(httpx.HeaderAuthorization, "Bearer token").
    WithJSON(zh.M{"name": "John", "email": "john@example.com"}).
    Build()
```

`WithJSON`, headers, cookies, and query parameters chain, and `Build` returns an `*http.Request`. Use `WithHost`, `WithRemoteAddr`, and `WithContext` to set fields that are not part of the URL. `WithJSON` panics if the value cannot be marshaled, so a broken request fails when it is built rather than only when the handler reads the body.

## Stateful client

`NewClient` adds a cookie jar, so flows that depend on sessions or CSRF work
across requests:

```go
client := zhtest.NewClient(router)

client.Serve(zhtest.NewRequest(http.MethodPost, "/login").
    WithJSON(credentials).Build())

w := client.Serve(zhtest.NewRequest(http.MethodGet, "/me").Build())
zhtest.AssertWith(t, w).Status(http.StatusOK)
```

Each client has its own jar; create two clients to model two browsers.
`Cookies` and `Cookie` expose the jar contents for assertions. `Serve` follows redirects (up to 10) and does not modify the request you pass in.

Relative requests are scoped to `https://`, so `Secure` cookies (the default
for `csrf` and `jwtauth`) are replayed. Use an absolute `http://` URL when you
need to model a plain-HTTP client; Secure cookies are then intentionally not
sent.

## Response assertions

```go
zhtest.AssertWith(t, w).
    Status(http.StatusCreated).
    Header(httpx.HeaderContentType, "application/json").
    JSONPathEqual("name", "John").
    JSONPathExists("id").
    JSONPathNotExists("password")
```

`AssertWith` accepts `testing.TB`, so it works with tests and benchmarks. It returns chainable assertions and stops the test at the first failure. `Assert` returns the same chain without a `testing.TB`; a failed assertion panics with a descriptive message instead of being silently ignored. JSON comparisons are type-strict (`"1"` is not the number `1`), and numbers are compared by exact value so large integers keep their precision. `AssertGreater`, `AssertLess`, and `AssertWithin` reject non-numeric and NaN inputs. `AssertIsType` accepts either a value or pointer type, ignoring one level of pointer indirection.

Problem Details responses have dedicated helpers:

```go
zhtest.AssertWith(t, w).
    IsProblemDetail().
    ProblemDetailStatus(http.StatusUnprocessableEntity).
    ProblemDetailTitle("Unprocessable Entity")
```

## Standalone assertions

General purpose helpers include:

| Group | Functions |
|---|---|
| Errors | `AssertNoError`, `AssertError`, `AssertErrorIs`, `AssertErrorContains` |
| Equality | `AssertEqual`, `AssertNotEqual`, `AssertDeepEqual` |
| Nil and booleans | `AssertNil`, `AssertNotNil`, `AssertTrue`, `AssertFalse` |
| Emptiness | `AssertEmpty`, `AssertNotEmpty` |
| Collections | `AssertLen`, `AssertContains`, `AssertNotContains` |
| Types | `AssertIsType`, `AssertImplements` |

## Middleware and handlers

```go
mw := cors.New(cors.DefaultConfig())
w := zhtest.TestMiddleware(mw, req)

w = zhtest.TestHandler(myHandler, req)
```

`TestMiddleware` wraps a no-op handler that returns `200 OK`, so the middleware runs exactly as it does in a stack. Use `TestMiddlewareWithHandler` when the terminal handler matters. `NewServer` starts a real `httptest.Server` for handlers that hijack the connection, such as WebSocket upgrades, or that need live streaming behavior.

## Golden files

```go
zhtest.AssertGolden(t, w, "get_user")
zhtest.AssertGoldenString(t, html, "index")
```

Files live under `testdata` by default. Run tests with `-zhtest.update` or `ZHTEST_UPDATE=1` to create or refresh them. Pass `zhtest.WithGoldenDir(dir)` to use another directory:

## HTTP fixtures

Record outbound exchanges and replay them without network access:

```go
client := zhtest.NewTestClient(t, "testdata/api.json")
resp, err := client.Get("https://api.example.com/users/1")
```

The first run with `-zhtest.update` records the fixture; later runs replay it. `NewFixtureRecorder` gives direct control over the mode and transport. `AssertExchange` snapshots an inbound handler response to a fixture and accepts `zhtest.IgnoreHeaders(...)` for response headers that vary between runs. Recorded `Authorization`, `Proxy-Authorization`, `Cookie`, and `Set-Cookie` header values are replaced with `zhtest.RedactedHeaderValue`, so credentials never reach the fixture file. Response comparison applies the same redaction to both sides.

## API reference

[`zhtest` on pkg.go.dev](https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2/zhtest)
