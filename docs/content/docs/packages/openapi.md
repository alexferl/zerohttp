---
title: OpenAPI 3.1
weight: 70
---

The `openapi` package generates an OpenAPI 3.1 document from typed handlers and
the same structs used for binding and validation. It emits JSON only: no UI and
no YAML.

## Typed handlers

Declare the request and response types and let the handler bind the request:

```go
type CreateUserRequest struct {
    Name  string `json:"name" validate:"required,min=2"`
    Email string `json:"email" validate:"required,email"`
}

type User struct {
    ID   string `json:"id"`
    Name string `json:"name"`
}

app.POST("/users", openapi.Handler[CreateUserRequest, User](
    openapi.Endpoint{
        Summary: "Create a user",
        Status:  http.StatusCreated,
    },
    func(w http.ResponseWriter, r *http.Request, req *CreateUserRequest) (*User, error) {
        return createUser(req)
    },
))
```

The generated handler binds path parameters, query parameters, and the JSON
body according to the struct tags, and it validates them with the same rules as
`zh.BindAndValidate`.

## Collecting the document

```go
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
```

`Collect` walks the router's registered routes, so register routes before
calling it. The resulting document includes schemas derived from your structs
and `validate` tags.

## Security schemes

Name the schemes an operation uses:

```go
openapi.Endpoint{
    Summary:  "List users",
    Security: []string{"bearerAuth"},
}
```

Schemes are declared in `openapi.Config`. See
[`examples/core/openapi`](https://github.com/alexferl/zerohttp/tree/master/examples/core/openapi)
for a complete example, or start with the
[Quick Start with OpenAPI]({{< ref "/docs/getting-started/quick-start-openapi" >}}).
