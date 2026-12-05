# Early Hints Example

This example demonstrates HTTP 103 Early Hints (RFC 8297). The server sends
`Link` preload hints before the final response is ready, so the client can
start fetching assets sooner.

## Features

- Send a 103 response with typed `earlyhints.Link` values
- Send raw `Link` header values
- Keep the preload links on the final response

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Method | Endpoint | Description                       |
|--------|----------|-----------------------------------|
| `GET`  | `/`      | Index page with documentation     |
| `GET`  | `/page`  | Typed preload links               |
| `GET`  | `/raw`   | Raw `Link` header value           |

## Test Commands

### Typed links
```bash
curl -i http://localhost:8080/page
```

Shows:
```
HTTP/1.1 103 Early Hints
Link: </static/app.css>; rel="preload"; as="style"
Link: </static/app.js>; rel="preload"; as="script"

HTTP/1.1 200 OK
Content-Type: application/json

{"message":"Early Hints were sent before this response"}
```

### Raw link
```bash
curl -i http://localhost:8080/raw
```

Shows:
```
HTTP/1.1 103 Early Hints
Link: </static/font.woff2>; rel="preload"; as="font"; crossorigin
```

## How It Works

```go
earlyhints.SendLinks(w,
    earlyhints.Link{URI: "/static/app.css", Rel: "preload", Params: []string{`as="style"`}},
    earlyhints.Link{URI: "/static/app.js", Rel: "preload", Params: []string{`as="script"`}},
)
```

`SendLinks` sets the `Link` headers and calls `WriteHeader(103)`. Go's
`net/http` supports any number of informational responses before the final
response, and per RFC 8297 the headers are not cleared, so the final response
also advertises the preloads. The example paths are illustrative; serve the
assets with a static file handler or CDN.
