---
title: Error Handling
weight: 4
---

Handlers registered as `zh.HandlerFunc` return `error`. zerohttp converts the
error into a response, so handlers do not write error responses themselves.

## Returning errors

```go
app.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    user, err := db.GetUser(zh.Param(r, "id"))
    if err != nil {
        return err // 500 Internal Server Error
    }
    if user == nil {
        return zh.NewProblemDetail(http.StatusNotFound, "user not found")
    }
    return zh.R.JSON(w, http.StatusOK, user)
}))
```

The conversion rules:

| Error | Response |
|---|---|
| `*ProblemDetail` or a type implementing `ProblemDetailer` | Its own status and body |
| Validation error | `422` with field errors |
| Unknown JSON field | `422` |
| Any other error | `500` |

Errors with status 500 and above are also logged.

## Problem Details

`zh.NewProblemDetail` builds an RFC 9457 response. Set extra fields directly:

```go
pd := zh.NewProblemDetail(http.StatusForbidden, "insufficient scope")
pd.Type = "https://example.com/problems/insufficient-scope"
pd.Extensions["required_scope"] = "admin"
return pd
```

You can also render it yourself if you are using a plain `http.Handler`:

```go
return zh.NewProblemDetail(http.StatusNotFound, "not found").Render(w)
```

The standard RFC 9457 members (`type`, `title`, `status`, `detail`, and
`instance`) cannot be overridden. Extension keys with those names are ignored,
so `Set` and direct writes to `Extensions` cannot replace the real values.

Renderers validate the status code before writing anything and return an error
for codes outside 100-599 (redirects require a 3xx code). Statuses that do not
allow a body (`1xx`, `204`, `205`, and `304`) are written without a body or
`Content-Type` header.

## Custom error types

Implement `ProblemDetailer` to keep domain errors independent of HTTP
rendering:

```go
type NotFoundError struct {
    Resource string
}

func (e NotFoundError) Error() string { return e.Resource + " not found" }

func (e NotFoundError) ProblemDetail() *zh.ProblemDetail {
    return zh.NewProblemDetail(http.StatusNotFound, e.Error())
}
```

Returning `NotFoundError{}` from a handler produces a 404 Problem Details
response.

## Validation responses

Validation failures returned by `zh.BindAndValidate` and `zh.V.Struct` are
rendered as 422 responses with an `errors` list:

```json
{
  "title": "Unprocessable Entity",
  "status": 422,
  "detail": "Validation failed",
  "errors": [
    {"field": "email", "message": "must be a valid email"}
  ]
}
```

See [Binding and Validation]({{< ref "/docs/guides/binding-and-validation" >}}) for the input side.
