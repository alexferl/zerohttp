# zerolog Integration Example

This example demonstrates how to use [zerolog](https://github.com/rs/zerolog)
(a high-performance structured logging library) with zerohttp.

## Features

- Structured logging with zerolog
- Console output with pretty formatting
- A `slog.Handler` implementation that forwards slog records to zerolog
- Attribute handling for errors, groups, and structured values

## Running the Example

```bash
# Install dependencies
go mod tidy

# Run the server
go run .
```

The server starts on `http://localhost:8080`.

## Endpoints

| Endpoint | Description                                      |
|----------|--------------------------------------------------|
| `GET /`  | Returns a JSON response and logs an info message |

## Log Output

When you visit `http://localhost:8080`, you'll see structured log output:

```
2026-03-14T10:30:00Z |INFO| main.go:26 > I'm a log!
```

## Project Structure

- `main.go` - Server setup with a slog logger backed by zerolog
- `adapter.go` - `slog.Handler` that writes records through zerolog

## How It Works

zerohttp accepts any `*slog.Logger` in `Config.Logger`. The adapter implements
`slog.Handler`, so `slog.New` turns it into a logger that zerohttp and your
handlers can use:

```go
zl := zerolog.New(zerolog.ConsoleWriter{Out: os.Stdout}).
    Level(zerolog.InfoLevel).
    With().
    Timestamp().
    Caller().
    Logger()

logger := slog.New(NewZerologAdapter(zl))

app := zh.New(zh.Config{
    Logger: logger,
})
```

The handler maps slog levels to zerolog levels, forwards attributes, and passes
the request context to zerolog's `Ctx` method. Now all zerohttp logging (request
logging, errors, and your own messages) is written through zerolog.

The same pattern works for other logging libraries: implement `slog.Handler`,
wrap it with `slog.New`, and pass the result to `Config.Logger`.
