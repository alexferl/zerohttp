// Package trailingslash provides trailing slash normalization middleware.
//
// Redirects requests with or without trailing slashes to a canonical form.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/trailingslash"
//
//	// Remove trailing slashes (default)
//	app.Use(trailingslash.New())
//
//	// Add trailing slashes
//	app.Use(trailingslash.New(trailingslash.Config{
//	    Action:              trailingslash.AppendAction,
//	    PreferTrailingSlash: true,
//	}))
//
// # Skip Specific Paths
//
//	app.Use(trailingslash.New(trailingslash.Config{
//	    Action:        trailingslash.StripAction,
//	    ExcludedPaths: []string{"/api/*"},
//	}))
//
// # Actions
//
//   - RedirectAction: redirect to the canonical URL (default, 308)
//   - StripAction: remove the trailing slash and continue processing
//   - AppendAction: add the trailing slash and continue processing
//
// The default redirect code is 308 Permanent Redirect, which preserves the
// request method for non-GET requests. RedirectCode accepts 301, 302, 303, 307,
// or 308. Unknown actions and other redirect codes panic at construction.
//
// Path changes update both URL.Path and URL.RawPath, so encoded characters
// keep their spelling.
package trailingslash
