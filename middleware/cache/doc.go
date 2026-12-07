// Package cache provides HTTP caching middleware with ETag and conditional request support.
//
// The cache middleware automatically generates ETags, handles conditional requests
// (If-None-Match, If-Modified-Since), and manages Cache-Control headers. It also
// supports stale-while-revalidate and coalesces concurrent misses.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/cache"
//
//	// Use defaults (in-memory store)
//	app.Use(cache.New())
//
//	// Custom configuration
//	app.Use(cache.New(cache.Config{
//	    MaxEntries: new(10000),
//	    DefaultTTL: 5 * time.Minute,
//	    StatusCodes: []int{200, 201, 404},
//	}))
//
// # Headers
//
// Standard RFC 9211 Cache-Status headers are sent by default:
//
//	Cache-Status: zerohttp; fwd=miss; fwd-status=200; stored
//	Cache-Status: zerohttp; hit; ttl=59
//
// Select a different style with HeaderStyle:
//
//	// Legacy X-Cache: HIT/MISS/STALE
//	cache.New(cache.Config{HeaderStyle: cache.HeaderStyleLegacy})
//
//	// Both header sets
//	cache.New(cache.Config{HeaderStyle: cache.HeaderStyleBoth})
//
// CacheStatusHeader overrides the primary header name (the standard header,
// or the legacy header in legacy mode); in both mode the legacy header is
// always X-Cache. CacheName overrides the cache identifier used in standard
// output.
//
// # Stale-While-Revalidate
//
// Set StaleTTL to keep serving a cached response after DefaultTTL while it is
// refreshed in the background:
//
//	app.Use(cache.New(cache.Config{
//	    DefaultTTL: time.Minute,
//	    StaleTTL:   5 * time.Minute,
//	}))
//
// Stale responses carry an RFC 9211 Cache-Status entry such as
// "zerohttp; hit; ttl=-1; detail=stale-while-revalidate", and the
// Cache-Control header advertises stale-while-revalidate. Only one background
// refresh runs per key.
//
// # Singleflight
//
// Concurrent misses for the same key are coalesced so only one request reaches
// the origin; the rest replay the fetched response. It is enabled by default
// and can be disabled with Singleflight: new(false).
//
// Non-cacheable responses are never shared: requests waiting on the origin
// execute the handler themselves. Coalescing uses the same key as the cache,
// so configure Vary for responses that depend on request headers.
//
// # Custom Store
//
// Implement the Store interface for Redis or other backends:
//
//	app.Use(cache.New(cache.Config{
//	    Store: myRedisStore,
//	}))
//
// # Storage Adapter
//
// Use [NewStorageAdapter] to wrap a [storage.Storage] implementation:
//
//	import (
//	    "github.com/alexferl/zerohttp/middleware/cache"
//	    "github.com/alexferl/zerohttp/storage"
//	)
//
//	myStore := redis.New("localhost:6379") // implements storage.Storage
//	app.Use(cache.New(cache.Config{
//	    Store: cache.NewStorageAdapter(myStore),
//	}))
package cache
