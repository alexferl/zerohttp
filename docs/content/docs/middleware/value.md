---
title: Value
weight: 370
---

Context value injection middleware.

## Usage

```go
app.Use(value.With("version", "1.0.0"))

// In a handler:
version, ok := value.Get[string](r, "version")
```

See the [API reference](https://pkg.go.dev/github.com/alexferl/zerohttp/middleware/value) for `With` and `Get`.
