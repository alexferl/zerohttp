---
title: Middleware
weight: 3
---

zerohttp ships 38 middleware packages. All of them implement the standard
`func(http.Handler) http.Handler` signature, so you can mix them with
middleware from any other library.

## Auth and security

| Package | Description |
|---|---|
| [`apikeyauth`](apikeyauth) | API key authentication with constant-time comparison and scopes |
| [`basicauth`](basicauth) | HTTP Basic authentication |
| [`csrf`](csrf) | Cross-site request forgery protection |
| [`hmacauth`](hmacauth) | HMAC request signing |
| [`jwtauth`](jwtauth) | JWT authentication |
| [`mtls`](mtls) | Mutual TLS client certificates |
| [`signedurl`](signedurl) | HMAC-signed URLs for temporary access |
| [`cors`](cors) | Cross-origin resource sharing |

## Resilience

| Package | Description |
|---|---|
| [`bulkhead`](bulkhead) | Fixed concurrency limiting |
| [`circuitbreaker`](circuitbreaker) | Circuit breaker for failing dependencies |
| [`loadshed`](loadshed) | Adaptive load shedding |
| [`ratelimit`](ratelimit) | Token bucket, sliding window, and fixed window rate limiting |
| [`timeout`](timeout) | Request timeouts |

## Caching and performance

| Package | Description |
|---|---|
| [`cache`](cache) | [RFC 9111](https://www.rfc-editor.org/rfc/rfc9111.html) HTTP caching with origin-driven freshness |
| [`compress`](compress) | Response compression |
| [`etag`](etag) | ETag generation and validation |
| [`idempotency`](idempotency) | Idempotent request handling |
| [`nocache`](nocache) | Cache-busting response headers |

## HTTP semantics

| Package | Description |
|---|---|
| [`contentcharset`](contentcharset) | Content-Type charset validation |
| [`contentencoding`](contentencoding) | Content-Encoding validation |
| [`contenttype`](contenttype) | Content-Type validation |
| [`mediatype`](mediatype) | Media type negotiation |
| [`prefer`](prefer) | [RFC 7240](https://www.rfc-editor.org/rfc/rfc7240.html) Prefer header parsing |
| [`trailingslash`](trailingslash) | Trailing slash normalization |

## Observability

| Package | Description |
|---|---|
| [`requestid`](requestid) | Request ID generation |
| [`requestlogger`](requestlogger) | Structured request and response logging |
| [`tracer`](tracer) | Distributed tracing |

## Standards and headers

| Package | Description |
|---|---|
| [`deprecation`](deprecation) | Deprecation and Sunset headers |
| [`digest`](digest) | Content-Digest and Repr-Digest ([RFC 9530](https://www.rfc-editor.org/rfc/rfc9530.html)) |
| [`securityheaders`](securityheaders) | CSP, HSTS, X-Frame-Options, and more |
| [`servertiming`](servertiming) | Server-Timing response header |
| [`setheader`](setheader) | Custom response headers |

## Request handling

| Package | Description |
|---|---|
| [`host`](host) | Host header validation |
| [`realip`](realip) | Client IP extraction |
| [`recover`](recover) | Panic recovery |
| [`requestbodysize`](requestbodysize) | Request body size limits |
| [`reverseproxy`](reverseproxy) | Reverse proxy |
| [`value`](value) | Context value injection |

Each page has a usage example, the configuration fields, and a link to the full
API reference on [pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/middleware).
