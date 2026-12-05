# OpenAPI Example

This example demonstrates generating an OpenAPI 3.1 document from typed handlers.

## Features

- Typed handlers with automatic request binding and validation
- Schemas generated from the same structs used with `Bind`/`Validate`
- Path and query parameters derived from struct tags
- Shared Problem Details error responses
- The document served as JSON at `/openapi.json`

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Method   | Endpoint        | Description                          |
|----------|-----------------|--------------------------------------|
| `GET`    | `/users`        | List users (optional `limit` query)  |
| `POST`   | `/users`        | Create a user                        |
| `GET`    | `/users/{id}`   | Get a user by ID                     |
| `DELETE` | `/users/{id}`   | Delete a user                        |
| `GET`    | `/openapi.json` | Generated OpenAPI 3.1 document       |

## Test Commands

### Generate the document
```bash
curl http://localhost:8080/openapi.json | jq .
```

### Create a user
```bash
curl -X POST http://localhost:8080/users \
  -H "Content-Type: application/json" \
  -d '{"name": "Alice", "age": 30}'
```

### List users
```bash
curl "http://localhost:8080/users?limit=10"
```

### Get a user
```bash
curl http://localhost:8080/users/1
```

### Delete a user
```bash
curl -X DELETE http://localhost:8080/users/1
```

## How It Works

Each route is registered with `openapi.Handler`, which ties the request and
response types to the endpoint:

```go
app.GET("/users/{id}", openapi.Handler[GetUserRequest, User](
    openapi.Endpoint{Summary: "Get a user", Tags: []string{"users"}},
    func(w http.ResponseWriter, r *http.Request, req *GetUserRequest) (*User, error) {
        return store.get(req.ID)
    },
))
```

`GetUserRequest` uses a `path` tag for the parameter, so the generated document
includes it as a typed path parameter. `CreateUserRequest` uses `json` and
`validate` tags, which become the request body schema and its constraints.

`openapi.Collect` walks the registered routes and builds the document:

```go
doc, err := openapi.Collect(app, openapi.Config{
    Info: openapi.Info{Title: "Users API", Version: "1.0.0"},
})
app.GET("/openapi.json", doc.Handler())
```
