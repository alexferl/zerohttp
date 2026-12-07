---
title: Testing
weight: 6
---

The `zhtest` package provides request builders, a serve helper, and fluent
assertions so handler tests stay short.

## A handler test

```go
package main

import (
    "net/http"
    "testing"

    "github.com/alexferl/zerohttp/zhtest"
)

func TestCreateUser(t *testing.T) {
    app := setupRouter()

    req := zhtest.NewRequest(http.MethodPost, "/users").
        WithJSON(map[string]string{
            "name":  "Alex",
            "email": "alex@example.com",
        }).
        Build()

    w := zhtest.Serve(app, req)

    zhtest.AssertWith(t, w).
        Status(http.StatusCreated).
        JSONPathEqual("name", "Alex").
        JSONPathEqual("email", "alex@example.com")
}
```

`zhtest.Serve` runs the handler through `httptest.ResponseRecorder` and returns
the recorder, so you can also inspect headers and the raw body.

## Request builder

| Method | Purpose |
|---|---|
| `WithHeader(key, value)` | Set one request header |
| `WithHeaders(map)` | Set several headers |
| `WithQuery(key, value)` | Add a query parameter |
| `WithJSON(v)` | Encode a JSON body and set `Content-Type` |
| `WithForm(url.Values)` | Encode a form body |
| `WithBody(io.Reader)` | Set a raw body |
| `WithBytes([]byte)` | Set raw bytes |
| `WithCookie(cookie)` | Add a cookie |

## Assertions

`AssertWith(t, w)` returns an `Assertions` value with chainable checks:

```go
zhtest.AssertWith(t, w).
    Status(http.StatusOK).
    Header("Content-Type", "application/json").
    JSONPathEqual("user.name", "Alex").
    BodyContains("Alex")
```

Standalone assertions such as `zhtest.AssertEqual`, `zhtest.AssertNoError`,
and `zhtest.AssertErrorIs` are available for everything else.

## Testing middleware

Middleware is just `func(http.Handler) http.Handler`, so it composes with
`zhtest.Serve`:

```go
handler := authMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    w.WriteHeader(http.StatusOK)
}))

w := zhtest.Serve(handler, zhtest.NewRequest(http.MethodGet, "/").Build())
zhtest.AssertWith(t, w).Status(http.StatusUnauthorized)
```
