---
title: Autocert
weight: 10
---

`extensions/autocert` defines the certificate manager interface used by `Start`. The interface is satisfied by `golang.org/x/crypto/acme/autocert.Manager` without an adapter.

## Interface

```go
type Manager interface {
    GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error)
    HTTPHandler(fallback http.Handler) http.Handler
}
```

`GetCertificate` is called during the TLS handshake. `HTTPHandler` handles ACME HTTP-01 challenges and passes other requests to the fallback.

`golang.org/x/crypto/acme/autocert.Manager` satisfies the interface directly, without an adapter.

## Hostname warm-up

`HostnamesProvider` is an optional interface:

```go
type HostnamesProvider interface {
    Hostnames() []string
}
```

`Start` uses it to fetch a certificate before starting HTTP/3 and WebTransport. Managers without it, or that return no hostnames, are used directly; their QUIC servers fetch the certificate on the first handshake instead of delaying startup.

## Usage

```go
import "golang.org/x/crypto/acme/autocert"

mgr := &autocert.Manager{
    Cache:      autocert.DirCache("/var/cache/certs"),
    Prompt:     autocert.AcceptTOS,
    HostPolicy: autocert.HostWhitelist("example.com"),
}

app := zh.New(zh.Config{
    Extensions: zh.ExtensionsConfig{
        AutocertManager: mgr,
    },
})

log.Fatal(app.Start(ctx))
```

`Start` detects `Extensions.AutocertManager`, fetches certificates on demand, starts the HTTPS listener, and configures HTTP/3 and WebTransport with the same manager.

## RSA fallback

`AutocertRSALegacyFallback` requests an RSA certificate in addition to the ECDSA one for clients that cannot verify ECDSA, such as very old TLS stacks. When false, every client receives the ECDSA certificate and older clients fail the handshake.

## API reference

[`extensions/autocert` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/extensions/autocert)
