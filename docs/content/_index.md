---
title: zerohttp
layout: hextra-home
---

{{< hextra/hero-badge link="https://github.com/zerohttp-dev/zerohttp" >}}
  <span>Star on GitHub</span>
  {{< icon name="arrow-right" >}}
{{< /hextra/hero-badge >}}

<div style="margin-top: 1.5rem; margin-bottom: 1.5rem;">
{{< hextra/hero-headline >}}
  Lightweight, secure-by-default HTTP for Go
{{< /hextra/hero-headline >}}
</div>

<div style="margin-bottom: 3rem;">
{{< hextra/hero-subtitle >}}
  Built on net/http with zero external dependencies. Typed handlers, OpenAPI 3.1, RFC 9457 errors, validation, and secure defaults out of the box.
{{< /hextra/hero-subtitle >}}
</div>

<div style="margin-bottom: 5rem;">
{{< hextra/hero-button text="Get Started" link="docs/getting-started/installation" >}}
</div>

{{< hextra/feature-grid style="gap: 1.5rem; margin-top: 1rem;" >}}
  {{< hextra/feature-card title="Standard library foundation" subtitle="Handlers stay http.HandlerFunc and work with existing middleware and tooling." icon="code" >}}
  {{< hextra/feature-card title="Secure by default" subtitle="Security headers, body limits, panic recovery, and request IDs are applied automatically." icon="shield-check" >}}
  {{< hextra/feature-card title="Zero dependencies" subtitle="A single module built on the standard library, so your service stays lean." icon="cube" >}}
  {{< hextra/feature-card title="Errors that make sense" subtitle="Return an error from a handler and get an RFC 9457 Problem Details response." icon="beaker" >}}
  {{< hextra/feature-card title="Batteries included" subtitle="CORS, rate limiting, auth, caching, compression, circuit breaking, and more." icon="lightning-bolt" >}}
  {{< hextra/feature-card title="OpenAPI 3.1" subtitle="Generate a spec from typed handlers and the same structs you bind and validate." icon="book-open" >}}
{{< /hextra/feature-grid >}}
