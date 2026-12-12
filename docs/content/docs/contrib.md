---
title: Contrib
weight: 5
---

Optional integrations built on top of zerohttp live in
[zerohttp-contrib](https://zerohttp-dev.github.io/contrib/). They ship
separately so the core stays dependency-free, and each module is standalone, so
an application imports only the pieces it uses.

## Modules

### Configuration

| Module | Description |
|---|---|
| [Configuration](https://zerohttp-dev.github.io/contrib/docs/config/) | TOML, environment, and flag loading built on [viper](https://github.com/spf13/viper) and [pflag](https://github.com/spf13/pflag), with struct registration, generic getters, and computed defaults |

### Adapters

| Module | Description |
|---|---|
| [Huma](https://zerohttp-dev.github.io/contrib/docs/adapters/huma/) | OpenAPI 3.1 APIs built with [Huma](https://github.com/danielgtaylor/huma) |
| [zerolog](https://zerohttp-dev.github.io/contrib/docs/adapters/zerolog/) | Structured logging through [zerolog](https://github.com/rs/zerolog) |

### Extensions

| Module | Description |
|---|---|
| [Autocert](https://zerohttp-dev.github.io/contrib/docs/extensions/autocert/) | Let's Encrypt certificates with automatic renewal using [golang.org/x/crypto/acme/autocert](https://pkg.go.dev/golang.org/x/crypto/acme/autocert) |
| [HTTP/3](https://zerohttp-dev.github.io/contrib/docs/extensions/http3/) | HTTP/3 over QUIC with [quic-go](https://github.com/quic-go/quic-go) |
| [WebSocket](https://zerohttp-dev.github.io/contrib/docs/extensions/websocket/) | WebSocket upgrades with [gorilla/websocket](https://github.com/gorilla/websocket) |
| [WebTransport](https://zerohttp-dev.github.io/contrib/docs/extensions/webtransport/) | WebTransport streams and datagrams with [quic-go/webtransport-go](https://github.com/quic-go/webtransport-go) |

### Middleware backends

| Module | Description |
|---|---|
| [Cache](https://zerohttp-dev.github.io/contrib/docs/middleware/cache/) | Redis-backed response cache using [go-redis](https://github.com/redis/go-redis) |
| [Compression](https://zerohttp-dev.github.io/contrib/docs/middleware/compress/) | Brotli and Zstd compression providers from [andybalholm/brotli](https://github.com/andybalholm/brotli) and [klauspost/compress](https://github.com/klauspost/compress) |
| [Idempotency](https://zerohttp-dev.github.io/contrib/docs/middleware/idempotency/) | Redis-backed idempotency records and locks using [go-redis](https://github.com/redis/go-redis) |
| [JWT Auth](https://zerohttp-dev.github.io/contrib/docs/middleware/jwtauth/) | [jwx](https://github.com/lestrrat-go/jwx)-based token validation, signing, and revocation |
| [Rate limiting](https://zerohttp-dev.github.io/contrib/docs/middleware/ratelimit/) | Redis-backed distributed rate limiting using [go-redis](https://github.com/redis/go-redis) |
| [Tracer](https://zerohttp-dev.github.io/contrib/docs/middleware/tracer/) | [OpenTelemetry](https://opentelemetry.io/)-based tracer and OTLP exporters |

### Storage

| Module | Description |
|---|---|
| [Storage](https://zerohttp-dev.github.io/contrib/docs/storage/) | Redis implementation of `storage.Storage`, `storage.Locker`, and `storage.Inspector` using [go-redis](https://github.com/redis/go-redis) |

## Repository

- [zerohttp-contrib on GitHub](https://github.com/zerohttp-dev/contrib)
- [Module API reference](https://github.com/zerohttp-dev/contrib)
