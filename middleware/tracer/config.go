package tracer

import (
	"net/http"
	"slices"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/trace"
)

// Config holds configuration for the tracing middleware.
type Config struct {
	// TracerField is the tracer implementation. When nil, a no-op tracer is
	// used.
	TracerField trace.Tracer

	// ExcludedPaths is a list of paths that should not be traced.
	// Requests to these paths will not create spans.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where tracing is explicitly applied.
	// If set, tracing will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, tracing applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// SpanNameFormatter is a custom function to generate span names.
	// If nil, the middleware starts with "{method} {path}" and, after routing,
	// renames the span to "{method} {route pattern}" (or "{method} unmatched")
	// when the tracer supports renaming.
	// Default: nil
	SpanNameFormatter func(r *http.Request) string

	// TrustIncomingTraceContext accepts a valid W3C traceparent header as the
	// parent trace context. Disable it when clients can reach the server
	// directly and should not control trace sampling.
	// Default: true
	TrustIncomingTraceContext *bool

	// TrustForwardedProto trusts X-Forwarded-Proto when setting the
	// http.scheme attribute. Enable it only when a trusted proxy sets the
	// header.
	// Default: false
	TrustForwardedProto *bool
}

// DefaultConfig returns the default values for Config.
func DefaultConfig() Config {
	return Config{
		ExcludedPaths:             []string{},
		IncludedPaths:             []string{},
		SpanNameFormatter:         nil,
		TrustIncomingTraceContext: new(true),
		TrustForwardedProto:       new(false),
	}
}

// WithDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) WithDefaults() Config {
	d := DefaultConfig()
	if c.TracerField != nil {
		d.TracerField = c.TracerField
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.SpanNameFormatter != nil {
		d.SpanNameFormatter = c.SpanNameFormatter
	}
	if c.TrustIncomingTraceContext != nil {
		d.TrustIncomingTraceContext = zconfig.ClonePtr(c.TrustIncomingTraceContext)
	}
	if c.TrustForwardedProto != nil {
		d.TrustForwardedProto = zconfig.ClonePtr(c.TrustForwardedProto)
	}
	return d
}

// DefaultSpanNameFormatter returns the default span name for a request.
// Format: "{method} {path}"
func DefaultSpanNameFormatter(r *http.Request) string {
	return r.Method + " " + r.URL.Path
}

// ConfigWrapper wraps Config to provide helper methods.
type ConfigWrapper struct {
	Config Config
}

// Wrap creates a new ConfigWrapper.
func (c Config) Wrap() *ConfigWrapper {
	return &ConfigWrapper{Config: c}
}

// GetSpanName returns the span name for a request.
func (w *ConfigWrapper) GetSpanName(r *http.Request) string {
	if w.Config.SpanNameFormatter != nil {
		return w.Config.SpanNameFormatter(r)
	}
	return DefaultSpanNameFormatter(r)
}
