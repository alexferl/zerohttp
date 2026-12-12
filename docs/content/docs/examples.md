---
title: Examples
weight: 6
---

The repository has focused examples for individual features and complete
applications that show how the pieces fit together.

## Focused examples

[`examples/`](https://github.com/zerohttp-dev/zerohttp/tree/v2/examples)
contains small programs grouped by area:

- `core/`: routing, binding, validation, errors, configuration, OpenAPI
- `middleware/`: one example per middleware, including cache, CSRF, rate
  limiting, bulkhead, compression, and auth
- `third_party/`: sessions with SCS and other integrations
- `extensions/`: HTTP/3, WebSocket, and WebTransport
- `sse/`, `metrics/`, `pprof/`, `healthcheck/`, `versioning/`, `pagination/`

Run one directly from the examples module:

```bash
cd examples && go run ./core/hello_world
```

## Example applications

Start from [`zerohttp-starter`](https://github.com/zerohttp-dev/starter):
a minimal API starter with typed CRUD, validation, Problem Details, OpenAPI,
health probes, configuration, metrics, tracing, and Docker.

Example applications built on the starter:

- [`zerohttp-example-fullstack`](https://github.com/zerohttp-dev/example-fullstack):
  a full-stack starter with a Solid SPA embedded in the Go binary, cookie JWT
  sessions with CSRF, MongoDB and Redis support, and observability.
- [`zerohttp-example-gateway`](https://github.com/zerohttp-dev/example-gateway):
  an API gateway with routing, authentication, weighted traffic, resilience,
  and tracing.
- [`zerohttp-example-edge-cache`](https://github.com/zerohttp-dev/example-edge-cache):
  an RFC 9111 edge cache with Redis, purge, signed URLs, and tracing.
- [`zerohttp-example-jobs`](https://github.com/zerohttp-dev/example-jobs):
  a simulated pipeline runner with live SSE job logs, Redis Streams replay,
  and Pub/Sub fan-out across replicas.

## Integrations

Redis storage, JWT/JWKS authentication, OpenTelemetry tracing, and distributed
rate-limit stores live in
[`zerohttp-contrib`](https://github.com/zerohttp-dev/contrib). See the
[contrib documentation](https://zerohttp-dev.github.io/contrib/) for
installation, configuration, and runnable examples.
