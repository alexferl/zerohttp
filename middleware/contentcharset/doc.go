// Package contentcharset provides Content-Type charset validation middleware.
//
// Ensures requests have an acceptable charset encoding.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/contentcharset"
//
//	// Accept only UTF-8
//	app.Use(contentcharset.New(contentcharset.Config{
//	    Charsets: []string{"utf-8"},
//	}))
//
//	// Multiple charsets
//	app.Use(contentcharset.New(contentcharset.Config{
//	    Charsets: []string{"utf-8", "iso-8859-1"},
//	}))
//
// # Path filtering
//
// ExcludedPaths and IncludedPaths limit validation to selected routes, using
// the same exact, prefix, and wildcard patterns as the other middleware.
//
//	app.Use(contentcharset.New(contentcharset.Config{
//	    ExcludedPaths: []string{"/health", "/metrics"},
//	}))
//
// Requests that fail validation receive 415 Unsupported Media Type. The
// allowed charsets are listed in the problem details body, not in an
// Accept-Post header, because Accept-Post describes media types.
package contentcharset
