// Package requestid provides request ID generation middleware.
//
// Generates a unique request ID for each request, useful for tracing
// and logging. The ID is added to the request context and response headers.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/requestid"
//
//	// Use defaults
//	app.Use(requestid.New())
//
//	// Custom configuration
//	app.Use(requestid.New(requestid.Config{
//	    Header:    "X-Request-ID",
//	    Generator: func() string { return myCustomID() },
//	}))
//
// # W3C Trace Context
//
// When the request carries a valid W3C traceparent header and no request ID
// header, the trace ID is used as the request ID so logs correlate with the
// trace. Disable this with UseTraceID: new(false).
//
// # Accessing the Request ID
//
// Retrieve the ID in handlers:
//
//	id := requestid.Get(r.Context())
//	log.Printf("Request ID: %s", id)
package requestid
