// Package basicauth provides HTTP Basic Authentication middleware.
//
// Basic auth verifies credentials against either a static credentials map
// or a custom validator function. Credentials are sent base64-encoded, not
// encrypted, so use this middleware only over TLS. When both Credentials and
// Validator are set, Validator takes precedence.
//
// The authenticated username is available through [GetIdentity].
// [Config.OnSuccess] runs after the identity is placed in the request context,
// and [Config.ErrorHandler] receives failures through [GetError].
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/basicauth"
//
//	// With static credentials
//	app.Use(basicauth.New(basicauth.Config{
//	    Realm: "Protected Area",
//	    Credentials: map[string]string{
//	        "admin": "secretpassword",
//	    },
//	}))
//
//	// With custom validator
//	app.Use(basicauth.New(basicauth.Config{
//	    Validator: func(user, pass string) bool {
//	        return validateAgainstDB(user, pass)
//	    },
//	}))
//
//	// Apply to specific routes only
//	app.Use(basicauth.New(basicauth.Config{
//	    Credentials: map[string]string{"admin": "secret"},
//	    IncludedPaths: []string{"/admin/*"},
//	}))
package basicauth
