// Package middleware provides HTTP middleware for zerohttp.
//
// Each middleware is in its own subpackage. Import the specific middleware you need:
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/cors"
//	import "go.zerohttp.dev/zerohttp/v2/middleware/basicauth"
//
// Middleware can be applied at application, group, or route level:
//
//	// Application-level (all routes)
//	app.Use(cors.New(cors.DefaultConfig()))
//	app.Use(requestid.New())
//
//	// Route group
//	app.Group(func(api zh.Router) {
//	    api.Use(basicauth.New(basicauth.Config{
//	        Credentials: map[string]string{"admin": "secret"},
//	    }))
//	    api.GET("/admin", adminHandler)
//	})
//
//	// Route-specific
//	app.GET("/admin", adminHandler,
//	    basicauth.New(basicauth.Config{...}),
//	)
//
// # Available Middleware
//
// All middleware are in subpackages under middleware/:
//
// Authentication:
//   - [go.zerohttp.dev/zerohttp/v2/middleware/apikeyauth] - API key authentication with constant-time comparison
//   - [go.zerohttp.dev/zerohttp/v2/middleware/basicauth] - HTTP Basic Authentication
//   - [go.zerohttp.dev/zerohttp/v2/middleware/jwtauth] - JWT token authentication with pluggable TokenStore
//   - [go.zerohttp.dev/zerohttp/v2/middleware/hmacauth] - HMAC request signing (AWS Signature v4 style)
//
// Security:
//   - [go.zerohttp.dev/zerohttp/v2/middleware/cors] - Cross-Origin Resource Sharing
//   - [go.zerohttp.dev/zerohttp/v2/middleware/csrf] - Cross-Site Request Forgery protection
//   - [go.zerohttp.dev/zerohttp/v2/middleware/securityheaders] - Security headers (CSP, HSTS, X-Frame-Options, etc.)
//   - [go.zerohttp.dev/zerohttp/v2/middleware/requestbodysize] - Request body size limiting
//   - [go.zerohttp.dev/zerohttp/v2/middleware/host] - Host header validation
//   - [go.zerohttp.dev/zerohttp/v2/middleware/mtls] - Mutual TLS client certificate verification
//   - [go.zerohttp.dev/zerohttp/v2/middleware/signedurl] - HMAC-signed URLs for temporary access
//
// Traffic Management:
//   - [go.zerohttp.dev/zerohttp/v2/middleware/ratelimit] - Token bucket or sliding window rate limiting
//   - [go.zerohttp.dev/zerohttp/v2/middleware/bulkhead] - Fixed concurrency limiting with an optional wait queue
//   - [go.zerohttp.dev/zerohttp/v2/middleware/circuitbreaker] - Circuit breaker pattern for fault tolerance
//   - [go.zerohttp.dev/zerohttp/v2/middleware/loadshed] - Adaptive load shedding with an AIMD concurrency limit
//   - [go.zerohttp.dev/zerohttp/v2/middleware/timeout] - Request timeout handling
//   - [go.zerohttp.dev/zerohttp/v2/middleware/reverseproxy] - Reverse proxy with load balancing
//
// Observability:
//   - [go.zerohttp.dev/zerohttp/v2/middleware/requestlogger] - HTTP request/response logging
//   - [go.zerohttp.dev/zerohttp/v2/middleware/requestid] - Request ID generation and propagation
//   - [go.zerohttp.dev/zerohttp/v2/middleware/realip] - Client IP extraction from proxy headers
//   - [go.zerohttp.dev/zerohttp/v2/middleware/tracer] - Distributed tracing support
//   - [go.zerohttp.dev/zerohttp/v2/middleware/servertiming] - Server-Timing response metrics
//
// Content:
//   - [go.zerohttp.dev/zerohttp/v2/middleware/compress] - Gzip/Brotli/Zstd compression with configurable levels
//   - [go.zerohttp.dev/zerohttp/v2/middleware/contenttype] - Content-Type header enforcement
//   - [go.zerohttp.dev/zerohttp/v2/middleware/contentencoding] - Content-Encoding negotiation
//   - [go.zerohttp.dev/zerohttp/v2/middleware/contentcharset] - Content-Type charset validation
//   - [go.zerohttp.dev/zerohttp/v2/middleware/mediatype] - Media type negotiation with wildcard and suffix support
//   - [go.zerohttp.dev/zerohttp/v2/middleware/digest] - Content-Digest and Repr-Digest (RFC 9530)
//
// Caching:
//   - [go.zerohttp.dev/zerohttp/v2/middleware/cache] - Origin-driven HTTP caching with revalidation
//   - [go.zerohttp.dev/zerohttp/v2/middleware/etag] - ETag generation and conditional request handling
//   - [go.zerohttp.dev/zerohttp/v2/middleware/nocache] - Cache-Control headers for dynamic content
//
// Utilities:
//   - [go.zerohttp.dev/zerohttp/v2/middleware/recover] - Panic recovery middleware
//   - [go.zerohttp.dev/zerohttp/v2/middleware/trailingslash] - Trailing slash normalization
//   - [go.zerohttp.dev/zerohttp/v2/middleware/setheader] - Custom response header injection
//   - [go.zerohttp.dev/zerohttp/v2/middleware/deprecation] - Deprecation and Sunset headers
//   - [go.zerohttp.dev/zerohttp/v2/middleware/prefer] - RFC 7240 Prefer header parsing
//   - [go.zerohttp.dev/zerohttp/v2/middleware/idempotency] - Idempotent request handling
//   - [go.zerohttp.dev/zerohttp/v2/middleware/value] - Context value injection
//
// # Creating Custom Middleware
//
// Middleware follows the standard Go http.Handler pattern:
//
//	func MyMiddleware() func(http.Handler) http.Handler {
//	    return func(next http.Handler) http.Handler {
//	        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//	            // Before handler
//	            start := time.Now()
//
//	            next.ServeHTTP(w, r)
//
//	            // After handler
//	            log.Printf("Request took %v", time.Since(start))
//	        })
//	    }
//	}
//
// # Middleware Execution Order
//
// Middleware executes in the order added:
//
//	app.Use(middlewareA) // First
//	app.Use(middlewareB) // Second
//
// Execution order: A → B → Handler → B (after) → A (after)
package middleware
