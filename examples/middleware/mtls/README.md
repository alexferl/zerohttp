# Mutual TLS Example

This example demonstrates mutual TLS with the mTLS middleware. The server
requires a client certificate, verifies it against a CA, checks a certificate
revocation list, and exposes the certificate to handlers.

## Features

- `tls.RequireAndVerifyClientCert` with a custom client CA pool
- Client certificate enforcement and identity in the request context
- CRL checking, including reload when `crl.pem` changes
- Problem Details responses for rejected requests

## Certificates

The `certs/` directory contains test-only certificates generated for this
example. Never use them in production.

| File                 | Description                          |
|----------------------|--------------------------------------|
| `ca.pem` / `ca.key`  | Test CA                              |
| `server.pem` / `.key`| Server certificate for `localhost`   |
| `client.pem` / `.key`| Valid client certificate (serial 1001) |
| `revoked-client.*`   | Revoked client certificate (serial 1002) |
| `crl.pem`            | CRL revoking serial 1002             |

## Running the Example

```bash
go run .
```

The HTTPS server starts on `https://localhost:8443`, and HTTP on
`http://localhost:8080` redirects to it.

## Test Commands

### Valid client certificate
```bash
curl --cacert certs/ca.pem \
  --cert certs/client.pem --key certs/client.key \
  https://localhost:8443/
```

Shows:
```json
{
  "common": "client",
  "issuer": "zerohttp mTLS Example CA",
  "message": "hello client",
  "not_after": "2027-12-05T...",
  "serial": "1001"
}
```

### Revoked client certificate
```bash
curl --cacert certs/ca.pem \
  --cert certs/revoked-client.pem --key certs/revoked-client.key \
  https://localhost:8443/
```

Returns `403 Forbidden` with a Problem Details body:

```json
{"status":403,"detail":"client certificate revoked", ...}
```

### No client certificate
```bash
curl --cacert certs/ca.pem https://localhost:8443/
```

The TLS handshake fails because the server requires a client certificate.

## CRL Reload

The middleware checks `certs/crl.pem` for changes every five seconds in this
example. Replace it with a CRL that revokes serial 1001 and the valid client
certificate starts returning 403 without restarting the server.

The CRL signature is not verified by the middleware, so only point it at CRLs
you trust and protect the file with filesystem permissions.

## Server Certificate Reload

`ReloadCertificates: new(true)` makes the server check `server.pem` and
`server.key` on each TLS handshake. Replace both files atomically (write to a
temporary file and rename) and new connections use the new certificate without
a restart. A failed reload keeps serving the previous certificate.

## How It Works

```go
app := zh.New(zh.Config{
    TLS: zh.TLSConfig{
        CertFile:           "certs/server.pem",
        KeyFile:            "certs/server.key",
        ClientAuth:         tls.RequireAndVerifyClientCert,
        ClientCAs:          clientCAs,
        ReloadCertificates: new(true),
    },
})

app.Use(mtls.New(mtls.Config{
    CRLFile:           "certs/crl.pem",
    CRLReloadInterval: 5 * time.Second,
}))
```

Handlers read the certificate from the request context:

```go
cert, ok := mtls.CertificateFromContext(r.Context())
```
