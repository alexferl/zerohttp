// Package csrf provides Cross-Site Request Forgery protection middleware.
//
// CSRF middleware generates and validates tokens to prevent malicious
// websites from making requests on behalf of authenticated users.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/csrf"
//
//	app.Use(csrf.New(csrf.Config{
//	    HMACKey: []byte("a-32-byte-secret-from-your-config"),
//	}))
//
// HMACKey is required and must be at least 32 bytes. Using a random key would
// invalidate all tokens on server restart.
//
// # Single-Page Apps
//
// The CSRF cookie is HttpOnly, so JavaScript cannot read it. Set
// TokenResponseHeader to mirror the current token into a response header:
//
//	app.Use(csrf.New(csrf.Config{
//	    HMACKey:             key,
//	    TokenResponseHeader: "X-CSRF-Token",
//	}))
//
// On safe requests the middleware reuses the cookie only when its signature
// matches HMACKey. After a key rotation the stale cookie is replaced instead of
// being mirrored until it expires. Validated mutating requests reuse the
// current token instead of rotating it, so concurrent tabs and in-flight forms
// that share the cookie jar stay valid.
//
// # Token Lookup
//
// Tokens are extracted via TokenLookup (default: "header:X-CSRF-Token"):
//
//	// Extract from header
//	app.Use(csrf.New(csrf.Config{
//	    HMACKey:     key,
//	    TokenLookup: "header:X-CSRF-Token",
//	}))
//
//	// Extract from form field
//	app.Use(csrf.New(csrf.Config{
//	    HMACKey:     key,
//	    TokenLookup: "form:_csrf",
//	}))
//
//	// Extract from query parameter
//	app.Use(csrf.New(csrf.Config{
//	    HMACKey:     key,
//	    TokenLookup: "query:csrf_token",
//	}))
//
// The form source reads only the request body, never the URL query string, and
// bounds the body with MaxFormSize (default 1 MiB). Custom token formats can
// pair TokenGenerator with TokenValidator.
package csrf
