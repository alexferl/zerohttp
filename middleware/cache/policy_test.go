package cache

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestFreshnessLifetime_InvalidMaxAgeIsStale(t *testing.T) {
	now := time.Now()
	headers := http.Header{
		httpx.HeaderExpires: {now.Add(time.Hour).Format(http.TimeFormat)},
	}
	d := ParseCacheControl([]string{"max-age=invalid"})

	zhtest.AssertTrue(t, d.InvalidMaxAge)
	zhtest.AssertEqual(t, time.Duration(0), d.FreshnessLifetime(headers, time.Minute, now))
}

func TestFreshnessLifetime_ValidSMaxAgeWinsOverInvalidMaxAge(t *testing.T) {
	d := ParseCacheControl([]string{"max-age=invalid, s-maxage=60"})

	zhtest.AssertTrue(t, d.InvalidMaxAge)
	zhtest.AssertEqual(t, time.Minute, d.FreshnessLifetime(nil, time.Hour, time.Now()))
}

func TestParseCacheControl(t *testing.T) {
	d := ParseCacheControl([]string{
		httpx.CacheControlPublic + ", " + httpx.CacheControlMaxAge + `=30, S-MaxAge="60"`,
		httpx.CacheControlStaleWhileRevalidate + "=10, " + httpx.CacheControlStaleIfError + "=20, " +
			httpx.CacheControlMustRevalidate,
		httpx.CacheControlNoStore + ", " + httpx.CacheControlNoCache + ", " + httpx.CacheControlPrivate +
			", " + httpx.CacheControlProxyRevalidate + ", " + httpx.CacheControlImmutable +
			", " + httpx.CacheControlOnlyIfCached,
		httpx.CacheControlMaxAge + "=not-a-number",
	})

	zhtest.AssertTrue(t, d.NoStore)
	zhtest.AssertTrue(t, d.NoCache)
	zhtest.AssertTrue(t, d.Private)
	zhtest.AssertTrue(t, d.MustRevalidate)
	zhtest.AssertTrue(t, d.ProxyRevalidate)
	zhtest.AssertTrue(t, d.Immutable)
	zhtest.AssertTrue(t, d.OnlyIfCached)
	zhtest.AssertNotNil(t, d.MaxAge)
	zhtest.AssertEqual(t, 30*time.Second, *d.MaxAge)
	zhtest.AssertNotNil(t, d.SMaxAge)
	zhtest.AssertEqual(t, 60*time.Second, *d.SMaxAge)
	zhtest.AssertNotNil(t, d.StaleWhileRevalidate)
	zhtest.AssertEqual(t, 10*time.Second, *d.StaleWhileRevalidate)
	zhtest.AssertNotNil(t, d.StaleIfError)
	zhtest.AssertEqual(t, 20*time.Second, *d.StaleIfError)
}

func TestParseCacheControlDefaults(t *testing.T) {
	d := ParseCacheControl(nil)
	zhtest.AssertFalse(t, d.NoStore)
	zhtest.AssertNil(t, d.MaxAge)
	zhtest.AssertNil(t, d.SMaxAge)
	zhtest.AssertNil(t, d.StaleWhileRevalidate)
	zhtest.AssertNil(t, d.StaleIfError)

	d = ParseCacheControl([]string{httpx.CacheControlMaxAge + "=-5"})
	zhtest.AssertNotNil(t, d.MaxAge)
	zhtest.AssertEqual(t, time.Duration(0), *d.MaxAge)

	// A delta-seconds value that would overflow time.Duration is clamped
	// instead of wrapping to a negative lifetime.
	d = ParseCacheControl([]string{httpx.CacheControlMaxAge + "=999999999999999999"})
	zhtest.AssertNotNil(t, d.MaxAge)
	zhtest.AssertTrue(t, *d.MaxAge > 0)
}

func TestParseCacheControlRequestDirectives(t *testing.T) {
	d := ParseCacheControl([]string{httpx.CacheControlMaxStale})
	zhtest.AssertTrue(t, d.MaxStaleAny)
	zhtest.AssertNil(t, d.MaxStale)

	d = ParseCacheControl([]string{httpx.CacheControlMaxStale + "=120"})
	zhtest.AssertFalse(t, d.MaxStaleAny)
	zhtest.AssertNotNil(t, d.MaxStale)
	zhtest.AssertEqual(t, 120*time.Second, *d.MaxStale)

	d = ParseCacheControl([]string{httpx.CacheControlMinFresh + "=30"})
	zhtest.AssertNotNil(t, d.MinFresh)
	zhtest.AssertEqual(t, 30*time.Second, *d.MinFresh)
}

func TestDirectivesFreshnessLifetime(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	defaultTTL := time.Minute

	tests := []struct {
		name       string
		headers    http.Header
		directives Directives
		want       time.Duration
	}{
		{
			name:    "default when nothing is present",
			headers: http.Header{},
			want:    defaultTTL,
		},
		{
			name: "s-maxage wins",
			headers: http.Header{
				httpx.HeaderCacheControl: {
					httpx.CacheControlPublic + ", " + httpx.CacheControlMaxAge + "=10, " +
						httpx.CacheControlSMaxAge + "=30",
				},
			},
			want: 30 * time.Second,
		},
		{
			name: "max-age",
			headers: http.Header{
				httpx.HeaderCacheControl: {httpx.CacheControlPublic + ", " + httpx.CacheControlMaxAge + "=15"},
			},
			want: 15 * time.Second,
		},
		{
			name:       "no-cache forces revalidation",
			directives: Directives{NoCache: true},
			want:       0,
		},
		{
			name: "expires relative to date",
			headers: http.Header{
				httpx.HeaderDate:    {now.Format(http.TimeFormat)},
				httpx.HeaderExpires: {now.Add(45 * time.Second).Format(http.TimeFormat)},
			},
			want: 45 * time.Second,
		},
		{
			name: "expired expires",
			headers: http.Header{
				httpx.HeaderDate:    {now.Format(http.TimeFormat)},
				httpx.HeaderExpires: {now.Add(-45 * time.Second).Format(http.TimeFormat)},
			},
			want: 0,
		},
		{
			name:    "invalid expires means expired",
			headers: http.Header{httpx.HeaderExpires: {"not a date"}},
			want:    0,
		},
		{
			name: "expires without date uses storedAt",
			headers: http.Header{
				httpx.HeaderExpires: {now.Add(45 * time.Second).Format(http.TimeFormat)},
			},
			want: 45 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := tt.directives
			if len(tt.headers) > 0 {
				d = ParseCacheControl(tt.headers.Values(httpx.HeaderCacheControl))
			}
			zhtest.AssertEqual(t, tt.want, d.FreshnessLifetime(tt.headers, defaultTTL, now))
		})
	}
}

func TestDirectivesStorableTTL(t *testing.T) {
	second := time.Second
	ttl := func(d Directives, fresh time.Duration, validators bool) time.Duration {
		return d.StorableTTL(fresh, validators, time.Minute)
	}

	zhtest.AssertEqual(t, 60*second, ttl(Directives{}, time.Minute, false))
	zhtest.AssertEqual(t, time.Duration(0), ttl(Directives{}, 0, false))
	zhtest.AssertEqual(t, 60*second, ttl(Directives{}, 0, true))

	swr := 30 * second
	zhtest.AssertEqual(t, 90*second, ttl(Directives{StaleWhileRevalidate: &swr}, time.Minute, false))

	sie := 45 * second
	zhtest.AssertEqual(t, 105*second, ttl(Directives{StaleIfError: &sie}, time.Minute, false))

	// Both stale windows run from the same instant; keep the larger.
	zhtest.AssertEqual(t, 105*second, ttl(Directives{
		StaleWhileRevalidate: &swr,
		StaleIfError:         &sie,
	}, time.Minute, false))

	// must-revalidate forbids serving stale.
	zhtest.AssertEqual(t, 60*second, ttl(Directives{
		MustRevalidate:       true,
		StaleWhileRevalidate: &swr,
		StaleIfError:         &sie,
	}, time.Minute, false))
}

func TestParseVary(t *testing.T) {
	fields, star := ParseVary([]string{
		httpx.HeaderAcceptLanguage + ", " + strings.ToLower(httpx.HeaderAcceptEncoding),
		httpx.HeaderAcceptLanguage,
	})
	zhtest.AssertFalse(t, star)
	zhtest.AssertEqual(t, []string{httpx.HeaderAcceptLanguage, httpx.HeaderAcceptEncoding}, fields)

	_, star = ParseVary([]string{httpx.HeaderAcceptLanguage + ", *"})
	zhtest.AssertTrue(t, star)
}

func TestUnionFields(t *testing.T) {
	zhtest.AssertEqual(t,
		[]string{httpx.HeaderAcceptEncoding, httpx.HeaderAcceptLanguage},
		UnionFields([]string{httpx.HeaderAcceptEncoding}, []string{strings.ToLower(httpx.HeaderAcceptLanguage)}))
}

func TestCurrentAge(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	record := Record{
		StoredAt: now.Add(-5 * time.Second),
		Headers: map[string][]string{
			httpx.HeaderDate: {now.Add(-10 * time.Second).Format(http.TimeFormat)},
		},
	}
	zhtest.AssertEqual(t, 10*time.Second, CurrentAge(record, now))

	record.Headers[httpx.HeaderAge] = []string{"30"}
	zhtest.AssertEqual(t, 35*time.Second, CurrentAge(record, now))

	zhtest.AssertEqual(t, time.Duration(0), CurrentAge(Record{}, now))
}
