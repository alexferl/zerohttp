---
title: HTTP/3
weight: 20
---

`extensions/http3` defines the interfaces an HTTP/3 server implements so zerohttp can start and stop it alongside HTTPS. `github.com/quic-go/quic-go/http3` satisfies the base interface.

## Interfaces

```go
type Server interface {
    ListenAndServe() error
    ListenAndServeTLS(certFile, keyFile string) error
    Shutdown(ctx context.Context) error
    Close() error
}
```

Two optional interfaces refine startup:

- `ServerWithAutocert` adds `ListenAndServeTLSWithAutocert(manager autocert.Manager) error`. It is used by `Start` when AutoTLS is enabled. quic-go's server does not implement it directly, so AutoTLS requires an adapter.
- `ServerWithTLSConfig` adds `GetTLSConfig` and `SetTLSConfig` through the shared `autocert.TLSConfigServer` interface. When implemented, zerohttp applies the same `TLSConfig` options used for HTTPS (versions, curves, session tickets, excluding `NextProtos`) and supplies the autocert certificate function. Servers that skip it keep full control of their TLS configuration, but do not inherit those options.

When `TLS.CertFile` and `TLS.KeyFile` are empty, zerohttp calls `ListenAndServe` and the server's own TLS config must supply the certificate. Set its `TLSConfig` with `Certificates` or `GetCertificate` before passing the server to zerohttp. This supports certificates loaded in memory, for example from a secret manager. If the server implements `ServerWithTLSConfig`, zerohttp still applies the shared TLS options to that config.

## Usage

```go
import quichttp3 "github.com/quic-go/quic-go/http3"

h3Server := &quichttp3.Server{Addr: ":443"}
app := zh.New(zh.Config{
    TLS: zh.TLSConfig{
        Addr:     ":443",
        CertFile: "cert.pem",
        KeyFile:  "key.pem",
    },
    Extensions: zh.ExtensionsConfig{HTTP3Server: h3Server},
})
h3Server.Handler = app

log.Fatal(app.Start(ctx))
```

The HTTP/3 server is configured once at construction through `Extensions.HTTP3Server` and starts automatically alongside HTTPS.

## Alt-Svc

zerohttp adds an `Alt-Svc` header to HTTPS responses advertising the HTTP/3 endpoint. `HTTP3AltSvc` configures the max age; the default is 24 hours.

## 0-RTT

QUIC 0-RTT is enabled by the underlying server and is replayable: early requests can be replayed by anyone who captured them. Handlers for non-idempotent methods must tolerate replay, or 0-RTT must be disabled in the QUIC server config. HTTP/2 and HTTP/1.1 have no 0-RTT.

## API reference

[`extensions/http3` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/extensions/http3)
