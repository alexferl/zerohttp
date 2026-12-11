---
title: Quick Start with OpenAPI
weight: 3
---

The [basic quick start]({{< ref "/docs/getting-started/quick-start" >}}) uses
`zh.HandlerFunc`. This version builds the same users API with typed handlers and
serves an OpenAPI 3.1 document generated from the request and response structs.

## main.go

```go
package main

import (
    "context"
    "log"
    "net/http"

    zh "github.com/alexferl/zerohttp"
    "github.com/alexferl/zerohttp/openapi"
)

type CreateUserRequest struct {
    Name  string `json:"name" validate:"required,min=2,max=50"`
    Email string `json:"email" validate:"required,email"`
}

type User struct {
    ID    string `json:"id"`
    Name  string `json:"name"`
    Email string `json:"email"`
}

func main() {
    app := zh.New()

    app.POST("/users", openapi.Handler[CreateUserRequest, User](
        openapi.Endpoint{
            Summary: "Create a user",
            Status:  http.StatusCreated,
        },
        func(w http.ResponseWriter, r *http.Request, req *CreateUserRequest) (*User, error) {
            return &User{ID: "1", Name: req.Name, Email: req.Email}, nil
        },
    ))

    doc, err := openapi.Collect(app, openapi.Config{
        Info: openapi.Info{
            Title:   "Users API",
            Version: "1.0.0",
        },
    })
    if err != nil {
        log.Fatal(err)
    }
    app.GET("/openapi.json", doc.Handler())

    log.Fatal(app.Start(context.Background()))
}
```

Register routes before calling `openapi.Collect`, since it walks the router's
registered routes.

## Try it

```shell
go run main.go
```

```shell
curl -X POST http://localhost:8080/users \
  -H 'Content-Type: application/json' \
  -d '{"name":"Alex","email":"alex@example.com"}'
# {"id":"1","name":"Alex","email":"alex@example.com"}
```

```shell
curl -s http://localhost:8080/openapi.json | jq '.paths["/users"].post.summary'
# "Create a user"
```

The generated document includes the request and response schemas, plus the
validation rules from the `validate` tags. Invalid input still returns the same
RFC 9457 `422` response as the basic quick start.

## What just happened

- `openapi.Handler[Req, Resp]` registers a typed endpoint. It binds path
  parameters, query parameters, and the JSON body, then validates them.
- The response type determines the success schema, and `Endpoint.Status` sets
  the success status code.
- `openapi.Collect` builds the document from the routes registered on the
  router.
- `doc.Handler()` serves the document as JSON at `/openapi.json`.

## Next

- [OpenAPI 3.1]({{< ref "/docs/packages/openapi" >}}): security schemes, tags, and more.
- [Routing]({{< ref "/docs/guides/routing" >}})
- [Error handling]({{< ref "/docs/guides/errors" >}})
