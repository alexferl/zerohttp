package digest

import (
	"maps"
	"net/http"
	"slices"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Algorithm is a digest algorithm name from the HTTP Digest Algorithm registry.
type Algorithm string

const (
	// SHA256 is the SHA-256 algorithm. It is the default.
	SHA256 Algorithm = "sha-256"

	// SHA512 is the SHA-512 algorithm.
	SHA512 Algorithm = "sha-512"
)

// Field selects which digest header to send.
type Field string

const (
	// ContentDigest is a digest of the content as sent, after content codings.
	ContentDigest Field = "Content-Digest"

	// ReprDigest is a digest of the selected representation, before content
	// codings.
	ReprDigest Field = "Repr-Digest"
)

// Config allows customization of digest middleware behavior.
type Config struct {
	// Algorithms is the ordered list of digest algorithms to compute.
	// Unknown algorithms are ignored.
	// Default: [SHA256]
	Algorithms []Algorithm

	// Fields is the ordered list of digest headers to send.
	// Unknown fields are ignored.
	// Default: [ContentDigest, ReprDigest]
	Fields []Field

	// MaxBufferSize is the maximum response body size to buffer so the digest
	// can be computed before the response is written. Responses larger than
	// this are sent without digest headers. Nil uses the default; an explicit
	// 0 buffers without limit; a negative value panics.
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 1MB
	MaxBufferSize *int64

	// SkipStatusCodes contains status codes that should not have digest
	// headers generated.
	// Default: 204, 304
	SkipStatusCodes map[int]struct{}

	// SkipContentTypes contains content types that should not have digest
	// headers generated. Content type parameters are ignored and matching is
	// case-insensitive.
	// Default: [text/event-stream]
	SkipContentTypes map[string]struct{}

	// ExcludedPaths contains paths to skip digest generation.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where digest generation is explicitly applied.
	// If set, digests are only generated for paths matching these patterns.
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// ExcludedFunc is a custom function to determine if digest generation
	// should be skipped for a request.
	ExcludedFunc func(r *http.Request) bool
}

// DefaultConfig returns the default values for digest configuration.
func DefaultConfig() Config {
	return Config{
		Algorithms:    []Algorithm{SHA256},
		Fields:        []Field{ContentDigest, ReprDigest},
		MaxBufferSize: new(int64(1024 * 1024)), // 1MB
		SkipStatusCodes: map[int]struct{}{
			http.StatusNoContent:   {},
			http.StatusNotModified: {},
		},
		SkipContentTypes: map[string]struct{}{
			httpx.MIMETextEventStream: {}, // SSE streaming
		},
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
		ExcludedFunc:  nil,
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Algorithms != nil {
		d.Algorithms = slices.Clone(c.Algorithms)
	}
	if c.Fields != nil {
		d.Fields = slices.Clone(c.Fields)
	}
	if c.MaxBufferSize != nil {
		d.MaxBufferSize = zconfig.ClonePtr(c.MaxBufferSize)
	}
	if c.SkipStatusCodes != nil {
		d.SkipStatusCodes = maps.Clone(c.SkipStatusCodes)
	}
	if c.SkipContentTypes != nil {
		d.SkipContentTypes = maps.Clone(c.SkipContentTypes)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.ExcludedFunc != nil {
		d.ExcludedFunc = c.ExcludedFunc
	}
	return d
}
