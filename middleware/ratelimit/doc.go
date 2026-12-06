// Package ratelimit provides rate limiting middleware.
//
// Supports token bucket and sliding window algorithms with configurable
// key extractors for per-client, per-user, or custom rate limiting.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/ratelimit"
//
//	// Per-IP rate limiting (default)
//	app.Use(ratelimit.New(ratelimit.Config{
//	    Rate:   100,             // 100 requests
//	    Window: time.Minute,     // per minute
//	}))
//
// # Key Extractors
//
// Rate limit by different criteria:
//
//	// By API key header
//	app.Use(ratelimit.New(ratelimit.Config{
//	    KeyExtractor: ratelimit.HeaderKeyExtractor("X-API-Key"),
//	}))
//
//	// By JWT subject (user), fallback to IP
//	app.Use(ratelimit.New(ratelimit.Config{
//	    KeyExtractor: ratelimit.CompositeKeyExtractor(
//	        ratelimit.JWTSubjectKeyExtractor(),
//	        ratelimit.IPKeyExtractor(),
//	    ),
//	}))
//
//	// By context value (e.g., user ID from auth middleware)
//	app.Use(ratelimit.New(ratelimit.Config{
//	    KeyExtractor: ratelimit.ContextKeyExtractor("user_id"),
//	}))
//
// IPKeyExtractor uses r.RemoteAddr and ignores forwarding headers, because
// clients can forge them and bypass the limit. Behind a trusted proxy, add
// the realip middleware before ratelimit so r.RemoteAddr holds the real
// client IP:
//
//	app.Use(realip.New(realip.Config{
//	    TrustedProxies: []string{"10.0.0.0/8"},
//	}))
//	app.Use(ratelimit.New())
//
// # Custom Store
//
// Use Redis for distributed rate limiting:
//
//	app.Use(ratelimit.New(ratelimit.Config{
//	    Store: myRedisRateLimitStore,
//	}))
//
// # Headers
//
// Standard RateLimit-* headers are sent by default:
//
//	RateLimit-Limit: 100
//	RateLimit-Remaining: 95
//	RateLimit-Reset: 45
//	RateLimit-Policy: "default";q=100;w=60
//
// Select a different style with HeaderStyle:
//
//	// Legacy X-RateLimit-* headers
//	ratelimit.New(ratelimit.Config{HeaderStyle: ratelimit.HeaderStyleLegacy})
//
//	// Both header sets
//	ratelimit.New(ratelimit.Config{HeaderStyle: ratelimit.HeaderStyleBoth})
//
// RateLimit-Reset is the number of seconds until the quota resets, while the
// legacy X-RateLimit-Reset is a Unix timestamp.
package ratelimit
