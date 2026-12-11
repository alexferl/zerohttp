package main

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"github.com/rs/zerolog"
)

// ZerologAdapter is a slog.Handler that writes records through zerolog.
type ZerologAdapter struct {
	logger zerolog.Logger
	attrs  []slog.Attr
	groups []string
}

// NewZerologAdapter creates a new zerolog adapter.
func NewZerologAdapter(logger zerolog.Logger) *ZerologAdapter {
	return &ZerologAdapter{logger: logger}
}

// NewZerologAdapterDefault creates a zerolog adapter with default configuration.
func NewZerologAdapterDefault() *ZerologAdapter {
	logger := zerolog.New(os.Stdout).With().Timestamp().Logger()
	return &ZerologAdapter{logger: logger}
}

// Enabled reports whether the handler handles records at the given level.
func (z *ZerologAdapter) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.Level(z.logger.GetLevel())
}

// Handle writes the record to zerolog.
func (z *ZerologAdapter) Handle(ctx context.Context, record slog.Record) error {
	event := z.event(record.Level)
	if ctx != nil {
		event = event.Ctx(ctx)
	}

	prefix := strings.Join(z.groups, ".")
	for _, attr := range z.attrs {
		z.addAttr(event, prefix, attr)
	}
	record.Attrs(func(attr slog.Attr) bool {
		z.addAttr(event, prefix, attr)
		return true
	})

	event.Msg(record.Message)
	return nil
}

// WithAttrs returns a handler that attaches attrs to every record.
func (z *ZerologAdapter) WithAttrs(attrs []slog.Attr) slog.Handler {
	clone := *z
	clone.attrs = append(append([]slog.Attr(nil), z.attrs...), attrs...)
	return &clone
}

// WithGroup returns a handler that prefixes nested attrs with the group name.
func (z *ZerologAdapter) WithGroup(name string) slog.Handler {
	clone := *z
	clone.groups = append(append([]string(nil), z.groups...), name)
	return &clone
}

func (z *ZerologAdapter) event(level slog.Level) *zerolog.Event {
	switch {
	case level >= slog.LevelError:
		return z.logger.Error()
	case level >= slog.LevelWarn:
		return z.logger.Warn()
	case level >= slog.LevelInfo:
		return z.logger.Info()
	default:
		return z.logger.Debug()
	}
}

func (z *ZerologAdapter) addAttr(event *zerolog.Event, prefix string, attr slog.Attr) {
	attr.Value = attr.Value.Resolve()

	// Add any groups set with WithGroup before flattening the attr.
	groupPrefix := joinKey(prefix, strings.Join(z.groups, "."))
	if attr.Value.Kind() == slog.KindGroup {
		groupPrefix = joinKey(groupPrefix, attr.Key)
		for _, groupAttr := range attr.Value.Group() {
			z.addAttr(event, groupPrefix, groupAttr)
		}
		return
	}

	key := joinKey(groupPrefix, attr.Key)
	if err, ok := attr.Value.Any().(error); ok {
		event.AnErr(key, err)
		return
	}
	event.Interface(key, attr.Value.Any())
}

func joinKey(prefix, key string) string {
	if prefix == "" {
		return key
	}
	if key == "" {
		return prefix
	}
	return prefix + "." + key
}
