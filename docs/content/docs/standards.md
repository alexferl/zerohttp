---
title: Standards
weight: 6
---

zerohttp implements these HTTP standards in its core packages and middleware.
For large specifications, the table lists the supported scope rather than
claiming full compliance:

| Standard | Coverage |
|---|---|
| [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html) | Problem Details for HTTP APIs, including validation errors |
| [RFC 9530](https://www.rfc-editor.org/rfc/rfc9530.html) | Digest Fields (`Content-Digest`, `Repr-Digest`) |
| [RFC 9745](https://www.rfc-editor.org/rfc/rfc9745.html) | `Deprecation` header |
| [RFC 8594](https://www.rfc-editor.org/rfc/rfc8594.html) | `Sunset` header |
| [RFC 8288](https://www.rfc-editor.org/rfc/rfc8288.html) | `Link` headers for deprecation, pagination, and early hints |
| [RFC 7240](https://www.rfc-editor.org/rfc/rfc7240.html) | `Prefer` and `Preference-Applied` |
| [RFC 8297](https://www.rfc-editor.org/rfc/rfc8297.html) | `103 Early Hints` |
| [RFC 7838](https://www.rfc-editor.org/rfc/rfc7838.html) | `Alt-Svc` for HTTP/3 |
| [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) | Conditional requests, range requests, and content coding in the relevant packages |
| [RFC 9111](https://www.rfc-editor.org/rfc/rfc9111.html) | Shared-cache subset: freshness, `Vary`, revalidation, stale serving, request directives |
| [RFC 5861](https://www.rfc-editor.org/rfc/rfc5861.html) | `stale-while-revalidate` in the cache middleware |
| [RFC 6265](https://www.rfc-editor.org/rfc/rfc6265.html) | Cookies through `net/http` |
| [RFC 7578](https://www.rfc-editor.org/rfc/rfc7578.html) | `multipart/form-data` binding |
| [RFC 8259](https://www.rfc-editor.org/rfc/rfc8259.html) | JSON binding and rendering through `encoding/json` |
| [RFC 3339](https://www.rfc-editor.org/rfc/rfc3339.html) | Date and time formatting through the standard library |
| [RFC 7617](https://www.rfc-editor.org/rfc/rfc7617.html) | HTTP Basic authentication middleware |
| [RFC 2104](https://www.rfc-editor.org/rfc/rfc2104.html) | HMAC request signing middleware |
| [RFC 6797](https://www.rfc-editor.org/rfc/rfc6797.html) | HTTP Strict Transport Security in the security headers middleware |
| [W3C Server-Timing](https://www.w3.org/TR/server-timing/) | Server-Timing middleware |
| [W3C Trace Context](https://www.w3.org/TR/trace-context/) | `traceparent` and `tracestate` propagation in the tracer middleware |
| [IETF RateLimit headers](https://datatracker.ietf.org/doc/draft-ietf-httpapi-ratelimit-headers/) | `RateLimit-*` headers in the rate limit middleware (draft) |
