# zerohttp v2 P0 Execution Checklist

This is the deduplicated execution view of `V2_PLAN.md` section 6.1. Each checkbox is one workstream. Most fit in one PR; the larger items can be split into small PRs as long as the whole workstream lands before the release candidate.

## Rules

- Work on the long-lived `v2` branch. Use one short-lived branch per checklist item.
- Update the matching checkbox in this file in the same PR that completes the workstream.
- Keep P0 PRs focused. Do not mix in P1 cleanup, path rewrites, or documentation work.
- Every PR adds a regression test that uses the public API, not internals.
- Run `go test ./... -race`, `go vet`, and `govulncheck` before merge.
- Do not tag `v2.0.0` until every box is checked.

## Start here: first 10 PRs

1. A1. Path filter bypass (done in #257)
2. B1. Config default merge (done in #263)
3. A2. HMAC canonicalization (done in #259)
4. A3. JWT expiration and claims (done in #260)
5. A4. CORS Vary and credentials (done in #261)
6. A5. pprof exposure (done in #262)
7. F1. Core storage lock contract (done in #264)
8. F2. Redis lock ownership (done in contrib #49)
9. C1. Binding correctness (done in #266)
10. E1. Metrics labels (done in #267)

## Track A: Security middleware

- [x] **A1. Path filter bypass**
  - Findings: `CC-1`
  - Scope: one shared filter helper. Exclusions use the escaped request path; inclusions match either the escaped or decoded path so percent-encoded characters cannot hide a routed path. Update every middleware that currently uses `OriginalPath` for an exclusion: API key, basic, JWT, HMAC, CSRF, mTLS, security headers, host, CORS, digest, tracer, and cache.
  - Depends on: none.
  - Done when: `/public%2Fsecret` cannot skip an excluded `/public/` prefix and reach a protected wildcard route. Every affected middleware has a regression test. Encoded unreserved characters also cannot bypass an included prefix.
  - Completed in: [#257](https://github.com/alexferl/zerohttp/pull/257).

- [x] **A2. HMAC canonicalization**
  - Findings: `CC-2`, `H-1`, `H-3`, `H-5`, `H-8`
  - Scope: the canonical string binds the method, escaped path, query, required headers, access key ID, and credential timestamp. Share one signer and verifier. Presigned URLs advertise the exact signed-header list, including `Content-Type`.
  - Depends on: A1 for path semantics.
  - Done when: changing a required header, rewriting the timestamp, changing path spelling, or presigning with `Content-Type` cannot produce a valid signature, and mismatches return 401.
  - Completed in: [#259](https://github.com/alexferl/zerohttp/pull/259).

- [x] **A3. JWT expiration and claims**
  - Findings: `J-1`, `J-2`, `J-3`, `J-6`
  - Scope: require `exp` by default, reject nil claims with a nil error, deep-copy claims, preserve custom claims on refresh through a hook, and split validation from generation/revocation.
  - Depends on: none.
  - Done when: no-exp tokens are rejected, `(nil, nil)` from a store is rejected, refresh retains roles/scopes/tenant/audience claims, and logout revocation works.
  - Completed in: [#260](https://github.com/alexferl/zerohttp/pull/260).

- [x] **A4. CORS Vary and credentials**
  - Findings: `O-1`, `O-2`, `O-3`
  - Scope: always emit `Vary: Origin` when reflecting an origin, emit the method and header Vary tokens on preflight, reject wildcard origins with `AllowCredentials`, and support wildcard methods and headers.
  - Depends on: none.
  - Done when: shared-cache poisoning tests pass, wildcard plus credentials is rejected, and preflight responses carry the required Vary tokens.
  - Completed in: [#261](https://github.com/alexferl/zerohttp/pull/261).

- [x] **A5. pprof exposure**
  - Findings: `P1`, `P3`, `P5` (include `P4` if touching comparison code)
  - Scope: wrap the index handler so disabled profiles are unreachable, fail closed when crypto/rand fails, reject partial `AuthConfig`, and use constant-time password comparison.
  - Depends on: none.
  - Done when: disabled profiles return 404, no hardcoded fallback password exists, and an account with an empty password cannot be created.
  - Completed in: [#262](https://github.com/alexferl/zerohttp/pull/262).

## Track B: Configuration and wiring

- [x] **B1. Config default merge**
  - Findings: `C-01`, `C-02`
  - Scope: preserve default-true booleans when an explicit config is passed. At minimum `TLS.RedirectHTTP` and `requestlogger.LogErrors`. Use pointer booleans or explicit defaults.
  - Depends on: none.
  - Done when: `New(Config{Addr: ":8080"})` keeps `TLS.RedirectHTTP == true`, and a partial request-logger config keeps `LogErrors` enabled.
  - Completed in: [#263](https://github.com/alexferl/zerohttp/pull/263).

- [x] **B2. Validator wiring**
  - Findings: `C-14`, `V-02`
  - Scope: `Config.Validator` is used by `BindAndValidate` and `openapi.Handler`. Unify the public `Validator` signature so the built-in validator satisfies it.
  - Depends on: B1, C2.
  - Done when: a custom validator that always errors is called by both binding and OpenAPI, and the built-in validator satisfies the public interface.
  - Completed in: [#269](https://github.com/alexferl/zerohttp/pull/269).

## Track C: Data plane

- [x] **C1. Binding correctness**
  - Findings: `B-01`, `B-02`, `B-03`, `B-05`
  - Scope: accept JSON with trailing whitespace, reject trailing data without the `Len()` heuristic, parse at the destination bit width, treat an empty body as empty, and support named types in parameter extraction.
  - Depends on: none.
  - Done when: fuzz tests cover whitespace and trailing data, numeric overflow is rejected, bodyless DELETE/GET succeeds, and named-type extraction tests pass.
  - Completed in: [#266](https://github.com/alexferl/zerohttp/pull/266).

- [x] **C2. Validator correctness**
  - Findings: `VA-01`, `VA-02`, `VA-03`, `VA-04`
  - Scope: `unique` never panics, unexported embedded structs are traversed, pointer embeds are handled, and custom `Validate` runs for non-addressable values.
  - Depends on: none.
  - Done when: each case has a table test and `unique` works with slices of structs and `[]any`.
  - Completed in: [#268](https://github.com/alexferl/zerohttp/pull/268).

- [x] **C3. Rendering and Problem Details**
  - Findings: `V-05`, `V-06`
  - Scope: validate status codes before writing, suppress bodies for statuses that do not allow them, and reserve the RFC 9457 member names from extension overrides.
  - Depends on: none.
  - Done when: invalid statuses return an error before headers, and `status`, `title`, `detail`, `type`, and `instance` cannot be overridden by extensions.
  - Completed in: [#270](https://github.com/alexferl/zerohttp/pull/270).

## Track D: Lifecycle

- [x] **D1. Listeners and addresses**
  - Findings: `S-01`, `S-02`
  - Scope: create or adopt listeners once, pass them to `Serve`, and return the actual bound `net.Addr` for HTTP, TLS, and metrics. Support ephemeral ports.
  - Depends on: none.
  - Done when: `Start` uses configured listeners, `ListenerAddr` returns a bound address, and tests no longer mutate unexported listener fields.
  - Completed in: [#271](https://github.com/alexferl/zerohttp/pull/271).

- [x] **D2. Startup and shutdown state machine**
  - Findings: `S-03`, `S-04`, `S-05`, `S-06`, `S-10`
  - Scope: run startup hooks before listeners accept traffic, always run shutdown even when a hook context is canceled, drain before canceling request contexts, make shutdown idempotent, and stop every server on the first fatal error.
  - Depends on: D1.
  - Done when: hook ordering, canceled-context shutdown, in-flight request drain, double shutdown, and partial startup failure all have tests.
  - Completed in: [#272](https://github.com/alexferl/zerohttp/pull/272).

- [x] **D3. AutoTLS and HTTP/3 lifecycle**
  - Findings: `S-07`, `S-08`, `H-01` (include `S-11`, `X-13` if touching QUIC tracking)
  - Scope: track the ACME HTTP server, filter `http.ErrServerClosed`, include it in shutdown, release the server lock before blocking HTTP/3 serve calls, and track QUIC server errors.
  - Depends on: D1, D2.
  - Done when: `Close` during a blocked HTTP/3 serve does not deadlock, and AutoTLS shutdown does not report a graceful close as an error.
  - Completed in: [#273](https://github.com/alexferl/zerohttp/pull/273).

## Track E: Traffic, resilience, and HTTP semantics

- [x] **E1. Metrics labels**
  - Findings: `R-04`
  - Scope: use `r.Pattern` for metrics labels, use a constant for unmatched requests, and handle HEAD and auto-OPTIONS without raw path fallback.
  - Depends on: none.
  - Done when: random 404 paths produce one bounded series and route labels match the registered pattern.
  - Completed in: [#267](https://github.com/alexferl/zerohttp/pull/267).

- [x] **E2. Cache safety**
  - Findings: `C1`, `C2`, `C3`
  - Scope: recover background refresh panics, use a separate singleflight namespace for background work, return tagged results, and make `CacheAuthenticated` include the identity in the key.
  - Depends on: none.
  - Done when: a panicking background refresh cannot crash the process, foreground requests cannot join a background refresh, and one user's authenticated response cannot be replayed to another.
  - Completed in: [#274](https://github.com/alexferl/zerohttp/pull/274).

- [x] **E3. Cache correctness**
  - Findings: `C4`, `C5`, `C6`, `C7`, `C8`, `C9`
  - Scope: delete every Vary variant on invalidation, discard refreshes that started before invalidation, honor preconditions on hits, treat `s-maxage` as implying `proxy-revalidate`, hash all repeated Vary values, and use the escaped path in keys.
  - Depends on: E2.
  - Done when: invalidation, refresh races, conditional requests, and Vary collision tests pass.
  - Completed in: [#275](https://github.com/alexferl/zerohttp/pull/275).

- [x] **E4. Body handling**
  - Findings: `I1`, `I2`, `RL1`, `RL2`
  - Scope: never hand a truncated body to a handler, preserve `http.MaxBytesReader`, return 413 for `MaxBytesError`, and fix middleware ordering.
  - Depends on: none.
  - Done when: oversized bodies produce 413 without partial handler input, and request-body-size behavior is consistent in the default stack.
  - Completed in: [#276](https://github.com/alexferl/zerohttp/pull/276).

- [x] **E5. Circuit breaker**
  - Findings: `CB1`, `CB2`
  - Scope: fix half-open slot accounting and attribute results to the state that admitted the request.
  - Depends on: none.
  - Done when: half-open slots do not leak on `ErrAbortHandler`, and late results cannot close the circuit early.
  - Completed in: [#277](https://github.com/alexferl/zerohttp/pull/277).

- [x] **E6. Bulkhead and load shedding**
  - Findings: `B1`, `L2`
  - Scope: do not evict a limiter with in-flight requests, and enforce the concurrency limit under eviction.
  - Depends on: none.
  - Done when: eviction tests show the configured limit is never exceeded and in-flight requests finish.
  - Completed in: [#278](https://github.com/alexferl/zerohttp/pull/278).

- [x] **E7. Reverse proxy health check**
  - Findings: `RP1`
  - Scope: fix zero health-check timeout semantics so enabling health checks does not mark every backend unhealthy.
  - Depends on: none.
  - Done when: the default health check succeeds against a live backend and failures return the documented status.
  - Completed in: [#279](https://github.com/alexferl/zerohttp/pull/279).

- [x] **E8. Recover**
  - Findings: `RC1`, `RC2`
  - Scope: do not append a 500 body to a committed response, and clear framing headers when replacing a response.
  - Depends on: none.
  - Done when: a panic after a partial write preserves the committed status and does not corrupt framing.
  - Completed in: [#280](https://github.com/alexferl/zerohttp/pull/280).

- [x] **E9. Informational responses**
  - Findings: `T1`, `P4`, `I5`, `EH1` (the 103 response group)
  - Scope: one 1xx-aware writer used by timeout, compress, idempotency, and early hints. 1xx responses are never treated as final and never forwarded twice.
  - Depends on: none.
  - Done when: 103 followed by a final response works in every affected middleware.
  - Completed in: [#281](https://github.com/alexferl/zerohttp/pull/281).

- [x] **E10. HEAD handling**
  - Findings: `E-01`, `E-02`
  - Scope: remove the full-body HEAD buffer, do not commit 200 before a panic, and let the recover middleware produce the proper error.
  - Depends on: E8.
  - Done when: HEAD does not allocate the full body, and a panic during HEAD returns 500.
  - Completed in: [#282](https://github.com/alexferl/zerohttp/pull/282).

## Track F: Storage and contrib data integrity

- [x] **F1. Core storage lock contract**
  - Findings: `S-01 (storage)`
  - Scope: `Lock` returns an opaque token or handle, `Unlock` requires it, and adapters use compare-and-delete semantics.
  - Depends on: none.
  - Done when: an expired lock cannot be released by its old holder, and the interface and docs describe lease ownership.
  - Completed in: [#264](https://github.com/alexferl/zerohttp/pull/264).

- [x] **F2. Redis lock ownership**
  - Findings: `F Redis locks`
  - Scope: implement the core lock contract in the Redis storage and idempotency adapters.
  - Depends on: F1.
  - Done when: concurrency tests prove only the current holder can unlock, including after TTL expiry.
  - Completed in: [zerohttp-contrib#49](https://github.com/alexferl/zerohttp-contrib/pull/49).

- [x] **F3. Redis cache and idempotency schemas**
  - Findings: `F cache/idempotency`
  - Scope: remove the duplicate Redis stores or make them marshal the core record types. Add cross-schema compatibility tests.
  - Depends on: F1.
  - Done when: core and contrib records decode into each other, and a zero status code can never reach `WriteHeader`.
  - Completed in: [#283](https://github.com/alexferl/zerohttp/pull/283) and [zerohttp-contrib#50](https://github.com/alexferl/zerohttp-contrib/pull/50).

- [x] **F4. Redis rate limiting**
  - Findings: `F ratelimit`
  - Scope: correct reset and TTL semantics and expose an explicit fail-open or fail-closed policy.
  - Depends on: none.
  - Done when: idle windows do not grant a free bucket, reset times are in the future, and Redis errors follow the configured policy.
  - Completed in: [zerohttp-contrib#51](https://github.com/alexferl/zerohttp-contrib/pull/51).

- [x] **F5. Config loader correctness**
  - Findings: `F config`
  - Scope: resolve environment values once, return errors from typed getters, reject numeric overflow, guard recursive structs, and select config files deterministically.
  - Depends on: none.
  - Done when: the config table covers comma and JSON environment forms, overflow, recursive types, and `.yml` versus `.yaml`.
  - Completed in: [zerohttp-contrib#52](https://github.com/alexferl/zerohttp-contrib/pull/52).

- [x] **F6. Contrib JWX**
  - Findings: `F JWX`
  - Scope: require `exp`, write a TTL-bounded revocation marker, enforce `RequiredClaims`, and normalize core HS256 claims.
  - Depends on: A3 for JWT semantics.
  - Done when: no-exp tokens are rejected, revocation expires, and required claims are enforced.
  - Completed in: [zerohttp-contrib#53](https://github.com/alexferl/zerohttp-contrib/pull/53).

## Track G: Support packages and static files

- [x] **G1. SSE**
  - Findings: `S2`, `S3`
  - Scope: validate replay before committing 200, expose `Done` so a hub close unblocks the handler, and make replay atomic with registration.
  - Depends on: none.
  - Done when: invalid replay returns an error without a committed response, and hub shutdown unblocks handlers.
  - Completed in: [#284](https://github.com/alexferl/zerohttp/pull/284).

- [x] **G2. Tracing**
  - Findings: `T1`, `T2` (the trace group)
  - Scope: use the remote W3C traceparent as the parent span and return a no-op span instead of nil from `SpanFromContext`.
  - Depends on: none.
  - Done when: incoming trace context produces a child span, and a nil-safe span is returned when tracing is disabled.
  - Completed in: [#285](https://github.com/alexferl/zerohttp/pull/285).

- [x] **G3. Autocert interface**
  - Findings: `X1`
  - Scope: make `Hostnames` optional or remove it so `x/crypto/acme/autocert.Manager` satisfies the interface.
  - Depends on: none.
  - Done when: the real x/crypto manager can be used without an adapter.
  - Completed in: [#286](https://github.com/alexferl/zerohttp/pull/286).

- [x] **G4. Static file security**
  - Findings: `F-03`, `F-04`
  - Scope: disable directory listings by default and prevent symlink escape for disk-backed serving.
  - Depends on: none.
  - Done when: listings are off unless explicitly enabled, and symlinks outside the root are not served.
  - Completed in: [#287](https://github.com/alexferl/zerohttp/pull/287).

## Track H: CI

- [x] **H1. CI injection**
  - Findings: `CI injection`
  - Scope: pass `matrix.module` through an environment variable, quote it in shell, and apply least-privilege workflow permissions.
  - Depends on: none.
  - Done when: a crafted module directory name cannot inject shell syntax.
  - Completed in: [zerohttp-contrib#54](https://github.com/alexferl/zerohttp-contrib/pull/54).

## P0 completion gate

- [x] Every checklist item above is checked.
- [x] Every P0 row in `V2_PLAN.md` section 6.1 maps to a checked item.
- [x] `go test ./... -race`, `go vet`, and `govulncheck` pass for every affected module.
- [x] No P0 fix depends on an unmerged path rewrite, examples move, or contrib extraction.
- [ ] The v2.0.0 release candidate has a clean security review.
