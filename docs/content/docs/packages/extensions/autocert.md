---
title: Autocert
weight: 10
---

`extensions/autocert` defines the certificate manager interface used by `StartAutoTLS`. The interface is satisfied by `golang.org/x/crypto/acme/autocert.Manager` without an adapter.

## Interface

```go
type Manager interface {
    GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error)
    HTTPHandler(fallback http.Handler) http.Handler
    Hostnames() []string
}
```

`GetCertificate` is called during the TLS handshake. `HTTPHandler` handles ACME HTTP-01 challenges and passes other requests to the fallback. `Hostnames` returns the configured hostnames so zerohttp can fetch certificates before starting HTTP/3. It must return at least one hostname.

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

log.Fatal(app.StartAutoTLS())
```

`StartAutoTLS` fetches certificates on demand, starts the HTTPS listener, and configures HTTP/3 and WebTransport with the same manager.

## RSA fallback

`AutocertRSALegacyFallback` requests an RSA certificate in addition to the ECDSA one for clients that cannot verify ECDSA, such as very old TLS stacks. When false, every client receives the ECDSA certificate and older clients fail the handshake.

## API reference

[`extensions/autocert` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/extensions/autocert)
