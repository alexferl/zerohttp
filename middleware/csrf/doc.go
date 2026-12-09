// Package csrf provides Cross-Site Request Forgery protection middleware.
//
// CSRF middleware generates and validates tokens to prevent malicious
// websites from making requests on behalf of authenticated users.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/csrf"
//
//	// Use defaults
//	app.Use(csrf.New())
//
//	// Custom configuration
//	app.Use(csrf.New(csrf.Config{
//	    CookieName: "csrf",
//	    CookieMaxAge: new(86400),
//	    HMACKey:    []byte("your-secret-32-byte-key-here!!"),
//	}))
//
// # Single-Page Apps
//
// The CSRF cookie is HttpOnly, so JavaScript cannot read it. Set
// TokenResponseHeader to mirror the current token — including the rotated
// token on validated mutations and a usable token on rejected mutations — into
// a response header:
//
//	app.Use(csrf.New(csrf.Config{
//	    HMACKey:             key,
//	    TokenResponseHeader: "X-CSRF-Token",
//	}))
//
// On safe requests the middleware reuses the cookie only when its signature
// matches HMACKey. After a key rotation the stale cookie is replaced instead of
// being mirrored until it expires.
//
// # Token Lookup
//
// Tokens are extracted via TokenLookup (default: "header:X-CSRF-Token"):
//
//	// Extract from header
//	app.Use(csrf.New(csrf.Config{
//	    TokenLookup: "header:X-CSRF-Token",
//	}))
//
//	// Extract from form field
//	app.Use(csrf.New(csrf.Config{
//	    TokenLookup: "form:_csrf",
//	}))
//
//	// Extract from query parameter
//	app.Use(csrf.New(csrf.Config{
//	    TokenLookup: "query:csrf_token",
//	}))
//
// HMACKey is required and must be 32 bytes. Set it via CSRFConfig.
package csrf
