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

Schemes are declared in `openapi.Config`. When a scheme's middleware is in a
route's chain, `Collect` marks the operation as using it automatically. Several
schemes can share one middleware; each becomes an alternative requirement.

Inference matches middleware by constructor (its code pointer), not by
instance. Distinct middleware values returned by the same constructor cannot be
told apart. If you use them for different routes (for example, separate admin
and user `jwtauth.New` configurations), attach a path filter to each scheme, or
set `Endpoint.Security` explicitly on those routes.

If a middleware skips some routes, add a path filter so those operations are
not documented as secured. `jwtauth.Config.AppliesTo` implements the check for
`ExcludedPaths`/`IncludedPaths`:

```go
auth := jwtauth.New(jwtCfg)

doc, err := openapi.Collect(app, openapi.Config{
    Info: info,
    Security: []openapi.Security{
        openapi.APIKey("cookieAuth", auth, "cookie", "access_token").
            WithPathFilter(jwtCfg.AppliesTo),
    },
})
```

Path filters receive the registered route pattern, which may contain parameters
or wildcards (for example `/api/{version}/notes`), not a concrete request path.
Prefix filters that cross a parameter need to account for the pattern; otherwise
set `Endpoint.Security` explicitly on that operation.

See
[`examples/core/openapi`](https://github.com/alexferl/zerohttp/tree/master/examples/core/openapi)
for a complete example, or start with the
[Quick Start with OpenAPI]({{< ref "/docs/getting-started/quick-start-openapi" >}}).
