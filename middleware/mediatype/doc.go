// Package mediatype provides media type negotiation and validation middleware.
//
// Validates Accept headers against allowed media types and ensures clients can
// receive the response formats the server provides. Supports suffix matching
// (+json, +xml) and wildcard patterns.
//
// # Negotiation
//
// The Accept header is parsed into media ranges with quality values. A range
// with q=0 is a refusal and is never selected, even when a wildcard range would
// otherwise accept the type. When several allowed types are acceptable, the
// highest quality wins; client order breaks ties for types the client named
// explicitly, otherwise the order of [Config.AllowedTypes] does. The negotiated
// type is always concrete, never a wildcard sent by the client.
//
// When the client accepts any type (*/*) or sends no Accept header, the
// middleware uses [Config.DefaultType] if it is set and acceptable. DefaultType
// must be a concrete media type that matches AllowedTypes when that list is
// set; New panics otherwise. An empty [Config.AllowedTypes] disables Accept
// validation but leaves the other features, including DefaultType,
// ResponseTypeHeader, and ValidateContentType, enabled.
//
// # Content-Type validation
//
// With [Config.ValidateContentType], a request that carries a body must have a
// syntactically valid, concrete Content-Type, otherwise it receives 415
// Unsupported Media Type. When AllowedTypes is set, the Content-Type must also
// match one of the patterns.
//
// Rejections use RFC 9457 problem details. The configured media ranges are
// listed in the supportedTypes extension instead of an Accept response header,
// because Accept is defined for requests only.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/mediatype"
//
//	// Accept only specific vendor types
//	app.Use(mediatype.New(mediatype.Config{
//	    AllowedTypes: []string{"application/vnd.api+json"},
//	}))
//
//	// Accept any +json suffix
//	app.Use(mediatype.New(mediatype.Config{
//	    AllowedTypes: []string{"application/*+json"},
//	}))
//
//	// Accept multiple patterns
//	app.Use(mediatype.New(mediatype.Config{
//	    AllowedTypes: []string{
//	        "application/vnd.api+json",
//	        "application/vnd.company.*+json",
//	    },
//	}))
package mediatype
