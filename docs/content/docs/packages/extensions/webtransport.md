---
title: WebTransport
weight: 40
---

`extensions/webtransport` defines the interfaces a WebTransport server implements. WebTransport provides multiplexed, low-latency, bidirectional streams over HTTP/3. `github.com/quic-go/webtransport-go` satisfies the interfaces.

## Interfaces

```go
type Server interface {
    ListenAndServeTLS(certFile, keyFile string) error
    Close() error
}
```

Optional interfaces mirror `http3`:

- `ServerWithAutocert` adds `ListenAndServeTLSWithAutocert(manager autocert.Manager) error` for `Start` when AutoTLS is enabled.
- `ServerWithTLSConfig` adds `GetTLSConfig` and `SetTLSConfig`, so zerohttp applies the shared `TLSConfig` options and the autocert certificate function.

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

WebTransport runs on top of an HTTP/3 server. The same QUIC listener can serve HTTP/3 requests and WebTransport sessions. Configure both extensions when clients need both.

## API reference

[`extensions/webtransport` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/extensions/webtransport)
