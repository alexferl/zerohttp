# zerohttp v2 Migration Plan

Status: decisions recorded, ready for execution
Date: 2026-12-10
Scope: `zerohttp`, `zerohttp-contrib`, the new `config` repo, the new `docs` repo, `zerohttp-starter`, and the four showcase example repos under `/Users/alex/dev/go`.

## 0. How to read this document

The plan has four parts:

1. Decisions and topology (sections 1 to 3).
2. The mechanical migration runbook (section 4).
3. The v2 API and defect work (sections 5 and 6).
4. Test, docs, and release planning (sections 7 to 9), followed by the decision record and appendices.

Every finding in the audit catalog has an ID, a severity tag, and a source area. High-impact findings appear in the priority register in section 6 and are repeated with context in section 5. The full catalog is in Appendix B. Findings that were reproduced with a probe or a test are marked VERIFIED. Findings that are code-inspection only are marked INSPECTED. Nothing in this plan was applied to the repositories.

The audit baseline is healthy: `go vet`, `go test ./...`, `go test -race ./...`, `golangci-lint` with the repository configuration, and `govulncheck` all pass on the core module. Contrib modules build and test in both workspace and standalone modes. The defects below are latent semantic, configuration, and security problems, not failing tests.

## 1. Executive summary

The v2 release combines four changes that are cheaper together than separately:

1. Move every repository to the `zerohttp-dev` GitHub organization.
2. Adopt `go.zerohttp.dev` as the vanity module host.
3. Split the ecosystem into clear units: core, contrib, config, docs, and examples.
4. Take the break to fix API and behavior problems that cannot be fixed in v1, while preserving the framework's core promises: standard `net/http` handlers, zero external dependencies in the core module, and secure defaults.

Recommended shape:

| Repo | Module path | Version line | Notes |
|---|---|---|---|
| `zerohttp-dev/zerohttp` | `go.zerohttp.dev/zerohttp/v2` | v2.x.y | Core framework, zero dependencies |
| `zerohttp-dev/contrib` | `go.zerohttp.dev/contrib/.../v2` | v2.x.y per leaf | Multi-module; new v2 identities |
| `zerohttp-dev/config` (new) | `go.zerohttp.dev/config/v2` | v2.x.y | Extracted from `zerohttp-contrib/config`, history preserved |
| `zerohttp-dev/docs` (new) | n/a | n/a | Hugo site for core, contrib, and config, served at `zerohttp.dev` |
| `zerohttp-dev/starter` | `go.zerohttp.dev/starter` | app, tags optional | Consumes core v2 |
| `zerohttp-dev/example-fullstack` | `go.zerohttp.dev/example-fullstack` | app, tags optional | Consumes core v2 |
| `zerohttp-dev/example-gateway` | `go.zerohttp.dev/example-gateway` | app, tags optional | Consumes core v2 |
| `zerohttp-dev/example-edge-cache` | `go.zerohttp.dev/example-edge-cache` | app, tags optional | Consumes core v2 |
| `zerohttp-dev/example-jobs` | `go.zerohttp.dev/example-jobs` | app, tags optional | Consumes core v2 |
| Core repo subdirectory `examples/` | `go.zerohttp.dev/zerohttp/v2/examples` | v1.x.y, tags optional | One module for all focused examples |

v1 is frozen at its existing tags. The migration does not create a v1 maintenance branch and plans no v1 releases, backports, or security fixes.

Why every library module is `/v2`:

- Go's semantic import versioning requires the major suffix on the module path when the major version is 2 or greater. Core is deliberately a v2 module, so its path is `go.zerohttp.dev/zerohttp/v2`, its tags are `v2.x.y`, and consumers import that path.
- Contrib library leaves and config are also v2 modules. Their module paths end in `/v2`: `go.zerohttp.dev/contrib/<module-dir>/v2` and `go.zerohttp.dev/config/v2`, with `v2.0.0` tags. This keeps one major label across every library and makes version support unambiguous.
- The path `go.zerohttp.dev/zerohttp/v2` is valid because the vanity meta tag for prefix `go.zerohttp.dev/zerohttp/v2` points at the core repository. The repository name appears in the path; the shorter `go.zerohttp.dev/v2` was considered, but the selected path is consistent with the other modules.
- Apps stay at unversioned vanity paths (`go.zerohttp.dev/starter`, `go.zerohttp.dev/example-*`), because they are applications rather than imported libraries.

Top findings that should block v2.0.0:

1. Any explicit `Config` disables the documented default `TLS.RedirectHTTP`, and also resets `RequestLogger.LogErrors`. Plaintext HTTP is served instead of being redirected. The same merge defect prevents clearing other non-empty defaults.
2. Path filters used by authentication, authorization, CSRF, host, mTLS, tracing, and related middleware match the decoded path while `ServeMux` routes the escaped path. `/public%2Fsecret` can bypass an excluded `/public/` prefix and reach a protected wildcard route. This is a verified authentication bypass.
3. HMAC request signing does not bind required headers, the access key ID, or the canonical timestamp. A required tenant header can be changed after signing, a credential timestamp can be rewritten, and a signature for one path spelling can authorize another. Presigned URLs with a `Content-Type` always fail.
4. The built-in HS256 JWT store accepts tokens without `exp`, which are then immortal and cannot be revoked. A store returning nil claims with a nil error authenticates the request. Refresh mints new tokens with only `sub` and `jti`, dropping scopes, roles, audience, and tenant claims.
5. CORS omits `Vary: Origin` when `AllowOriginFunc` is used with the default wildcard, and accepts `AllowCredentials: true` with wildcard origins, which is equivalent to open credentialed access. Shared caches can mix responses across origins.
6. pprof's disabled profiles remain reachable through the index handler. A crypto/rand failure falls back to a known hardcoded password. A partial `AuthConfig` creates an account with an empty password.
7. Redis storage and idempotency locks use a plain DEL with no owner token, so an expired lock can be deleted by the old holder after a new holder acquires it. The contrib Redis cache and idempotency stores use private JSON schemas incompatible with the core adapters; cross-decoding produces a zero status code and a `WriteHeader(0)` panic. The Redis rate limiter fails open on errors and miscomputes reset/TTL, roughly doubling admitted throughput.
8. Metrics fall back to the raw request path for 404s, implicit HEAD, auto-OPTIONS, trailing-slash subtrees, and `{$}` patterns. An attacker can create unbounded Prometheus series with random URLs.
9. `Shutdown` can return before stopping any server when a pre-shutdown hook sees a canceled context. It also cancels in-flight request contexts while claiming to drain. `Start` ignores configured listeners, and an HTTP/3 serve call holds the server read lock across the blocking call, deadlocking `Close`.
10. The built-in validator does not satisfy the public `Validator` interface, `Config.Validator` is never consulted by binding or OpenAPI, and HEAD requests buffer entire response bodies and return 200 after a panic.
11. The config loader's generic getters do not decode comma-separated or JSON environment values consistently, silently truncate numbers, recurse forever on recursive pointer structs, and can select the wrong config file.
12. The example tree is 99 programs across 23 modules, most of which compile as part of the core build. This is the direct problem the user called out. One examples module fixes it, and a combined build was verified.

## 2. Target topology and repository layout

### 2.1 Repositories

Rename the repositories during stage 2 so they match the organization and vanity paths: `zerohttp-contrib` becomes `contrib`, `zerohttp-starter` becomes `starter`, and the four `zerohttp-example-*` repositories become `example-*`. GitHub redirects the old repository URLs, and the vanity host decouples module paths from repository names, so the renames do not affect imports. Do not create replacement repositories at the old names.

| Repository | Destination | Purpose |
|---|---|---|
| `zerohttp` | transfer to `zerohttp-dev/zerohttp` | Core framework |
| `zerohttp-contrib` | transfer and rename to `zerohttp-dev/contrib` | Third-party implementations and extension adapters |
| `config` | create under `zerohttp-dev` | Application configuration loader |
| `docs` | create under `zerohttp-dev` | Merged Hugo documentation site |
| `zerohttp-starter` | transfer and rename to `zerohttp-dev/starter` | App template |
| `zerohttp-example-fullstack` | transfer and rename to `zerohttp-dev/example-fullstack` | Showcase app |
| `zerohttp-example-gateway` | transfer and rename to `zerohttp-dev/example-gateway` | Showcase app |
| `zerohttp-example-edge-cache` | transfer and rename to `zerohttp-dev/example-edge-cache` | Showcase app |
| `zerohttp-example-jobs` | transfer and rename to `zerohttp-dev/example-jobs` | Showcase app |

Use a GitHub repository transfer, not a new repository plus a push. A transfer preserves tags, releases, branches, issues, stars, and Pages settings, and GitHub redirects the old URL. Do not create replacement repositories at the old `alexferl/...` names, because that cancels the redirect and breaks old module fetches.

### 2.2 Module paths and tags

| Module | Path | Tag format | Notes |
|---|---|---|---|
| Core | `go.zerohttp.dev/zerohttp/v2` | `v2.0.0` | Repo root; `.go.mod` module directive changes |
| Core v1 frozen | `github.com/alexferl/zerohttp` | Existing `v1.x.y` tags only | No new releases, backports, or maintenance branch |
| Contrib library module | `go.zerohttp.dev/contrib/<module-dir>/v2` | `<module-dir>/v2.0.0` | New v2 module identity; `<module-dir>` is the full directory below the contrib repo root |
| Config | `go.zerohttp.dev/config/v2` | `v2.0.0` | Independent module, no core dependency |
| Examples | `go.zerohttp.dev/zerohttp/v2/examples` | `examples/v1.0.0` optional | One module at the core repo's `examples/` directory |
| Starter and apps | `go.zerohttp.dev/starter`, `go.zerohttp.dev/example-*` | optional | Apps, not imported as libraries |

For contrib, `<module-dir>` is the complete directory path below the contrib repository root, not only the final directory name. The module in `zerohttp-contrib/middleware/cache/redis` therefore becomes:

- Module path: `go.zerohttp.dev/contrib/middleware/cache/redis/v2`
- Tag: `middleware/cache/redis/v2.0.0`
- Import: `import "go.zerohttp.dev/contrib/middleware/cache/redis/v2"`

Likewise, `storage/redis` becomes `go.zerohttp.dev/contrib/storage/redis/v2` with tag `storage/redis/v2.0.0`, and `sse/redis` becomes `go.zerohttp.dev/contrib/sse/redis/v2` with tag `sse/redis/v2.0.0`. There are no shortened paths such as `go.zerohttp.dev/contrib/redis/v2`; the directory structure is preserved.

The core v1 line is frozen at its existing tags. There is no v1 maintenance branch and no planned v1 backports or releases. Consumers who cannot move to v2 can keep importing `github.com/alexferl/zerohttp`; the proxy has cached those versions, and direct fetches follow the GitHub redirect. Do not publish a vanity v1 path: the core repository's default branch declares `go.zerohttp.dev/zerohttp/v2`, and old tags declare the old path, so neither mixes.

### 2.3 Where config lives

`zerohttp-contrib/config` is already a separate module with its own `go.mod`. It imports only `spf13/viper`, `spf13/pflag`, and `spf13/cast`; it does not import zerohttp. It is consumed by the starter, all four showcase apps, the contrib config example, and the contrib root documentation package.

Recommendation:

- Create `zerohttp-dev/config`, extract `config/` with history, set the module to `go.zerohttp.dev/config/v2`, and tag `v2.0.0`.
- Apply the documented v2 cleanup in the same release: remove the deprecated typed registration and getter methods, rename `Get` to `Raw`, add a generic typed `Get[T]`, and fix the environment and file-selection defects listed in section 5.9.
- Move `examples/config` and the config docs with the module.
- Remove `config`, `examples/config`, and the config replace directive from the contrib repository.
- Freeze the old `github.com/alexferl/zerohttp-contrib/config` module at its latest v1 tag. Do not delete old tags or the old directory from old tags.

### 2.4 Where examples live

The core repository currently has 99 example programs. 77 are part of the core module; 22 are nested modules with their own `go.mod` and `go.sum`, mostly because they need third-party dependencies. `go test ./...` in the core compiles the 77, and the examples are part of `go build ./...`, which is the problem the user identified.

Recommendation: one examples module inside the core repository at `examples/go.mod`, module path `go.zerohttp.dev/zerohttp/v2/examples`.

- Delete the 22 nested `go.mod` and `go.sum` files and consolidate their dependencies into the examples module's `go.mod`.
- Pin the current per-example versions rather than letting `go mod tidy` select newer majors. A combined build with all 99 programs was performed during the audit and succeeded, so there is no dependency conflict.
- The module path contains `/v2` in the middle, not at the end, so the examples module's own major version is v1. Tags, if used, are `examples/v1.0.0`.
- Core remains a zero-dependency module. The examples module is excluded from `go test ./...` at the core root and built by its own CI job.
- The tradeoff is that `go run ./examples/core/hello_world` no longer works from the core repository root. Document `cd examples && go run ./core/hello_world` or keep a small Makefile target.
- The decision is to keep examples in the core repository. A separate `zerohttp-dev/examples` repository was considered, but one nested module preserves the core clone and avoids another repository.

The contrib repository should consolidate its 16 example modules into one `examples` module in the same way. Its dependencies are newer than the core examples' pins, so keep the two example modules separate until those pins are reconciled deliberately.

### 2.5 Benchmarks

The `benchmarks/` directory already has its own module. Keep it as a nested module in the core repository for v2 and update its module path and core imports. The decision is to keep it in core rather than create a separate repository.

### 2.6 Apps and module paths

The starter and showcase apps import core v2 and contrib leaves. Use vanity module paths for consistency with the rest of the ecosystem, or plain `github.com/zerohttp-dev/...` paths to keep copied templates independent of the vanity host. Both work. The only requirement is that the `require` directives point at the new module paths and versions.

## 3. Vanity import infrastructure

### 3.1 Current state

`go.zerohttp.dev` does not resolve today. `zerohttp.dev` is registered and currently points to a parking A record at `192.64.119.36` using Namecheap nameservers. `www.zerohttp.dev` resolves to `0.0.0.0`. The `zerohttp-dev` GitHub organization already exists, has zero public repositories, and uses `master` as the default branch for new repositories.

### 3.2 How Go resolves a vanity path

Go fetches `https://<module-path>?go-get=1` and parses:

```html
<meta name="go-import" content="prefix vcs repo-root [subdir]">
```

The prefix must be a path prefix of the requested module path. If the prefix is shorter than the requested path, Go fetches the prefix URL again and verifies that it serves the same tag. A page must not serve multiple matching tags: Go rejects that with `multiple meta tags match import path`. Do not serve a domain-wide tag on the root page, because it would claim every namespace.

Required prefixes for the recommended topology:

| Prefix | Tag |
|---|---|
| `go.zerohttp.dev/zerohttp/v2` | `go.zerohttp.dev/zerohttp/v2 git https://github.com/zerohttp-dev/zerohttp` |
| `go.zerohttp.dev/contrib` | `go.zerohttp.dev/contrib git https://github.com/zerohttp-dev/contrib` |
| `go.zerohttp.dev/config/v2` | `go.zerohttp.dev/config/v2 git https://github.com/zerohttp-dev/config` |
| `go.zerohttp.dev/starter` | `go.zerohttp.dev/starter git https://github.com/zerohttp-dev/starter` |
| `go.zerohttp.dev/example-fullstack` | `go.zerohttp.dev/example-fullstack git https://github.com/zerohttp-dev/example-fullstack` |
| `go.zerohttp.dev/example-gateway` | `go.zerohttp.dev/example-gateway git https://github.com/zerohttp-dev/example-gateway` |
| `go.zerohttp.dev/example-edge-cache` | `go.zerohttp.dev/example-edge-cache git https://github.com/zerohttp-dev/example-edge-cache` |
| `go.zerohttp.dev/example-jobs` | `go.zerohttp.dev/example-jobs git https://github.com/zerohttp-dev/example-jobs` |

The examples module lives in the core repository and is covered by the `/zerohttp/v2` prefix. The contrib leaves carry a `/v2` suffix and are covered by the `/contrib` prefix.

### 3.3 Hosting and DNS requirements

The vanity host setup is owned by the user and is outside this plan. The plan assumes it is in place before any tag is published. The setup must satisfy these requirements:

- Serve one matching `go-import` tag per prefix over valid HTTPS. Do not rely on `GOINSECURE`.
- Resolve arbitrary subpaths under `/contrib` and `/zerohttp/v2`, because each contrib leaf and the examples module are nested modules.
- Be unauthenticated and reachable by `proxy.golang.org`; do not put it behind a bot challenge or basic auth.
- Map `zerohttp.dev` to the docs site and `go.zerohttp.dev` to the vanity host. Redirect `www.zerohttp.dev` to `zerohttp.dev` if it is configured.

A static per-prefix site, a Cloudflare Worker, or any reverse proxy is sufficient. The implementation choice does not affect the module paths or migration steps. The deployed Cloudflare Worker source lives in `zerohttp-dev/vanity`.

### 3.4 Validation commands

Before tagging anything:

```sh
for p in zerohttp/v2 contrib config/v2 starter example-fullstack example-gateway example-edge-cache example-jobs; do
  echo "== $p"
  curl -fsS "https://go.zerohttp.dev/$p?go-get=1" | grep -o '<meta name="go-import"[^>]*>'
done
```

Resolve modules directly, bypassing the proxy and checksum database while the paths are new:

```sh
export GOPROXY=direct
export GONOSUMDB=go.zerohttp.dev

go list -m -versions go.zerohttp.dev/zerohttp/v2
go list -m -json go.zerohttp.dev/zerohttp/v2@v2.0.0
go mod download -x go.zerohttp.dev/zerohttp/v2@v2.0.0
go list -m -versions go.zerohttp.dev/config/v2
go list -m -versions go.zerohttp.dev/contrib/middleware/cache/redis/v2
```

Test a pseudo-version from the branch before the first tag:

```sh
GOPROXY=direct GONOSUMDB=go.zerohttp.dev go list -m go.zerohttp.dev/zerohttp/v2@master
```

After tagging, validate through the public proxy and the checksum database:

```sh
unset GOPROXY GONOSUMDB
go list -m -versions go.zerohttp.dev/zerohttp/v2
go list -m -json go.zerohttp.dev/zerohttp/v2@v2.0.0
curl -fsS https://sum.golang.org/lookup/go.zerohttp.dev/zerohttp/v2@v2.0.0
```

Warm the proxy for every released module so the first consumer does not pay the direct-fetch path:

```sh
for m in \
  go.zerohttp.dev/zerohttp/v2 \
  go.zerohttp.dev/config/v2 \
  go.zerohttp.dev/contrib/storage/redis/v2 \
  go.zerohttp.dev/contrib/middleware/cache/redis/v2 \
  go.zerohttp.dev/contrib/middleware/jwtauth/jwx/v2 \
  go.zerohttp.dev/contrib/middleware/tracer/otel/v2 \
  go.zerohttp.dev/contrib/sse/redis/v2; do
  curl -fsS "https://proxy.golang.org/$m/@v/list" || true
done
```

### 3.5 Proxy, sumdb, and org move interactions

- `proxy.golang.org` fetches the vanity host itself. If the host is down or challenged, the proxy can record a not-found result briefly. Retry, or use `GOPROXY=direct` during bring-up.
- `sum.golang.org` verifies new paths when the proxy first serves them. Old GitHub path checksums remain valid after the transfer.
- `GONOSUMDB` is for bootstrap only. Do not set `GOPRIVATE=go.zerohttp.dev` globally for a public module.
- Never move or re-tag a published version. Proxy zips and sumdb records are immutable, and a retag causes checksum mismatches.
- The old module path continues to work through the GitHub transfer redirect and proxy cache. The new GitHub path does not serve either major as a module after the move: master declares `go.zerohttp.dev/zerohttp/v2`, and v1 tags declare the old path. Consumers must use the vanity path for v2 and the old path for v1.

## 4. Migration runbook

### Phase 0: Decisions and freeze

1. Approve the topology in section 1 and the decisions recorded in section 10.
2. Keep all existing v1 tags immutable. Do not create a v1 maintenance branch.
3. Freeze v1 completely: no new features, backports, or releases after v2 ships.
4. Run the baseline test, race, vet, lint, and vulnerability commands recorded in Appendix A.
5. Announce the v2 import path and the v1 freeze.

### Phase 1: Vanity host

1. Confirm the user-owned DNS and vanity host are in place for every prefix in section 3.2.
2. Validate every prefix with the commands in section 3.4, including a pseudo-version lookup against the rewritten core branch.
3. Do not publish a tag until every prefix resolves.

### Phase 2: Transfer repositories

1. Transfer each repository with GitHub's transfer flow. Verify that old repository URLs and git remotes redirect.
2. Re-check Pages settings, Actions permissions, secrets, Dependabot, branch protection, repository homepage, and release environments after each transfer.
3. Use `master` as the branch-name convention for stable repositories and new repositories. Do not rename branches to `main`. While the v2 migration is active, the core repository may keep `v2` as its default branch; switch it to `master` after the v2 release.
4. Keep the old `alexferl` names unused. Do not create replacement repositories there.
5. Create empty `config` and `docs` repositories under the organization.
6. Confirm the `go.zerohttp.dev` vanity host is available. Its setup is owned by the user.

### Phase 3: Core v2

Work on a `v2` branch in the transferred core repository.

1. Extract `examples/` and `docs/` to temporary branches only if history preservation is required. A nested examples module and a docs repository do not need the core history, but `git subtree split` preserves it cheaply.
2. Add `examples/go.mod` as one module. Remove the nested example module files.
3. Rewrite core module paths. The lookahead protects `zerohttp-contrib` and `zerohttp-example-*` names:

```sh
rg -l 'github\.com/alexferl/zerohttp' --glob '*.go' | \
  xargs perl -pi -e 's#github\.com/alexferl/zerohttp(?=[/"])#go.zerohttp.dev/zerohttp/v2#g'

go mod edit -module=go.zerohttp.dev/zerohttp/v2
go mod tidy
go test ./...
```

4. Update README imports, badges, pkg.go.dev links, and repository links manually. Do not use the generic rewrite for repository URLs.
5. Remove `.github/workflows/docs.yaml`. Update the test workflow so the examples job builds the new examples module and the coverage filter no longer needs to strip example packages.
6. Update `.github/dependabot.yml` to watch `/`, `/examples`, and `/benchmarks`.
7. Update the release workflow with a tag and module-path guard. A v2 tag on a v1 commit, or a v1 tag on the v2 branch or `master`, must fail before creating a release.
8. Tag `v2.0.0-rc.1`, validate, then tag `v2.0.0`.
9. Do not delete old v1 tags.

### Phase 4: Examples module

1. Add `examples/go.mod` with module `go.zerohttp.dev/zerohttp/v2/examples`.
2. Remove the 22 nested `go.mod` and `go.sum` files.
3. Consolidate the direct requirements and upgrade them to the latest compatible versions. The audit verified that all 99 programs build together; the upgraded set was verified with `go build`, `go test`, `go vet`, and `govulncheck`:

```text
github.com/a-h/templ v0.3.1118
github.com/alexedwards/scs/v2 v2.9.0
github.com/andybalholm/brotli v1.3.0
github.com/danielgtaylor/huma/v2 v2.41.0
github.com/flosch/pongo2/v6 v6.1.0
github.com/go-playground/validator/v10 v10.30.6
github.com/golang-jwt/jwt/v5 v5.4.0
github.com/gorilla/websocket v1.5.3
github.com/klauspost/compress v1.20.5
github.com/lestrrat-go/jwx/v3 v3.5.1
github.com/quic-go/quic-go v0.66.0
github.com/quic-go/webtransport-go v0.14.0
github.com/redis/go-redis/v9 v9.24.1
github.com/rs/zerolog v1.35.1
go.opentelemetry.io/otel v1.48.0
go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp v1.48.0
go.opentelemetry.io/otel/exporters/stdout/stdouttrace v1.48.0
go.opentelemetry.io/otel/sdk v1.48.0
go.opentelemetry.io/otel/trace v1.48.0
golang.org/x/crypto v0.61.0
```

4. Add `replace go.zerohttp.dev/zerohttp/v2 => ../` only for local development, or use a `go.work` file. Do not ship a replace that points outside the module.
5. Rewrite core imports to `go.zerohttp.dev/zerohttp/v2`.
6. Add CI that runs `go build ./...` and `go test ./...` in `examples/`.
7. Update docs links and run commands. If the examples module remains in the repository, the commands become `cd examples && go run ./core/hello_world`.
8. Rewrite examples that used the custom logger (`core/logger`, `core/slog`, `core/graceful`, `core/lifecycle`, `middleware/requestlogger`, and `third_party/zerolog`) to use `*slog.Logger`. Rewrite the zerolog example as a `slog.Handler` adapter or drop it.

### Phase 5: Contrib v2

1. Remove `docs/`, `config/`, and `examples/config`. They move to their new repositories.
2. Remove the seven deprecated forwarding shims: `middleware/cache`, `middleware/compress`, `middleware/idempotency`, `middleware/jwtauth`, `middleware/ratelimit`, `middleware/tracer`, and `storage`. Remove only the shim files and their `go.mod` and `go.sum`, not the leaf subdirectories. Also delete the `adapters/huma` and `adapters/zerolog` modules; they are not part of v2.
3. Remove the root doc-only module (`go.mod`, `doc.go`, `go.sum`). The decision is to drop it; the repository keeps a README without a Go module.
4. Consolidate the remaining contrib example modules into one `examples` module in the contrib repository. Drop the Huma and zerolog adapter examples along with their adapters.
5. Rewrite imports. Resolve `zerohttp-contrib/config` to `go.zerohttp.dev/config/v2` first, then the remaining contrib paths, then core:

```sh
rg -l 'github\.com/alexferl/zerohttp-contrib/config' --glob '*.go' | \
  xargs perl -pi -e 's#github\.com/alexferl/zerohttp-contrib/config(?=[/"])#go.zerohttp.dev/config/v2#g'

for old in \
  extensions/autocert extensions/http3 extensions/websocket extensions/webtransport \
  middleware/cache/redis middleware/compress/brotli middleware/compress/zstd \
  middleware/idempotency/redis middleware/jwtauth/jwx \
  middleware/ratelimit/redis middleware/tracer/otel \
  sse/redis storage/redis; do
  rg -l "github\.com/alexferl/zerohttp-contrib/$old" --glob '*.go' | \
    xargs perl -pi -e "s#github\.com/alexferl/zerohttp-contrib/$old(?=[/\"])#go.zerohttp.dev/contrib/$old/v2#g"
done

rg -l 'github\.com/alexferl/zerohttp' --glob '*.go' | \
  xargs perl -pi -e 's#github\.com/alexferl/zerohttp(?=[/"])#go.zerohttp.dev/zerohttp/v2#g'
```

The chosen topology is uniform v2: every contrib library leaf path ends in `/v2` and every leaf tag is `<module-dir>/v2.0.0`. The contrib examples module remains an application-style module and may stay at v1.

6. Update each leaf module directive:

```sh
for m in \
  extensions/autocert extensions/http3 extensions/websocket extensions/webtransport \
  middleware/cache/redis middleware/compress/brotli middleware/compress/zstd \
  middleware/idempotency/redis middleware/jwtauth/jwx \
  middleware/ratelimit/redis middleware/tracer/otel \
  sse/redis storage/redis; do
  (cd "$m" && go mod edit -module="go.zerohttp.dev/contrib/$m/v2")
done
```

7. Align every module on core `go.zerohttp.dev/zerohttp/v2` and Go 1.27.x.
8. Remove the committed `go.work` and `go.work.sum`. CI already deletes them, so keeping them only makes local and CI module graphs diverge. Provide a maintainer workspace setup in the Makefile or docs instead.
9. Update the release workflow's hardcoded module path, its tag patterns (`<module-dir>/v2.0.0`), and its dispatch handling. Tag leaves in batches of at most three per push, because GitHub does not emit push events for larger tag batches.
10. Update Dependabot with recursive globs or an explicit module list, including the nested JWT, Redis, tracer, SSE, and compress leaves, plus `examples/` and `docs/`.
11. Update the README to remove the shims, describe the new module layout, and show vanity install paths.

### Phase 6: Config repository

1. Extract `config/` with history:

```sh
git clone https://github.com/zerohttp-dev/contrib.git zerohttp-config
cd zerohttp-config
git filter-repo --path config/ --path-rename config/:
```

2. Set the module to `go.zerohttp.dev/config/v2`, add a README, LICENSE, CI, and release workflow.
3. Apply the config API cleanup from section 5.9.
4. Move the config example and docs.
5. Tag `v2.0.0`.
6. Update the starter and every showcase app to require `go.zerohttp.dev/config/v2`.
7. Freeze the old module path at its latest v1 tag.

### Phase 7: Docs repository

1. Merge the 76 core Markdown pages and 30 contrib pages into the docs repository, plus the config pages.
2. Set `baseURL = "https://zerohttp.dev/"`, keep the hextra theme, and add a version selector or an archived v1 section.
3. Move the docs workflow to the docs repository and configure the custom domain.
4. Add redirects from the old `alexferl.github.io/zerohttp` and `alexferl.github.io/zerohttp-contrib` URLs. A tiny redirect-only Pages site is acceptable.
5. Delete the docs directories and docs workflows from core and contrib.

### Phase 8: Starter and showcase apps

1. Rewrite core imports to `go.zerohttp.dev/zerohttp/v2`.
2. Rewrite config imports to `go.zerohttp.dev/config/v2`.
3. Rewrite contrib leaf imports to `go.zerohttp.dev/contrib/.../v2`.
4. Update `require` and `replace` directives.
5. Run `go mod tidy`, build, and test.
6. Update repository metadata, README clone URLs, Docker image references, and the fullstack web metadata that points at the old GitHub URLs.

### Phase 9: Consumer migration

Provide and test a migration script in the docs repository. For a consumer module that uses core, contrib, and config, the replacement order matters. Config and core are simple prefix replacements. Contrib leaves need `/v2` added after the module root, so use the explicit leaf mapping rather than a blind suffix append:

```sh
# 1. Config moves to its own v2 path.
grep -rl 'github.com/alexferl/zerohttp-contrib/config' . |
  xargs sed -i '' 's#github.com/alexferl/zerohttp-contrib/config#go.zerohttp.dev/config/v2#g'

# 2. Remaining contrib module paths gain /v2 at the module root.
for old in \
  extensions/autocert extensions/http3 extensions/websocket extensions/webtransport \
  middleware/cache/redis middleware/compress/brotli middleware/compress/zstd \
  middleware/idempotency/redis middleware/jwtauth/jwx \
  middleware/ratelimit/redis middleware/tracer/otel \
  sse/redis storage/redis; do
  grep -rl "github.com/alexferl/zerohttp-contrib/$old" . |
    xargs sed -i '' "s#github.com/alexferl/zerohttp-contrib/$old#go.zerohttp.dev/contrib/$old/v2#g"
done

# 3. Core moves to v2.
grep -rl 'github.com/alexferl/zerohttp' . |
  xargs sed -i '' 's#github.com/alexferl/zerohttp#go.zerohttp.dev/zerohttp/v2#g'
```

Then update `go.mod` requirements and run `go mod tidy`. The migration guide must also list the API changes from section 5 and the frozen v1 option for users who are not ready to move.

### Phase 10: Verification and rollback

Before the final tag:

1. Build and test every module from a clean clone with `GOWORK=off`.
2. Run the consumer smoke test with `GOPROXY=direct` and `GONOSUMDB=go.zerohttp.dev`.
3. Verify the public proxy and sumdb entries.
4. Verify the old module path still resolves at the latest existing v1 tag.
5. Verify every vanity prefix with `go list -m`.
6. Keep old v1 tags and the old docs redirect in place. No v1 branch is needed.

Rollback is tag removal only before the proxy caches a version. After publication, a version is immutable. Test release candidates thoroughly, and do not move or retag a published version.

### 4.11 CI, release, and organization settings

CI and release:

- Pin `gotestsum` and `govulncheck` versions everywhere. The Makefiles and some workflows use `@latest`, while release workflows pin versions.
- Replace `@latest` tool invocations in `Makefile` and CI with pinned versions.
- Add a module-path guard to the core and contrib release workflows.
- Add a CI check that every tag maps to a module directory and a matching `module` directive, including any optional `/v2` suffix.
- Add a CI job that runs `go mod tidy -diff` on every module and fails on drift.
- Add a CI check that core has no non-standard-library dependencies in its module graph.
- Add a job that builds the examples module against proxy-resolved versions, not only local replaces.
- Run `go test -race` on Linux for every module. macOS coverage is optional and currently wasted.

Organization:

- Require 2FA for all members.
- Enable secret scanning, Dependabot alerts, CodeQL default setup, and branch protection with signed commits.
- Add `SECURITY.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, issue and pull request templates, and a `CHANGELOG.md`.
- Decide whether the copyright holder in LICENSE files becomes `zerohttp-dev` or stays personal.
- Drop Coveralls projects and coverage badges. Coverage history will not be preserved.

## 5. v2 API and behavior changes

This section turns the audit into concrete changes. The report IDs in brackets refer to the full catalog in Appendix B. Changes marked REQUIRED are either security fixes, migration requirements, or fixes for behavior the documentation already promises. Changes marked OPTIONAL are worthwhile cleanups that can be deferred if the release window tightens.

### 5.1 Construction, configuration, and defaults

Problems verified in the audit:

- `New(cfg ...Config)` merges only `cfg[0]` and silently ignores any additional config. Any explicit config also overwrites default-true plain booleans through reflection merge. `New(Config{Addr: "..."})` produces `TLS.RedirectHTTP == false`, so the documented automatic HTTP-to-HTTPS redirect is disabled. `RequestLogger.LogErrors` is reset the same way. [C-01, C-02]
- The reflection merge cannot express "unset" consistently. Strings and numbers use zero as unset, booleans are always copied, and slices replace only when non-empty. Empty non-nil slices and maps cannot clear non-empty defaults, so `hmacauth.RequiredHeaders`, `csrf.ExcludedMethods`, `cors.AllowedOrigins`, `nocache.Headers`, and digest skip lists cannot be turned off. [C-03, CC-3]
- `DefaultConfig` is a mutable package variable. Its pointers and slices are shared with every server and every `Config()` result. Mutating a returned config can change the global default for future servers. [C-05, CC-4]
- User-provided slices and pointer targets are retained by reference. Post-`New` mutation changes live server behavior and can race with requests. [C-06]
- `Config.Addr` is ignored when `Config.Server` is set. The documented `DefaultHTTPServer()` customization example leaves `Addr` empty, which `net/http` interprets as port 80 on all interfaces. `TLS.Addr` has the same problem. [C-07, C-08]
- There is no way to disable the plain HTTP server through config. `Server: nil` means "create the default server", not "disable". [C-10]
- `Config.Validator` and `Server.SetValidator` are stored but never used by `BindAndValidate` or `openapi.Handler`. The built-in validator does not even satisfy the public `Validator` interface because `Register` uses a named `validator.ValidationFunc` type. [C-14, V-02]
- The `DefaultMiddlewares` function and the `Config.DefaultMiddlewares` field have different meanings, and `TLSConfig` comments claim options are ignored in cases where they are applied. [C-11, C-12]
- `Tracer` is documented as defaulting to `tracer.DefaultConfig`, but `DefaultConfig` leaves it zero. [C-16]
- The custom `log.Logger` interface forces adapters to implement `Panic`, `Fatal`, `WithFields`, and `WithContext`, carries mutable level and color state, and depends on process-global setters. `log/slog` already provides structured attributes, levels, handlers, and context-aware methods. [L1, L2, L3, L8, L9]

Recommended v2 shape:

```go
func New(cfg ...Config) *Server // zero or one config; more than one is rejected

type Config struct {
    HTTP      HTTPConfig   // Enabled, Addr, Server escape hatch
    TLS       TLSConfig    // Enabled, Addr, CertFile, KeyFile, AutoTLS, RedirectHTTP *bool
    Metrics   metrics.Config
    Lifecycle LifecycleConfig
    Logger    *slog.Logger  // nil uses slog.Default()
    Validator Validator     // actually wired into binding and validation
    Binder    Binder        // optional; nil uses the package default
    Renderer  Renderer      // optional; nil uses the package default
    ErrorHandler func(http.ResponseWriter, *http.Request, error) // optional
    Extensions ExtensionsConfig
}
```

Required actions:

1. Keep `New(cfg ...Config)` so `New()` needs no `nil` argument, but accept at most one config and reject additional configs with a clear panic. Do not silently drop arguments. The same zero-or-one convention applies to middleware constructors.
2. Replace `DefaultConfig` variables with `DefaultConfig()` functions returning fresh deep copies. Remove reflection merging in favor of per-package `withDefaults()` functions that clone slices, maps, and pointer targets.
3. Use `*bool` (or an explicit `Optional[bool]`) for every field whose default is true. At minimum this affects `TLS.RedirectHTTP` and `requestlogger.LogErrors`. Use pointers for numeric fields where zero is meaningful and distinct from "unset".
4. Apply `Config.Addr` and `TLS.Addr` when the user-provided `http.Server` has an empty address, or reject the ambiguous combination with a validation error. Add `HTTP.Enabled` and `TLS.Enabled` so servers can be disabled explicitly.
5. Add `Config.Validate() error` and consider `New(cfg ...Config) (*Server, error)`. Validate address combinations, certificate pairs, metrics addresses, TLS options, and middleware configuration at construction instead of panicking or failing at `Start`.
6. Wire `Config.Validator`, `Config.Binder`, and `Config.Renderer` through request context, as described in section 5.5. Remove `SetValidator` unless it can update the live data plane safely.
7. Remove `Config()` and `SetConfig()` from the `Router` interface. The router should own routing options only; the server should own construction config. If runtime reconfiguration is a v2 feature, implement an explicit atomic handler swap with a documented list of live-reloadable fields.
8. Deep-copy the resolved config into the server and document that the caller's `Config` is read-only after `New`.
9. Rename the built-in middleware function and config field to make the distinction explicit, for example `BuiltinMiddlewares()` and `ExtraMiddlewares`.
10. Use `*slog.Logger` as the only logging type. `Config.Logger` is `*slog.Logger`; nil uses `slog.Default()`. Remove the custom `Logger` interface, `Field`, `F`, `E`, `P`, `LogLevel`, `DefaultLogger`, `SlogLogger`, `SetLogger`, `SetLevel`, `SetColorize`, and the global logger. Keep a thin `log` helper package with `NewDefaultLogger() *slog.Logger`, `FromContext`, `WithLogger`, and `StdLogger`. Pass the logger through `Config` and request context, and use `InfoContext` or `LogAttrs` at call sites.

### 5.2 Server lifecycle, listeners, and shutdown

Verified problems:

- `Start` ignores `Config.Listener` and `TLSConfig.Listener` because it calls `http.Server.ListenAndServe` and `ListenAndServeTLS` with new listeners. `ListenerAddr` then reports a listener that is not serving. The lifecycle tests set `server.listener` directly and ignore the bind error, so they mask the defect. [S-01, S-02]
- `Shutdown` cancels the base request context before draining. In-flight handlers observe `context.Canceled` even though the documentation promises not to interrupt active connections. [S-05]
- `Shutdown` returns immediately if a pre-shutdown hook sees an already-canceled context, before shutting down any server. The server keeps accepting requests. [S-04]
- Startup hooks run after listeners are open, contrary to `LifecycleConfig` and `StartupHook` docs, and `RegisterStartupHook` says the opposite. `ListenAndServe` and the other serve entry points do not run hooks at all. [S-03, S-12]
- A fatal server error in `Start` returns immediately while the other servers keep running. A bind failure on HTTP can leave TLS and metrics serving. [S-06]
- `StartAutoTLS` creates an untracked `http.Server` for ACME HTTP with no timeouts or error log. `Shutdown` and `Close` never stop it. It also returns `http.ErrServerClosed` on graceful shutdown, bypasses hooks and metrics, and ignores `TLS.RedirectHTTP`. [S-07, S-08, S-09]
- HTTP/3 and WebTransport start in untracked goroutines. Their errors are only logged, they are not in the wait group or error channel, and startup failures are invisible. [S-11, X-13]
- `ListenAndServeHTTP3` holds `s.mu.RLock` across the blocking serve call. `Close` takes the write lock and deadlocks while HTTP/3 runs. [H-01]
- Shutdown during startup hooks is misclassified as a hook failure and runs shutdown hooks twice. [S-10]
- `Shutdown` is not idempotent, and restart is implicitly unsupported but not documented. [S-16, S-15]

Recommended v2 shape:

```go
func (s *Server) Run(ctx context.Context) error      // hooks, all listeners, graceful on ctx cancel
func (s *Server) Serve(ln net.Listener) error       // adopt a caller listener
func (s *Server) Shutdown(ctx context.Context) error // idempotent, always stops listeners
func (s *Server) Close() error                       // idempotent, force
func (s *Server) Addr() (net.Addr, bool)
func (s *Server) TLSAddr() (net.Addr, bool)
func (s *Server) MetricsAddr() (net.Addr, bool)
```

Required actions:

1. Create or adopt listeners once, store them under the mutex, and pass them to `http.Server.Serve`. Never return a configured address as if it were the actual bound address. Ephemeral ports must be discoverable.
2. Run pre-startup and startup hooks synchronously before any listener serves traffic. Run post-startup hooks after listeners are active. If concurrent startup is desired, rename the hooks and document the contract. Remove the nonexistent "timeout" claim from the hook docs.
3. Keep request contexts alive during the drain. Cancel the base context only after server shutdown completes, or add an explicit `CancelRequestsOnShutdown` option.
4. Always run the server shutdown path even when a hook context is canceled. Treat cancellation during pre-shutdown hooks as a reason to skip remaining hooks and force-close, not as an early return.
5. Make `Shutdown` idempotent with a state machine or `sync.Once`. Detect intentional shutdown during startup hooks and do not report it as a startup failure or run hooks twice.
6. On the first fatal server error, shut down all servers, wait for them, and return a joined error. Do not leave orphan listeners.
7. Track HTTP/3 and WebTransport in the wait group and error channel. Treat configured QUIC servers as first-class startup participants.
8. Build the AutoTLS HTTP server from the configured server defaults, store it, set `BaseContext`, include it in shutdown, and filter `http.ErrServerClosed` consistently.
9. Release the server lock before blocking serve calls. Add a regression test that calls `Close` while an HTTP/3 serve is blocked.
10. Remove the entry point sprawl: keep `Run`, `Serve`, `Shutdown`, and `Close`, and make `ListenAndServe*` thin compatibility aliases only if needed.

### 5.3 Routing, introspection, and static files

Verified problems:

- The hand-rolled matcher does not implement `ServeMux` semantics. Trailing-slash subtree routes return 404 instead of 405 for other methods, and `{$}` is treated as a parameter. `RoutePattern` misses wildcard routes when the exact path has a different method. [R-01, R-02, R-03]
- Metrics fall back to the raw path for 404s, implicit HEAD, auto-OPTIONS, subtree routes, and `{$}` patterns. Random URLs create unbounded Prometheus series. [R-04]
- `Group` calls to `NotFound` and `MethodNotAllowed` are silently ignored because the parent router owns the catch-all. [R-06]
- `Use` after route registration applies only to routes registered later and to the catch-all. [R-07]
- `ServeMux()` exposes the raw mux and bypasses route tracking and introspection. [R-08]
- The `Router` interface has 26 methods, mixing routing, introspection, static serving, error handlers, logging, and config. `Server` embeds it as an exported field, which allows users to replace the router after `New` and split the server's handler from its introspection state. [A-03, A-04]
- Static serving has verified behavior defects: `Static`/`StaticDir` cannot serve a root `index.html` with `fallback=false`, never serve nested directory indexes, and with `fallback=true` serve the root shell for nested directories. `Files`/`FilesDir` ignore the custom NotFound handler and expose directory listings. `os.DirFS` follows symlinks outside the served root. The `".."` substring check rejects legitimate filenames. [F-01 to F-06]
- Every static request stats or opens the file twice and copies the whole `Config` under a lock to read the cache policy. [F-06]

Recommended actions:

1. Stop reimplementing ServeMux matching. Use `http.Request.Pattern` (populated by `ServeMux` when a route matches) as the source of truth for metrics and introspection. For 404/405 detection, maintain a registry that mirrors ServeMux semantics, or use a second pattern-only mux. Add tests copied from `net/http` for trailing-slash subtrees, wildcards, and `{$}`.
2. In the catch-all, set `r.Pattern` to the resolved pattern before writing 405 or auto-OPTIONS responses. For unmatched requests, use a constant label such as `unmatched` rather than the raw path.
3. Treat HEAD as GET and OPTIONS as the resolved route when computing metrics labels.
4. Make `RoutePattern` request-based as the primary API: `RoutePattern(r *http.Request) (string, bool)`. Keep a `(method, path)` approximation only if documented.
5. Fix or explicitly reject group-level `NotFound`/`MethodNotAllowed`. Either route them per group or make them panic with a clear message when used on a group router.
6. Decide `Use` semantics and document them. If possible, apply router middleware to all routes registered before and after the call by rebuilding handlers at finalize.
7. Split the `Router` interface into small interfaces: registration, introspection, static serving, and error handlers. Unexport the embedded router field on `Server` and expose `Router()` only if needed.
8. Add `Handle(method, pattern, handler, middleware...)` and `TRACE`. Consider `Group(prefix string, fn func(Router))` and a `Route` object. These are additive.
9. Fix static serving:
   - For an empty name or `"."`, serve `index.html`.
   - For a directory, serve `<dir>/index.html` when present, preserving redirect semantics.
   - Apply API prefixes and SPA fallback only after the index checks fail.
   - Disable directory listings by default, with an explicit opt-in.
   - Route missing files through the router's NotFound handler.
   - Accept `fs.FS` rather than only `embed.FS`, and replace positional booleans and variadic prefixes with an options struct.
   - Remove the `".."` substring check, or make it segment-aware.
   - Document the `os.DirFS` symlink behavior and use `os.Root` where available for disk-backed serving.
   - Snapshot the cache policy rather than copying the full `Config` per request.

### 5.4 Handler errors, HEAD handling, and committed responses

Verified problems:

- HEAD responses buffer the entire body in `headResponseWriter`. Large dynamic responses are generated and retained in memory, and concurrent HEAD requests can exhaust memory. [E-02]
- A panic during a HEAD request commits status 200 before the recover middleware can write 500. [E-01]
- HEAD bypasses body-aware middleware such as ETag and compression because the HEAD wrapper sits inside them. ETags disappear on HEAD responses. [E-03]
- `handleHandlerError` can write a second response after a handler already wrote a partial response. [E-05]
- Handler errors are logged through the process-global logger, which the last-created server overwrites. [E-06]
- The error renderer is hardcoded and ignores `Renderer`, content negotiation, and any configured error handler. [E-09]

Recommended actions:

1. Remove the HEAD body buffer. Let `net/http` discard HEAD body writes as it already does. If a Content-Length synthesis feature is required, cap the buffer (for example 64 KiB) and omit Content-Length above the cap.
2. Remove the unconditional deferred header commit. On a panic, re-panic without writing so the recover middleware can produce a proper 500.
3. Track whether the response has been committed before `handleHandlerError` writes a problem detail. Use a response-writer wrapper in the router or server chain and keep optional interfaces intact.
4. Add `Config.ErrorHandler` and use it for handler errors. Default to the existing Problem Detail mapping. Let the handler decide JSON versus text using the request.
5. Inject the `*slog.Logger` into request context and use `log.FromContext(r.Context())` in error handling and middleware. Remove the global logger setters from the public API entirely.
6. Document the post-upgrade contract for hijacked connections and WebSockets: return nil after a successful upgrade, never a renderable error.

### 5.5 Binding, validation, rendering, and Problem Details

The data-plane audit is the largest area in the review. The high-impact findings and the recommended shape follow.

Binding:

- The JSON trailing-data check rejects valid JSON with more than about 64 bytes of trailing whitespace through the `Len()` heuristic, and it can miss trailing data beyond the decoder window on non-`Len` readers. [B-01]
- Sized integers and floats are parsed at 64-bit width and silently truncated or overflowed when stored. `int8` 300 becomes 44, `float32` 1e40 becomes `+Inf`. [B-02]
- `BindAndValidate` returns 400 for an empty body with a JSON content type, including normal bodyless DELETE and GET requests. The typed OpenAPI handler treats the same input as an empty body. [B-03]
- Content-Type dispatch is exact and case-sensitive after stripping parameters. Vendor `+json` types and uppercase types fall through to JSON for unsafe methods; unknown media types should be 415. [B-04]
- Named types fail `ParamAs` and `QueryParamAs` because the switch is on predeclared types, even though the constraint accepts `~int` and similar. [B-05]
- Form and query binding silently ignore unknown keys while JSON rejects them. [B-06]
- Multipart binding opens every file eagerly, leaks handles on later failures, has no `Close`, and leaves closed handles visible after `ReadAll`. `ReadAll` silently truncates to the declared size. [B-12, B-13]
- Embedded struct analysis differs from `encoding/json`, and an embedding depth limit of four rejects valid structs. [B-11, B-14]
- `Binder` and `PathBinder` are split, and `BindPath` silently falls back to an unexported implementation. [B-15]
- `recordingReader` copies the entire body. [B-17]
- `DefaultMultipartMaxMemory` is a mutable global. [B-18]

Recommended v2 data-plane shape:

```go
type DataPlane struct {
    Binder    Binder
    Renderer  Renderer
    Validator Validator
    Params    ParamExtractor
    Query     QueryExtractor
    Limits    LimitConfig // JSON body, form body, multipart memory, file count
}

func (s *Server) DataPlane() *DataPlane

type Binder interface {
    JSON(io.Reader, any, ...BindOption) error
    Form(*http.Request, any, ...BindOption) error
    Multipart(*http.Request, any, ...BindOption) error
    Query(*http.Request, any, ...BindOption) error
    Path(*http.Request, any, ...BindOption) error
}
```

Required actions:

1. Rewrite JSON strictness without the `Len()` heuristic. Use `json.Decoder.Buffered()` or a bounded tail buffer, and treat trailing whitespace as valid. Add fuzz tests for trailing whitespace and trailing data.
2. Parse with the destination field's bit width (`field.Type().Bits()`), reject overflows, and verify float results are finite.
3. Skip body binding when `ContentLength == 0` or `Body == http.NoBody`. For methods without a body, bind query parameters. Make empty-body rejection an explicit option if needed.
4. Parse media types with `mime.ParseMediaType`. Accept vendor `+json`, compare case-insensitively, return 415 for unknown types, and document the dispatch table.
5. Switch on `reflect.TypeFor[T]().Kind()` in parameter extraction and convert back to the named type. Add table tests for named types.
6. Add `BindOption` for unknown-field policy, strict form/query keys, multipart memory, file count, and body limits. Keep the default strict JSON behavior; make the asymmetry with form/query explicit.
7. Make `Binder` include `Path`. Remove the silent `PathBinder` fallback.
8. Make multipart files lazy. Store the `*multipart.FileHeader`, open on `Open`, add `Close`, and add a request-scoped cleanup helper. Close all previously opened files if binding fails. Add a file-count limit and document total-size limits.
9. Fix `ReadAll` to read `Size+1` bytes and return an error on overflow, and set the handle to nil after closing.
10. Replace `recordingReader` with a tail buffer or `Decoder.Buffered()`.
11. Move multipart memory and other limits into `Config` or `BindOption`. Remove the mutable package global.

Validation:

- `validate:"unique"` panics on unhashable element types such as slices of structs containing slices or `[]any`. [VA-01]
- Unexported embedded structs are skipped entirely, pointer embeds are mishandled, and custom `Validate() error` is skipped for non-addressable values. [VA-02, VA-03, VA-04]
- There is no cycle or depth guard during recursive validation. [VA-05]
- Error field naming has no canonical form, and validator and binder use different default field names. [VA-07, VA-09]
- Custom registration can silently replace built-ins. [V-09]
- Format validators disagree with their documentation (`hostname`, `uri`, `len`). [V-10]
- `Validate.Struct(nil)` returns a client-shaped validation error. [V-11]
- Validation error bodies have three different shapes across the router, `NewValidationProblemDetail`, and the docs. [V-12]

Required actions:

1. Use a hashable representation or a reflect-based equality fallback for `unique`; never panic on a user type.
2. Promote unexported embedded struct discovery to match `encoding/json`, and handle pointer embeds and addressability consistently.
3. Add a visited-type set and a configurable depth limit for recursive validation.
4. Define one public field-error shape and use it in the router, `NewValidationProblemDetail`, and the validator conversion. Recommend:

```go
type FieldError struct {
    Pointer string `json:"pointer,omitempty"`
    Field   string `json:"field,omitempty"`
    Detail  string `json:"detail"`
}
```

5. Normalize field names once, using JSON tags when present and a documented fallback otherwise.
6. Reject nil and non-map claims in the JWT middleware and treat `Validate.Struct(nil)` as an error, not as a validation failure shape sent to the client.
7. Reject attempts to register a custom validator over a built-in name unless an explicit override option is set.
8. Reconcile `hostname`, `uri`, and `len` documentation with behavior.

Rendering and Problem Details:

- Invalid status codes panic in every renderer, including `ProblemDetail.Render` with status 0. `Render.JSON` with 204 writes headers and then returns an error that triggers a second 500 attempt. [V-05]
- Problem Detail extension keys can override `type`, `title`, `status`, `detail`, and `instance` in JSON because extensions are copied last. [V-06]
- `AcceptsJSON` ignores `application/*` and is case-sensitive. [V-07]
- There are two independent Accept header parsers in the codebase. [V-08]
- `RenderAndValidate` rejects nil, scalars, maps, and slices of non-structs. [V-04]
- The renderer interface is a ten-method monolith with naming inconsistencies. [V-14]

Required actions:

1. Validate status codes in one place before writing. Suppress bodies for 1xx, 204, 205, and 304, or return a clear error before writing headers. Buffer Problem Detail JSON before `WriteHeader` so an encoding error cannot produce a malformed body with a success status.
2. Reserve the RFC 9457 standard member names. Ignore, prefix, or error on extension keys that collide. Add a test.
3. Use one Accept parser, ideally based on `mime.ParseMediaType`, and support `application/*` and case-insensitive matching.
4. Make `RenderAndValidate` validate structs and slices of structs, and skip validation for nil, scalars, maps, and other JSON values, or return a documented error before writing.
5. Reduce the `Renderer` interface into a small base plus capability interfaces (`JSONRenderer`, `ProblemRenderer`, and similar), or keep the concrete default and document the interface as advanced.
6. Move `ProblemDetail` from the `internal/problem` alias into a public `problem` package, and keep root aliases for convenience. Do the same for validation errors and `FileHeader`.

OpenAPI, versioning, pagination, and storage:

- A user response type named `ProblemDetail` is silently overwritten by the framework component, corrupting the success response schema. [O-01]
- Types implementing `json.Marshaler` are documented as objects, and nullability does not match Go JSON encoding for nil slices, maps, and pointers. [O-02, O-03]
- Typed handlers bind query parameters into every exported field by default while the generated spec lists zero parameters, and the spec marks the body required even when the runtime accepts no body. This is a hidden input channel for security-sensitive fields. [O-04]
- Security requirements can reference undeclared schemes. [O-05]
- Wrapping a typed handler hides it from `Collect`. [O-06]
- Pointer request types are only partially supported, and endpoint status handling is unvalidated and inconsistent. [O-07, O-08]
- Component names are unstable across packages and registration order. [O-09]
- The hexcolor schema disagrees with the validator. [O-10]
- `Document.Handler` re-marshals the document on every request. [O-12]
- Versioning mutates the shared `*url.URL`, so outer middleware see the versioned path. [VR-01]
- Accept quality edge cases select the wrong outcome; `q=0` refusals fall back to 200 instead of 406. [VR-02]
- `group.Static` and `group.StaticDir` panic at runtime. [VR-03]
- Version names are under-validated. [VR-04]
- Vendor media type rewriting drops parameters. [VR-05]
- Pagination `LimitSkip` returns the raw per-page value while `Offset` applies defaults, so an un-defaulted request returns limit 0. Headers and Link generation use non-defaulted values and can panic on a nil URL. [P-01, P-02]
- Exported pagination defaults are mutable globals read on every request. [P-03]
- `storage.Locker.Unlock` has no ownership token. [S-01] The storage contract omits concurrency, copying, and lifecycle rules, and has one trivial test. [S-02, S-03]

Required actions:

1. Reserve framework OpenAPI component names or qualify collisions. `AddComponent` should return an error on collision unless replacement is explicit.
2. Model `json.Marshaler`, nil slices and maps, and required pointer fields from the actual JSON encoding rules.
3. In typed handlers, bind query only for fields explicitly tagged `query`, or make default query binding opt-in. Include the fields that are actually bound in the specification, including defaults. Model body optionality.
4. Reject or warn on security requirements that reference undeclared schemes.
5. Deep-copy the URL before rewriting in versioning, and document `OriginalPath` for outer middleware.
6. Honor `q=0` refusals, clamp or reject out-of-range quality values, and add table and fuzz tests.
7. Validate version names at configuration time.
8. Apply pagination defaults inside `LimitSkip`, `Headers`, and `WriteHeaders`, and guard a nil URL.
9. Move pagination defaults into a config object or functions, and do not read mutable globals per request.
10. Add a lock handle/token to `storage.Locker`. `Lock` should return an opaque token and `Unlock` should require it, with compare-and-delete semantics. Update every adapter.
11. Add a storage conformance suite covering Get/Set/Delete, TTL, concurrent locks, ownership, and copying semantics.

### 5.6 Middleware contract

The audit found these cross-cutting issues:

- Constructors are inconsistent: `New(cfg ...Config)`, `New(logger, cfg ...Config)`, `New(tracer, cfg ...Config)`, `New(cfg Config) (middleware, cleanup)`, and `New(app, cfg ...Config)`.
- Defaults use mutable package variables and reflection merge. Defaults with true booleans and non-empty slices cannot be represented consistently.
- Storage adapter constructors differ: cache returns a store, idempotency returns `(Store, error)`, jwtauth has its own.
- Context keys are exported `any` values, which allows collisions, non-comparable keys, and request-path panics. [CC-10]
- Authentication and security middleware run path filters on the decoded path while the router matches the escaped path. [CC-1]
- Response-writer wrappers are duplicated and drop optional interfaces such as `http.Hijacker`, `io.ReaderFrom`, and `http.Pusher`.
- Logger access is inconsistent: some middleware take a logger, some use the global logger, and some do both. The custom `log.Logger` interface also forces adapters to implement methods that `log/slog` already provides.
- Configuration failure modes are inconsistent: some constructors panic, some return errors, and some fail later with a 401.
- Challenge headers and error handler shapes differ across auth packages. [CC-6, CC-7]

Recommended actions:

1. Standardize on `New(cfg ...Config) Middleware` across every package. Zero configs means defaults, one config is applied, and more than one is rejected with a clear panic. Put `*slog.Logger`, tracer, and other dependencies in `Config`. Do not require `New(nil)`. Reserve panics for that programmer error; validate configuration values explicitly instead of panicking on them.
2. Apply defaults through `withDefaults()` and return fresh copies. Never rely on reflection merge.
3. Replace mutable `DefaultConfig` variables and exported default slices/maps with functions that return copies. At minimum clone slices and maps inside constructors.
4. Unify storage adapters on `(Store, error)` returns and a shared capability model in `storage`.
5. Use unexported context key types with exported `GetX(r *http.Request)` functions. Remove exported key variables where possible.
6. Make path filtering use the escaped path (`r.URL.EscapedPath()`), and never use `OriginalPath` for authorization decisions. Provide one shared filter helper.
7. Centralize response-writer wrappers with optional-interface preservation. Add tests for Flusher, Hijacker, ReaderFrom, Pusher, and Unwrap.
8. Use `*slog.Logger` directly. Put it in `Config` as `Logger *slog.Logger`, inject it into the request context when a request starts, and use `logger.With(...)` plus `InfoContext` or `LogAttrs` in middleware. Remove `log.GetGlobalLogger` and every logger setter.
9. Define one error-handler signature and one challenge-header policy across authentication packages.

### 5.7 Authentication, authorization, and security middleware

Critical cross-cutting finding:

- Every middleware that uses `mwutil.OriginalPath` decides exclusions on the decoded path while `ServeMux` routes the escaped path. `/public%2Fsecret` matches an excluded `/public/` prefix but reaches a protected wildcard route such as `/{name}`. The audit reproduced an unauthenticated 200 through `apikeyauth` with the real router. The same shape affects basic, JWT, HMAC, CSRF, mTLS, security headers, host, CORS, digest, tracer, and cache exclusions. [CC-1]

Required actions:

1. Use `r.URL.EscapedPath()` for all security path filters, or reject encoded slashes on protected routes. Prefer authorization against the matched route pattern after routing.
2. Rename `OriginalPath` to make clear it is for logging and canonicalization, not security.

HMAC signing:

- Required headers are checked for presence but not bound to the signature. A required tenant header can be changed after signing. [H-1]
- The canonical path is decoded and re-escaped, so a signature for `/files/report` also validates for `/files%2Freport`, which the router dispatches differently. [CC-2]
- Presigned URLs with a `Content-Type` never validate because the advertised signed-header list omits the content type. [H-3]
- `SetHeadersToSign` is ignored by `GenerateSignature` and `PresignURL`. [H-4]
- The credential timestamp and access key ID are not bound to the canonical string. A request whose signed headers omit `x-timestamp` can have its timestamp rewritten and be replayed. [H-5, H-8]
- Algorithm configuration silently falls back to SHA-256 on unknown values. [H-6]
- `CredentialStore` has no context or error return, so backend failures look like bad signatures. [H-7]
- Body hashing reads up to 10 MB before authentication. [H-9]

JWT:

- The built-in HS256 store accepts tokens without `exp`, which are immortal and unrevocable. Logout reports success while the token remains valid. [J-1]
- `GenerateAccessToken` and `GenerateRefreshToken` silently fail to add `exp` and `jti` for named map types and nil claims. [J-2]
- A store returning `(nil, nil)` authenticates the request. [J-3]
- Claims maps are aliased between the store, revocation checks, callbacks, and the request context. [J-4]
- `RefreshTokenHandler` drops scopes, roles, tenant, audience, issuer, and other application claims, keeping only `sub` and `jti`. [J-6]
- Token responses lack `Cache-Control: no-store` and `Pragma: no-cache`. [J-7]
- The `Store` interface includes capabilities that validation-only integrations cannot provide; the existing TODO to split it is correct. [J-1 through J-9, section 5.4 of the auth report]

CSRF:

- Tokens are not bound to an authenticated session, so a cookie-injection scenario can fixate a valid token. [C-1]
- `form:` token lookup also accepts the token from the query string. [C-2]
- The documented 32-byte HMAC key minimum is not enforced. [C-3]
- Form and multipart parsing happen before validation with large limits. [C-4]
- Rotating the token on every mutation breaks concurrent tabs. [C-6]

mTLS, signed URLs, digest, CORS, security headers, host, real IP, request IDs, tracing:

- CRL signatures and issuers are not verified. CRL reload does file I/O under the request mutex. [M-1, M-2]
- The signed URL payload does not include the URL scheme. Secret byte slices are aliased. [S-1, S-2]
- Digest finalization does not exclude hijacked connections and buffers large responses. [D-1, D-2]
- CORS omits `Vary: Origin` when `AllowOriginFunc` is used with the default wildcard, and preflight responses omit `Vary` for request method and headers. `AllowCredentials` with wildcard origins is accepted and echoes any origin. Wildcard methods and headers are not supported. [O-1 to O-5]
- HSTS gating trusts client-supplied `X-Forwarded-Proto`. Enabling HSTS silently enables `includeSubDomains`. The default CSP lacks `base-uri`. X-Frame-Options and `frame-ancestors` disagree. [SH-1 to SH-5]
- `host` silently ignores `StrictPort` when `AllowedHosts` is empty, and the documented wildcard example does not work. [HO-1, HO-2]
- `realip` reads the `Forwarded` header leftmost-first, so an appending trusted proxy can be spoofed. `X-Real-IP` and `X-Forwarded` are trusted wholesale from a trusted peer. [R-1, R-2]
- `requestid` trusts, reflects, and does not bound client-supplied IDs. [Q-1]
- The tracer ignores `Config.TracerField` in `tracer.New`, uses raw paths for default span names, and trusts the incoming sampled flag. [T-1, T-2, T-4]

Recommended actions:

1. Fix the encoded-slash filter bypass first.
2. Bind required HMAC headers, access key ID, and credential timestamp into the signature. Use `EscapedPath()` in both signer and verifier. Make presigned URLs emit the exact signed-header list. Validate algorithm names at construction. Change `CredentialStore` to return `(secret, error)` with a context.
3. Require `exp` for JWT authentication by default, reject nil claims, deep-copy claims, preserve custom claims on refresh through a `RefreshClaims` hook, and split the store into `Validator`, `Generator`, and optional revocation interfaces.
4. Bind CSRF tokens to a session or add mandatory Origin and `Sec-Fetch-Site` checks. Use `PostFormValue` for form lookup, enforce the key length, and add `__Host-` cookie defaults.
5. Verify CRL signatures against a configured CA pool and make insecure skipping explicit.
6. Include the scheme in signed URL payloads and copy secret bytes.
7. Fix CORS `Vary`, reject wildcard plus credentials, and support wildcard methods and headers where the specification allows.
8. Make forwarded-proto trust configurable from the same trusted-proxy model used by `realip`. Add `base-uri` and `object-src` to CSP defaults, align XFO and `frame-ancestors`, and make `includeSubDomains` opt-in.
9. Validate and normalize host, origin, and request ID configuration at construction. Bound client-supplied IDs.
10. Define a trace parent representation that adapters must honor, and return a no-op span instead of nil.

### 5.8 Support packages and extensions

This section summarizes the support-package audit. The full catalog is Appendix B.5.

pprof:

- Disabled heap, goroutine, threadcreate, block, and mutex profiles remain reachable through `stdpprof.Index`. `allocs` is reachable even though it is never registered. [P1]
- A `Prefix` ending in `/` panics at registration. [P2]
- A crypto/rand failure falls back to a known hardcoded password. [P3]
- Password comparison is not constant time. [P4]
- A partial `AuthConfig{Username}` creates an account with an empty password. [P5]
- The localhost allowlist is ineffective behind a same-host reverse proxy. [P6]

Metrics:

- Duplicate metric names across counters, gauges, and histograms produce invalid Prometheus exposition. [M1]
- Cardinality eviction orphans live handles and corrupts in-flight gauges. [M2]
- Custom-label initialization races on first concurrent requests. [M4]
- `Counter.Add` truncates fractions and ignores negatives. Gauge values are truncated, not rounded, despite the documentation. [M5, M6]
- Histograms mishandle negative and NaN observations. [M7]
- The registry cannot carry HELP text or detect label mismatches. [M8]
- Server and middleware settings are mixed in one config. [M10]

SSE:

- `Provider` returns `Connection`, but `Hub` and `Broadcaster` require the concrete `*SSE`. [S1]
- `WithReplay` commits a 200 response before validating the replayer or `Last-Event-ID`. [S2]
- A hub-initiated close does not unblock the documented handler waiting on `r.Context().Done()`. [S3]
- Replay is not atomic with registration, and TTL is enforced only on the store. [S4, S5]
- Broadcasts are synchronous and can block. [S9]

Tracing and logging:

- Incoming W3C trace context is not used as the parent span; the shipped OTel adapter starts a new root trace. [T1]
- `SpanFromContext` returns nil and the docs dereference it. [T2]
- The default logger's `SetLevel` and `SetColorize` race with logging. [L1] The custom logger is removed in v2; `slog.Handler` owns level and formatting.
- `SetGlobalLogger(nil)` makes the global logger nil and panics on first use. [L2] The global logger is removed.
- The global logger is process-wide and last-server-wins. [L3] Each server gets its own `*slog.Logger` through `Config` and request context.

Adopting `*slog.Logger` removes the custom logger findings L1 to L11. The request-logger middleware findings are separate.

zhtest:

- `Assert` without a `testing.T` silently swallows every failure. [Z1]
- Assertions lack `t.Helper`, so failures point into `zhtest`. [Z2]
- JSON equality treats `1` and `"1"` as equal, and numeric equality loses int64 precision above 2^53. [Z3, Z4]
- `AssertWithin` accepts non-numeric inputs, and `AssertGreater` wraps uint64. [Z5, Z6]
- HTTP fixtures record Authorization and Cookie headers without redaction. [Z9]

Extensions:

- `extensions/autocert.Manager` requires `Hostnames()`, so `x/crypto/acme/autocert.Manager` does not satisfy it. [X1]
- WebSocket constants are typed `MessageType` and `CloseCode` while methods take `int`, so documented calls do not compile. [X7]
- `ServerWithTLSConfig` is duplicated and quic-go does not implement it. [X4]
- QUIC interfaces require certificate file paths, which blocks secret-manager certificate loading. [X6]
- WebTransport has no graceful shutdown interface and can share an HTTP/3 server unsafely. [X5, X14]
- The `webstransport.go` filename is misspelled. [X15]

Required actions:

1. Fix pprof by wrapping the index, rejecting disabled profiles, failing closed on crypto/rand errors, validating partial auth, and using constant-time comparison. Prefer a dedicated localhost admin listener.
2. Make metrics construction return errors for duplicate names and cross-type collisions, avoid evicting live series, fix the custom-label race, and store counters and gauges as float64 or document integer semantics.
3. Validate replay prerequisites before committing an SSE response, expose `Done()` on `Connection`, make replay atomic with registration, and enforce TTL on replay.
4. Propagate remote trace context into the parent span and return a no-op span from `SpanFromContext`. Replace the custom logger with `*slog.Logger`; there are no logger setters left to synchronize.
5. Fix zhtest's silent assertion path, add `t.Helper`, use typed JSON comparison, and redact credentials in fixtures.
6. Remove `Hostnames` from the autocert interface or make it optional, fix the WebSocket typed constants and close-error compatibility, unify the QUIC TLS interface, and add contract tests with the real quic-go and x/crypto types.
7. Keep the good parts: W3C traceparent parsing, SSE framing, hub worker design, metrics exposition determinism, and the interface-only extension approach that preserves core zero dependencies.

### 5.9 Contrib and config

The contrib audit covers 40 modules and 23 library modules. v2 drops the Huma and zerolog adapters and the seven shims, and moves config out, leaving 13 contrib library modules. The full catalog is Appendix B.6. The high-impact items:

Redis and storage:

- The Redis storage and idempotency locks use a plain DEL with no owner token. An expired lock can be deleted by the old holder after a new holder acquires it. The core `storage.Locker` interface must return a handle/token, and `Unlock` must require it. [F storage]
- `middleware/cache/redis` and `middleware/idempotency/redis` use private snake_case JSON schemas while the core adapters use Go field names. Cross-decoding produces a zero status code, and the core middleware then calls `WriteHeader(0)` and panics. Remove the duplicate stores or make them marshal core record types and pass cross-schema tests. [F cache/idempotency]
- The Redis rate limiter reports reset times in the past for almost every allowed request and never refreshes the bucket TTL, so an idle window grants a free full bucket and roughly doubles admitted throughput. It also fails open on every Redis error with no fail-closed option. [F ratelimit]

JWT/JWX, SSE, and tracing:

- JWX accepts tokens without `exp`; revoking them writes a TTL-0 marker that Redis stores forever. `RequiredClaims` is never enforced, and claim normalization rejects core HS256 claims and custom maps. [F jwx]
- SSE Redis replay follows the live tail, loses deduplication on resume, and does not validate a topic-scoped replayer against the broadcaster's topics, allowing unscoped replay across tenants. [F sse]
- The OTel adapter re-parents child spans to the remote caller even when an active span exists, overwrites the global tracer provider in setup helpers, and reuses a possibly canceled context for shutdown. [F otel]
- WebTransport cert-file startup does not set ALPN `h3`. The WebSocket adapter returns gorilla's `CloseError`, which never matches core's `IsCloseError`. WebSocket connections have no read limit or deadlines. [F extensions]

Config:

- Generic getters do not honor the documented environment syntax. Comma-separated slices become one string or an empty slice, maps return nil, and JSON arrays are mangled. Only `Unmarshal` decodes environment values correctly, and results depend on call order. [F config]
- `GetValue` silently ignores parse errors and truncates integers (`int8` 300 becomes 44). `Load` validates only booleans. [F config]
- Implicit config file search can pick `config.json` or `config.yaml` while the type is TOML and then fail to parse it. Explicit `.yml` is rejected for YAML, and extensionless explicit files are rejected while implicit ones are accepted. [F config]
- `Register` and `Unmarshal` hang on recursive pointer structs and silently zero `time.Time` fields and caller defaults. [F config]
- Case-insensitive key collisions and environment-name collisions are silent. [F config]
- Flag registration can panic instead of returning an error, and mixing explicit registration with `Register` is order-dependent. [F config]
- The package exposes `*viper.Viper` and `*pflag.FlagSet`, leaking viper's case folding, weak typing, and extension search. [F config]

Topology and CI:

- A committed `go.work` replaces core with `../zerohttp`, a sibling checkout that does not exist in CI. Five workflows delete it, so CI tests a different graph than contributors. Remove `go.work` and `go.work.sum`, run CI with `GOWORK=off`, and document a maintainer workspace outside the repository.
- The contrib root module is doc-only, untagged, and never released. Drop it or tag and test it.
- The release workflow hardcodes the old module path and cannot validate `/v2` paths or root tags.
- Dependabot globs miss nested leaves such as `middleware/cache/redis`, `middleware/jwt/jwx`, and `sse/redis`.
- The Makefile includes `docs` in module discovery even though docs is outside `go.work`, so `make test`, `lint`, `tidy`, and related targets fail. `make tidy` also removes the Hugo theme requirement from `docs/go.mod`.
- CI interpolates `matrix.module` into a shell script and lacks least-privilege permissions. Fix both.

Recommended layout:

- Keep contrib as the home for third-party implementations: Redis storage, rate limiting, cache/idempotency adapters over `storage/redis`, JWX, OTel, brotli/zstd, and extension adapters. The Huma and zerolog adapters are dropped.
- Remove the seven shims and the `adapters/huma` and `adapters/zerolog` modules. The path change is already breaking; no cross-path compatibility shim can preserve old imports.
- Remove the root doc-only module, the docs directory, and the config directory.
- Consolidate the remaining example modules into one module in the contrib repository, dropping the Huma and zerolog adapter examples.
- Consider consolidating the HTTP/3 and WebTransport adapters into one `extensions/quic` module, and the storage/cache/idempotency/ratelimit Redis implementations into one `redis` module. Both reduce module and tag count but are optional for v2.
- Rename backend packages to match their implementation (`rediscache`, `redisstorage`, `brotli`, `zstd`, `jwxauth`) so users do not need import aliases for every backend.

Config v2 API proposal:

```go
loader := config.New("app", opts...)
loader.Bind("addr", "server.addr", ":8080", "listen address") // returns error
loader.Register(&cfg)                                         // returns error
if err := loader.Load(); err != nil { ... }                   // validates all values
if err := loader.Unmarshal(&cfg); err != nil { ... }
addr, err := loader.Get[string]("server.addr")                // typed, returns ErrNotSet
raw, ok := loader.Raw("server.addr")                          // raw accessor
explicit := loader.IsExplicit("server.addr")
```

Apply the `TODO(v2)` items: remove the deprecated typed methods, rename `Get` to `Raw`, and reserve `Get[T]` for typed access. Prefer dropping viper and cast in favor of a small resolver over pflag, TOML, and mapstructure, or at least stop exposing viper and fix the precedence and environment bugs behind the existing API.

### 5.10 Traffic, caching, and resilience middleware

The traffic audit found several process-level and data-integrity defects. The full catalog is Appendix B.4. The changes that matter most:

Cache:

- A background stale-while-revalidate refresh runs a detached `ServeHTTP` call. A handler panic is re-panicked by the singleflight helper with nothing to recover it, so a cacheable URL whose handler panics can crash the process. [C1]
- A foreground request can join the same singleflight key as a background refresh. The refresh stores `nil` as its result, so the foreground request panics on a type assertion after blocking without context. [C2]
- `CacheAuthenticated` replays one user's response to another user unless the origin happens to set `Vary: Authorization` or `Vary: Cookie`. [C3]
- Invalidation deletes only the metadata key, so Vary variants become reachable again on the next store, and a refresh that started before invalidation restores stale data. [C4, C5]
- Cache hits ignore `If-Match` and `If-Unmodified-Since`, and ETag `If-Match` is evaluated after the handler mutates state. [C6, E3]
- `s-maxage` does not imply `proxy-revalidate`, so stale responses are served where RFC 9111 forbids it. [C7]
- The Vary key uses only the first value of a repeated header, and the cache key uses the decoded URL path. Both cause representation collisions. [C8, C9]
- Invalid `max-age` values are ignored and treated as fresh. [C10]
- Cache `StatusCodes` includes 304 even though 304 responses are explicitly not stored. [C docs]
- The background refresh re-executes the whole handler chain, including middleware with side effects. [C11]

Idempotency and request logging:

- Oversized request bodies are truncated and the truncated body is handed to the handler. Because these middleware replace `http.MaxBytesReader`, they also bypass `requestbodysize` and can silently accept truncated payloads. In the default stack the request logger is outside the body-size middleware. [I1, RL1, RL2]
- `http.MaxBytesError` from a body read becomes a 500 instead of 413 in idempotency. [I2]
- The idempotency key omits the query string and host, so different requests can share a record. The body hash in the key also defeats the fingerprint mismatch path. [I3, I4]
- Informational responses are forwarded twice and treated as final headers. [I5, T1, P4, EH1]
- Record writes and unlocks use the request context, so a client disconnect can leave a lock unreleased. [I6]
- The response is streamed before the record is persisted. [I7]
- `MaxBodySize: 0` captures the entire response. [RL3]
- Sensitive-field masking only works for JSON object and array bodies. Truncated JSON skips masking entirely, and masking corrupts numbers and formatting. [RL4, RL5, RL6]
- `FieldClientIP` is defined and defaulted but never emitted. [RL7]
- Default fields log the full URI including the query string and the Referer. [RL8]
- A partial request-logger config silently disables `LogErrors`. [RL9]
- Requests that panic are never logged. [RL11]

Rate limiting, circuit breaking, bulkhead, and load shedding:

- `ratelimit.MaxKeys: 0` evicts every entry instead of meaning unlimited. [R1]
- Raw client keys are used as metric labels, and key length is unbounded, so memory pressure and label cardinality are attacker-controlled. [R2, R3]
- The store interface cannot report errors, and `Rate` and `Window` are not validated. [R4, R5]
- `Retry-After` truncates and can become zero. [R6]
- Circuit breaker half-open slots leak on `http.ErrAbortHandler`, and results from requests admitted while closed are attributed to the half-open state, closing the circuit early. [CB1, CB2]
- Circuit-breaker metric labels use client-controlled keys. [CB4]
- Bulkhead and load-shed LRU eviction can drop a limiter with in-flight requests, allowing the same key to exceed its concurrency limit. [B1, L2]
- Load-shed records a handler panic as a success and increases capacity. [L1]

Timeout and compression:

- 103 responses are treated as the final status in timeout, compress, and idempotency. [T1, P4, I5]
- Timeout writes 504 after headers were committed by `Flush`. [T2]
- Panics after the timeout is returned are silently swallowed. [T3]
- Response buffering is unbounded, and the handler goroutine survives the timeout. [T4, T5]
- Compress ignores client q-values when selecting an algorithm, accepts `q=0`, mishandles `identity;q=0`, and sends compressed bytes before announcing the encoding after `Flush`. [P1, P2, P3]
- `deflate` emits raw DEFLATE instead of zlib. [P5]
- Content-type matching is case-sensitive, does not trim, and compresses 205. [P6]
- Invalid compression levels silently disable compression. [P7]
- `Vary: Accept-Encoding` is only added when a response is actually compressed. [P9]
- Package docs advertise built-in Brotli and zstd, which live in contrib. [P11]

ETag and conditional requests:

- `Flush` generates an ETag for only the flushed prefix. [E1]
- `If-Match` uses weak comparison and is evaluated after the handler mutates state. [E2, E3]
- 412 responses keep the body's Content-Length. [E4]
- Range handling is incomplete and weakens `If-Range`. [E5]
- HEAD responses without a handler-written body never get an ETag. [E6]

Content negotiation:

- `contenttype` does not support wildcard types. [N1]
- `identity` is rejected as a Content-Encoding by default. [N2]
- `mediatype` accepts `q=0` and ignores quality ordering. Empty `AllowedTypes` disables all other features, and the negotiated type can be a wildcard. [N6, N7, N8]
- 406 and 415 responses use a non-standard `Accept` response header. [N9]
- `ValidateContentType` allows a missing Content-Type. [N10]

Recover and reverse proxy:

- Recover appends a Problem Details 500 body to an already-committed 200 response and does not clear framing headers. [RC1, RC2]
- Upgrade detection is case-sensitive and incomplete. [RC3]
- The reverse proxy default `HealthCheckTimeout: 0` creates an already-expired context, so enabling health checks marks every backend unhealthy and every request becomes 502. [RP1]
- `Backend.Weight` is ignored. [RP2]
- No healthy backend returns 502 while the docs say 503, and the default error handler is plain text unlike the rest of the framework. [RP5, RP6]
- Target URLs are not validated at construction, and target userinfo can leak into metric labels. [RP7, RP8]
- Health checks allocate a client per check and ignore proxy configuration. [RP9]

Smaller shared surfaces:

- `servertiming.MaxBufferSize: 0` means unlimited, while the docs only mention negative. [ST2]
- `setheader` uses the last config argument instead of the first. [U1]
- `trailingslash` defaults to a 301 redirect, which changes methods for non-GET requests, and does not maintain `RawPath` or path exclusions. [U4, U6]
- `value` encourages string context keys and panics on a nil request. [U7]
- early-hints link values are not validated or escaped, and several first-party writers mishandle 103. [EH1, EH2]
- `singleflight.Do` has no context and permits nil results. [IN1]
- `rwutil.ResponseBuffer` treats a non-positive max body size as unlimited and does not record hijacks. [IN5, IN6]

Required actions:

1. Recover background refresh goroutines and never re-panic from background work. Use a separate singleflight namespace for background refresh and return tagged results so foreground callers cannot join it. Make singleflight context aware.
2. Make `CacheAuthenticated` include the authorization identity in the key, or require an explicit `Vary` policy at construction. Do not silently bypass.
3. Delete every Vary variant on invalidation, and discard refresh results that started before an invalidation.
4. Honor `If-Match` and `If-Unmodified-Since` on cache hits, use strong comparison for `If-Match`, and evaluate preconditions before the handler.
5. Treat `s-maxage` as implying `proxy-revalidate`. Reject invalid freshness values.
6. Hash all values of repeated Vary headers and use the escaped path in cache keys.
7. Do not replace `http.MaxBytesReader` with a truncating reader. If capture is needed, tee the body without changing what the handler reads, and preserve the 413 error. Fix the middleware ordering so `requestbodysize` is inside body-capturing middleware.
8. Fix idempotency keys to include host, method, path, query, and a consistent body fingerprint. Write the record before streaming the response, and use `context.WithoutCancel` for persistence and unlock.
9. Fix rate-limit zero semantics, validate rate and window, hash or cap keys before using them as metric labels, and make store errors visible with a fail-open/closed policy.
10. Make circuit-breaker slot accounting return the admission state, handle `ErrAbortHandler`, and use bounded labels.
11. Do not evict limiters with in-flight requests. Fix load-shed panic accounting.
12. Fix 103 handling in every writer, bound timeout and Server-Timing buffers, and never write a final status after headers are committed.
13. Fix compress negotiation, zlib framing, `Vary`, content-type matching, level validation, and pooled encoder lifecycle.
14. Unify ETag and cache conditional-request logic, fix weak versus strong comparison, and handle range and HEAD correctly.
15. Fix content negotiation quality and wildcard semantics in one shared parser.
16. Fix request-logger body handling, masking, ClientIP, default URI/Referer exposure, and panic logging.
17. Fix recover's committed-response and framing-header behavior.
18. Fix reverse-proxy health-check defaults, weights, status mapping, target validation, and metric label safety.
19. Consolidate the shared response recorder, quality parser, storage interfaces, optional-value semantics, and logging conventions across all middleware. D's sequencing recommendation is directly usable: fix crash and availability issues first, then data integrity and security, then the shared interfaces, then rebuild the middleware on the shared recorder and parser, then rebuild docs and the cross-middleware test matrix.

Keep-as-is items from this area: cache key escaping and Vary hashing design (apart from repeated headers), metadata indirection, LRU store, RFC 9211 `Cache-Status` formatting, conservative authenticated bypass, request directive handling, idempotency per-key locking and backoff, rate-limit default IP extractor, circuit-breaker state design, bulkhead FIFO queue, load-shed AIMD design, timeout hijack handling, compress content-type filtering and pooling, ETag skip lists, requestlogger field design, `requestbodysize` using `MaxBytesReader`, recover's `ErrAbortHandler` re-panic, and reverse-proxy's `Rewrite`-based implementation.

### 5.11 Documentation drift

The audit found a consistent pattern: docs describe customization that does not exist, show examples that do not compile, or state security defaults that the code does not enforce. Representative items:

- The configuration guide says zero values select defaults and that `RedirectHTTP` is enabled by default. Any explicit config disables it. [C-01]
- The configuration and validation guides show `Validator: myValidator`, which is ignored. [C-14]
- The `DefaultMiddlewares` example calls `recover.New()` without its required logger argument. [C-16]
- The errors guide documents a validation error array while the router emits a map. [V-12]
- The binding guide lists exact content types and claims the config validator works. [B docs]
- The OpenAPI guide says typed handlers bind "according to the struct tags" while untagged fields bind from query. [O-04]
- The autocert docs say the x/crypto manager can be used without an adapter. It cannot, because the interface requires `Hostnames()`. [X1, X2]
- The WebSocket docs show constant values that do not compile against the interface. [X7]
- The storage docs link to the deprecated shim instead of `storage/redis`.
- The contrib README says each directory is an independent module and that shims remain available, which will be false after v2.

Recommended actions:

- Make every doc example compile as an `Example` function or a verified example file. Add a CI check that builds examples.
- Add executable documentation tests for JSON error shapes and OpenAPI schemas.
- Rewrite the docs from the v2 API, not by patching v1 text.
- Keep the docs repository and migration guide as the single source for import paths and API changes.

## 6. Priority defect register

This register prioritizes the findings that should be resolved for v2.0.0. The complete catalog, including low-severity consistency and documentation items, is Appendix B. Verification tags: V means reproduced with a probe or test; I means code-inspection only. A deduplicated, PR-ordered execution view is in `P0_CHECKLIST.md`.

### 6.1 P0: release blockers

These are security or data-integrity defects, migration blockers, or behavior that the documentation already promises. Do not tag v2.0.0 while any remain.

| ID | Area | Finding | Fix |
|---|---|---|---|
| CC-1 | Security path filters | Decoded-path exclusion bypass; `/public%2Fsecret` skips auth but matches a protected wildcard route. V | Filter on `EscapedPath()` or matched route pattern |
| CC-2, H-1, H-3, H-5, H-8 | HMAC auth | Required headers, access key ID, and timestamp not bound; path spelling confusion; presigned `Content-Type` always 401. V | Bind all fields in canonical string; share signer/verifier logic |
| J-1, J-2, J-3, J-6 | JWT auth | No-exp tokens accepted and unrevocable; nil claims authenticate; refresh drops claims. V | Require exp; reject nil claims; preserve claims via hook; split Store |
| O-1, O-2, O-3 | CORS | Missing Vary causes cache poisoning; wildcard plus credentials reflects any origin. V | Add Vary tokens; reject wildcard with credentials |
| P1, P3, P5 | pprof | Disabled profiles reachable; hardcoded fallback password; empty-password account. V | Wrap index; fail closed; validate auth |
| C-01, C-02 | Configuration | Any explicit config disables `RedirectHTTP` and `LogErrors` defaults. V | Pointer bools or explicit defaults |
| C-14, V-02 | Validation | `Config.Validator` ignored; built-in validator does not satisfy interface. V | Wire per-server data plane; unify signature |
| S-01, S-02 | Listeners | `Start` ignores configured listeners and reports wrong addresses. V | Adopt listeners; return `net.Addr` |
| S-03 | Startup hooks | Hooks run after listeners accept traffic, contrary to docs. V | Run startup hooks before serving |
| S-04, S-05 | Shutdown | Early return with canceled context; in-flight requests canceled during drain. V | Always stop; cancel after drain |
| S-06, S-10 | Lifecycle | Partial startup left running on error; double shutdown hooks. V | Shut down all on error; idempotent shutdown |
| S-07, S-08 | AutoTLS | Untracked timeout-free ACME HTTP server; returns error on graceful shutdown. V | Manage server; filter ErrServerClosed |
| H-01 | HTTP/3 | `ListenAndServeHTTP3` holds read lock across serve; `Close` deadlocks. V | Release lock before blocking |
| R-04 | Metrics labels | Raw path fallback for 404s, HEAD, OPTIONS, subtrees; cardinality DoS. V | Use Request.Pattern; constant for unmatched |
| C1, C2 | Cache | Background refresh panic crashes process; foreground joins and panics. V | Recover; separate singleflight namespace; tagged results |
| C3 | Cache | `CacheAuthenticated` leaks responses across users. V | Per-identity keys or explicit Vary |
| C4, C5, C6, C7, C8, C9 | Cache | Invalidation and refresh races; preconditions ignored; s-maxage; Vary and path key collisions. V | Delete variants; discard stale refresh; RFC fixes |
| I1, I2, RL1, RL2 | Body handling | Body truncation handed to handler; requestbodysize bypassed; 413 becomes 500. V | Non-destructive capture; preserve MaxBytesReader; ordering |
| CB1, CB2 | Circuit breaker | Half-open slot leak; wrong state attribution. V | Fix slot accounting and admission state |
| B1, L2 | Bulkhead/loadshed | Eviction drops in-flight limiter; concurrency limit exceeded. V | Do not evict in-use limiters |
| RP1 | Reverse proxy | Default health-check timeout marks all backends unhealthy. V | Fix zero timeout semantics |
| RC1, RC2 | Recover | Appends 500 to committed response; framing headers survive. V | Check commit state; clear framing |
| T1, P4, I5, EH1 | 103 responses | Informational responses treated as final or forwarded twice. V | Central 1xx-aware writer |
| F Redis locks | Contrib storage | Plain DEL with no owner token; expired lock deleted by old holder. V | Lock handle/token in core interface |
| F cache/idempotency | Contrib adapters | Incompatible JSON schemas; `WriteHeader(0)` panic. V | Remove duplicates or marshal core records |
| F ratelimit | Contrib ratelimit | Fail-open on errors; wrong reset/TTL doubles throughput. V | Fail policy; correct reset and TTL |
| F JWX | Contrib JWT | No-exp accepted; permanent revocation marker; claims not enforced. V | Reject no-exp; TTL marker; enforce claims |
| F config | Config loader | Env getters wrong; silent truncation; recursive hang; wrong file selection. V | Resolve once; return errors; visited set; explicit file search |
| B-01, B-02, B-03, B-05 | Binding | Trailing whitespace rejection, numeric truncation, empty-body 400, named types fail. V | Rewrite strictness; bit-width parsing; body dispatch; kind switch |
| VA-01, VA-02, VA-03, VA-04 | Validator | `unique` panic; unexported embeds skipped; pointer embeds; custom Validate skipped. V | Hash fallback; align with encoding/json |
| V-05, V-06 | Rendering | Invalid status panics; extension keys override RFC fields. V | Validate status; reserve keys |
| S2, S3 | SSE | Replay commits 200 before validation; hub close does not unblock handler. V | Preflight validation; expose Done |
| T1, T2 | Trace | Remote traceparent not used as parent; SpanFromContext nil. V | Parent span contract; no-op span |
| X1 | Autocert | Interface requires `Hostnames`, x/crypto manager does not satisfy it. V | Make optional or remove |
| E-01, E-02 | HEAD | Panic commits 200; full body buffered. V | Remove buffer; proper panic path |
| F-03, F-04 | Static | Directory listings; symlink escape. I | Disable listings; document/os.Root |
| S-01 (storage) | Storage | `Locker.Unlock` has no ownership token. V | Lock handle |
| CI injection | Contrib CI | PR-controlled module name interpolated into shell. V | Pass via env and quote |

### 6.2 P1: high-value fixes and breaking cleanups

These should ship in v2.0.0 if the release window allows, or at least before the first minor release.

| ID | Area | Finding |
|---|---|---|
| C-03, CC-3 | Config | Reflection merge cannot clear empty slices/maps or express explicit zero |
| C-04 | Config | Variadic `New` silently ignores all configs after the first |
| C-05, C-06, CC-4 | Config | Mutable defaults and aliased pointers, slices, and maps |
| C-07, C-08, C-10 | Config | Address precedence, port 80 surprise, no way to disable HTTP |
| C-11, C-12, C-16 | Config | Naming and documentation inconsistency |
| A-01, A-02 | API | Split-brain logger and misleading Router config |
| A-03, A-04 | API | Exported embedded Router and 26-method interface |
| A-05, A-06, A-11 | API | Extension configuration, lifecycle entry points, setters |
| R-01, R-02, R-03 | Routing | Matcher divergence, `{$}`, RoutePattern fast path |
| R-06, R-07, R-08 | Routing | Group NotFound ignored, Use timing, ServeMux escape hatch |
| F-01, F-02, F-06, F-07 | Static | Index/fallback behavior, NotFound, duplicate stat, API shape |
| E-03, E-05, E-06, E-09 | Handlers | HEAD middleware bypass, committed response, logger context, error handler |
| B-04, B-06, B-11, B-12, B-13, B-15, B-17 | Binding | Media types, unknown keys, embedding, file lifecycle, ReadAll, Path interface, copy |
| V-04, V-07, V-08, V-09, V-10, V-11, V-14, V-15 | Rendering/validation | RenderAndValidate types, Accept parser, overrides, docs, interface size |
| VA-05, VA-06, VA-07, VA-09, VA-10 | Validator | Cycle guard, traversal cost, field naming, docs |
| O-02, O-03, O-05, O-06, O-08, O-09, O-12 | OpenAPI | Marshaler, nullability, security refs, wrapped handlers, statuses, names, caching |
| VR-03, VR-04, VR-05, VR-06 | Versioning | Group static panic, version validation, vendor params, status docs |
| P-01, P-02, P-03 | Pagination | Defaults, nil URL, global races |
| S-02, S-03 | Storage | Contract docs and conformance tests |
| RL3 to RL9, RL11, RL12 | Request logger | Body limits, masking, fields, errors, panic logging |
| N1, N2, N6, N7, N8, N10 | Content negotiation | Wildcards, identity, q=0, empty list, missing type |
| P1, P2, P3, P5, P6, P7, P9 | Compress | q-values, flush, deflate framing, types, level, Vary |
| E1, E2, E3, E4, E5, E6 | ETag | Flush, If-Match, ordering, 412, ranges, HEAD |
| R1, R2, R3, R4, R5, R6, R9 | Ratelimit | Zero semantics, labels, key length, errors, validation |
| CB3 to CB6 | Circuit breaker | Public state access, labels, paths, eviction |
| B2 to B4, L1, L3 to L7 | Bulkhead/loadshed | Validation, locks, panic accounting, docs |
| T2 to T7 | Timeout | Committed writes, panics, buffers, goroutine, validation |
| RP2, RP3, RP5 to RP10 | Reverse proxy | Weight, constructor, status, errors, targets, health checks |
| ST1 to ST4, U1 to U7 | Smaller middleware | Server-Timing, setheader, trailingslash, value |
| M1, M2, M4, M8 | Metrics | Duplicate names, eviction, race, HELP/labels |
| S1, S4, S5, S9 | SSE | Provider type, replay atomicity/TTL, blocking broadcast |
| L1, L2, L3, L8 | Logging | Custom logger races, global state, and oversized interface; remove in favor of `*slog.Logger` |
| Z1 to Z6, Z9 | zhtest | Silent asserts, helper lines, typed JSON, numeric equality, redaction |
| X4, X5, X6, X7, X8 | Extensions | QUIC TLS interface, shutdown, file paths, WebSocket types, context |
| F OTel, SSE Redis, WebSocket | Contrib | Span parenting, replay tail/topic, CloseError, deadlines |
| F CI, Makefile, release | Infrastructure | go.work, docs targets, hardcoded paths, Dependabot, permissions |
| G migration hazards | Migration | Version drift, CI hardcodes, badges, Pages, Coveralls |

### 6.3 P2: consistency, documentation, performance, and test gaps

The complete P2 list is Appendix B. Representative items:

- Docs drift across every package: configuration claims, compile failures, field names, middleware behavior, and security defaults. Rewrite from v2 code and compile the examples.
- Dead code and unused helpers: the `finalize` interface check, `statusCapture`, `shouldLogRequest`, `jsonNotFoundHandler`, `jsonMethodNotAllowedHandler`, `OptionalHeaders`, `ConfigWrapper.IsExcluded`, and unreachable pprof proxy paths.
- Unused parameters in `hmacauth`, `jwtauth`, `prefer`, and the router. Remove them or use them.
- Unbounded or duplicated buffering in ETag, digest, Server-Timing, request logger, timeout, and idempotency. Consolidate on one bounded recorder.
- Mutable global defaults in pagination, requestlogger, nocache, compress, CSRF, and related packages. Return copies.
- Underspecified tests: concurrency on metrics, SSE failure paths, pprof bypass, reverse-proxy health checks, cache invalidation, conditional requests, body-size interactions, tracing propagation, and cross-schema storage adapters.
- Naming and interface segregation: `Files` versus `FilesDir`, `Static` versus `StaticDir`, `StartTLS` versus `ListenAndServeTLS`, `HTTP3AltSvcConfig`, `Route.Middleware` as a count.
- Performance: static double stat, whole `Config` copies per request, `OriginalPath` reparsing `RequestURI`, request logger body copying, and metrics label cardinality.

## 7. Test and quality plan

Baseline from this audit:

- Core: `go vet`, `go test ./...`, `go test -race ./...`, `golangci-lint` with the repository config, and `govulncheck` all pass.
- Core library coverage is high. The 41.9% package average is dragged down by example directories with no tests; exclude examples when reporting coverage.
- Contrib: all 40 non-doc modules build with and without the workspace; config tests pass with `-race` at 96.6% coverage; the Redis, SSE, JWX, adapter, tracer, and extension modules pass their tests.
- The repository already has fuzz targets for binding, routing, multipart, compression negotiation, CSRF parsing, host validation, JWT cookies, media types, Prefer, real IP, signed URLs, OpenAPI JSON, versioning, and fixture JSON.

Required before v2.0.0:

1. Add a regression test for every P0 item in section 6.1. Tests must exercise the public API, not internals.
2. Add cross-module tests for encoded-slash path filtering, 1xx handling, body-size interactions, cache invalidation, and storage schema compatibility.
3. Run `go test -race ./...` for core, examples, config, every contrib leaf, and every app.
4. Run `go vet` and `govulncheck` on every module with dependencies.
5. Run `go mod tidy -diff` in every module and fail on drift.
6. Add a module-graph test that fails if core gains a non-standard-library dependency.
7. Pin `gotestsum`, `govulncheck`, and `golangci-lint` versions in Makefiles and workflows. Replace `@latest`.
8. Enable a stricter lint set: staticcheck, errcheck, govet, ineffassign, bodyclose, gosec, errorlint, copyloopvar, and unparam. Triage the documented false positives (panic sentinel comparisons, intentional `%v` in response validation).
9. Add `apidiff` checks against the previous v2 release for every minor release.
10. Re-run `benchmarks/` and compare with the README claims. Add allocation gates for the context-bound data plane and route introspection.
11. Add a consumer migration test that imports core v2, a contrib leaf, and config in one module, resolved through the public proxy.
12. Add a security review gate before v2.0.0. The encoded-slash bypass, HMAC canonicalization, and JWT findings are exactly the class of issue an external review should re-check.
13. Add slog handler tests for framework logging: captured records, levels, fields, request-context propagation, and isolation between servers. No test should depend on a global logger.

## 8. Documentation plan

1. Create `zerohttp-dev/docs` and move the 76 core pages, 30 contrib pages, and config pages into it.
2. Set the site to `https://zerohttp.dev/`, keep hextra, and make v2 the current version with a v1 archive.
3. Write `MIGRATION.md` in the core repository and a matching docs page. It must include:
   - The import rewrite table and the tested commands.
   - The v1 to v2 API mapping for every removed or renamed symbol.
   - The logger switch to `*slog.Logger`, including `Config.Logger`, context helpers, and removal of `SetLogger`, `Panic`, `Fatal`, and the custom `Field` helpers.
   - The security behavior changes (HMAC canonicalization, JWT exp requirement, CORS credentials rejection, path filters).
   - The v1 freeze: existing v1 tags remain usable, no fixes are planned, and v1 docs are archived.
4. Make every example compile. Convert snippets into `Example` functions or checked example files. Add a CI job that builds the examples module and the docs snippets.
5. Generate configuration tables from struct tags or one source of truth so field renames cannot drift.
6. Add redirects from `alexferl.github.io/zerohttp` and `alexferl.github.io/zerohttp-contrib` to the new site. If the old Pages sites cannot host a redirect, keep a tiny redirect-only site for at least 12 months.
7. Update every README, badge, pkg.go.dev link, clone command, and repository homepage.
8. Document the vanity host as an operational dependency: new versions require it, cached versions do not.

## 9. Execution stages and effort

The work splits into two releases: a release candidate that contains the migration and P0 fixes, and the final release after the API cleanup and documentation are complete. The delivery stages below are distinct from the runbook phases in section 4.

| Stage | Work | Effort estimate | Gate |
|---|---|---|---|
| 0 | Decisions, v1 freeze, baseline | 1 to 2 days | Topology approved |
| 1 | Vanity host confirmation and prefix validation | 0.5 to 1 day | Every prefix validates |
| 2 | Transfer repos, create config/docs | 1 to 2 days | Old URLs redirect |
| 3 | Mechanical path rewrite, examples module, module builds | 3 to 5 days | All modules build and test |
| 4 | P0 security and correctness fixes | 2 to 4 weeks | Every P0 regression test passes |
| 5 | P1 API cleanup and consistency | 2 to 4 weeks | apidiff and docs review |
| 6 | Docs merge, migration guide, examples build | 1 to 2 weeks | Docs site and snippets pass CI |
| 7 | Release candidate, consumer test, security review | 1 week | No release blockers |
| 8 | v2.0.0 and ecosystem releases | 1 week | Tags, proxy, sumdb verified |

The critical path is P0 security work, not the mechanical move. The path rewrite and repository split can proceed in parallel with API work once the topology is approved.

Recommended release sequence:

1. Tag `v2.0.0-rc.1` after stages 0 to 4 (migration and P0 fixes). Publish the migration guide draft with the candidate.
2. Tag `v2.0.0` after stages 5 to 7 (P1 cleanup, docs, and consumer test). Publish config `v2.0.0` and the contrib leaf `v2.0.0` tags.
3. Tag the examples module and the app repositories after core is available through the proxy.
4. Ship P2 items in v2.1 and later minor releases. Do not hold v2.0.0 for naming and documentation nits.

## 10. Decisions

All previously open decisions are settled:

1. Core module path: `go.zerohttp.dev/zerohttp/v2`.
2. Contrib library modules: every leaf path ends in `/v2`, tagged `<module-dir>/v2.0.0`.
3. Config module: `go.zerohttp.dev/config/v2`, tagged `v2.0.0`.
4. Examples: one nested module in the core repository at `go.zerohttp.dev/zerohttp/v2/examples`, tagged `examples/v1.0.0` if tagged.
5. Example dependencies: one module for all 99 programs.
6. Vanity hosting: the user owns the setup. The host must satisfy the requirements in section 3.3.
7. Docs URLs: path-based versions at `zerohttp.dev/v2` and `/v1`.
8. App module paths: vanity paths (`go.zerohttp.dev/starter`, `go.zerohttp.dev/example-*`).
9. Constructors: `New(cfg ...Config)` with zero arguments meaning defaults and at most one config accepted.
10. Logging: use `*slog.Logger` directly. Remove the custom `Logger` interface, `Field` helpers, global logger, `Panic`/`Fatal`, and level/color setters. Keep only thin `log` helpers for defaults, context, and `http.Server.ErrorLog`.
11. Contrib root module: dropped.
12. Contrib adapters: `adapters/huma` and `adapters/zerolog` are dropped.
13. Benchmarks: nested module in the core repository.
14. Coveralls: drop coverage badges; do not preserve history.
15. Branch naming: `master`, not `main`. Stable repositories and new repositories default to `master`; the core repository keeps `v2` as its default while the v2 migration is active.
16. v1: frozen, no maintenance.

The only remaining external dependency is the user-owned vanity host setup. No other design decisions block implementation.

## Appendix A: Audit method, baseline, and inventory

### A.1 Method

Seven parallel audits covered the repositories on `master` at commit `d5cdcc0`:

| Report | Scope | Size | Verification |
|---|---|---:|---|
| A core | Server, router, route, config, lifecycle, TLS, HTTP/3, Alt-Svc, static files, internal config and writer helpers | 99 findings | Probes under `/tmp/zhprobe`; tests pass |
| B data plane | Binding, validation, rendering, Problem Details, OpenAPI, versioning, pagination, storage, validator, template | 80 findings | Probes under `/tmp/zh-audit-probe`; tests pass |
| C auth | apikeyauth, basicauth, jwtauth, hmacauth, csrf, mtls, signedurl, digest, cors, securityheaders, host, realip, requestid, tracer | 112 findings | Probes; encoded-slash bypass reproduced with the real router |
| D traffic | Cache, idempotency, ratelimit, circuit breaker, bulkhead, loadshed, timeout, compress, etag, negotiation, request logger, body size, recover, reverse proxy, Server-Timing, setheader, trailingslash, value, early hints, internal helpers | 159 findings | Probes under `/tmp/auditcheck`; tests pass |
| E support | metrics, healthcheck, pprof, sse, trace, log, zhtest, earlyhints, extensions, package docs | 116 findings | Probes; race detector findings reproduced |
| F contrib | Config package, Redis stores, SSE Redis, JWX, adapters, OTel, compression, extensions, examples, docs, CI, tags | 147 findings | Builds with and without workspace; config race tests pass at 96.6% coverage |
| G migration | All seven repositories, module paths, tags, workflows, docs, GitHub metadata | Inventory and runbook | GitHub API, git metadata, combined examples build verified |

Every report marked unverified concerns. This plan prefers verified findings and treats inspection-only findings as planning input, not proof.

### A.2 Baseline commands and results

Core:

```sh
go vet ./...                 # pass
go test ./... -count=1       # pass
go test ./... -race          # pass
govulncheck ./...            # no vulnerabilities found
golangci-lint run ./...      # 0 issues with the repository configuration
```

Contrib:

- All 40 non-doc modules build with `GOWORK=on` and `GOWORK=off`.
- `go mod tidy -diff` reports no changes.
- `go test -race` passes for config and the audited Redis, SSE, JWX, adapter, tracer, and extension modules.
- Config coverage is 96.6% statements.

### A.3 Inventory

- Repositories: 7 public repositories, all owned by `alexferl`, all defaulting to `master`.
- Modules: 71 `go.mod` files and 71 `go.sum` files. Core has 25 modules, contrib has 41, each app has 1.
- Replace directives: 43 total, 42 in `go.mod` files and 1 in contrib's `go.work`.
- Old import path references: 1,681 tracked occurrences in 741 files, including 1,131 Go import lines in 497 Go files and 101 distinct import strings.
- Core tags: 125, latest `v1.9.1`. Contrib tags: 143 across 23 module prefixes.
- Examples: 99 programs, 77 in the core module and 22 nested modules. Every nested module needs at least one external dependency.
- Docs: 76 core Markdown pages and 30 contrib pages, both built for `alexferl.github.io`.
- Core code: 65 non-example packages, 443 Go files, 116,378 lines including tests.
- Contrib code: 98 Go files, 18,403 lines.
- Core library coverage is high; the 41.9% package average includes example packages with no tests.

### A.4 Environment facts

- Go 1.27.x is required by core and most modules. Contrib's root module declares Go 1.25.0, and docs and some apps declare Go 1.27.4.
- `go.zerohttp.dev` has no DNS record today.
- `zerohttp.dev` is parked at `192.64.119.36` with Namecheap DNS.
- The `zerohttp-dev` GitHub organization exists, has zero public repositories, and uses `master` as the default branch for new repositories.

## Appendix B: Full finding catalog

Each entry is a finding title from the audit, with its ID, severity tags, and source area. The main sections expand the P0 and P1 items. IDs are stable within a report and can be used in issue titles and commit messages. IDs can repeat across reports (for example, `H-01` exists in both the core and data-plane catalogs), so qualify a cross-report reference with the report letter (`A-H-01`, `B-H-01`). The audit produced 566 catalogued findings across core, data plane, auth, traffic, and support packages, plus 147 contrib findings and the migration hazards below. Every finding is tagged in its source report; the titles retain the severity tags where the source used them.

### B.1 Core server and routing (report A, 99 findings)

- C-01 [SECURITY][BUG] `TLS.RedirectHTTP` is disabled by any user Config
- C-02 [BUG] `RequestLogger.LogErrors` default is reset by any user Config
- C-03 [API] Reflection merge cannot represent "unset" for plain values
- C-04 [API] `New(cfg ...Config)` silently ignores every config after the first
- C-05 [API][SECURITY] `DefaultConfig` is a mutable global whose pointers and slices are shared with every server
- C-06 [API] User-provided slices and pointer values are retained by reference
- C-07 [SECURITY][BUG] `Config.Addr` is ignored when `Config.Server` is set, and the documented `DefaultHTTPServer()` example binds port 80 on all interfaces
- C-08 [CONSISTENCY] `TLS.Addr` is ignored when `TLS.Server` is set
- C-09 [DOCS][CONSISTENCY] TLS default and override documentation does not match behavior
- C-10 [API] There is no way to disable the plain HTTP server through Config
- C-11 [API] Function and field named `DefaultMiddlewares` have different meanings
- C-12 [DOCS] `TLSConfig.MinVersion`/config comments on "ignored" are contradictory
- C-13 [DOCS] Malformed doc comment on `ExtensionsConfig`
- C-14 [BUG][API] `Config.Validator` and `Server.SetValidator` are not used by `BindAndValidate`
- C-15 [API][BUG] `Server.SetValidator(nil)` contradicts its documentation
- C-16 [CONSISTENCY] `DefaultConfig` does not assign `Tracer: tracer.DefaultConfig`
- S-01 [BUG] `Start` ignores `Config.Listener` and `Config.TLS.Listener`
- S-02 [BUG] `ListenerAddr` (and `MetricsAddr`) can report an address that is not serving
- S-03 [BUG][CONSISTENCY] Startup hooks run after the servers begin accepting connections
- S-04 [BUG] `Shutdown` can return without shutting down any server
- S-05 [BUG][DOCS] `Shutdown` cancels in-flight request contexts while claiming connections are not interrupted
- S-06 [BUG] A server error in `Start` returns immediately while the other servers keep running
- S-07 [SECURITY][BUG] `StartAutoTLS`'s ACME HTTP server has no timeouts and is not managed by `Shutdown`/`Close`
- S-08 [BUG][CONSISTENCY] `StartAutoTLS` returns `http.ErrServerClosed` on graceful shutdown
- S-09 [API][CONSISTENCY] `StartAutoTLS` bypasses lifecycle hooks, metrics, and unsupported extension servers
- S-10 [BUG] Shutdown during startup hooks is misclassified and runs shutdown hooks twice
- S-11 [CONSISTENCY] `Close` does not cancel `baseCtx`
- S-12 [API][CONSISTENCY] The start entry points have divergent semantics
- S-13 [BUG] `ListenAndServeTLS` leaves HTTP/3 and WebTransport goroutines running when the HTTPS server returns unexpectedly
- S-14 [CONSISTENCY][DOCS] `Start` does not run startup or post-startup hooks when no servers are configured
- S-15 [API] Restart is implicitly unsupported and not documented
- S-16 [CONSISTENCY] `Shutdown` is not idempotent
- H-01 [BUG] `ListenAndServeHTTP3` holds `s.mu.RLock` across the blocking serve call, deadlocking `Close`
- H-02 [CONSISTENCY] `SetHTTP3Server` only partially reconfigures the server
- H-03 [CONSISTENCY] `Start` requires certificates but does not consider the autocert manager
- H-04 [BUG] Alt-Svc and the HTTP to HTTPS redirect derive ports from configured addresses, not actual listeners
- H-05 [PERF] Every HTTPS response takes the server lock for Alt-Svc even when HTTP/3 is not configured
- H-06 [DOCS] Examples manually add Alt-Svc, duplicating the framework header
- R-01 [BUG] The manual matcher does not implement `ServeMux` subtree patterns, causing wrong 404/405 and route labels
- R-02 [BUG] `matchPattern` treats `{$}` as a parameter
- R-03 [BUG] `RoutePattern` exact-path fast path hides a wildcard route with the requested method
- R-04 [SECURITY][PERF] Metrics fall back to raw request paths for unmatched, HEAD, OPTIONS, and subtree routes
- R-05 [CONSISTENCY][TEST] The 405 `Allow` header omits methods from other matching patterns
- R-06 [BUG] `Group` `NotFound` and `MethodNotAllowed` handlers are never used
- R-07 [CONSISTENCY][CONCURRENCY] `Use` after route registration applies only to the catch-all
- R-08 [API][CONSISTENCY] `ServeMux()` exposes the raw multiplexer and bypasses route tracking
- R-09 [API] No generic method registration and no error-returning registration
- R-10 [PERF] Route matching and `RoutePattern` are O(number of routes) with allocations per call
- R-11 [CONSISTENCY] `RouteMiddleware` returns the default chain for unregistered routes
- R-12 [CONSISTENCY] Route introspection reports synthetic patterns that differ from the `ServeMux` patterns
- R-13 [CONSISTENCY] Auto-generated OPTIONS/405 responses use the router-level chain, not route middleware, and CORS preflight discards status/body
- R-14 [CONSISTENCY] HEAD is implicitly routed by `ServeMux` but not represented in the route table
- E-01 [BUG] A panic on a HEAD request returns 200 before the recover middleware can write 500
- E-02 [SECURITY][PERF] HEAD responses buffer the entire body in memory
- E-03 [CONSISTENCY] HEAD requests bypass the body-buffering middleware that computes ETag/compression
- E-04 [CONSISTENCY] HEAD buffering applies only to `HandlerFunc`, not to plain `http.Handler` handlers
- E-05 [BUG] `handleHandlerError` can write a second response after the handler already wrote one
- E-06 [BUG][CONCURRENCY] Handler errors are logged through the process-global logger, which the last-created server overwrites
- E-07 [CONSISTENCY] `headResponseWriter` omits optional `net/http` interfaces
- E-08 [DOCS] `HandlerFunc.ServeHTTP` claims "no panic propagation"
- E-09 [API] There is no configurable error renderer or content negotiation for handler errors
- F-01 [BUG] `Static`/`StaticDir` cannot serve a root `index.html` with `fallback=false`, and never serve nested directory indexes
- F-02 [CONSISTENCY] `Files`/`FilesDir` missing files bypass the custom `NotFound` handler
- F-03 [SECURITY] `Files`/`FilesDir` expose directory listings
- F-04 [SECURITY] `os.DirFS` serving follows symlinks outside the served root
- F-05 [CONSISTENCY] The `".."` substring check rejects legitimate filenames and duplicates `fs.ValidPath`
- F-06 [PERF] Static requests stat/open files twice and copy the whole Config per request
- F-07 [API] Static APIs take `embed.FS` and use opaque boolean/variadic parameters
- F-08 [DOCS] `StaticCacheControl` "only called for successful responses" is not exact
- F-09 [CONSISTENCY] The static handler captures the logger at registration time
- A-01 [API][BUG] `Server.Logger` shadows the embedded `Router.Logger`, and the promoted `SetLogger` updates only the router
- A-02 [API] `Config()`/`SetConfig()` on `Router` promise more than they deliver
- A-03 [API] `Server` embeds the exported `Router` interface field, creating split-brain and an unusable zero value
- A-04 [API] The `Router` interface conflates routing, introspection, static serving, error handlers, and logger/config
- A-05 [API] Duplicate configuration and mutation paths for extensions
- A-06 [API] The lifecycle has no single authoritative method and its names overlap
- A-07 [API] Missing generic `Handle`, `TRACE`, and route-prefix groups
- A-08 [API] Naming is inconsistent across the package
- A-09 [API] `RoutePattern` is URL-path based and cannot express the matched pattern for a request
- A-10 [API] `Route.Middleware` is a count with no way to inspect the handlers in one call
- A-11 [API] Setters and getters expose the server's internal fields with inconsistent locking and lifecycle
- N-01 [BUG] Global logger is process-wide and overwritten by each constructor/setter
- N-02 [BUG] Unsynchronized router state: `Use`, `SetLogger`, `Logger`, `Group`, `defaultChain`
- N-03 [BUG] `SetHTTP3Server` and `Start` mutate extension configuration without shared synchronization
- N-04 [BUG] Runtime route registration can race with the catch-all matcher
- N-05 [CONSISTENCY] `Server.ServeHTTP` and the actual server handler use different cached chains
- I-01 [CONSISTENCY][DOCS] `mwutil.PathMatches` documentation example is wrong
- I-02 [CONSISTENCY] Path configuration validation surfaces differ
- I-03 [PERF] `mwutil.OriginalPath` reparses `RequestURI` on every call
- I-04 [CONSISTENCY] `rwutil.ResponseWriter.Flush` can commit an implicit 200 without updating its state
- D-01 [API][DEAD] The `finalize` type assertion in `New` is unreachable
- D-02 [DEAD] `shouldLogRequest` is used only by tests
- D-03 [DEAD] `jsonNotFoundHandler` and `jsonMethodNotAllowedHandler` are used only by tests
- D-04 [DEAD] `statusCapture` is never used
- D-05 [DEAD] `Server.metricsServerAddr` is written but never read
- D-06 [DEAD] `FlusherResponseWriter` duplicates `ResponseWriter.Flush`
- D-07 [DEAD] `mergeConfig`'s `Metrics.ServerAddr` special case is redundant
- D-08 [DUPLICATION] Pattern matching and specificity live in two files and duplicate `ServeMux` semantics
- D-09 [DUPLICATION] Start aliases add surface without behavior

### B.2 Request and response data plane (report B, 80 findings)

- B-01 [BUG] JSON trailing-data check is both over-strict and under-strict
- B-02 [BUG] Sized numeric binding silently truncates and overflows
- B-03 [BUG] `BindAndValidate` returns 400 for empty bodies with a JSON content type
- B-04 [BUG/CONSISTENCY] Content-Type dispatch is ad hoc
- B-05 [BUG] Named types fail typed parameter extraction
- B-06 [CONSISTENCY] Form/query binding silently ignores unknown keys while JSON rejects them
- B-07 [CONSISTENCY] Nested unknown JSON fields lose their path
- B-08 [API] JSON strictness is not configurable
- B-09 [API] Binder type support is narrow
- B-10 [BUG] File-field tag options are not stripped and some file errors are too eager
- B-11 [BUG] Embedding depth limit of four rejects valid structs at analysis time
- B-12 [SECURITY] Multipart file lifecycle is unsafe by default
- B-13 [BUG] `FileHeader.ReadAll` silently truncates and leaves a closed handle visible
- B-14 [CONSISTENCY] Embedded struct expansion differs from `encoding/json`
- B-15 [API] `Binder` and `PathBinder` split with a silent fallback
- B-16 [API] Exported aliases to `internal/` types
- B-17 [PERF] `recordingReader` copies the entire body
- B-18 [API] `DefaultMultipartMaxMemory` is a mutable global
- B-19 [SECURITY] Body-size enforcement is middleware-dependent, not binder-enforced
- V-01 [BUG] `B`, `R`, and `V` aliases do not track reassignment
- V-02 [BUG/API] `Config.Validator` is dead, and the built-in validator cannot be used with it
- V-03 [API] No `Config.Binder` or `Config.Renderer`
- V-04 [BUG] `RenderAndValidate` fails for nil, scalars, maps, and non-struct slices
- V-05 [BUG] Invalid status codes panic; JSON bodies on 204/304 return errors after headers
- V-06 [BUG] Problem detail extensions can override core RFC fields
- V-07 [BUG] `AcceptsJSON` ignores `application/*` and is case-sensitive
- V-08 [CONSISTENCY] Two independent Accept header parsers
- V-09 [BUG] Custom validator registration can silently replace built-ins
- V-10 [BUG] Format validators disagree with their documentation
- V-11 [API] `Validate.Struct(nil)` returns a client-shaped validation error
- V-12 [CONSISTENCY] Validation error body shape has three variants
- V-13 [API] The generic error handler is hardcoded and bypasses the renderer
- V-14 [API] `Renderer` is a ten-method monolith with naming inconsistencies
- V-15 [DOCS] Docs claim customization that does not exist
- VA-01 [BUG] `unique` panics on unhashable elements
- VA-02 [BUG] Unexported embedded structs are skipped entirely
- VA-03 [BUG] Pointer embedded structs are mis-handled
- VA-04 [BUG] Custom `Validate() error` is skipped for non-addressable values
- VA-05 [BUG] No cycle or depth guard during recursive validation
- VA-06 [PERF] Validation traverses every nested value even without rules
- VA-07 [CONSISTENCY] Error field naming has no canonical form
- VA-08 [BUG] `each` on map values does not dereference pointers
- VA-09 [CONSISTENCY] Validator and binder use different default field naming
- VA-10 [DOCS] Validator docs drift
- O-01 [BUG] User type named `ProblemDetail` is overwritten
- O-02 [BUG] Types implementing `json.Marshaler` are documented as objects
- O-03 [BUG] Nullability in schemas does not match Go JSON encoding
- O-04 [CONSISTENCY/SECURITY] Hidden query binding, incomplete spec, and unconditional required body
- O-05 [BUG/API] Security requirements can reference undeclared schemes
- O-06 [BUG] Wrapping a typed handler hides it from `Collect`
- O-07 [API] Pointer request types are partially supported
- O-08 [API/CONSISTENCY] Status handling in typed handlers is unvalidated and inconsistent
- O-09 [CONSISTENCY] Component names are unstable across packages and registration order
- O-10 [CONSISTENCY] `hexcolor` schema constraint disagrees with the validator
- O-11 [CONSISTENCY] Partial validation-to-schema mapping has silent precedence
- O-12 [PERF] `Document.Handler` re-marshals the document on every request
- O-13 [DOCS] Problem detail schema is incomplete
- VR-01 [API] The middleware mutates the shared `*url.URL`
- VR-02 [BUG] Accept quality edge cases select the wrong outcome
- VR-03 [API] `group.Static` and `group.StaticDir` panic at runtime
- VR-04 [SECURITY/API] Version names are under-validated
- VR-05 [CONSISTENCY] Vendor media type rewriting drops parameters
- VR-06 [CONSISTENCY] Status choices and documentation disagree
- VR-07 [API] Root path rewriting is implicit
- P-01 [BUG] `LimitSkip` returns the raw per-page value while `Offset` applies defaults
- P-02 [BUG] Header and Link generation uses non-defaulted values and can panic on nil URL
- P-03 [PERF] Mutable global defaults race with requests
- P-04 [CONSISTENCY] Link header construction has edge behavior worth documenting
- S-01 [API] `Locker.Unlock` has no ownership token
- S-02 [DOCS] Storage contract omits concurrency, copying, and lifecycle rules
- S-03 [TEST] Storage has a single trivial test
- H-01 [CONSISTENCY] OpenAPI uses hardcoded media types and `httpx` lacks common constants
- H-02 [API] HMAC signed-URL query parameter names live in `httpx`
- R-01 [CONSISTENCY] `RoutePattern` reimplements ServeMux matching
- T-01 [API] `TemplateManager` is constrained and fails at init with a panic
- T-02 [BUG] `Render.Template` writes headers before executing the template
- X-01 [CONSISTENCY] Naming conversion has a known acronym defect and is duplicated
- X-02 [API] No structured request/response pipeline object
- X-03 [SECURITY] Error detail leakage policy is implicit
- X-04 [TEST] Tests do not run with `-race` in the default workflow for mutable globals

### B.3 Authentication, authorization, and security (report C, 112 findings)

- CC-1. Encoded-slash path filter bypass in every ExcludedPaths user
- CC-2. HMAC signature path canonicalization uses the decoded path
- CC-3. `config.Merge` cannot clear or disable non-zero defaults
- CC-4. DefaultConfig pointer and map aliasing
- CC-5. `OnSuccess` callbacks run before identity/claims are placed in the request context
- CC-6. Challenge headers are inconsistent
- CC-7. `ErrorHandler` shape and behavior differs by package
- CC-8. Path filters and `ExcludedFunc` are not offered consistently
- CC-9. Config mutation after construction is undocumented and unsafe
- CC-10. `any` context keys allow collisions, non-comparable keys, and runtime panics
- CC-11. Configuration failure mode is inconsistent: panic versus runtime 401
- CC-12. Pre-authentication request body reads and buffering
- CC-13. Package-level `AuthError` pointers are handed to custom handlers
- CC-14. Logger access is inconsistent
- CC-15. Module path and doc link sweep
- A-1. Static secrets are retained in the middleware closure in plaintext
- A-2. `OnSuccess` does not see the identity in context
- A-3. No challenge or failure hook
- A-4. Per-request scope cloning allocation
- B-1. No identity context, no OnSuccess, no ErrorHandler
- B-2. Docs omit TLS and precedence warnings
- B-3. Challenge uses `Header.Add`
- J-1. HS256 accepts tokens without `exp`, which are immortal and unrevocable
- J-2. `GenerateAccessToken` / `GenerateRefreshToken` silently fail to add claims for some map types
- J-3. `NormalizeClaims` accepts nil and never signals an unusable value
- J-4. Claims maps are aliased between the store, `IsRevoked`, `OnSuccess`, and the request context
- J-5. `Claims.Expiration()` disagrees with revocation parsing
- J-6. `RefreshTokenHandler` drops custom claims on every refresh
- J-7. Token responses lack `Cache-Control: no-store` and `Pragma: no-cache`
- J-8. Missing `WWW-Authenticate` and wrong status for missing required claims
- J-9. Access/refresh helpers do not share a `jti`, so logout may not revoke the access token
- J-10. Cookie helpers do not apply the documented SameSite default
- J-11. `Cookie.MaxAge` semantics differ between handler and helpers
- J-12. Store interface forces revocation, generation, and Close on every implementation
- J-13. `ConsumingStoreAdapter.Close` does not close the revocation store
- J-14. Logout can be forced cross-site when cookies use SameSite=None
- J-15. Token handlers: unbounded body, missing `Allow`, and ignored `ErrorHandler`
- J-16. Remaining HS256 and helper API issues
- H-1. Required headers are not bound to the signature
- H-2. `OptionalHeaders` is dead configuration
- H-3. Presigned URLs with `Content-Type` never validate
- H-4. `SetHeadersToSign` is ignored by `GenerateSignature` and therefore by `PresignURL`
- H-5. The credential timestamp is only indirectly bound, and the timestamp header is not verified
- H-6. Algorithm configuration is not validated and can silently use SHA-256
- H-7. Credential lookup contract and secret-length handling
- H-8. Access key IDs are not part of the signature
- H-9. Body hashing performance and pre-auth DoS
- H-10. Presigned HMAC params remain in the request URL
- H-11. Signer lifecycle and error details
- H-12. Replay protection is a time window only
- H-13. Test coverage gaps (hmacauth)
- C-1. Tokens are not bound to the authenticated session
- C-2. `form:` token lookup also accepts the token from the query string
- C-3. The 32-byte HMAC key requirement is not enforced
- C-4. Form and multipart parsing happen before validation, with large limits
- C-5. Custom token generators must reproduce the internal token format
- C-6. Rotating the token on every mutation breaks concurrent tabs and forms
- C-7. Less severe csrf findings
- C-8. Test coverage gaps (csrf)
- M-1. The CRL signature and issuer are not verified
- M-2. CRL reload does file I/O under the request-path mutex
- M-3. Reload change detection can miss a rewritten CRL
- M-4. `AllowUnverified` bypasses validity-period and identity checks
- M-5. API consistency in mtls
- M-6. Test coverage gaps (mtls)
- S-1. The URL scheme is not part of the signature
- S-2. Secret byte slices are aliased
- S-3. API consistency
- S-4. Query rewrite side effects and docs drift
- S-5. Test coverage gaps (signedurl)
- D-1. Hijacked connections are not excluded from finalization
- D-2. Buffering and double-writing large responses
- D-3. `SkipContentTypes` matching is case-sensitive
- D-4. Test coverage gaps (digest)
- O-1. `Vary: Origin` is missing when `AllowOriginFunc` is used with the default wildcard
- O-2. Preflight responses omit the request-method and request-header Vary tokens
- O-3. Wildcard plus credentials silently allows every origin with credentials
- O-4. `*` is not supported for methods or headers
- O-5. `AllowedOrigins` cannot be cleared, and origin matching has no normalization
- O-6. OPTIONS without `Origin` short-circuits to 204
- O-7. Docs drift and security guidance
- O-8. Test coverage gaps (cors)
- SH-1. HSTS gating trusts client-supplied forwarded-proto headers
- SH-2. Enabling HSTS silently enables `includeSubDomains`
- SH-3. Default CSP lacks `base-uri` and does not set `object-src` explicitly
- SH-4. The CSP nonce context key is `any` and is not validated
- SH-5. Header defaults conflict (X-Frame-Options versus CSP)
- SH-6. Docs drift (securityheaders)
- SH-7. Test coverage gaps (securityheaders)
- HO-1. `StrictPort` is silently ignored when `AllowedHosts` is empty
- HO-2. The documented wildcard host example does not work
- HO-3. Malformed Host values are accepted
- HO-4. Allowed host normalization and panic consistency
- HO-5. Test coverage gaps (host)
- R-1. `Forwarded` is read leftmost-to-rightmost, so a trusted proxy that appends can be spoofed
- R-2. `X-Real-IP` and `X-Forwarded` are trusted wholesale from a trusted peer
- R-3. Docs overclaim spoof resistance
- R-4. Test coverage gaps (realip)
- N-1. Only request ETag headers are deleted; response ETags survive
- N-2. Documentation drift
- N-3. Shared default map and the no-empty merge issue
- Q-1. Client-supplied request IDs are trusted, unbounded, and reflected
- Q-2. `ContextKey any` and variadic `Get`
- Q-3. Entropy and documentation mismatch
- Q-4. Test coverage gaps (requestid)
- T-1. `Config.TracerField` is ignored by `tracer.New`
- T-2. Default span names use the raw path, creating unbounded cardinality
- T-3. `ConfigWrapper.IsExcluded` is dead and inconsistent
- T-4. Incoming trace context is trusted, including the sampled flag
- T-5. `scheme` trusts `X-Forwarded-Proto`
- T-6. Status-code attribute is missing for implicit 200 and wrong for interim responses
- T-7. Test coverage gaps (tracer)

### B.4 Traffic, caching, resilience, and protocol middleware (report D, 159 findings)

- C1. [SECURITY][BUG][verified] Background refresh panic crashes the process
- C2. [BUG][verified] Foreground request joins a background refresh, blocks, then panics
- C3. [SECURITY][verified] `CacheAuthenticated` leaks user-specific responses
- C4. [BUG][verified] Invalidation leaves variants reachable, and the public API overpromises
- C5. [BUG][verified] Refresh that started before invalidation restores stale data
- C6. [SECURITY][BUG][verified] Preconditions are ignored on cache hits
- C7. [BUG][verified] `s-maxage` does not imply `proxy-revalidate`
- C8. [SECURITY][BUG][verified] Vary key uses only the first field value
- C9. [SECURITY][BUG][verified] Cache key uses the decoded URL path
- C10. [BUG][verified] Invalid `max-age` is ignored and treated as fresh
- C11. [API][SECURITY] Background refresh re-executes the whole handler chain
- C12. [PERF][BUG] Singleflight callbacks write the client response while holding the slot
- C13. [BUG] HEAD misses never generate ETag or Last-Modified
- C14. [BUG] `Cache-Status` overwrites existing members
- C15. [BUG] Dynamic response headers can be stored and replayed
- C16. [API][PERF] Explicit `MaxBodySize` zero or negative means unbounded
- C17. [API] `cacheStatusWriter` drops optional interfaces for unsafe methods
- C18. [DOCS][API] `CacheSetCookie` does not replay Set-Cookie
- C19. [API][CONSISTENCY] Store lifecycle is never managed
- C20. [API][DOCS] `Record.StoredAt` zero means "fresh forever" for custom stores
- C21. [API][DOCS] Legacy mode silently disables CachePrivate/CacheSetCookie
- I1. [BUG][verified] Oversized request bodies are truncated for the handler
- I2. [BUG][verified] `http.MaxBytesError` becomes 500 instead of 413
- I3. [SECURITY][BUG][verified] Idempotency key omits query string and host
- I4. [API][BUG][verified] Body hash in the key defeats fingerprint mismatch handling
- I5. [BUG][verified] Informational responses are forwarded twice and treated as final headers
- I6. [BUG] Record write and unlock use the request context
- I7. [BUG][API] The response is streamed before the record is persisted
- I8. [DOCS] Lock retry budget comment is wrong
- I9. [DOCS][API] Replay indicator is a de facto header
- I10. [API] Lock failure and store failure policies are implicit
- I11. [API][DOCS] Only 2xx responses are recorded
- R1. [BUG][verified] `MaxKeys: 0` evicts every entry instead of being unlimited
- R2. [SECURITY][PERF] Raw client keys are used as metric labels
- R3. [SECURITY][PERF] Key length is unbounded, enabling memory pressure and eviction
- R4. [API] `Store.CheckAndRecord` cannot report errors and does not receive config
- R5. [BUG][API] No validation of Rate or Window
- R6. [BUG] `Retry-After` truncates and can become zero
- R7. [DOCS][API] Standard headers mix draft revisions
- R8. [PERF] Eviction is O(n) under the store lock, and all three maps are allocated
- R9. [BUG] SSE detection requires an exact `Accept` header
- R10. [CONSISTENCY] Store lifecycle and configuration conventions differ
- CB1. [BUG][verified] `http.ErrAbortHandler` leaks a half-open slot forever
- CB2. [BUG][verified] Results are attributed to the current state, not the admission state
- CB3. [API] `GetState` and `Reset` are unreachable from the public API
- CB4. [SECURITY][PERF] Metric labels use client-controlled keys
- CB5. [API] No path include/exclude and no config validation
- CB6. [PERF][API] Eviction scans the ordered key list and can reset an open circuit
- B1. [SECURITY][BUG][verified] Evicting an in-use limiter bypasses the limit
- B2. [API][BUG] `StatusCode` is not validated
- B3. [PERF] Four limiter locks per admitted request for gauges
- B4. [CONSISTENCY] `MaxKeys` and other knobs differ in type from sibling packages
- L1. [BUG] A handler panic is recorded as a success and increases capacity
- L2. [SECURITY][BUG][verified] LRU eviction of a busy limiter bypasses the limit
- L3. [DOCS] Warm-up "never reduced" is contradicted by failed probes
- L4. [PERF] Window statistics allocate and sort under the limiter lock
- L5. [BUG] SSE detection requires an exact `Accept` value
- L6. [DOCS][API] Probes require high priority
- L7. [CONSISTENCY] `MaxKeys` semantics differ from cache/ratelimit/circuitbreaker
- T1. [BUG][verified] 103 is treated as the final status
- T2. [BUG] Timeout writes 504 after headers were committed by `Flush`
- T3. [BUG] Panics after the timeout is returned are silently swallowed
- T4. [PERF][SECURITY] Unbounded response buffering
- T5. [API][PERF] Handler goroutine survives the timeout
- T6. [API][BUG] No Duration/StatusCode validation
- T7. [BUG] `done` versus `ctx.Done` race at the deadline
- P1. [BUG][verified] Client q-values do not affect algorithm selection
- P2. [BUG] `q=0.0000` is accepted and `identity;q=0` is not handled
- P3. [BUG][verified] `Flush` before `WriteHeader` sends compressed bytes unannounced
- P4. [BUG][verified] 103 commits the writer state, swallowing the final status
- P5. [BUG] `deflate` emits raw DEFLATE instead of zlib
- P6. [BUG] Content type matching is case-sensitive and does not trim, 205 is compressed
- P7. [API][BUG] Invalid compression Level silently disables compression
- P8. [PERF] HEAD leaks pooled encoders and unused encoders retain the ResponseWriter
- P9. [DOCS][PERF] `Vary: Accept-Encoding` is only added when compressing
- P10. [API] `SetEncoder` is not safe after the middleware is in use
- P11. [DOCS] Package docs advertise built-in Brotli and zstd
- E1. [BUG][verified] Streaming `Flush` generates an ETag for only the prefix
- E2. [BUG] `If-Match` uses weak comparison
- E3. [SECURITY][BUG] `If-Match` is evaluated after the handler mutates state
- E4. [BUG] 412 responses keep the body's Content-Length
- E5. [BUG] Range handling is incomplete and uses weak If-Range comparison
- E6. [BUG] HEAD responses without a handler-written body never get an ETag
- E7. [PERF] Production buffers are not pooled and the pool is effectively dead
- E8. [DOCS] Package docs claim MD5 is the default
- E9. [CONSISTENCY] Conditional-request logic is duplicated between etag and cache
- N1. [BUG][DOCS][verified] `contenttype` does not support wildcards
- N2. [BUG] `identity` is rejected as a Content-Encoding by default
- N3. [DOCS][API][CONSISTENCY] `contentcharset` has stale docs and no path controls
- N4. [API] `contentcharset` emits `Accept-Post` with a charset parameter
- N5. [DOCS] `contenttype` only advertises the first allowed type in `Accept-Post`
- N6. [BUG][verified] `mediatype` accepts `q=0` and ignores q ordering
- N7. [BUG][verified] Empty `AllowedTypes` disables all other features
- N8. [BUG] The negotiated type can be a wildcard
- N9. [DOCS][API] Non-standard `Accept` response header on 406/415
- N10. [API] `ValidateContentType` allows a missing Content-Type
- PR1. [API] `Applied()` defaults to claiming every present preference
- PR2. [DOCS] Known preferences with invalid values are dropped, not reported
- RL1. [BUG][verified] Oversized request bodies are truncated for the handler
- RL2. [SECURITY][BUG][verified] Request logging bypasses `requestbodysize` and feeds truncated bodies to idempotency
- RL3. [BUG][verified] `MaxBodySize: 0` captures the entire response
- RL4. [SECURITY] Sensitive-field masking only works for JSON object/array bodies
- RL5. [SECURITY][verified] Truncated JSON skips masking entirely
- RL6. [BUG][SECURITY][verified] Masking corrupts JSON numbers and formatting
- RL7. [BUG][DOCS][verified] `FieldClientIP` is defined and defaulted but never emitted
- RL8. [SECURITY] Default fields log full URI with query and Referer
- RL9. [API][BUG][verified] A partial Config silently disables `LogErrors`
- RL10. [CONSISTENCY][DOCS] `IncludedPaths` only controls body logging
- RL11. [BUG][API] Requests that panic are never logged
- RL12. [PERF] Capture copies a full large write before truncating, masking allocates whole bodies
- RL13. [API][CONSISTENCY] Logger is required; path conflict panics via the logger
- RB1. [BUG][UNVERIFIED] The custom writer hides `requestTooLarge` from `MaxBytesReader`
- RB2. [PERF] No early rejection based on Content-Length
- RB3. [API] The rejection metric only fires when something writes 413
- RC1. [BUG][verified] A 500 body is appended to an already-committed response
- RC2. [BUG] Handler-set framing headers survive into the 500 response
- RC3. [BUG] Upgrade detection is case-sensitive and incomplete
- RC4. [API] `StackSize` is not validated
- RC5. [CONSISTENCY] Request ID comes only from the request header
- RP1. [BUG][verified] `HealthCheckTimeout: 0` marks every backend unhealthy
- RP2. [BUG][DOCS] `Backend.Weight` is ignored
- RP3. [API][CONSISTENCY] Unique `New` signature and no `DefaultConfig` merge
- RP4. [DOCS] Package and site docs describe fields that do not exist
- RP5. [BUG][DOCS] No healthy backend returns 502, docs say 503
- RP6. [API] Default error handler is plain text, unlike the rest of the framework
- RP7. [SECURITY] Target URL userinfo can leak into metric labels
- RP8. [API] Target URLs are not validated at construction
- RP9. [PERF][API] Health checks allocate a client per check and ignore proxy configuration
- RP10. [BUG][PERF] Minor selection and cleanup issues
- ST1. [DOCS] Config comment contradicts the implementation and its test
- ST2. [API] `MaxBufferSize: 0` means unlimited, but the docs only mention negative
- ST3. [PERF] Buffering stacks with other body-capturing middleware
- ST4. [BUG][UNVERIFIED] The writer mutex is released before the non-thread-safe buffer write
- U1. [BUG] `setheader` uses the last config argument instead of the first
- U2. [DOCS][CONSISTENCY] `setheader` advertises `ExcludedPaths` that do not exist
- U3. [DOCS] `trailingslash` docs use an API that does not exist
- U4. [SECURITY][API] Default 301 redirect changes methods for non-GET requests
- U5. [BUG][API] Unknown actions silently pass through and redirect codes are unvalidated
- U6. [API] `trailingslash` cannot be excluded per path and does not maintain `RawPath`
- U7. [SECURITY][API] `value` encourages string context keys and panics on nil request
- EH1. [BUG][CONSISTENCY][verified] First-party writers mishandle 103
- EH2. [SECURITY] Link values are not validated or escaped
- EH3. [DOCS] Header persistence on the final response is intentional but under-documented
- IN1. [BUG][API] `singleflight.Do` has no context, uses `any`, and permits `nil` results
- IN2. [API][CONSISTENCY][verified] `config.Merge` cannot express explicit zero or empty
- IN3. [SECURITY][API] `storage.Locker.Unlock` cannot verify ownership
- IN4. [API][CONSISTENCY] Duplicated storage adapters, codecs, and config types
- IN5. [API] `rwutil.ResponseBuffer` treats a non-positive `MaxBodySize` as unlimited
- IN6. [BUG] `ResponseBuffer.Hijack` does not record that the response was hijacked
- IN7. [API] Path configuration panic semantics and `OriginalPath` decoding
- IN8. [SECURITY][PERF] The metrics registry has no cardinality guard
- IN9. [DOCS] `problem.AcceptsJSON` is a good model to reuse
- X1. [CONSISTENCY] Constructor signatures
- X2. [CONSISTENCY] Optional scalar and collection semantics
- X3. [CONSISTENCY] Path filtering
- X4. [CONSISTENCY] Rejection responses and headers
- X5. [CONSISTENCY] Storage interfaces
- X6. [CONSISTENCY] Logging
- X7. [CONSISTENCY] Enum validation and fallback

### B.5 Support packages and extensions (report E, 116 findings)

- M1. [BUG, high] Duplicate metric names across types create invalid exposition
- M2. [BUG, high] Cardinality eviction orphans live handles and corrupts gauges
- M3. [CONSISTENCY, low] Eviction is described as both FIFO and LRU
- M4. [BUG, high] Data race in metrics middleware custom-label initialization
- M5. [BUG, medium] `Counter.Add` truncates fractions and ignores negative values silently
- M6. [BUG, medium] Gauge "rounded to nearest 0.001" is actually truncated
- M7. [BUG, medium] Histogram sum and bucket handling break on negative and NaN observations
- M8. [API, high] Registry API cannot carry HELP text and ignores label mismatches
- M9. [BUG, low] Label keys are joined with NUL and values containing NUL corrupt labels
- M10. [API, medium] `metrics.Config` mixes server and middleware settings; `NewMiddleware` ignores half of them
- M11. [API, medium] `Server.Metrics()` returns nil while `SafeRegistry` exists
- M12. [API, medium] `Collector` has no registry or context and cannot supply HELP or metrics directly
- M13. [BUG, low] `RegisterCollector(nil)` panics on scrape; `UnregisterCollector` can panic on uncomparable types
- M14. [CONSISTENCY, low] Metrics middleware observations are incomplete and panic status can overwrite a committed status
- M15. [CONSISTENCY, low] Exposition metadata is auto-generated and not versioned
- M16. [TEST, medium] Metrics tests miss the failure modes above
- H1. [API, medium] Probes cannot be disabled, and passing an empty endpoint silently keeps the default
- H2. [API, medium] `New` is coupled to `*zh.Server`
- H3. [DOCS, low] "Implements Kubernetes probe conventions" overstates the default behavior
- H4. [TEST, low] No tests for duplicate endpoints, HEAD, or metric exclusion
- P1. [SECURITY, high] Disabled profiles remain reachable through the index handler
- P2. [BUG, medium] `Prefix` ending in `/` panics at registration
- P3. [SECURITY, high] Crypto failure falls open to a hardcoded password
- P4. [SECURITY, low] Basic auth password comparison is not constant time
- P5. [SECURITY, medium] A partial `AuthConfig` silently creates an account with an empty password
- P6. [SECURITY, medium] The localhost allowlist is ineffective behind a same-host reverse proxy
- P7. [API, medium] pprof has no separate admin server or listener option
- P8. [DOCS, medium] The docs list an `allocs` endpoint that is not explicitly registered, while disabled profiles are documented as toggles
- P9. [CONSISTENCY, low] Duplicated adapter/auth wrappers and an unreachable proxy path
- P10. [TEST, medium] No tests for disabled-profile bypass, prefix normalization, partial auth, or proxy behavior
- P11. [CONSISTENCY, low] Documentation dereferences `pp.Auth` unconditionally
- S1. [API, high] `Provider` returns `Connection`, but `Hub` and `Broadcaster` require the concrete `*SSE`
- S2. [BUG, high] `WithReplay` commits a 200 response before validating replay prerequisites
- S3. [BUG, high] Hub-initiated close does not unblock the handler
- S4. [BUG, medium] Replay is not atomic with hub registration, so events can be lost or duplicated
- S5. [BUG, medium] TTL is enforced only on `Store`, so `Replay` can return expired events
- S6. [CONSISTENCY, low] `Connection: keep-alive` is a connection-specific header and is invalid in HTTP/2 and HTTP/3
- S7. [API, low] `setupResponse` detects "headers already sent" via Content-Type and treats no-op flush as streaming
- S8. [CONSISTENCY, low] `Event.Data` is retained by reference in replay storage and broadcasts
- S9. [PERF, medium] Broadcasts are synchronous and can block for `ceil(N/64) * WriteTimeout`
- S10. [CONSISTENCY, low] Exported hook fields on `Hub` are read without synchronization
- S11. [API, low] The zero value of `Hub` panics
- S12. [CONSISTENCY, low] Event framing is duplicated in `SSE.Send` and `Writer.WriteEvent`
- S13. [DOCS, medium] SSE docs configure a provider but then bypass it; the replay example ignores errors
- S14. [TEST, medium] SSE tests miss the commit-before-error, handler-leak, TTL, and race-order cases
- T1. [BUG, high] Incoming W3C trace context is not used as the parent span
- T2. [API, high] `SpanFromContext` returns nil, and the docs dereference it unconditionally
- T3. [CONSISTENCY, medium] `NoopTracer.Start` violates the documented context contract
- T4. [API, medium] Span options are a closed interface that third-party adapters cannot extend
- T5. [CONSISTENCY, low] Tracing middleware attributes and docs have small correctness gaps
- T6. [TEST, medium] No test asserts trace propagation into the span
- L1. [BUG, high] `DefaultLogger` level and colorize setters race with logging
- L2. [BUG, medium] `SetGlobalLogger(nil)` makes the global logger nil and panics on first use
- L3. [BUG, high] The global logger is process-wide, so multiple servers share the last logger
- L4. [CONSISTENCY, medium] `NoopLogger.Fatal` does not exit, contrary to the interface contract
- L5. [BUG, low] `StdLogger(nil)` returns a logger that panics on first write
- L6. [CONSISTENCY, low] Colorization is enabled based on environment variables, not on a TTY
- L7. [SECURITY, low] Default logger writes unescaped field values
- L8. [API, medium] The `Logger` interface forces Panic, Fatal, and WithContext on every adapter
- L9. [CONSISTENCY, low] `DefaultLogger.WithContext` returns the same instance and ignores the context
- L10. [API, medium] The default logger cannot be constructed with a writer, level, or format
- L11. [TEST, medium] Logger tests do not cover concurrency, TTY behavior, or nil adapters
- Z1. [BUG, high] `Assert` without a testing object silently swallows every failure
- Z2. [TEST, high] Assertion failures are attributed to `zhtest` source lines, not the caller
- Z3. [BUG, high] JSON comparisons treat different types as equal
- Z4. [BUG, high] Numeric equality converts everything to float64, losing integer precision
- Z5. [BUG, medium] `AssertGreater`/`AssertLess` wrap large uint64 values
- Z6. [BUG, medium] `AssertWithin` silently passes non-numeric inputs
- Z7. [API, medium] `Assertions.fail` continues after failure, and `AssertWith` accepts only `*testing.T`
- Z8. [CONSISTENCY, low] `IsProblemDetail` requires an exact Content-Type
- Z9. [SECURITY, high] HTTP fixture recording stores credentials and cookies without redaction
- Z10. [API, medium] Fixture response comparison ignores a fixed header list only and cannot be configured
- Z11. [API, medium] `RequestBuilder` cannot set Host, RemoteAddr, or context
- Z12. [API, low] `WithJSON` errors surface only if the handler reads the body
- Z13. [API, low] `Client` does not follow redirects and mutates the caller's request
- Z14. [API, medium] Golden files are hardcoded to `testdata` and honor any user `-update` flag
- Z15. [BUG, low] `HasTitle` contains a dead duplicate check and does not handle whitespace or attributes
- Z16. [DOCS, medium] Non-existent `ContainsElement` in the `AssertTemplateWith` example
- Z17. [TEST, medium] zhtest cannot record hijacked or streaming responses, and its own tests rely on silent assertions
- Z18. [CONSISTENCY, low] `AssertIsType` unwraps only the expected pointer type
- E1. [BUG, medium] `Send` silently does nothing after the response is committed
- E2. [SECURITY, medium] `Link.String` does not validate or escape values, allowing link injection
- E3. [DOCS, low] The RFC attribution for keeping headers on the final response is imprecise
- E4. [TEST, low] No tests for middleware interaction or post-commit sends
- X1. [API, high] `autocert.Manager` requires `Hostnames()`, so x/crypto/autocert.Manager does not satisfy it
- X2. [DOCS, high] Root and extensions docs show autocert examples that cannot compile
- X3. [DOCS, medium] `ServerWithAutocert` comment falsely claims quic-go implements it
- X4. [API, medium] `ServerWithTLSConfig` is duplicated and quic-go does not implement it
- X5. [CONSISTENCY, medium] WebTransport has no graceful shutdown
- X6. [API, medium] QUIC interfaces require certificate file paths
- X7. [API, high] WebSocket raw message types are `int`, but the constants are typed `MessageType`
- X8. [API, medium] `Connection` is shaped for gorilla-style blocking libraries
- X9. [CONSISTENCY, low] Close-error helpers only recognize zerohttp's own error type
- X10. [DOCS, medium] The root WebSocket example returns an error after a successful upgrade
- X11. [DOCS, low] Malformed field comment in `ExtensionsConfig`
- X12. [BUG, medium] Empty hostnames or certificate warm-up timeout can leave HTTP/3/WebTransport goroutines blocked forever
- X13. [API, medium] QUIC startup failures are not propagated
- X14. [DOCS, low] Sharing one HTTP/3 server between the HTTP3 and WebTransport extensions is not documented as unsupported
- X15. [CONSISTENCY, trivial] Filename typo `webstransport.go`
- X16. [TEST, medium] Extension interfaces have no tests
- D1. [DOCS, high] v2 import path migration is incomplete by design, with many hardcoded old paths
- D2. [DOCS, medium] Several package doc examples do not compile
- D3. [DOCS, medium] Metrics docs omit the auto-exclusion caveat
- D4. [DOCS, low] Metrics path-label behavior is described more absolutely than it is
- D5. [DOCS, low] SSE docs bypass the provider and hide API composition problems
- D6. [DOCS, low] Trace docs overclaim propagation and dereference a possibly nil span
- D7. [DOCS, low] Healthcheck docs imply active readiness checks
- D8. [DOCS, low] pprof docs security guidance is unsafe behind a same-host proxy
- D9. [CONSISTENCY, low] Mutable `DefaultConfig` globals across support packages
- D10. [CONSISTENCY, low] Package doc claims versus implementation drift in small places
- V1. [API, high] Unify the "optional capability" extension pattern
- V2. [API, medium] Decide the fate of global state in v2
- V3. [API, medium] Split support-package APIs into server-facing and handler-facing halves
- V4. [DOCS, medium] Add executable documentation to CI
- V5. [TEST, medium] Add race, contract, and exposition-parser tests
- V6. [DOCS, low] Go version and package features must be documented for v2

### B.6 Contrib, config, and module topology (report F, 147 findings)

Report F covered every module, the config package, Redis stores, SSE Redis, JWX, adapters, OTel, compression, extensions, examples, docs, CI, release, tags, and workspaces. The highest-impact items are expanded in section 5.9. The entries below are the report's complete bulleted finding set, in report order, with IDs F1 to F147 assigned for reference. File references are retained. Each entry keeps the finding description; the report's impact and v2 recommendation text is summarized in sections 5.9 and 6. The Huma and zerolog adapters are dropped in v2, so findings F88 to F96 are retained for the audit record but require no migration work.

- F1 [BUG] `config/config.go:597-651`, `config/config.go:690-736`, `config/config.go:584-593`: The documented environment forms are not honored by the generic getters. With `APP_TAGS=a,b`, `GetSlice[string]("tags")` returns `["a,b"]`; with `APP_INTS=1,2`, `GetSlice[int]("ints")` returns `[]`; `GetStringMap[string]("labels")` returns nil; `GetStringSlice` with `APP_TAGS=["a","b"]` returns `["[\"a\"", "\"b\"]"]`.
- F2 [BUG] `config/config.go:490-540`, `config/config.go:653-660`: `GetValue` discards every cast error and converts with `reflect.Value.Convert`, which wraps.
- F3 [BUG] `config/config.go:448-466`: File selection is inconsistent and can pick the wrong file. Implicit search delegates to viper, which probes every supported extension in order (`json` before `toml`), so a directory containing `config.json` and `config.toml` fails startup with "toml: invalid character" even though `WithConfigType("toml")` is set.
- F4 [BUG] `config/register.go:50-120`, `config/unmarshal.go:39-125`: Recursive pointer struct types cause unbounded recursion and a hang. `type Node struct { Child *Node }` hangs `Register` and `Unmarshal` (verified with 8s and 10s timeouts; no error, no stack output before timeout).
- F5 [BUG] `config/register.go:77`, `config/unmarshal.go:43`, `config/unmarshal.go:71`: `time.Time` is excluded from traversal but also from registration and env binding, so it is silently zeroed.
- F6 [BUG] `config/config.go:405-423`, `config/config.go:160-162`: Case-insensitive key collisions are silent. Registering `Root.Key` and `root.key` with different defaults made both getters return the second default, because viper folds keys to lower case while `l.specs` stays case-sensitive.
- F7 [API] `config/config.go:181-218`, `config/config.go:296-403`, `config/config.go:405-423`: Flag registration can panic instead of returning an error. Calling `Value("x", "a", ...)` and then `Value("x", "b", ...)` panics with `flag redefined: x` because pflag registration happens before `bind` can report the duplicate key.
- F8 [API] `config/config.go:123-135`, `config/config.go:160-162`, `config/config.go:129`: `New("")` is accepted and produces an empty env prefix, `_CONFIG` lookup, and `/etc//`.
- F9 [API] `config/config.go:173`, `config/config.go:19`, `config/config.go:165`: The public API exposes `*viper.Viper` and `*pflag.FlagSet` and returns the raw `any` from `Get`, so viper semantics (case folding, weak typing, defaults, env precedence) leak into user code and become hard to replace.
- F10 [API/CONSISTENCY] `config/config.go:77-93`, `config/config.go:181-218`, `config/config.go:371-403`, `config/register.go:138-253`: Type support is inconsistent. `Value` collapses int8/int16/int32 to pflag `Int` and uint8/uint16/uint32 to `Uint`, so values can overflow and be truncated.
- F11 [API] `config/register.go:29-48`, `config/register.go:303-318`: Untagged struct fields produce capitalized flag names. A field `Server.Addr` with no tags registers `--Server-Addr`, not `--server-addr`, because `fieldFlag` only rewrites dots and underscores.
- F12 [API] `config/config.go:431-481`, `config/config.go:760-765`: Missing features that matter in production: no strict unknown-key mode (typos in the file are ignored), no "require a config file" option (a missing searched file is always ignored), no config-file permission check/warning for secrets, no `WithConfigFile` option (only flag/env), no append-search-path option, and no shorthand flags.
- F13 [SECURITY] `config/unmarshal.go:141-169`: `parseMapEnv` includes the raw environment value in its error (`%q`), so a malformed secret in a map-shaped env var is written to logs.
- F14 [DOCS] `README.md`, `config/doc.go:26`, `config/doc.go:61-62`, `docs/content/docs/config.md:105-123`, `docs/content/docs/config.md:137-143`: The docs overstate and understate behavior: the README says maps with scalar values support flags, but only string/int/int64 maps do; it also says "other slices of scalar elements" have no flags, while `register.go:138-253` registers flags for []bool, []int, []int32, []int64, []uint, []float32 and []float64; `doc.go:62` says "every supported scalar field and for string slices" while lines 12-18 list more; the primary `doc.go` example uses the deprecated `GetString`; the docs present comma/JSON env syntax as general although only `Unmarshal` implements it; typed methods are still described as "removed in the next major" when v2 is that major.
- F15 [TEST] `config/*_test.go`: Coverage is 96.6%, but the untested paths are exactly the risky ones: generic getters with env, JSON env through getters, numeric overflow, recursive types, duplicate flags, wrong-extension search, case/env collisions, time.Time, empty app names, and repeated `Load`.
- F16 [API/TOPOLOGY] Go requires a `/vN` suffix for major version N >= 2. Tagging `v2.0.0` on `go.zerohttp.dev/zerohttp` or on any `go.zerohttp.dev/contrib/...` path without `/v2` is rejected by the module proxy ("module path must match major version").
- F17 [CONSISTENCY] `go.mod:3`, `go.work:1`, `docs/go.mod:3`, `go.mod:3`: The root module declares `go 1.25.0`; every library and example module declares `go 1.27.0`; the docs module declares `go 1.27.4`; `go.work` declares `go 1.27.0`.
- F18 [CONSISTENCY] `go.mod`: Every module requires zerohttp v1.7.0 except `sse/redis` and `examples/sse/redis`, which require v1.9.1.
- F19 [API/TOPOLOGY] `go.mod`: This is a large maintenance surface: 957 lines of go.sum, five `rm go.work` steps across four workflows, a release for each module, and many dependency pins to keep aligned.
- F20 [API] `go.work`, `go.work.sum`, `.github/workflows/{test,lint,codeql,release}.yaml`: A committed `go.work` replaces core with `../zerohttp`, a sibling checkout that does not exist in CI or in a fresh clone.
- F21 [API] `middleware/{cache,compress,idempotency,jwtauth,ratelimit,tracer}/shim.go`, `storage/shim.go`: Seven deprecated forwarding modules duplicate the leaf modules, add tags and release jobs, and have subtle default-copy differences (for example the shims copy `DefaultConfig` into a mutable var while the leaves already apply defaults, so mutating one does not affect the other; the storage shim exposes no default var at all).
- F22 [API] `go.mod:1`, `doc.go`: The root module has no tags, is not importable through a versioned `go get`, and contains only package documentation.
- F23 [CI/RELEASE] `.github/workflows/release.yaml:63`: The release workflow hardcodes `expected="module github.com/alexferl/zerohttp-contrib/$module"`.
- F24 [CI] `.github/workflows/test.yaml:25,52,146`, `Makefile:29,64`: The test matrix excludes examples and docs, and uses `gotest.tools/gotestsum@latest` (also in the Makefile), while the release workflow pins v1.13.0.
- F25 [CONSISTENCY] Backend packages reuse core package names: `middleware/cache/redis` is `package cache`, `middleware/compress/brotli` is `package compress`, `storage/redis` is `package storage`, and `middleware/jwtauth/jwx` is `package jwtauth`.
- F26 [API] Sixteen example modules, each with its own go.mod, go.sum and replace directives, none tagged, none released, and the config example's config.toml is not tracked (section 8).
- F27 [DOCS/API] `README.md`, `docs/content/docs/_index.md`: Both say each directory is an independent module and describe the shim modules as still available.
- F28 [BUG] `storage/redis/redis.go:115-147`, `middleware/idempotency/redis/store.go:143-168`, `docs/content/docs/storage/redis.md:44`: Distributed locks use a constant value `"1"` and release with a plain `DEL`. Core `storage.Locker` explicitly says a plain DELETE is not safe because the TTL may have expired and another holder may own the lock.
- F29 [BUG] `middleware/cache/redis/store.go:46-54,99-133`, `middleware/idempotency/redis/store.go:53-58,125-141`: The leaf stores use private JSON schemas (`status_code`, `last_modified`, `vary_headers`, `stored_at`, `created_at`), while core `cache.NewStorageAdapter` and `idempotency.NewStorageAdapter` marshal the core records directly and therefore emit Go field names (`StatusCode`, `StoredAt`, `CreatedAt`, ...).
- F30 [BUG] `middleware/ratelimit/redis/store.go:60,66`: Token bucket reset math is wrong: `reset = now + ceil((1 - tokens) / refillRate * 1000)`.
- F31 [BUG] `middleware/ratelimit/redis/store.go:49`: The token bucket key TTL is set only at creation (`EXPIRE ceil(capacity/refillRate)`), and is never refreshed on later writes.
- F32 [BUG/SECURITY] `middleware/ratelimit/redis/store.go:219-223,243-247,275-285`: All three algorithms fail open on any Redis or script error and return a fabricated `rate-1` remaining value.
- F33 [BUG] `middleware/idempotency/redis/store.go:75-76,149-153`: `New` treats a negative `LockTTL` as set because it checks `!= 0`, and go-redis omits the expiry when TTL is negative.
- F34 [BUG/CONSISTENCY] `storage/redis/redis.go:101-103`, `middleware/cache/redis/store.go:133`, `middleware/idempotency/redis/store.go:140`: For `ttl <= 0`, go-redis sends SET with no expiry, so values persist forever. Core memory stores treat a non-positive TTL as immediately expired.
- F35 [SECURITY] `middleware/cache/redis/store.go`, `middleware/ratelimit/redis/store.go:197-215`, `middleware/idempotency/redis/store.go:95-104`: There is no cap on key cardinality or key length. Query strings, attacker-controlled rate-limit keys, and long `Idempotency-Key` headers create unbounded Redis keys; the memory stores have `MaxEntries`/`MaxKeys` but the Redis stores have no equivalent.
- F36 [SECURITY/API] `middleware/cache/redis/store.go:33-36`, `middleware/idempotency/redis/store.go:38-42`, `middleware/ratelimit/redis/store.go:138-140`: Default namespaces are empty for cache and idempotency, and `ratelimit:` is shared by every default Store.
- F37 [SECURITY, low] `storage/redis/redis.go:80-83`: Lock keys append `:lock` in the same namespace as data. A data key equal to another key's lock name overwrites the lock.
- F38 [SECURITY, core] `middleware/idempotency/idempotency.go:89`, `middleware/idempotency/redis/store.go:87-97`: The idempotency key is composed by raw `":"` concatenation of header, method, path and body hash, which is not injective.
- F39 [CONSISTENCY] `middleware/ratelimit/redis/store.go:90-95,219,275`: All algorithms use the caller-supplied `now`. Sliding-window scores and token refill therefore depend on each instance's clock; skewed instances under- or over-count and produce bad reset times.
- F40 [API/PERF] `middleware/ratelimit/redis/store.go:20-30,219,243,275`: The `Client` interface requires seven command methods (`ZRemRangeByScore`, `ZCard`, `ZRangeWithScores`, `ZAdd`, `Expire`, `Incr`, `ExpireNX`) that the implementation never calls; only `Eval` and `Close` are used.
- F41 [API] `middleware/ratelimit/redis/store.go:116-195`, `docs/content/docs/middleware/ratelimit/redis.md:53`: The Redis Store enforces its own Rate/Window/Algorithm, while the middleware has a separate Config.
- F42 [API] `middleware/cache/redis/store.go:64-77`, `middleware/ratelimit/redis/store.go:164-195`, `middleware/idempotency/redis/store.go:68-85`, `storage/redis/redis.go:55-70`: Config merging uses manual zero-as-unset checks: an explicit empty prefix or zero timeout cannot be represented, negative Rate/Window are accepted (negative Window makes the token bucket allow everything), nil clients are accepted and panic on first use, and constructors return no error.
- F43 [API/CONSISTENCY] `storage/redis/redis.go:72-78`, `middleware/cache/redis/store.go:80-85`, `middleware/idempotency/redis/store.go:88-93`, `middleware/ratelimit/redis/store.go`: Prefix semantics differ: storage and ratelimit concatenate the prefix raw, cache and idempotency insert `:`.
- F44 [CONSISTENCY] `Close`: Every store closes the Redis client it was given. Sharing one client across cache, idempotency, ratelimit and storage means closing one store breaks the others; after `Store.Close`, a caller-owned client is unusable.
- F45 [API] `middleware/{cache,idempotency,ratelimit}/shim.go`, `storage/shim.go`: The shims copy defaults into mutable package vars and inject them when no config is passed, while the leaves already apply defaults; mutating a shim default and calling `NewRedisStore(Config{})` produces different results.
- F46 [BUG, core] `/Users/alex/dev/go/zerohttp/middleware/idempotency/idempotency.go:91-104,151-174`: Core performs Get then Lock with no re-Get after acquiring the lock, so a response stored between the two calls is overwritten.
- F47 [DOCS] `docs/content/docs/storage/redis.md:44`, `docs/content/docs/middleware/idempotency/redis.md:46`, `docs/content/docs/middleware/ratelimit/redis.md:57`, `docs/content/docs/storage/redis.md:54`: False claims: storage locks use a token (they do not); the idempotency store implements `zerohttp/storage.Locker` (it does not; `Lock` has no TTL parameter); ratelimit keys expire after their window (token bucket resets to full); the cache store exists because these modules "use Lua scripts" (cache does not).
- F48 [TEST] `middleware/ratelimit/redis/store_test.go:100-108,312-338`, `middleware/cache/redis/store_test.go:141-255`, `storage/redis/redis_test.go:15-64`, `middleware/idempotency/redis/store_test.go:248-274`: Ratelimit tests mock `Eval` and never execute the scripts, so the token-bucket bugs and TTL behavior are untested.
- F49 [BUG] `sse/redis/replayer.go:283-345`: Replay chases the live tail: each page uses stop `+` and advances start to the last seen ID, so entries appended during replay are pulled into replay.
- F50 [BUG] `sse/redis/broadcaster.go:942-950,1168-1211`: The replay dedup tracker is local to `WithReplay` and discarded at resume. A Pub/Sub message for an already replayed event that is still queued in go-redis is processed after the batch-empty check and after hub registration, so it is delivered live.
- F51 [BUG/SECURITY] `sse/redis/broadcaster.go:821-857`, `sse/redis/replayer.go:36-41,304-309`: `WithReplay`'s topics variadic is used only for live subscriptions; `Replayer.Topic` is independent and never validated against it.
- F52 [BUG] `sse/redis/broadcaster.go:644-651,668-695,698-702`: `reconcile` clears retry state whenever `applySubscription` returns nil, including the no-op path `want == appliedSubs[topic]`.
- F53 [BUG] `sse/redis/replayer.go:266-289`: A valid `Last-Event-ID` older than retained history is accepted and `XRANGE` starts at the oldest entry; the gap is never signaled, so the client silently loses events.
- F54 [BUG, UNVERIFIED] `sse/redis/broadcaster.go:904-906,681`: `holdForReplay` calls `reconcile`, but go-redis `PubSub.Subscribe` returns after writing the command, not after the server confirms it.
- F55 [BUG/PERF] `sse/redis/broadcaster.go:1100-1115,1168-1211`, `sse/redis/broadcaster.go:785-786,808-809`: The single Pub/Sub reader calls `handle` then local fan-out synchronously, blocking on local writes for up to `ceil(N/64)*WriteTimeout`.
- F56 [PERF] `sse/redis/replayer.go:158-167,283-312`, `sse/redis/broadcaster.go:928-931`: A replay page is 32 entries times up to 1 MiB (about 32 MiB transient per reconnecting client).
- F57 [PERF] `sse/redis/broadcaster.go:1172-1203`: Every inbound and outbound event takes `b.mu`, iterates the full held map, and sets the replay-buffer gauge even when no connection is catching up.
- F58 [SECURITY] `sse/redis/replayer.go:268-279`: `Last-Event-ID` is untrusted input. Any invalid value, including `0-0`, triggers replay of up to `MaxLen` entries (default 1000 times up to 1 MiB), with no rate limit or concurrent replay cap.
- F59 [SECURITY/DOCS] `sse/redis/broadcaster.go:124-132`, `sse/redis/replayer.go:71-76`: Default `ChannelPrefix "sse:"` and `StreamKey "sse:events"` are not namespaced per app.
- F60 [SECURITY/DOCS] `sse/redis/broadcaster.go:1058-1060,793-810`: Topic strings are trusted config input used verbatim as Redis channel suffixes. If an app derives topics from requests, a client can publish or subscribe across tenants.
- F61 [API] `sse/redis/broadcaster.go:486-490`: `New` returns no error and no readiness signal. A failed initial SUBSCRIBE (sticky PubSub error or dead Redis) surfaces only later through `OnError`/`ChannelCloses`; `reconcile` does not manage the global channel.
- F62 [API] `sse/redis/broadcaster.go:410-450`, `sse/redis/replayer.go:20-22`: The zero-value merge pattern cannot express explicit zeros: `ChannelPrefix ""` cannot be configured (it still becomes `"sse:"`), and timeouts/size limits cannot be set to zero.
- F63 [CONSISTENCY] `sse/redis/replayer.go:268-279`, `sse/replayer.go:91-99`: Invalid `Last-Event-ID`: the core memory replayer returns an error and `WithReplay` fails; the Redis replayer replays retained history and continues.
- F64 [CONSISTENCY] `sse/redis/broadcaster.go:853-864,970-980`: Replayed and catch-up events bypass `Config.MaxEventBytes`, so a custom core replayer can send arbitrarily large events.
- F65 [CONSISTENCY/DOCS] `sse/redis/broadcaster.go:1086-1098`, `sse/redis/replayer.go:249-257`: Stream IDs define a total order, but Pub/Sub delivery across publishers does not.
- F66 [DOCS] `docs/content/docs/sse/redis.md:62,115-126,148`: The docs say the broadcaster's `OnError` receives invalid `Last-Event-ID` values (it is the replayer's), the multi-topic example omits the replayer-scoping caveat, and `MaxLen` being stream-wide (a hot topic evicts other topics) is not documented.
- F67 [TEST] `sse/redis/integration_test.go:379-466`, `sse/redis/soak_test.go:139-151,186-213`, `sse/redis/broadcaster_replay_test.go`, `sse/redis/replayer_test.go`: The failover test kills a master before creating any broadcaster/replayer, so it proves cluster recovery, not library behavior during failover.
- F68 [BUG] `middleware/jwtauth/jwx/config.go:64-67`, `middleware/jwtauth/jwx/token_store.go:140-197`, `docs/content/docs/middleware/jwtauth/jwx.md:63`: `Config.RequiredClaims` is never read by `Validate`, but the docs promise enforcement.
- F69 [BUG/SECURITY] `middleware/jwtauth/jwx/token_store.go:153-167,416-432`, `middleware/jwtauth/jwx/token_store.go:333-352,457-468`, `storage/redis/redis.go:101-102`: `Validate` accepts tokens with no `exp` (the check only runs when the claim exists).
- F70 [BUG] `middleware/jwtauth/jwx/token_store.go:522-535`, `middleware/jwtauth/claims.go`: `normalizeClaims` accepts only the exact type `map[string]any`. Core's `Store` contract allows any `JWTClaims` and core's own normalization handles custom string-keyed maps and `HS256Claims`.
- F71 [BUG/SECURITY] `middleware/jwtauth/jwx/token_store.go:220-296`: `Generate` silently drops standard claims whose concrete type is unexpected (`sub`/`iss`/`jti` non-string, unsupported `aud` forms, `iat`/`nbf` unsupported types), then the presence checks suppress configured `iss`/`aud`/`iat` fallbacks.
- F72 [SECURITY, exploitability UNVERIFIED] `middleware/jwtauth/jwx/config.go:148-169`, `middleware/jwtauth/jwx/store.go:66-72`, `middleware/jwtauth/jwx/atomic_token_store.go:154-159`: Revocation keys are raw `":"` concatenations (`sub + ":" + jti`, session keyed only by `sid`).
- F73 [API/DOCS] `middleware/jwtauth/jwx/config.go:111-134`, `middleware/jwtauth/jwx/token_store.go:309-313`: `KeySelector` is documented for per-tenant signing key selection, but `Generate` calls it with `kid=""` and no claims, so it always gets the first key and cannot choose per tenant.
- F74 [API] `middleware/jwtauth/jwx/token_store.go:17-44`: Expiry, issuer, audience and key errors are unexported and wrapped, so callers cannot `errors.Is` them to distinguish an auth failure from a backend outage.
- F75 [SECURITY/CONSISTENCY] `middleware/jwtauth/jwx/config.go:69-75,170-192`: `ValidateIssuer`/`ValidateAudience` default false, and setting them true with an empty issuer/audience silently skips validation.
- F76 [CONSISTENCY] `middleware/jwtauth/jwx/token_store.go:153-167,416-432`: `WithValidate(false)` also disables jwx's `iat`-in-future check, `exp` is accepted at the exact expiry instant (`now.After`), and there is no clock-skew option.
- F77 [SECURITY/DOCS] `middleware/jwtauth/jwx/config.go:28-38`: The JWKS story is a static `jwk.Fetch` snapshot: no cache/refresh, no HTTP client or timeout guidance, and unknown `kid` fails hard.
- F78 [SECURITY hardening, UNVERIFIED] `middleware/jwtauth/jwx/config.go:172-192`: The default selector ignores JWK `use`/`key_ops` and the key's own `alg`. jwx checks key type against the fixed algorithm (no alg confusion), but an encryption-only or wrong-algorithm JWK can still be selected.
- F79 [PERF] `middleware/jwtauth/jwx/token_store.go:140-160,399-412`: Every request parses the JWS twice: once with `jws.Parse` to read `kid`, then again with `jwt.ParseString`.
- F80 [API/BUG] `middleware/jwtauth/jwx/config.go:124`, `middleware/jwtauth/jwx/store.go:52-72`: `Config` has no way to set `StorageAdapterConfig.KeyPrefix`, so all stores default to `"jwt"` and collide when sharing a backend.
- F81 [API/CONSISTENCY] `middleware/jwtauth/jwx/token_store.go:393-395`, `middleware/jwtauth/jwx/store.go:102-105`: `Close` closes the borrowed storage backend (for example a shared Redis client), breaking cache/idempotency users that share it.
- F82 [BUG, UNVERIFIED] `middleware/jwtauth/jwx/atomic_token_store.go:90-110,132-149`: `Consume` returns true before the deferred Unlock and does not recheck `opCtx` before marker writes.
- F83 [CONSISTENCY] `middleware/jwtauth/jwx/atomic_token_store.go:12-19`: `consumeLockTTL`, `consumeTimeout` and `consumeUnlockTimeout` duplicate core `middleware/jwtauth/adapter.go:24-28`.
- F84 [API/CONSISTENCY] `middleware/jwtauth/jwx/atomic_token_store.go:112-149`: When `sid` is present, `Consume` revokes the whole session, invalidating every token with that session, while core's `ConsumingStore` contract says it revokes "the token identified by claims".
- F85 [API] `middleware/jwtauth/jwx/token_store.go:94-136`, `middleware/jwtauth/jwx/atomic_token_store.go:45-62`: Constructors panic on missing key set, empty key set, missing storage, or storage without `Locker`.
- F86 [API/CONSISTENCY] `middleware/jwtauth/shim.go:26-27,45-52`: `DefaultStorageAdapterConfig` is copied by value, so mutating either the legacy or leaf var silently diverges; `NewStorageAdapter` reimplements default handling instead of forwarding `cfg...`.
- F87 [DOCS] `middleware/jwtauth/jwx/doc.go:5-6`: The doc says behavior is the same as the previous `middleware/jwtauth` module, which now forwards here, so the statement is circular and hides known differences (RequiredClaims no-op, HS256Claims rejection, key prefixes).
- F88 [BUG] `adapters/huma/huma.go:169-192`: The method switch has no default and no TRACE/CONNECT cases. Huma supports TRACE and zerohttp's router supports CONNECT, so those operations appear in the OpenAPI document but are unreachable, with no startup error.
- F89 [BUG] `adapters/huma/huma.go:78-81,169-192`: Huma paths are passed verbatim to `http.ServeMux`. Huma allows parameter names that are not Go identifiers (for example `/things/{thing-id}`); ServeMux panics on bad wildcard names.
- F90 [SECURITY/DOCS] `adapters/huma/huma.go:169-192`, `docs/content/docs/adapters/huma.md:25-41`: `Router.Use` only applies to routes registered after the call. Huma routes registered before a later `app.Use(auth)` silently skip zerohttp auth, including Huma's `/docs` and OpenAPI routes registered at `New` time.
- F91 [API/DOCS] `adapters/huma/huma.go:115-121`: Multipart operations with `MaxBodyBytes=0` have no total-size limit, so `ParseMultipartForm` can spill unbounded data to disk.
- F92 [CONSISTENCY, UNVERIFIED] `adapters/huma/huma.go:127-134`: `Status()` returns 0 for responses that write a body without `SetStatus` (for example Huma's own docs route); Huma middleware reading Status sees 0 even though net/http sent 200.
- F93 [DOCS/API] `adapters/huma/huma.go:38-158,199-206`: The adapter is a near-verbatim fork of `huma/v2/adapters/humago` with no attribution or sync strategy.
- F94 [BUG] `adapters/zerolog/logger.go:78-82`: zerolog's `Logger.Panic()` returns nil when the logger level is Disabled, so the adapter's `Panic` neither logs nor panics, violating the core `log.Logger` contract ("Panic ...
- F95 [CONSISTENCY] `adapters/zerolog/logger.go:93-105,115-161`: The event path and `WithFields` path handle types differently: `log.F("bytes", []byte("hi"))` logs "hi" through `event.Bytes` but "aGk=" through `Context.Interface`; typed aliases and other types diverge similarly.
- F96 [CONSISTENCY/TEST] `adapters/zerolog/logger_test.go:249-264`: The test says "the last WithFields wins", but zerolog appends duplicate keys. Only a substring is asserted, so duplicate JSON keys can reach ingestion systems.
- F97 [BUG] `middleware/tracer/otel/tracer.go:103-117`: `Start` always converts the zerohttp `TraceContext` in the context into an OTel remote parent, even when the context already holds an active OTel span.
- F98 [API] `middleware/tracer/otel/tracer.go:52,85`: `NewHTTPDefault`/`NewGRPCDefault` unconditionally call `otel.SetTracerProvider`, silently overriding application instrumentation and leaking previously installed providers when called twice.
- F99 [BUG/PERF] `middleware/tracer/otel/tracer.go:55-57,88-90`: The shutdown closure reuses the context passed at construction and swallows `provider.Shutdown` errors.
- F100 [API/PERF] `middleware/tracer/otel/tracer.go:32-93`: Setup is a boolean insecure flag plus host:port only, with no endpoint URL, sampler, resource detectors, TLS/headers or batch options; the SDK default sampler samples every span.
- F101 [API] `middleware/tracer/otel/tracer.go:25-27`: `New(nil)` returns a Tracer whose `Start` panics on a nil interface call.
- F102 [PERF/API] `middleware/tracer/otel/go.mod`, `middleware/tracer/otel/tracer.go:11-16`: The adapter module imports the OTLP HTTP and gRPC exporters and the SDK, so every user of `New` (who already has a tracer) also pulls gRPC/protobuf/exporters.
- F103 [BUG/CONSISTENCY] `middleware/compress/brotli/brotli.go:19-23`, `middleware/compress/zstd/zstd.go:18-27`, `middleware/compress/compress.go:438-450`: Both providers ignore the `level` argument passed by the core Encoder interface (`Encode(w, level)`), using only `Provider.Level`.
- F104 [BUG/DOCS] `middleware/compress/zstd/zstd.go:23-27`, `docs/content/docs/middleware/compress/zstd.md:44-46`: The docs say other zstd levels are "rejected by the encoder", but `Encode` silently falls back to `zstd.NewWriter(w)` on error, and if that fallback errors the encoder is nil and later writes panic.
- F105 [DOCS] `docs/content/docs/middleware/compress/brotli.md:20-45`, `docs/content/docs/middleware/compress/zstd.md:19-46`, `examples/middleware/compress/README.md:78-96`: The examples set `Config.Level: 6` next to an empty `Provider{}`, implying it controls the codec; it does not.
- F106 [PERF, low] `middleware/compress/brotli/brotli.go:21`, `middleware/compress/zstd/zstd.go:20-26`: A new writer is allocated per response. Brotli and zstd writers carry significant buffers.
- F107 [API] Both modules are `package compress`, requiring aliases; see section 2.
- F108 [TEST] `middleware/compress/brotli/brotli_test.go`, `middleware/compress/zstd/zstd_test.go`: Tests explicitly pass a bogus level (`99`) and assert only that output is non-empty, so the level-ignoring behavior is codified and invisible.
- F109 [BUG] `extensions/webtransport/server.go:43-48`, `extensions/webtransport/server.go:84-92`: `ListenAndServeTLS` delegates cert-file startup to webtransport-go, which builds `&tls.Config{}` and never sets `NextProtos`.
- F110 [BUG] `extensions/websocket/server.go:38-40`: `ReadMessage` returns gorilla's `*websocket.CloseError` unchanged, but core `IsCloseError`/`IsUnexpectedCloseError` only match core's own `*zwebsocket.CloseError`.
- F111 [SECURITY] `extensions/websocket/server.go:12-53`, `extensions/websocket/websocket.go:14-28`: Neither the adapter nor the core interface exposes `SetReadLimit`, `SetReadDeadline` or `SetWriteDeadline`; the underlying connection is unexported.
- F112 [SECURITY] `docs/content/docs/extensions/websocket.md:25`, `docs/content/docs/extensions/webtransport.md:34`, `examples/extensions/websocket/main.go:16`, `examples/extensions/webtransport/main.go:45`: Allow-all origin checks are taught with little or no warning. This overrides gorilla/webtransport-go's safe same-origin defaults and enables cross-site connection abuse because browsers send cookies on the handshake.
- F113 [BUG, core] `extensions/webtransport/server.go:51-53`, `extensions/webtransport/webtransport.go:12-19`, `server.go:712-716`: Core's WebTransport interface has only `Close`; core Shutdown calls it directly, killing all sessions.
- F114 [BUG, core] `core server.go:491-516,430-445`: Core starts HTTP/3 and WebTransport with bare `go func()`, excluded from `wg`, `serverCount` and `errCh`.
- F115 [BUG] `extensions/autocert/manager.go:22-31`, `extensions/autocert/manager_test.go:55-61`: `New` accepts empty hostnames, and the test codifies it. Core's warm-up then returns without closing `certReady`, so HTTP/3 and WebTransport wait forever and silently never start while StartAutoTLS serves only HTTPS.
- F116 [BUG] `extensions/autocert/manager.go:22`: `New` accepts a nil cache. autocert then never persists certificates (cacheGet returns ErrCacheMiss, cachePut is a no-op), so every restart re-issues and can hit Let's Encrypt duplicate-certificate rate limits.
- F117 [CONSISTENCY, core] `core server.go:1004-1007`, `extensions/webtransport/server.go`: Core applies TLS options to an existing QUIC config but deliberately leaves `NextProtos`.
- F118 [CONSISTENCY, core] `core server_altsvc.go:21-22`, `config.go:348-351`, `server.go:491-516`: Alt-Svc is derived only from `Extensions.HTTP3Server`. WebTransport-only apps get no advertisement, and registering wrappers over one shared `h3.Server` as both extensions makes core start two QUIC listeners on the same address, so one fails.
- F119 [BUG] `extensions/websocket/server.go:46-48`: `Conn.Close` calls gorilla `Close`, which closes TCP without a close frame, contradicting core's "closes gracefully" doc.
- F120 [API] `extensions/http3/server.go:28-31`, `extensions/webtransport/server.go:28-31`, `extensions/autocert/manager.go:22`, `extensions/http3/server.go:108-116`, `extensions/webtransport/server.go:84-92`: Validation is inconsistent: webtransport `New` panics on nil, http3/autocert silently accept nil handler/empty hosts/nil cache, and `NewWithAutocert(nil)` panics on method-value creation.
- F121 [API/SECURITY] `extensions/autocert/manager.go:16-19,22-30,44-48`: The adapter embeds `*autocert.Manager`, exposing post-construction mutation of `HostPolicy` (setting it nil re-enables arbitrary-SNI issuance) and `Cache`.
- F122 [DOCS, core] `extensions/http3/http3.go:29-30`, `extensions/http3/doc.go:17`, `config.go:336`: Core docs claim quic-go's `http3.Server` implements `ServerWithAutocert`; it has no `ListenAndServeTLSWithAutocert`, `GetTLSConfig` or `SetTLSConfig` (confirmed against quic-go v0.66.0).
- F123 [DOCS] `extensions/http3/server.go:95-97,108-116`, `docs/content/docs/extensions/http3.md:38`, `docs/content/docs/extensions/webtransport.md:36,52`: The adapter says an existing TLSConfig "will be used as-is", but `NewWithAutocert` cannot receive a server that already has one.
- F124 [TEST] `extensions/http3/server_test.go:56-119`, `extensions/webtransport/server_test.go:89-133`, `extensions/websocket/server_test.go:15-46`, `extensions/autocert/manager_test.go`: HTTP/3 tests ignore returned errors and use nonexistent certs; the shutdown test is a sleep plus close with no handshake.
- F125 [BUG] `.gitignore:1-27`, `examples/config/config.toml`, `examples/config/README.md:13-25`: `.gitignore` ignores everything and whitelists only selected extensions; it does not whitelist `*.toml`.
- F126 [TEST/CI] `.github/workflows/test.yaml:25`, `.github/workflows/lint.yaml:32`, `.github/workflows/codeql.yaml:50`: The unit test matrix excludes examples; lint and CodeQL do include their directories, so examples are compiled/linted but never run.
- F127 [DOCS] `github.com/alexferl/zerohttp-contrib`, `alexferl.github.io/zerohttp`, `README.md:1,5,12,30`, `docs/hugo.toml:1,37,46,50,55`, `.github/workflows/release.yaml:63`: All install paths, badges, pkg.go.dev links, API references, edit URLs, menu links and the release module check point at the old GitHub org and site.
- F128 [DOCS] `docs/content/docs/config.md:117-123,137-143,147-149`, `docs/content/docs/storage/redis.md:44,54`, `docs/content/docs/middleware/idempotency/redis.md:46`, `docs/content/docs/middleware/ratelimit/redis.md:57`, `docs/content/docs/middleware/compress/zstd.md:44-46`, `docs/content/docs/sse/redis.md:62,115-126`: The docs contain the false behavior claims detailed in sections 1, 3, 4 and 6 (JSON env for getters, token-owned locks, idempotency `storage.Locker`, ratelimit expiry, zstd level rejection, SSE `OnError` ownership, replay dedup).
- F129 [DOCS] `docs/content/docs/*/_index.md`, `README.md`: Docs say every directory is an independent module and the shim modules remain available.
- F130 [CI] `.github/workflows/test.yaml:52,146`, `Makefile:29,64`: `gotest.tools/gotestsum@latest` and `govulncheck@latest` are executed in CI/local with repository token access.
- F131 [CI] `.github/workflows/test.yaml:90-146`: Only `sse/redis` has a real-Redis integration job. The storage, cache, idempotency and ratelimit modules are mock-only, and the Redis Cluster job is not reused.
- F132 [CI] `.github/workflows/codeql.yaml:45-52`, `lint.yaml:54`, `test.yaml:48,93`, `release.yaml:38`: Five separate steps across four workflows delete `go.work` to avoid a missing sibling checkout.
- F133 [CI/RELEASE] `.github/workflows/test.yaml:60-78`, `coverage`: Coverage artifacts are produced for each OS and module, but only ubuntu artifacts matching `coverage-ubuntu-latest-1.27.x-*` are merged.
- F134 [CONSISTENCY] `.golangci.yml:1-4`: Only the gofumpt formatter is configured. For security-sensitive modules (JWT, Redis, autocert, TLS extensions) the default lint set is thin.
- F135 [DOCS/API] `CONTRIBUTING.md`, `SECURITY.md`, `CODEOWNERS`: A multi-module project with security-sensitive adapters has no documented contribution, security reporting or review ownership process.
- F136 [DOCS, low] `examples/README.md`, `examples/*/README.md`: Example READMEs still show old import paths, per-module run instructions, and Redis `docker run ...
- F137 [CONSISTENCY, low] `docs/go.mod:3`: Docs module go 1.27.4, workspace 1.27.0, everything else 1.27.0. Not a build break today because docs is outside the workspace, but it is another version to track.
- F138 [BUG] `Makefile:35,38`: Both module-discovery expressions include `./docs`, which is deliberately absent from `go.work`.
- F139 [BUG] `Makefile:86,92,95`, `docs/go.mod:5`: `make tidy` and `make update-deps` run `go mod tidy` in docs, which removes the `github.com/imfing/hextra` requirement and its go.sum entries.
- F140 [BUG] `.github/dependabot.yml:4-13`: Dependabot directory globs are not recursive enough. `/middleware/*` does not cover nested leaves such as `/middleware/cache/redis`, `/middleware/jwtauth/jwx`, `/middleware/tracer/otel`, `/middleware/compress/*`; `/sse/*`, `/examples/sse/*`, `/examples/config` and `/docs` are absent entirely.
- F141 [CONSISTENCY] `examples/*/go.mod`: Examples pin stale sibling versions: adapters/huma, adapters/zerolog and all extension examples require v1.0.1 while the latest tag is v1.0.5 (the Redis/JWX/OTel leaves are at their current v0.1.0).
- F142 [BUG] `examples/extensions/webtransport_autocert/main.go:48-57`: The example creates an `http3.Server`, wraps it with the WebTransport adapter, and never calls `webtransport.ConfigureHTTP3Server(h3)`.
- F143 [SECURITY] `.github/workflows/test.yaml:57-59`, `.github/workflows/test.yaml`, `.github/workflows/pre-commit.yaml`, `.github/workflows/docs.yaml:13-17`: `matrix.module` is derived from PR-controlled paths and interpolated directly into a shell script (`MODULE_NAME="${{ matrix.module }}"`), so a crafted directory name can inject shell syntax.
- F144 [DOCS] `docs/content/_index.md:30`, `docs/content/docs/examples.md:6`, `examples/README.md:9-36`: Docs say every module has a runnable example, but there is no `examples/storage/redis`, and the examples README omits the existing `sse/redis` example.
- F145 [API] The README recommends the leaf modules (`middleware/cache/redis`, `compress/brotli`, `compress/zstd`, `idempotency/redis`, `jwtauth/jwx`, `ratelimit/redis`, `tracer/otel`, `sse/redis`, `storage/redis`) while every leaf is tagged only v0.1.0 and the deprecated shims are the v1.x modules.
- F146 [CI/PERF, low] `.github/workflows/test.yaml:60-78,161-175`, `Makefile:72-73`: Coverage artifacts are uploaded for both macOS and Ubuntu, but only Ubuntu artifacts matching the literal pattern `coverage-ubuntu-latest-1.27.x-*` are downloaded and merged; macOS coverage is wasted.
- F147 [CONSISTENCY, low] There are 143 tags for 23 tagged library modules. All tag prefixes map to directories containing go.mod, and every declared module path matches its tag prefix; there are no orphan or wrong-prefix tags.

### B.7 Migration hazards and repository inconsistencies (report G, 33 hazards)

1. Four different core versions are pinned across the ecosystem: v1.0.1 (core examples), v1.3.0 (benchmarks), v1.7.0 (contrib and four apps), v1.9.1 (core latest, jobs, sse/redis). Current core is v1.9.1.
2. Core example modules all pin v1.0.1 even though the replace directive hides it locally. They are effectively never updated.
3. Contrib root go.mod declares `go 1.25.0`, while every other module is 1.27.x. The root module is doc-only and untagged.
4. Gateway and edge cache use `go 1.27.4`; starter, fullstack, jobs, core root, and contrib use `go 1.27.0`.
5. Contrib examples use materially newer external pins than core examples: quic-go v0.66.0 versus v0.59.0, go-redis v9.24.1 versus v9.18.0, Huma v2.41.0 versus v2.37.3, jwx v3.5.1 versus v3.0.13, x/crypto v0.60.0 versus v0.49.0.
6. Docker/Redis service images drift: fullstack uses `redis:8.8-alpine`, contrib and jobs use `redis:8-alpine`/`8.12-alpine`, and edge uses testcontainers. Not migration-blocking, but worth aligning.

CI and metadata:

7. Contrib release workflow line 63 hardcodes `module github.com/alexferl/zerohttp-contrib/$module`. It will fail on every vanity v2 path.
8. Contrib release workflow cannot trigger on a root `v*.*.*` tag, so the root module can never be released. Either remove the root module or add the trigger.
9. Contrib `find-modules` in test and lint excludes `docs` and (in test) `examples`; after the split the lists must be regenerated.
10. Contrib Dependabot directories miss `/sse/*`, `/storage/*`, and two-level leaves such as `/middleware/cache/redis`, `/middleware/tracer/otel`, and `/middleware/jwtauth/jwx`.
11. Core Dependabot watches only `/` and `/docs`; it misses `/benchmarks` and every example module.
12. Core and contrib test workflows use `gotestsum@latest`; their release workflows pin `v1.13.0`. Apps use `v1.13.0`. Pin all of them.
13. Gateway and edge Dependabot group patterns match `github.com/alexferl/zerohttp*`; they must match `go.zerohttp.dev*`.
14. Starter `.golangci.yml` lines 81 and 84 set the module path; jobs `.golangci.yml` lines 81 and 84 incorrectly set the starter module path.
15. Coveralls projects are linked to the old owner/repo names. Transferring may create new Coveralls projects and break badge/coverage history.

Docs and URLs:

16. Core and contrib Hugo configs hardcode old base URLs, edit URLs, API Reference paths, and GitHub links.
17. 55 old Pages URLs are embedded across the two docs sites and READMEs.
18. Contrib README install syntax uses a placeholder `<category>/<name>` that does not match the actual directory convention for leaves.
19. Core README line 297 links to the deprecated `storage` shim instead of `storage/redis`.
20. Core docs examples page line 24 uses a directory that does not exist.
21. The core landing page and contrib landing page both use old GitHub URLs in hero badges.

Release and repository state:

22. The contrib repository has 143 tags across 23 prefixes; a v2 migration that re-tags every leaf creates 15 new tags. GitHub suppresses push events when more than three tags arrive in one push, as the workflow header warns.
23. Core tag trigger `v*.*.*` matches both v1 and v2. Without a guard, a mistaken v2 tag on a v1 commit or a v1 tag on master can publish a mislabeled release.
24. No repository has a CHANGELOG or a migration guide page. v2 needs both, or at least a migration guide in docs.
25. LICENSE files say `Copyright (c) 2025 alexferl` (core) and `2026 alexferl` (all others). Decide whether the copyright holder becomes `zerohttp-dev` or stays personal.
26. Repository descriptions and homepage URLs still point at the old owner and old Pages sites.
27. Fullstack `web/package.json` and its About page still point at the old GitHub URLs.
28. Jobs README still instructs `git clone https://github.com/alexferl/zerohttp-example-jobs.git`.
29. There is no `alexferl.github.io` user-site repo, so old Pages links will 404 after transfer unless a redirector is created.

Vanity and module resolution:

30. `go.zerohttp.dev` has no DNS record today. Nothing can resolve until DNS and hosting exist.
31. The vanity host is a hard dependency for new versions under `GOPROXY=direct`. Default proxy users benefit from cached versions but still need the host for new releases.
32. A broad root `go-import` tag or multiple matching tags on one page causes resolution errors. Route-specific tags are required.
33. Publishing a tag before the rewrite PR is merged, or retagging after proxy publication, causes path-major or checksum failures.

## Appendix C: Module and import inventory

### C.1 Core repository modules

Root: `github.com/alexferl/zerohttp` (becomes `go.zerohttp.dev/zerohttp/v2`).

Additional modules:

- `docs` (`github.com/alexferl/zerohttp/docs`, moves to the docs repository).
- `benchmarks` (`github.com/alexferl/zerohttp/benchmarks`, becomes `go.zerohttp.dev/zerohttp/v2/benchmarks`).
- 22 example modules: `core/docker`, `core/validation_goplayground`, `extensions/autocert`, `extensions/http3`, `extensions/http3_autocert`, `extensions/websocket`, `extensions/webtransport`, `extensions/webtransport_autocert`, `middleware/cache_redis`, `middleware/compress_brotli`, `middleware/compress_zstd`, `middleware/idempotency_redis`, `middleware/jwtauth_golang_jwt`, `middleware/jwtauth_lestrrat_jwx`, `middleware/ratelimit_redis`, `middleware/tracer_jaeger`, `middleware/tracer_otel`, `third_party/huma`, `third_party/pongo2`, `third_party/scs`, `third_party/templ`, `third_party/zerolog`.

The example module paths do not match their directories. For example, `examples/core/docker` declares `github.com/alexferl/zerohttp/examples/docker`, and `examples/third_party/huma` declares `github.com/alexferl/zerohttp/examples/huma`. Consolidating them into `go.zerohttp.dev/zerohttp/v2/examples` fixes this.

### C.2 Contrib repository modules

Root: `github.com/alexferl/zerohttp-contrib` (doc-only, untagged, drop).
Docs: `github.com/alexferl/zerohttp-contrib/docs` (moves).
Config: `github.com/alexferl/zerohttp-contrib/config` (moves).
Examples: 16 modules under `examples/` (consolidate the remaining ones into one; the Huma and zerolog adapter examples are dropped).
Library modules (each becomes `go.zerohttp.dev/contrib/<module-dir>/v2`):

- Extensions: `extensions/autocert`, `extensions/http3`, `extensions/websocket`, `extensions/webtransport`.
- Middleware leaves: `middleware/cache/redis`, `middleware/compress/brotli`, `middleware/compress/zstd`, `middleware/idempotency/redis`, `middleware/jwtauth/jwx`, `middleware/ratelimit/redis`, `middleware/tracer/otel`.
- SSE: `sse/redis`.
- Storage: `storage/redis`.
- Dropped in v2: `adapters/huma`, `adapters/zerolog`, and the deprecated shims `middleware/cache`, `middleware/compress`, `middleware/idempotency`, `middleware/jwtauth`, `middleware/ratelimit`, `middleware/tracer`, `storage`.

### C.3 Apps

- `zerohttp-starter`, module `github.com/alexferl/zerohttp-starter`.
- `zerohttp-example-fullstack`, module `github.com/alexferl/zerohttp-example-fullstack`.
- `zerohttp-example-gateway`, module `github.com/alexferl/zerohttp-example-gateway`.
- `zerohttp-example-edge-cache`, module `github.com/alexferl/zerohttp-example-edge-cache`.
- `zerohttp-example-jobs`, module `github.com/alexferl/zerohttp-example-jobs`.

### C.4 Version drift

- Core pins in the ecosystem: v1.0.1 in core examples, v1.3.0 in benchmarks, v1.7.0 in contrib and most apps, v1.9.1 in jobs and `sse/redis`.
- Core examples pin v1.0.1 behind a local replace, so the published pin is never exercised.
- Contrib examples use newer third-party versions than core examples: quic-go v0.66.0 versus v0.59.0, go-redis v9.24.1 versus v9.18.0, Huma v2.41.0 versus v2.37.3, jwx v3.5.1 versus v3.0.13, x/crypto v0.60.0 versus v0.49.0.
- Go directives: root contrib 1.25.0, most modules 1.27.0, docs and some apps 1.27.4.

### C.5 Non-Go references

- 66 old-path occurrences in core Markdown, 117 in contrib Markdown, and 5 or fewer in each app's Markdown.
- 55 old GitHub Pages URLs, 51 pkg.go.dev references, and 6 badges.
- 7 CI hardcodes of module paths, including the contrib release workflow, starter and jobs `.golangci.yml`, and dependabot group patterns.
- Hugo configs hardcode the old base URL, edit URL, API reference path, and GitHub links.
- The fullstack `web/package.json` and About page point at the old GitHub URLs.

### C.6 Release tags

- Core: `v*.*.*` tags on the root. The release workflow triggers on any `v*.*.*` and must gain a module-path guard before v2. The v2 tag is `v2.0.0`.
- Contrib: current module-prefixed tags such as `middleware/cache/v1.1.0`, `config/v1.2.0`, `storage/v1.1.0`, and many `v0.1.0` leaves. After the move, library leaves use `<module-dir>/v2.0.0` tags and config uses `v2.0.0` at its repository root. The release workflow understands one, two, and three path segments but hardcodes the old module path.
- GitHub does not emit push events when more than three tags arrive in one push. Push tags in batches of at most three or use `workflow_dispatch`.

## Appendix D: v1 to v2 migration cheat sheet

This appendix records the decided mapping. Every library module path ends in `/v2`; application paths do not.

### D.1 Import paths

| v1 import | v2 import |
|---|---|
| `github.com/alexferl/zerohttp` | `go.zerohttp.dev/zerohttp/v2` |
| `github.com/alexferl/zerohttp/<pkg>` | `go.zerohttp.dev/zerohttp/v2/<pkg>` |
| `github.com/alexferl/zerohttp-contrib/config` | `go.zerohttp.dev/config/v2` |
| `github.com/alexferl/zerohttp-contrib/<module-dir>` | `go.zerohttp.dev/contrib/<module-dir>/v2` |
| `github.com/alexferl/zerohttp-starter` | `go.zerohttp.dev/starter` |
| `github.com/alexferl/zerohttp-example-<name>` | `go.zerohttp.dev/example-<name>` |

Contrib leaves and config both gain `/v2`; this is the uniform-major topology.

### D.2 API mapping

| v1 | v2 | Notes |
|---|---|---|
| `zh.New(cfg ...Config)` | `zh.New(cfg ...Config)` | Zero or one config; extra configs are rejected instead of silently ignored |
| `pkg.DefaultConfig` variable | `pkg.DefaultConfig()` function | Returns a deep copy |
| `zh.B`, `zh.R`, `zh.V` | Remove, or use `Bind`, `Render`, `Validate` | Aliases copied the interface and went stale |
| `Config.Validator` | `Config.Validator`, wired into binding and OpenAPI | Now actually used |
| `Config.Binder`, `Config.Renderer` | New fields | Route through the request context |
| `Config.MultipartMaxMemory` | New field or `BindOption` | Removes the mutable global |
| `log.Logger` interface | `*slog.Logger` | Remove the custom interface and use the standard library type |
| `log.Field`, `log.F`, `log.E`, `log.P` | `slog.Attr`, `slog.Any`, `slog.String`, and related helpers | Standard structured attributes replace custom fields |
| `log.NewSlogLogger` and `SlogLogger` | Remove | Pass `*slog.Logger` directly |
| `log.NewDefaultLogger()` | `log.NewDefaultLogger() *slog.Logger` | Helper now returns a standard logger |
| `Server.SetLogger` | Remove; set `Config.Logger *slog.Logger` | Runtime mutation removed |
| `Router.Config()`/`SetConfig()` | Remove | Server owns configuration |
| `Router.Logger()`/`SetLogger()` | Remove from `Router` | Server owns logging |
| `Group` `NotFound`/`MethodNotAllowed` | Fixed to apply to the group, or rejected | No silent no-op |
| `Files(embed.FS)` | `Files(fs.FS)` | Also `Static`/`StaticDir` options |
| `ProblemDetail` alias to `internal/problem` | Public `problem` package | Root alias can remain |
| `FileHeader` alias to `internal/bind` | Public package or root | Same |
| `storage.Locker.Unlock` | `Unlock(ctx, key, token)` | Lock ownership required |
| `jwtauth.Store` | `Validator` + `Generator` + optional revocation | Existing TODO |
| `hmacauth` signatures | Canonical string includes access key, timestamp, required headers | Signatures change |
| `cors` wildcard plus credentials | Panic or explicit insecure opt-in | Security default |
| `config.Get(key) any` | `config.Raw(key) (any, bool)` and `config.Get[T](key)` | TODO(v2) |
| `requestlogger.New(logger, cfg...)` | `New(cfg ...Config)` with `Logger *slog.Logger` field | Zero or one config; logger moves into config |
| `recover.New(logger, cfg...)` | `New(cfg ...Config)` with `Logger *slog.Logger` field | Zero or one config; logger moves into config |
| `reverseproxy.New(cfg)` | `New(cfg) (*Proxy, error)` with `Close` | Cleanup becomes explicit |
| `trailingslash` default 301 | Configurable action and redirect code | 301 changes methods |

### D.3 Consumer migration commands

```sh
# 1. Config path first.
find . -name '*.go' -print0 | xargs -0 perl -pi -e \
  's#github\.com/alexferl/zerohttp-contrib/config(?=[/"])#go.zerohttp.dev/config/v2#g'

# 2. Remaining contrib module paths gain /v2 at the module root.
for old in \
  extensions/autocert extensions/http3 extensions/websocket extensions/webtransport \
  middleware/cache/redis middleware/compress/brotli middleware/compress/zstd \
  middleware/idempotency/redis middleware/jwtauth/jwx \
  middleware/ratelimit/redis middleware/tracer/otel \
  sse/redis storage/redis; do
  find . -name '*.go' -print0 | xargs -0 perl -pi -e \
    "s#github\.com/alexferl/zerohttp-contrib/$old(?=[/\"])#go.zerohttp.dev/contrib/$old/v2#g"
done

# 3. Core path.
find . -name '*.go' -print0 | xargs -0 perl -pi -e \
  's#github\.com/alexferl/zerohttp(?=[/"])#go.zerohttp.dev/zerohttp/v2#g'

# 4. Update requirements.
go mod edit -droprequire=github.com/alexferl/zerohttp
go mod edit -droprequire=github.com/alexferl/zerohttp-contrib/config
go get go.zerohttp.dev/zerohttp/v2@v2.0.0 go.zerohttp.dev/config/v2@v2.0.0
go mod tidy
go build ./...
```

Test the script against the starter repository first, then publish it in the docs repo.

### D.4 Staying on frozen v1

- Keep `require github.com/alexferl/zerohttp v1.9.x`.
- Do not run the rewrite script.
- The old repository path and tags remain available through the GitHub transfer redirect and the module proxy.
- v1 is frozen: no new releases, backports, or security fixes are planned.

## Appendix E: Verification commands and acceptance checklist

### E.1 Vanity and module resolution

```sh
for p in zerohttp/v2 contrib config/v2 starter example-fullstack example-gateway example-edge-cache example-jobs; do
  curl -fsS "https://go.zerohttp.dev/$p?go-get=1" | grep -o '<meta name="go-import"[^>]*>'
done

GOPROXY=direct GONOSUMDB=go.zerohttp.dev go list -m -versions go.zerohttp.dev/zerohttp/v2
GOPROXY=direct GONOSUMDB=go.zerohttp.dev go list -m -json go.zerohttp.dev/zerohttp/v2@v2.0.0
GOPROXY=direct GONOSUMDB=go.zerohttp.dev go mod download -x go.zerohttp.dev/zerohttp/v2@v2.0.0
GOPROXY=direct GONOSUMDB=go.zerohttp.dev go list -m go.zerohttp.dev/zerohttp/v2@master
GOPROXY=direct GONOSUMDB=go.zerohttp.dev go list -m go.zerohttp.dev/config/v2@v2.0.0
GOPROXY=direct GONOSUMDB=go.zerohttp.dev go list -m go.zerohttp.dev/contrib/middleware/cache/redis/v2@v2.0.0
```

After publication:

```sh
unset GOPROXY GONOSUMDB
go list -m -json go.zerohttp.dev/zerohttp/v2@v2.0.0
curl -fsS https://sum.golang.org/lookup/go.zerohttp.dev/zerohttp/v2@v2.0.0
```

### E.2 Build and test matrix

```sh
# Core
cd zerohttp && go vet ./... && go test ./... -race -count=1

# Examples module
cd examples && go build ./... && go test ./... -count=1

# Config
cd config && go test ./... -race -count=1 && go vet ./...

# Every contrib leaf
for m in extensions/autocert extensions/http3 \
         extensions/websocket extensions/webtransport middleware/cache/redis \
         middleware/compress/brotli middleware/compress/zstd \
         middleware/idempotency/redis middleware/jwtauth/jwx \
         middleware/ratelimit/redis middleware/tracer/otel sse/redis storage/redis; do
  (cd "$m" && GOWORK=off go test ./... -race -count=1 && GOWORK=off go vet ./...)
done

# Apps
for a in zerohttp-starter zerohttp-example-fullstack zerohttp-example-gateway \
          zerohttp-example-edge-cache zerohttp-example-jobs; do
  (cd "../$a" && go build ./... && go test ./... -count=1)
done
```

### E.3 Acceptance checklist

- [ ] Every vanity prefix returns one matching `go-import` tag over HTTPS.
- [ ] `go list` resolves core, config, every contrib leaf, and examples through `GOPROXY=direct`.
- [ ] The public proxy and sumdb serve the tagged versions.
- [ ] The old v1 module path resolves at the latest existing v1 tag.
- [ ] Core has zero non-standard-library dependencies.
- [ ] Every module builds with `GOWORK=off`.
- [ ] Every P0 regression test passes.
- [ ] `go test -race` passes for core, config, every contrib leaf, and the examples module.
- [ ] `govulncheck` passes for every module with dependencies.
- [ ] The migration script passes against the starter repository.
- [ ] The docs site builds, every example snippet compiles, and old URLs redirect.
- [ ] The release workflow rejects a tag whose major does not match the module path.
- [ ] Coverage reporting is configured for the new repositories, or the old Coveralls badges are removed.
- [ ] Old v1 tags and the old documentation redirect remain available.
