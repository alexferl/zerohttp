package compress

import (
	"bufio"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/status"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// Compressor represents a set of encoding configurations.
type Compressor struct {
	// mu guards the encoder maps and precedence list so SetEncoder can be
	// called safely after Handler has been used.
	mu sync.RWMutex
	// The mapping of encoder names to encoder functions.
	encoders map[string]EncoderFunc
	// The mapping of pooled encoders to pools.
	pooledEncoders map[string]*sync.Pool
	// The set of content types allowed to be compressed.
	allowedTypes     map[string]struct{}
	allowedWildcards map[string]struct{}
	// The list of encoders in order of decreasing precedence.
	encodingPrecedence []string
	level              int                // The compression level.
	algorithms         map[Algorithm]bool // Allowed algorithms
	algorithmOrder     []Algorithm        // Algorithm precedence order
	excludedPaths      []string           // Paths to skip compression
	includedPaths      []string           // Paths to allow compression (if set, only these paths)
}

// NewCompressor creates a new Compressor that will handle encoding responses.
// It panics when an encoder rejects the compression level.
func NewCompressor(level int, types ...string) *Compressor {
	allowedTypes := make(map[string]struct{})
	allowedWildcards := make(map[string]struct{})
	if len(types) > 0 {
		for _, t := range types {
			t = strings.ToLower(strings.TrimSpace(t))
			if strings.Contains(strings.TrimSuffix(t, "/*"), "*") {
				panic(fmt.Sprintf("middleware/compress: Unsupported content-type wildcard pattern '%s'. Only '/*' supported", t))
			}
			if before, ok := strings.CutSuffix(t, "/*"); ok {
				allowedWildcards[before] = struct{}{}
			} else {
				allowedTypes[t] = struct{}{}
			}
		}
	} else {
		for _, t := range DefaultConfig().Types {
			allowedTypes[t] = struct{}{}
		}
	}
	c := &Compressor{
		level:            level,
		encoders:         make(map[string]EncoderFunc),
		pooledEncoders:   make(map[string]*sync.Pool),
		allowedTypes:     allowedTypes,
		allowedWildcards: allowedWildcards,
		algorithms:       make(map[Algorithm]bool),
		excludedPaths:    []string{},
		includedPaths:    []string{},
	}

	// Set default algorithms
	c.algorithms[Gzip] = true
	c.algorithms[Deflate] = true
	c.algorithmOrder = []Algorithm{Gzip, Deflate}

	// Register encoders in algorithm order (first = highest precedence)
	for _, alg := range c.algorithmOrder {
		switch alg {
		case Gzip:
			c.SetEncoder(httpx.ContentEncodingGzip, encoderGzip)
		case Deflate:
			c.SetEncoder(httpx.ContentEncodingDeflate, encoderDeflate)
		}
	}
	return c
}

// SetEncoder can be used to set the implementation of a compression algorithm.
// It panics when fn is nil or the encoder rejects the configured compression
// level. It is safe to call concurrently with Handler and with other calls to
// SetEncoder.
func (c *Compressor) SetEncoder(encoding string, fn EncoderFunc) {
	encoding = strings.ToLower(encoding)
	if encoding == "" {
		panic("the encoding can not be empty")
	}
	if fn == nil {
		panic("attempted to set a nil encoder function")
	}

	encoder := fn(io.Discard, c.level)
	if encoder == nil {
		panic(fmt.Sprintf("middleware/compress: encoder %q rejected compression level %d", encoding, c.level))
	}
	_, pooled := encoder.(ioResetterWriter)

	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.pooledEncoders, encoding)
	delete(c.encoders, encoding)

	if pooled {
		c.pooledEncoders[encoding] = &sync.Pool{
			New: func() any {
				return fn(io.Discard, c.level)
			},
		}
	} else {
		c.encoders[encoding] = fn
	}

	for i, v := range c.encodingPrecedence {
		if v == encoding {
			c.encodingPrecedence = append(c.encodingPrecedence[:i], c.encodingPrecedence[i+1:]...)
			break
		}
	}
	c.encodingPrecedence = append([]string{encoding}, c.encodingPrecedence...)
}

// Handler returns a new middleware that will compress the response.
func (c *Compressor) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check excluded paths first
		if !mwutil.ShouldProcessRequest(r, c.includedPaths, c.excludedPaths) {
			next.ServeHTTP(w, r)
			return
		}

		reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

		encoder, encoding, cleanup, acceptable := c.selectEncoder(r.Header, w)
		if !acceptable {
			// The client refused every coding we can produce, including
			// identity, so no representation is acceptable.
			addVary(w.Header(), httpx.HeaderAcceptEncoding)
			detail := problem.NewDetail(http.StatusNotAcceptable, "Not Acceptable")
			detail.Detail = "No acceptable content encoding"
			_ = detail.RenderAuto(w, r)
			return
		}

		isHead := r.Method == http.MethodHead
		cw := &compressResponseWriter{
			ResponseWriter:   w,
			w:                w,
			contentTypes:     c.allowedTypes,
			contentWildcards: c.allowedWildcards,
			encoding:         encoding,
			compressible:     false,
			isHeadRequest:    isHead,
		}
		// Don't use encoder for HEAD requests - it would set incorrect Content-Length
		if encoder != nil && !isHead {
			cw.w = encoder
		}

		// Return pooled encoders even for HEAD, where they are unused, and
		// close only the encoder that wrote to the response.
		defer cleanup()
		if !isHead {
			defer func() {
				_ = cw.Close()
			}()
		}
		defer func() {
			// Record metric for encoding used
			enc := encoding
			if enc == "" {
				enc = "none"
			}
			reg.Counter("compress_requests_total", "encoding").WithLabelValues(enc).Inc()
		}()

		next.ServeHTTP(cw, r)
	})
}

// encodingPreference is one coding entry from an Accept-Encoding header.
type encodingPreference struct {
	name string
	q    float64
}

// parseAcceptEncoding parses Accept-Encoding header values. Codings are
// lowercased, q-values are parsed as floats (so every spelling of zero is a
// refusal), and malformed entries are dropped. A missing q defaults to 1.
func parseAcceptEncoding(values []string) []encodingPreference {
	var prefs []encodingPreference
	for _, value := range values {
		for part := range strings.SplitSeq(value, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			name, params, _ := strings.Cut(part, ";")
			name = strings.ToLower(strings.TrimSpace(name))
			if name == "" {
				continue
			}

			q := 1.0
			valid := true
			for param := range strings.SplitSeq(params, ";") {
				key, raw, hasValue := strings.Cut(param, "=")
				if !strings.EqualFold(strings.TrimSpace(key), "q") {
					continue
				}
				if !hasValue {
					valid = false
					break
				}
				parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
				if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 {
					valid = false
					break
				}
				q = min(parsed, 1)
			}
			if !valid {
				continue
			}
			prefs = append(prefs, encodingPreference{name: name, q: q})
		}
	}
	return prefs
}

// encodingQuality returns the effective quality for a coding. An exact entry
// overrides the "*" wildcard, including an explicit q=0 refusal. When neither
// is present, found is false.
func encodingQuality(prefs []encodingPreference, name string) (q float64, found bool) {
	for _, p := range prefs {
		if p.name == name && (!found || p.q > q) {
			q, found = p.q, true
		}
	}
	if found {
		return q, true
	}
	for _, p := range prefs {
		if p.name == "*" && (!found || p.q > q) {
			q, found = p.q, true
		}
	}
	return q, found
}

// identityQuality returns the client's quality for the identity coding.
// Identity is acceptable by default unless the client excludes it with
// identity;q=0 or *;q=0.
func identityQuality(prefs []encodingPreference) float64 {
	if q, found := encodingQuality(prefs, httpx.ContentEncodingIdentity); found {
		return q
	}
	return 1
}

// selectEncoder chooses the supported coding with the highest client quality.
// Ties follow algorithmOrder (first = highest priority). acceptable is false
// when the client refused every supported coding and identity as well, in
// which case the caller responds with 406.
func (c *Compressor) selectEncoder(h http.Header, w io.Writer) (io.Writer, string, func(), bool) {
	values := h.Values(httpx.HeaderAcceptEncoding)
	if len(values) == 0 {
		// A missing Accept-Encoding accepts any coding, but the server may
		// still choose identity.
		return nil, "", func() {}, true
	}
	prefs := parseAcceptEncoding(values)

	c.mu.RLock()
	defer c.mu.RUnlock()

	var (
		bestName string
		bestQ    float64
	)
	for _, alg := range c.algorithmOrder {
		if !c.algorithms[alg] {
			continue
		}
		name := strings.ToLower(string(alg))
		q, found := encodingQuality(prefs, name)
		if !found || q <= 0 {
			continue
		}
		if q > bestQ {
			bestName, bestQ = name, q
		}
	}

	if bestName == "" {
		if identityQuality(prefs) <= 0 {
			return nil, "", func() {}, false
		}
		return nil, "", func() {}, true
	}

	if pool, ok := c.pooledEncoders[bestName]; ok {
		encoder := pool.Get().(ioResetterWriter)
		cleanup := func() {
			pool.Put(encoder)
		}
		encoder.Reset(w)
		return encoder, bestName, cleanup, true
	}
	if fn, ok := c.encoders[bestName]; ok {
		return fn(w, c.level), bestName, func() {}, true
	}
	return nil, "", func() {}, true
}

// EncoderFunc is a function that wraps the provided io.Writer with compression.
type EncoderFunc func(w io.Writer, level int) io.Writer

// Interface for types that allow resetting io.Writers.
type ioResetterWriter interface {
	io.Writer
	Reset(w io.Writer)
}

type compressResponseWriter struct {
	http.ResponseWriter
	w                io.Writer
	contentTypes     map[string]struct{}
	contentWildcards map[string]struct{}
	encoding         string
	wroteHeader      bool
	compressible     bool
	isHeadRequest    bool
}

func (cw *compressResponseWriter) isCompressible() bool {
	contentType := normalizedContentType(cw.Header())

	if _, ok := cw.contentTypes[contentType]; ok {
		return true
	}
	if contentType, _, hadSlash := strings.Cut(contentType, "/"); hadSlash {
		if _, ok := cw.contentWildcards[contentType]; ok {
			return true
		}
	}
	// RFC 6839 structured syntax suffixes: a "+json" or "+xml" subtype is
	// JSON or XML regardless of the vendor prefix (application/openapi+json,
	// application/problem+json, application/ld+json, ...). Compress it when the
	// corresponding base type is allowed.
	if strings.HasSuffix(contentType, "+json") {
		_, ok := cw.contentTypes[httpx.MIMEApplicationJSON]
		return ok
	}
	if strings.HasSuffix(contentType, "+xml") {
		_, application := cw.contentTypes[httpx.MIMEApplicationXML]
		_, text := cw.contentTypes[httpx.MIMETextXML]
		return application || text
	}
	return false
}

// normalizedContentType returns the lowercased media type without parameters.
func normalizedContentType(h http.Header) string {
	contentType, _, _ := strings.Cut(h.Get(httpx.HeaderContentType), ";")
	return strings.ToLower(strings.TrimSpace(contentType))
}

// addVary adds value to the Vary header unless it is already present.
func addVary(h http.Header, value string) {
	for _, vary := range h.Values(httpx.HeaderVary) {
		for token := range strings.SplitSeq(vary, ",") {
			if strings.EqualFold(strings.TrimSpace(token), value) {
				return
			}
		}
	}
	h.Add(httpx.HeaderVary, value)
}

func (cw *compressResponseWriter) WriteHeader(code int) {
	// Informational responses are sent immediately and do not commit the
	// final status or select a compression encoding.
	if rwutil.IsInformational(code) {
		cw.ResponseWriter.WriteHeader(code)
		return
	}

	if cw.wroteHeader {
		return
	}
	cw.wroteHeader = true

	// 205 is bodyless like 204 and 304. 304 still needs Vary so caches can
	// describe the representation it refers to. Range responses are not
	// transformed, so they do not negotiate an encoding.
	bodyAllowed := status.BodyAllowed(code)
	if (!bodyAllowed && code != http.StatusNotModified) || code == http.StatusPartialContent {
		cw.ResponseWriter.WriteHeader(code)
		return
	}

	isCompressible := cw.isCompressible()
	contentType := normalizedContentType(cw.Header())

	// Content-Encoding is announced for compressible content, and for HEAD
	// responses without a Content-Type, whose metadata should describe the
	// representation a GET would produce.
	eligible := isCompressible || (cw.isHeadRequest && contentType == "")
	alreadyEncoded := cw.Header().Get(httpx.HeaderContentEncoding) != ""
	noTransform := strings.Contains(cw.Header().Get(httpx.HeaderCacheControl), httpx.CacheControlNoTransform)

	if eligible && !alreadyEncoded && !noTransform {
		// The response varies on Accept-Encoding even when the client
		// accepts no supported coding and identity is served.
		addVary(cw.Header(), httpx.HeaderAcceptEncoding)
	}

	if bodyAllowed && cw.encoding != "" && eligible && !alreadyEncoded && !noTransform {
		cw.Header().Set(httpx.HeaderContentEncoding, cw.encoding)
		cw.Header().Del(httpx.HeaderContentLength)
		cw.compressible = isCompressible
	}

	cw.ResponseWriter.WriteHeader(code)
}

func (cw *compressResponseWriter) Write(p []byte) (int, error) {
	if !cw.wroteHeader {
		cw.WriteHeader(http.StatusOK)
	}
	// For HEAD requests, don't write body to response.
	// We can't set Content-Length correctly because:
	// 1. WriteHeader is already called by this point
	// 2. We don't know compressed size without actually compressing
	if cw.isHeadRequest {
		return len(p), nil
	}
	return cw.writer().Write(p)
}

func (cw *compressResponseWriter) writer() io.Writer {
	if cw.compressible {
		return cw.w
	}
	return cw.ResponseWriter
}

type compressFlusher interface {
	Flush() error
}

func (cw *compressResponseWriter) Flush() {
	// Commit the response and announce the encoding before any bytes leave the
	// server. Flushing first would send a header block without Content-Encoding
	// and then compressed bytes that the client cannot identify.
	if !cw.wroteHeader {
		cw.WriteHeader(http.StatusOK)
	}

	if f, ok := cw.writer().(http.Flusher); ok {
		f.Flush()
	}
	if f, ok := cw.writer().(compressFlusher); ok {
		_ = f.Flush()
		if f, ok := cw.ResponseWriter.(http.Flusher); ok {
			f.Flush()
		}
	}
}

func (cw *compressResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := cw.writer().(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, errors.New("middleware: http.Hijacker is unavailable on the writer")
}

func (cw *compressResponseWriter) Push(target string, opts *http.PushOptions) error {
	if ps, ok := cw.writer().(http.Pusher); ok {
		return ps.Push(target, opts)
	}
	return errors.New("middleware: http.Pusher is unavailable on the writer")
}

func (cw *compressResponseWriter) Close() error {
	if c, ok := cw.writer().(io.WriteCloser); ok {
		return c.Close()
	}
	return nil
}

func (cw *compressResponseWriter) Unwrap() http.ResponseWriter {
	return cw.ResponseWriter
}

func encoderGzip(w io.Writer, level int) io.Writer {
	gw, err := gzip.NewWriterLevel(w, level)
	if err != nil {
		return nil
	}
	return gw
}

func encoderDeflate(w io.Writer, level int) io.Writer {
	// HTTP "deflate" is the zlib format (RFC 1950) wrapping DEFLATE data
	// (RFC 1951), not raw DEFLATE.
	dw, err := zlib.NewWriterLevel(w, level)
	if err != nil {
		return nil
	}
	return dw
}

// New creates a compression middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("compress.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "Compress")

	compressor := NewCompressor(c.Level, c.Types...)
	compressor.excludedPaths = c.ExcludedPaths
	compressor.includedPaths = c.IncludedPaths

	// Build the algorithm set and precedence order locally, then publish both
	// under the compressor lock before the handler is returned.
	algorithms := make(map[Algorithm]bool, len(c.Algorithms))
	algorithmOrder := make([]Algorithm, 0, len(c.Algorithms))

	// Process algorithms in order, registering encoders from providers or built-ins
	for _, alg := range c.Algorithms {
		algorithms[alg] = true
		algStr := strings.ToLower(string(alg))

		// Try to get encoder from providers first
		var encoder Encoder
		for _, provider := range c.Providers {
			if enc := provider.GetEncoder(algStr); enc != nil {
				encoder = enc
				break
			}
		}

		if encoder != nil {
			// Custom encoder from provider
			compressor.SetEncoder(encoder.Encoding(), func(w io.Writer, level int) io.Writer {
				return encoder.Encode(w, level)
			})
			algorithmOrder = append(algorithmOrder, alg)
		} else {
			// Built-in encoder
			switch alg {
			case Gzip:
				compressor.SetEncoder(httpx.ContentEncodingGzip, encoderGzip)
				algorithmOrder = append(algorithmOrder, alg)
			case Deflate:
				compressor.SetEncoder(httpx.ContentEncodingDeflate, encoderDeflate)
				algorithmOrder = append(algorithmOrder, alg)
			}
		}
	}

	compressor.mu.Lock()
	compressor.algorithms = algorithms
	compressor.algorithmOrder = algorithmOrder
	compressor.mu.Unlock()

	return compressor.Handler
}
