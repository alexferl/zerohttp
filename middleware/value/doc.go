// Package value provides context value injection middleware.
//
// Injects static values into the request context for use by handlers.
// Useful for request-scoped configuration or dependencies.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/value"
//
//	// Create a named typed key instead of using a string.
//	versionKey := value.NewKey[string]("version")
//
//	// Inject static values
//	app.Use(value.With(versionKey, "1.0.0"))
//
// # Accessing Values
//
// Retrieve values in handlers:
//
//	version, ok := value.Get(r, versionKey)
//
// A named Key prevents collisions between unrelated packages. Key names must
// be unique across the application; use a package-qualified name. A nil request
// returns the zero value and false.
package value
