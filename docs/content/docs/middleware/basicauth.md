---
title: Basic Auth
weight: 20
---

HTTP Basic Authentication middleware. Implements [RFC 7617](https://www.rfc-editor.org/rfc/rfc7617.html).

## Security

Basic authentication sends credentials base64-encoded, not encrypted. Use it
only over TLS. The `Credentials` map stores passwords in plaintext in process
memory; prefer `Validator` when passwords must be hashed or kept in an external
identity store.

When both `Validator` and `Credentials` are set, `Validator` takes precedence
and `Credentials` is ignored.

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

The authenticated username is available to handlers and to `OnSuccess`:

```go
app.Use(basicauth.New(basicauth.Config{
    Validator: func(username, password string) bool {
        return checkPassword(username, password)
    },
    OnSuccess: func(r *http.Request, username string) {
        slog.Info("authenticated", "user", username)
    },
}))

app.GET("/whoami", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    username, ok := basicauth.GetIdentity(r)
    if !ok {
        return zh.R.JSON(w, http.StatusUnauthorized, zh.M{"error": "not authenticated"})
    }
    return zh.R.JSON(w, http.StatusOK, zh.M{"user": username})
}))
```

A custom `ErrorHandler` can inspect the failure through `basicauth.GetError`,
which returns `ErrMissingCredentials` or `ErrInvalidCredentials`. The
`WWW-Authenticate` challenge is set before the handler runs.

## Configuration

| Field | Default | Description |
|---|---|---|
| `Realm` | "Restricted" | Realm is the authentication realm sent in the WWW-Authenticate challenge. |
| `Credentials` | - | Credentials is a map of username -> password. Validator takes precedence when both are set. |
| `Validator` | - | Validator is a custom function to validate credentials (optional). When set, Credentials is ignored. |
| `ErrorHandler` | 401 with RFC 9457 Problem Details | ErrorHandler is called when authentication fails. The failure reason is available through GetError. |
| `OnSuccess` | - | OnSuccess is called after credentials are accepted. The username is already available through GetIdentity. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths that skip basic auth. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where basic auth is explicitly applied. If set, basic auth will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, basic auth applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
