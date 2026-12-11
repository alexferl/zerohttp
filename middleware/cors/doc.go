// Package cors provides Cross-Origin Resource Sharing middleware.
//
// Handles preflight requests and sets appropriate CORS headers
// for cross-origin browser requests.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/cors"
//
//	// Allow all origins (development only)
//	app.Use(cors.New(cors.DefaultConfig()))
//
//	// Custom configuration
//	app.Use(cors.New(cors.Config{
//	    AllowedOrigins: []string{"https://example.com", "https://app.example.com"},
//	    AllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodPut},
//	    AllowedHeaders: []string{"Authorization", "Content-Type"},
//	    AllowCredentials: true,
//	    MaxAge: new(3600),
//	}))
//
//	// Dynamic origin validation
//	app.Use(cors.New(cors.Config{
//	    AllowOriginFunc: func(origin string) bool {
//	        return strings.HasSuffix(origin, ".example.com")
//	    },
//	}))
//
// Wildcard methods and headers are supported with "*". Preflight responses echo
// the requested method and headers so they remain valid when credentials are
// used. A wildcard AllowedOrigins list cannot be combined with
// AllowCredentials unless AllowOriginFunc is set.
//
// Responses that vary by Origin, request method, or request headers carry the
// corresponding Vary tokens so shared caches cannot serve one origin's CORS
// response to another.
package cors
