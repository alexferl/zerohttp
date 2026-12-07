package cache

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

const (
	// cacheKeyFormat is the storage layout identifier. Bump it when the key or
	// record layout changes so old entries cannot be read as new records.
	cacheKeyFormat = "zhc:1:"

	metaSuffix    = "|meta"
	variantSuffix = "|vary="

	// metaVaryHeader is an internal field stored in the Vary metadata record.
	metaVaryHeader = "X-Zerohttp-Cache-Vary"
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
	b.WriteString(escapeKeyPart(r.URL.Path))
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
	for _, field := range vary {
		value := r.Header.Get(field)

		binary.BigEndian.PutUint64(size[:], uint64(len(field)))
		_, _ = h.Write(size[:])
		_, _ = h.Write([]byte(field))

		binary.BigEndian.PutUint64(size[:], uint64(len(value)))
		_, _ = h.Write(size[:])
		_, _ = h.Write([]byte(value))
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// newMetaRecord stores the Vary fields used to build variant keys.
func newMetaRecord(vary []string) Record {
	return Record{
		Headers: map[string][]string{
			http.CanonicalHeaderKey(metaVaryHeader): {strings.Join(vary, ", ")},
		},
		StoredAt: time.Now(),
	}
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
