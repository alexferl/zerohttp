package log

import (
	"context"
	stdlog "log"
	"log/slog"
	"os"
)

// loggerKey is the unexported context key for the request-scoped logger.
type loggerKey struct{}

// NewDefaultLogger returns a logger that writes structured text to stdout at
// info level. It is the logger zerohttp uses when Config.Logger is nil and
// slog.Default() is not desired.
func NewDefaultLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
}

// FromContext returns the logger stored in ctx by [WithLogger]. If ctx carries
// no logger, it returns [slog.Default].
func FromContext(ctx context.Context) *slog.Logger {
	if ctx != nil {
		if logger, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok && logger != nil {
			return logger
		}
	}
	return slog.Default()
}

// WithLogger returns a copy of ctx carrying logger. A nil logger is replaced
// with [slog.Default], so callers never retrieve a nil logger.
func WithLogger(ctx context.Context, logger *slog.Logger) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if logger == nil {
		logger = slog.Default()
	}
	return context.WithValue(ctx, loggerKey{}, logger)
}

// StdLogger returns a standard library logger that writes records through
// logger's handler at error level. It is intended for integrations such as
// http.Server.ErrorLog that require a *log.Logger.
func StdLogger(logger *slog.Logger) *stdlog.Logger {
	if logger == nil {
		logger = slog.Default()
	}
	return slog.NewLogLogger(logger.Handler(), slog.LevelError)
}
