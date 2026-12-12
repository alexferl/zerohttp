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
| Unsupported or malformed `Content-Type` | `415 Unsupported Media Type` |
| Validation failure | `422 Unprocessable Entity` |
| Unknown field | `422 Unprocessable Entity` |

You can check the kind of error with `zh.IsBindError`,
`zh.IsValidationError`, `zh.IsUnknownFieldError`, and
`zh.IsUnsupportedMediaTypeError`.

## Content type selection

The media type is parsed with `mime.ParseMediaType`, so parameters such as
`charset` are allowed and the type is matched case-insensitively.

| `Content-Type` | Source | Struct tags |
|---|---|---|
| `application/json` and vendor `+json` types | JSON body | `json:"..."` |
| `application/x-www-form-urlencoded` | Form values and query | `form:"..."` |
| `multipart/form-data` | Multipart values and files | `form:"..."` |
| none, `GET` or `HEAD` | Query parameters | `query:"..."` |
| none, other methods | JSON body | `json:"..."` |

Vendor types such as `application/vnd.api+json` and
`application/problem+json` are decoded as JSON. Any other media type returns
`415 Unsupported Media Type`; there is no fallback to JSON.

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

## Unknown fields

JSON binding rejects unknown members by default and returns
`422 Unprocessable Entity`. Form, query, and multipart binding ignore unknown
keys by default. Pass options to change the policy for one call:

```go
// Allow extra JSON members.
if err := zh.BindAndValidate(r, &req, zh.WithUnknownFields(zh.UnknownFieldsIgnore)); err != nil {
    return err
}

// Reject unknown form or query keys with the same 422 response.
if err := zh.Bind.Query(r, &req, zh.WithUnknownFields(zh.UnknownFieldsReject)); err != nil {
    return err
}
```

For a form request, the binder sees both the body and the query string, so
strict mode checks both. Multipart strict mode checks value parts and file
parts.

Options are accepted by `zh.Bind.JSON`, `zh.Bind.Form`, `zh.Bind.Multipart`,
`zh.Bind.Query`, and `zh.BindAndValidate`.

## Multipart uploads

Bind a multipart form with `zh.Bind.Multipart`. Memory and file-count limits
are per call:

```go
type UploadForm struct {
    Description string           `form:"description"`
    Document    *zh.FileHeader   `form:"document"`
    Images      []*zh.FileHeader `form:"images"`
}

var form UploadForm
err := zh.Bind.Multipart(r, &form,
    zh.WithMaxMemory(32<<20), // keep up to 32 MB in memory
    zh.WithMaxFiles(10),      // reject more than 10 file parts
)
```

Files are opened lazily. `zh.FileHeader` exposes `Filename`, `Size`, and
`Header`; call `Open` for a streaming handle, `ReadAll` for the whole content,
and `Close` to release handles early. `ReadAll` reads one byte past the declared
size and returns an error if the content is larger, and it does not close the
`FileHeader`, so the file can be read again. The HTTP server removes the
temporary files when the request finishes. Opening a closed `FileHeader`
returns `zh.ErrFileClosed`.

```go
content, err := form.Document.ReadAll()
if err != nil {
    return err
}
defer form.Document.Close()
```

The binder reads from `r.Body` and does not impose its own request size limit.
The built-in request body size middleware enforces the configured limit before
the handler runs. If you disable or reorder that middleware, wrap the body with
`http.MaxBytesReader` in your own middleware so JSON, form, and multipart
decoding all observe the same limit.

## Validation tags

zerohttp ships with a built-in validator supporting common rules, including
`required`, `min`, `max`, `len`, `email`, `url`, `uuid`, `hostname`, `oneof`,
`gte`, `lte`, and numeric comparisons. Validation errors include the field and
message, which is what the automatic 422 response renders.

Validation error keys use the `json` tag name when present, otherwise the
snake_case form of the Go field name. Form and query binding use the same
fallback, so the error key matches the input key.

You can swap the validator through `zh.Config.Validator` if you prefer a
different implementation. The configured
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
