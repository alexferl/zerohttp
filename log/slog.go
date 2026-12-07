package log

import (
	"context"
	"log/slog"
	"os"
	"runtime"
	"time"
)

// Ensure SlogLogger implements Logger
var _ Logger = (*SlogLogger)(nil)

// SlogLogger adapts a [slog.Logger] to the Logger interface.
//
// Panic and Fatal are logged at [slog.LevelError], then panic or exit.
// Fields passed to WithFields are attached with [slog.Logger.With].
type SlogLogger struct {
	logger *slog.Logger
	ctx    context.Context
}

// NewSlogLogger creates a Logger backed by the provided slog.Logger.
// If logger is nil, [slog.Default] is used.
func NewSlogLogger(logger *slog.Logger) *SlogLogger {
	if logger == nil {
		logger = slog.Default()
	}
	return &SlogLogger{logger: logger}
}

// Debug logs a debug message with optional fields.
func (l *SlogLogger) Debug(msg string, fields ...Field) {
	l.log(slog.LevelDebug, msg, fields)
}

// Info logs an info message with optional fields.
func (l *SlogLogger) Info(msg string, fields ...Field) {
	l.log(slog.LevelInfo, msg, fields)
}

// Warn logs a warning message with optional fields.
func (l *SlogLogger) Warn(msg string, fields ...Field) {
	l.log(slog.LevelWarn, msg, fields)
}

// Error logs an error message with optional fields.
func (l *SlogLogger) Error(msg string, fields ...Field) {
	l.log(slog.LevelError, msg, fields)
}

// Panic logs a panic message at error level and panics.
func (l *SlogLogger) Panic(msg string, fields ...Field) {
	l.log(slog.LevelError, msg, fields)
	panic(msg)
}

// Fatal logs a fatal message at error level and exits with code 1.
func (l *SlogLogger) Fatal(msg string, fields ...Field) {
	l.log(slog.LevelError, msg, fields)
	os.Exit(1)
}

// WithFields returns a logger with the fields attached.
func (l *SlogLogger) WithFields(fields ...Field) Logger {
	return &SlogLogger{
		logger: l.logger.With(fieldsToArgs(fields)...),
		ctx:    l.ctx,
	}
}

// WithContext returns a logger that passes ctx to the slog handler.
func (l *SlogLogger) WithContext(ctx context.Context) Logger {
	if ctx == nil {
		ctx = context.Background()
	}
	return &SlogLogger{logger: l.logger, ctx: ctx}
}

func (l *SlogLogger) log(level slog.Level, msg string, fields []Field) {
	ctx := l.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if !l.logger.Enabled(ctx, level) {
		return
	}

	// Build the record explicitly so fields are attached as attributes and the
	// handler remains responsible for level filtering and output.
	var pcs [1]uintptr
	runtime.Callers(3, pcs[:])
	record := slog.NewRecord(time.Now(), level, msg, pcs[0])
	record.AddAttrs(fieldsToAttrs(fields)...)
	_ = l.logger.Handler().Handle(ctx, record)
}

func fieldsToAttrs(fields []Field) []slog.Attr {
	if len(fields) == 0 {
		return nil
	}
	attrs := make([]slog.Attr, 0, len(fields))
	for _, field := range fields {
		attrs = append(attrs, slog.Any(field.Key, field.Value))
	}
	return attrs
}

func fieldsToArgs(fields []Field) []any {
	if len(fields) == 0 {
		return nil
	}
	args := make([]any, 0, len(fields)*2)
	for _, field := range fields {
		args = append(args, field.Key, field.Value)
	}
	return args
}
