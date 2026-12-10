---
title: Binding and Validation
weight: 3
---

`zh.BindAndValidate` decodes a request into a struct and validates it in one
step. The content type decides where the data comes from.

## Bind and validate

```go
type CreateUserRequest struct {
    Name  string `json:"name" validate:"required,min=2,max=50"`
    Email string `json:"email" validate:"required,email"`
}

app.POST("/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    var req CreateUserRequest
    if err := zh.BindAndValidate(r, &req); err != nil {
        return err
    }
    return zh.R.JSON(w, http.StatusCreated, req)
}))
```

The returned error already has the right status:

| Error | Status |
|---|---|
| Malformed body or wrong type | `400 Bad Request` |
| Validation failure | `422 Unprocessable Entity` |
| Unknown JSON field | `422 Unprocessable Entity` |

You can check the kind of error with `zh.IsBindError`,
`zh.IsValidationError`, and `zh.IsUnknownFieldError`.

## Content type selection

| `Content-Type` | Source | Struct tags |
|---|---|---|
| `application/json` | JSON body | `json:"..."` |
| `application/x-www-form-urlencoded` | Form values | `form:"..."` |
| `multipart/form-data` | Multipart form | `form:"..."` |
| none, `GET` or `HEAD` | Query parameters | `query:"..."` |
| none, other methods | JSON body | `json:"..."` |

For example, a query-bound handler:

```go
type SearchRequest struct {
    Query string `query:"q" validate:"required"`
    Limit int    `query:"limit" validate:"min=1,max=100"`
}

app.GET("/search", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    var req SearchRequest
    if err := zh.BindAndValidate(r, &req); err != nil {
        return err
    }
    return zh.R.JSON(w, http.StatusOK, zh.M{"results": []string{}})
}))
```

## Validation tags

zerohttp ships with a built-in validator supporting common rules, including
`required`, `min`, `max`, `len`, `email`, `url`, `uuid`, `hostname`, `oneof`,
`gte`, `lte`, and numeric comparisons. Validation errors include the field and
message, which is what the automatic 422 response renders.

You can swap the validator through `zh.Config.Validator` or
`Server.SetValidator` if you prefer a different implementation. The configured
validator applies to `zh.BindAndValidate` and typed OpenAPI handlers on that
server. Call `zh.ValidatorForRequest(r)` to use the same validator in your own
code; it falls back to the package-level `zh.Validate` when no custom validator
is configured.

## Validating responses

`zh.RenderAndValidate` validates the value before writing it, which is useful
for typed API responses:

```go
return zh.RenderAndValidate(w, http.StatusOK, response)
```
