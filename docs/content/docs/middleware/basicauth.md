---
title: Basic Auth
weight: 20
---

HTTP Basic Authentication middleware. Implements [RFC 7617](https://www.rfc-editor.org/rfc/rfc7617.html).

## Usage

```go
// With static credentials
app.Use(basicauth.New(basicauth.Config{
    Realm: "Protected Area",
    Credentials: map[string]string{
        "admin": "secretpassword",
    },
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `Realm` | "Restricted" | Realm is the authentication realm. |
| `Credentials` | - | Credentials is a map of username -> password |
| `Validator` | - | Validator is a custom function to validate credentials (optional) |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip basic auth. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where basic auth is explicitly applied. If set, basic auth will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, basic auth applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
