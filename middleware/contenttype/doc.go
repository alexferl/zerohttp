// Package contenttype provides Content-Type validation middleware.
//
// Ensures requests with a body carry a syntactically valid, concrete
// Content-Type that matches one of the configured patterns. Requests with a
// missing, malformed, or wildcard Content-Type are rejected with
// 415 Unsupported Media Type, as are concrete types that no pattern matches.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/contenttype"
//
//	// Accept only JSON
//	app.Use(contenttype.New(contenttype.Config{
//	    ContentTypes: []string{"application/json"},
//	}))
//
//	// Multiple types with wildcards
//	app.Use(contenttype.New(contenttype.Config{
//	    ContentTypes: []string{"application/*", "text/plain"},
//	}))
//
// Patterns support "*" wildcards in the type or subtype, including suffix
// forms such as "application/*+json". Content-Type parameters are ignored
// during matching.
//
// Rejected requests receive a 415 Unsupported Media Type Problem Details
// response. The supportedTypes extension lists every configured media range,
// matching the rejection format used by the other negotiation middleware.
package contenttype
