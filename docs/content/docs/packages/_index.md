---
title: Packages
weight: 4
---

Core packages outside the middleware stack: HTTP helpers, observability, and
application plumbing. Each page covers the common path; the full API is on
[pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp).

## HTTP

| Package | Description |
|---|---|
| [`openapi`](openapi) | Generate OpenAPI 3.1 documents from typed handlers |
| [`earlyhints`](earlyhints) | Send HTTP 103 Early Hints |
| [`healthcheck`](healthcheck) | Kubernetes-style liveness, readiness, and startup probes |
| [`pagination`](pagination) | Offset pagination with standard response headers |
| [`sse`](sse) | Server-Sent Events with hubs, replay, and heartbeats |
| [`versioning`](versioning) | Path, header, and media type API version negotiation |

## Observability

| Package | Description |
|---|---|
| [`log`](log) | Pluggable structured logging |
| [`metrics`](metrics) | Prometheus-compatible metrics |
| [`pprof`](pprof) | Authenticated runtime profiling endpoints |
| [`trace`](trace) | Pluggable distributed tracing and W3C trace context |

## Foundations

| Package | Description |
|---|---|
| [`extensions`](extensions) | Optional interfaces for HTTP/3, WebSocket, WebTransport, and autocert |
| [`httpx`](httpx) | HTTP header, content type, and value constants |
| [`storage`](storage) | Shared storage interface for middleware backends |
| [`validator`](validator) | Struct tag validation with no external dependencies |
| [`zhtest`](zhtest) | Request builders, assertions, golden files, and HTTP fixtures |
