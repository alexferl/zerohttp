# benchmarks

In-process benchmarks comparing zerohttp with chi, echo, gin, Fiber, and
`net/http` on identical workloads. This is a separate module so the framework
dependencies stay out of zerohttp's `go.mod`.

## Workloads

| Benchmark | What it does |
|---|---|
| `BenchmarkGetRouting` | `GET /users/{id}`, read the path parameter, write a precomputed JSON body |
| `BenchmarkGetMiddleware3` | the same route behind three no-op middlewares |
| `BenchmarkPostJSON` | `POST /users`, decode a small JSON body with `encoding/json`, write a precomputed response |

Every framework gets the same handler behavior: the same response bytes, the
same header, and the same JSON decoding path. The response writer discards
writes and the request body is a reusable reader, so the numbers isolate
framework dispatch instead of test harness allocations.

Fiber is driven through its native fasthttp `RequestCtx` rather than
`app.Test`, because `app.Test` converts to and from `net/http` on every call
and measures the test adapter instead of the framework.

## Running

```bash
cd benchmarks
make bench      # writes results.txt
make compare    # runs benchstat on results.txt
```

Or directly:

```bash
go test -run xxx -bench . -benchmem -count=6 -cpu=1,4,12 -timeout 30m > results.txt
benchstat results.txt
```

`benchstat` can be installed with:

```bash
go install golang.org/x/perf/cmd/benchstat@latest
```

## Caveats

These are microbenchmarks, not end-to-end server benchmarks. There is no
network, no TLS, and no real client. They measure router dispatch, middleware
chaining, and handler overhead, which is where the frameworks differ. They say
nothing about throughput under concurrency, latency under load, or memory
behavior of a running server.

Results depend on the machine, Go version, and framework versions pinned in
`go.mod`. Treat them as a comparison on one machine, not as absolute numbers.
