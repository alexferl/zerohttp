# Migrating from zerohttp v1 to v2

zerohttp v2 requires Go 1.27 or later and moves every library module to a `/v2`
import path. This guide records the public API changes as v2 work lands.

## Documentation and repository URLs

The ecosystem now lives under the `zerohttp-dev` GitHub organization and the
`go.zerohttp.dev` module host. The old `alexferl.github.io/zerohttp` and
`alexferl.github.io/zerohttp-contrib` documentation URLs no longer serve the
documentation. The canonical pages are
`https://zerohttp-dev.github.io/zerohttp/` and
`https://zerohttp-dev.github.io/contrib/` while the consolidated docs site is
prepared.

All runnable examples moved into one nested module,
`go.zerohttp.dev/zerohttp/v2/examples`. Run them from the `examples` directory
instead of treating each example as its own module, for example:

```bash
cd examples && go run ./core/hello_world
```

## Configuration defaults

Config types apply their defaults per package. A zero field keeps the package
default. A non-nil slice or map is used as-is, so passing an empty non-nil value
clears a default:

```go
app.Use(cors.New(cors.Config{
    AllowedOrigins: []string{}, // allow no origins instead of the default "*"
}))
```

Pointer fields distinguish unset from an explicit zero:

```go
csrf.New(csrf.Config{
    CookieMaxAge: new(0), // session cookie instead of the default 24 hours
})
```

Package defaults are functions that return a fresh copy instead of mutable
variables. Replace `cors.DefaultConfig` with `cors.DefaultConfig()`:

```go
cfg := cors.DefaultConfig()
cfg.AllowedOrigins = []string{"https://example.com"}
app.Use(cors.New(cfg))
```

Nested defaults follow the same rule. Replace
`securityheaders.DefaultStrictTransportSecurity` with
`securityheaders.DefaultStrictTransportSecurity()`.

Constructors snapshot the values they are given. After `New` returns, changing
the config value or mutating a slice, map, or pointer target it refers to does
not change the running server.

## Built-in and pre-routing middleware

The built-in middleware chain and application middleware now have distinct
names and registration methods:

- `DefaultMiddlewares()` is now `BuiltinMiddlewares()`.
- `Config.DefaultMiddlewares` and `Config.ServerMiddleware` are removed.
  Register application-wide, pre-routing middleware with `app.Pre(...)`.
- `Config.DisableDefaultMiddlewares` is now `Config.DisableBuiltinMiddlewares`.

`app.Pre(...)` runs before routing, on every request, including unmatched
paths. Route and group middleware registered with `Use` still runs after a
route is matched. When `DisableBuiltinMiddlewares` is true, `Pre` and route
middleware form the replacement chain.

## HTTP and TLS configuration

The plain HTTP settings moved from the top level into `Config.HTTP`:

```go
// v2
app := zh.New(zh.Config{
    HTTP: zh.HTTPConfig{Addr: ":8080"},
    TLS: zh.TLSConfig{
        CertFile: "cert.pem",
        KeyFile:  "key.pem",
    },
})
```

`HTTP.Enabled` and `TLS.Enabled` can disable either server explicitly.
`TLS.Enabled` is auto-detected when nil. A conflicting `HTTP.Addr` and
`HTTP.Server.Addr` (or `TLS.Addr` and `TLS.Server.Addr`) panics instead of
ignoring one. An empty `Server.Addr` is filled from the matching `Addr` field,
so a custom server no longer falls back to `net/http`'s port 80 default.

The top-level `Config.Listener` moved to `HTTP.Listener` and `TLS.Listener`.
A supplied listener is adopted instead of binding `Addr`. `ListenerAddr`,
`ListenerTLSAddr`, and `MetricsAddr` now return `net.Addr` instead of a string,
so they report the actual bound address, including an ephemeral port.

`TLS.RedirectHTTP` is a `*bool` so a partial config cannot disable the
HTTP-to-HTTPS redirect default by accident. A nil value keeps the default of
true.

## Uniform constructors

`New(cfg ...Config)` accepts zero or one config. Passing more than one now
panics instead of silently dropping the extras. The same rule applies to
middleware, adapter, and registry constructors.

`tracer.New` takes only configuration. Put the tracer in `Config.TracerField`:

```go
app.Use(tracer.New(tracer.Config{TracerField: myTracer}))
```

The unused `tracer.ConfigWrapper.IsExcluded` helper is removed. The middleware
applies `IncludedPaths` and `ExcludedPaths` itself, with prefix and wildcard
matching.

`metrics.NewMiddleware` takes only configuration. Put the registry in
`Config.Registry`:

```go
metrics.NewMiddleware(metrics.Config{Registry: reg})
```

## Metrics registration

`metrics.Registry` has strict constructors that report conflicts as errors:

```go
counter, err := reg.RegisterCounter("orders_total", "Orders processed.", "status")
```

`RegisterCounter`, `RegisterGauge`, and `RegisterHistogram` return
`ErrDuplicateMetric`, `ErrMetricTypeConflict`, `ErrLabelMismatch`, or
`ErrBucketMismatch`. The first registration fixes the type, label names,
histogram buckets, and HELP text; later registrations must match. `Gather`
exposes the HELP text and label names on `MetricFamily`. The convenience
`Counter`, `Gauge`, and `Histogram` methods reuse a compatible registration and
panic on a conflict.

At `MaxCardinality`, new label combinations are dropped and their handles are
no-ops instead of evicting existing series, so handles returned earlier stay
valid. Custom types implementing `metrics.Registry` must add the three
registration methods.

## Logging

zerohttp v2 uses [`log/slog`](https://pkg.go.dev/log/slog) as its only logging
API. `Config.Logger` is a `*slog.Logger`, and every request context carries the
server's logger.

### Logger values and interfaces

| v1 | v2 |
|---|---|
| `log.Logger` interface | `*slog.Logger` |
| `log.Field` | `slog.Attr` |
| `log.F(key, value)` | `key, value` or `slog.Any(key, value)` |
| `log.E(err)` | `"error", err` |
| `log.P(err)` | `"error", err` followed by `panic(err)` if needed |
| `log.LogLevel`, `log.DebugLevel`, `log.InfoLevel`, `log.WarnLevel`, `log.ErrorLevel`, `log.PanicLevel`, `log.FatalLevel` | `slog.Level`, `slog.LevelDebug`, `slog.LevelInfo`, `slog.LevelWarn`, `slog.LevelError` |
| `log.DefaultLogger` | `slog.Default()` or `log.NewDefaultLogger()` |
| `log.SlogLogger` | Removed. Pass `slog.New(handler)` directly |
| `log.NewSlogLogger(logger)` | Removed. Pass the `*slog.Logger` directly |
| `log.NoopLogger` | `slog.New(slog.DiscardHandler)` |
| `logger.WithFields(fields...)` | `logger.With(args...)` |
| `logger.WithContext(ctx)` | Use `InfoContext`, `WarnContext`, `ErrorContext`, or `LogAttrs` |
| `logger.Panic(msg, ...)` | `logger.Error(msg, ...)` then `panic(...)` if needed |
| `logger.Fatal(msg, ...)` | `logger.Error(msg, ...)` then `os.Exit(1)` if needed |

### Configuration and context

`Config.Logger` now takes a `*slog.Logger`. A nil logger uses `slog.Default()`.
Each server keeps its own logger; there is no process-wide logger.

```go
app := zh.New(zh.Config{
    Logger: slog.New(slog.NewJSONHandler(os.Stdout, nil)),
})
```

Middleware and handlers read the request-scoped logger with
`log.FromContext(r.Context())`. To attach a logger to a context you create
yourself, use `log.WithLogger`:

```go
ctx := log.WithLogger(context.Background(), logger)
```

### Optional limits

Optional size and count limits are pointer fields. A nil pointer uses the
package default, an explicit 0 means unlimited, and a negative value panics at
construction:

```go
app.Use(cache.New(cache.Config{
    MaxBodySize: new(int64(0)), // unlimited
    MaxEntries:  new(10000),
}))
```

This applies to `cache.MaxBodySize`, `cache.MaxEntries`,
`idempotency.MaxBodySize`, `idempotency.MaxResponseSize`,
`idempotency.MaxKeys`, `etag.MaxBufferSize`, `digest.MaxBufferSize`,
`servertiming.MaxBufferSize`, and `timeout.MaxBufferSize`. Capture limits
(`requestlogger.MaxBodySize`) use 0 to disable capture, and hard caps
(`requestbodysize.MaxBytes`, `hmacauth.MaxBodySize`) keep a scalar with 0
meaning the default; negative values panic in every case.

### Removed global logger

`log.GetGlobalLogger` and `log.SetGlobalLogger` are removed. Set
`Config.Logger` instead, and use the request context where no logger is passed
explicitly.

### Removed level and formatting setters

`logger.SetLevel` and `logger.SetColorize` are removed. Level filtering and
formatting belong to the `slog.Handler`:

```go
level := new(slog.LevelVar)
level.Set(slog.LevelDebug)

logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
    Level: level,
}))
```

Change the level at runtime with `level.Set(...)`.

### Middleware logging

`recover`, `requestlogger`, and `timeout` no longer accept a logger in their
configuration. They use the request-scoped logger from `log.FromContext`,
which the server populates from `Config.Logger`. Standalone use falls back to
`slog.Default()`:

```go
app.Use(recover.New())
app.Use(requestlogger.New())
```

Configure logging once on the server instead of per middleware.

### Router configuration and logging

`Router.Logger`, `Router.SetLogger`, `Router.Config`, and `Router.SetConfig` are
removed from the `Router` interface. The server owns both concerns:

- Configure logging with `Config.Logger` when creating the server.
  `Server.Logger()` returns the configured logger.
- Routing options are fixed when the server or router is constructed.
  `zh.New` applies its `Config` to the router, and `NewRouter` uses
  `DefaultConfig()`. There is no runtime router configuration setter.

### Router interface split

`Router` is now a composite of smaller capability interfaces:
`RouteRegisterer`, `ErrorHandlerRegisterer`, `StaticRegisterer`, and
`RouteInspector`. It still embeds `http.Handler`.

Functions that accept `zh.Router` continue to work, and new code can depend on
the narrower interface it actually needs.

`Server` no longer exposes an exported `Router` field. Pass the server itself
where a `Router` or `http.Handler` is needed:

```go
var r zh.Router = app
handler := versioningMiddleware(app)
```

The router cannot be replaced after `zh.New`, so routing and introspection
always observe the same router.

### Route matching and introspection

`RoutePattern` now takes the request so it can report the pattern ServeMux
actually matched:

```go
pattern, ok := app.RoutePattern(r)
```

Use `RoutePatternPath` when only a method and path are available. It is an
approximation that resolves against the same ServeMux semantics but cannot see
the pattern matched by an in-flight request.

The `RoutePattern` callback in `metrics.Config` has the same request-based
signature:

```go
metrics.New(metrics.Config{
    RoutePattern: func(r *http.Request) (string, bool) { ... },
})
```

Route matching now follows ServeMux semantics. Trailing-slash patterns
register a subtree, `{$}` matches only the end of the path, and `{name...}` is
the only wildcard form. A trailing bare `...` segment is no longer treated as
a wildcard; use `{rest...}` instead.

### Router middleware scopes and error handlers

`Use` must be called before routes are registered in its scope or its nested
groups. It panics otherwise, so middleware, including the chain used for 404
and 405 responses, is consistent for every route. A group reads its parent's
middleware when it registers a route, so middleware added to the parent before
that point applies to the group's routes.

`NotFound` and `MethodNotAllowed` must be called on the root router. Calling
either on a group panics instead of being silently ignored. The root router
owns the catch-all for the whole mux, even if a group is served first.

The `MuxProvider` interface and `Router.ServeMux()` are removed. Registering
routes on the raw mux bypassed route tracking, introspection, and 404/405
decisions. Use the router's route methods instead.

### Static file serving

`Files` and `Static` accept any `fs.FS`, so `embed.FS`, `os.DirFS`, and other
implementations work. `dir` selects a subdirectory within the filesystem; an
empty string or "." serves the root. Use `fs.Sub` or the `dir` argument when
the filesystem contains a subdirectory. When serving disk-backed files, prefer
`FilesDir` and `StaticDir`: they open the directory with `os.Root`, so symlinks
cannot escape the served directory. A plain `os.DirFS` follows symlinks outside
the root.

`Static` and `StaticDir` replace the positional fallback boolean and variadic
API prefixes with `StaticConfig`:

```go
app.StaticDir("./dist", zh.StaticConfig{
    Fallback:    true,
    APIPrefixes: []string{"/api/", "/assets/"},
})
```

Static serving now resolves `index.html` for the filesystem root and for
nested directories before considering SPA fallback or NotFound. Missing files
served by `Files` and `FilesDir` use the router's NotFound handler. Legitimate
file names containing `..` are served normally; path traversal is rejected by
filesystem path cleaning and `os.Root`.

### Handler errors and committed responses

`Config.ErrorHandler` renders errors returned by `HandlerFunc`:

```go
app := zh.New(zh.Config{
    ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
        http.Error(w, "request failed", http.StatusInternalServerError)
    },
})
```

The handler is not called after the response has been committed. If a handler
writes a status or body and then returns an error, the error is logged through
the request logger and the response is not rewritten. This also applies to a
flushed or hijacked response. Return nil after a successful WebSocket upgrade.

HEAD responses are no longer buffered or committed early. Handlers write the
same body as GET, body-aware middleware such as ETag and compression runs
normally, and net/http discards the body for HEAD. A panic before the response
is committed produces a 500.

### Request binding and multipart files

Content types are parsed with `mime.ParseMediaType`. JSON and vendor types
ending in `+json` are decoded as JSON, case-insensitively. An unsupported or
malformed `Content-Type` now returns 415 instead of falling back to JSON.

`BindAndValidate` and every binding method accept per-call options:

| v1 | v2 |
|---|---|
| `Bind.MultipartForm(r, dst, maxMemory)` | `Bind.Multipart(r, dst, zh.WithMaxMemory(maxMemory))` |
| `zh.BindPath(r, dst)` | `zh.Bind.Path(r, dst)` |
| `PathBinder` interface | Removed; `Path` is part of `Binder` |

Custom `Binder` implementations must add the variadic `...BindOption`
parameter to `JSON`, `Form`, `Query`, and `Multipart`, add `Path`, and rename
`MultipartForm` to `Multipart`.

JSON still rejects unknown fields by default. Form, query, and multipart
binding ignore unknown keys by default; pass
`zh.WithUnknownFields(zh.UnknownFieldsReject)` to reject them, or
`zh.UnknownFieldsIgnore` on JSON to allow extras. `WithMaxFiles` limits the
number of multipart file parts.

Embedded structs now follow `encoding/json`'s field selection. Pointer embeds
are expanded and allocated on demand, the fixed four-level depth limit is gone,
and a tag on an anonymous struct names it instead of flattening its fields.

`FileHeader.File` is removed. Files are opened lazily: `FileHeader.Open`,
`ReadAll`, and `Close` manage the handles, and `ReadAll` returns an error
instead of silently truncating when the content is larger than `Size`. Opening
a closed file returns `zh.ErrFileClosed`.

```go
var form UploadForm
err := zh.Bind.Multipart(r, &form,
    zh.WithMaxMemory(32<<20),
    zh.WithMaxFiles(10),
)
```

### Rendering, validation, and Accept headers

`ProblemDetail`, `ValidationError`, and their constructors moved from
`internal/problem` to the public `go.zerohttp.dev/zerohttp/v2/problem` package.
The root aliases (`zh.ProblemDetail`, `zh.ValidationError`,
`zh.NewProblemDetail`, and `zh.NewValidationProblemDetail`) remain.

The `Renderer` interface is split into capability interfaces such as
`JSONRenderer`, `TextRenderer`, `FileRenderer`, and `ProblemRenderer`.
`Renderer` embeds all of them and still describes the default `zh.Render`
instance. Custom renderers only need the capabilities they use.

`RenderAndValidate` now validates structs and slices or arrays of structs.
Nil values, scalars, maps, and collections of non-struct values are rendered
without validation. Previously these returned an error.

`Render.Template` executes the template into a buffer before writing the
status and headers, so a template execution error returns before the response
is committed.

`zh.NewTemplateManager` accepts multiple `embed.FS` patterns and returns
`(zh.TemplateRenderer, error)` instead of panicking on parse errors:

```go
tmpl, err := zh.NewTemplateManager(templatesFS, "templates/*.html")
if err != nil {
    log.Fatal(err)
}
```

Validation responses now always use the `[]ValidationError` shape for the
`errors` extension. The default 422 response previously rendered a
field-to-messages map, while `zh.NewValidationProblemDetail` rendered an
array. Each array entry uses `detail`, matching the Problem Details member,
not the undocumented `message` key.

`Validate.Struct(nil)`, a nil pointer, or a non-struct destination now returns
a plain error instead of `ValidationErrors`. These are programming errors and
no longer render as a 422 client response.

`Validator.Register` accepts options and panics when a rule name is already
registered, including a built-in name:

```go
v.Register("required", myRequired, zh.WithOverride())
```

Custom `Validator` implementations must add `...RegisterOption` to `Register`.

The `uri` rule now accepts any absolute URI with a scheme, including
`mailto:` and `urn:`; it no longer requires a host. `hostname` is documented as
RFC 1123 with a 253 character limit, and `len` is documented as counting runes
for strings and items for collections.

Validation error keys now use the `json` tag name when present, otherwise the
snake_case form of the Go field name. Previously, fields without a JSON tag
were reported under their Go names. The same fallback is used by form and
query binding, so error keys and input keys agree. Nested paths become
`address.city` and `items[0].name`.

`validator.New` accepts zero or one `validator.Config`. `Config.MaxDepth`
bounds recursive validation; the default is `validator.DefaultMaxDepth`.
Pointer cycles are stopped by a visited set, and exceeding the depth limit
adds an error instead of recursing further.

`validator.ValidationFunc` is an alias for `func(reflect.Value, string) error`
instead of a defined type. Values and literals are unchanged, but methods
cannot be declared on the alias.

```go
v := validator.New(validator.Config{MaxDepth: 100})
```

`problem.AcceptsJSON` now matches media types case-insensitively and honors
`application/*` and `application/*+json` ranges. Versioning uses the same
Accept parser.

### Content negotiation

`mediatype` parses the Accept header with the shared parser. Quality values are
honored: the highest-quality acceptable allowed type is negotiated, and a range
with `q=0` is a refusal. A client wildcard such as `application/*` selects a
concrete allowed type instead of being echoed into `ResponseTypeHeader`.
`DefaultType` is now required to be a concrete media type that matches
`AllowedTypes` when that list is set; `New` panics otherwise.

An empty `AllowedTypes` list no longer disables the middleware entirely. It
disables Accept validation, while `DefaultType`, `ResponseTypeHeader`, and
`ValidateContentType` keep working. With `ValidateContentType`, a request that
carries a body must have a syntactically valid, concrete `Content-Type`, and it
must match `AllowedTypes` when that list is set.

`contenttype` now accepts wildcard patterns such as `application/*` and
`application/*+json` in `ContentTypes`. Missing, malformed, and wildcard
request `Content-Type` values are rejected with 415.

`contentencoding` always allows the `identity` coding, which means no
transformation, even when `Encodings` is empty.

`compress` now selects among supported algorithms using the client's
Accept-Encoding quality values. A coding with `q=0` is a refusal, including
every spelling of zero, and an exact refusal overrides a wildcard range. If the
client refuses every supported coding and identity, the middleware responds
with 406 Not Acceptable. `identity` is acceptable unless the client excludes it
with `identity;q=0` or `*;q=0`.

`Vary: Accept-Encoding` is present on every compressible response, not only on
responses that were compressed. `deflate` now emits the zlib format (RFC 1950)
instead of raw DEFLATE. Content types are matched case-insensitively and
parameters are ignored, and 205 responses are no longer compressed.

`New` and `NewCompressor` panic when an encoder rejects the compression level
instead of silently disabling compression.

### ETag and conditional requests

`etag` only buffers `GET` and `HEAD` responses. Unsafe methods with `If-Match`
are passed through: the middleware cannot know the current validator before the
handler mutates state, so conditional writes must be enforced by the handler.

`If-Match` and `If-Range` now use strong comparison. Weak validators never
match, and an `If-Match` that fails produces `412 Precondition Failed` without
the handler's `Content-Length` or body. `If-None-Match` keeps the weak
comparison used for cache validation.

Range requests are applied to buffered `GET` and `HEAD` responses even without
`If-Range`. `If-Range` accepts a strong ETag or a date compared with
`Last-Modified`. Suffix ranges work, ranges ending past the content are clamped,
and unsatisfiable ranges produce `416` with `Content-Range: bytes */N`. Multiple
ranges fall back to the full response. Full responses advertise
`Accept-Ranges: bytes`.

A flushed response no longer receives an ETag for only the flushed prefix; the
response is committed without an ETag and streamed. A bodyless `HEAD` response
gets a weak ETag derived from its metadata; handlers that write the GET body
receive the same content ETag as `GET`.

### Rate limiting

`ratelimit.New` panics when `Rate` or `Window` is not positive, when the
algorithm is unknown, or when `MaxKeys` is negative. `NewMemoryStore` validates
the same values. `MaxKeys: 0` now means unlimited instead of evicting an entry
on every request.

`Store.CheckAndRecord` now takes a `CheckRequest` and returns a `CheckResult`
and an error:

```go
type CheckRequest struct {
    Key   string
    Now   time.Time
    Limit Limit // Rate, Window, Algorithm
}

type CheckResult struct {
    Allowed   bool
    Remaining int
    Reset     time.Time
}

CheckAndRecord(ctx context.Context, req CheckRequest) (CheckResult, error)
```

Store errors are no longer indistinguishable from denials. By default the
middleware responds with 503 Service Unavailable; set `FailOpen` to allow the
request instead. `Retry-After` is rounded up and never zero.

Keys longer than 256 bytes are hashed with SHA-256 before they reach the store.
Metric labels are hashed and capped at 1000 distinct values, with remaining
keys mapped to `other`, so raw client keys and unbounded label cardinality do
not reach the metrics registry.

SSE header suppression now parses the Accept header, so `text/event-stream`
with parameters or non-zero quality is detected. Wildcards such as `*/*` do
not suppress headers.

### Server-sent events

`Hub`, `Broadcaster`, `Hub.RegisterWithReplay`, and `Hub.OnUnregister` now use
`Connection` instead of `*SSE`. A value returned by a `Provider` can be passed
directly to a hub. Connection implementations must be comparable because hubs
use them as map keys; pointer implementations satisfy this naturally.
`WithHub` accepts any `ReplayRegistrar`, so custom or wrapped hubs that
implement `RegisterWithReplay` can participate in atomic replay registration.
`Connection` gains a `Done` method that reports when the transport closes.
`WithReplay` accepts `ReplayOption` values, and `WithHub` registers the new
connection with a hub so broadcasts made during replay are buffered instead of
lost.

Broadcasts fan out one write per connection instead of using a bounded worker
pool. The built-in `SSE` bounds each write with `Hub.WriteTimeout`, so a slow
client delays a broadcast by at most that duration regardless of how many
clients are connected. Custom `Connection` implementations must bound their
own `Send`.

`MemoryReplayer` enforces its TTL during `Replay` as well as `Store`, so
expired events are no longer replayed when no new events have been stored.

## Testing helpers

`zhtest.Assert` without a `*testing.T` now panics on a failed assertion
instead of silently doing nothing. Use `AssertWith` to report failures through
`testing.T`.

`AssertEqual` compares numeric values exactly instead of converting everything
to float64, so integers above 2^53 no longer compare equal by accident.
`JSONEq` and the JSON path assertions are type-strict (`"1"` is not the number
`1`) and preserve exact number values.

Recorded fixtures store `Authorization`, `Proxy-Authorization`, `Cookie`, and
`Set-Cookie` values as `zhtest.RedactedHeaderValue`.

## Extension interfaces

HTTP/3 and WebTransport servers must now implement `ListenAndServe() error` in
addition to `ListenAndServeTLS`. When `TLS.CertFile` and `TLS.KeyFile` are
empty, zerohttp calls `ListenAndServe`, so certificates can come from an
in-memory TLS config such as a secret manager.

`ServerWithTLSConfig` uses the shared `autocert.TLSConfigServer` interface, so
HTTP/3 and WebTransport no longer define duplicate accessors. quic-go's
servers satisfy the base interfaces but not the optional AutoTLS or managed
TLS interfaces; use an adapter for those.

`autocert.Manager` no longer includes `Hostnames`. Managers that can report
their configured hostnames implement the optional
`autocert.HostnamesProvider`, which zerohttp uses to warm up certificates for
HTTP/3 and WebTransport.

WebTransport servers can implement `webtransport.ServerWithShutdown` to drain
sessions during a graceful shutdown. Do not configure `HTTP3Server` and
`WebTransportServer` with wrappers over the same HTTP/3 server, because
zerohttp starts each extension and the second QUIC listener would fail.

`websocket.Connection.ReadMessage` and `WriteMessage` now take a
`context.Context`, and message and close-code values are typed (`MessageType`
and `CloseCode`). Adapters convert gorilla's `int` values and map context
deadlines to the library's read and write deadlines. `IsCloseError` and
`IsUnexpectedCloseError` take `...CloseCode` instead of `...int`.

The `extensions/webtransport/webstransport.go` file was renamed to
`webtransport.go`.

### Circuit breaking

`circuitbreaker.NewBreaker` exports a breaker whose per-key state can be
observed with `GetState` and reset with `Reset`. `New` still returns a
`func(http.Handler) http.Handler` and is now implemented on top of it.

`MaxKeys` eviction no longer removes open or half-open circuits. Only closed
circuits with no requests in flight are evicted; if the table is full of live
circuits, a new key is rejected with the configured open status instead of
silently resetting a tripped circuit.

Circuit keys used as metric labels are hashed and capped at 1000 distinct
values, with remaining keys mapped to `other`. Raw client-controlled paths no
longer appear in metric labels.

`RouteKeyExtractor` keys circuits by the resolved route pattern, such as
`/users/{id}`, instead of the client-controlled path. Use it with the router's
`RoutePattern` method to bound circuit and label cardinality.

`Config` validates numeric thresholds, `MaxKeys`, and `OpenStatusCode` when the
middleware is created. `ExcludedPaths` and `IncludedPaths` are supported, and
setting both panics.

### Bulkhead and load shedding

`bulkhead.New` and `loadshed.New` panic when the configuration is invalid
instead of silently clamping it. Negative limits, queue sizes, wait timeouts,
`MaxKeys`, `RetryAfter`, thresholds outside their documented ranges, and a
`StatusCode` outside the 400-599 range all fail at construction. Load shedding
also rejects contradictory limits, such as `InitialLimit` outside the
`MinLimit`/`MaxLimit` range or `LongWindow` shorter than `Window`.

`MaxKeys` is now a `*int` in both packages, matching ratelimit, idempotency,
and circuit breaking. An explicit `MaxKeys: 0` disables eviction instead of
falling back to the default. Only limiters with no in-flight requests are
evicted, so eviction cannot bypass a concurrency limit.

`KeyExtractor` and the load-shed `PriorityFunc` are named function types.

Load shedding treats handler panics as failures, not successes, so a panicking
handler cannot increase capacity. `http.ErrAbortHandler` releases the slot
without recording a sample or changing the limit. SSE detection parses the
`Accept` header, so quality values, parameters, and multiple header values
work; wildcards such as `*/*` do not suppress latency sampling.

Window statistics are computed from a sample snapshot outside the limiter
lock, so evaluation no longer allocates and sorts while admission is blocked.
The gauge snapshots for both packages are captured under one lock per
request instead of one lock per gauge.

Warm-up documentation is corrected: a failed probe can still reduce the limit
during warm-up, although normal evaluation does not drop below the warm-up
floor.

### Timeouts

`timeout.New` now panics when `Duration` is not positive or `StatusCode` is
outside the 400-599 range instead of accepting invalid values.

Response buffering is bounded by `MaxBufferSize`, defaulting to 1MB. When the
buffer overflows, or the handler flushes, the status and headers are committed
and later writes go directly to the client. A timeout after a committed
response no longer appends a 504 to the stream, which previously could corrupt
the response. `MaxBufferSize` is a `*int64`; set it to an explicit 0 to opt
into unlimited buffering.

A handler that returns after the deadline without producing a response no
longer turns into an empty 200; it is reported as a timeout. When the handler
and the deadline race, an already completed response is preferred.

Panics before the deadline still propagate to the caller. Panics after the
timeout response are no longer swallowed: they are logged with the
request-scoped logger, which falls back to `slog.Default`. The handler goroutine still runs until the
handler returns or honors the canceled context; Go cannot terminate it.

### Reverse proxy

`reverseproxy.New` now accepts zero or one config like the other middleware and
returns only `func(http.Handler) http.Handler`. Use `NewProxy` when health
checks are enabled: it returns a `*Proxy` with `Handler` and `Close`, so the
checks can be stopped on shutdown. The previous `(middleware, cleanup)` return
shape is gone.

`Backend.Weight` is used by every load balancer. `RoundRobin` uses smooth
weighted round-robin, `Random` is weighted, and `LeastConnections` compares
connections relative to weight. A zero weight means 1; a negative weight panics.

Targets are validated at construction. The constructor panics when neither
`Target` nor `Targets` is set, when both are set, when a target is not an
absolute HTTP(S) URL, when the load balancer is unknown, or when the health
check interval is negative. Target userinfo is still supported but no longer
appears in metric labels.

When no backend is healthy, the default error handler now returns a Problem
Details 503 response instead of a plain text 502. Upstream transport failures
return a Problem Details 502 response. `ErrNoHealthyBackend` is passed to
custom error handlers.

Health checks share one HTTP client instead of allocating a client per check,
and use the configured `Transport`. `Proxy.Close` waits for the health check
loop and in-flight checks to finish instead of only canceling the context.

### Smaller middleware

`setheader` now supports `ExcludedPaths` and `IncludedPaths`. Headers are set
before the handler runs, so the handler can still override them. Passing more
than one config panics like the other constructors.

`servertiming.MaxBufferSize` documentation now matches the implementation:
when a response exceeds the buffer, the header is finalized with the metrics
collected so far and the remaining body passes through. Nil uses the default,
an explicit 0 buffers without limit, and a negative value panics. Writes are
serialized with the writer mutex so the non-thread-safe buffer is never
accessed concurrently.

`trailingslash` defaults to 308 Permanent Redirect instead of 301, so
non-GET requests keep their method. `Action` must be `RedirectAction`,
`StripAction`, or `AppendAction`, and `RedirectCode` must be 301, 302, 303,
307, or 308; unknown values panic at construction. The middleware supports
`ExcludedPaths` and `IncludedPaths`, and path changes update both `URL.Path`
and `URL.RawPath`.

Because `ExcludedPaths` and `IncludedPaths` are slices, `trailingslash.Config`
is no longer comparable with `==`.

`value` adds `Key[T]`, a typed context key. The documentation uses typed keys
instead of string keys, and `Get` returns the zero value and false for a nil
request instead of panicking.

The presigned URL query parameter names moved from `httpx` to `hmacauth`:
`QueryXHMACAlgorithm`, `QueryXHMACCredential`, `QueryXHMACSignedHeaders`, and
`QueryXHMACSignature` are now `hmacauth.QueryAlgorithm`,
`hmacauth.QueryCredential`, `hmacauth.QuerySignedHeaders`, and
`hmacauth.QuerySignature`. Only the HMAC signer and authenticator use them.

### CSRF

`csrf.New` now requires an `HMACKey` of at least 32 bytes and panics on
shorter keys. The documented length was already 32 bytes, but only non-empty
keys were enforced.

Validated mutating requests no longer rotate the CSRF token. The existing
token is reused and mirrored through `TokenResponseHeader`, so concurrent tabs
and in-flight forms that share the cookie jar keep working. A missing or
invalid cookie is still replaced, including after an `HMACKey` rotation.

The `form:` token lookup now reads only the request body. It no longer falls
back to URL query values through `FormValue`, so a token in the query string
is rejected for `form:` lookups. `MaxFormSize` bounds the body read for form
lookups (default 1 MiB).

`TokenValidator` pairs with `TokenGenerator` for custom token formats. The
built-in validator still requires the HMAC-signed format, so existing custom
generators that produce that format continue to work.

### Mutual TLS

`mtls` now verifies a configured CRL's issuer name and signature. Set
`CRLIssuers` to the certificates whose public keys may sign the CRL; the
middleware panics when a CRL is configured without an issuer unless
`AllowUnverifiedCRL` is enabled. The escape hatch keeps the old unverified
behavior for a CRL file that is protected by filesystem permissions.

`AllowUnverified` still accepts peer certificates without a verified chain,
but the middleware now checks their validity period and client-auth key usage.
Expired certificates and certificates without the client-auth extended key
usage are rejected.

CRL reloads compare file contents instead of modtime and size, so a same-size
rewrite within the filesystem timestamp granularity is detected. Requests read
an immutable snapshot, and a reload in progress no longer blocks certificate
checks.

`Config.ErrorHandler` is available for custom rejection responses, and
`GetError` returns the rejection reason.

### Signed URLs

The signed URL payload now includes the URL scheme and uses payload version
`v2`. Links generated by v1 are invalid and must be regenerated. `BindScheme`
(default true) controls scheme binding; `TrustForwardedProto` (default false)
lets a TLS-terminating proxy supply the scheme through `X-Forwarded-Proto`.

On success, the middleware removes the signature parameters without
re-parsing and re-encoding the remaining query, so parameter order and
encoding reach the handler unchanged.

### Digest

`SkipContentTypes` matches media types case-insensitively and still ignores
parameters. A hijacked connection now aborts digest finalization explicitly,
so the middleware never writes digest headers or a buffered body after the
handler takes over the connection.

### Metrics

`metrics.Metric.Counter` is now a `float64`, matching the Prometheus text
format. Counters accept positive fractional increments and store values to the
nearest 0.001; negative, NaN, and infinite increments are ignored. Gauges round
to the nearest 0.001 instead of truncating toward zero. Histograms ignore
negative, NaN, and infinite observations instead of wrapping the sum.

Label keys are length-prefixed, so label values containing NUL or any other
byte no longer corrupt the series key.

`RegisterCollector(nil)` and a typed nil collector panic at registration
instead of failing on scrape. `UnregisterCollector` no longer panics for
collectors whose dynamic type is not comparable.

`Server.Metrics()` returns a no-op registry when metrics are disabled instead
of nil, so callers can use the result without a nil check. The metrics handler
advertises the Prometheus text exposition format version 0.0.4 in its
Content-Type.

A handler that writes a response and then panics keeps its committed status in
the `http_requests_total` label instead of being relabeled 500.

### Security headers, host, and request IDs

`securityheaders.StrictTransportSecurity.ExcludeSubdomains` is replaced by
opt-in `IncludeSubdomains`, so the zero value no longer adds
`includeSubDomains`. The default CSP now includes `base-uri 'none'`,
`object-src 'none'`, `frame-src 'none'`, and `worker-src 'none'`, and the
default `X-Frame-Options` is `DENY` to match `frame-ancestors 'none'`.

`securityheaders` ignores `X-Forwarded-Proto` and `X-Forwarded-Protocol` unless
`TrustForwardedProto` is enabled, so HSTS is not sent based on a client-supplied
header. The nonce context key is the comparable `securityheaders.Key` instead
of `any`.

`host` validates `AllowedHosts` at construction and panics on empty, malformed,
or scheme-bearing entries. It also rejects malformed `Host` values such as
non-numeric or out-of-range ports instead of falling back to the raw value, and
`AllowedHosts: []string{"*"}` now works as a wildcard. `StrictPort` is checked
even when `AllowedHosts` is empty.

`requestid.Config.ContextKey` and `requestid.Get` use the comparable
`requestid.Key` instead of `any`. Client-supplied request IDs are trimmed,
limited to 128 visible-ASCII bytes, and replaced with a generated ID when they
do not meet those rules.

`realip` walks the RFC 7239 `Forwarded` header from right to left for trusted
proxies, matching its `X-Forwarded-For` handling. Trusted proxies must overwrite
`X-Real-IP` and `X-Forwarded` rather than pass client values through.

`nocache` removes the configured cache validator headers (including `ETag`)
from responses before they commit, not only from requests.

`tracer` adds `TrustIncomingTraceContext` (default true) and
`TrustForwardedProto` (default false). After routing it renames the span to the
matched route pattern, or `{method} unmatched`, when the tracer implements
`SetName`. The `http.status_code` attribute is set for implicit 200 responses
and ignores informational responses.

### OpenAPI generation

`SchemaSet` now follows the actual `encoding/json` encoding. Types that
implement `json.Marshaler` get an unconstrained schema, and nil slices, maps,
and pointers are nullable. Previously, marshaler types were documented as
objects and nil slices and maps were not nullable.

Component names no longer depend on registration order. Collisions between
types with the same name are resolved by package-qualifying both types, or by
adding a stable hash suffix when two packages share a name.

`Collect` returns an error when an operation's `Endpoint.Security` references
a scheme that `Config.Security` does not declare, and for empty or duplicate
scheme names.

`openapi.Handler` panics when `Endpoint.Status` is not zero or a final status
in the 200-599 range. A `NoContent` response accepts only zero or 204. Statuses
that cannot carry a body (204, 205, and 304) are documented without response
content.

Use `openapi.Wrap` to apply middleware to a typed handler without hiding its
operation from `Collect`. `Collect` also follows handlers that implement
`Unwrap() http.Handler`.

`Document.Handler` encodes the document once when it is called. Mutating the
document afterwards does not change what the handler serves.

### API versioning

Version names are validated when the middleware is created. Names are
normalized to lower case, gain a leading `v` when missing, and may contain only
letters, digits, dots, hyphens, and underscores after that `v`. Invalid names
and names longer than 64 characters panic in `versioning.New`.

`Static` and `StaticDir` on a version group no longer panic. They register the
single-page application at the root, because static serving is not
version-scoped; `Files` and `FilesDir` continue to honor the version prefix.

Vendor media type rewriting preserves parameters from the original
`Content-Type`, such as `charset`. Responses that cannot carry a body (1xx,
204, 205, and 304) are no longer rewritten to the vendor media type. JSON error
responses that carry a body are rewritten as well. The documentation now lists
the negotiation statuses: 400 for an unsupported API version, 406 for an
unsupported vendor media type, and 410 for a retired version.

### Pagination

`DefaultPerPage` and `DefaultMaxPerPage` are constants now, so changing them at
runtime is no longer possible and concurrent requests no longer race on
package state. Use `pagination.Config` for custom defaults:

```go
cfg := pagination.Config{PerPage: 50, MaxPerPage: 200}
limit, skip := cfg.LimitSkip(params)
cfg.WriteHeaders(w, r.URL, params, total)
```

`Defaults`, `Offset`, `LimitSkip`, `TotalPages`, `Headers`, and `WriteHeaders`
all apply the same defaults and limits. Previously `LimitSkip` returned the raw
`PerPage` (including zero and values above the maximum), and `Headers` and
`WriteHeaders` reported the raw page and per-page values while computing totals
with different defaults. `WriteHeaders` also skips the `Link` header when the
URL is nil instead of panicking.

### Storage contract

The `storage` package now documents the rules backends must follow:

- one instance is safe for concurrent use;
- `Set` copies its input and `Get` returns a copy the caller may modify;
- keys are opaque, case-sensitive strings;
- a positive TTL expires the key, zero means no expiry, and a positive TTL may
  be rounded up but never becomes "no expiry";
- the owner calls `Close` once after in-flight operations, and adapters never
  call it themselves;
- `Lock` is atomic, `Unlock` compares the lease token, and stale tokens return
  `storage.ErrLockNotHeld` without releasing the current holder.

The `Locker` methods now exchange a token:

```go
type Locker interface {
    Lock(ctx context.Context, key string, ttl time.Duration) (LockToken, bool, error)
    Unlock(ctx context.Context, key string, token LockToken) error
}
```

The same change applies to `idempotency.Store`, its `MemoryStore`, and its
`StorageAdapter`.

The new `storage/storagetest` package provides `Run`, `RunLocker`,
`RunInspector`, and `RunAll` conformance suites. Backends that kept values by
reference, used a plain delete for `Unlock`, or shared mutable state without
locking need to be updated to pass the suite.

### Basic, API key, and HMAC authentication

`basicauth` now exposes the authenticated username through
`basicauth.GetIdentity`, calls `OnSuccess` after the identity is in the request
context, and routes failures through `ErrorHandler` with `basicauth.GetError`
returning `ErrMissingCredentials` or `ErrInvalidCredentials`. The
`WWW-Authenticate` challenge is set with `Set` instead of `Add`. Basic
authentication sends credentials base64-encoded, so use it only over TLS;
`Validator` takes precedence over `Credentials` when both are set.

`apikeyauth.OnSuccess` now runs after the identity is placed in the request
context, so `GetIdentity` works inside the callback. The identity's scope slice
is still cloned per request, so handlers cannot mutate the shared compiled key.

`hmacauth.OptionalHeaders` is now enforced: a request that sends one of the
configured headers must include it in `SignedHeaders`, otherwise it is rejected
with 401. Set the field to an empty slice to disable the check. The body is
buffered before authentication to verify its hash; `MaxBodySize` bounds that
memory.

### JWT authentication

`jwtauth.Store` is now the composition of `Validator`, `Generator`, and
`Revoker`, and it no longer includes `Close`. Implement the smaller interfaces
when an application needs only one capability, and close underlying resources
yourself when the application shuts down.

`ConsumingStore` is now an optional extension to `Revoker` instead of a full
`Store`. Refresh uses `Consume` when the configured revoker implements it, so
concurrent refreshes cannot reuse a token. Wrappers around a consuming store
must forward `Consume` explicitly; embedding only `Revoker` silently selects
the non-atomic fallback.

Tokens must carry an `exp` claim unless `AllowMissingExpiration` is enabled,
and the built-in HS256 store always requires one.

`jwtauth.New` panics when neither `Validator` nor `Store` is set, matching the
other authentication middleware instead of returning a 401 on every request.
`OnSuccess` now runs after the claims and token are placed in the request
context, so `GetClaims` and `GetToken` work inside the callback. A custom
`ErrorHandler` receives a copy of the failure, so mutating it cannot change
later requests.

`HS256Config.Secret` is removed. It was never read; pass the secret to
`NewHS256Store`, `HS256Validator`, or `HS256Generator`.

### Request logging

`MaxBodySize` must be positive for body logging to run. An explicit zero
disables body logging instead of capturing an unbounded response, and a
negative value panics. The body buffer never holds more than the configured
limit.

`client_ip` is now emitted, and configured fields are always present:
`request_id` is logged as an empty string when the header is absent, and body
fields are logged when body logging is active even if the body is empty.

`uri` and `referer` redact the values of query parameters named in
`SensitiveFields`. Body masking now preserves the rest of a JSON body, including
formatting and number precision, handles nested objects and arrays, masks
`key=value` bodies such as form data, and redacts truncated or malformed JSON
entirely instead of logging it unmasked.

`requestlogger.Config.CustomFields` now returns `[]any` instead of
`[]log.Field`, and `LogErrors` is a `*bool` so a partial config cannot disable
error logging by accident.

Requests that panic are logged once with the request context before the panic
continues. If no response was written, the logged status is 500.

### Server lifecycle

`Start` now takes a context and is the only high-level entry point. It runs the
lifecycle hooks, serves every configured server (HTTP, HTTPS, metrics, HTTP/3,
and WebTransport), and shuts down gracefully when the context is canceled. A
clean shutdown returns nil.

| v1 | v2 |
|---|---|
| `server.Start()` | `server.Start(ctx)` |
| `server.StartTLS(certFile, keyFile)` | `server.Start(ctx)` with `TLS.CertFile` and `TLS.KeyFile` |
| `server.StartAutoTLS()` | `server.Start(ctx)` with `Extensions.AutocertManager` |
| `server.StartHTTP3(certFile, keyFile)` | `server.Start(ctx)` with `Extensions.HTTP3Server` |
| `server.ListenAndServeHTTP3(certFile, keyFile)` | `server.Start(ctx)` with `Extensions.HTTP3Server` |
| `server.ListenAndServeTLS` starting HTTP/3 and WebTransport | `server.Start(ctx)` |

AutoTLS is detected from `Extensions.AutocertManager`; there is no separate
AutoTLS entry point. When it is configured, `Start` also serves ACME challenges
on the HTTP address and honors `TLS.RedirectHTTP`.

The single-protocol helpers remain for callers that manage the lifecycle
themselves. They run no hooks or metrics and do not start HTTP/3 or
WebTransport:

```go
app.ListenAndServe()                         // HTTP only
app.ListenAndServeTLS("cert.pem", "key.pem") // HTTPS only
```

For a server with HTTPS and HTTP/3, configure the certificate files and the
extension, then use `Start`:

```go
h3Server := &http3.Server{Addr: ":443"}
app := zh.New(zh.Config{
    TLS: zh.TLSConfig{
        Addr:     ":443",
        CertFile: "cert.pem",
        KeyFile:  "key.pem",
    },
    Extensions: zh.ExtensionsConfig{HTTP3Server: h3Server},
})
h3Server.Handler = app

ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
defer stop()
if err := app.Start(ctx); err != nil {
    log.Fatal(err)
}
```

### Extension configuration

Extension setters are removed. Configure extensions once through
`Config.Extensions`, or through the dedicated config field where one exists:

| v1 | v2 |
|---|---|
| `server.SetHTTP3Server(h3Server)` | `Config.Extensions.HTTP3Server` |
| `server.SetWebTransportServer(wtServer)` | `Config.Extensions.WebTransportServer` |
| `server.SetWebSocketUpgrader(upgrader)` | `Config.Extensions.WebSocketUpgrader` |
| `server.SetSSEProvider(provider)` | `Config.Extensions.SSEProvider` |
| `server.SetValidator(v)` | `Config.Validator` |

Extensions that need the server as their handler are created first and wired
in two steps:

```go
h3Server := &http3.Server{Addr: ":443"}
app := zh.New(zh.Config{
    TLS:        zh.TLSConfig{Addr: ":443"},
    Extensions: zh.ExtensionsConfig{HTTP3Server: h3Server},
})
h3Server.Handler = app
```

The getters (`Server.WebSocketUpgrader()`, `Server.SSEProvider()`, and
`Server.Validator()`) still report the configured implementations. Because
extensions cannot change after construction, the data plane and lifecycle
methods always observe the same instances.

### Standard library adapter

`log.StdLogger` still returns a `*log.Logger`, but it now accepts a
`*slog.Logger` and writes at error level:

```go
server.ErrorLog = log.StdLogger(logger)
```

## Compatibility verification

v2 is a new major version, so every incompatible change is intentional. The
public API was compared with v1.9.1 using `apidiff`; the differences are the
API changes recorded in this guide and the module path move. No earlier v2
release exists to compare against, so v1.9.1 is the baseline for the 2.0.0
release.
