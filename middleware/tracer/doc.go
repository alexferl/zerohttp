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
// Tracer implementations should read the extracted remote context in Start
// with trace.TraceContextFromContext and use it as the parent of the request
// span, so an incoming traceparent produces a child span.
//
// # Accessing Spans
//
// Retrieve the current span in handlers. SpanFromContext returns a no-op span
// when tracing is disabled, so it is safe to use unconditionally:
//
//	span := trace.SpanFromContext(r.Context())
//	span.SetAttributes(trace.String("key", "value"))
package tracer
