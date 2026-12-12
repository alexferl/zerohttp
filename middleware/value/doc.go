// Package value provides context value injection middleware.
//
// Injects static values into the request context for use by handlers.
// Useful for request-scoped configuration or dependencies.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/value"
//
//	// Define a typed key instead of using a string.
//	var versionKey value.Key[string]
//
//	// Inject static values
//	app.Use(value.With(versionKey, "1.0.0"))
//
// # Accessing Values
//
// Retrieve values in handlers:
//
//	version, ok := value.Get[string](r, versionKey)
//
// A typed Key prevents collisions between unrelated packages. A nil request
// returns the zero value and false.
package value
