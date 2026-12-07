# Signed URL Example

This example demonstrates temporary access to resources with HMAC-signed URLs.

The link itself is the credential. A signed URL carries an expiry and a
signature over the method, host, path, and query, so it can be shared without a
session or API key and stops working when it expires.

## Configuration

```go
secret := []byte("0123456789abcdef0123456789abcdef")
signer := signedurl.NewSigner(signedurl.Config{Secret: secret})

app.Group(func(g zh.Router) {
    g.Use(signer.Middleware())
    g.GET("/files/{name}", serveFile)
})
```

The `/link` route stays unprotected and generates a link valid for one minute:

```go
link, err := signer.Sign(
    "http://"+r.Host+"/files/report.pdf?download=1",
    http.MethodGet,
    time.Now().Add(time.Minute),
)
```

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Endpoint | Description |
|---|---|
| `GET /link` | Generates a signed link to `/files/report.pdf` |
| `GET /files/{name}` | Protected; requires a valid `exp` and `sig` |

## Test Commands

### Get a signed link

```bash
curl -s localhost:8080/link
# {"url":"http://localhost:8080/files/report.pdf?download=1&exp=...&sig=..."}
```

### Use it

Copy the URL from the response:

```bash
curl -i "http://localhost:8080/files/report.pdf?download=1&exp=...&sig=..."
# HTTP/1.1 200 OK
# contents of report.pdf
```

### Tamper with it

Changing the path, an extra query parameter, the method, or the host
invalidates the signature:

```bash
curl -i "http://localhost:8080/files/report.pdf?download=2&exp=...&sig=..."
# HTTP/1.1 403 Forbidden
# {"title":"Forbidden","status":403,"detail":"invalid or expired signature"}
```

### Missing signature

```bash
curl -i localhost:8080/files/report.pdf
# HTTP/1.1 403 Forbidden
```

### Expired link

Links are valid for one minute. After that the same URL returns 403 with the
same Problem Details response.
