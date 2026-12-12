package trace

import (
	"context"
	"errors"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestAttributeHelpers(t *testing.T) {
	tests := []struct {
		name    string
		attr    Attribute
		wantKey string
		wantVal any
	}{
		{"String", String("key", "value"), "key", "value"},
		{"Int", Int("count", 42), "count", 42},
		{"Int64", Int64("size", 9223372036854775807), "size", int64(9223372036854775807)},
		{"Float64", Float64("pi", 3.14), "pi", 3.14},
		{"Bool", Bool("active", true), "active", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.wantKey, tt.attr.Key)
			zhtest.AssertEqual(t, tt.wantVal, tt.attr.Value)
		})
	}
}

func TestNoopTracer(t *testing.T) {
	tracer := NewNoopTracer()

	ctx := context.Background()
	ctx, span := tracer.Start(ctx, "test-span",
		WithAttributes(String("key", "value")),
	)

	// No-op should not panic
	span.SetAttributes(String("another", "attr"))
	span.SetStatus(CodeOk, "success")
	span.RecordError(errors.New("test error"))
	span.End()

	// The returned context carries the no-op span.
	zhtest.AssertNotNil(t, ctx)
	zhtest.AssertNotNil(t, SpanFromContext(ctx))
}

func TestContextWithSpan(t *testing.T) {
	tracer := NewNoopTracer()

	ctx := context.Background()
	_, span := tracer.Start(ctx, "test")

	// Store span in context
	ctx = ContextWithSpan(ctx, span)

	// Retrieve span from context
	retrieved := SpanFromContext(ctx)
	zhtest.AssertNotNil(t, retrieved)

	// A context without a span returns a usable no-op span, not nil.
	span = SpanFromContext(context.Background())
	zhtest.AssertNotNil(t, span)
	span.SetAttributes(String("noop", "safe"))
	span.SetStatus(CodeOk, "")
	span.RecordError(errors.New("ignored"))
	span.End()

	// A nil context is safe too.
	zhtest.AssertNotNil(t, SpanFromContext(nil)) //nolint:staticcheck // nil is the behavior under test
}

func TestSpanConfig(t *testing.T) {
	cfg := &SpanConfig{}

	// Apply WithAttributes
	opt := WithAttributes(
		String("key1", "val1"),
		Int("key2", 42),
	)
	opt(cfg)

	zhtest.AssertEqual(t, 2, len(cfg.Attributes))
}

func TestErrorConfig(t *testing.T) {
	cfg := &ErrorConfig{}

	// Apply WithErrorAttributes
	opt := WithErrorAttributes(String("error.type", "test"))
	opt(cfg)

	zhtest.AssertEqual(t, 1, len(cfg.Attributes))
}

func TestThirdPartySpanOption(t *testing.T) {
	custom := SpanOption(func(cfg *SpanConfig) {
		cfg.Attributes = append(cfg.Attributes, String("custom", "value"))
	})

	attrs := AttributesFromSpanOptions(
		WithAttributes(String("builtin", "yes")),
		custom,
	)
	zhtest.AssertEqual(t, 2, len(attrs))
	zhtest.AssertEqual(t, "builtin", attrs[0].Key)
	zhtest.AssertEqual(t, "custom", attrs[1].Key)
}

func TestThirdPartyErrorOption(t *testing.T) {
	custom := ErrorOption(func(cfg *ErrorConfig) {
		cfg.Attributes = append(cfg.Attributes, String("custom", "value"))
	})

	attrs := AttributesFromErrorOptions(
		WithErrorAttributes(String("builtin", "yes")),
		custom,
	)
	zhtest.AssertEqual(t, 2, len(attrs))
	zhtest.AssertEqual(t, "builtin", attrs[0].Key)
	zhtest.AssertEqual(t, "custom", attrs[1].Key)
}

func TestAttributesFromSpanOptions(t *testing.T) {
	attrs := AttributesFromSpanOptions(
		WithAttributes(String("key1", "val1"), Int("key2", 42)),
		WithAttributes(Bool("key3", true)),
	)
	zhtest.AssertEqual(t, 3, len(attrs))
	zhtest.AssertEqual(t, "key1", attrs[0].Key)
	zhtest.AssertEqual(t, "key3", attrs[2].Key)

	// No options and nil options must be safe.
	zhtest.AssertEqual(t, 0, len(AttributesFromSpanOptions()))
	zhtest.AssertEqual(t, 0, len(AttributesFromSpanOptions(nil)))
}

func TestAttributesFromErrorOptions(t *testing.T) {
	attrs := AttributesFromErrorOptions(
		WithErrorAttributes(String("error.type", "test")),
	)
	zhtest.AssertEqual(t, 1, len(attrs))
	zhtest.AssertEqual(t, "error.type", attrs[0].Key)

	zhtest.AssertEqual(t, 0, len(AttributesFromErrorOptions()))
	zhtest.AssertEqual(t, 0, len(AttributesFromErrorOptions(nil)))
}

func TestCodeConstants(t *testing.T) {
	zhtest.AssertEqual(t, 0, int(CodeUnset))
	zhtest.AssertEqual(t, 1, int(CodeOk))
	zhtest.AssertEqual(t, 2, int(CodeError))
}

// mockTracer is a test tracer that records span creation
type mockTracer struct {
	spans []*mockSpan
}

func (m *mockTracer) Start(ctx context.Context, name string, opts ...SpanOption) (context.Context, Span) {
	span := &mockSpan{name: name}
	m.spans = append(m.spans, span)

	span.attributes = AttributesFromSpanOptions(opts...)

	return ContextWithSpan(ctx, span), span
}

type mockSpan struct {
	name       string
	statusCode Code
	statusDesc string
	attributes []Attribute
	errors     []error
	ended      bool
}

func (m *mockSpan) End() {
	m.ended = true
}

func (m *mockSpan) SetStatus(code Code, description string) {
	m.statusCode = code
	m.statusDesc = description
}

func (m *mockSpan) SetAttributes(attrs ...Attribute) {
	m.attributes = append(m.attributes, attrs...)
}

func (m *mockSpan) RecordError(err error, opts ...ErrorOption) {
	m.errors = append(m.errors, err)
}

func TestMockTracer(t *testing.T) {
	mock := &mockTracer{}
	ctx := context.Background()

	ctx, span := mock.Start(ctx, "test-operation",
		WithAttributes(String("service", "test")),
	)

	zhtest.AssertEqual(t, 1, len(mock.spans))

	mockSpan := mock.spans[0]
	zhtest.AssertEqual(t, "test-operation", mockSpan.name)
	zhtest.AssertEqual(t, 1, len(mockSpan.attributes))

	// Test span methods
	span.SetStatus(CodeOk, "success")
	zhtest.AssertEqual(t, CodeOk, mockSpan.statusCode)

	span.End()
	zhtest.AssertTrue(t, mockSpan.ended)

	// Verify context has span
	zhtest.AssertNotNil(t, SpanFromContext(ctx))
}
