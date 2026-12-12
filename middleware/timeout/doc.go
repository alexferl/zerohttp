// Package timeout provides request timeout middleware.
//
// Cancels requests that exceed a specified duration, returning
// HTTP 504 Gateway Timeout.
//
// # Buffering and committed responses
//
// The handler's response is buffered up to Config.MaxBufferSize so a timeout
// can still replace it. Once the buffer overflows, or the handler flushes, the
// status and headers are committed. A timeout after that point cannot append a
// 504 to the stream; the committed response is left as-is. Set MaxBufferSize to
// a negative value to buffer without limit.
//
// A handler that returns without producing any response after the deadline is
// reported as a timeout, not as an empty 200.
//
// # Handler requirements
//
// The middleware cancels the request context at the deadline. A handler that
// ignores the context keeps running after the timeout response is sent; Go
// cannot stop it. Handlers should watch ctx.Done() and return promptly.
//
// # Panics
//
// A panic before the timeout propagates to the caller, so the recover
// middleware can handle it. A panic after the timeout response is logged with
// the request-scoped logger (default slog.Default) instead of being silently
// swallowed.
//
// # Validation
//
// New panics when Duration is not positive or StatusCode is outside the
// 400-599 range.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/timeout"
//
//	// 30 second timeout (default)
//	app.Use(timeout.New())
//
//	// Custom timeout
//	app.Use(timeout.New(timeout.Config{
//	    Duration: 10 * time.Second,
//	}))
//
// # Per-Route Timeouts
//
//	// Different timeouts for different routes
//	api := app.Group(func(api zh.Router) {
//	    api.Use(timeout.New(timeout.Config{Duration: 5 * time.Second}))
//	    api.GET("/fast", fastHandler)
//	})
//
//	upload := app.Group(func(upload zh.Router) {
//	    upload.Use(timeout.New(timeout.Config{Duration: 5 * time.Minute}))
//	    upload.POST("/files", uploadHandler)
//	})
package timeout
