# zerohttp v2 P1 Execution Checklist

This is the deduplicated execution view of `V2_PLAN.md` section 6.2. Each
checkbox is one workstream. Most fit in one PR; the larger items can be split
into small PRs as long as the whole workstream lands.

P1 work targets `v2.0.0` where the release window allows. Anything deferred
must be marked as deferred here and scheduled for `v2.1`.

## Rules

- Work on the long-lived `v2` branch. Use one short-lived branch per checklist item.
- Update the matching checkbox in this file in the same PR that completes the workstream.
- Keep P1 PRs focused. Do not mix in P0 work, path rewrites, or documentation migration.
- Every behavior change gets a regression test that uses the public API.
- Every removed or renamed public symbol gets an entry in `MIGRATION.md`.
- Run `go test ./... -race`, `go vet`, and `govulncheck` for every affected module before merge.
- The Stage 3 build and test matrix must still pass after each breaking change.

## Suggested order

1. Settle the public surface: `LOG1`, `API1` to `API3`, then `CFG1` to `CFG5`.
2. Fix routing and the data plane: `RT1`, `RT2`, `STC1`, `HDL1`, `BND1`, `RND1`.
3. Finish the remaining data plane and middleware items.
4. Run `CTR1`, `INF1`, and `MIG1` alongside the rest, since they touch other repositories and docs.

## Track A: Config and construction

- [x] **CFG1. Config merge can express unset**
  - Findings: `C-03`, `CC-3`
  - Scope: replace reflection merge with per-package `withDefaults()` and explicit optional fields. Empty non-nil slices and maps must clear defaults, and explicit zero must be distinguishable from unset.
  - Depends on: none.
  - Done when: `hmacauth.RequiredHeaders`, `csrf.ExcludedMethods`, `cors.AllowedOrigins`, `nocache.Headers`, and digest skip lists can be cleared, and tests cover both explicit zero and empty collections.
  - Completed in: #297

- [x] **CFG2. Uniform variadic constructors**
  - Findings: `C-04`, V2_PLAN section 5.6 action 1
  - Scope: keep `New(cfg ...Config)` so `New()` needs no argument, but accept at most one config and panic with a clear message on more. Apply the same zero-or-one rule to middleware constructors. Move remaining positional dependencies such as `trace.Tracer` into `Config` so middleware constructors take only configuration. The reverse proxy keeps the shape defined by RPR1.
  - Depends on: none.
  - Done when: passing two configs fails at construction instead of silently dropping the second, zero and one config still work, and `tracer.New` takes only config with the tracer in `Config`.
  - Completed in: #298

- [x] **CFG3. Defaults are copies, not shared state**
  - Findings: `C-05`, `C-06`, `CC-4`
  - Scope: replace mutable `DefaultConfig` variables with functions returning deep copies. Clone slices, maps, and pointer targets in constructors. Treat the caller's config as read-only after `New`.
  - Depends on: CFG1.
  - Done when: mutating a returned config or a caller slice or map after construction cannot change live servers or later defaults, and a race test passes.
  - Completed in: #299

- [x] **CFG4. Address precedence and explicit disable**
  - Findings: `C-07`, `C-08`, `C-10`
  - Scope: apply `Config.Addr` and `TLS.Addr` when the supplied `http.Server` address is empty, reject ambiguous combinations, and add explicit `HTTP.Enabled` and `TLS.Enabled` controls.
  - Depends on: CFG1.
  - Done when: an address is never silently ignored, port 80 cannot be selected accidentally, and plain HTTP can be disabled explicitly.
  - Completed in: #300

- [x] **CFG5. Naming and documentation consistency**
  - Findings: `C-11`, `C-12`, `C-16`
  - Scope: distinguish built-in middlewares from extra middlewares in names and docs, correct the `TLSConfig` comments, and fix the tracer default documentation.
  - Depends on: none.
  - Done when: names and docs match behavior, and the configuration reference is generated or checked against struct tags.
  - Completed in: #301

## Track B: API and routing

- [x] **API1. Logger and router ownership**
  - Findings: `A-01`, `A-02`
  - Scope: remove the split-brain logger where `Server.Logger` shadows the embedded router logger, and remove the misleading router configuration surface.
  - Depends on: LOG1 for the logger type.
  - Done when: one logger is configured per server, and routing options belong only to the router.
  - Completed in: #292

- [x] **API2. Split the Router interface**
  - Findings: `A-03`, `A-04`
  - Scope: split the 26-method `Router` interface into registration, introspection, static serving, and error-handler interfaces. Unexport the embedded router field and expose `Router()` only if needed.
  - Depends on: none.
  - Done when: users cannot replace the router after `New` in a way that desynchronizes handlers from introspection state.
  - Completed in: #293

- [x] **API3. Extension configuration and lifecycle**
  - Findings: `A-05`, `A-06`, `A-11`
  - Scope: make extensions part of `Config.Extensions`, define explicit lifecycle entry points, and remove public setters that mutate live servers.
  - Depends on: CFG1.
  - Done when: extensions are configured before construction, lifecycle behavior is documented, and no setter can race with serving.
  - Completed in: #295, #296

- [x] **RT1. Match ServeMux semantics**
  - Findings: `R-01`, `R-02`, `R-03`
  - Scope: stop reimplementing matching. Use `http.Request.Pattern` as the source of truth for metrics and introspection, maintain a pattern registry that mirrors `ServeMux`, and support `{$}` and trailing-slash subtree semantics.
  - Depends on: none.
  - Done when: tests derived from `net/http` cover subtrees, wildcards, and `{$}`, and 404/405 decisions plus `RoutePattern` are correct.
  - Completed in: #302

- [x] **RT2. Group handlers and Use timing**
  - Findings: `R-06`, `R-07`, `R-08`
  - Scope: fix or explicitly reject group-level `NotFound` and `MethodNotAllowed`, document and enforce `Use` timing, and gate or remove the raw `ServeMux()` escape hatch.
  - Depends on: RT1.
  - Done when: group handlers cannot be silently ignored, `Use` semantics are tested before and after route registration, and raw mux access cannot bypass route tracking.
  - Completed in: #303

## Track C: HTTP data plane

- [x] **STC1. Static file serving**
  - Findings: `F-01`, `F-02`, `F-06`, `F-07`
  - Scope: fix root and nested index handling, SPA fallback behavior, custom NotFound routing, directory listings, symlink escapes, the `".."` substring check, duplicate stat/open work, per-request config copies, and the public API shape.
  - Depends on: none.
  - Done when: table tests cover root and nested indexes, fallback, missing files, listings, symlinks, and legitimate filenames, and requests do not stat or copy the whole config twice.
  - Completed in: #304

- [x] **HDL1. HEAD handling and committed responses**
  - Findings: `E-03`, `E-05`, `E-06`, `E-09`
  - Scope: remove or cap the HEAD body buffer, avoid committing headers on panic, track whether a response is committed, add `Config.ErrorHandler`, and use the request logger instead of a global logger.
  - Depends on: LOG1.
  - Done when: HEAD does not bypass ETag or compression, a panic produces a 500 instead of a committed 200, handler errors never write twice, and errors use the configured handler and logger.
  - Completed in: #305

- [x] **BND1. Binding semantics**
  - Findings: `B-04`, `B-06`, `B-11`, `B-12`, `B-13`, `B-15`, `B-17`
  - Scope: parse media types with `mime.ParseMediaType`, accept vendor `+json` case-insensitively, return 415 for unknown types, align form/query unknown-key policy, match `encoding/json` embedding, make multipart files lazy and closable with cleanup and limits, fold `Path` into `Binder`, and remove the whole-body `recordingReader`.
  - Depends on: none.
  - Done when: table and fuzz tests cover media types, unknown keys, embedding, named types, multipart leaks and overflow, and no binding path copies the whole body.
  - Completed in: #306

- [x] **RND1. Rendering, validation, and Problem Details**
  - Findings: `V-04`, `V-07`, `V-08`, `V-09`, `V-10`, `V-11`, `V-14`, `V-15`
  - Scope: validate statuses before writing, reserve RFC 9457 member names, consolidate on one case-insensitive Accept parser that supports `application/*`, make `RenderAndValidate` handle structs and slices of structs while skipping non-struct JSON values, reduce the renderer interface, and expose `problem` publicly.
  - Depends on: none.
  - Done when: invalid statuses and bodyless statuses are handled before headers, extension keys cannot override standard members, Accept parser tests pass, and the renderer surface is small or explicitly documented as advanced.
  - Completed in: #307

- [x] **VAL1. Validator robustness**
  - Findings: `VA-05`, `VA-06`, `VA-07`, `VA-09`, `VA-10`
  - Scope: add a visited-type set and depth limit, bound traversal cost, define one canonical field-error naming scheme across validator and binder, and reconcile behavior with the docs.
  - Depends on: none.
  - Done when: recursive models cannot loop or exhaust the stack, field names are consistent, and documentation matches behavior.
  - Completed in: #308

- [x] **OAS1. OpenAPI correctness**
  - Findings: `O-02`, `O-03`, `O-05`, `O-06`, `O-08`, `O-09`, `O-12`
  - Scope: model `json.Marshaler` and nil slice, map, and pointer nullability by actual JSON encoding, reject undeclared security schemes, make `Collect` see wrapped handlers, validate endpoint statuses, stabilize component names, and cache the generated document.
  - Depends on: RND1 for Problem Details and status handling.
  - Done when: schema tests cover Marshaler and nil values, security references are checked, wrapping does not hide handlers, names are stable across registration order, and `Document.Handler` does not marshal per request.
  - Completed in: #309

- [x] **VER1. Versioning behavior**
  - Findings: `VR-03`, `VR-04`, `VR-05`, `VR-06`
  - Scope: stop `group.Static` and `group.StaticDir` from panicking, validate version names at configuration time, preserve vendor media type parameters, and document status behavior.
  - Depends on: none.
  - Done when: group static works, invalid versions fail early, parameters survive media type rewriting, and status documentation is tested.
  - Completed in: #310

- [x] **PAG1. Pagination defaults and safety**
  - Findings: `P-01`, `P-02`, `P-03`
  - Scope: apply defaults inside `LimitSkip`, `Headers`, and `WriteHeaders`, guard a nil URL, and replace mutable global defaults with a config object or functions.
  - Depends on: none.
  - Done when: values and headers always reflect the same defaulted limit, a nil URL cannot panic, and concurrent tests pass.
  - Completed in: #311

## Track D: Middleware

- [x] **STO1. Storage contract and conformance**
  - Findings: `S-02`, `S-03`
  - Scope: document concurrency, copying, and lifecycle rules, and add a conformance suite covering Get, Set, Delete, TTL, concurrent locks, ownership, and copy semantics.
  - Depends on: none.
  - Done when: every storage adapter passes the same suite, and the contract documentation covers the tested behavior.
  - Completed in: #312

- [x] **RQL1. Request logger**
  - Findings: `RL3` to `RL9`, `RL11`, `RL12`
  - Scope: enforce body limits without unbounded buffering, mask sensitive headers and fields, stabilize logged fields, and handle store errors and panics consistently.
  - Depends on: LOG1.
  - Done when: body limits are enforced, redaction is tested, error and panic paths log once with request context, and configured fields are always present.
  - Completed in: #313

- [x] **CN1. Content negotiation**
  - Findings: `N1`, `N2`, `N6`, `N7`, `N8`, `N10`
  - Scope: handle wildcards, identity, `q=0`, empty lists, and missing types according to the HTTP specification.
  - Depends on: RND1 for the shared Accept parser.
  - Done when: table and fuzz tests select the correct representation, `q=0` refusals return 406, and identity and missing types are handled explicitly.
  - Completed in: #314

- [x] **CMP1. Compression**
  - Findings: compress report `P1`, `P2`, `P3`, `P5`, `P6`, `P7`, `P9`
  - Scope: honor client q-values, reject `q=0`, fix `identity;q=0`, announce the encoding before flushing bytes, correct deflate framing, validate content types and level, and emit the required Vary tokens.
  - Depends on: CN1.
  - Done when: negotiation and flush ordering are covered by tests, deflate output is valid, invalid levels fail at construction, and Vary is correct on every negotiated response.
  - Completed in: #315

- [x] **ETG1. ETag and conditional requests**
  - Findings: ETag report `E1` to `E6`
  - Scope: fix flush behavior, `If-Match`, middleware ordering, 412 responses, range requests, and HEAD.
  - Depends on: HDL1.
  - Done when: conditional, range, HEAD, and flush cases are covered by public-API tests and none produce a committed wrong status.
  - Completed in: #316

- [x] **RLM1. Rate limiting**
  - Findings: ratelimit report `R1` to `R6`, `R9`
  - Scope: define zero and negative semantics, bound metric labels, handle long keys, propagate store errors, and validate configuration.
  - Depends on: none.
  - Done when: invalid limits fail at construction, labels cannot grow without bound, long keys are handled safely, and store failures are distinguishable from denials.
  - Completed in: #317

- [x] **CBR1. Circuit breaker**
  - Findings: `CB3` to `CB6`
  - Scope: expose state for introspection, bound metric labels, use resolved route paths, and make eviction safe.
  - Depends on: RT1 for route labels.
  - Done when: state transitions are observable, labels are bounded, eviction cannot corrupt live state, and tests cover recovery.
  - Completed in: #318

- [x] **BHL1. Bulkhead and load shedding**
  - Findings: `B2` to `B4`, loadshed report `L1`, `L3` to `L7`
  - Scope: validate limits at construction, fix lock handling, stop counting handler panics as successes, and correct the docs.
  - Depends on: none.
  - Done when: invalid limits fail early, panics do not increase capacity, locks cannot be left held, and documented invariants are tested.
  - Completed in: #319

- [x] **TMO1. Timeout**
  - Findings: timeout report `T2` to `T7`
  - Scope: prevent writes after a response is committed, handle panics, bound buffers, avoid goroutine leaks, and validate configuration.
  - Depends on: HDL1 for committed-response tracking.
  - Done when: a timeout cannot append to a committed response, panics are handled, buffers are bounded, and goroutine counts return to baseline.
  - Completed in: #320

- [x] **RPR1. Reverse proxy**
  - Findings: `RP2`, `RP3`, `RP5` to `RP10`
  - Scope: correct weighted selection, unify the constructor, map upstream statuses and errors consistently, validate targets, and test health checks.
  - Depends on: none.
  - Done when: weight distribution is tested, constructor behavior matches other middleware, errors and statuses are stable, and health checks cover failure and recovery.
  - Completed in: #321

- [x] **SMW1. Smaller middleware**
  - Findings: `ST1` to `ST4`, `U1` to `U7`
  - Scope: fix Server-Timing, setheader, trailingslash, and value middleware findings, including ordering and edge cases.
  - Depends on: none.
  - Done when: every listed finding has a focused regression test and the middleware still preserve optional response-writer interfaces.
  - Completed in: #322

- [x] **MET1. Metrics**
  - Findings: `M1`, `M2`, `M4`, `M8`
  - Scope: reject duplicate names and cross-type collisions, stop evicting live series, fix custom-label initialization races, and carry HELP text plus label metadata.
  - Depends on: none.
  - Done when: invalid registrations return errors, eviction keeps live handles valid, concurrent first requests are race-free, and HELP and labels are available to the registry.
  - Completed in: #323

- [x] **SSE1. Server-sent events**
  - Findings: `S1`, `S4`, `S5`, `S9`
  - Scope: return the `Connection` abstraction from `Provider`, validate replay before committing, make replay atomic with registration, enforce TTL on replay, and prevent synchronous broadcasts from blocking indefinitely.
  - Depends on: none.
  - Done when: replay rejection happens before headers, replay and registration cannot interleave, TTL is enforced, and a slow consumer cannot block the broadcaster.
  - Completed in: #324

## Track E: Logging, testing, and extensions

- [x] **LOG1. Adopt slog as the only logger**
  - Findings: logging report `L1`, `L2`, `L3`, `L8`
  - Scope: use `*slog.Logger` in `Config` and request context. Remove the custom `Logger` interface, `Field` helpers, global logger, and every level or color setter.
  - Depends on: none.
  - Done when: no global logger or setter remains, nil uses `slog.Default()`, and tests cover records, levels, fields, context propagation, and isolation between servers.
  - Completed in: #291

- [x] **ZHT1. zhtest correctness**
  - Findings: `Z1` to `Z6`, `Z9`
  - Scope: make assertions fail loudly without a `testing.T`, add `t.Helper`, compare JSON with types and numeric precision, validate `AssertWithin` and `AssertGreater` inputs, and redact credentials in fixtures.
  - Depends on: none.
  - Done when: silent assertions are impossible, failures point at the caller, numeric and JSON equality are type-safe, and Authorization and Cookie values are redacted.
  - Completed in: #325

- [x] **EXT1. Extension interfaces**
  - Findings: `X4`, `X5`, `X6`, `X7`, `X8`
  - Scope: fix the QUIC TLS interface so quic-go and secret-manager certificates work, add safe WebTransport shutdown, correct WebSocket types and context handling, and rename the misspelled file.
  - Depends on: none.
  - Done when: documented calls compile, cert file paths are not mandatory, WebTransport can shut down gracefully without sharing an HTTP/3 server unsafely, and WebSocket deadlines and close errors work.
  - Completed in: #326

## Track F: Contrib, infrastructure, and migration

- [x] **CTR1. Contrib fixes**
  - Findings: contrib `F OTel`, `SSE Redis`, `WebSocket`
  - Scope: parent OTel spans from incoming trace context, make SSE Redis replay tail and topic handling correct, and fix WebSocket `CloseError` and deadline behavior.
  - Depends on: core OTel and SSE interfaces being stable.
  - Done when: contrib tests cover parent spans, replay tail and topic, close errors, and deadlines.
  - Completed in: zerohttp-contrib#56

- [x] **INF1. Infrastructure hygiene**
  - Findings: `F CI`, `F Makefile`, `F release`
  - Scope: remove hardcoded module paths, keep workspace scaffolding only while v2 is unreleased, align Dependabot groups with `go.zerohttp.dev/**`, pin tool versions, and reject release tags whose major does not match the module path.
  - Depends on: none.
  - Done when: no workflow or Makefile hardcodes an old module path, Dependabot and permissions are correct, and the release guard rejects a mismatched major.
  - Completed in: #327, zerohttp-contrib#57, config#2, example-edge-cache#22, example-gateway#16, example-fullstack#14, example-jobs#3, starter#9

- [x] **MIG1. Migration hazards**
  - Findings: `G migration hazards`
  - Scope: remove version drift, update CI hardcodes, badges, Pages links, and Coveralls references, and keep every repository and document on `zerohttp-dev` paths.
  - Depends on: none.
  - Done when: version pins agree across modules, no stale badge or Coveralls reference remains, and old Pages URLs redirect or are documented as redirect-only.
  - Completed in: #328, contrib#58, example-fullstack#16

## P1 completion gate

- [x] Every checklist item above is checked or explicitly marked as deferred to `v2.1`.
- [x] Every P1 row in `V2_PLAN.md` section 6.2 maps to a checklist item.
- [x] `apidiff` against the previous v2 release is reviewed, with every breaking change intentional and documented. No earlier v2 release exists; v1.9.1 is the baseline, recorded in `MIGRATION.md`.
- [x] `MIGRATION.md` covers every removed or renamed public symbol from this checklist.
- [x] The Stage 3 build and test matrix still passes for every module. Run in workspace mode with local replaces while v2.0.0 is unpublished.
