# Deprecation Example

This example demonstrates the deprecation middleware. It adds the RFC 9745
`Deprecation` header, the RFC 8594 `Sunset` header, and a `Link` header with
`rel="deprecation"`.

## Features

- Route-specific deprecation
- Group-level deprecation
- Optional deprecation link

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Method | Endpoint     | Description                        |
|--------|--------------|------------------------------------|
| `GET`  | `/`          | Index page with documentation      |
| `GET`  | `/v1/users`  | Deprecated route                   |
| `GET`  | `/v1/legacy` | Deprecated group of routes         |

## Test Commands

### Route-specific deprecation
```bash
curl -i http://localhost:8080/v1/users
```

Shows:
```
HTTP/1.1 200 OK
Deprecation: @1767225600
Sunset: Fri, 01 Jan 2027 00:00:00 GMT
Link: <https://example.com/deprecations/v1-users>; rel="deprecation"
```

### Group-level deprecation
```bash
curl -i http://localhost:8080/v1/legacy
```

Shows:
```
HTTP/1.1 200 OK
Deprecation: @1764547200
Sunset: Tue, 01 Jun 2027 00:00:00 GMT
Link: <https://example.com/deprecations/v1>; rel="deprecation"
```

## How It Works

The middleware sets the headers before calling the next handler. Apply it to a
single route:

```go
app.GET("/v1/users", zh.HandlerFunc(listUsers),
    deprecation.New(deprecation.Config{
        Deprecation: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
        Sunset:      time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
        Link:        "https://example.com/deprecations/v1-users",
    }),
)
```

Or to a group:

```go
app.Group(func(v1 zh.Router) {
    v1.Use(deprecation.New(deprecation.Config{...}))
    v1.GET("/v1/legacy", zh.HandlerFunc(legacyHandler))
})
```

Zero `Deprecation` or `Sunset` values omit the corresponding header.
