// Package requestlogger provides HTTP request/response logging middleware.
//
// Logs incoming requests with method, path, status code, duration,
// and other details. Structured logging with configurable fields.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/requestlogger"
//
//	// Use defaults
//	app.Use(requestlogger.New())
//
//	// Custom configuration
//	app.Use(requestlogger.New(requestlogger.Config{
//	    Fields: []requestlogger.LogField{
//	        requestlogger.FieldMethod,
//	        requestlogger.FieldPath,
//	        requestlogger.FieldStatus,
//	        requestlogger.FieldDurationHuman,
//	    },
//	}))
//
// # Log format
//
// Default format includes:
//   - method
//   - uri (sensitive query values are redacted)
//   - path
//   - host
//   - protocol
//   - referer (sensitive query values are redacted)
//   - user_agent
//   - status
//   - duration_ns
//   - duration_human
//   - remote_addr
//   - client_ip
//   - request_id
//
// Configured fields are emitted even when their value is empty, so log records
// keep a stable shape.
//
// # Body logging
//
// Request and response bodies are opt-in with LogRequestBody and
// LogResponseBody. MaxBodySize bounds each captured body; it must be positive
// to enable body logging. An explicit zero disables it, so capture never
// buffers an unbounded body; a negative value panics. Request body logging tees
// only the bytes the handler reads and does not change the body seen by the
// handler.
//
// SensitiveFields (case-insensitive) are redacted from JSON and key=value body
// logs and from sensitive query parameters in the uri and referer fields. JSON
// masking preserves the rest of the body, including formatting and number
// precision. Truncated or malformed JSON is redacted entirely because a
// partial value may still contain a secret.
//
// # Panics
//
// A handler panic is logged once with the request context before the panic
// continues to the recover middleware. If the handler had not written a
// response, the logged status is 500.
package requestlogger
