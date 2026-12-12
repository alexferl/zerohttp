---
title: Value
weight: 370
---

Context value injection middleware.

## Usage

```go
// Define a typed key instead of using a string.
var versionKey value.Key[string]

app.Use(value.With(versionKey, "1.0.0"))

// In a handler:
version, ok := value.Get[string](r, versionKey)
```

A typed `value.Key` prevents collisions between unrelated packages. `Get`
returns the zero value and `false` for a missing key, a mismatched type, or a
nil request.

See the [API reference](https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2/middleware/value) for `With` and `Get`.
