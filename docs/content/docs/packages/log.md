---
title: Logging
weight: 50
---

zerohttp logs through Go's standard [`log/slog`](https://pkg.go.dev/log/slog)
package. `Config.Logger` accepts any `*slog.Logger`; when it is nil, the server
uses `slog.Default()`.

## Default logger

`zh.New()` uses `slog.Default()` unless you provide a logger. `log.NewDefaultLogger`
returns a ready-to-use text logger at Info level:

```go
app := zh.New(zh.Config{
    Logger: log.NewDefaultLogger(),
})
```

## Levels and formatting

Levels and output formatting belong to the slog handler, not to zerohttp. Use a
`slog.LevelVar` when the level must change at runtime:

```go
level := new(slog.LevelVar)
level.Set(slog.LevelDebug)

logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: level,
}))

app := zh.New(zh.Config{Logger: logger})
```

Changing `level` affects every logger derived from that handler.

## Fields

Pass key/value pairs directly, or use `slog.Attr` helpers:

```go
logger.Info("request completed",
    "method", r.Method,
    "path", r.URL.Path,
    "status", status,
    "duration", time.Since(start),
)

logger.Error("query failed", "error", err)
```

Inside a handler, `log.FromContext(r.Context())` returns the server's logger,
already carrying request context:

```go
logger := log.FromContext(r.Context())
logger.Info("handling request", "user_id", userID)
```

## Request context

The server injects its configured logger into every request context.
`log.WithLogger` attaches one to a context you create yourself:

```go
ctx := log.WithLogger(context.Background(), logger)
```

`log.FromContext` returns `slog.Default()` when the context carries no logger.

## Custom handlers

`Config.Logger` is a `*slog.Logger`, so any logging library with a `slog.Handler`
works. Wrap the handler with `slog.New`:

```go
logger := slog.New(zerologAdapter)
app := zh.New(zh.Config{Logger: logger})
```

The examples repository includes a complete
[zerolog handler](https://github.com/zerohttp-dev/zerohttp/tree/v2/examples/third_party/zerolog).

## Standard library bridging

When an API requires a `*log.Logger`, adapt a slog logger with `log.StdLogger`:

```go
server.ErrorLog = log.StdLogger(logger)
```

The returned logger writes at error level.

## API reference

[`log` on pkg.go.dev](https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2/log)
