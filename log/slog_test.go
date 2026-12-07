package log

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/alexferl/zerohttp/zhtest"
)

func newTestSlogLogger(buf *bytes.Buffer) *SlogLogger {
	return NewSlogLogger(slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})))
}

func decodeSlogEntry(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("failed to decode slog output %q: %v", buf.String(), err)
	}
	return entry
}

func TestNewSlogLogger(t *testing.T) {
	t.Run("nil logger uses slog.Default", func(t *testing.T) {
		logger := NewSlogLogger(nil)
		zhtest.AssertNotNil(t, logger)
		zhtest.AssertNotNil(t, logger.logger)
	})

	t.Run("custom logger", func(t *testing.T) {
		buf := &bytes.Buffer{}
		logger := newTestSlogLogger(buf)
		logger.Info("hello")
		zhtest.AssertContains(t, buf.String(), "hello")
	})
}

func TestSlogLoggerLevels(t *testing.T) {
	tests := []struct {
		name     string
		log      func(*SlogLogger, string)
		expected string
	}{
		{"Debug", func(l *SlogLogger, msg string) { l.Debug(msg) }, "DEBUG"},
		{"Info", func(l *SlogLogger, msg string) { l.Info(msg) }, "INFO"},
		{"Warn", func(l *SlogLogger, msg string) { l.Warn(msg) }, "WARN"},
		{"Error", func(l *SlogLogger, msg string) { l.Error(msg) }, "ERROR"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := &bytes.Buffer{}
			tt.log(newTestSlogLogger(buf), "message")

			entry := decodeSlogEntry(t, buf)
			zhtest.AssertEqual(t, tt.expected, entry["level"])
			zhtest.AssertEqual(t, "message", entry["msg"])
		})
	}
}

func TestSlogLoggerFields(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := newTestSlogLogger(buf)
	logger.Info("request", F("method", "GET"), F("status", 200), E(errors.New("boom")))

	entry := decodeSlogEntry(t, buf)
	zhtest.AssertEqual(t, "GET", entry["method"])
	zhtest.AssertEqual(t, float64(200), entry["status"])
	zhtest.AssertEqual(t, "boom", entry["error"])
}

func TestSlogLoggerWithFields(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := newTestSlogLogger(buf).WithFields(F("service", "api"))
	logger.Info("request", F("method", "GET"))

	entry := decodeSlogEntry(t, buf)
	zhtest.AssertEqual(t, "api", entry["service"])
	zhtest.AssertEqual(t, "GET", entry["method"])
}

type contextKey struct{}

type contextCapturingHandler struct {
	slog.Handler
	ctx context.Context
}

func (h *contextCapturingHandler) Handle(ctx context.Context, record slog.Record) error {
	h.ctx = ctx
	return h.Handler.Handle(ctx, record)
}

func (h *contextCapturingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &contextCapturingHandler{Handler: h.Handler.WithAttrs(attrs), ctx: h.ctx}
}

func (h *contextCapturingHandler) WithGroup(name string) slog.Handler {
	return &contextCapturingHandler{Handler: h.Handler.WithGroup(name), ctx: h.ctx}
}

func TestSlogLoggerWithContext(t *testing.T) {
	buf := &bytes.Buffer{}
	handler := &contextCapturingHandler{Handler: slog.NewJSONHandler(buf, nil)}
	logger := NewSlogLogger(slog.New(handler))

	ctx := context.WithValue(context.Background(), contextKey{}, "request-id")
	logger.WithContext(ctx).Info("message")

	zhtest.AssertNotNil(t, handler.ctx)
	zhtest.AssertEqual(t, "request-id", handler.ctx.Value(contextKey{}))
}

func TestSlogLoggerPanic(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := newTestSlogLogger(buf)

	zhtest.AssertPanic(t, func() {
		logger.Panic("panic message", F("key", "value"))
	})

	output := buf.String()
	zhtest.AssertContains(t, output, "panic message")
	zhtest.AssertContains(t, output, `"level":"ERROR"`)
	zhtest.AssertContains(t, output, `"key":"value"`)
}

func TestSlogLoggerLevelFiltering(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := NewSlogLogger(slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{
		Level: slog.LevelWarn,
	})))

	logger.Debug("debug message")
	logger.Info("info message")
	logger.Warn("warn message")

	output := buf.String()
	zhtest.AssertNotContains(t, output, "debug message")
	zhtest.AssertNotContains(t, output, "info message")
	zhtest.AssertContains(t, output, "warn message")
	zhtest.AssertEqual(t, 1, strings.Count(output, "\n"))
}
