# Logger Example

This example demonstrates runtime log level filtering with `log/slog` and a
`slog.LevelVar`.

## Running

```bash
go run main.go
```

## Endpoints

### GET /demo

Logs messages at all levels (Debug, Info, Warn, Error) since the level is set to
`slog.LevelDebug`.

```bash
curl http://localhost:8080/demo
```

Expected output in console:

```
time=... level=DEBUG msg="This is a debug message"
time=... level=INFO msg="This is an info message"
time=... level=WARN msg="This is a warning message"
time=... level=ERROR msg="This is an error message"
```

### GET /filter

Demonstrates filtering by changing the level to `slog.LevelWarn`. Only Warn and
Error messages are logged.

```bash
curl http://localhost:8080/filter
```

Expected output in console:

```
time=... level=WARN msg="This warning message WILL be logged"
time=... level=ERROR msg="This error message WILL be logged"
```

## Available Log Levels

| Level            | Value | Description                    |
|------------------|-------|--------------------------------|
| `slog.LevelDebug` | -4   | Most verbose - logs everything |
| `slog.LevelInfo`  | 0    | Default - logs Info and above  |
| `slog.LevelWarn`  | 4    | Logs warnings and errors       |
| `slog.LevelError` | 8    | Logs only errors               |

## Usage

```go
level := new(slog.LevelVar)
level.Set(slog.LevelDebug)  // Show all messages

logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
    Level: level,
}))

app := zh.New(zh.Config{
    Logger: logger,
})
```

Change the level at runtime:

```go
level.Set(slog.LevelWarn)
```
