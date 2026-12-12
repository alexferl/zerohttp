package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/log"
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

// storeBuffered builds a cache record from a buffered response and, when
// persist is true, stores it if the response's directives allow it. HEAD
// responses use persist=false so their validators can be computed without
// storing a record whose body may have been suppressed. The recorder's live
// header map is updated with the Vary fields and fallback Cache-Control that
// must also be sent to the client.
func (m *cacheMiddleware) storeBuffered(r *http.Request, base string, recorder *cacheResponseRecorder, now time.Time, persist bool) storedResponse {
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
	gen := requestGeneration(r)
	stored := false
	if persist && ttl > 0 && m.generation(base) == gen {
		ctx := context.WithoutCancel(r.Context())
		metaErr := m.storeMeta(ctx, base, vary, variantKey, max(ttl, time.Hour))
		varErr := m.store.Set(ctx, variantKey, record, ttl)
		if metaErr != nil {
			log.FromContext(r.Context()).Error("Cache meta store set failed", "error", metaErr, "method", r.Method, "path", r.URL.Path)
		}
		if varErr != nil {
			log.FromContext(r.Context()).Error("Cache store set failed", "error", varErr, "method", r.Method, "path", r.URL.Path)
		}
		stored = metaErr == nil && varErr == nil

		// An invalidation may have raced with this store. Remove the entry so
		// content prepared before the invalidation cannot be served.
		if stored && m.generation(base) != gen {
			if delErr := m.store.Delete(ctx, variantKey); delErr != nil {
				log.FromContext(r.Context()).Error("Cache store delete failed", "error", delErr, "method", r.Method, "path", r.URL.Path)
			}
			stored = false
		}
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

// storeMeta records the Vary fields and variant keys for base. Tracking the
// variant keys lets invalidation delete every representation instead of only
// the metadata record.
func (m *cacheMiddleware) storeMeta(ctx context.Context, base string, vary []string, variantKey string, ttl time.Duration) error {
	m.metaMu.Lock()
	defer m.metaMu.Unlock()

	metaKey := metaCacheKey(base)
	var variants []string
	meta, found, err := m.store.Get(ctx, metaKey)
	if err != nil {
		return err
	}
	if found {
		variants = metaVariants(meta)
	}
	if !slices.Contains(variants, variantKey) {
		variants = append(variants, variantKey)
	}
	return m.store.Set(ctx, metaKey, newMetaRecord(vary, variants...), ttl)
}
