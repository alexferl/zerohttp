---
title: Extensions
weight: 20
---

`extensions` defines optional interfaces for features that need third-party implementations: HTTP/3, WebSocket, WebTransport, and automatic TLS certificates. The interfaces live in the zerohttp module and import nothing, so the core stays dependency-free. Your application keeps the third-party dependency in its own `go.mod`.

## Available extensions

| Package | Interface | Typical implementation |
|---|---|---|
| [`autocert`](autocert) | `Manager` | `golang.org/x/crypto/acme/autocert.Manager` |
| [`http3`](http3) | `Server`, `ServerWithAutocert`, `ServerWithTLSConfig` | `github.com/quic-go/quic-go/http3.Server` |
| [`websocket`](websocket) | `Upgrader`, `Connection` | `github.com/gorilla/websocket` |
| [`webtransport`](webtransport) | `Server`, `ServerWithAutocert`, `ServerWithTLSConfig` | `github.com/quic-go/webtransport-go.Server` |

Ready-made adapters for these interfaces are available in
[`zerohttp-contrib`](https://alexferl.github.io/zerohttp-contrib/docs/extensions/).

## Configuration

Extensions are wired through `zh.ExtensionsConfig`:

```go
app := zh.New(zh.Config{
    Extensions: zh.ExtensionsConfig{
        AutocertManager: mgr,
        HTTP3Server:     h3Server,
    },
})
```

| Field | Enables |
|---|---|
| `AutocertManager` | Automatic TLS certificates |
| `AutocertRSALegacyFallback` | RSA certificate alongside ECDSA for old TLS stacks |
| `HTTP3Server` | HTTP/3 over QUIC |
| `HTTP3AltSvc` | Automatic `Alt-Svc` header advertising HTTP/3 |
| `SSEProvider` | Server-Sent Events connections |
| `WebSocketUpgrader` | WebSocket upgrades |
| `WebTransportServer` | WebTransport sessions |

When a field is nil, the feature is disabled. Everything else in zerohttp works without extensions.
