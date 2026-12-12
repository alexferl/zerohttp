package cache

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	etagpkg "go.zerohttp.dev/zerohttp/v2/middleware/etag"
)

// recordETag returns the validator stored with the record, falling back to the
// header map for records written by another implementation.
func recordETag(record Record) string {
	if record.ETag != "" {
		return record.ETag
	}
	return http.Header(record.Headers).Get(httpx.HeaderETag)
}

// recordLastModified returns the validator stored with the record, falling
// back to the header map.
func recordLastModified(record Record) time.Time {
	if !record.LastModified.IsZero() {
		return record.LastModified
	}
	return lastModifiedFrom(http.Header(record.Headers))
}

// hasValidators reports whether the record can be revalidated conditionally.
func hasValidators(record Record) bool {
	return recordETag(record) != "" || !recordLastModified(record).IsZero()
}

// conditionalRequest clones r for a conditional request to the origin using
// the stored validators. The client's own validators are not forwarded.
func conditionalRequest(r *http.Request, record Record) *http.Request {
	req := r.Clone(r.Context())
	req.Method = http.MethodGet
	req.Body = nil
	req.GetBody = nil
	req.Header.Del(httpx.HeaderIfNoneMatch)
	req.Header.Del(httpx.HeaderIfModifiedSince)

	if etag := recordETag(record); etag != "" {
		req.Header.Set(httpx.HeaderIfNoneMatch, etag)
	} else if lastModified := recordLastModified(record); !lastModified.IsZero() {
		req.Header.Set(httpx.HeaderIfModifiedSince, lastModified.UTC().Format(http.TimeFormat))
	}
	return req
}

// clientNotModified evaluates the client's conditional request against the
// stored record. If-None-Match takes precedence over If-Modified-Since.
func clientNotModified(r *http.Request, record Record) bool {
	if ifNoneMatch := r.Header.Get(httpx.HeaderIfNoneMatch); ifNoneMatch != "" {
		etag := recordETag(record)
		return etag != "" && etagpkg.Matches(ifNoneMatch, etag)
	}

	ifModifiedSince := r.Header.Get(httpx.HeaderIfModifiedSince)
	if ifModifiedSince == "" {
		return false
	}
	parsed, err := http.ParseTime(ifModifiedSince)
	if err != nil {
		return false
	}
	lastModified := recordLastModified(record)
	return !lastModified.IsZero() && !lastModified.After(parsed)
}

// preconditionsSatisfied evaluates If-Match and If-Unmodified-Since for a
// cache hit. If-Match takes precedence and uses the strong comparison required
// by RFC 9110; If-Unmodified-Since is ignored when If-Match is present.
func preconditionsSatisfied(r *http.Request, record Record) bool {
	if ifMatch := r.Header.Get(httpx.HeaderIfMatch); ifMatch != "" {
		return ifMatchSatisfied(ifMatch, recordETag(record))
	}

	ifUnmodifiedSince := r.Header.Get(httpx.HeaderIfUnmodifiedSince)
	if ifUnmodifiedSince == "" {
		return true
	}
	parsed, err := http.ParseTime(ifUnmodifiedSince)
	if err != nil {
		return true
	}
	lastModified := recordLastModified(record)
	return lastModified.IsZero() || !lastModified.After(parsed)
}

// ifMatchSatisfied reports whether an If-Match condition matches the stored
// strong ETag. Weak validators never satisfy If-Match.
func ifMatchSatisfied(ifMatch, etag string) bool {
	if ifMatch == "*" {
		return true
	}
	if etag == "" || strings.HasPrefix(etag, "W/") {
		return false
	}
	for candidate := range strings.SplitSeq(ifMatch, ",") {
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

func hasContentEncoding(headers http.Header) bool {
	value := strings.TrimSpace(headers.Get(httpx.HeaderContentEncoding))
	return value != "" && !strings.EqualFold(value, "identity")
}

func cloneHeader(src http.Header) http.Header {
	out := make(http.Header, len(src))
	for key, values := range src {
		out[key] = slices.Clone(values)
	}
	return out
}

func replaceHeaders(dst http.Header, src map[string][]string) {
	for key := range dst {
		delete(dst, key)
	}
	for key, values := range src {
		dst[key] = slices.Clone(values)
	}
}

// changedHeaders returns the fields that differ from the pre-request header
// state. It is used to apply only the origin's 304 updates to a stored record
// instead of copying headers added by this middleware.
func changedHeaders(current, base http.Header) http.Header {
	out := make(http.Header)
	for key, values := range current {
		if slices.Equal(values, base.Values(key)) {
			continue
		}
		out[key] = values
	}
	return out
}

func skipHopByHop(name string) bool {
	switch http.CanonicalHeaderKey(name) {
	case httpx.HeaderConnection, httpx.HeaderKeepAlive, httpx.HeaderProxyAuthenticate,
		httpx.HeaderProxyAuthorization, httpx.HeaderTE, httpx.HeaderTrailer,
		httpx.HeaderTransferEncoding, httpx.HeaderUpgrade:
		return true
	}
	return false
}

func isCacheStatusHeader(name, primary, legacy string) bool {
	if primary != "" && strings.EqualFold(name, primary) {
		return true
	}
	return legacy != "" && strings.EqualFold(name, legacy)
}

func skipStoredHeader(name, primary, legacy string) bool {
	if name == "" || isCacheStatusHeader(name, primary, legacy) || skipHopByHop(name) {
		return true
	}
	return strings.EqualFold(name, httpx.HeaderSetCookie) ||
		strings.EqualFold(name, httpx.HeaderAuthorization)
}

// mergeNotModified applies a 304 response's headers to the stored record, as
// required by RFC 9111 §4.3.4. Age is reset because the origin just confirmed
// the stored representation as current.
func mergeNotModified(stored, update http.Header, primary, legacy string) http.Header {
	merged := cloneHeader(stored)
	merged.Del(httpx.HeaderAge)
	for key, values := range update {
		if skipStoredHeader(key, primary, legacy) {
			continue
		}
		// The stored body is authoritative for its own framing.
		if strings.EqualFold(key, httpx.HeaderContentLength) {
			continue
		}
		merged[key] = slices.Clone(values)
	}
	return merged
}

// revalidateResult describes the outcome of a conditional origin request so
// concurrent waiters can replay it.
type revalidateResult struct {
	record      Record
	replayable  bool
	notModified bool
	stale       bool
	fwdStatus   int
	stored      bool
}

// revalidateOutcome is the result of a conditional origin request. The caller
// writes it to the client after any singleflight slot is released.
type revalidateOutcome struct {
	result       revalidateResult
	recorder     *cacheResponseRecorder
	merged       *Record
	stale        *Record
	fwdStatus    int
	reason       string
	finalize     bool
	stored       bool
	etag         string
	lastModified time.Time
}

// revalidate performs a conditional request using the stored validators and
// either refreshes the entry (304), replaces it, or falls back to stale content
// when the origin fails within the stale-if-error window.
func (m *cacheMiddleware) revalidate(w http.ResponseWriter, r *http.Request, base, key string, record Record, reason string, allowSIE bool) {
	m.setCacheStatus(w, CacheStatus{Fwd: reason})

	sfKey := key
	if sfKey == "" {
		sfKey = base
	}

	if !m.singleflight {
		m.writeRevalidateOutcome(w, r, m.doRevalidate(w, r, base, key, record, reason, allowSIE))
		return
	}

	var outcome revalidateOutcome
	v, err, leader := m.group.Do(sfKey, func() (any, error) {
		outcome = m.doRevalidate(w, r, base, key, record, reason, allowSIE)
		return singleflightResult{
			kind:       singleflightRevalidate,
			revalidate: outcome.result,
		}, nil
	})
	if err != nil {
		// The leader panicked. Try independently.
		m.writeRevalidateOutcome(w, r, m.doRevalidate(w, r, base, key, record, reason, allowSIE))
		return
	}
	if leader {
		// The revalidation is complete and the slot is released. Write the
		// buffered response now, outside the slot.
		m.writeRevalidateOutcome(w, r, outcome)
		return
	}

	tagged, ok := v.(singleflightResult)
	if !ok || tagged.kind != singleflightRevalidate {
		// The awaited call was a different operation. Try independently.
		m.writeRevalidateOutcome(w, r, m.doRevalidate(w, r, base, key, record, reason, allowSIE))
		return
	}
	result := tagged.revalidate
	if !result.replayable {
		m.writeRevalidateOutcome(w, r, m.doRevalidate(w, r, base, key, record, reason, allowSIE))
		return
	}
	switch {
	case result.stale:
		m.serveStaleOnError(w, r, result.record, result.fwdStatus, reason)
	case result.notModified:
		m.serveRevalidated(w, r, result.record, reason)
	default:
		metrics.SafeRegistry(metrics.GetRegistry(r.Context())).
			Counter("cache_requests_total", "result").WithLabelValues("miss").Inc()
		age := CurrentAge(result.record, time.Now())
		m.writeRecord(w, r, result.record, CacheStatus{
			Fwd:       reason,
			FwdStatus: result.fwdStatus,
			Stored:    result.stored,
		}, age)
	}
}

// writeRevalidateOutcome writes a conditional-request result to the client. It
// runs after the singleflight slot is released so waiters are not blocked
// behind the leader's client write.
func (m *cacheMiddleware) writeRevalidateOutcome(w http.ResponseWriter, r *http.Request, outcome revalidateOutcome) {
	if outcome.stale != nil {
		m.serveStaleOnError(w, r, *outcome.stale, outcome.fwdStatus, outcome.reason)
		return
	}
	if outcome.merged != nil {
		m.serveRevalidated(w, r, *outcome.merged, outcome.reason)
		return
	}
	if !outcome.finalize || outcome.recorder == nil {
		return
	}

	metrics.SafeRegistry(metrics.GetRegistry(r.Context())).
		Counter("cache_requests_total", "result").WithLabelValues("miss").Inc()
	m.setCacheStatus(outcome.recorder, CacheStatus{
		Fwd:       outcome.reason,
		FwdStatus: outcome.fwdStatus,
		Stored:    outcome.stored,
	})

	finalCacheControl := m.cacheControl
	if m.respectOrigin &&
		(outcome.recorder.Header().Get(httpx.HeaderCacheControl) != "" || outcome.recorder.Header().Get(httpx.HeaderExpires) != "") {
		finalCacheControl = ""
	}
	outcome.recorder.Finalize(
		outcome.etag,
		finalCacheControl,
		zconfig.OrDefault(m.cfg.ETag, true),
		zconfig.OrDefault(m.cfg.LastModified, true),
		outcome.lastModified,
	)
}

// doRevalidate runs the conditional request and updates storage. It does not
// write a buffered response to the client; the caller does that after any
// singleflight slot is released. Background refreshes discard the outcome.
func (m *cacheMiddleware) doRevalidate(w http.ResponseWriter, r *http.Request, base, key string, record Record, reason string, allowSIE bool) revalidateOutcome {
	req := conditionalRequest(r, record)
	recorder := &cacheResponseRecorder{
		ResponseBuffer:     rwutil.NewResponseBuffer(w, m.cfg.MaxBodySize),
		statusCodeMap:      m.statusCodeMap,
		cacheStatusHeader:  m.cacheStatusHeader,
		legacyStatusHeader: m.legacyStatusHeader,
		storable:           m.responseStorable,
		bufferAll:          true,
		baseHeaders:        cloneHeader(w.Header()),
		suppressBody:       r.Method == http.MethodHead,
	}

	m.next.ServeHTTP(recorder, req)
	if req.Context().Err() != nil {
		// The request was canceled or the background refresh timed out; keep
		// the stored entry and skip the incomplete response.
		return revalidateOutcome{}
	}

	if recorder.hijacked || !recorder.Buffering {
		// The response streamed or was committed before it could be inspected.
		return revalidateOutcome{}
	}

	status := recorder.Status
	if !recorder.HasWritten {
		status = http.StatusOK
	}

	switch {
	case status == http.StatusNotModified:
		result := m.mergeRevalidated(r, base, key, record, recorder)
		// Drop the 304-specific response headers; writeRecord replays the
		// merged stored headers instead.
		recorder.restoreHeaders()
		merged := result.record
		return revalidateOutcome{
			result: result,
			merged: &merged,
			reason: reason,
		}

	case status >= http.StatusInternalServerError:
		if allowSIE {
			recorder.restoreHeaders()
			stale := record
			return revalidateOutcome{
				result: revalidateResult{
					record:     record,
					replayable: true,
					stale:      true,
					fwdStatus:  status,
				},
				stale:     &stale,
				fwdStatus: status,
				reason:    reason,
			}
		}
		// Keep the stale entry; a later request may be allowed to use it.
		return revalidateOutcome{
			recorder:  recorder,
			fwdStatus: status,
			reason:    reason,
			finalize:  true,
		}

	default:
		cacheable := recorder.shouldCache && recorder.Buffering
		var outcome storedResponse
		if cacheable {
			outcome = m.storeBuffered(r, base, recorder, time.Now(), true)
			if !outcome.stored || outcome.key != key {
				m.deleteVariant(r, key)
			}
		} else {
			// The origin says this replacement is not cacheable; drop the stale
			// entry so it cannot be served again.
			m.deleteVariant(r, key)
		}

		result := revalidateResult{}
		if cacheable && outcome.record.StatusCode != 0 {
			result = revalidateResult{
				record:     outcome.record,
				replayable: true,
				fwdStatus:  status,
				stored:     outcome.stored,
			}
		}
		return revalidateOutcome{
			result:       result,
			recorder:     recorder,
			fwdStatus:    status,
			reason:       reason,
			finalize:     true,
			stored:       outcome.stored,
			etag:         outcome.etag,
			lastModified: outcome.lastModified,
		}
	}
}

// mergeRevalidated updates the stored record from a 304 response and persists
// it under the current Vary fields.
func (m *cacheMiddleware) mergeRevalidated(r *http.Request, base, key string, record Record, recorder *cacheResponseRecorder) revalidateResult {
	now := time.Now()
	update := changedHeaders(recorder.Header(), recorder.baseHeaders)
	merged := mergeNotModified(http.Header(record.Headers), update, m.cacheStatusHeader, m.legacyStatusHeader)
	if m.respectOrigin && hasContentEncoding(merged) {
		mergeVaryHeaders(merged, []string{httpx.HeaderAcceptEncoding})
	}

	record.Headers = merged
	record.StoredAt = now
	record.ETag = merged.Get(httpx.HeaderETag)
	record.LastModified = lastModifiedFrom(merged)

	d := ParseCacheControl(merged.Values(httpx.HeaderCacheControl))
	varyFields, varyStar := ParseVary(merged.Values(httpx.HeaderVary))
	vary := UnionFields(m.cfg.Vary)
	if m.respectOrigin {
		vary = UnionFields(m.cfg.Vary, varyFields)
		if hasContentEncoding(merged) {
			vary = UnionFields(vary, []string{httpx.HeaderAcceptEncoding})
		}
	}
	if m.cacheAuthenticated {
		mergeVaryHeaders(merged, identityVaryFields)
	}

	freshness := m.freshnessLifetime(record, d)
	remaining := max(freshness-CurrentAge(record, now), 0)
	ttl := d.StorableTTL(remaining, hasValidators(record), m.cfg.DefaultTTL)
	gen := requestGeneration(r)
	storable := m.directivesStorable(d, merged) && !varyStar && m.generation(base) == gen

	stored := false
	if storable && ttl > 0 {
		newKey := m.variantKey(base, vary, r)
		ctx := context.WithoutCancel(r.Context())
		metaErr := m.storeMeta(ctx, base, vary, newKey, max(ttl, time.Hour))
		varErr := m.store.Set(ctx, newKey, record, ttl)
		if metaErr != nil {
			log.FromContext(r.Context()).Error("Cache meta store set failed", "error", metaErr, "method", r.Method, "path", r.URL.Path)
		}
		if varErr != nil {
			log.FromContext(r.Context()).Error("Cache store set failed", "error", varErr, "method", r.Method, "path", r.URL.Path)
		}
		stored = metaErr == nil && varErr == nil

		// An invalidation may have raced with this write. Remove the entry so
		// the stale refresh cannot be served.
		if stored && m.generation(base) != gen {
			if delErr := m.store.Delete(ctx, newKey); delErr != nil {
				log.FromContext(r.Context()).Error("Cache store delete failed", "error", delErr, "method", r.Method, "path", r.URL.Path)
			}
			stored = false
		}

		if stored && newKey != key {
			m.deleteVariant(r, key)
		}
	} else {
		m.deleteVariant(r, key)
	}

	return revalidateResult{
		record:      record,
		replayable:  true,
		notModified: true,
		stored:      stored,
	}
}

// serveRevalidated serves a record refreshed by a 304 response.
func (m *cacheMiddleware) serveRevalidated(w http.ResponseWriter, r *http.Request, record Record, reason string) {
	headers := http.Header(record.Headers)
	d := ParseCacheControl(headers.Values(httpx.HeaderCacheControl))
	age := CurrentAge(record, time.Now())
	freshness := m.freshnessLifetime(record, d)
	ttl := max(freshness-age, 0)

	metrics.SafeRegistry(metrics.GetRegistry(r.Context())).
		Counter("cache_requests_total", "result").WithLabelValues("revalidated").Inc()
	m.writeRecord(w, r, record, CacheStatus{
		Fwd:       reason,
		FwdStatus: http.StatusNotModified,
		TTL:       &ttl,
	}, age)
}

// serveStaleOnError serves the stored record after the origin failed.
func (m *cacheMiddleware) serveStaleOnError(w http.ResponseWriter, r *http.Request, record Record, fwdStatus int, reason string) {
	headers := http.Header(record.Headers)
	d := ParseCacheControl(headers.Values(httpx.HeaderCacheControl))
	age := CurrentAge(record, time.Now())
	freshness := m.freshnessLifetime(record, d)
	ttl := StaleTTL(age - freshness)

	metrics.SafeRegistry(metrics.GetRegistry(r.Context())).
		Counter("cache_requests_total", "result").WithLabelValues("stale").Inc()
	m.writeRecord(w, r, record, CacheStatus{
		Fwd:       reason,
		FwdStatus: fwdStatus,
		TTL:       &ttl,
		Detail:    httpx.CacheControlStaleIfError,
	}, age)
}

func (m *cacheMiddleware) deleteVariant(r *http.Request, key string) {
	if key == "" {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	if err := m.store.Delete(ctx, key); err != nil {
		log.FromContext(r.Context()).Error("Cache store delete failed", "error", err, "method", r.Method, "path", r.URL.Path)
	}
}
