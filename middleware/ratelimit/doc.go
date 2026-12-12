// Package ratelimit provides rate limiting middleware.
//
// Supports token bucket, fixed window, and sliding window algorithms with
// configurable key extractors for per-client, per-user, or custom rate
// limiting.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/ratelimit"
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
// # Limits and keys
//
// Rate and Window must be positive; New panics otherwise. The default
// in-memory store keeps at most MaxKeys entries and evicts the least recently
// used one. MaxKeys of 0 means unlimited, and negative values are rejected.
//
// Keys longer than 256 bytes are replaced with their SHA-256 digest before
// they reach the store, so attacker-controlled headers cannot grow store
// memory without bound. Metric labels are hashed and capped at 1000 distinct
// values; remaining keys share the "other" label. Raw client keys are never
// used as metric labels.
//
// # Store errors
//
// Store.CheckAndRecord returns an error when the backend cannot evaluate a
// request. By default the middleware fails closed with 503 Service Unavailable,
// which is distinguishable from a 429 rate limit denial. Set FailOpen to allow
// the request when the store is unavailable.
//
// # Custom Store
//
// Use Redis for distributed rate limiting:
//
//	app.Use(ratelimit.New(ratelimit.Config{
//	    Store: myRedisRateLimitStore,
//	}))
//
// Custom stores receive a [CheckRequest] with the request key, current time,
// and the Limit (rate, window, and algorithm) configured on the middleware.
// They return a [CheckResult] with whether the request is allowed, the
// remaining quota, and the reset time, plus an error when the decision cannot
// be made.
//
// # Store Lifecycle
//
// The middleware never calls Close. The caller that created the store owns it
// and calls Close once, after in-flight requests. The in-memory store created
// internally by New needs no close.
//
// # Headers
//
// Standard headers from the current IETF rate limit draft are sent by default:
//
//	RateLimit-Policy: "default";q=100;w=60
//	RateLimit: "default";a=95;w=60
//
// q is the policy quota, a is the quota available when the response was
// generated, and w is the window in seconds. The pre--07 fields
// RateLimit-Limit, RateLimit-Remaining, and RateLimit-Reset are not emitted.
//
// Select a different style with HeaderStyle:
//
//	// Legacy X-RateLimit-* headers
//	ratelimit.New(ratelimit.Config{HeaderStyle: ratelimit.HeaderStyleLegacy})
//
//	// Both header sets
//	ratelimit.New(ratelimit.Config{HeaderStyle: ratelimit.HeaderStyleBoth})
//
// The legacy X-RateLimit-Reset is a Unix timestamp. Denials include
// Retry-After rounded up to at least one second. Rate limit headers are
// skipped when the client explicitly accepts text/event-stream, so they do
// not interfere with streaming responses.
package ratelimit
