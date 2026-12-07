// Package value provides context value injection middleware.
//
// Injects static values into the request context for use by handlers.
// Useful for request-scoped configuration or dependencies.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/value"
//
//	// Inject static values
//	app.Use(value.With("version", "1.0.0"))
//
// # Accessing Values
//
// Retrieve values in handlers:
//
//	version, ok := value.Get[string](r, "version")
package value
