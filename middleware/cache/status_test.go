package cache

import (
	"testing"
	"time"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/zhtest"
)

func TestStaleTTL(t *testing.T) {
	zhtest.AssertEqual(t, -time.Second, StaleTTL(0))
	zhtest.AssertEqual(t, -time.Second, StaleTTL(500*time.Millisecond))
	zhtest.AssertEqual(t, -5*time.Second, StaleTTL(5*time.Second))
	zhtest.AssertEqual(t, -90*time.Second, StaleTTL(90*time.Second))
}

func TestLegacyCacheStatus(t *testing.T) {
	ttl := func(d time.Duration) *time.Duration { return &d }

	tests := []struct {
		name   string
		status CacheStatus
		want   string
	}{
		{"miss", CacheStatus{Fwd: "miss", FwdStatus: 200, Stored: true}, httpx.XCacheMiss},
		{"fresh hit", CacheStatus{Hit: true, TTL: ttl(time.Minute)}, httpx.XCacheHit},
		{"hit without ttl", CacheStatus{Hit: true}, httpx.XCacheHit},
		{"stale hit", CacheStatus{Hit: true, TTL: ttl(-time.Second)}, httpx.XCacheStale},
		{"revalidated", CacheStatus{Fwd: "stale", FwdStatus: 304, TTL: ttl(time.Minute)}, httpx.XCacheHit},
		{"replaced", CacheStatus{Fwd: "stale", FwdStatus: 200, Stored: true}, httpx.XCacheMiss},
		{"request refresh", CacheStatus{Fwd: "request", FwdStatus: 200, Stored: true}, httpx.XCacheMiss},
		{"stale if error", CacheStatus{Fwd: "stale", FwdStatus: 500, TTL: ttl(-time.Second), Detail: httpx.CacheControlStaleIfError}, httpx.XCacheStale},
		{"bypass", CacheStatus{Fwd: "bypass"}, ""},
		{"method", CacheStatus{Fwd: "method"}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, legacyCacheStatus(tt.status))
		})
	}
}

func TestCacheStatusString(t *testing.T) {
	ttl := func(d time.Duration) *time.Duration { return &d }

	tests := []struct {
		name   string
		status CacheStatus
		want   string
	}{
		{
			name:   "miss stored",
			status: CacheStatus{Fwd: "miss", FwdStatus: 200, Stored: true},
			want:   "zerohttp; fwd=miss; fwd-status=200; stored",
		},
		{
			name:   "fresh hit",
			status: CacheStatus{Hit: true, TTL: ttl(59 * time.Second)},
			want:   "zerohttp; hit; ttl=59",
		},
		{
			name:   "stale hit",
			status: CacheStatus{Hit: true, TTL: ttl(-time.Second), Detail: httpx.CacheControlStaleWhileRevalidate},
			want:   "zerohttp; hit; ttl=-1; detail=stale-while-revalidate",
		},
		{
			name:   "bypass",
			status: CacheStatus{Fwd: "bypass"},
			want:   "zerohttp; fwd=bypass",
		},
		{
			name:   "method",
			status: CacheStatus{Fwd: "method"},
			want:   "zerohttp; fwd=method",
		},
		{
			name:   "custom name",
			status: CacheStatus{Name: "edge-cache", Hit: true, TTL: ttl(time.Minute)},
			want:   "edge-cache; hit; ttl=60",
		},
		{
			name:   "invalid name falls back",
			status: CacheStatus{Name: "not a token", Fwd: "bypass"},
			want:   "zerohttp; fwd=bypass",
		},
		{
			name:   "detail is quoted when not a token",
			status: CacheStatus{Fwd: "bypass", Detail: "not a token"},
			want:   `zerohttp; fwd=bypass; detail="not a token"`,
		},
		{
			name:   "sub-second ttl truncates",
			status: CacheStatus{Hit: true, TTL: ttl(1500 * time.Millisecond)},
			want:   "zerohttp; hit; ttl=1",
		},
		{
			name:   "negative sub-second ttl stays negative",
			status: CacheStatus{Hit: true, TTL: ttl(-500 * time.Millisecond)},
			want:   "zerohttp; hit; ttl=-1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, tt.status.String())
		})
	}
}
