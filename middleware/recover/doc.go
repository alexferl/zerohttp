// Package recover provides panic recovery middleware.
//
// Catches panics from handlers and converts them to HTTP 500 errors
// with optional stack trace logging.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/recover"
//
//	// Use defaults
//	app.Use(recover.New())
//
// Panics are logged through the request-scoped logger from [log.FromContext],
// which the server populates from its own Logger configuration.
//
// # Disable Stack Traces
//
//	app.Use(recover.New(recover.Config{
//	    EnableStackTrace: new(false),
//	}))
//
// # Request IDs
//
// Panic logs include the request ID stored by the requestid middleware. When
// that middleware is not installed, the ID is read from
// [Config.RequestIDHeader] instead.
package recover
