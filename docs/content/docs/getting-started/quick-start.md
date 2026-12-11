---
title: Quick Start
weight: 2
---

This builds a small JSON API with a path parameter, request binding, and
automatic error responses.

## main.go

```go
package main

import (
    "context"
    "log"
    "net/http"

    zh "github.com/alexferl/zerohttp"
)

type CreateUserRequest struct {
    Name  string `json:"name" validate:"required,min=2,max=50"`
    Email string `json:"email" validate:"required,email"`
}

func main() {
    app := zh.New()

    app.GET("/hello/{name}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
        name := zh.Param(r, "name")
        return zh.R.JSON(w, http.StatusOK, zh.M{"message": "Hello, " + name + "!"})
    }))

    app.POST("/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
        var req CreateUserRequest
        if err := zh.BindAndValidate(r, &req); err != nil {
            return err
        }
        return zh.R.JSON(w, http.StatusCreated, req)
    }))

    log.Fatal(app.Start(context.Background()))
}
```

```shell
go run main.go
```

```shell
curl http://localhost:8080/hello/world
# {"message":"Hello, world!"}

curl -X POST http://localhost:8080/users \
  -H 'Content-Type: application/json' \
  -d '{"name":"Alex","email":"alex@example.com"}'
# {"name":"Alex","email":"alex@example.com"}
```

Send invalid input to see validation turn into an RFC 9457 response:

```shell
curl -X POST http://localhost:8080/users \
  -H 'Content-Type: application/json' \
  -d '{"name":"A","email":"nope"}'
```

```json
{
  "title": "Unprocessable Entity",
  "status": 422,
  "detail": "Validation failed",
  "errors": [
    {"field": "name", "message": "must be at least 2 characters"},
    {"field": "email", "message": "must be a valid email"}
  ]
}
```

## What just happened

- `zh.HandlerFunc` is an `http.HandlerFunc` that returns `error`. Returned
  errors become HTTP responses.
- `zh.Param` reads a path wildcard registered with `{name}` syntax.
- `zh.BindAndValidate` decodes JSON, form, multipart, or query parameters
  based on the request, then runs `validate` tags.
- `zh.R` is the default renderer. It has helpers for JSON, text, HTML, and
  redirects.

## Next

- [Quick Start with OpenAPI]({{< ref "/docs/getting-started/quick-start-openapi" >}}): the same API with typed handlers and a generated spec.
- [Routing]({{< ref "/docs/guides/routing" >}})
- [Request binding and validation]({{< ref "/docs/guides/binding-and-validation" >}})
- [Error handling]({{< ref "/docs/guides/errors" >}})
- [Middleware]({{< ref "/docs/middleware" >}})
