---
title: Documentation
next: getting-started
---

zerohttp is a lightweight, secure-by-default HTTP framework for Go. It builds
on `net/http` rather than replacing it: your handlers are standard
`http.HandlerFunc`, and existing middleware keeps working.

## Start here

{{< cards >}}
  {{< card link="getting-started/installation" title="Installation" icon="book-open" >}}
  {{< card link="getting-started/quick-start" title="Quick Start" icon="lightning-bolt" >}}
  {{< card link="guides" title="Guides" icon="code" >}}
  {{< card link="middleware" title="Middleware" icon="server" >}}
  {{< card link="packages" title="Packages" icon="cube" >}}
  {{< card link="contrib" title="Contrib" icon="cube" >}}
  {{< card link="benchmarks" title="Benchmarks" icon="chart-bar" >}}
  {{< card link="examples" title="Examples" icon="terminal" >}}
{{< /cards >}}

## At a glance

- **Standard library only.** No external dependencies, no framework types
  leaking into your handlers.
- **Secure by default.** Request IDs, panic recovery, body size limits,
  security headers, and request logging are on unless you turn them off.
- **Handler errors become HTTP responses.** Return `error` and get RFC 9457
  Problem Details automatically.
- **Batteries included.** 38 middleware packages covering auth, caching,
  rate limiting, compression, resilience, and HTTP standards, plus core
  packages for SSE, health checks, metrics, tracing, validation, pagination,
  and testing.
- **[OpenAPI 3.1]({{< ref "/docs/packages/openapi" >}}).** Generate a spec from
  typed handlers and the same structs used for binding and validation.

API reference lives on [pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp).
