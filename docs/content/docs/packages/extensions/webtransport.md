---
title: WebTransport
weight: 40
---

`extensions/webtransport` defines the interfaces a WebTransport server implements. WebTransport provides multiplexed, low-latency, bidirectional streams over HTTP/3. `github.com/quic-go/webtransport-go` satisfies the base interface.

## Interfaces

```go
type Server interface {
    ListenAndServe() error
    ListenAndServeTLS(certFile, keyFile string) error
    Close() error
}
```

Optional interfaces:

- `ServerWithShutdown` adds `Shutdown(ctx context.Context) error`. A graceful zerohttp shutdown calls it when implemented and falls back to `Close`, which terminates open sessions. webtransport-go has no `Shutdown` method, so use an adapter when sessions must drain.
- `ServerWithAutocert` adds `ListenAndServeTLSWithAutocert(manager autocert.Manager) error` for `Start` when AutoTLS is enabled. webtransport-go does not implement it directly, so AutoTLS requires an adapter.
- `ServerWithTLSConfig` adds `GetTLSConfig` and `SetTLSConfig` through the shared `autocert.TLSConfigServer` interface, so zerohttp applies the shared `TLSConfig` options and the autocert certificate function.

When `TLS.CertFile` and `TLS.KeyFile` are empty, zerohttp calls `ListenAndServe` and the server's own TLS config must supply the certificate. Set its `TLSConfig` with `Certificates` or `GetCertificate` before passing the server to zerohttp. This supports certificates loaded in memory, for example from a secret manager. If the server implements `ServerWithTLSConfig`, zerohttp still applies the shared TLS options to that config.

## Usage

```go
import (
    quichttp3 "github.com/quic-go/quic-go/http3"
    wt "github.com/quic-go/webtransport-go"
)

h3 := &quichttp3.Server{Addr: ":443"}
wtServer := &wt.Server{H3: h3}
app := zh.New(zh.Config{
    TLS: zh.TLSConfig{
        Addr:     ":443",
        CertFile: "cert.pem",
        KeyFile:  "key.pem",
    },
    Extensions: zh.ExtensionsConfig{WebTransportServer: wtServer},
})
h3.Handler = app

log.Fatal(app.Start(ctx))
```

The WebTransport server is configured once at construction through `Extensions.WebTransportServer`. It starts automatically with TLS; you do not call its `ListenAndServeTLS` yourself.

## Relationship to HTTP/3

WebTransport runs on top of an HTTP/3 server. The same QUIC listener can serve HTTP/3 requests and WebTransport sessions.

Do not set both `Extensions.HTTP3Server` and `Extensions.WebTransportServer` when they wrap the same underlying HTTP/3 server. zerohttp starts each extension, which would bind the same QUIC address twice. In that case configure only `WebTransportServer`, point its HTTP/3 server handler at the app, and add the `Alt-Svc` header in the application if clients also need HTTP/3.

## API reference

[`extensions/webtransport` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/extensions/webtransport)
