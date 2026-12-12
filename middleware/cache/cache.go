package cache

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/singleflight"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

// New creates an HTTP caching middleware with the provided configuration that
// follows the origin's Cache-Control, Expires, and Vary headers, generates
// ETags, handles conditional requests and revalidation, supports
// stale-while-revalidate and stale-if-error, invalidates entries after unsafe
// methods, and coalesces concurrent misses.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("cache.New", cfg); ok {
		c = user.withDefaults()
	}

	if c.MaxBodySize != nil && *c.MaxBodySize < 0 {
		panic("cache: MaxBodySize must not be negative")
	}
	if c.MaxEntries != nil && *c.MaxEntries < 0 {
		panic("cache: MaxEntries must not be negative")
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "cache")

	statusCodeMap := make(map[int]bool)
	for _, code := range c.StatusCodes {
		statusCodeMap[code] = true
	}

	headerStyle := c.HeaderStyle
	switch headerStyle {
	case HeaderStyleLegacy, HeaderStyleStandard, HeaderStyleBoth:
	default:
		panic("cache: unknown header style " + string(headerStyle))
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
		store = NewMemoryStore(*c.MaxEntries)
	}

	cacheControl := cacheControlValue(c)
	singleflightEnabled := zconfig.OrDefault(c.Singleflight, true)
	cacheAuthenticated := zconfig.OrDefault(c.CacheAuthenticated, false)
	respectOrigin := zconfig.OrDefault(c.RespectOrigin, true)
	cachePrivate := zconfig.OrDefault(c.CachePrivate, false)
	cacheSetCookie := zconfig.OrDefault(c.CacheSetCookie, false)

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
			respectOrigin:      respectOrigin,
			cachePrivate:       cachePrivate,
			cacheSetCookie:     cacheSetCookie,
			group:              &singleflight.Group[singleflightResult]{},
			backgroundGroup:    &singleflight.Group[singleflightResult]{},
			generations:        make(map[string]uint64),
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
	respectOrigin      bool
	cachePrivate       bool
	cacheSetCookie     bool
	group              *singleflight.Group[singleflightResult]
	backgroundGroup    *singleflight.Group[singleflightResult]
	refreshing         sync.Map

	// genMu guards generations, which detects stores that started before an
	// invalidation so they cannot repopulate the cache with stale data.
	genMu       sync.Mutex
	generations map[string]uint64

	// metaMu serializes read-modify-write updates to the variant list stored in
	// the metadata record.
	metaMu sync.Mutex
}

func (m *cacheMiddleware) serveHTTP(w http.ResponseWriter, r *http.Request) {
	reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		m.setCacheStatus(w, CacheStatus{Fwd: "method"})
		if invalidates(r.Method) {
			sw := &cacheStatusWriter{ResponseWriter: w}
			m.next.ServeHTTP(sw, r)
			status := sw.status
			if status == 0 {
				status = http.StatusOK
			}
			if status >= http.StatusOK && status < http.StatusBadRequest {
				m.invalidate(r)
			}
			return
		}
		m.next.ServeHTTP(w, r)
		return
	}

	if !mwutil.ShouldProcessRequest(r, m.cfg.IncludedPaths, m.cfg.ExcludedPaths) {
		m.next.ServeHTTP(w, r)
		return
	}

	// Range and protocol upgrade requests cannot be served from a stored full
	// response.
	if r.Header.Get(httpx.HeaderRange) != "" || r.Header.Get(httpx.HeaderUpgrade) != "" {
		m.setCacheStatus(w, CacheStatus{Fwd: "bypass"})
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

	for _, header := range m.cfg.BypassRequestHeaders {
		if r.Header.Get(header) != "" {
			m.setCacheStatus(w, CacheStatus{Fwd: "bypass"})
			m.next.ServeHTTP(w, r)
			return
		}
	}

	// Advertise the headers that make up the cache key so downstream caches
	// honor the same dimensions.
	varyHeaders := m.cfg.Vary
	if m.cacheAuthenticated {
		varyHeaders = UnionFields(varyHeaders, identityVaryFields)
	}
	addVaryHeaders(w.Header(), varyHeaders)

	reqCC := ParseCacheControl(r.Header.Values(httpx.HeaderCacheControl))
	forceRefresh := false
	if m.respectOrigin {
		forceRefresh = reqCC.NoCache ||
			(reqCC.MaxAge != nil && *reqCC.MaxAge == 0) ||
			strings.EqualFold(strings.TrimSpace(r.Header.Get(httpx.HeaderPragma)), httpx.CacheControlNoCache)

		// A request no-store forbids reading or writing the cache.
		if reqCC.NoStore {
			m.setCacheStatus(w, CacheStatus{Fwd: "bypass"})
			m.next.ServeHTTP(w, r)
			return
		}
	} else if r.Header.Get(httpx.HeaderCacheControl) == httpx.CacheControlNoCache ||
		r.Header.Get(httpx.HeaderCacheControl) == httpx.CacheControlNoStore {
		// Preserve the pre-origin behavior: a request no-cache or no-store
		// bypasses the cache entirely. Other request directives are ignored.
		m.setCacheStatus(w, CacheStatus{Fwd: "bypass"})
		m.next.ServeHTTP(w, r)
		return
	}

	base := baseCacheKey(r)
	r = m.withGeneration(r, base)
	meta, metaFound, err := m.store.Get(r.Context(), metaCacheKey(base))
	if err != nil {
		// Log error and continue to handler on cache fetch failure
		// (fail open - better to serve fresh content than error)
		log.FromContext(r.Context()).Error("Cache store get failed", "error", err, "method", r.Method, "path", r.URL.Path)
		metaFound = false
	}

	var vary []string
	if metaFound {
		if fields, ok := metaVary(meta); ok {
			vary = fields
		} else {
			metaFound = false
		}
	}

	var record Record
	var found bool
	var key string
	if metaFound {
		key = m.variantKey(base, vary, r)
		record, found, err = m.store.Get(r.Context(), key)
		if err != nil {
			log.FromContext(r.Context()).Error("Cache store get failed", "error", err, "method", r.Method, "path", r.URL.Path)
			found = false
		}
		if found && !validStoredStatus(record.StatusCode) {
			// Records written with an incompatible schema can decode without a
			// status. Serving one would call WriteHeader(0) and panic.
			found = false
		}
	}

	now := time.Now()
	var staleRecord *Record
	if found {
		headers := http.Header(record.Headers)
		d := ParseCacheControl(headers.Values(httpx.HeaderCacheControl))
		age := CurrentAge(record, now)
		if !m.respectOrigin {
			// Legacy mode ages records by time spent in the cache only; a
			// missing StoredAt is treated as fresh.
			age = 0
			if !record.StoredAt.IsZero() {
				age = max(now.Sub(record.StoredAt), 0)
			}
		}
		freshness := m.freshnessLifetime(record, d)

		if m.respectOrigin {
			if reqCC.MaxAge != nil && age > *reqCC.MaxAge {
				forceRefresh = true
			}
			if reqCC.MinFresh != nil && freshness-age < *reqCC.MinFresh {
				forceRefresh = true
			}
		}

		fresh := age < freshness
		if !m.respectOrigin && (m.staleTTL <= 0 || record.StoredAt.IsZero()) {
			// Legacy mode without a stale window treats every stored record as
			// fresh, regardless of age.
			fresh = true
		}
		if fresh && !forceRefresh {
			reg.Counter("cache_requests_total", "result").WithLabelValues("hit").Inc()
			ttl := max(freshness-age, 0)
			m.writeRecord(w, r, record, CacheStatus{Hit: true, TTL: &ttl}, age)
			return
		}

		if !forceRefresh {
			if window, ok := m.staleWindow(d); ok && staleWithin(&window, age, freshness) {
				reg.Counter("cache_requests_total", "result").WithLabelValues("stale").Inc()
				ttl := StaleTTL(age - freshness)
				m.writeRecord(w, r, record, CacheStatus{
					Hit:    true,
					TTL:    &ttl,
					Detail: httpx.CacheControlStaleWhileRevalidate,
				}, age)
				m.refresh(r, base, key, record)
				return
			}
			if m.respectOrigin && requestAllowsStale(reqCC, d, age, freshness) {
				reg.Counter("cache_requests_total", "result").WithLabelValues("stale").Inc()
				ttl := StaleTTL(age - freshness)
				m.writeRecord(w, r, record, CacheStatus{
					Hit:    true,
					TTL:    &ttl,
					Detail: cacheStatusDetailRequestMaxStale,
				}, age)
				return
			}
		}

		if m.respectOrigin && reqCC.OnlyIfCached {
			m.gatewayTimeout(w, r)
			return
		}

		if m.respectOrigin {
			allowSIE := !forceRefresh && !d.NoCache && !d.MustRevalidate && !d.ProxyRevalidate &&
				staleWithin(d.StaleIfError, age, freshness)
			if hasValidators(record) {
				reason := "stale"
				if forceRefresh {
					reason = "request"
				}
				m.revalidate(w, r, base, key, record, reason, allowSIE)
				return
			}
			if allowSIE {
				rec := record
				staleRecord = &rec
			}
		}
	}

	if m.respectOrigin && reqCC.OnlyIfCached {
		m.gatewayTimeout(w, r)
		return
	}

	reg.Counter("cache_requests_total", "result").WithLabelValues("miss").Inc()
	m.serveMiss(w, r, base, key, staleRecord)
}

// invalidates reports whether a method invalidates the target URI on success,
// as required for unsafe methods by RFC 9111 §4.4.
func invalidates(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// invalidate makes every stored variant of the request's URL unreachable. The
// metadata record is the entry point for every variant, so removing it forces
// the next GET to fetch a new representation.
func (m *cacheMiddleware) invalidate(r *http.Request) {
	base := getBaseCacheKey(r)

	// Bump first so stores that started before this invalidation are discarded
	// when they try to write their result.
	m.bumpGeneration(base)

	ctx := context.WithoutCancel(r.Context())
	if err := deleteVariants(ctx, m.store, base); err != nil {
		log.FromContext(r.Context()).Error("Cache invalidate failed", "error", err, "method", r.Method, "path", r.URL.Path)
		return
	}
	metrics.SafeRegistry(metrics.GetRegistry(r.Context())).
		Counter("cache_invalidations_total").Inc()
}

// freshnessLifetime returns how long the stored response stays fresh. In legacy
// mode the configured TTL wins; otherwise the origin directives decide.
func (m *cacheMiddleware) freshnessLifetime(record Record, d Directives) time.Duration {
	if !m.respectOrigin {
		return m.cfg.DefaultTTL
	}
	return d.FreshnessLifetime(http.Header(record.Headers), m.cfg.DefaultTTL, record.StoredAt)
}

// staleWindow returns the allowed stale window and whether stale serving is
// permitted at all.
func (m *cacheMiddleware) staleWindow(d Directives) (time.Duration, bool) {
	if !m.respectOrigin {
		if m.staleTTL > 0 {
			return m.staleTTL, true
		}
		return 0, false
	}
	if d.NoCache || d.MustRevalidate || d.ProxyRevalidate {
		return 0, false
	}
	// Origin mode serves stale only when the stored response permits it. When
	// the origin omitted Cache-Control, the fallback header injected at store
	// time already carries the configured stale-while-revalidate window.
	if d.StaleWhileRevalidate != nil {
		return *d.StaleWhileRevalidate, true
	}
	return 0, false
}

// requestAllowsStale reports whether the request's max-stale directive permits
// serving a stale response.
func requestAllowsStale(cc, d Directives, age, freshness time.Duration) bool {
	if cc.MaxStale == nil && !cc.MaxStaleAny {
		return false
	}
	if d.NoCache || d.MustRevalidate || d.ProxyRevalidate {
		return false
	}
	if cc.MaxStaleAny {
		return true
	}
	return max(age-freshness, 0) <= *cc.MaxStale
}

func (m *cacheMiddleware) gatewayTimeout(w http.ResponseWriter, r *http.Request) {
	metrics.SafeRegistry(metrics.GetRegistry(r.Context())).
		Counter("cache_requests_total", "result").WithLabelValues("miss").Inc()
	w.WriteHeader(http.StatusGatewayTimeout)
}

// setCacheStatus writes the configured cache status header(s). Existing
// members from other caches are preserved; a previous member from this cache
// is replaced.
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

	m.setCacheStatusMember(w.Header(), m.cacheStatusHeader, status.String())
	if m.legacyStatusHeader != "" {
		if legacy := legacyCacheStatus(status); legacy != "" {
			w.Header().Set(m.legacyStatusHeader, legacy)
		}
	}
}

// setCacheStatusMember replaces this cache's member in a comma-separated
// Cache-Status list while preserving members added by outer caches.
func (m *cacheMiddleware) setCacheStatusMember(h http.Header, name, value string) {
	existing := h.Values(name)
	if len(existing) == 0 {
		h.Set(name, value)
		return
	}

	members := splitHeaderList(strings.Join(existing, ", "))
	kept := members[:0]
	for _, member := range members {
		member = strings.TrimSpace(member)
		if member == "" || isCacheStatusMember(member, m.cacheName) {
			continue
		}
		kept = append(kept, member)
	}
	kept = append(kept, value)
	h.Set(name, strings.Join(kept, ", "))
}

// isCacheStatusMember reports whether a Cache-Status member belongs to the
// named cache.
func isCacheStatusMember(member, cacheName string) bool {
	return member == cacheName || strings.HasPrefix(member, cacheName+";")
}

// splitHeaderList splits a comma-separated header list, ignoring commas inside
// quoted strings.
func splitHeaderList(value string) []string {
	var members []string
	var b strings.Builder
	inQuotes := false
	escaped := false
	for _, r := range value {
		switch {
		case escaped:
			b.WriteRune(r)
			escaped = false
		case inQuotes && r == '\\':
			b.WriteRune(r)
			escaped = true
		case r == '"':
			inQuotes = !inQuotes
			b.WriteRune(r)
		case r == ',' && !inQuotes:
			members = append(members, b.String())
			b.Reset()
		default:
			b.WriteRune(r)
		}
	}
	return append(members, b.String())
}

// validStoredStatus reports whether a status read from a cache store can be
// written to the response. A zero or out-of-range status means the record was
// written with an incompatible schema or is corrupt.
func validStoredStatus(code int) bool {
	return code >= 100 && code <= 999
}

// writeRecord writes a cached record to the response writer.
func (m *cacheMiddleware) writeRecord(w http.ResponseWriter, r *http.Request, record Record, status CacheStatus, age time.Duration) {
	m.setCacheStatus(w, status)
	w.Header().Set(httpx.HeaderAge, strconv.FormatInt(int64(max(age.Seconds(), 0)), 10))

	if !preconditionsSatisfied(r, record) {
		w.Header().Del(httpx.HeaderContentLength)
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}

	notModified := clientNotModified(r, record)

	// Replay headers from cache, skipping keys already set by other middleware.
	// Vary is merged instead of skipped so cache hits and misses advertise the
	// same dimensions. A 304 must carry the metadata that would have been sent
	// with the stored response, including Cache-Control and Expires.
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
	if !record.LastModified.IsZero() && w.Header().Get(httpx.HeaderLastModified) == "" {
		w.Header().Set(httpx.HeaderLastModified, record.LastModified.UTC().Format(http.TimeFormat))
	}
	if !m.respectOrigin ||
		(w.Header().Get(httpx.HeaderCacheControl) == "" && w.Header().Get(httpx.HeaderExpires) == "") {
		w.Header().Set(httpx.HeaderCacheControl, m.cacheControl)
	}

	if notModified {
		w.Header().Del(httpx.HeaderContentLength)
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.WriteHeader(record.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = w.Write(record.Body)
	}
}

type fetchResult struct {
	record    Record
	cacheable bool
	stored    bool
	base      string
	key       string
	vary      []string
	stale     *Record
	fwdStatus int
}

// singleflightKind tags the value returned by a coalesced call so a waiter
// never assumes the wrong result type.
type singleflightKind int

const (
	singleflightFetch singleflightKind = iota
	singleflightRevalidate
)

// singleflightResult is the tagged value returned through singleflight.
type singleflightResult struct {
	kind       singleflightKind
	fetch      fetchResult
	revalidate revalidateResult
}

// fetchOutcome is the result of running the downstream handler for a cache
// miss. The response is buffered; the caller writes it to the client after any
// singleflight slot is released.
type fetchOutcome struct {
	result       fetchResult
	recorder     *cacheResponseRecorder
	cacheControl string
	etag         string
	lastModified time.Time
}

// serveMiss fetches the response from the origin, coalescing concurrent
// misses for the same key when singleflight is enabled. fallback is set when a
// stale response may replace a failed origin response.
func (m *cacheMiddleware) serveMiss(w http.ResponseWriter, r *http.Request, base, key string, fallback *Record) {
	// Provisional status so responses that cannot be buffered (and therefore
	// finalize before the outcome is known) still describe the outcome. It is
	// replaced with fwd-status and stored once a buffered response completes.
	m.setCacheStatus(w, CacheStatus{Fwd: "miss"})

	sfKey := key
	if sfKey == "" {
		sfKey = base
	}

	if !m.singleflight {
		m.writeFetchOutcome(w, r, m.fetch(w, r, base, fallback))
		return
	}

	var outcome fetchOutcome
	v, err, leader := m.group.Do(r.Context(), sfKey, func() (singleflightResult, error) {
		outcome = m.fetch(w, r, base, fallback)
		return singleflightResult{
			kind:  singleflightFetch,
			fetch: outcome.result,
		}, nil
	})
	if err != nil {
		if r.Context().Err() != nil {
			// This waiter gave up while another request was in flight.
			return
		}
		// The leader panicked. Serve this request independently.
		m.writeFetchOutcome(w, r, m.fetch(w, r, base, fallback))
		return
	}
	if leader {
		// The fetch is complete and the singleflight slot is released. Write
		// the buffered response now, outside the slot.
		m.writeFetchOutcome(w, r, outcome)
		return
	}

	if v.kind != singleflightFetch {
		// The awaited call was a different operation. Serve independently.
		m.writeFetchOutcome(w, r, m.fetch(w, r, base, fallback))
		return
	}
	result := v.fetch
	if result.stale != nil {
		m.serveStaleOnError(w, r, *result.stale, result.fwdStatus, "stale")
		return
	}
	if result.cacheable {
		// When the group key was the base key, the leader may have stored a
		// variant for different Vary values. Only replay a matching response.
		if m.variantKey(result.base, result.vary, r) == result.key {
			m.writeRecord(w, r, result.record, CacheStatus{
				Fwd:       "miss",
				FwdStatus: result.record.StatusCode,
				Stored:    result.stored,
			}, CurrentAge(result.record, time.Now()))
			return
		}
	}
	// Non-cacheable responses cannot be replayed safely, so execute the
	// handler independently.
	m.writeFetchOutcome(w, r, m.fetch(w, r, base, fallback))
}

// writeFetchOutcome writes a buffered fetch result to the client. It runs after
// the singleflight slot is released so waiters are not blocked behind the
// leader's client write.
func (m *cacheMiddleware) writeFetchOutcome(w http.ResponseWriter, r *http.Request, outcome fetchOutcome) {
	if outcome.result.stale != nil {
		m.serveStaleOnError(w, r, *outcome.result.stale, outcome.result.fwdStatus, "stale")
		return
	}
	if outcome.recorder == nil {
		return
	}
	outcome.recorder.Finalize(
		outcome.etag,
		outcome.cacheControl,
		zconfig.OrDefault(m.cfg.ETag, true),
		zconfig.OrDefault(m.cfg.LastModified, true),
		outcome.lastModified,
	)
}

// responseStorable reports whether a fetched response may enter the cache.
func (m *cacheMiddleware) responseStorable(status int, headers http.Header) bool {
	if !m.statusCodeMap[status] || status == http.StatusNotModified {
		return false
	}
	if !m.respectOrigin {
		return true
	}
	d := ParseCacheControl(headers.Values(httpx.HeaderCacheControl))
	if !m.directivesStorable(d, headers) {
		return false
	}
	// A response that is never fresh needs validators to be worth storing.
	if d.FreshnessLifetime(headers, m.cfg.DefaultTTL, time.Now()) <= 0 &&
		headers.Get(httpx.HeaderETag) == "" && headers.Get(httpx.HeaderLastModified) == "" {
		return false
	}
	return true
}

// directivesStorable reports whether the origin directives allow a shared
// cache to store the response.
func (m *cacheMiddleware) directivesStorable(d Directives, headers http.Header) bool {
	if d.NoStore {
		return false
	}
	if len(headers.Values(httpx.HeaderSetCookie)) > 0 && !m.cacheSetCookie {
		return false
	}
	if d.Private && !m.cachePrivate {
		return false
	}
	if _, star := ParseVary(headers.Values(httpx.HeaderVary)); star {
		return false
	}
	return true
}

// fetch runs the handler and stores the response when cacheable. It does not
// write a buffered response to the client; the caller does that after any
// singleflight slot is released. Non-cacheable responses stream through to w
// during the handler call because they cannot be replayed.
//
// When fallback is set, the response is buffered so a 5xx can be replaced by
// the stale record.
func (m *cacheMiddleware) fetch(w http.ResponseWriter, r *http.Request, base string, fallback *Record) fetchOutcome {
	recorder := &cacheResponseRecorder{
		ResponseBuffer:     rwutil.NewResponseBuffer(w, *m.cfg.MaxBodySize),
		statusCodeMap:      m.statusCodeMap,
		cacheStatusHeader:  m.cacheStatusHeader,
		legacyStatusHeader: m.legacyStatusHeader,
		storable:           m.responseStorable,
		bufferAll:          fallback != nil,
		suppressBody:       r.Method == http.MethodHead,
	}
	if recorder.bufferAll {
		recorder.baseHeaders = cloneHeader(w.Header())
	}

	m.next.ServeHTTP(recorder, r)
	if r.Context().Err() != nil {
		// The request was canceled or the background refresh timed out; never
		// store a response that may be incomplete.
		return fetchOutcome{}
	}

	if recorder.Hijacked {
		return fetchOutcome{}
	}

	// A failed origin response may be replaced by stale content. The response
	// was buffered only when the request allowed that fallback.
	if fallback != nil && recorder.Buffering && recorder.Status >= http.StatusInternalServerError {
		recorder.restoreHeaders()
		return fetchOutcome{result: fetchResult{stale: fallback, fwdStatus: recorder.Status}}
	}

	var result fetchResult
	var outcome storedResponse
	stored := false

	// A response that overflowed MaxBodySize or was flushed before storing has
	// already been committed to the client; never store its (reset) buffer.
	if recorder.shouldCache && recorder.Buffering {
		// HEAD responses compute validators but are not stored: the handler may
		// have suppressed the body, so storing the record could replay an empty
		// body to a later GET.
		persist := r.Method != http.MethodHead
		hadETag := recorder.Header().Get(httpx.HeaderETag) != ""
		outcome = m.storeBuffered(r, base, recorder, time.Now(), persist)
		stored = outcome.stored
		if persist && outcome.record.StatusCode != 0 {
			result = fetchResult{
				record:    outcome.record,
				cacheable: true,
				stored:    stored,
				base:      base,
				key:       outcome.key,
				vary:      outcome.vary,
			}
		}
		if !persist && !hadETag && len(recorder.Buf.Bytes()) == 0 {
			// The handler produced no body for HEAD, so a generated ETag would
			// describe an empty representation rather than the GET response.
			outcome.etag = ""
		}
	}

	m.setCacheStatus(recorder, CacheStatus{
		Fwd:       "miss",
		FwdStatus: recorder.Status,
		Stored:    stored,
	})

	finalCacheControl := m.cacheControl
	if m.respectOrigin &&
		(recorder.Header().Get(httpx.HeaderCacheControl) != "" || recorder.Header().Get(httpx.HeaderExpires) != "") {
		finalCacheControl = ""
	}

	return fetchOutcome{
		result:       result,
		recorder:     recorder,
		cacheControl: finalCacheControl,
		etag:         outcome.etag,
		lastModified: outcome.lastModified,
	}
}

// IsBackgroundRefresh reports whether ctx belongs to a background cache
// refresh. Middleware with side effects can use it to skip work that should
// only happen for client requests. Background refreshes still run the
// downstream chain, so place the cache middleware after middleware that must
// not run without a client.
func IsBackgroundRefresh(ctx context.Context) bool {
	return mwutil.IsBackgroundRefresh(ctx)
}

// refresh revalidates a stale entry in the background.
func (m *cacheMiddleware) refresh(r *http.Request, base, key string, record Record) {
	sfKey := key
	if sfKey == "" {
		sfKey = base
	}
	if _, loaded := m.refreshing.LoadOrStore(sfKey, struct{}{}); loaded {
		return
	}

	// Detach the request from the client connection so the refresh can finish
	// after the stale response has been written, but bound the refresh so a
	// stalled origin cannot block future refreshes for this key.
	timeout := m.cfg.RefreshTimeout
	if timeout <= 0 {
		timeout = DefaultRefreshTimeout
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), timeout)
	ctx = mwutil.WithBackgroundRefresh(ctx)
	req := r.Clone(ctx)

	go func() {
		defer cancel()
		defer m.refreshing.Delete(sfKey)
		defer func() {
			if rec := recover(); rec != nil {
				log.FromContext(r.Context()).Error("Cache background refresh panicked",
					"panic", rec,
					"method", req.Method,
					"path", req.URL.Path)
			}
		}()

		// Background refreshes use a separate singleflight namespace so a
		// foreground request can never join a refresh and observe its nil
		// result. The outcome is discarded: a refresh updates storage only.
		if m.respectOrigin && hasValidators(record) {
			_, _, _ = m.backgroundGroup.Do(ctx, sfKey, func() (singleflightResult, error) {
				m.doRevalidate(&discardWriter{}, req, base, key, record, "stale", false)
				return singleflightResult{}, nil
			})
			return
		}
		_, _, _ = m.backgroundGroup.Do(ctx, sfKey, func() (singleflightResult, error) {
			m.fetch(&discardWriter{}, req, base, nil)
			return singleflightResult{}, nil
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

// cacheStatusWriter records the response status while passing it through. It is
// used to decide whether an unsafe request should invalidate the cache.
type cacheStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *cacheStatusWriter) WriteHeader(code int) {
	if rwutil.IsInformational(code) {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

// Write is intentionally not overridden. The embedded ResponseWriter promotes
// it, so the wrapper is not an output sink. A handler that writes without an
// explicit WriteHeader is treated as an implicit 200 by the caller.

func (w *cacheStatusWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *cacheStatusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// Hijack forwards to the underlying writer when it supports hijacking.
func (w *cacheStatusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return hijacker.Hijack()
}

// Push forwards to the underlying writer when it supports HTTP/2 push.
func (w *cacheStatusWriter) Push(target string, opts *http.PushOptions) error {
	pusher, ok := w.ResponseWriter.(http.Pusher)
	if !ok {
		return http.ErrNotSupported
	}
	return pusher.Push(target, opts)
}

// ReadFrom forwards to the underlying writer when it supports io.ReaderFrom.
func (w *cacheStatusWriter) ReadFrom(r io.Reader) (int64, error) {
	if readerFrom, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return readerFrom.ReadFrom(r)
	}
	return io.Copy(w.ResponseWriter, r)
}

var (
	_ http.Hijacker = (*cacheStatusWriter)(nil)
	_ http.Pusher   = (*cacheStatusWriter)(nil)
	_ io.ReaderFrom = (*cacheStatusWriter)(nil)
)

// cacheControlValue appends stale-while-revalidate to the configured
// Cache-Control header when stale responses are enabled.
func cacheControlValue(c Config) string {
	if c.StaleTTL <= 0 || strings.Contains(strings.ToLower(c.CacheControl), httpx.CacheControlStaleWhileRevalidate) {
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
	storable           func(status int, headers http.Header) bool
	// bufferAll defers the response even when it is not storable, so a
	// revalidation or stale-if-error fallback can inspect it first.
	bufferAll   bool
	baseHeaders http.Header
	// suppressBody drops the buffered body from HEAD responses.
	suppressBody bool
}

// WriteHeader captures the status code and determines if response should be cached.
func (c *cacheResponseRecorder) WriteHeader(statusCode int) {
	if c.HasWritten || c.Hijacked {
		return
	}
	if rwutil.IsInformational(statusCode) {
		c.ResponseBuffer.WriteHeader(statusCode)
		return
	}
	c.ResponseBuffer.WriteHeader(statusCode)
	c.shouldCache = c.statusCodeMap[statusCode]
	if c.shouldCache && c.storable != nil && !c.storable(statusCode, c.Header()) {
		c.shouldCache = false
	}

	if c.shouldCache {
		c.headers = make(map[string][]string)
		for k, v := range c.Header() {
			if skipStoredHeader(k, c.cacheStatusHeader, c.legacyStatusHeader) {
				continue
			}
			copied := make([]string, len(v))
			copy(copied, v)
			c.headers[k] = copied
		}
	}

	// Defer writing while buffering, either to store the response or because a
	// stale-if-error fallback may need to replace it.
	if !c.shouldCache && !c.bufferAll && !c.HeaderWritten {
		c.ResponseWriter.WriteHeader(statusCode)
		c.HeaderWritten = true
	}
}

// Write captures the response body for caching or passes through for non-cacheable responses.
//
// The writes go through an io.Writer view: the cache only relays bytes produced
// by the handler and does not generate response content. Keeping the static type
// free of http.ResponseWriter makes that relay explicit and avoids false-positive
// XSS reports from taint analysis.
func (c *cacheResponseRecorder) Write(p []byte) (int, error) {
	if c.Hijacked {
		return io.Writer(c.ResponseWriter).Write(p)
	}
	// Once the buffer has been committed (Flush or overflow), write through
	// without re-synthesizing a status; doing so would re-enable caching for a
	// body that is no longer buffered.
	if !c.HasWritten && c.Buffering {
		c.WriteHeader(http.StatusOK)
	}
	if !c.Buffering || (!c.shouldCache && !c.bufferAll) {
		return io.Writer(c.ResponseWriter).Write(p)
	}
	return io.Writer(c.ResponseBuffer).Write(p)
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
	if c.Hijacked || !c.Buffering {
		return
	}

	// If we're not caching and were not asked to buffer everything, the
	// response has already been written through.
	if !c.shouldCache && !c.bufferAll {
		return
	}

	// Ensure we have a valid status code
	if !c.HasWritten {
		c.Status = http.StatusOK
	}

	// Set cache headers before writing
	if c.shouldCache {
		if cacheControl != "" {
			c.ResponseWriter.Header().Set(httpx.HeaderCacheControl, cacheControl)
		}
		if enableETag && etag != "" {
			c.ResponseWriter.Header().Set(httpx.HeaderETag, etag)
		}
		if enableLastMod && !lastModified.IsZero() {
			c.ResponseWriter.Header().Set(httpx.HeaderLastModified, lastModified.UTC().Format(http.TimeFormat))
		}
	}

	if c.suppressBody {
		c.Buf.Reset()
	}
	c.Commit()
}

// restoreHeaders rolls the client's header map back to its pre-request state.
// It is used when a failed origin response is replaced by a stale record.
func (c *cacheResponseRecorder) restoreHeaders() {
	if c.baseHeaders == nil || c.ResponseWriter == nil {
		return
	}
	replaceHeaders(c.Header(), c.baseHeaders)
}

func (c *cacheResponseRecorder) Flush() {
	if c.Hijacked {
		if flusher, ok := c.ResponseWriter.(http.Flusher); ok {
			flusher.Flush()
		}
		return
	}

	c.shouldCache = false
	if c.suppressBody {
		c.Buf.Reset()
	}
	flusher, _ := c.ResponseWriter.(http.Flusher)
	c.FlushTo(flusher, nil)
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

// generationKey carries the invalidation generation captured at request start.
type generationKey struct{}

// generation returns the current invalidation generation for base.
func (m *cacheMiddleware) generation(base string) uint64 {
	m.genMu.Lock()
	defer m.genMu.Unlock()
	return m.generations[base]
}

// bumpGeneration invalidates stores that started before the call.
func (m *cacheMiddleware) bumpGeneration(base string) {
	m.genMu.Lock()
	defer m.genMu.Unlock()
	m.generations[base]++
}

// withGeneration captures the current invalidation generation in the request
// context so later writes can tell whether an invalidation happened meanwhile.
func (m *cacheMiddleware) withGeneration(r *http.Request, base string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), generationKey{}, m.generation(base)))
}

// requestGeneration returns the invalidation generation captured when the
// request began.
func requestGeneration(r *http.Request) uint64 {
	gen, _ := r.Context().Value(generationKey{}).(uint64)
	return gen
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
