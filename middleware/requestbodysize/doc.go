// Package requestbodysize provides request body size limiting middleware.
//
// Prevents denial of service attacks by limiting the maximum request body size.
// Returns 413 Payload Too Large if the limit is exceeded.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/requestbodysize"
//
//	// Limit to 1MB (default)
//	app.Use(requestbodysize.New())
//
//	// Custom limit
//	app.Use(requestbodysize.New(requestbodysize.Config{
//	    MaxBytes: 5 * 1024 * 1024, // 5MB
//	}))
//
// # Skip Specific Paths
//
//	app.Use(requestbodysize.New(requestbodysize.Config{
//	    MaxBytes: 1 << 20,
//	    ExcludedPaths: []string{"/upload/*"},
//	}))
//
// # Behavior
//
// A request that declares a Content-Length above MaxBytes is rejected with 413
// before the body is read, and the response sets Connection: close so the
// client stops uploading. Requests with an unknown length (for example chunked
// bodies) are limited while reading; the handler receives a *http.MaxBytesError
// from the body.
//
// The request_body_size_rejected_total metric increments whenever the limit is
// reached, including when the handler ignores the read error and writes a
// different status.
package requestbodysize
