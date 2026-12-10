package cache

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/alexferl/zerohttp/httpx"
)

const (
	// cacheKeyFormat is the storage layout identifier. Bump it when the key or
	// record layout changes so old entries cannot be read as new records.
	cacheKeyFormat = "zhc:1:"

	metaSuffix    = "|meta"
	variantSuffix = "|vary="

	// metaVaryHeader is an internal field stored in the Vary metadata record.
	metaVaryHeader = "X-Zerohttp-Cache-Vary"

	// metaVariantsHeader stores the variant keys belonging to the base key so
	// invalidation can delete every representation, not just the metadata.
	metaVariantsHeader = "X-Zerohttp-Cache-Variants"
)

// baseCacheKey returns the URL-level key shared by all Vary variants.
//
// Components are escaped so the "|" separators, and therefore the meta and
// variant suffixes, cannot be forged by a crafted host, path, or query.
func baseCacheKey(r *http.Request) string {
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}
	var b strings.Builder
	b.Grow(len(cacheKeyFormat) + len(r.Host) + len(r.URL.Path) + len(r.URL.RawQuery) + 16)
	b.WriteString(cacheKeyFormat)
	b.WriteString(escapeKeyPart(r.Host))
	b.WriteByte('|')
	b.WriteString(method)
	b.WriteByte('|')
	b.WriteString(escapeKeyPart(r.URL.EscapedPath()))
	b.WriteByte('|')
	b.WriteString(escapeKeyPart(r.URL.RawQuery))
	return b.String()
}

// escapeKeyPart percent-escapes the key separators. The transformation is
// injective, so two distinct components never produce the same key.
func escapeKeyPart(s string) string {
	if !strings.ContainsAny(s, "|%") {
		return s
	}
	s = strings.ReplaceAll(s, "%", "%25")
	return strings.ReplaceAll(s, "|", "%7C")
}

// getBaseCacheKey returns the URL-level key used by GET and HEAD requests. It
// is used to invalidate a URL after an unsafe method.
func getBaseCacheKey(r *http.Request) string {
	clone := *r
	clone.Method = http.MethodGet
	return baseCacheKey(&clone)
}

func metaCacheKey(base string) string {
	return base + metaSuffix
}

// variantCacheKey returns the key for a specific set of Vary header values. The
// field names and values are length-prefixed so a value containing a separator
// cannot collide with another variant.
func variantCacheKey(base string, vary []string, r *http.Request) string {
	return base + variantSuffix + varyHash(vary, r)
}

func varyHash(vary []string, r *http.Request) string {
	h := sha256.New()
	var size [8]byte

	writeString := func(v string) {
		binary.BigEndian.PutUint64(size[:], uint64(len(v)))
		_, _ = h.Write(size[:])
		_, _ = h.Write([]byte(v))
	}

	for _, field := range vary {
		writeString(field)

		// Hash every value of repeated fields; Header.Get would only see the
		// first one and collide different representations.
		values := r.Header.Values(field)
		binary.BigEndian.PutUint64(size[:], uint64(len(values)))
		_, _ = h.Write(size[:])
		for _, value := range values {
			writeString(value)
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// identityVaryFields are the request headers that identify a user when
// authenticated caching is enabled. Responses vary on them so downstream
// caches keep identities apart, and their values are hashed into variant keys.
var identityVaryFields = []string{httpx.HeaderAuthorization, httpx.HeaderCookie}

// identityCacheSuffix partitions the cache by the request credentials. It is
// only used when authenticated caching is enabled. Values are hashed so
// credentials never appear in storage keys.
func identityCacheSuffix(r *http.Request) string {
	h := sha256.New()
	var size [8]byte

	writeString := func(v string) {
		binary.BigEndian.PutUint64(size[:], uint64(len(v)))
		_, _ = h.Write(size[:])
		_, _ = h.Write([]byte(v))
	}

	for _, field := range identityVaryFields {
		writeString(field)
		values := r.Header.Values(field)
		binary.BigEndian.PutUint64(size[:], uint64(len(values)))
		_, _ = h.Write(size[:])
		for _, value := range values {
			writeString(value)
		}
	}

	return "|id=" + hex.EncodeToString(h.Sum(nil)[:16])
}

// variantKey returns the storage key for the request's Vary values. When
// authenticated caching is enabled the key also includes a hash of the
// request credentials, so responses are never shared across identities.
func (m *cacheMiddleware) variantKey(base string, vary []string, r *http.Request) string {
	key := variantCacheKey(base, vary, r)
	if m.cacheAuthenticated {
		key += identityCacheSuffix(r)
	}
	return key
}

// newMetaRecord stores the Vary fields used to build variant keys and, when
// provided, the variant keys themselves so invalidation can delete them all.
func newMetaRecord(vary []string, variants ...string) Record {
	headers := map[string][]string{
		http.CanonicalHeaderKey(metaVaryHeader): {strings.Join(vary, ", ")},
	}
	if len(variants) > 0 {
		if encoded, err := json.Marshal(variants); err == nil {
			headers[http.CanonicalHeaderKey(metaVariantsHeader)] = []string{string(encoded)}
		}
	}
	return Record{
		Headers:  headers,
		StoredAt: time.Now(),
	}
}

// metaVariants returns the variant keys recorded in a metadata record.
func metaVariants(record Record) []string {
	var keys []string
	for _, value := range http.Header(record.Headers).Values(metaVariantsHeader) {
		var list []string
		if err := json.Unmarshal([]byte(value), &list); err == nil {
			keys = append(keys, list...)
		}
	}
	return keys
}

// metaVary returns the Vary fields from a metadata record.
func metaVary(record Record) ([]string, bool) {
	values := http.Header(record.Headers).Values(metaVaryHeader)
	if len(values) == 0 {
		return nil, false
	}
	fields, star := ParseVary(values)
	if star {
		return nil, false
	}
	return fields, true
}
