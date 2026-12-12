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
| Unsupported or malformed `Content-Type` | `415` with the media type |
| Validation error | `422` with field errors |
| Unknown JSON field | `422` |
| Any other error | `500` |

Errors with status 500 and above are also logged.

## Error detail exposure

The default conversion separates safe details from internal ones:

- 500 responses always use the fixed detail `An unexpected error occurred`.
  The returned error is logged, never sent to the client.
- Validation and unknown-field 422 responses include field names and rule
  messages, but not the submitted values.
- Binding 400 responses include the JSON syntax error, which describes the
  malformed input without echoing the body.
- 415 responses include the rejected media type, truncated to 100 characters.
- A returned `*ProblemDetail` or any `ProblemDetailer` is rendered exactly as
  supplied, including its detail and extension fields. Treat those values as
  public and do not put internal error text in them.
- `Config.ErrorHandler` replaces the default conversion entirely and is
  responsible for its own redaction.

## Custom error handler

Set `Config.ErrorHandler` to render handler errors yourself:

```go
app := zh.New(zh.Config{
    ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
        if errors.Is(err, ErrRateLimited) {
            w.WriteHeader(http.StatusTooManyRequests)
            return
        }
        zh.NewProblemDetail(http.StatusInternalServerError, "internal error").Render(w)
    },
})
```

The handler runs only when the `zh.HandlerFunc` has not written a response yet.
If a handler writes a status or body and then returns an error, the framework
logs the error and leaves the committed response unchanged. The configured
logger is available through `log.FromContext(r.Context())`. Panics, 404, and
405 responses are handled by recover and the router error handlers instead.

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

The `problem` package exposes `problem.Detail`, `problem.ValidationError`,
and `problem.AcceptsJSON` directly. The `zh.ProblemDetail` and
`zh.ValidationError` aliases are conveniences for handlers that already import
the root package.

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
    {"field": "email", "detail": "must be a valid email"}
  ]
}
```

See [Binding and Validation]({{< ref "/docs/guides/binding-and-validation" >}}) for the input side.
