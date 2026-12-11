package setheader

import (
	"net/http"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// New creates a set header middleware with the provided configuration that sets response headers
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("setheader.New", cfg); ok {
		c = user.withDefaults()
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for key, value := range c.Headers {
				w.Header().Set(key, value)
			}
			next.ServeHTTP(w, r)
		})
	}
}
