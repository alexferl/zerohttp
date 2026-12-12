// Package nocache provides cache-busting middleware.
//
// Sets Cache-Control headers to prevent caching of dynamic responses.
// Useful for APIs, authenticated endpoints, and frequently changing content.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/nocache"
//
//	// Apply to all routes
//	app.Use(nocache.New())
//
//	// Apply to specific routes
//	app.Use(nocache.New(nocache.Config{
//	    IncludedPaths: []string{"/api/*"},
//	}))
//
// Sets headers:
//   - Cache-Control: no-cache, no-store, no-transform, must-revalidate, private, max-age=0
//   - Pragma: no-cache
//   - Expires: Thu, 01 Jan 1970 00:00:00 GMT
//   - X-Accel-Expires: 0
//
// It also removes request conditional headers and response cache validators
// listed in Config.ETagHeaders before the response is committed.
package nocache
