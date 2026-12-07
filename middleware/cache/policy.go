package cache

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alexferl/zerohttp/httpx"
)

// Directives is the subset of Cache-Control directives understood by the
// cache helpers. Pointer fields distinguish "not present" from an explicit
// zero value.
type Directives struct {
	NoStore              bool
	NoCache              bool
	Private              bool
	MustRevalidate       bool
	ProxyRevalidate      bool
	Immutable            bool
	OnlyIfCached         bool
	MaxAge               *time.Duration
	SMaxAge              *time.Duration
	StaleWhileRevalidate *time.Duration
	StaleIfError         *time.Duration
}

// ParseCacheControl parses Cache-Control header values. Unknown directives are
// ignored, and invalid or negative delta-seconds are treated as absent.
func ParseCacheControl(values []string) Directives {
	var d Directives
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			name, arg, _ := strings.Cut(part, "=")
			name = strings.ToLower(strings.TrimSpace(name))
			arg = strings.Trim(strings.TrimSpace(arg), `"`)

			switch name {
			case httpx.CacheControlNoStore:
				d.NoStore = true
			case httpx.CacheControlNoCache:
				d.NoCache = true
			case httpx.CacheControlPrivate:
				d.Private = true
			case httpx.CacheControlMustRevalidate:
				d.MustRevalidate = true
			case httpx.CacheControlProxyRevalidate:
				d.ProxyRevalidate = true
			case httpx.CacheControlImmutable:
				d.Immutable = true
			case httpx.CacheControlOnlyIfCached:
				d.OnlyIfCached = true
			case httpx.CacheControlMaxAge:
				if seconds, ok := parseSeconds(arg); ok {
					d.MaxAge = &seconds
				}
			case httpx.CacheControlSMaxAge:
				if seconds, ok := parseSeconds(arg); ok {
					d.SMaxAge = &seconds
				}
			case httpx.CacheControlStaleWhileRevalidate:
				if seconds, ok := parseSeconds(arg); ok {
					d.StaleWhileRevalidate = &seconds
				}
			case httpx.CacheControlStaleIfError:
				if seconds, ok := parseSeconds(arg); ok {
					d.StaleIfError = &seconds
				}
			}
		}
	}
	return d
}

func parseSeconds(value string) (time.Duration, bool) {
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(max(seconds, 0)) * time.Second, true
}

// FreshnessLifetime returns how long a stored response stays fresh.
//
// Precedence follows RFC 9111 §4.2.1 for a shared cache: s-maxage, max-age,
// Expires relative to Date, and finally defaultTTL (heuristic freshness).
// no-cache forces revalidation before every use, so its lifetime is zero.
func (d Directives) FreshnessLifetime(headers http.Header, defaultTTL time.Duration, storedAt time.Time) time.Duration {
	if d.NoCache {
		return 0
	}
	if d.SMaxAge != nil {
		return *d.SMaxAge
	}
	if d.MaxAge != nil {
		return *d.MaxAge
	}
	if expires := headers.Get(httpx.HeaderExpires); expires != "" {
		expiresAt, err := http.ParseTime(expires)
		if err != nil {
			// An invalid Expires value means "already expired".
			return 0
		}
		date := storedAt
		if dateAt, err := http.ParseTime(headers.Get(httpx.HeaderDate)); err == nil {
			date = dateAt
		}
		if expiresAt.After(date) {
			return expiresAt.Sub(date)
		}
		return 0
	}
	return defaultTTL
}

// StorableTTL returns how long the entry must be kept to serve it fresh and,
// when the directives allow, stale. A zero return means the response is not
// worth storing. Responses that are never fresh but have validators are kept
// for revalidation.
func (d Directives) StorableTTL(fresh time.Duration, hasValidators bool, defaultTTL time.Duration) time.Duration {
	stale := time.Duration(0)
	if !d.MustRevalidate && !d.ProxyRevalidate && !d.NoCache {
		if d.StaleWhileRevalidate != nil {
			stale = max(stale, *d.StaleWhileRevalidate)
		}
		if d.StaleIfError != nil {
			stale = max(stale, *d.StaleIfError)
		}
	}

	ttl := fresh + stale
	if ttl <= 0 && hasValidators {
		// Keep entries that can be revalidated even when they are never fresh.
		ttl = max(defaultTTL, time.Second)
	}
	return ttl
}

// ParseVary returns the canonical header names listed in Vary. The second
// return value reports Vary: *.
func ParseVary(values []string) (fields []string, star bool) {
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			field := strings.TrimSpace(part)
			if field == "" {
				continue
			}
			if field == "*" {
				return nil, true
			}
			field = http.CanonicalHeaderKey(field)
			if !slices.Contains(fields, field) {
				fields = append(fields, field)
			}
		}
	}
	return fields, false
}

// UnionFields merges header name lists, preserving order and removing
// duplicates. Names are canonicalized.
func UnionFields(lists ...[]string) []string {
	var out []string
	for _, list := range lists {
		for _, field := range list {
			field = http.CanonicalHeaderKey(field)
			if field == "" {
				continue
			}
			if !slices.Contains(out, field) {
				out = append(out, field)
			}
		}
	}
	return out
}

// CurrentAge computes the response's current age per RFC 9111 §4.2.3,
// combining the origin's Age and Date headers with time spent in the cache.
func CurrentAge(record Record, now time.Time) time.Duration {
	if record.StoredAt.IsZero() {
		return 0
	}
	headers := http.Header(record.Headers)

	initial := time.Duration(0)
	if date, err := http.ParseTime(headers.Get(httpx.HeaderDate)); err == nil {
		initial = max(initial, record.StoredAt.Sub(date))
	}
	if seconds, err := strconv.ParseInt(strings.TrimSpace(headers.Get(httpx.HeaderAge)), 10, 64); err == nil {
		initial = max(initial, time.Duration(seconds)*time.Second)
	}
	initial += max(now.Sub(record.StoredAt), 0)
	return max(initial, 0)
}
