# zerohttp v2 P2 checklist

P2 scope is the remainder of `V2_PLAN.md` Appendix B after the P0 and P1
checklists. P2 is not deferred past v2.0.0.

`P2_CATALOG.md` lists the triaged candidates, grouped by audit report. The
triage assigns 287 of the 746 catalog entries to P0 or P1 and 17 to the v2
migration, leaving 442 candidates. Catalog entries are candidates, not
confirmed defects; every item below starts by verifying its candidates against
the current tree and reclassifying any that P0, P1, or the migration already
fixed.

## Triage notes (verified)

- `statusCapture`, `shouldLogRequest`, `jsonNotFoundHandler`, and `jsonMethodNotAllowedHandler` were defined in `router.go` and referenced only from tests. They are removed in #330.
- The `finalize` assertion in `server.go` and `hmacauth.Config.OptionalHeaders` are live. They are reclassified as not dead.
- `securityheaders.DefaultStrictTransportSecurity` was a mutable package global. It is a function returning a fresh copy in #330.
- `internal/rwutil` is shared by most middleware. The ETag overflow delegation was tried in #330 but reverted because CodeQL flags the transparent body write. P2-8 remains open.

## Track A: Audit remainder by report

- [ ] **P2-1. Core server and routing remainder**
  - Findings: B.1 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.1 candidate, covering lifecycle entry point consistency, HTTP/3 setter behavior, route matching and introspection, handler and HEAD remainder, static files, router surface, and naming and documentation nits.
  - Depends on: none.
  - Done when: every B.1 candidate is fixed with a test where behavior changes, or reclassified with a recorded reason, and the B.1 section of the catalog has no unresolved entry.

- [ ] **P2-2. Request and response data plane remainder**
  - Findings: B.2 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.2 candidate, covering binding strictness and typing, multipart file handling, rendering and Problem Details remainder, validation remainder, OpenAPI remainder, versioning remainder, pagination remainder, and storage and tracing remainder.
  - Depends on: P2-1.
  - Done when: every B.2 candidate is fixed or reclassified, with regression tests for every behavior change, and the B.2 section of the catalog has no unresolved entry.

- [ ] **P2-3. Authentication and security remainder**
  - Findings: B.3 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.3 candidate, covering HMAC canonicalization remainder, JWT store and claims remainder, CORS remainder, path filter consistency, context key safety, error handler shape, challenge headers, and config mutation safety.
  - Depends on: none.
  - Done when: every B.3 candidate is fixed or reclassified, with security regression tests for every behavior change, and the B.3 section of the catalog has no unresolved entry.

- [ ] **P2-4. Traffic and resilience middleware remainder**
  - Findings: B.4 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.4 candidate, covering body handling, cache, idempotency, circuit breaker, bulkhead, load shedding, rate limiting, timeout, compression, ETag, content negotiation, metrics, request logging, reverse proxy, recover, early hints, server timing, and setheader remainder.
  - Depends on: none.
  - Done when: every B.4 candidate is fixed or reclassified, with regression tests for every behavior change, and the B.4 section of the catalog has no unresolved entry.

- [ ] **P2-5. Support packages and extensions remainder**
  - Findings: B.5 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.5 candidate, covering metrics, healthcheck, pprof, SSE, tracing, logging, zhtest, extensions, early hints, and smaller support package remainder.
  - Depends on: none.
  - Done when: every B.5 candidate is fixed or reclassified, with regression tests for every behavior change, and the B.5 section of the catalog has no unresolved entry.

- [ ] **P2-6. Contrib, config, and module topology remainder**
  - Findings: B.6 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.6 candidate, covering config loader remainder, Redis store remainder, SSE Redis remainder, JWX remainder, compression adapters, OTel adapter, extension adapters, CI and release remainder, docs, tags, and workspaces.
  - Depends on: none.
  - Done when: every B.6 candidate is fixed or reclassified, with tests for every behavior change, and the B.6 section of the catalog has no unresolved entry.

## Track B: §6.3 cross-cutting cleanups

- [x] **P2-7. Dead code and unused helpers**
  - Findings: `V2_PLAN.md` section 6.3, B.1 `DEAD` tags in `P2_CATALOG.md`
  - Scope: remove or use the `finalize` interface check, `statusCapture`, `shouldLogRequest`, `jsonNotFoundHandler`, `jsonMethodNotAllowedHandler`, `OptionalHeaders`, `ConfigWrapper.IsExcluded`, unreachable pprof proxy paths, and every other `DEAD`-tagged candidate.
  - Depends on: none.
  - Done when: the listed symbols and all `DEAD` candidates are removed or used, and lint no longer reports unused code.
  - Completed in: #330

- [ ] **P2-8. Single bounded response recorder**
  - Findings: `V2_PLAN.md` section 6.3, buffering candidates in B.4 and B.5
  - Scope: consolidate the duplicated buffering in ETag, digest, Server-Timing, request logger, timeout, and idempotency onto the shared `internal/rwutil` recorder, with explicit bounds for each use.
  - Depends on: none.
  - Done when: no middleware owns a second response recorder, every buffer has an explicit limit, and the existing flush and 1xx tests pass.
  - Progress: the ETag delegation attempt was reverted because CodeQL flags the transparent body write. The item is still open.

- [x] **P2-9. Mutable global defaults**
  - Findings: `V2_PLAN.md` section 6.3, config candidates in B.1 and B.4
  - Scope: replace every remaining mutable default global, including `securityheaders.DefaultStrictTransportSecurity`, with a function that returns a fresh copy, and verify constructors snapshot their inputs.
  - Depends on: none.
  - Done when: no exported `var Default*` remains, mutating a returned config cannot affect a live server, and the existing default-copy race tests pass.
  - Completed in: #330

- [ ] **P2-10. Naming and interface segregation**
  - Findings: `V2_PLAN.md` section 6.3
  - Scope: resolve `Files` versus `FilesDir`, `Static` versus `StaticDir`, `StartTLS` versus `ListenAndServeTLS`, `HTTP3AltSvcConfig`, `Route.Middleware` as a count, and related naming and interface candidates, recording a decision for every item.
  - Depends on: P2-1.
  - Done when: every naming candidate is renamed, kept with a documented rationale, or marked as a deliberate v1 compatibility alias.

- [ ] **P2-11. Performance**
  - Findings: `V2_PLAN.md` section 6.3, `PERF` tags in `P2_CATALOG.md`
  - Scope: remove the static double stat, per-request whole `Config` copies, `OriginalPath` reparsing of `RequestURI`, request logger body copying, metrics label cardinality growth, and every other `PERF` candidate.
  - Depends on: none.
  - Done when: each `PERF` candidate has a before and after measurement, and allocation gates cover the context-bound data plane and route introspection.

- [ ] **P2-12. Documentation correctness**
  - Findings: `V2_PLAN.md` section 6.3, `DOCS` tags in `P2_CATALOG.md`
  - Scope: rewrite configuration claims, compile every example snippet, correct field names, middleware behavior, security defaults, and the documentation drift recorded in reports A to F.
  - Depends on: P2-1 to P2-6.
  - Done when: every `DOCS` candidate is fixed, the docs site builds, and a CI job compiles the documentation snippets.

- [ ] **P2-13. Test gaps**
  - Findings: `V2_PLAN.md` section 6.3, `TEST` tags in `P2_CATALOG.md`
  - Scope: add the missing tests for metrics concurrency, SSE failure paths, pprof bypass, reverse proxy health checks, cache invalidation, conditional requests, body-size interactions, tracing propagation, cross-schema storage adapters, and every other `TEST` candidate.
  - Depends on: none.
  - Done when: every `TEST` candidate has a regression or conformance test, and the race suite covers the new tests.

## Track C: §7 quality-plan gates

- [ ] **P2-14. V2_PLAN §7 quality gates**
  - Findings: `V2_PLAN.md` section 7 items 5, 6, 8, 9, 10, 11, 12, and 13
  - Scope: add the `go mod tidy -diff` module check, the core module-graph test, the stricter lint set (`bodyclose`, `gosec`, `errorlint`, `copyloopvar`, `unparam`), the apidiff CI check, benchmark allocation gates, the consumer migration test, and a clean security review; run govulncheck on every module with dependencies.
  - Depends on: P2-6.
  - Done when: every gate runs in CI or is recorded as an upstream release gate with an owner, and the full module matrix passes with `GOWORK=off` once v2.0.0 is published.

## P2 completion gate

- [ ] Every checklist item above is checked.
- [ ] `P2_CATALOG.md` has no unresolved candidate; every entry is fixed, reclassified as not a defect, or assigned to a tracked release gate.
- [ ] Every §6.3 representative item maps to a checklist item.
- [ ] `go test -race`, `go vet`, and `govulncheck` pass for every affected module.
- [ ] No P2 item is deferred past v2.0.0 without an explicit recorded decision.
