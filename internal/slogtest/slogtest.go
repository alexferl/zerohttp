// Package slogtest provides a slog.Handler that records log records for tests.
package slogtest

import (
	"context"
	"log/slog"
	"slices"
	"sync"
)

// Record is a captured log record.
type Record struct {
	Level   slog.Level
	Message string
	Attrs   map[string]any
}

type state struct {
	mu      sync.Mutex
	records []Record
}

// Handler is a slog.Handler that keeps every record in memory.
type Handler struct {
	state *state
	attrs []slog.Attr
}

// New returns an empty recording handler.
func New() *Handler {
	return &Handler{state: &state{}}
}

// Logger returns a slog.Logger backed by the handler.
func (h *Handler) Logger() *slog.Logger {
	return slog.New(h)
}

// Enabled reports true for every level.
func (h *Handler) Enabled(context.Context, slog.Level) bool {
	return true
}

// Handle records the entry and its attributes.
func (h *Handler) Handle(_ context.Context, record slog.Record) error {
	attrs := make(map[string]any, len(h.attrs)+record.NumAttrs())
	for _, attr := range h.attrs {
		addAttr(attrs, attr)
	}
	record.Attrs(func(attr slog.Attr) bool {
		addAttr(attrs, attr)
		return true
	})

	h.state.mu.Lock()
	h.state.records = append(h.state.records, Record{
		Level:   record.Level,
		Message: record.Message,
		Attrs:   attrs,
	})
	h.state.mu.Unlock()
	return nil
}

// WithAttrs returns a handler that attaches attrs to every record.
func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	all := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	all = append(all, h.attrs...)
	all = append(all, attrs...)
	return &Handler{state: h.state, attrs: all}
}

// WithGroup returns the handler unchanged. Groups are flattened.
func (h *Handler) WithGroup(string) slog.Handler {
	return h
}

// Records returns a copy of every captured record.
func (h *Handler) Records() []Record {
	h.state.mu.Lock()
	defer h.state.mu.Unlock()
	out := make([]Record, len(h.state.records))
	copy(out, h.state.records)
	return out
}

// Messages returns the messages logged at level.
func (h *Handler) Messages(level slog.Level) []string {
	var messages []string
	for _, record := range h.Records() {
		if record.Level == level {
			messages = append(messages, record.Message)
		}
	}
	return messages
}

// Attrs returns the attributes of the last record at level with message.
func (h *Handler) Attrs(level slog.Level, message string) map[string]any {
	records := h.Records()
	for _, record := range slices.Backward(records) {
		if record.Level == level && record.Message == message {
			return record.Attrs
		}
	}
	return nil
}

// Reset removes every captured record.
func (h *Handler) Reset() {
	h.state.mu.Lock()
	h.state.records = nil
	h.state.mu.Unlock()
}

func addAttr(attrs map[string]any, attr slog.Attr) {
	attr.Value = attr.Value.Resolve()
	if attr.Value.Kind() == slog.KindGroup {
		for _, groupAttr := range attr.Value.Group() {
			addAttr(attrs, groupAttr)
		}
		return
	}
	attrs[attr.Key] = attr.Value.Any()
}
