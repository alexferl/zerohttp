package slogtest

import (
	"context"
	"log/slog"
	"testing"
)

func TestHandlerRecords(t *testing.T) {
	handler := New()
	if !handler.Enabled(context.Background(), slog.LevelDebug) {
		t.Fatal("handler should be enabled for every level")
	}

	logger := handler.Logger().
		With("service", "test").
		WithGroup("request")
	logger.Info("hello", "count", 1, slog.Group("user", "id", 7))

	records := handler.Records()
	if len(records) != 1 {
		t.Fatalf("Records() = %d records, want 1", len(records))
	}

	record := records[0]
	if record.Level != slog.LevelInfo {
		t.Fatalf("record level = %v, want %v", record.Level, slog.LevelInfo)
	}
	if record.Message != "hello" {
		t.Fatalf("record message = %q, want %q", record.Message, "hello")
	}
	if got := record.Attrs["service"]; got != "test" {
		t.Fatalf("service attr = %v, want test", got)
	}
	if got := record.Attrs["count"]; got != int64(1) {
		t.Fatalf("count attr = %v, want 1", got)
	}
	if got := record.Attrs["id"]; got != int64(7) {
		t.Fatalf("grouped id attr = %v, want 7", got)
	}

	messages := handler.Messages(slog.LevelInfo)
	if len(messages) != 1 || messages[0] != "hello" {
		t.Fatalf("Messages(LevelInfo) = %v, want [hello]", messages)
	}

	attrs := handler.Attrs(slog.LevelInfo, "hello")
	if attrs == nil || attrs["service"] != "test" {
		t.Fatalf("Attrs(LevelInfo, hello) = %v, want service=test", attrs)
	}
	if attrs := handler.Attrs(slog.LevelError, "missing"); attrs != nil {
		t.Fatalf("Attrs for missing record = %v, want nil", attrs)
	}

	handler.Reset()
	if records := handler.Records(); len(records) != 0 {
		t.Fatalf("Records() after Reset = %d, want 0", len(records))
	}
}
