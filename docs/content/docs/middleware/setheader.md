---
title: Set Header
weight: 330
---

Custom response header middleware.

## Usage

```go
// Set custom headers
app.Use(setheader.New(setheader.Config{
    Headers: map[string]string{
        "X-Powered-By": "MyApp",
        "X-Version":    "1.0.0",
    },
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Headers` | {} (empty map) | Headers is a map of header key-value pairs to set. |
| `ExcludedPaths` | [] | Paths that skip the header middleware. Cannot be combined with `IncludedPaths`. |
| `IncludedPaths` | [] | Paths where headers are applied. Cannot be combined with `ExcludedPaths`. |
