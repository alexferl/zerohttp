# Prefer Example

This example demonstrates RFC 7240 `Prefer` header parsing. Handlers confirm
the preferences they applied with the `Preference-Applied` response header.

## Features

- Parse `respond-async`, `wait`, `handling`, and `return`
- Confirm applied preferences with `Preference-Applied`
- Return a minimal response or a representation

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Method | Endpoint  | Description                              |
|--------|-----------|------------------------------------------|
| `GET`  | `/`       | Index page with documentation            |
| `GET`  | `/items`  | Honors `return` and `wait`               |
| `POST` | `/jobs`   | Honors `respond-async`                   |

## Test Commands

### Full representation
```bash
curl -i -H 'Prefer: wait=5, return=representation' http://localhost:8080/items
```

Shows:
```
HTTP/1.1 200 OK
Preference-Applied: wait=5, return=representation
```

### Minimal representation
```bash
curl -i -H 'Prefer: return=minimal' http://localhost:8080/items
```

Shows:
```
HTTP/1.1 204 No Content
Preference-Applied: return=minimal
```

### Asynchronous processing
```bash
curl -i -X POST -H 'Prefer: respond-async' http://localhost:8080/jobs
```

Shows:
```
HTTP/1.1 202 Accepted
Preference-Applied: respond-async
```

## How It Works

The middleware parses the request header and stores the result in the context:

```go
p, _ := prefer.FromContext(r.Context())

if p.Return == prefer.ReturnMinimal {
    prefer.Apply(w, p, prefer.Return)
    w.WriteHeader(http.StatusNoContent)
    return nil
}
```

`prefer.Apply` writes `Preference-Applied` only for the preferences you pass,
so clients learn which ones the server actually honored. Unrecognized
preferences are preserved in `p.Unknown` and are never echoed back.
