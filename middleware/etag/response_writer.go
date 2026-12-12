package etag

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"hash"
	"hash/fnv"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

var (
	// etagBufferPool is used to pool response buffers for New generation
	etagBufferPool = sync.Pool{
		New: func() any {
			return new(bytes.Buffer)
		},
	}

	// hashPool pools hash instances to reduce allocations
	fnvHashPool = sync.Pool{
		New: func() any {
			return fnv.New64a()
		},
	}

	md5HashPool = sync.Pool{
		New: func() any {
			return md5.New()
		},
	}
)

// etagResponseWriter wraps http.ResponseWriter to capture response body for New generation
type etagResponseWriter struct {
	*rwutil.ResponseBuffer
	config          Config
	hash            hash.Hash
	written         int64
	skipETag        bool
	isHeadRequest   bool
	ifNoneMatch     string
	ifMatch         string
	ifRange         string
	rangeHeader     string
	contentEncoding string
	reg             metrics.Registry
	etagGenerated   bool
	finalized       bool
	mu              sync.Mutex // protects buffer and state fields
}

// newETagResponseWriter creates a new etagResponseWriter
func newETagResponseWriter(w http.ResponseWriter, cfg Config, r *http.Request, reg metrics.Registry) *etagResponseWriter {
	return &etagResponseWriter{
		ResponseBuffer: rwutil.NewResponseBuffer(w, cfg.MaxBufferSize),
		config:         cfg,
		isHeadRequest:  r.Method == http.MethodHead,
		ifNoneMatch:    r.Header.Get(httpx.HeaderIfNoneMatch),
		ifMatch:        r.Header.Get(httpx.HeaderIfMatch),
		ifRange:        r.Header.Get(httpx.HeaderIfRange),
		rangeHeader:    r.Header.Get(httpx.HeaderRange),
		reg:            reg,
	}
}

// release returns the hash to its pool
func (ew *etagResponseWriter) release() {
	if ew.hash != nil {
		ew.hash.Reset()
		switch ew.config.Algorithm {
		case FNV:
			fnvHashPool.Put(ew.hash)
		case MD5:
			md5HashPool.Put(ew.hash)
		}
	}
}

// writeHeaderLocked captures the status code and checks if New generation should be skipped.
// Caller must hold ew.mu.
func (ew *etagResponseWriter) writeHeaderLocked(status int) {
	if rwutil.IsInformational(status) {
		ew.ResponseWriter.WriteHeader(status)
		return
	}
	if ew.HasWritten {
		return
	}
	ew.HasWritten = true
	ew.Status = status

	if _, skip := ew.config.SkipStatusCodes[status]; skip {
		ew.skipETag = true
	}

	if ew.ResponseWriter.Header().Get(httpx.HeaderETag) != "" {
		ew.skipETag = true
	}

	cacheControl := ew.ResponseWriter.Header().Get(httpx.HeaderCacheControl)
	if strings.Contains(cacheControl, httpx.CacheControlNoStore) {
		ew.skipETag = true
	}

	contentType := ew.ResponseWriter.Header().Get(httpx.HeaderContentType)
	if contentType != "" {
		// Strip charset suffix
		if idx := strings.Index(contentType, ";"); idx != -1 {
			contentType = strings.TrimSpace(contentType[:idx])
		}
		if _, skip := ew.config.SkipContentTypes[contentType]; skip {
			ew.skipETag = true
		}
	}

	if strings.Contains(ew.ResponseWriter.Header().Get(httpx.HeaderTransferEncoding), httpx.TransferEncodingChunked) {
		ew.skipETag = true
	}

	ew.contentEncoding = ew.ResponseWriter.Header().Get(httpx.HeaderContentEncoding)

	if ew.skipETag && !ew.HeaderWritten {
		ew.ResponseWriter.WriteHeader(status)
		ew.HeaderWritten = true
	}
}

// WriteHeader captures the status code and checks if New generation should be skipped
func (ew *etagResponseWriter) WriteHeader(status int) {
	ew.mu.Lock()
	defer ew.mu.Unlock()
	ew.writeHeaderLocked(status)
}

// writeLocked captures the response body for New generation.
// Caller must hold ew.mu.
func (ew *etagResponseWriter) writeLocked(p []byte) (int, error) {
	n := len(p)
	ew.written += int64(n)

	if ew.skipETag {
		return ew.ResponseWriter.Write(p)
	}

	if ew.written > ew.config.MaxBufferSize {
		// Flush buffered content first if any
		ew.skipETag = true
		if !ew.HeaderWritten {
			ew.ResponseWriter.WriteHeader(ew.Status)
			ew.HeaderWritten = true
		}
		if ew.Buf.Len() > 0 {
			_, _ = ew.ResponseWriter.Write(ew.Buf.Bytes())
			ew.Buf.Reset()
		}
		return ew.ResponseWriter.Write(p)
	}

	return ew.Buf.Write(p)
}

// Write captures the response body for New generation
func (ew *etagResponseWriter) Write(p []byte) (int, error) {
	ew.mu.Lock()

	if !ew.HasWritten {
		ew.writeHeaderLocked(http.StatusOK)
	}

	n, err := ew.writeLocked(p)
	ew.mu.Unlock()
	return n, err
}

// ReadFrom implements io.ReaderFrom by routing through Write so buffered and
// skipETag flows behave the same as direct writes.
func (ew *etagResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{ew}, r)
}

// generateETag generates the New from the buffered content.
// Content-encoding aware: includes encoding in the hash to prevent cache
// poisoning. A bodyless HEAD response cannot provide a content validator, so
// it gets a weak validator derived from the response metadata instead.
func (ew *etagResponseWriter) generateETag() string {
	hasBody := ew.Buf.Len() > 0
	if !hasBody && !ew.isHeadRequest {
		return ""
	}

	if ew.config.Algorithm == FNV {
		ew.hash = fnvHashPool.Get().(hash.Hash64)
	} else {
		ew.hash = md5HashPool.Get().(hash.Hash)
	}

	ew.hash.Reset()

	weak := ew.config.Weak != nil && *ew.config.Weak
	if hasBody {
		_, _ = ew.hash.Write(ew.Buf.Bytes())

		// Include content encoding in the hash for content-encoding aware ETags
		// This prevents cache poisoning where the same ETag is returned for
		// both compressed and uncompressed content
		if ew.contentEncoding != "" {
			_, _ = ew.hash.Write([]byte(ew.contentEncoding))
		}
	} else {
		// HEAD handlers that do not write the GET body cannot produce a
		// content validator. Metadata is only an approximation, so the result
		// is always weak.
		weak = true
		ew.hashMetadata()
	}

	var hashStr string
	if ew.config.Algorithm == FNV {
		hashStr = strconv.FormatUint(ew.hash.(hash.Hash64).Sum64(), 16)
	} else {
		hashStr = hex.EncodeToString(ew.hash.Sum(nil))
	}

	if weak {
		return `W/"` + hashStr + `"`
	}
	return `"` + hashStr + `"`
}

// hashMetadata feeds the representation metadata into the current hash.
func (ew *etagResponseWriter) hashMetadata() {
	h := ew.Header()
	for _, part := range []string{
		strconv.Itoa(ew.Status),
		h.Get(httpx.HeaderContentType),
		h.Get(httpx.HeaderContentLength),
		h.Get(httpx.HeaderLastModified),
		h.Get(httpx.HeaderContentEncoding),
	} {
		_, _ = ew.hash.Write([]byte(part))
		_, _ = ew.hash.Write([]byte{0})
	}
}

// shouldReturn304 checks if we should return a 304 Not Modified response
func (ew *etagResponseWriter) shouldReturn304(etag string) bool {
	if ew.ifNoneMatch == "" {
		return false
	}
	// 304 only applies to GET and HEAD
	return Matches(ew.ifNoneMatch, etag)
}

// strongMatch reports whether the If-Match/If-Range condition contains etag
// using the strong comparison required by RFC 9110. Weak validators never
// match.
func strongMatch(condition, etag string) bool {
	if etag == "" || strings.HasPrefix(etag, "W/") {
		return false
	}
	for _, candidate := range splitETags(condition) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || strings.HasPrefix(candidate, "W/") {
			continue
		}
		if candidate == etag {
			return true
		}
	}
	return false
}

// shouldReturn412 checks if we should return a 412 Precondition Failed response
func (ew *etagResponseWriter) shouldReturn412(etag string) bool {
	if ew.ifMatch == "" {
		return false
	}
	// If-Match: * means any existing resource matches
	if ew.ifMatch == "*" {
		return false
	}
	return !strongMatch(ew.ifMatch, etag)
}

// ifRangeSatisfied reports whether the If-Range validator allows serving the
// requested range. An entity tag must match strongly. A date must be equal to
// or later than the response's Last-Modified date.
func (ew *etagResponseWriter) ifRangeSatisfied(etag string) bool {
	if ew.ifRange == "" {
		return true
	}
	if strings.HasPrefix(ew.ifRange, "W/") {
		return false
	}
	if strings.HasPrefix(ew.ifRange, `"`) {
		return strongMatch(ew.ifRange, etag)
	}

	ifRangeTime, err := http.ParseTime(ew.ifRange)
	if err != nil {
		return false
	}
	lastModified, err := http.ParseTime(ew.ResponseWriter.Header().Get(httpx.HeaderLastModified))
	if err != nil {
		return false
	}
	return !lastModified.After(ifRangeTime)
}

// Flush implements http.Flusher. Streaming cannot produce a content validator
// for the complete representation, so a flush commits the response without an
// ETag instead of hashing only the bytes seen so far.
func (ew *etagResponseWriter) Flush() {
	ew.mu.Lock()
	if !ew.HeaderWritten {
		if !ew.HasWritten {
			ew.HasWritten = true
			ew.Status = http.StatusOK
		}
		ew.skipETag = true
		ew.finalized = true
		ew.Buffering = false
		ew.ResponseWriter.WriteHeader(ew.Status)
		ew.HeaderWritten = true
		if ew.Buf.Len() > 0 {
			if !ew.isHeadRequest {
				_, _ = ew.ResponseWriter.Write(ew.Buf.Bytes())
			}
			ew.Buf.Reset()
		}
	}
	ew.mu.Unlock()

	if f, ok := ew.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// finalizeLocked processes the buffered response, generates New, and writes the response.
// Caller must hold ew.mu.
func (ew *etagResponseWriter) finalizeLocked() {
	if ew.skipETag || ew.finalized {
		return
	}
	ew.finalized = true

	// Refresh content encoding from the actual response headers.
	// This is needed because downstream middleware (e.g., Compress) may have
	// set Content-Encoding after we initially captured it in writeHeaderLocked.
	ew.contentEncoding = ew.ResponseWriter.Header().Get(httpx.HeaderContentEncoding)

	etag := ew.generateETag()

	if etag != "" {
		ew.etagGenerated = true

		if ew.ifMatch != "" && ew.shouldReturn412(etag) {
			ew.ResponseWriter.Header().Set(httpx.HeaderETag, etag)
			// The 412 response has no body, so a Content-Length describing the
			// handler's buffered body must not survive.
			ew.ResponseWriter.Header().Del(httpx.HeaderContentLength)
			if !ew.HeaderWritten {
				ew.ResponseWriter.WriteHeader(http.StatusPreconditionFailed)
				ew.HeaderWritten = true
			}
			ew.recordMetrics(http.StatusPreconditionFailed)
			return
		}

		if ew.shouldReturn304(etag) {
			ew.ResponseWriter.Header().Set(httpx.HeaderETag, etag)
			if !ew.HeaderWritten {
				ew.ResponseWriter.WriteHeader(http.StatusNotModified)
				ew.HeaderWritten = true
			}
			ew.recordMetrics(http.StatusNotModified)
			return
		}

		ew.ResponseWriter.Header().Set(httpx.HeaderETag, etag)

		if ew.Status == http.StatusOK && ew.Buf.Len() > 0 &&
			ew.ResponseWriter.Header().Get(httpx.HeaderAcceptRanges) == "" {
			ew.ResponseWriter.Header().Set(httpx.HeaderAcceptRanges, "bytes")
		}

		if ew.applyRange(etag) {
			return
		}
	}

	if !ew.HeaderWritten {
		ew.ResponseWriter.WriteHeader(ew.Status)
		ew.HeaderWritten = true
	}
	if ew.Buf.Len() > 0 && !ew.isHeadRequest {
		_, _ = ew.ResponseWriter.Write(ew.Buf.Bytes())
	}
	ew.recordMetrics(ew.Status)
}

// finalize processes the buffered response, generates New, and writes the response
func (ew *etagResponseWriter) finalize() {
	ew.mu.Lock()
	defer ew.mu.Unlock()
	ew.finalizeLocked()
}

// recordMetrics records New metrics
func (ew *etagResponseWriter) recordMetrics(status int) {
	if ew.reg == nil {
		return
	}

	if ew.etagGenerated {
		ew.reg.Counter("etag_generated_total").Inc()
	}

	result := "miss"
	if status == http.StatusNotModified {
		result = "hit"
	}
	ew.reg.Counter("etag_requests_total", "result").WithLabelValues(result).Inc()
}

// applyRange serves a single byte range when one was requested and If-Range
// allows the range to be applied. It reports whether the response is complete.
func (ew *etagResponseWriter) applyRange(etag string) bool {
	if ew.rangeHeader == "" || ew.Buf.Len() == 0 || ew.Status != http.StatusOK {
		return false
	}
	if !ew.ifRangeSatisfied(etag) {
		return false
	}

	unit, spec, ok := strings.Cut(strings.TrimSpace(ew.rangeHeader), "=")
	if !ok || !strings.EqualFold(strings.TrimSpace(unit), "bytes") {
		return false
	}
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.Contains(spec, ",") {
		// Multiple ranges are not supported; a full 200 response is allowed.
		return false
	}

	size := int64(ew.Buf.Len())
	start, end, valid, satisfiable := parseByteRange(spec, size)
	if !valid {
		// Malformed ranges are ignored and the full representation is sent.
		return false
	}
	if !satisfiable {
		ew.ResponseWriter.Header().Set(httpx.HeaderContentRange, fmt.Sprintf("bytes */%d", size))
		ew.ResponseWriter.Header().Del(httpx.HeaderContentLength)
		if !ew.HeaderWritten {
			ew.ResponseWriter.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			ew.HeaderWritten = true
		}
		ew.recordMetrics(http.StatusRequestedRangeNotSatisfiable)
		return true
	}

	ew.ResponseWriter.Header().Set(httpx.HeaderContentRange, fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	ew.ResponseWriter.Header().Set(httpx.HeaderContentLength, strconv.FormatInt(end-start+1, 10))
	if !ew.HeaderWritten {
		ew.ResponseWriter.WriteHeader(http.StatusPartialContent)
		ew.HeaderWritten = true
	}
	if !ew.isHeadRequest {
		_, _ = ew.ResponseWriter.Write(ew.Buf.Bytes()[int(start) : int(end)+1])
	}
	ew.recordMetrics(http.StatusPartialContent)
	return true
}

// parseByteRange parses one byte-range-spec. valid is false when the syntax is
// malformed and the range should be ignored. satisfiable is false when the
// range is syntactically valid but cannot be served.
func parseByteRange(spec string, size int64) (start, end int64, valid, satisfiable bool) {
	first, last, ok := strings.Cut(spec, "-")
	if !ok {
		return 0, 0, false, false
	}
	first = strings.TrimSpace(first)
	last = strings.TrimSpace(last)

	if first == "" {
		suffix, err := strconv.ParseInt(last, 10, 64)
		if err != nil || suffix < 0 {
			return 0, 0, false, false
		}
		if suffix == 0 || size == 0 {
			return 0, 0, true, false
		}
		if suffix >= size {
			return 0, size - 1, true, true
		}
		return size - suffix, size - 1, true, true
	}

	firstPos, err := strconv.ParseInt(first, 10, 64)
	if err != nil || firstPos < 0 {
		return 0, 0, false, false
	}
	if last == "" {
		if size == 0 || firstPos >= size {
			return 0, 0, true, false
		}
		return firstPos, size - 1, true, true
	}

	lastPos, err := strconv.ParseInt(last, 10, 64)
	if err != nil || lastPos < 0 {
		return 0, 0, false, false
	}
	if size == 0 || firstPos >= size || lastPos < firstPos {
		return 0, 0, true, false
	}
	if lastPos >= size {
		lastPos = size - 1
	}
	return firstPos, lastPos, true, true
}
