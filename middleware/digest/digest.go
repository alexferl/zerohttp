package digest

import (
	"bufio"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"net"
	"net/http"
	"strings"
	"sync"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
)

// New creates a digest middleware with the provided configuration.
//
// It computes Content-Digest and Repr-Digest headers (RFC 9530) over the
// response body. Responses are buffered up to Config.MaxBufferSize so the
// digests can be computed before the response is written. Responses that
// exceed the buffer, or that call Flush, are sent without digest headers.
//
// Add the middleware before compression middleware so Content-Digest covers
// the encoded body. Repr-Digest is omitted when the response has a
// Content-Encoding, because the decoded representation is not available.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("digest.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "digest")

	if c.MaxBufferSize != nil && *c.MaxBufferSize < 0 {
		panic("digest: MaxBufferSize must not be negative")
	}

	c.Algorithms = normalizeAlgorithms(c.Algorithms)
	c.Fields = normalizeFields(c.Fields)
	c.SkipContentTypes = normalizeMediaTypes(c.SkipContentTypes)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if c.ExcludedFunc != nil && c.ExcludedFunc(r) {
				next.ServeHTTP(w, r)
				return
			}

			// HEAD responses have no body to digest.
			if r.Method == http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}

			dw := &digestWriter{
				ResponseBuffer: rwutil.NewResponseBuffer(w, *c.MaxBufferSize),
				cfg:            c,
			}

			next.ServeHTTP(dw, r)

			dw.mu.Lock()
			dw.finalizeLocked()
			dw.Commit()
			dw.mu.Unlock()
		})
	}
}

type digestWriter struct {
	*rwutil.ResponseBuffer
	cfg     Config
	aborted bool
	mu      sync.Mutex
}

func (dw *digestWriter) finalizeLocked() {
	if dw.aborted || !dw.Buffering {
		return
	}

	if _, skip := dw.cfg.SkipStatusCodes[dw.Status]; skip {
		return
	}

	if contentType := mediaType(dw.Header().Get(httpx.HeaderContentType)); contentType != "" {
		if _, skip := dw.cfg.SkipContentTypes[contentType]; skip {
			return
		}
	}

	digests := computeDigests(dw.Buf.Bytes(), dw.cfg.Algorithms)
	encoded := dw.Header().Get(httpx.HeaderContentEncoding) != ""

	for _, field := range dw.cfg.Fields {
		switch field {
		case ContentDigest:
			if dw.Header().Get(httpx.HeaderContentDigest) == "" {
				dw.Header().Set(httpx.HeaderContentDigest, formatDigests(digests, dw.cfg.Algorithms))
			}
		case ReprDigest:
			if encoded {
				// The decoded representation is not available once the
				// content has been encoded.
				continue
			}
			if dw.Header().Get(httpx.HeaderReprDigest) == "" {
				dw.Header().Set(httpx.HeaderReprDigest, formatDigests(digests, dw.cfg.Algorithms))
			}
		}
	}
}

// Write aborts digest generation before the buffer overflows and commits the
// response, because the body is no longer fully available.
func (dw *digestWriter) Write(p []byte) (int, error) {
	dw.mu.Lock()
	if dw.Buffering && dw.MaxBodySize > 0 && int64(dw.Buf.Len()+len(p)) > dw.MaxBodySize {
		dw.aborted = true
	}
	dw.mu.Unlock()

	return dw.ResponseBuffer.Write(p)
}

// Flush commits the buffered response without digest headers.
func (dw *digestWriter) Flush() {
	dw.mu.Lock()
	dw.aborted = true
	dw.Commit()
	dw.mu.Unlock()

	if f, ok := dw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap returns the underlying ResponseWriter for http.ResponseController.
func (dw *digestWriter) Unwrap() http.ResponseWriter {
	return dw.ResponseWriter
}

// Hijack records that the connection was taken over, so the middleware does
// not finalize or commit the buffered response after the handler returns.
func (dw *digestWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	dw.mu.Lock()
	defer dw.mu.Unlock()

	conn, rw, err := dw.ResponseBuffer.Hijack()
	if err == nil {
		dw.aborted = true
	}
	return conn, rw, err
}

func normalizeAlgorithms(in []Algorithm) []Algorithm {
	out := make([]Algorithm, 0, len(in))
	seen := make(map[Algorithm]struct{}, len(in))

	for _, algorithm := range in {
		switch algorithm {
		case SHA256, SHA512:
			if _, ok := seen[algorithm]; ok {
				continue
			}
			seen[algorithm] = struct{}{}
			out = append(out, algorithm)
		}
	}

	if len(out) == 0 {
		return []Algorithm{SHA256}
	}
	return out
}

func normalizeFields(in []Field) []Field {
	out := make([]Field, 0, len(in))
	seen := make(map[Field]struct{}, len(in))

	for _, field := range in {
		switch field {
		case ContentDigest, ReprDigest:
			if _, ok := seen[field]; ok {
				continue
			}
			seen[field] = struct{}{}
			out = append(out, field)
		}
	}

	if len(out) == 0 {
		return []Field{ContentDigest, ReprDigest}
	}
	return out
}

func computeDigests(body []byte, algorithms []Algorithm) [][]byte {
	digests := make([][]byte, len(algorithms))

	for i, algorithm := range algorithms {
		switch algorithm {
		case SHA256:
			sum := sha256.Sum256(body)
			digests[i] = sum[:]
		case SHA512:
			sum := sha512.Sum512(body)
			digests[i] = sum[:]
		}
	}

	return digests
}

func formatDigests(digests [][]byte, algorithms []Algorithm) string {
	var b strings.Builder

	for i, algorithm := range algorithms {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(string(algorithm))
		b.WriteString("=:")
		b.WriteString(base64.StdEncoding.EncodeToString(digests[i]))
		b.WriteString(":")
	}

	return b.String()
}

func mediaType(contentType string) string {
	value, _, _ := strings.Cut(contentType, ";")
	return strings.ToLower(strings.TrimSpace(value))
}

// normalizeMediaTypes lowercases configured media types and trims whitespace,
// because media type names are case-insensitive.
func normalizeMediaTypes(in map[string]struct{}) map[string]struct{} {
	out := make(map[string]struct{}, len(in))
	for mt := range in {
		out[strings.ToLower(strings.TrimSpace(mt))] = struct{}{}
	}
	return out
}
