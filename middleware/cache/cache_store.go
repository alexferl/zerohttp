package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	zconfig "github.com/alexferl/zerohttp/internal/config"
	"github.com/alexferl/zerohttp/log"
)

// storedResponse describes a buffered response that was prepared for storage.
type storedResponse struct {
	record       Record
	stored       bool
	key          string
	vary         []string
	etag         string
	lastModified time.Time
}

// storeBuffered builds a cache record from a buffered response and persists it
// when the response's directives allow it. The recorder's live header map is
// updated with the Vary fields and fallback Cache-Control that must also be
// sent to the client.
func (m *cacheMiddleware) storeBuffered(r *http.Request, base string, recorder *cacheResponseRecorder, now time.Time) storedResponse {
	headers := http.Header(recorder.headers)
	responseVary, varyStar := ParseVary(headers.Values(httpx.HeaderVary))
	if varyStar {
		return storedResponse{}
	}

	vary := UnionFields(m.cfg.Vary)
	if m.respectOrigin {
		vary = UnionFields(m.cfg.Vary, responseVary)
		if hasContentEncoding(headers) {
			// Encoded bodies must never be served to clients that did not
			// negotiate the coding, even when the origin forgot Vary.
			vary = UnionFields(vary, []string{httpx.HeaderAcceptEncoding})
			mergeVaryHeaders(headers, []string{httpx.HeaderAcceptEncoding})
			mergeVaryHeaders(recorder.Header(), []string{httpx.HeaderAcceptEncoding})
		}
	}
	headerVary := vary
	if m.cacheAuthenticated {
		headerVary = UnionFields(headerVary, identityVaryFields)
	}
	mergeVaryHeaders(headers, headerVary)
	mergeVaryHeaders(recorder.Header(), headerVary)

	if m.respectOrigin &&
		headers.Get(httpx.HeaderCacheControl) == "" && headers.Get(httpx.HeaderExpires) == "" {
		headers.Set(httpx.HeaderCacheControl, m.cacheControl)
		recorder.Header().Set(httpx.HeaderCacheControl, m.cacheControl)
	}

	eTag := headers.Get(httpx.HeaderETag)
	if eTag == "" && zconfig.OrDefault(m.cfg.ETag, true) {
		hash := sha256.Sum256(recorder.Buf.Bytes())
		eTag = fmt.Sprintf(`"%s"`, hex.EncodeToString(hash[:]))
		headers.Set(httpx.HeaderETag, eTag)
	}

	lastModified := lastModifiedFrom(headers)
	if lastModified.IsZero() && zconfig.OrDefault(m.cfg.LastModified, true) {
		lastModified = now.UTC().Truncate(time.Second)
		headers.Set(httpx.HeaderLastModified, lastModified.Format(http.TimeFormat))
	}

	record := Record{
		StatusCode:   recorder.Status,
		Headers:      recorder.headers,
		Body:         slices.Clone(recorder.Buf.Bytes()),
		ETag:         eTag,
		LastModified: lastModified,
		StoredAt:     now,
		VaryHeaders:  extractVaryHeaders(r, vary),
	}

	d := ParseCacheControl(headers.Values(httpx.HeaderCacheControl))
	fresh := m.cfg.DefaultTTL
	if m.respectOrigin {
		fresh = d.FreshnessLifetime(headers, m.cfg.DefaultTTL, now)
	}
	ttl := m.cfg.DefaultTTL
	if m.staleTTL > 0 {
		ttl += m.staleTTL
	}
	if m.respectOrigin {
		ttl = d.StorableTTL(fresh, hasValidators(record), m.cfg.DefaultTTL)
	}

	variantKey := m.variantKey(base, vary, r)
	stored := false
	if ttl > 0 {
		ctx := context.WithoutCancel(r.Context())
		metaErr := m.store.Set(ctx, metaCacheKey(base), newMetaRecord(vary), max(ttl, time.Hour))
		varErr := m.store.Set(ctx, variantKey, record, ttl)
		if metaErr != nil {
			log.GetGlobalLogger().Error("Cache meta store set failed", log.E(metaErr), log.F("method", r.Method), log.F("path", r.URL.Path))
		}
		if varErr != nil {
			log.GetGlobalLogger().Error("Cache store set failed", log.E(varErr), log.F("method", r.Method), log.F("path", r.URL.Path))
		}
		stored = metaErr == nil && varErr == nil
	}

	return storedResponse{
		record:       record,
		stored:       stored,
		key:          variantKey,
		vary:         vary,
		etag:         eTag,
		lastModified: lastModified,
	}
}
