// Package tracer provides distributed tracing middleware.
//
// Extracts and propagates trace context from incoming requests
// and creates spans for request processing.
//
// # Usage
//
// The middleware is installed automatically by zh.New when
// Config.Tracer.TracerField is set:
//
//	app := zh.New(zh.Config{
//	    Tracer: tracer.Config{TracerField: myTracer},
//	})
//
// # Accessing Spans
//
// Retrieve the current span in handlers:
//
//	span := trace.SpanFromContext(r.Context())
//	span.SetAttributes(trace.String("key", "value"))
package tracer
