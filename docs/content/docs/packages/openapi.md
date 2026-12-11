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

`Endpoint.Status` defaults to 200, or 204 when the response type is
`openapi.NoContent`. Any other value must be a final status code between 200
and 599; the handler panics otherwise, and `NoContent` responses accept only
zero or 204. Statuses that cannot carry a body (204, 205, and 304) produce an
empty response at runtime and no response content in the document.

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
and `validate` tags. It returns an error for undeclared security scheme names
and other inconsistent endpoint configuration.

`doc.Handler()` encodes the document once, when it is called. Serve the
resulting handler rather than rebuilding it per request.

Members of the document's schema are derived from how `encoding/json` actually
encodes each Go type: `json.Marshaler` types are unconstrained, nil slices,
maps, and pointers allow `null`, and `encoding.TextMarshaler` types are
strings. Component names depend only on the Go types, not on registration
order; a collision uses package-qualified names, or a stable hash suffix when
two packages share a name.

## Middleware and wrapping

Middleware passed to a route, added with `Use`, or added with `Pre` is visible
to `Collect` for security inference. If you wrap a typed handler yourself, use
`openapi.Wrap` so the operation metadata survives:

```go
app.GET("/users", openapi.Wrap(
    openapi.Handler[openapi.NoBody, []User](...),
    auth,
))
```

`Wrap` takes the same middleware order as a route: the first middleware runs
outermost. `Collect` also follows handlers that implement
`Unwrap() http.Handler`, but middleware that returns a closure without that
method hides the handler unless `Wrap` is used.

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
`Endpoint.Security` and inferred names must refer to schemes declared in
`Config.Security`; `Collect` returns an error otherwise, and it also rejects
empty or duplicate scheme names.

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
