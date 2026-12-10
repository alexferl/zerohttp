---
title: Logging
weight: 50
---

`log` defines a small structured logging interface. zerohttp uses it internally, and you can replace the implementation without pulling a logging library into the core.

## Default logger

`zh.New()` uses a built-in logger that writes through the standard library:

```go
logger := log.NewDefaultLogger()
logger.SetLevel(log.DebugLevel)

app := zh.New(zh.Config{Logger: logger})
```

| Level | Value | Use |
|---|---|---|
| `log.DebugLevel` | 0 | Most verbose |
| `log.InfoLevel` | 1 | Default |
| `log.WarnLevel` | 2 | |
| `log.ErrorLevel` | 3 | |
| `log.PanicLevel` | 4 | |
| `log.FatalLevel` | 5 | Least verbose |

Messages below the configured level are discarded. `GetLevel` returns the current level. `SetColorize(false)` disables colored output.

## Fields

Create structured fields with `F`, and use the `E` and `P` helpers for errors and panics:

```go
logger.Info("request completed",
    log.F("method", r.Method),
    log.F("path", r.URL.Path),
    log.F("status", status),
    log.F("duration", time.Since(start)),
)

logger.Error("query failed", log.E(err))
```

## slog adapter

Forward to a `slog.Logger`:

```go
logger := log.NewSlogLogger(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
app := zh.New(zh.Config{Logger: logger})
```

`Panic` and `Fatal` are logged at error level before panicking or exiting.

## Custom loggers

Implement `log.Logger`:

```go
type Logger interface {
    Debug(msg string, fields ...log.Field)
    Info(msg string, fields ...log.Field)
    Warn(msg string, fields ...log.Field)
    Error(msg string, fields ...log.Field)
    Panic(msg string, fields ...log.Field)
    Fatal(msg string, fields ...log.Field)
    WithFields(fields ...log.Field) log.Logger
    WithContext(ctx context.Context) log.Logger
}
```

The `zerohttp-contrib` repository has a ready-made
[zerolog adapter](https://alexferl.github.io/zerohttp-contrib/docs/adapters/zerolog/).

## Global logger

Some packages cannot receive a logger through configuration. Set the package-level fallback during startup:

```go
log.SetGlobalLogger(myLogger)
logger := log.GetGlobalLogger()
```

It defaults to `log.NoopLogger`, so calls are safe before configuration.

## API reference

[`log` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/log)
