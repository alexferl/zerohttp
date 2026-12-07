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

`WithJSON`, headers, cookies, and query parameters chain, and `Build` returns an `*http.Request`.

## Response assertions

```go
zhtest.AssertWith(t, w).
    Status(http.StatusCreated).
    Header(httpx.HeaderContentType, "application/json").
    JSONPathEqual("name", "John").
    JSONPathExists("id").
    JSONPathNotExists("password")
```

`AssertWith` returns chainable assertions. Problem Details responses have dedicated helpers:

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
mw := cors.New(cors.DefaultConfig)
w := zhtest.TestMiddleware(mw, req)

w = zhtest.TestHandler(myHandler, req)
```

`TestMiddleware` wraps a no-op handler that returns `200 OK`, so the middleware runs exactly as it does in a stack. Use `TestMiddlewareWithHandler` when the terminal handler matters.

## Golden files

```go
zhtest.AssertGolden(t, w, "get_user")
zhtest.AssertGoldenString(t, html, "index")
```

Files live under `testdata`. Run tests with `-zhtest.update` or `ZHTEST_UPDATE=1` to create or refresh them. A user-defined `-update` flag is honored too.

## HTTP fixtures

Record outbound exchanges and replay them without network access:

```go
client := zhtest.NewTestClient(t, "testdata/api.json")
resp, err := client.Get("https://api.example.com/users/1")
```

The first run with `-zhtest.update` records the fixture; later runs replay it. `NewFixtureRecorder` gives direct control over the mode and transport. `AssertExchange` snapshots an inbound handler response to a fixture.

## API reference

[`zhtest` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/zhtest)
