package requestid

import (
	"context"
	"net/http"

	"github.com/alexferl/zerohttp/config"
	zconfig "github.com/alexferl/zerohttp/internal/config"
	"github.com/alexferl/zerohttp/trace"
)

// New creates a request ID middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig
	if len(cfg) > 0 {
		zconfig.Merge(&c, cfg[0])
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestID := r.Header.Get(c.Header)

			if requestID == "" && config.BoolOrDefault(c.UseTraceID, true) {
				if tc, ok := trace.Extract(r.Header); ok {
					requestID = tc.TraceID
				}
			}

			if requestID == "" {
				requestID = c.Generator()
			}
			if r.Header.Get(c.Header) == "" {
				r.Header.Set(c.Header, requestID)
			}

			w.Header().Set(c.Header, requestID)

			ctx := context.WithValue(r.Context(), c.ContextKey, requestID)
			r = r.WithContext(ctx)

			next.ServeHTTP(w, r)
		})
	}
}

// Get retrieves the request ID from context using the specified key
// If no key is provided, uses the default key
func Get(ctx context.Context, key ...any) string {
	var contextKey any
	if len(key) > 0 {
		contextKey = key[0]
	} else {
		contextKey = DefaultConfig.ContextKey
	}

	if requestID, ok := ctx.Value(contextKey).(string); ok {
		return requestID
	}
	return ""
}
