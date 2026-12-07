package cache

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	zconfig "github.com/alexferl/zerohttp/internal/config"
	"github.com/alexferl/zerohttp/internal/mwutil"
	"github.com/alexferl/zerohttp/internal/rwutil"
	"github.com/alexferl/zerohttp/internal/singleflight"
	"github.com/alexferl/zerohttp/log"
	"github.com/alexferl/zerohttp/metrics"
	"github.com/alexferl/zerohttp/middleware/etag"
)

// New creates an HTTP caching middleware with the provided configuration that provides
// automatic ETag generation, conditional requests, cache-control handling,
// stale-while-revalidate, and singleflight request coalescing.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig
	if len(cfg) > 0 {
		zconfig.Merge(&c, cfg[0])
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "Cache")

	statusCodeMap := make(map[int]bool)
	for _, code := range c.StatusCodes {
		statusCodeMap[code] = true
	}

	headerStyle := c.HeaderStyle
	switch headerStyle {
	case HeaderStyleLegacy, HeaderStyleStandard, HeaderStyleBoth:
	default:
		headerStyle = HeaderStyleStandard
	}

	// Resolve the status header name(s). An empty primary name disables cache
	// status headers entirely.
	var cacheStatusHeader, legacyStatusHeader string
	switch headerStyle {
	case HeaderStyleLegacy:
		cacheStatusHeader = zconfig.OrDefault(c.CacheStatusHeader, httpx.HeaderXCache)
	case HeaderStyleBoth:
		cacheStatusHeader = zconfig.OrDefault(c.CacheStatusHeader, httpx.HeaderCacheStatus)
		legacyStatusHeader = httpx.HeaderXCache
		if strings.EqualFold(cacheStatusHeader, legacyStatusHeader) {
			legacyStatusHeader = ""
		}
	default:
		cacheStatusHeader = zconfig.OrDefault(c.CacheStatusHeader, httpx.HeaderCacheStatus)
	}

	cacheName := c.CacheName
	if cacheName == "" {
		cacheName = DefaultCacheName
	}

	var store Store
	if c.Store != nil {
		store = c.Store
	} else {
		store = NewMemoryStore(zconfig.OrDefault(c.MaxEntries, DefaultMaxEntries))
	}

	cacheControl := cacheControlValue(c)
	singleflightEnabled := zconfig.OrDefault(c.Singleflight, true)
	cacheAuthenticated := zconfig.OrDefault(c.CacheAuthenticated, false)

	return func(next http.Handler) http.Handler {
		m := &cacheMiddleware{
			next:               next,
			cfg:                c,
			store:              store,
			statusCodeMap:      statusCodeMap,
			cacheStatusHeader:  cacheStatusHeader,
			legacyStatusHeader: legacyStatusHeader,
			headerStyle:        headerStyle,
			cacheName:          cacheName,
			cacheControl:       cacheControl,
			staleTTL:           c.StaleTTL,
			singleflight:       singleflightEnabled,
			cacheAuthenticated: cacheAuthenticated,
			group:              &singleflight.Group{},
		}
		return http.HandlerFunc(m.serveHTTP)
	}
}

// cacheMiddleware holds the per-handler state for the cache middleware.
type cacheMiddleware struct {
	next               http.Handler
	cfg                Config
	store              Store
	statusCodeMap      map[int]bool
	cacheStatusHeader  string
	legacyStatusHeader string
	headerStyle        HeaderStyle
	cacheName          string
	cacheControl       string
	staleTTL           time.Duration
	singleflight       bool
	cacheAuthenticated bool
	group              *singleflight.Group
	refreshing         sync.Map
}

func (m *cacheMiddleware) serveHTTP(w http.ResponseWriter, r *http.Request) {
	reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		m.setCacheStatus(w, CacheStatus{Fwd: "method"})
		m.next.ServeHTTP(w, r)
		return
	}

	if !mwutil.ShouldProcessMiddleware(mwutil.OriginalPath(r), m.cfg.IncludedPaths, m.cfg.ExcludedPaths) {
		m.next.ServeHTTP(w, r)
		return
	}

	// The cache is shared between clients, so requests carrying per-user
	// credentials must not read or populate it unless explicitly allowed.
	// This prevents one user's authenticated response from being replayed to
	// another.
	if !m.cacheAuthenticated &&
		(r.Header.Get(httpx.HeaderAuthorization) != "" || r.Header.Get(httpx.HeaderCookie) != "") {
		m.setCacheStatus(w, CacheStatus{Fwd: "bypass"})
		m.next.ServeHTTP(w, r)
		return
	}

	// Advertise the headers that make up the cache key so downstream caches
	// honor the same dimensions.
	addVaryHeaders(w.Header(), m.cfg.Vary)

	// Note: Per RFC 9111, no-cache means revalidate, not bypass. We treat it as
	// bypass for simplicity, which is a common implementation choice.
	if r.Header.Get(httpx.HeaderCacheControl) == httpx.CacheControlNoCache || r.Header.Get(httpx.HeaderCacheControl) == httpx.CacheControlNoStore {
		m.setCacheStatus(w, CacheStatus{Fwd: "bypass"})
		m.next.ServeHTTP(w, r)
		return
	}

	key := generateCacheKey(r, m.cfg.Vary)

	record, found, err := m.store.Get(r.Context(), key)
	if err != nil {
		// Log error and continue to handler on cache fetch failure
		// (fail open - better to serve fresh content than error)
		log.GetGlobalLogger().Error("Cache store get failed", log.E(err), log.F("method", r.Method), log.F("path", r.URL.Path))
	} else if found {
		switch m.freshness(record) {
		case freshnessFresh:
			reg.Counter("cache_requests_total", "result").WithLabelValues("hit").Inc()
			ttl := m.cfg.DefaultTTL
			if !record.StoredAt.IsZero() {
				ttl -= time.Since(record.StoredAt)
			}
			ttl = max(ttl, 0)
			m.writeRecord(w, r, record, CacheStatus{Hit: true, TTL: &ttl})
			return
		case freshnessStale:
			reg.Counter("cache_requests_total", "result").WithLabelValues("stale").Inc()
			ttl := StaleTTL(time.Since(record.StoredAt) - m.cfg.DefaultTTL)
			m.writeRecord(w, r, record, CacheStatus{
				Hit:    true,
				TTL:    &ttl,
				Detail: httpx.CacheControlStaleWhileRevalidate,
			})
			m.refresh(r, key)
			return
		case freshnessExpired:
			// The entry outlived both windows. Treat it as a miss.
		}
	}

	reg.Counter("cache_requests_total", "result").WithLabelValues("miss").Inc()
	m.serveMiss(w, r, key)
}

type freshness int

const (
	freshnessFresh freshness = iota
	freshnessStale
	freshnessExpired
)

// freshness reports whether a cached record is fresh, stale but usable, or
// past its stale window.
func (m *cacheMiddleware) freshness(record Record) freshness {
	if m.staleTTL <= 0 || record.StoredAt.IsZero() {
		return freshnessFresh
	}

	age := time.Since(record.StoredAt)
	switch {
	case age < m.cfg.DefaultTTL:
		return freshnessFresh
	case age < m.cfg.DefaultTTL+m.staleTTL:
		return freshnessStale
	default:
		return freshnessExpired
	}
}

// setCacheStatus writes the configured cache status header(s).
func (m *cacheMiddleware) setCacheStatus(w http.ResponseWriter, status CacheStatus) {
	if m.cacheStatusHeader == "" {
		return
	}
	status.Name = m.cacheName

	if m.headerStyle == HeaderStyleLegacy {
		if legacy := legacyCacheStatus(status); legacy != "" {
			w.Header().Set(m.cacheStatusHeader, legacy)
		}
		return
	}

	w.Header().Set(m.cacheStatusHeader, status.String())
	if m.legacyStatusHeader != "" {
		if legacy := legacyCacheStatus(status); legacy != "" {
			w.Header().Set(m.legacyStatusHeader, legacy)
		}
	}
}

// writeRecord writes a cached record to the response writer.
func (m *cacheMiddleware) writeRecord(w http.ResponseWriter, r *http.Request, record Record, status CacheStatus) {
	m.setCacheStatus(w, status)

	// Only return 304 if If-None-Match was actually provided
	if ifNoneMatch := r.Header.Get(httpx.HeaderIfNoneMatch); ifNoneMatch != "" && etag.Matches(ifNoneMatch, record.ETag) {
		if record.ETag != "" {
			w.Header().Set(httpx.HeaderETag, record.ETag)
		}
		w.WriteHeader(http.StatusNotModified)
		return
	}

	if ifModifiedSince := r.Header.Get(httpx.HeaderIfModifiedSince); ifModifiedSince != "" {
		if parsedTime, err := http.ParseTime(ifModifiedSince); err == nil {
			if !record.LastModified.IsZero() && !record.LastModified.After(parsedTime) {
				w.Header().Set(httpx.HeaderLastModified, record.LastModified.UTC().Format(http.TimeFormat))
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
	}

	// Replay headers from cache, skipping keys already set by other middleware.
	// Vary is merged instead of skipped so cache hits and misses advertise the
	// same dimensions.
	for k, v := range record.Headers {
		if strings.EqualFold(k, httpx.HeaderVary) {
			mergeVaryHeaders(w.Header(), v)
			continue
		}
		if w.Header().Get(k) != "" {
			continue
		}
		for _, val := range v {
			w.Header().Add(k, val)
		}
	}
	if record.ETag != "" {
		w.Header().Set(httpx.HeaderETag, record.ETag)
	}
	w.Header().Set(httpx.HeaderCacheControl, m.cacheControl)
	w.WriteHeader(record.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = w.Write(record.Body)
	}
}

type fetchResult struct {
	record    Record
	cacheable bool
	stored    bool
}

// serveMiss fetches the response from the origin, coalescing concurrent
// misses for the same key when singleflight is enabled.
func (m *cacheMiddleware) serveMiss(w http.ResponseWriter, r *http.Request, key string) {
	// Provisional status so responses that cannot be buffered (and therefore
	// finalize before the outcome is known) still describe the outcome. It is
	// replaced with fwd-status and stored once a buffered response completes.
	m.setCacheStatus(w, CacheStatus{Fwd: "miss"})

	if !m.singleflight {
		m.fetchAndWrite(w, r, key)
		return
	}

	v, err, leader := m.group.Do(key, func() (any, error) {
		return m.fetchAndWrite(w, r, key), nil
	})
	if err != nil {
		// The leader panicked. Serve this request independently.
		m.fetchAndWrite(w, r, key)
		return
	}
	if leader {
		// fetchAndWrite already wrote the response.
		return
	}

	result := v.(fetchResult)
	if result.cacheable {
		m.writeRecord(w, r, result.record, CacheStatus{
			Fwd:       "miss",
			FwdStatus: result.record.StatusCode,
			Stored:    result.stored,
		})
		return
	}
	// Non-cacheable responses cannot be replayed safely, so execute the
	// handler independently.
	m.fetchAndWrite(w, r, key)
}

// fetchAndWrite runs the handler, stores the response when cacheable, and
// writes it to w.
func (m *cacheMiddleware) fetchAndWrite(w http.ResponseWriter, r *http.Request, key string) fetchResult {
	recorder := &cacheResponseRecorder{
		ResponseBuffer:     rwutil.NewResponseBuffer(w, m.cfg.MaxBodySize),
		statusCodeMap:      m.statusCodeMap,
		cacheStatusHeader:  m.cacheStatusHeader,
		legacyStatusHeader: m.legacyStatusHeader,
	}

	m.next.ServeHTTP(recorder, r)

	var result fetchResult
	var eTag string
	var lastModified time.Time
	stored := false

	// A response that overflowed MaxBodySize or was flushed before storing has
	// already been committed to the client; never store its (reset) buffer.
	if recorder.shouldCache && recorder.Buffering {
		lastModified = time.Now().UTC().Truncate(time.Second)
		record := Record{
			StatusCode:   recorder.Status,
			Headers:      recorder.headers,
			Body:         slices.Clone(recorder.Buf.Bytes()),
			LastModified: lastModified,
			StoredAt:     time.Now(),
			VaryHeaders:  extractVaryHeaders(r, m.cfg.Vary),
		}

		if zconfig.OrDefault(m.cfg.ETag, true) {
			hash := sha256.Sum256(record.Body)
			eTag = fmt.Sprintf(`"%s"`, hex.EncodeToString(hash[:]))
			record.ETag = eTag
		}

		ttl := m.cfg.DefaultTTL
		if m.staleTTL > 0 {
			ttl += m.staleTTL
		}
		if err := m.store.Set(context.WithoutCancel(r.Context()), key, record, ttl); err != nil {
			// Log error but don't fail the request
			// (better to serve the response than fail because cache is unavailable)
			log.GetGlobalLogger().Error("Cache store set failed", log.E(err), log.F("method", r.Method), log.F("path", r.URL.Path))
		} else {
			stored = true
		}

		result = fetchResult{record: record, cacheable: true, stored: stored}
	}

	if !recorder.hijacked {
		m.setCacheStatus(recorder, CacheStatus{
			Fwd:       "miss",
			FwdStatus: recorder.Status,
			Stored:    stored,
		})
	}

	// Finalize writes the response with proper headers
	recorder.Finalize(eTag, m.cacheControl, zconfig.OrDefault(m.cfg.ETag, true), zconfig.OrDefault(m.cfg.LastModified, true), lastModified)

	return result
}

// refresh revalidates a stale entry in the background.
func (m *cacheMiddleware) refresh(r *http.Request, key string) {
	if _, loaded := m.refreshing.LoadOrStore(key, struct{}{}); loaded {
		return
	}

	// Detach the request from the client connection so the refresh can finish
	// after the stale response has been written.
	req := r.Clone(context.WithoutCancel(r.Context()))

	go func() {
		defer m.refreshing.Delete(key)
		_, _, _ = m.group.Do(key, func() (any, error) {
			m.fetchAndWrite(&discardWriter{}, req, key)
			return nil, nil
		})
	}()
}

// discardWriter is a ResponseWriter that drops the response. It is used for
// background refreshes.
type discardWriter struct {
	header http.Header
}

func (d *discardWriter) Header() http.Header {
	if d.header == nil {
		d.header = make(http.Header)
	}
	return d.header
}

func (d *discardWriter) Write(p []byte) (int, error) { return len(p), nil }

func (d *discardWriter) WriteHeader(int) {}

// cacheControlValue appends stale-while-revalidate to the configured
// Cache-Control header when stale responses are enabled.
func cacheControlValue(c Config) string {
	if c.StaleTTL <= 0 || strings.Contains(strings.ToLower(c.CacheControl), "stale-while-revalidate") {
		return c.CacheControl
	}
	seconds := int(c.StaleTTL / time.Second)
	if seconds <= 0 {
		return c.CacheControl
	}
	if c.CacheControl == "" {
		return fmt.Sprintf("stale-while-revalidate=%d", seconds)
	}
	return fmt.Sprintf("%s, stale-while-revalidate=%d", c.CacheControl, seconds)
}

// cacheResponseRecorder captures response data for caching.
type cacheResponseRecorder struct {
	*rwutil.ResponseBuffer
	headers            map[string][]string
	shouldCache        bool
	statusCodeMap      map[int]bool
	cacheStatusHeader  string
	legacyStatusHeader string
	hijacked           bool
}

// WriteHeader captures the status code and determines if response should be cached.
func (c *cacheResponseRecorder) WriteHeader(statusCode int) {
	if c.HasWritten || c.hijacked {
		return
	}
	c.ResponseBuffer.WriteHeader(statusCode)
	c.shouldCache = c.statusCodeMap[statusCode]

	if c.shouldCache {
		c.headers = make(map[string][]string)
		for k, v := range c.Header() {
			// Cache status headers are diagnostics for this response, not stored
			// content.
			if c.cacheStatusHeader != "" && strings.EqualFold(k, c.cacheStatusHeader) {
				continue
			}
			if c.legacyStatusHeader != "" && strings.EqualFold(k, c.legacyStatusHeader) {
				continue
			}
			// Skip hop-by-hop and sensitive headers per RFC 9111
			switch k {
			case httpx.HeaderSetCookie, httpx.HeaderConnection, httpx.HeaderKeepAlive,
				httpx.HeaderAuthorization, httpx.HeaderProxyAuthenticate, httpx.HeaderProxyAuthorization,
				httpx.HeaderTE, httpx.HeaderTrailer, httpx.HeaderTransferEncoding, httpx.HeaderUpgrade:
				continue
			}
			copied := make([]string, len(v))
			copy(copied, v)
			c.headers[k] = copied
		}
		// Don't write header yet - defer until Finalize (we're caching)
	} else if !c.HeaderWritten {
		// Not caching - write through immediately to avoid status code loss
		c.ResponseWriter.WriteHeader(statusCode)
		c.HeaderWritten = true
	}
}

// Write captures the response body for caching or passes through for non-cacheable responses.
func (c *cacheResponseRecorder) Write(p []byte) (int, error) {
	if c.hijacked {
		return c.ResponseWriter.Write(p)
	}
	// Once the buffer has been committed (Flush or overflow), write through
	// without re-synthesizing a status; doing so would re-enable caching for a
	// body that is no longer buffered.
	if !c.HasWritten && c.Buffering {
		c.WriteHeader(http.StatusOK)
	}
	if !c.ShouldCache() {
		return c.ResponseWriter.Write(p)
	}
	return c.ResponseBuffer.Write(p)
}

// ReadFrom implements io.ReaderFrom through Write so the size limit and
// cacheability rules apply to io.Copy-based handlers too. The promoted
// ResponseBuffer.ReadFrom would bypass them.
func (c *cacheResponseRecorder) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{c}, r)
}

// ShouldCache returns true if the response should be cached.
func (c *cacheResponseRecorder) ShouldCache() bool {
	return c.shouldCache && c.Buffering
}

// Finalize writes the buffered response to the underlying ResponseWriter.
// etag is the computed ETag to add (if enabled and non-empty).
func (c *cacheResponseRecorder) Finalize(etag, cacheControl string, enableETag, enableLastMod bool, lastModified time.Time) {
	if c.hijacked || !c.Buffering {
		return
	}

	// If we're not caching, the response has already been written through
	if !c.shouldCache {
		return
	}

	// Ensure we have a valid status code
	if !c.HasWritten {
		c.Status = http.StatusOK
	}

	// Set cache headers before writing
	if cacheControl != "" {
		c.ResponseWriter.Header().Set(httpx.HeaderCacheControl, cacheControl)
	}
	if enableETag && etag != "" {
		c.ResponseWriter.Header().Set(httpx.HeaderETag, etag)
	}
	if enableLastMod && !lastModified.IsZero() {
		c.ResponseWriter.Header().Set(httpx.HeaderLastModified, lastModified.UTC().Format(http.TimeFormat))
	}

	c.Commit()
}

func (c *cacheResponseRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c.hijacked = true
	return c.ResponseBuffer.Hijack()
}

func (c *cacheResponseRecorder) Flush() {
	if c.hijacked {
		if flusher, ok := c.ResponseWriter.(http.Flusher); ok {
			flusher.Flush()
		}
		return
	}

	c.shouldCache = false
	flusher, _ := c.ResponseWriter.(http.Flusher)
	c.FlushTo(flusher, nil)
}

// generateCacheKey creates a cache key from request method, URL, and vary headers.
// GET and HEAD share the same cache key per RFC 7231.
func generateCacheKey(r *http.Request, vary []string) string {
	var b strings.Builder
	b.Grow(len(r.Host) + len(r.URL.Path) + len(r.URL.RawQuery) + 32)
	b.WriteString(r.Host)
	b.WriteByte('|')
	// Treat HEAD as GET for cache key purposes
	if r.Method == http.MethodHead {
		b.WriteString(http.MethodGet)
	} else {
		b.WriteString(r.Method)
	}
	b.WriteByte('|')
	b.WriteString(r.URL.Path)
	b.WriteByte('|')
	b.WriteString(r.URL.RawQuery)
	for _, header := range vary {
		if value := r.Header.Get(header); value != "" {
			b.WriteByte('|')
			b.WriteString(header)
			b.WriteByte('=')
			b.WriteString(value)
		}
	}
	return b.String()
}

// mergeVaryHeaders appends Vary values that are not already present, comparing
// comma-separated tokens case-insensitively.
func mergeVaryHeaders(dst http.Header, values []string) {
	for _, value := range values {
		for token := range strings.SplitSeq(value, ",") {
			token = strings.TrimSpace(token)
			if token == "" {
				continue
			}
			found := false
			for _, existing := range dst.Values(httpx.HeaderVary) {
				for existingToken := range strings.SplitSeq(existing, ",") {
					if strings.EqualFold(strings.TrimSpace(existingToken), token) {
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			if !found {
				dst.Add(httpx.HeaderVary, token)
			}
		}
	}
}

// addVaryHeaders adds any missing Vary header values without duplicating them.
func addVaryHeaders(header http.Header, names []string) {
	for _, name := range names {
		found := false
		for _, value := range header.Values(httpx.HeaderVary) {
			for token := range strings.SplitSeq(value, ",") {
				if strings.EqualFold(strings.TrimSpace(token), name) {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			header.Add(httpx.HeaderVary, name)
		}
	}
}

// extractVaryHeaders extracts vary header values from request.
func extractVaryHeaders(r *http.Request, vary []string) map[string]string {
	result := make(map[string]string)
	for _, header := range vary {
		if value := r.Header.Get(header); value != "" {
			result[header] = value
		}
	}
	return result
}
