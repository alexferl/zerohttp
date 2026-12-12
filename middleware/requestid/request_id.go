package requestid

import (
	"context"
	"net/http"
	"strings"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/trace"
)

// maxRequestIDLength bounds a client-supplied request ID so it cannot inflate
// logs or response headers.
const maxRequestIDLength = 128

// New creates a request ID middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("requestid.New", cfg); ok {
		c = user.WithDefaults()
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestID := sanitizeRequestID(r.Header.Get(c.Header))

			if requestID == "" && zconfig.OrDefault(c.UseTraceID, true) {
				if tc, ok := trace.Extract(r.Header); ok {
					requestID = sanitizeRequestID(tc.TraceID)
				}
			}

			if requestID == "" {
				requestID = c.Generator()
			}
			r.Header.Set(c.Header, requestID)

			w.Header().Set(c.Header, requestID)

			ctx := context.WithValue(r.Context(), c.ContextKey, requestID)
			r = r.WithContext(ctx)

			next.ServeHTTP(w, r)
		})
	}
}

// Get retrieves the request ID from context using the specified key.
// If no key is provided, it uses the default key.
func Get(ctx context.Context, key ...Key) string {
	contextKey := ContextKey
	if len(key) > 0 {
		contextKey = key[0]
	}

	if requestID, ok := ctx.Value(contextKey).(string); ok {
		return requestID
	}
	return ""
}

// sanitizeRequestID returns value when it is a bounded, visible-ASCII request
// ID. It rejects empty values, values longer than maxRequestIDLength, and
// control or non-ASCII characters so a client cannot inject log content or
// reflect arbitrary bytes.
func sanitizeRequestID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > maxRequestIDLength {
		return ""
	}
	for i := 0; i < len(value); i++ {
		if value[i] < 0x21 || value[i] > 0x7e {
			return ""
		}
	}
	return value
}
