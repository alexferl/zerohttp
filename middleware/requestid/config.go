package requestid

import (
	"encoding/hex"
	"uuid"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Key is the context key type for request IDs. It is comparable, so it can
// always be used with context.WithValue. Use distinct Name values for
// distinct keys.
type Key struct {
	Name string
}

// ContextKey is the default context key for request IDs.
var ContextKey = Key{Name: "zerohttp.requestid"}

// Config allows customization of request ID generation.
type Config struct {
	// Header is the header name for the request ID.
	// Default: "X-Request-Id"
	Header string

	// Generator is a custom function to generate request IDs.
	// The default generator uses crypto/rand (CSPRNG) for 122 bits of entropy.
	// Default: GenerateRequestID
	Generator func() string

	// ContextKey is the key to store the request ID in context. Use a Key
	// with a unique Name.
	// Default: package-provided ContextKey
	ContextKey Key

	// UseTraceID uses the trace ID from a valid W3C traceparent header as the
	// request ID when no request ID header is present.
	// Use a pointer to distinguish between "not set" and "explicitly false".
	// Default: true
	UseTraceID *bool
}

// DefaultConfig returns the default configuration for request ID generation.
func DefaultConfig() Config {
	return Config{
		Header:     "X-Request-Id",
		Generator:  GenerateRequestID,
		ContextKey: ContextKey,
		UseTraceID: new(true),
	}
}

// WithDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) WithDefaults() Config {
	d := DefaultConfig()
	if c.Header != "" {
		d.Header = c.Header
	}
	if c.Generator != nil {
		d.Generator = c.Generator
	}
	if c.ContextKey != (Key{}) {
		d.ContextKey = c.ContextKey
	}
	if c.UseTraceID != nil {
		d.UseTraceID = zconfig.ClonePtr(c.UseTraceID)
	}
	return d
}

// GenerateRequestID creates a unique request ID using a version 4 UUID.
// Returns a 32-character hex string with 122 bits of entropy, which is also a
// valid W3C trace ID.
func GenerateRequestID() string {
	id := uuid.NewV4()
	return hex.EncodeToString(id[:])
}
