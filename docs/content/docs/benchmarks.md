---
title: Benchmarks
weight: 7
---

In-process comparison against `net/http`, Echo, Fiber, Gin, and Chi on the same
routes and handlers. Median of 6 runs at `GOMAXPROCS=12` on an Apple M2 Pro with
Go 1.27.4. There is no network involved.

| Framework | GET `/users/{id}` | GET + 3 middleware | POST JSON decode | Allocs (GET) |
|---|---:|---:|---:|---:|
| zerohttp | 127 ns | 133 ns | 404 ns | 2 |
| `net/http` | 123 ns | 130 ns | 398 ns | 2 |
| Echo | **55 ns** | **81 ns** | 358 ns | **0** |
| Fiber | 90 ns | 107 ns | **241 ns** | **0** |
| Gin | 162 ns | 173 ns | 473 ns | 3 |
| Chi | 277 ns | 285 ns | 476 ns | 5 |

## What this means

zerohttp routes through `net/http`'s `ServeMux`, so it tracks the standard
library within noise and adds no allocations of its own. The two allocations
per GET come from `ServeMux` wildcard matching and setting the response
`Content-Type`.

Echo and Fiber use their own routing and context pooling. Fiber runs on
fasthttp rather than `net/http`, so it is not a like-for-like server
comparison. Echo's radix tree and pooled context win the routing benchmarks;
Fiber's `[]byte`-based JSON handling wins the decode benchmark.

## Caveats

These are microbenchmarks. They measure router dispatch, middleware chaining,
and handler overhead, which is where the frameworks differ. They say nothing
about throughput under concurrency, latency under load, or memory behavior of a
running server. Results depend on the machine, Go version, and the framework
versions pinned in the benchmark module.

## Reproduce

The harness lives in
[`benchmarks/`](https://github.com/alexferl/zerohttp/tree/master/benchmarks)
in the repository:

```bash
cd benchmarks
make bench
make compare
```

`make compare` runs `benchstat` over the results. See the
[benchmarks README](https://github.com/alexferl/zerohttp/tree/master/benchmarks)
for the workload definitions and methodology.
