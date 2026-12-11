---
title: Validation
weight: 130
---

`validator` implements struct tag validation using reflection, with no external dependencies. It powers request validation in `zh.BindAndValidate` and can be used directly.

## Usage

```go
type User struct {
    Name  string `validate:"required,min=2,max=50"`
    Email string `validate:"required,email"`
    Age   int    `validate:"min=13,max=120"`
}

v := validator.New()
if err := v.Struct(&user); err != nil {
    // err is validator.ValidationErrors
}
```

The framework exposes a shared instance as `zh.Validate` (alias `zh.V`), which `zh.BindAndValidate` uses. Use `validator.New()` when you want an isolated instance, especially when registering custom rules.

## Built-in rules

| Group | Rules |
|---|---|
| Core | `required`, `omitempty`, `eq`, `ne` |
| Strings | `min`, `max`, `len`, `contains`, `startswith`, `endswith`, `excludes`, `alpha`, `alphanum`, `lowercase`, `uppercase`, `ascii`, `printascii`, `numeric`, `oneof` |
| Numbers | `min`, `max`, `gt`, `lt`, `gte`, `lte` |
| Formats | `email`, `uuid`, `datetime`, `base64`, `hexadecimal`, `hexcolor`, `e164`, `semver`, `jwt`, `boolean`, `json` |
| Network | `ip`, `ipv4`, `ipv6`, `cidr`, `hostname`, `uri`, `url` |
| Collections | `unique`, `each`, `anyof` |

String `min`, `max`, and `len` count runes; collection `len` counts items.
`oneof` takes space-separated values. `datetime` takes a layout parameter.
`each` applies a nested rule set to every element.

`hostname` validates an RFC 1123 hostname up to 253 characters. `uri` requires
an absolute URI with a scheme, including opaque URIs such as `mailto:` and
`urn:`. `url` requires an `http://` or `https://` prefix.

## Validation errors

```go
err := zh.V.Struct(&user)
var verrs validator.ValidationErrors
if errors.As(err, &verrs) {
    for field, messages := range verrs {
        log.Printf("%s: %v", field, messages)
    }
}
```

`ValidationErrors` maps a field path to a list of messages. Methods:
`HasErrors`, `FieldErrors`, `Add`, and `ValidationErrors`.

Field paths use the `json` tag name when one is present, otherwise the
snake_case form of the Go field name. The same fallback is used by form and
query binding, so an error key and the corresponding input key agree. Nested
fields are joined with dots and collection elements use brackets:

```go
type Address struct {
    City string `json:"city" validate:"required"`
}

type Request struct {
    UserName string    `validate:"required"`    // "user_name"
    Items    []Address `validate:"each"`        // "items[0].city"
}
```

A custom `Validate() error` on the root struct reports under the struct type
name; on a nested struct it reports under that field's path.

## Custom rules

```go
v := validator.New()
v.Register("even", func(value reflect.Value, param string) error {
    if value.Int()%2 != 0 {
        return errors.New("must be even")
    }
    return nil
})

type Request struct {
    Count int `validate:"even"`
}

err := v.Struct(&req)
```

Validation functions receive the field value and the rule parameter, for example the `2` in `min=2`.

## Depth limit

Recursive validation follows nested structs, slices, and maps. A visited
pointer set stops cycles, and `Config.MaxDepth` bounds acyclic but deeply
nested values:

```go
v := validator.New(validator.Config{MaxDepth: 100})
```

The default is `validator.DefaultMaxDepth` (1000). Exceeding the limit adds a
`maximum validation depth` error at the current field path.

## Rule registration

`Register` panics when the name already exists, including a built-in rule.
Pass `validator.WithOverride()` (or `zh.WithOverride()` for the shared
validator) to replace an existing rule explicitly:

```go
v.Register("required", myRequired, validator.WithOverride())
```

## Binding integration

`zh.BindAndValidate` binds body, form, or query values based on the request and then validates the result. Validation failures and unknown fields render `422 Unprocessable Entity`; malformed bodies render `400 Bad Request`, and an unsupported `Content-Type` renders `415 Unsupported Media Type`. Use `validator.IsBindError`, `validator.IsUnknownFieldError`, and `validator.IsUnsupportedMediaTypeError` to distinguish them.

## API reference

[`validator` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/validator)
