# Digest Example

This example demonstrates the digest middleware. It adds RFC 9530
`Content-Digest` and `Repr-Digest` headers so clients can verify the response
body.

## Features

- `Content-Digest` over the content as sent
- `Repr-Digest` over the selected representation
- SHA-256 (default) and SHA-512
- Choosing which digest headers to send

## Running the Example

```bash
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Method | Endpoint        | Description                     |
|--------|-----------------|---------------------------------|
| `GET`  | `/`             | SHA-256 digests                 |
| `GET`  | `/sha512`       | SHA-512 digests                 |
| `GET`  | `/content-only` | `Content-Digest` only           |

## Test Commands

### SHA-256
```bash
curl -i http://localhost:8080/
```

Shows:
```
HTTP/1.1 200 OK
Content-Digest: sha-256=:Sbhz+5z688Cb3CpVvemt/a+0VxUnbQl+deKmbmUMGc8=:
Repr-Digest: sha-256=:Sbhz+5z688Cb3CpVvemt/a+0VxUnbQl+deKmbmUMGc8=:
Content-Type: application/json; charset=utf-8
```

The two headers are equal when the response is not content-encoded.

### SHA-512
```bash
curl -i http://localhost:8080/sha512
```

Shows:
```
Content-Digest: sha-512=:...:
Repr-Digest: sha-512=:...:
```

### Verify the digest
```bash
curl -s http://localhost:8080/ | openssl dgst -sha256 -binary | base64
```

The output matches the value inside `Content-Digest`.

### Content-Digest only
```bash
curl -i http://localhost:8080/content-only
```

Shows:
```
Content-Digest: sha-256=:9G2PPf6VpURDzrCzLKavNy278tWlRiakRHxaR6Q1bpI=:
```

## How It Works

The middleware buffers the response up to `MaxBufferSize` (1MB by default),
computes the digests after the handler returns, and writes the headers before
committing the response. Responses larger than the buffer, and responses that
call `Flush`, are sent without digest headers.

Add the digest middleware before compression middleware so `Content-Digest`
covers the encoded body:

```go
app.Use(digest.New())
app.Use(compress.New())
```

`Repr-Digest` is omitted when the response has a `Content-Encoding`, because
the decoded representation is not available at that point.
