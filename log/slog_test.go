package log

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestNewDefaultLogger(t *testing.T) {
	logger := NewDefaultLogger()
	zhtest.AssertNotNil(t, logger)
	logger.Info("hello")
}

func TestFromContextFallback(t *testing.T) {
	logger := FromContext(context.Background())
	zhtest.AssertEqual(t, slog.Default(), logger)

	var nilCtx context.Context
	logger = FromContext(nilCtx)
	zhtest.AssertEqual(t, slog.Default(), logger)
}

func TestWithLoggerRoundTrip(t *testing.T) {
	custom := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	ctx := WithLogger(context.Background(), custom)
	zhtest.AssertEqual(t, custom, FromContext(ctx))
}

func TestWithLoggerNilUsesDefault(t *testing.T) {
	ctx := WithLogger(context.Background(), nil)
	zhtest.AssertEqual(t, slog.Default(), FromContext(ctx))
}

func TestWithLoggerNilContext(t *testing.T) {
	custom := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	var nilCtx context.Context
	ctx := WithLogger(nilCtx, custom)
	zhtest.AssertEqual(t, custom, FromContext(ctx))
}

func TestStdLogger(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	std := StdLogger(logger)
	std.Print("standard message")

	output := buf.String()
	zhtest.AssertContains(t, output, "standard message")
	zhtest.AssertContains(t, output, "level=ERROR")
}

func TestStdLoggerNil(t *testing.T) {
	buf := &bytes.Buffer{}
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(original) })

	std := StdLogger(nil)
	std.Print("fallback message")
	zhtest.AssertContains(t, buf.String(), "fallback message")
}

func TestFromContextLoggerHandlesAttrs(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(buf, nil))
	ctx := WithLogger(context.Background(), logger)

	FromContext(ctx).Info("request", "method", "GET", "status", 200)

	output := buf.String()
	zhtest.AssertContains(t, output, `"method":"GET"`)
	zhtest.AssertContains(t, output, `"status":200`)
	zhtest.AssertTrue(t, strings.Contains(output, `"msg":"request"`))
}
